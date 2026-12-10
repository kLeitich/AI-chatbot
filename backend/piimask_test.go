package main

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestPIIMaskKenyanFormatsAndMixedText(t *testing.T) {
	m := NewPIIMasker()

	mixed := strings.Join([]string{
		"Patient Grace Wanjiku (ID: 29876543, National ID 34567890)",
		"phones: 0712345678, 0712 345 679, 0110222333, +254712000111, +254 712 000 222, 254712000333",
		"email: grace.wanjiku+clinic@example.co.ke",
		"appointment date: 2026-12-15 at 10:30 for consultation fee 1500 KES.",
	}, " ")

	masked := m.Mask(mixed)

	// Patient name, date, time, and fee must be preserved for slot extraction
	for _, keep := range []string{"Grace Wanjiku", "2026-12-15", "10:30", "1500"} {
		if !strings.Contains(masked, keep) {
			t.Fatalf("Expected %q to stay unmasked for scheduling, got %q", keep, masked)
		}
	}

	// All PII items must be absent from masked output
	for _, secret := range []string{
		"29876543", "34567890",
		"0712345678", "0712 345 679", "0110222333",
		"+254712000111", "+254 712 000 222", "254712000333",
		"grace.wanjiku+clinic@example.co.ke",
	} {
		if strings.Contains(masked, secret) {
			t.Fatalf("PII %q leaked into masked output: %q", secret, masked)
		}
	}

	if !strings.Contains(masked, "[EMAIL_1]") || !strings.Contains(masked, "[PHONE_1]") || !strings.Contains(masked, "[NATIONAL_ID_1]") {
		t.Fatalf("Expected structured placeholders in masked text, got %q", masked)
	}

	// Deterministic placeholder reuse + clean round-trip unmasking
	masked2 := m.Mask("Call 0712345678 or email grace.wanjiku+clinic@example.co.ke")
	if !strings.Contains(masked2, "[PHONE_4]") || !strings.Contains(masked2, "[EMAIL_1]") {
		t.Fatalf("Expected deterministic placeholders across turns, got %q", masked2)
	}

	restored := m.Unmask(masked)
	if restored != mixed {
		t.Fatalf("Round-trip Unmask mismatch:\nwant: %q\ngot:  %q", mixed, restored)
	}
}

func TestPIIMaskOrderingWithTenOrMoreTokens(t *testing.T) {
	m := NewPIIMasker()
	phones := []string{
		"0700000001", "0700000002", "0700000003", "0700000004", "0700000005",
		"0700000006", "0700000007", "0700000008", "0700000009", "0700000010",
	}
	input := strings.Join(phones, " ")
	masked := m.Mask(input)
	if !strings.Contains(masked, "[PHONE_10]") {
		t.Fatalf("expected [PHONE_10], got %q", masked)
	}
	if got := m.Unmask(masked); got != input {
		t.Fatalf("expected clean unmask with 10+ tokens:\nwant: %q\ngot:  %q", input, got)
	}
}

func TestPublicAndChatwootGroqCallsMaskPIIAndCompleteBooking(t *testing.T) {
	setupTestDB(t)
	_ = validateConfig("development", "")

	var tenant Tenant
	db.Where("slug = ?", "default").First(&tenant)
	doc := Doctor{TenantID: tenant.ID, Name: "Dr. Wanjiku", WorkDays: "Mon,Tue,Wed,Thu,Fri", WorkStart: "08:00", WorkEnd: "17:00", SlotMinutes: 30, Active: true}
	db.Create(&doc)

	rawPhone := "+254712999888"
	rawLocalPhone := "0712999777"
	rawEmail := "amara.patient@kenya.example"
	rawNatID := "28765432"

	// Pre-existing appointment for patient to verify get_patient_appointments tool sanitization
	db.Create(&Appointment{
		TenantID:     tenant.ID,
		PatientName:  "Amara Okafor",
		PatientPhone: rawPhone,
		Doctor:       doc.Name,
		DoctorID:     &doc.ID,
		Date:         "2099-12-20",
		Time:         "09:00",
		Reason:       "Prior Checkup",
		Status:       StatusConfirmed,
	})

	var mu sync.Mutex
	var capturedBodies []string
	var callNum int

	mockGroq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodyStr := string(b)

		mu.Lock()
		capturedBodies = append(capturedBodies, bodyStr)
		callNum++
		cur := callNum
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if cur == 1 {
			// Public AskForAppointmentFromMessage call
			_, _ = w.Write([]byte(`{
				"choices": [{
					"message": {
						"role": "assistant",
						"content": "{\"intent\":\"book\",\"doctor\":\"Dr. Wanjiku\",\"date\":\"2099-12-21\",\"time\":\"11:00\",\"patient_name\":\"Amara Okafor\",\"reason\":\"dental checkup\",\"reply\":\"Booked for Amara Okafor ([PHONE_1], [EMAIL_1]).\"}"
					}
				}]
			}`))
			return
		}
		if cur == 2 {
			// Chatwoot step 1: invoke get_patient_appointments tool
			_, _ = w.Write([]byte(`{
				"choices": [{
					"message": {
						"role": "assistant",
						"tool_calls": [{
							"id": "call_1",
							"type": "function",
							"function": {"name": "get_patient_appointments", "arguments": "{}"}
						}]
					}
				}]
			}`))
			return
		}
		if cur == 3 {
			// Chatwoot step 2: invoke create_appointment tool
			_, _ = w.Write([]byte(`{
				"choices": [{
					"message": {
						"role": "assistant",
						"tool_calls": [{
							"id": "call_2",
							"type": "function",
							"function": {"name": "create_appointment", "arguments": "{\"doctor_name\":\"Dr. Wanjiku\",\"date\":\"2099-12-22\",\"time\":\"14:00\",\"patient_name\":\"Amara Okafor\",\"reason\":\"follow-up\"}"}
						}]
					}
				}]
			}`))
			return
		}
		// Chatwoot step 3: final assistant response referencing placeholders
		_, _ = w.Write([]byte(`{
			"choices": [{
				"message": {
					"role": "assistant",
					"content": "Confirmed Amara Okafor on 2099-12-22 at 14:00. Confirmation sent to [PHONE_2] / [EMAIL_1]."
				}
			}]
		}`))
	}))
	defer mockGroq.Close()

	prevEndpoint := groqAPIEndpoint
	groqAPIEndpoint = mockGroq.URL
	defer func() { groqAPIEndpoint = prevEndpoint }()
	t.Setenv("GROQ_API_KEY", "test-groq-key")
	t.Setenv("LLM_PII_MASKING", "true")

	var logBuf bytes.Buffer
	prevLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevLog)

	// 1. Test public booking extraction with masked phone/email/ID and preserved patient name
	ap, _, err := AskForAppointmentFromMessage("", "Amara Okafor book Dr. Wanjiku on 2099-12-21 11am call "+rawLocalPhone+" email "+rawEmail+" ID "+rawNatID, ConversationState{})
	if err != nil {
		t.Fatalf("AskForAppointmentFromMessage failed: %v", err)
	}
	if ap.PatientName != "Amara Okafor" || ap.Doctor != "Dr. Wanjiku" || ap.Date != "2099-12-21" || ap.Time != "11:00" {
		t.Fatalf("Unexpected extracted appointment with PII masking enabled: %+v", ap)
	}

	// 2. Test Chatwoot orchestrator with phone/email/ID in user message + get_patient_appointments + booking
	sess := &ChatSession{
		TenantID:     tenant.ID,
		SessionID:    "cw-pii-test-1",
		PatientName:  "Amara Okafor",
		PatientPhone: rawPhone,
		AIEnabled:    true,
	}
	clearSessionPIIMasker("chatwoot:" + sess.SessionID)

	reply, booked, _, _ := RunChatwootAIAgent(tenant, sess, "Please book me on 2099-12-22 2pm. Contact "+rawLocalPhone+", "+rawEmail+", national ID "+rawNatID)
	if booked == nil || booked.Date != "2099-12-22" || booked.PatientName != "Amara Okafor" {
		t.Fatalf("Expected confirmed booking from Chatwoot agent with PII masking, got booked=%+v reply=%q", booked, reply)
	}
	if !strings.Contains(reply, rawLocalPhone) || !strings.Contains(reply, rawEmail) {
		t.Fatalf("Expected server-side unmasking of placeholders in final reply, got %q", reply)
	}

	// Verify NONE of the Groq outbound HTTP requests or logs ever contained raw phones, email, or national ID
	for i, reqBody := range capturedBodies {
		for _, pii := range []string{rawPhone, rawLocalPhone, rawEmail, rawNatID} {
			if strings.Contains(reqBody, pii) {
				t.Fatalf("Groq request #%d leaked PII %q:\n%s", i+1, pii, reqBody)
			}
		}
		if strings.Contains(reqBody, "patient_phone") || strings.Contains(reqBody, "patient_email") {
			t.Fatalf("Groq tool result leaked patient_phone/email field in request #%d:\n%s", i+1, reqBody)
		}
	}
	for _, sensitive := range []string{rawPhone, rawLocalPhone, rawEmail, rawNatID} {
		if strings.Contains(logBuf.String(), sensitive) {
			t.Fatalf("Logs leaked PII %q: %s", sensitive, logBuf.String())
		}
	}
}

func TestLLMPIIProductionConfigEnforcement(t *testing.T) {
	t.Setenv("LLM_PII_MASKING", "false")
	if err := validateConfig("production", "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!"); err == nil {
		t.Fatalf("Expected validateConfig('production', ...) to fail when LLM_PII_MASKING=false")
	}
	t.Setenv("LLM_PII_MASKING", "")
	if err := validateConfig("production", "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!"); err != nil {
		t.Fatalf("Expected validateConfig('production', ...) to succeed when LLM_PII_MASKING defaults true, got %v", err)
	}
}
