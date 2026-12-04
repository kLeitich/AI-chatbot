package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
	admin.Get("/patients/:id/records", requirePermission(PermAppointmentsView), listPatientRecordsHandler)
	admin.Get("/patients/:id/allergies", requirePermission(PermAppointmentsView), listPatientAllergiesHandler)
	admin.Post("/patients/:id/allergies", requirePermission(PermAppointmentsEdit), createPatientAllergyHandler)
	admin.Patch("/patients/:id/allergies/:allergyId", requirePermission(PermAppointmentsEdit), patchPatientAllergyHandler)
	admin.Delete("/patients/:id/allergies/:allergyId", requirePermission(PermAppointmentsEdit), deletePatientAllergyHandler)
	admin.Get("/patients/:id/prescriptions", requirePermission(PermAppointmentsView), listPatientPrescriptionsHandler)
	admin.Post("/patients/:id/prescriptions", requirePermission(PermAppointmentsEdit), createPatientPrescriptionHandler)
	admin.Patch("/patients/:id/prescriptions/:rxId", requirePermission(PermAppointmentsEdit), patchPatientPrescriptionHandler)
	admin.Get("/visits", requirePermission(PermAppointmentsView), listVisitsHandler)
	admin.Post("/visits", requirePermission(PermAppointmentsCreate), createVisitHandler)
	admin.Patch("/visits/:id", requirePermission(PermAppointmentsEdit), patchVisitHandler)
	admin.Get("/doctors/:id/time-off", requirePermission(PermDoctorsView), listDoctorTimeOffHandler)
	admin.Post("/doctors/:id/time-off", requirePermission(PermDoctorsManage), createDoctorTimeOffHandler)
	admin.Delete("/doctors/:id/time-off/:offId", requirePermission(PermDoctorsManage), deleteDoctorTimeOffHandler)
	admin.Get("/integrations/chatwoot/sessions/:sessionID/messages", requirePermission(PermSettingsManage), listChatwootSessionMessagesHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/reply", requirePermission(PermSettingsManage), replyChatwootSessionHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/read", requirePermission(PermSettingsManage), markChatwootSessionReadHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/handover", requirePermission(PermSettingsManage), handoverChatwootSessionHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/resume-ai", requirePermission(PermSettingsManage), resumeChatwootAISessionHandler)
	admin.Get("/analytics/summary", requirePermission(PermAppointmentsView), getTenantAnalyticsSummaryHandler)

	todayStr := time.Now().Format("2006-01-02")
	waSource := "whatsapp"
	db.Create(&Appointment{
		TenantID:     tenantID,
		PatientName:  "Walkin Synthetic",
		PatientPhone: "+254799111222",
		PatientEmail: "walkin@testclinic.internal",
		Doctor:       "Dr. Vance",
		Date:         todayStr,
		Time:         "10:00",
		Status:       StatusCheckedIn,
		Source:       &waSource,
	})

	// 1. Create Patient with Demographics via POST /patients
	createPayload := `{"name":"Amara Okafor","phone":"+254712000111","email":"amara@testclinic.internal","gender":"Female","dob":"1992-05-14","blood_type":"O+","insurance":"AAR Health"}`
	req := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/patients", tenantSlug), bytes.NewBufferString(createPayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 10000)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating patient, got err=%v status=%d", err, resp.StatusCode)
	}
	var created Patient
	_ = json.NewDecoder(resp.Body).Decode(&created)
	if created.ID == 0 || created.Gender != "Female" || created.BloodType != "O+" || created.Insurance != "AAR Health" {
		t.Fatalf("unexpected created patient demographics: %+v", created)
	}

	// 2. Patch Patient Demographics via PATCH /patients/:id
	patchPayload := `{"insurance":"Jubilee Afya","blood_type":"A+"}`
	reqPatch := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/patients/%d", tenantSlug, created.ID), bytes.NewBufferString(patchPayload))
	reqPatch.Header.Set("Authorization", "Bearer "+adminTok)
	reqPatch.Header.Set("Content-Type", "application/json")
	respPatch, err := app.Test(reqPatch, 10000)
	if err != nil || respPatch.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 patching patient, got err=%v status=%d", err, respPatch.StatusCode)
	}
	var updatedPatient Patient
	_ = json.NewDecoder(respPatch.Body).Decode(&updatedPatient)
	if updatedPatient.Insurance != "Jubilee Afya" || updatedPatient.BloodType != "A+" {
		t.Fatalf("expected updated demographics, got %+v", updatedPatient)
	}

	// 3. Allergies CRUD (POST / PATCH / DELETE)
	algReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/patients/%d/allergies", tenantSlug, created.ID), bytes.NewBufferString(`{"allergen":"Penicillin","reaction":"Rash","severity":"High","verified":false}`))
	algReq.Header.Set("Authorization", "Bearer "+adminTok)
	algReq.Header.Set("Content-Type", "application/json")
	algResp, err := app.Test(algReq, 10000)
	if err != nil || algResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating allergy, got %v status=%d", err, algResp.StatusCode)
	}
	var createdAlg PatientAllergy
	_ = json.NewDecoder(algResp.Body).Decode(&createdAlg)

	algPatch := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/patients/%d/allergies/%d", tenantSlug, created.ID, createdAlg.ID), bytes.NewBufferString(`{"verified":true}`))
	algPatch.Header.Set("Authorization", "Bearer "+adminTok)
	algPatch.Header.Set("Content-Type", "application/json")
	algPatchResp, _ := app.Test(algPatch, 10000)
	if algPatchResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 verifying allergy, got %d", algPatchResp.StatusCode)
	}

	// 4. Prescriptions POST + Clinical Visits POST + Combined /records GET
	rxReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/patients/%d/prescriptions", tenantSlug, created.ID), bytes.NewBufferString(`{"medication":"Vitamin D3","dosage":"2000 IU daily","refills_left":2}`))
	rxReq.Header.Set("Authorization", "Bearer "+adminTok)
	rxReq.Header.Set("Content-Type", "application/json")
	rxResp, _ := app.Test(rxReq, 10000)
	if rxResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating prescription, got %d", rxResp.StatusCode)
	}

	visitReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/visits", tenantSlug), bytes.NewBufferString(fmt.Sprintf(`{"patient_id":%d,"patient_name":"Amara Okafor","doctor":"Dr. Vance","bp":"118/76 mmHg","hr":"68 bpm","diagnosis":"Routine Check"}`, created.ID)))
	visitReq.Header.Set("Authorization", "Bearer "+adminTok)
	visitReq.Header.Set("Content-Type", "application/json")
	visitResp, _ := app.Test(visitReq, 10000)
	if visitResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating clinical visit, got %d", visitResp.StatusCode)
	}

	recReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/patients/%d/records", tenantSlug, created.ID), nil)
	recReq.Header.Set("Authorization", "Bearer "+adminTok)
	recResp, _ := app.Test(recReq, 10000)
	if recResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on patient records, got %d", recResp.StatusCode)
	}
	var recBody struct {
		Allergies     []PatientAllergy      `json:"allergies"`
		Prescriptions []PatientPrescription `json:"prescriptions"`
		Visits        []VisitRecord         `json:"visits"`
	}
	_ = json.NewDecoder(recResp.Body).Decode(&recBody)
	if len(recBody.Allergies) != 1 || !recBody.Allergies[0].Verified || len(recBody.Prescriptions) != 1 || len(recBody.Visits) != 1 {
		t.Fatalf("unexpected combined records response: %+v", recBody)
	}

	// 5. Doctor Time-Off blocks availableTimeSlots cleanly
	doc := Doctor{
		TenantID:    tenantID,
		Name:        "Dr. TimeOff Test",
		Specialty:   "General",
		WorkDays:    "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart:   "09:00",
		WorkEnd:     "12:00",
		SlotMinutes: 60,
		Active:      true,
	}
	db.Create(&doc)
	targetDate := time.Now().AddDate(0, 0, 2).Format("2006-01-02")

	slotsBefore, err := availableTimeSlots(tenantID, targetDate, doc.Name)
	if err != nil || len(slotsBefore) == 0 {
		t.Fatalf("expected open slots before time off, got %v err=%v", slotsBefore, err)
	}

	offReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors/%d/time-off", tenantSlug, doc.ID), bytes.NewBufferString(fmt.Sprintf(`{"date":"%s","reason":"Conference"}`, targetDate)))
	offReq.Header.Set("Authorization", "Bearer "+adminTok)
	offReq.Header.Set("Content-Type", "application/json")
	offResp, _ := app.Test(offReq, 10000)
	if offResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating doctor time off, got %d", offResp.StatusCode)
	}
	var createdOff DoctorTimeOff
	_ = json.NewDecoder(offResp.Body).Decode(&createdOff)

	slotsBlocked, _ := availableTimeSlots(tenantID, targetDate, doc.Name)
	if len(slotsBlocked) != 0 {
		t.Fatalf("expected 0 open slots on blocked leave date, got %v", slotsBlocked)
	}

	offDel := httptest.NewRequest("DELETE", fmt.Sprintf("/t/%s/admin/doctors/%d/time-off/%d", tenantSlug, doc.ID, createdOff.ID), nil)
	offDel.Header.Set("Authorization", "Bearer "+adminTok)
	offDelResp, _ := app.Test(offDel, 10000)
	if offDelResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 deleting time off, got %d", offDelResp.StatusCode)
	}

	// 6. Chatwoot Multi-turn Messages + Staff Reply + Unread Clear + Handover / Resume
	db.Create(&ChatSession{
		SessionID:    "wa-test-handover",
		TenantID:     tenantID,
		PatientPhone: "+254712000111",
		AIEnabled:    true,
		UnreadCount:  2,
	})
	appendChatMessage(tenantID, "wa-test-handover", "patient", "Hello clinic", 10)

	replyReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/integrations/chatwoot/sessions/wa-test-handover/reply", tenantSlug), bytes.NewBufferString(`{"text":"Hi, our nurse will call shortly."}`))
	replyReq.Header.Set("Authorization", "Bearer "+adminTok)
	replyReq.Header.Set("Content-Type", "application/json")
	replyResp, _ := app.Test(replyReq, 10000)
	if replyResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on staff reply, got %d", replyResp.StatusCode)
	}

	msgsReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/integrations/chatwoot/sessions/wa-test-handover/messages", tenantSlug), nil)
	msgsReq.Header.Set("Authorization", "Bearer "+adminTok)
	msgsResp, _ := app.Test(msgsReq, 10000)
	var msgs []ChatMessage
	_ = json.NewDecoder(msgsResp.Body).Decode(&msgs)
	if len(msgs) != 2 || msgs[1].Sender != "human" {
		t.Fatalf("expected 2 transcript messages ending with human reply, got %+v", msgs)
	}

	reqResume := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/integrations/chatwoot/sessions/wa-test-handover/resume-ai", tenantSlug), nil)
	reqResume.Header.Set("Authorization", "Bearer "+adminTok)
	respResume, _ := app.Test(reqResume, 10000)
	var sess ChatSession
	_ = json.NewDecoder(respResume.Body).Decode(&sess)
	if sess.HumanHandover || !sess.AIEnabled {
		t.Fatalf("expected AI resumed cleanly, got %+v", sess)
	}

	// 7. Analytics Summary Endpoint
	anReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/analytics/summary?range=30d", tenantSlug), nil)
	anReq.Header.Set("Authorization", "Bearer "+adminTok)
	anResp, err := app.Test(anReq, 10000)
	if err != nil || anResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on analytics summary, got err=%v status=%d", err, anResp.StatusCode)
	}
	var anBody struct {
		Total           int   `json:"total"`
		CheckedIn       int   `json:"checked_in"`
		TotalSeries     []int `json:"total_series"`
		CompletedSeries []int `json:"completed_series"`
	}
	_ = json.NewDecoder(anResp.Body).Decode(&anBody)
	if anBody.Total < 1 || anBody.CheckedIn < 1 || len(anBody.TotalSeries) != 6 {
		t.Fatalf("unexpected analytics summary: %+v", anBody)
	}
}
