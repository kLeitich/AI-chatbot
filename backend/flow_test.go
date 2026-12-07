package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPatientFlowTriageToDocLabPharmacyAndDischarge(t *testing.T) {
	app, tenantID, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)

	admin := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware)
	admin.Get("/patient-flow", requirePermission(PermAppointmentsView), listPatientFlowHandler)
	admin.Post("/patient-flow", requirePermission(PermAppointmentsCreate), createPatientFlowHandler)
	admin.Patch("/patient-flow/:id/move", requirePermission(PermAppointmentsEdit), movePatientFlowHandler)
	admin.Get("/patient-flow/:id/events", requirePermission(PermAppointmentsView), listPatientFlowEventsHandler)

	ap := Appointment{
		TenantID:    tenantID,
		PatientName: "Wanjiku Mwangi",
		Doctor:      "Dr. Sarah Jenkins",
		Reason:      "Fever & Cough",
		Date:        "2026-12-10",
		Time:        "10:00",
		Status:      StatusConfirmed,
	}
	if err := db.Create(&ap).Error; err != nil {
		t.Fatalf("failed to create appointment: %v", err)
	}

	// 1. Check in appointment to triage
	checkInPayload, _ := json.Marshal(map[string]any{
		"appointment_id": ap.ID,
		"priority":       "urgent",
		"triage_vitals":  "BP 120/80, Temp 38.4C",
	})
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/t/%s/admin/patient-flow", tenantSlug), bytes.NewReader(checkInPayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 10000)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("check-in failed: err=%v status=%d", err, resp.StatusCode)
	}

	var created PatientFlow
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Stage != FlowStageTriage || created.PatientName != "Wanjiku Mwangi" || created.Priority != "urgent" {
		t.Fatalf("unexpected created flow card: %+v", created)
	}

	var refreshedAp Appointment
	db.First(&refreshedAp, ap.ID)
	if refreshedAp.Status != StatusCheckedIn {
		t.Fatalf("expected appointment status %q after triage check-in, got %q", StatusCheckedIn, refreshedAp.Status)
	}

	moveStage := func(payload map[string]any) PatientFlow {
		body, _ := json.Marshal(payload)
		mReq := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/t/%s/admin/patient-flow/%d/move", tenantSlug, created.ID), bytes.NewReader(body))
		mReq.Header.Set("Authorization", "Bearer "+adminTok)
		mReq.Header.Set("Content-Type", "application/json")
		mResp, mErr := app.Test(mReq, 10000)
		if mErr != nil || mResp.StatusCode != http.StatusOK {
			t.Fatalf("move stage failed (%v): err=%v status=%d", payload["to_stage"], mErr, mResp.StatusCode)
		}
		var out PatientFlow
		if err := json.NewDecoder(mResp.Body).Decode(&out); err != nil {
			t.Fatalf("decode move response: %v", err)
		}
		return out
	}

	// 2. Move Triage -> Doctor
	card := moveStage(map[string]any{
		"to_stage":     FlowStageDoctor,
		"handoff_note": "Ready for consultation",
	})
	if card.Stage != FlowStageDoctor {
		t.Fatalf("expected stage doctor, got %q", card.Stage)
	}
	db.First(&refreshedAp, ap.ID)
	if refreshedAp.Status != StatusInProgress {
		t.Fatalf("expected appointment status %q when moved to doctor, got %q", StatusInProgress, refreshedAp.Status)
	}

	// 3. Move Doctor -> Lab
	card = moveStage(map[string]any{
		"to_stage":     FlowStageLab,
		"lab_orders":   "CBC, Malaria RDT",
		"handoff_note": "Order blood panel",
	})
	if card.Stage != FlowStageLab || card.LabOrders != "CBC, Malaria RDT" {
		t.Fatalf("expected stage lab with lab_orders, got %+v", card)
	}

	// 4. Move Lab -> Pharmacy
	card = moveStage(map[string]any{
		"to_stage":       FlowStagePharmacy,
		"pharmacy_notes": "Paracetamol 500mg TDS x5d",
		"handoff_note":   "Labs negative, dispense symptomatic meds",
	})
	if card.Stage != FlowStagePharmacy || card.PharmacyNotes != "Paracetamol 500mg TDS x5d" {
		t.Fatalf("expected stage pharmacy with pharmacy_notes, got %+v", card)
	}

	// 5. Move Pharmacy -> Discharged
	card = moveStage(map[string]any{
		"to_stage":     FlowStageDischarged,
		"handoff_note": "Medication counseled and dispensed",
	})
	if card.Stage != FlowStageDischarged {
		t.Fatalf("expected stage discharged, got %q", card.Stage)
	}
	db.First(&refreshedAp, ap.ID)
	if refreshedAp.Status != StatusCompleted {
		t.Fatalf("expected appointment status %q after discharge, got %q", StatusCompleted, refreshedAp.Status)
	}

	// 6. Verify 5 ordered handoff events
	evReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/t/%s/admin/patient-flow/%d/events", tenantSlug, created.ID), nil)
	evReq.Header.Set("Authorization", "Bearer "+adminTok)
	evResp, err := app.Test(evReq, 10000)
	if err != nil || evResp.StatusCode != http.StatusOK {
		t.Fatalf("events request failed: err=%v status=%d", err, evResp.StatusCode)
	}
	var events []PatientFlowEvent
	if err := json.NewDecoder(evResp.Body).Decode(&events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(events) != 5 {
		t.Fatalf("expected 5 flow events, got %d", len(events))
	}
	expectedTransitions := [][2]string{
		{"", FlowStageTriage},
		{FlowStageTriage, FlowStageDoctor},
		{FlowStageDoctor, FlowStageLab},
		{FlowStageLab, FlowStagePharmacy},
		{FlowStagePharmacy, FlowStageDischarged},
	}
	for i, exp := range expectedTransitions {
		if events[i].FromStage != exp[0] || events[i].ToStage != exp[1] {
			t.Fatalf("event %d mismatch: got (%q -> %q), want (%q -> %q)", i, events[i].FromStage, events[i].ToStage, exp[0], exp[1])
		}
	}

	// 7. Create a walk-in in triage and verify list + counts
	walkInPayload, _ := json.Marshal(map[string]any{
		"patient_name":    "Walk-in Patient",
		"priority":        "emergency",
		"chief_complaint": "Chest pain",
	})
	wReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/t/%s/admin/patient-flow", tenantSlug), bytes.NewReader(walkInPayload))
	wReq.Header.Set("Authorization", "Bearer "+adminTok)
	wReq.Header.Set("Content-Type", "application/json")
	wResp, err := app.Test(wReq, 10000)
	if err != nil || wResp.StatusCode != http.StatusCreated {
		t.Fatalf("walk-in create failed: err=%v status=%d", err, wResp.StatusCode)
	}

	listReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/t/%s/admin/patient-flow", tenantSlug), nil)
	listReq.Header.Set("Authorization", "Bearer "+adminTok)
	listResp, err := app.Test(listReq, 10000)
	if err != nil || listResp.StatusCode != http.StatusOK {
		t.Fatalf("list patient-flow failed: err=%v status=%d", err, listResp.StatusCode)
	}
	var listBody struct {
		Items  []PatientFlow  `json:"items"`
		Counts map[string]int `json:"counts"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode list body: %v", err)
	}
	if listBody.Counts[FlowStageTriage] != 1 || listBody.Counts[FlowStageDischarged] != 1 || listBody.Counts[FlowStageDoctor] != 0 {
		t.Fatalf("unexpected stage counts: %+v", listBody.Counts)
	}
	if len(listBody.Items) != 2 {
		t.Fatalf("expected 2 items returned, got %d", len(listBody.Items))
	}
}
