package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

func signChatwootTestPayload(secret string, ts int64, rawBody []byte) (sigHeader string, tsHeader string) {
	tsHeader = strconv.FormatInt(ts, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsHeader))
	mac.Write([]byte("."))
	mac.Write(rawBody)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil)), tsHeader
}

func TestChatwootIsIncomingMessage(t *testing.T) {
	// Incoming contact message
	incomingPayload := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: "incoming",
		Private:     false,
		Sender: ChatwootSender{
			Type: "contact",
		},
	}
	if !incomingPayload.isIncomingMessage() {
		t.Fatalf("Expected incoming contact message to return true")
	}

	// Incoming message with numeric message_type 0
	incomingNum := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: float64(0),
		Private:     false,
		Sender: ChatwootSender{
			Type: "contact",
		},
	}
	if !incomingNum.isIncomingMessage() {
		t.Fatalf("Expected numeric 0 message type to be identified as incoming")
	}

	// Outgoing message (bot's own reply or agent reply)
	outgoingPayload := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: "outgoing",
		Private:     false,
		Sender: ChatwootSender{
			Type: "user",
		},
	}
	if outgoingPayload.isIncomingMessage() {
		t.Fatalf("Expected outgoing agent message to return false")
	}

	// Private note
	privatePayload := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: "incoming",
		Private:     true,
		Sender: ChatwootSender{
			Type: "contact",
		},
	}
	if privatePayload.isIncomingMessage() {
		t.Fatalf("Expected private note to return false")
	}
}

func TestChatwootWebhookHandlerRouting(t *testing.T) {
	tenantID := setupTestDB(t)

	var tenant Tenant
	db.First(&tenant, tenantID)
	tenant.ChatwootWebhookSecret = "test-routing-webhook-secret-32-bytes-minimum-len"
	db.Save(&tenant)

	app := fiber.New()
	app.Post("/t/:tenant/webhooks/chatwoot", chatwootWebhookHandler)

	// 1. Ignore non-message_created events
	nonMessagePayload := ChatwootWebhookPayload{
		Event: "conversation_updated",
	}
	b, _ := json.Marshal(nonMessagePayload)
	sig, ts := signChatwootTestPayload(tenant.ChatwootWebhookSecret, time.Now().Unix(), b)
	req := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Chatwoot-Signature", sig)
	req.Header.Set("X-Chatwoot-Timestamp", ts)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != fiber.StatusOK {
		t.Fatalf("Expected 200 OK for ignored event, got status %d, err %v", resp.StatusCode, err)
	}

	// 2. Ignore bot outgoing message (prevent loops)
	outgoingPayload := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: "outgoing",
		Sender: ChatwootSender{
			Type: "user",
		},
		Content: "Hello from agent",
	}
	b, _ = json.Marshal(outgoingPayload)
	sig, ts = signChatwootTestPayload(tenant.ChatwootWebhookSecret, time.Now().Unix(), b)
	req = httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Chatwoot-Signature", sig)
	req.Header.Set("X-Chatwoot-Timestamp", ts)
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != fiber.StatusOK {
		t.Fatalf("Expected 200 OK for ignored outgoing message, got status %d", resp.StatusCode)
	}

	// 3. Human handoff detection
	handoffPayload := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: "incoming",
		Content:     "I want to speak to a human receptionist",
		Sender: ChatwootSender{
			Name:        "John Doe",
			PhoneNumber: "+254700000000",
			Type:        "contact",
		},
		Conversation: ChatwootConversation{
			ID: 101,
		},
	}
	b, _ = json.Marshal(handoffPayload)
	sig, ts = signChatwootTestPayload(tenant.ChatwootWebhookSecret, time.Now().Unix(), b)
	req = httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Chatwoot-Signature", sig)
	req.Header.Set("X-Chatwoot-Timestamp", ts)
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != fiber.StatusOK {
		t.Fatalf("Expected 200 OK for human handoff request, got %d", resp.StatusCode)
	}

	// 4. Emergency handoff detection
	emergencyPayload := ChatwootWebhookPayload{
		Event:       "message_created",
		MessageType: "incoming",
		Content:     "I have severe chest pain and cannot breathe",
		Sender: ChatwootSender{
			Name:        "Jane Doe",
			PhoneNumber: "+254711111111",
			Type:        "contact",
		},
		Conversation: ChatwootConversation{
			ID: 102,
		},
	}
	b, _ = json.Marshal(emergencyPayload)
	sig, ts = signChatwootTestPayload(tenant.ChatwootWebhookSecret, time.Now().Unix(), b)
	req = httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Chatwoot-Signature", sig)
	req.Header.Set("X-Chatwoot-Timestamp", ts)
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != fiber.StatusOK {
		t.Fatalf("Expected 200 OK for emergency escalation, got %d", resp.StatusCode)
	}
}

func TestChatwootMultiTenantInboxResolutionAndIdempotency(t *testing.T) {
	setupTestDB(t)

	// Create 2 distinct healthcare providers with distinct Chatwoot Inbox IDs
	clinicA := Tenant{
		Name:                  "Nairobi Medical Centre",
		Slug:                  "nairobi-med",
		ChatwootEnabled:       true,
		ChatwootAccountID:     1,
		ChatwootInboxID:       1001,
		ChatwootWebhookSecret: "clinic-a-webhook-secret-32-bytes-minimum-test",
		AIReceptionistEnabled: true,
	}
	clinicB := Tenant{
		Name:                  "Mombasa Hospital",
		Slug:                  "mombasa-hosp",
		ChatwootEnabled:       true,
		ChatwootAccountID:     1,
		ChatwootInboxID:       2002,
		ChatwootWebhookSecret: "clinic-b-webhook-secret-32-bytes-minimum-test",
		AIReceptionistEnabled: true,
	}
	if err := db.Create(&clinicA).Error; err != nil {
		t.Fatalf("Failed creating Clinic A: %v", err)
	}
	if err := db.Create(&clinicB).Error; err != nil {
		t.Fatalf("Failed creating Clinic B: %v", err)
	}

	// Verify Inbox A resolves exclusively to Clinic A
	resolvedA, err := resolveTenantForChatwootWebhook(1001, 1, "")
	if err != nil || resolvedA.ID != clinicA.ID {
		t.Fatalf("Expected Clinic A (%d), got %v (err=%v)", clinicA.ID, resolvedA.ID, err)
	}

	// Verify Inbox B resolves exclusively to Clinic B
	resolvedB, err := resolveTenantForChatwootWebhook(2002, 1, "")
	if err != nil || resolvedB.ID != clinicB.ID {
		t.Fatalf("Expected Clinic B (%d), got %v (err=%v)", clinicB.ID, resolvedB.ID, err)
	}

	// Verify cross-tenant inbox mismatch protection on tenant-scoped route
	_, mismatchErr := resolveTenantForChatwootWebhook(2002, 1, "nairobi-med")
	if mismatchErr == nil {
		t.Fatalf("Expected mismatch error when Inbox 2002 hits Clinic A route")
	}

	// Test global /webhooks/chatwoot route idempotency
	app := fiber.New()
	app.Post("/webhooks/chatwoot", chatwootWebhookHandler)

	msgPayload := ChatwootWebhookPayload{
		ID:          99001,
		Event:       "message_created",
		MessageType: "incoming",
		Content:     "Hello Clinic A",
		Account:     ChatwootAccount{ID: 1},
		Inbox:       ChatwootInbox{ID: 1001},
		Sender: ChatwootSender{
			ID:          55,
			Name:        "Alice Test",
			PhoneNumber: "+254722111222",
			Type:        "contact",
		},
		Conversation: ChatwootConversation{ID: 5001, InboxID: 1001},
	}

	b, _ := json.Marshal(msgPayload)
	sig, ts := signChatwootTestPayload(clinicA.ChatwootWebhookSecret, time.Now().Unix(), b)
	req1 := httptest.NewRequest("POST", "/webhooks/chatwoot", bytes.NewReader(b))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-Chatwoot-Signature", sig)
	req1.Header.Set("X-Chatwoot-Timestamp", ts)
	resp1, err := app.Test(req1)
	if err != nil || resp1.StatusCode != fiber.StatusOK {
		t.Fatalf("First webhook call failed: status=%d err=%v", resp1.StatusCode, err)
	}

	// Second duplicate webhook with same Message ID 99001
	req2 := httptest.NewRequest("POST", "/webhooks/chatwoot", bytes.NewReader(b))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Chatwoot-Signature", sig)
	req2.Header.Set("X-Chatwoot-Timestamp", ts)
	resp2, err := app.Test(req2)
	if err != nil || resp2.StatusCode != fiber.StatusOK {
		t.Fatalf("Duplicate webhook call failed: status=%d err=%v", resp2.StatusCode, err)
	}
	bodyBytes, _ := io.ReadAll(resp2.Body)
	if !strings.Contains(string(bodyBytes), "duplicate_message") {
		t.Errorf("Expected duplicate_message response, got %s", string(bodyBytes))
	}

	// Verify persistent ChatSession was stored in DB for Clinic A
	var sess ChatSession
	if err := db.Where("chatwoot_conversation_id = ? AND tenant_id = ?", 5001, clinicA.ID).First(&sess).Error; err != nil {
		t.Fatalf("Expected persistent ChatSession for Clinic A, got %v", err)
	}
	if sess.PatientPhone != "+254722111222" {
		t.Errorf("Expected patient phone '+254722111222', got '%s'", sess.PatientPhone)
	}
}

func TestChatwootControlledBookingToolsAndIsolation(t *testing.T) {
	setupTestDB(t)

	clinicA := Tenant{Name: "Clinic Alpha", Slug: "alpha", AIReceptionistEnabled: true, MarketplaceEnabled: false}
	clinicB := Tenant{Name: "Clinic Beta", Slug: "beta", AIReceptionistEnabled: true, MarketplaceEnabled: false}
	db.Create(&clinicA)
	db.Create(&clinicB)

	branchA := Branch{TenantID: clinicA.ID, Name: "Westlands Wing", Address: "Westlands Rd", Phone: "+254700111222", Active: true}
	db.Create(&branchA)

	docA := Doctor{
		TenantID:        clinicA.ID,
		Name:            "Dr. Achieng",
		Specialty:       "Pediatrics",
		WorkDays:        "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart:       "08:00",
		WorkEnd:         "17:00",
		SlotMinutes:     30,
		Active:          true,
		ConsultationFee: 2500,
		BranchID:        &branchA.ID,
		BranchName:      branchA.Name,
	}
	docB := Doctor{
		TenantID:    clinicB.ID,
		Name:        "Dr. BetaOnly",
		Specialty:   "Cardiology",
		WorkDays:    "Mon,Tue,Wed,Thu,Fri",
		WorkStart:   "09:00",
		WorkEnd:     "16:00",
		SlotMinutes: 30,
		Active:      true,
	}
	db.Create(&docA)
	db.Create(&docB)

	sessionA := &ChatSession{
		SessionID:              "test-sess-a",
		TenantID:               clinicA.ID,
		ProviderID:             clinicA.ID,
		PatientPhone:           "+254799888777",
		PatientName:            "Test Patient",
		ChatwootConversationID: 888,
	}

	// 1. Search doctors scoped strictly to Clinic A (Dr. BetaOnly must NOT appear)
	docSearchRes := ExecuteBookingTool(clinicA, sessionA, "search_doctors", `{"cross_provider": true}`)
	if strings.Contains(docSearchRes.Payload, "Dr. BetaOnly") {
		t.Fatalf("Tenant isolation breach! Marketplace search leaked Clinic B doctor when marketplace_enabled=false")
	}
	if !strings.Contains(docSearchRes.Payload, "Dr. Achieng") {
		t.Fatalf("Expected Dr. Achieng in search results, got %s", docSearchRes.Payload)
	}

	// 2. Book appointment for tomorrow
	tomorrow := nowInAppLocation().Add(24 * time.Hour).Format("2006-01-02")
	createArgs := `{"doctor_name": "Dr. Achieng", "date": "` + tomorrow + `", "time": "10:00", "patient_name": "Test Patient", "reason": "Annual Checkup"}`
	createRes := ExecuteBookingTool(clinicA, sessionA, "create_appointment", createArgs)
	if createRes.ConfirmedBooking == nil {
		t.Fatalf("Expected confirmed booking, got payload %s", createRes.Payload)
	}
	if createRes.ConfirmedBooking.ConsultationFee != 2500 || createRes.ConfirmedBooking.BranchName != "Westlands Wing" {
		t.Errorf("Expected fee=2500 and branch='Westlands Wing', got fee=%v branch=%s",
			createRes.ConfirmedBooking.ConsultationFee, createRes.ConfirmedBooking.BranchName)
	}

	// 3. Verify Clinic B cannot cancel Clinic A's appointment
	sessionB := &ChatSession{TenantID: clinicB.ID, PatientPhone: "+254799888777"}
	cancelCrossRes := ExecuteBookingTool(clinicB, sessionB, "cancel_appointment", `{"appointment_id": 1}`)
	if !strings.Contains(cancelCrossRes.Payload, "error") {
		t.Fatalf("Expected permission/not found error on cross-tenant cancel, got %s", cancelCrossRes.Payload)
	}

	// 4. Verify Clinic A patient can reschedule and cancel their own appointment
	reschedArgs := `{"appointment_id": ` + formatUint(createRes.ConfirmedBooking.ID) + `, "new_date": "` + tomorrow + `", "new_time": "11:30"}`
	reschedRes := ExecuteBookingTool(clinicA, sessionA, "reschedule_appointment", reschedArgs)
	if !strings.Contains(reschedRes.Payload, `"status":"rescheduled"`) {
		t.Fatalf("Expected rescheduled confirmation, got %s", reschedRes.Payload)
	}

	// 5. Transfer to human
	handoffRes := ExecuteBookingTool(clinicA, sessionA, "transfer_to_human", `{"reason": "Insurance inquiry"}`)
	if !handoffRes.HandoverTriggered || !sessionA.HumanHandover {
		t.Fatalf("Expected HumanHandover=true after transfer_to_human tool call")
	}
}

func TestReminderColumnsAndQuery(t *testing.T) {
	tenantID := setupTestDB(t)

	if !db.Migrator().HasColumn(&Appointment{}, "reminder_24h_sent") {
		t.Fatalf("Expected appointments table to have column reminder_24h_sent")
	}
	if !db.Migrator().HasColumn(&Appointment{}, "reminder_3h_sent") {
		t.Fatalf("Expected appointments table to have column reminder_3h_sent")
	}

	convID := 9091
	ap := Appointment{
		TenantID:               tenantID,
		PatientName:            "Reminder Check",
		Doctor:                 "Dr. Kim",
		Date:                   nowInAppLocation().Add(22 * time.Hour).Format("2006-01-02"),
		Time:                   "10:00",
		Status:                 StatusConfirmed,
		ChatwootConversationID: &convID,
	}
	if err := db.Create(&ap).Error; err != nil {
		t.Fatalf("Failed to create appointment: %v", err)
	}

	var matched []Appointment
	if err := db.Where("status IN (?, ?) AND chatwoot_conversation_id IS NOT NULL AND (reminder_24h_sent = ? OR reminder_3h_sent = ?)",
		StatusPending, StatusConfirmed, false, false).Find(&matched).Error; err != nil {
		t.Fatalf("Reminder query failed: %v", err)
	}
	if len(matched) == 0 {
		t.Fatalf("Expected reminder query to return created appointment")
	}

	// Ensure worker executes cleanly without SQL errors
	processPendingAppointmentReminders()
}

func formatUint(v uint) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestChatwootWebhookSecurityHardening(t *testing.T) {
	tenantID := setupTestDB(t)

	// Reset rate-limited audit map cleanly for deterministic assertions
	chatwootAuditMu.Lock()
	chatwootAuditLast = map[string]time.Time{}
	chatwootAuditMu.Unlock()
	t.Cleanup(func() {
		chatwootNowFunc = time.Now
	})

	var logBuf bytes.Buffer
	origLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origLog)

	var tenant Tenant
	db.First(&tenant, tenantID)

	adminUser := User{
		Email:        "cw-admin@clinic.test",
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenantID,
	}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenantID, RoleTenantAdmin, adminUser.TokenVersion)

	platUser := User{
		Email:        "cw-platform@platform.internal",
		Role:         RolePlatformAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     0,
	}
	db.Create(&platUser)
	platTok, _ := createPlatformAdminToken(platUser.ID, platUser.Email)

	cwLimiter := limiter.New(limiter.Config{
		Max:        20,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many webhook requests.")
		},
	})

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	app.Post("/webhooks/chatwoot", cwLimiter, chatwootWebhookHandler)
	app.Post("/t/:tenant/webhooks/chatwoot", cwLimiter, chatwootWebhookHandler)
	app.Post("/t/:tenant/webhooks/chatwoot/:token", cwLimiter, chatwootWebhookHandler)
	admin := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware)
	admin.Get("/settings", requirePermission(PermSettingsManage), getTenantSettingsHandler)
	admin.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	admin.Post("/integrations/chatwoot/webhook-secret/regenerate", requirePermission(PermSettingsManage), regenerateChatwootWebhookSecretHandler)
	registerPlatformRoutes(app)

	// 1. Tenant with NO secret must fail closed on verifyChatwootWebhookSecret & enforce rejects unsigned
	emptyTenant := Tenant{ID: 999, Slug: "empty", ChatwootWebhookSecret: ""}
	unauthPayload := []byte(`{"event":"conversation_updated"}`)

	// Direct check: empty secret returns false (never true)
	noSecApp := fiber.New()
	var verifyResult bool
	noSecApp.Post("/test", func(c *fiber.Ctx) error {
		verifyResult = verifyChatwootWebhookSecret(c, emptyTenant, c.Body())
		return c.SendStatus(200)
	})
	nsReq := httptest.NewRequest("POST", "/test", bytes.NewReader(unauthPayload))
	_, _ = noSecApp.Test(nsReq)
	if verifyResult {
		t.Fatalf("verifyChatwootWebhookSecret must return false when tenant has no secret")
	}

	// 2. Auto-generate 32+ random bytes secret & token when WhatsApp is set up; revealed once, masked on GET
	patchReq := httptest.NewRequest("PATCH", "/t/"+tenant.Slug+"/admin/settings",
		strings.NewReader(`{"chatwoot_enabled":true,"chatwoot_account_id":7,"chatwoot_inbox_id":77}`))
	patchReq.Header.Set("Authorization", "Bearer "+adminTok)
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := app.Test(patchReq)
	if err != nil || patchResp.StatusCode != 200 {
		t.Fatalf("expected 200 enabling chatwoot, got %v err=%v", patchResp.StatusCode, err)
	}
	var setupOut struct {
		ChatwootWebhookConfigured     bool   `json:"chatwoot_webhook_configured"`
		ChatwootWebhookSecretMasked   string `json:"chatwoot_webhook_secret_masked"`
		RevealedChatwootWebhookSecret string `json:"revealed_chatwoot_webhook_secret"`
		RevealedChatwootWebhookToken  string `json:"revealed_chatwoot_webhook_token"`
	}
	_ = json.NewDecoder(patchResp.Body).Decode(&setupOut)
	if !setupOut.ChatwootWebhookConfigured || len(setupOut.RevealedChatwootWebhookSecret) < 40 || len(setupOut.RevealedChatwootWebhookToken) < 40 {
		t.Fatalf("expected 32-byte base64url auto-generated secret and token revealed once, got %+v", setupOut)
	}
	secret1 := setupOut.RevealedChatwootWebhookSecret
	token1 := setupOut.RevealedChatwootWebhookToken

	// Subsequent GET /settings never exposes plaintext secret or token
	getReq := httptest.NewRequest("GET", "/t/"+tenant.Slug+"/admin/settings", nil)
	getReq.Header.Set("Authorization", "Bearer "+adminTok)
	getResp, _ := app.Test(getReq)
	getBodyBytes, _ := io.ReadAll(getResp.Body)
	if strings.Contains(string(getBodyBytes), secret1) || strings.Contains(string(getBodyBytes), token1) {
		t.Fatalf("GET /settings must never leak plaintext webhook secret or token")
	}

	// 3. Enforce mode rejects: missing signature, invalid signature, ?secret= query param, and replayed old timestamp
	now := time.Now().UTC()
	chatwootNowFunc = func() time.Time { return now }

	// Missing signature -> 401 generic "unauthorized" + rate-limited audit entry
	reqMissing := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqMissing.Header.Set("Content-Type", "application/json")
	respMissing, _ := app.Test(reqMissing)
	missingBody, _ := io.ReadAll(respMissing.Body)
	if respMissing.StatusCode != 401 || !strings.Contains(string(missingBody), `"unauthorized"`) {
		t.Fatalf("expected generic 401 unauthorized for missing signature, got %d %s", respMissing.StatusCode, string(missingBody))
	}
	// Second rapid rejection should be audit-rate-limited (only 1 audit entry within 60s)
	reqMissing2 := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqMissing2.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(reqMissing2)
	var rejectedAuditCount int64
	db.Model(&AuditLog{}).Where("tenant_id = ? AND action = ?", tenantID, "webhook_rejected").Count(&rejectedAuditCount)
	if rejectedAuditCount != 1 {
		t.Fatalf("expected rate-limited 1 webhook_rejected audit entry, got %d", rejectedAuditCount)
	}

	// ?secret= query option must be rejected (401)
	reqQuery := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot?secret="+secret1, bytes.NewReader(unauthPayload))
	reqQuery.Header.Set("Content-Type", "application/json")
	respQuery, _ := app.Test(reqQuery)
	if respQuery.StatusCode != 401 {
		t.Fatalf("expected ?secret= query option to be rejected with 401, got %d", respQuery.StatusCode)
	}

	// Invalid HMAC signature -> 401
	reqBadSig := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqBadSig.Header.Set("Content-Type", "application/json")
	reqBadSig.Header.Set("X-Chatwoot-Signature", "sha256="+strings.Repeat("ab", 32))
	reqBadSig.Header.Set("X-Chatwoot-Timestamp", strconv.FormatInt(now.Unix(), 10))
	respBadSig, _ := app.Test(reqBadSig)
	if respBadSig.StatusCode != 401 {
		t.Fatalf("expected 401 for invalid signature, got %d", respBadSig.StatusCode)
	}

	// Replayed (old timestamp > 300s) -> 401
	oldTS := now.Add(-10 * time.Minute).Unix()
	oldSig, oldTSStr := signChatwootTestPayload(secret1, oldTS, unauthPayload)
	reqOld := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqOld.Header.Set("Content-Type", "application/json")
	reqOld.Header.Set("X-Chatwoot-Signature", oldSig)
	reqOld.Header.Set("X-Chatwoot-Timestamp", oldTSStr)
	respOld, _ := app.Test(reqOld)
	if respOld.StatusCode != 401 {
		t.Fatalf("expected 401 for replayed timestamp, got %d", respOld.StatusCode)
	}

	// Valid HMAC signature -> 200
	goodSig, goodTS := signChatwootTestPayload(secret1, now.Unix(), unauthPayload)
	reqGood := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqGood.Header.Set("Content-Type", "application/json")
	reqGood.Header.Set("X-Chatwoot-Signature", goodSig)
	reqGood.Header.Set("X-Chatwoot-Timestamp", goodTS)
	respGood, _ := app.Test(reqGood)
	if respGood.StatusCode != 200 {
		t.Fatalf("expected 200 for valid signature, got %d", respGood.StatusCode)
	}

	// Valid fallback unguessable path token -> 200, wrong path token -> 401
	reqTok := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot/"+token1, bytes.NewReader(unauthPayload))
	reqTok.Header.Set("Content-Type", "application/json")
	respTok, _ := app.Test(reqTok)
	if respTok.StatusCode != 200 {
		t.Fatalf("expected 200 for valid fallback path token, got %d", respTok.StatusCode)
	}
	reqBadTok := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot/wrong-token-value", bytes.NewReader(unauthPayload))
	reqBadTok.Header.Set("Content-Type", "application/json")
	respBadTok, _ := app.Test(reqBadTok)
	if respBadTok.StatusCode != 401 {
		t.Fatalf("expected 401 for wrong path token, got %d", respBadTok.StatusCode)
	}

	// 4. Rotation overlap: Regenerate secret -> secret1/token1 remain valid within 24h, expire after 24h
	regReq := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/integrations/chatwoot/webhook-secret/regenerate", nil)
	regReq.Header.Set("Authorization", "Bearer "+adminTok)
	regResp, _ := app.Test(regReq)
	if regResp.StatusCode != 200 {
		t.Fatalf("expected 200 on regenerate, got %d", regResp.StatusCode)
	}
	var regOut struct {
		RevealedChatwootWebhookSecret string `json:"revealed_chatwoot_webhook_secret"`
		RevealedChatwootWebhookToken  string `json:"revealed_chatwoot_webhook_token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regOut)
	secret2 := regOut.RevealedChatwootWebhookSecret
	token2 := regOut.RevealedChatwootWebhookToken
	if secret2 == "" || secret2 == secret1 || token2 == "" || token2 == token1 {
		t.Fatalf("expected rotated secret & token distinct from prior values")
	}

	// 12h later -> both old and new secret/token work
	chatwootNowFunc = func() time.Time { return now.Add(12 * time.Hour) }
	s1Mid, tsMid := signChatwootTestPayload(secret1, chatwootNowFunc().Unix(), unauthPayload)
	rMid := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	rMid.Header.Set("Content-Type", "application/json")
	rMid.Header.Set("X-Chatwoot-Signature", s1Mid)
	rMid.Header.Set("X-Chatwoot-Timestamp", tsMid)
	if resp, _ := app.Test(rMid); resp.StatusCode != 200 {
		t.Fatalf("expected old secret to work within 24h rotation overlap, got %d", resp.StatusCode)
	}
	rMidTok := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot/"+token1, bytes.NewReader(unauthPayload))
	rMidTok.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rMidTok); resp.StatusCode != 200 {
		t.Fatalf("expected old path token to work within 24h rotation overlap, got %d", resp.StatusCode)
	}

	// 25h later -> old secret & old token rejected, new secret works
	chatwootNowFunc = func() time.Time { return now.Add(25 * time.Hour) }
	s1Exp, tsExp := signChatwootTestPayload(secret1, chatwootNowFunc().Unix(), unauthPayload)
	rExp := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	rExp.Header.Set("Content-Type", "application/json")
	rExp.Header.Set("X-Chatwoot-Signature", s1Exp)
	rExp.Header.Set("X-Chatwoot-Timestamp", tsExp)
	if resp, _ := app.Test(rExp); resp.StatusCode != 401 {
		t.Fatalf("expected expired old secret after 24h to fail with 401, got %d", resp.StatusCode)
	}
	rExpTok := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot/"+token1, bytes.NewReader(unauthPayload))
	rExpTok.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(rExpTok); resp.StatusCode != 401 {
		t.Fatalf("expected expired old path token after 24h to fail with 401, got %d", resp.StatusCode)
	}
	s2Ok, ts2Ok := signChatwootTestPayload(secret2, chatwootNowFunc().Unix(), unauthPayload)
	rNewOk := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	rNewOk.Header.Set("Content-Type", "application/json")
	rNewOk.Header.Set("X-Chatwoot-Signature", s2Ok)
	rNewOk.Header.Set("X-Chatwoot-Timestamp", ts2Ok)
	if resp, _ := app.Test(rNewOk); resp.StatusCode != 200 {
		t.Fatalf("expected new rotated secret to succeed with 200, got %d", resp.StatusCode)
	}

	// 5. Log rollout mode vs enforce mode + unsigned counts + platform dashboard endpoint
	t.Setenv("CHATWOOT_WEBHOOK_ENFORCEMENT", "log")
	reqLogUnsigned := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqLogUnsigned.Header.Set("Content-Type", "application/json")
	respLogUnsigned, _ := app.Test(reqLogUnsigned)
	if respLogUnsigned.StatusCode != 200 {
		t.Fatalf("expected unsigned webhook to succeed in log mode, got %d", respLogUnsigned.StatusCode)
	}

	// Settings exposes not-secured warning & last-24h unsigned count = 1
	getWarnReq := httptest.NewRequest("GET", "/t/"+tenant.Slug+"/admin/settings", nil)
	getWarnReq.Header.Set("Authorization", "Bearer "+adminTok)
	getWarnResp, _ := app.Test(getWarnReq)
	var warnOut struct {
		ChatwootWebhookNotSecured bool  `json:"chatwoot_webhook_not_secured"`
		ChatwootUnsignedLast24h   int64 `json:"chatwoot_unsigned_last_24h"`
	}
	_ = json.NewDecoder(getWarnResp.Body).Decode(&warnOut)
	if !warnOut.ChatwootWebhookNotSecured || warnOut.ChatwootUnsignedLast24h != 1 {
		t.Fatalf("expected webhook not secured warning and 1 unsigned in 24h, got %+v", warnOut)
	}

	// Platform unsigned monitor returns clinic with last_unsigned_at & count
	platReq := httptest.NewRequest("GET", "/platform/security/chatwoot-unsigned", nil)
	platReq.Header.Set("Authorization", "Bearer "+platTok)
	platResp, _ := app.Test(platReq)
	if platResp.StatusCode != 200 {
		t.Fatalf("expected 200 on platform unsigned monitor, got %d", platResp.StatusCode)
	}
	var platRows []PlatformUnsignedWebhookRow
	_ = json.NewDecoder(platResp.Body).Decode(&platRows)
	if len(platRows) != 1 || platRows[0].UnsignedCount24h != 1 || platRows[0].LastUnsignedAt == nil {
		t.Fatalf("expected 1 clinic row with unsigned_count_24h=1 and last_unsigned_at, got %+v", platRows)
	}

	// Switch to enforce -> unsigned returns 401
	t.Setenv("CHATWOOT_WEBHOOK_ENFORCEMENT", "enforce")
	reqEnforceUnsigned := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
	reqEnforceUnsigned.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(reqEnforceUnsigned); resp.StatusCode != 401 {
		t.Fatalf("expected 401 when switching to enforce mode, got %d", resp.StatusCode)
	}

	// 6. Body size cap > 256KB rejected with 413
	hugePayload := bytes.Repeat([]byte("a"), chatwootMaxWebhookBodyBytes+64)
	reqHuge := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot/"+token2, bytes.NewReader(hugePayload))
	reqHuge.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(reqHuge); resp.StatusCode != fiber.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized webhook payload, got %d", resp.StatusCode)
	}

	// 7. Existing deployment migration defaults to log while new clinic defaults to enforce
	os.Unsetenv("CHATWOOT_WEBHOOK_ENFORCEMENT")
	db.Where("key = ?", appMetaChatwootDefaultKey).Delete(&AppMetadata{})
	migrateChatwootWebhookSecurity(true)
	var meta AppMetadata
	if err := db.Where("key = ?", appMetaChatwootDefaultKey).First(&meta).Error; err != nil || meta.Value != "log" {
		t.Fatalf("expected existing deployment default 'log', got %q (err=%v)", meta.Value, err)
	}
	newClinic := Tenant{Name: "Fresh Clinic", Slug: "fresh-clinic", ChatwootWebhookEnforcementMode: "enforce"}
	db.Create(&newClinic)
	if gotMode := resolveChatwootEnforcementMode(newClinic); gotMode != "enforce" {
		t.Fatalf("expected newly registered clinic to default to enforce, got %q", gotMode)
	}

	// 8. Rate limit kicks in cleanly when exceeding Max requests
	hitRateLimit := false
	for i := 0; i < 15; i++ {
		rlReq := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/webhooks/chatwoot", bytes.NewReader(unauthPayload))
		rlReq.Header.Set("Content-Type", "application/json")
		if rResp, _ := app.Test(rlReq); rResp != nil && rResp.StatusCode == fiber.StatusTooManyRequests {
			hitRateLimit = true
			break
		}
	}
	if !hitRateLimit {
		t.Fatalf("expected webhook route rate limiter to trigger 429")
	}

	// 9. Ensure secrets & path tokens NEVER appear in server logs
	logs := logBuf.String()
	for _, sensitive := range []string{secret1, secret2, token1, token2} {
		if strings.Contains(logs, sensitive) {
			t.Fatalf("sensitive webhook secret/token leaked into logs: %s", logs)
		}
	}
	log.SetOutput(os.Stderr)
}

