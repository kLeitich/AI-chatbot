package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppointmentExtendedStatusesAndPatientsAPI(t *testing.T) {
	if !isValidStatus(StatusCheckedIn) {
		t.Fatalf("expected StatusCheckedIn to be valid")
	}
	if !isValidStatus(StatusInProgress) {
		t.Fatalf("expected StatusInProgress to be valid")
	}

	app, tenantID, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)
	admin := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware)
	admin.Get("/patients", requirePermission(PermAppointmentsView), listPatientsHandler)
	admin.Post("/patients", requirePermission(PermAppointmentsCreate), createPatientHandler)
	admin.Patch("/patients/:id", requirePermission(PermAppointmentsEdit), patchPatientHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/handover", requirePermission(PermSettingsManage), handoverChatwootSessionHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/resume-ai", requirePermission(PermSettingsManage), resumeChatwootAISessionHandler)

	// Seed one appointment without an explicit Patient row so aggregation is exercised
	db.Create(&Appointment{
		TenantID:     tenantID,
		PatientName:  "Walkin Synthetic",
		PatientPhone: "+254799111222",
		PatientEmail: "walkin@testclinic.internal",
		Doctor:       "Dr. Vance",
		Date:         "2026-12-03",
		Time:         "10:00",
		Status:       StatusCheckedIn,
	})

	// 1. Create Patient via POST /patients
	createPayload := `{"name":"Amara Okafor","phone":"+254712000111","email":"amara@testclinic.internal"}`
	req := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/patients", tenantSlug), bytes.NewBufferString(createPayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 10000)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating patient, got err=%v status=%d", err, resp.StatusCode)
	}
	var created Patient
	_ = json.NewDecoder(resp.Body).Decode(&created)
	if created.ID == 0 || created.Name != "Amara Okafor" {
		t.Fatalf("unexpected created patient: %+v", created)
	}

	// 2. Patch Patient via PATCH /patients/:id
	patchPayload := `{"email":"amara.updated@testclinic.internal"}`
	reqPatch := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/patients/%d", tenantSlug, created.ID), bytes.NewBufferString(patchPayload))
	reqPatch.Header.Set("Authorization", "Bearer "+adminTok)
	reqPatch.Header.Set("Content-Type", "application/json")
	respPatch, err := app.Test(reqPatch, 10000)
	if err != nil || respPatch.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 patching patient, got err=%v status=%d", err, respPatch.StatusCode)
	}

	// 3. List Patients should include both stored Patient and appointment-aggregated patient
	reqList := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/patients", tenantSlug), nil)
	reqList.Header.Set("Authorization", "Bearer "+adminTok)
	respList, err := app.Test(reqList, 10000)
	if err != nil || respList.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 listing patients, got err=%v status=%d", err, respList.StatusCode)
	}
	var items []PatientDirectoryItem
	_ = json.NewDecoder(respList.Body).Decode(&items)
	if len(items) < 2 {
		t.Fatalf("expected at least 2 patient directory items, got %d", len(items))
	}

	// 4. Test ChatSession Handover & Resume-AI endpoints
	db.Create(&ChatSession{
		SessionID:    "wa-test-handover",
		TenantID:     tenantID,
		PatientPhone: "+254712000111",
		AIEnabled:    true,
	})

	reqHandover := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/integrations/chatwoot/sessions/wa-test-handover/handover", tenantSlug), bytes.NewBufferString(`{"reason":"Nurse review"}`))
	reqHandover.Header.Set("Authorization", "Bearer "+adminTok)
	reqHandover.Header.Set("Content-Type", "application/json")
	respHandover, err := app.Test(reqHandover, 10000)
	if err != nil || respHandover.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on handover, got err=%v status=%d", err, respHandover.StatusCode)
	}
	var sess ChatSession
	_ = json.NewDecoder(respHandover.Body).Decode(&sess)
	if !sess.HumanHandover || sess.AIEnabled {
		t.Fatalf("expected human handover enabled and AI paused, got %+v", sess)
	}

	reqResume := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/integrations/chatwoot/sessions/wa-test-handover/resume-ai", tenantSlug), nil)
	reqResume.Header.Set("Authorization", "Bearer "+adminTok)
	respResume, err := app.Test(reqResume, 10000)
	if err != nil || respResume.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on resume-ai, got err=%v status=%d", err, respResume.StatusCode)
	}
	_ = json.NewDecoder(respResume.Body).Decode(&sess)
	if sess.HumanHandover || !sess.AIEnabled {
		t.Fatalf("expected AI resumed cleanly, got %+v", sess)
	}
}
