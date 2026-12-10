package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestWebConsentRecordAndAppointmentLink(t *testing.T) {
	setupTestDB(t)
	_ = validateConfig("development", "")

	var tenant Tenant
	db.Where("slug = ?", "default").First(&tenant)
	db.Model(&tenant).Update("privacy_url", "https://clinic.example.com/privacy")
	doc := Doctor{TenantID: tenant.ID, Name: "Dr. Consent", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	app.Get("/t/:tenant/public-config", getTenantPublicConfigHandler)
	app.Post("/t/:tenant/chat", chatHandler)

	// 0. Public config includes policy version
	pubReq := httptest.NewRequest("GET", "/t/default/public-config", nil)
	pubResp, _ := app.Test(pubReq, 5000)
	var pubCfg TenantPublicConfigResponse
	_ = json.NewDecoder(pubResp.Body).Decode(&pubCfg)
	if pubCfg.ConsentPolicyVersion == "" {
		t.Fatalf("expected non-empty consent_policy_version in public-config")
	}

	// 1. Web chat first message WITHOUT consent_accepted is blocked with 400 CONSENT_REQUIRED
	sessID, _ := generateSessionID()
	noConsentBody, _ := json.Marshal(ChatRequest{
		Message:   "Book me tomorrow",
		SessionID: sessID,
	})
	noConsentReq := httptest.NewRequest("POST", "/t/default/chat", bytes.NewReader(noConsentBody))
	noConsentReq.Header.Set("Content-Type", "application/json")
	noConsentReq.Header.Set("X-Forwarded-For", "197.248.10.25")
	noConsentResp, err := app.Test(noConsentReq, 5000)
	if err != nil || noConsentResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 CONSENT_REQUIRED when consent_accepted=false, got err=%v status=%d", err, noConsentResp.StatusCode)
	}
	var errPayload map[string]any
	_ = json.NewDecoder(noConsentResp.Body).Decode(&errPayload)
	if errPayload["code"] != ErrCodeConsentRequired {
		t.Fatalf("expected error code %s, got %v", ErrCodeConsentRequired, errPayload["code"])
	}
	var countBefore int64
	db.Model(&ConsentRecord{}).Count(&countBefore)
	if countBefore != 0 {
		t.Fatalf("expected zero ConsentRecord rows before explicit agreement, got %d", countBefore)
	}

	// 2. Sending explicit consent_accepted=true records pseudonymous ConsentRecord and completes deterministic booking linked to it
	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")
	turn1Body, _ := json.Marshal(ChatRequest{
		Message:         "hi",
		SessionID:       sessID,
		ConsentAccepted: true,
		PolicyVersion:   pubCfg.ConsentPolicyVersion,
	})
	turn1Req := httptest.NewRequest("POST", "/t/default/chat", bytes.NewReader(turn1Body))
	turn1Req.Header.Set("Content-Type", "application/json")
	turn1Resp, _ := app.Test(turn1Req, 5000)
	if turn1Resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on consented turn 1, got %d", turn1Resp.StatusCode)
	}

	var cr ConsentRecord
	if err := db.Where("tenant_id = ? AND channel = ?", tenant.ID, "web").First(&cr).Error; err != nil {
		t.Fatalf("expected ConsentRecord created for web channel: %v", err)
	}
	if cr.SubjectHash != hashConsentValue(sessID) || strings.Contains(cr.SubjectHash, sessID) {
		t.Fatalf("expected hashed subject_hash (no raw session ID), got %q", cr.SubjectHash)
	}
	if cr.ConsentMode != "explicit" || cr.PolicyVersion != pubCfg.ConsentPolicyVersion || cr.AcceptedAt.IsZero() {
		t.Fatalf("unexpected web ConsentRecord fields: %+v", cr)
	}

	// 3. Complete multi-turn slot filling and confirm booking -> Appointment.ConsentRecordID links to cr.ID
	var lastChatOut ChatResponse
	for _, msg := range []string{"Grace Wanjiku", "Dr. Consent", targetDate, "10:00", "checkup", "yes"} {
		turnBody, _ := json.Marshal(ChatRequest{
			Message:   msg,
			SessionID: sessID,
		})
		turnReq := httptest.NewRequest("POST", "/t/default/chat", bytes.NewReader(turnBody))
		turnReq.Header.Set("Content-Type", "application/json")
		turnResp, _ := app.Test(turnReq, 5000)
		if turnResp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on chat turn %q, got %d", msg, turnResp.StatusCode)
		}
		lastChatOut = ChatResponse{}
		_ = json.NewDecoder(turnResp.Body).Decode(&lastChatOut)
	}
	if lastChatOut.Appointment == nil || lastChatOut.Appointment.ConsentRecordID == nil || *lastChatOut.Appointment.ConsentRecordID != cr.ID {
		t.Fatalf("expected booked appointment linked to ConsentRecord %d, got %+v", cr.ID, lastChatOut.Appointment)
	}
}

func TestWhatsAppNoticeAndExplicitConsentFlows(t *testing.T) {
	setupTestDB(t)
	_ = validateConfig("development", "")

	var tenant Tenant
	db.Where("slug = ?", "default").First(&tenant)
	db.Model(&tenant).Updates(map[string]any{
		"chatwoot_enabled":  true,
		"privacy_url":       "https://default.clinic.ke/privacy",
		"chatwoot_base_url": "",
	})
	doc := Doctor{TenantID: tenant.ID, Name: "Dr. Ali", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc)
	db.First(&tenant, tenant.ID)

	var mu sync.Mutex
	var sentMessages []string
	cwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if cStr, ok := body["content"].(string); ok && body["private"] == false {
			mu.Lock()
			sentMessages = append(sentMessages, cStr)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer cwSrv.Close()

	db.Model(&Tenant{}).Where("id = ?", tenant.ID).Updates(map[string]any{
		"chatwoot_base_url":   cwSrv.URL,
		"chatwoot_api_token":  mustEncryptSecret("cw_test_token_1234"),
		"chatwoot_account_id": 10,
		"chatwoot_inbox_id":   20,
	})
	db.First(&tenant, tenant.ID)

	buildPayload := func(msgID, convID int, phone, text string) ChatwootWebhookPayload {
		var p ChatwootWebhookPayload
		p.ID = msgID
		p.Event = "message_created"
		p.MessageType = "incoming"
		p.Content = text
		p.Sender.ID = 77
		p.Sender.Name = "Amina Hassan"
		p.Sender.PhoneNumber = phone
		p.Conversation.ID = convID
		p.Inbox.ID = 20
		p.Account.ID = 10
		return p
	}

	// --- PART A: Default WhatsApp mode = "notice" ---
	phoneNotice := "+254722111000"
	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")
	out1 := executeChatwootWebhookMessage(tenant, buildPayload(101, 501, phoneNotice, "Book me"), 20, 10, 501, "Book me")
	reply1, _ := out1["reply"].(string)
	if !strings.Contains(reply1, "Privacy notice") || !strings.Contains(reply1, "https://default.clinic.ke/privacy") {
		t.Fatalf("expected notice + privacy link on first WhatsApp reply, got %q", reply1)
	}

	var noticeCR ConsentRecord
	if err := db.Where("tenant_id = ? AND channel = ? AND consent_mode = ?", tenant.ID, "whatsapp", "notice").First(&noticeCR).Error; err != nil {
		t.Fatalf("expected WhatsApp ConsentRecord with consent_mode=notice: %v", err)
	}
	if noticeCR.SubjectHash != hashConsentValue(phoneNotice) || strings.Contains(noticeCR.SubjectHash, phoneNotice) {
		t.Fatalf("expected hashed subject_hash for WhatsApp phone, got %q", noticeCR.SubjectHash)
	}

	// Second turn does NOT repeat notice banner; complete deterministic slot flow and confirm booking
	out2 := executeChatwootWebhookMessage(tenant, buildPayload(102, 501, phoneNotice, "Dr. Ali"), 20, 10, 501, "Dr. Ali")
	reply2, _ := out2["reply"].(string)
	if strings.Contains(reply2, "Privacy notice") {
		t.Fatalf("expected privacy notice NOT repeated on second WhatsApp reply, got %q", reply2)
	}
	for idx, msg := range []string{targetDate, "10:00", "checkup", "yes"} {
		_ = executeChatwootWebhookMessage(tenant, buildPayload(103+idx, 501, phoneNotice, msg), 20, 10, 501, msg)
	}

	var waNoticeAppt Appointment
	if err := db.Where("tenant_id = ? AND patient_phone = ?", tenant.ID, phoneNotice).Order("id DESC").First(&waNoticeAppt).Error; err != nil {
		t.Fatalf("expected confirmed WhatsApp appointment under notice mode: %v", err)
	}
	if waNoticeAppt.ConsentRecordID == nil || *waNoticeAppt.ConsentRecordID != noticeCR.ID {
		t.Fatalf("expected WhatsApp appointment linked to notice ConsentRecord %d, got %+v", noticeCR.ID, waNoticeAppt.ConsentRecordID)
	}

	// --- PART B: Explicit WhatsApp mode (reply YES required before scheduling) ---
	db.Model(&Tenant{}).Where("id = ?", tenant.ID).Update("whats_app_consent_mode", "explicit")
	db.First(&tenant, tenant.ID)
	phoneExplicit := "+254733222111"

	outExp1 := executeChatwootWebhookMessage(tenant, buildPayload(201, 601, phoneExplicit, "Book me tomorrow"), 20, 10, 601, "Book me tomorrow")
	if outExp1["status"] != "consent_prompt_sent" {
		t.Fatalf("expected consent_prompt_sent on first message in explicit mode, got %+v", outExp1)
	}
	expPrompt, _ := outExp1["reply"].(string)
	if !strings.Contains(expPrompt, "reply YES") || !strings.Contains(expPrompt, "https://default.clinic.ke/privacy") {
		t.Fatalf("expected YES prompt with privacy link, got %q", expPrompt)
	}
	var expBeforeCount int64
	db.Model(&ConsentRecord{}).Where("subject_hash = ?", hashConsentValue(phoneExplicit)).Count(&expBeforeCount)
	if expBeforeCount != 0 {
		t.Fatalf("expected zero ConsentRecord before YES reply, got %d", expBeforeCount)
	}

	// Patient replies YES -> records consent_mode=explicit
	outExp2 := executeChatwootWebhookMessage(tenant, buildPayload(202, 601, phoneExplicit, "YES"), 20, 10, 601, "YES")
	if outExp2["status"] != "consent_accepted" {
		t.Fatalf("expected consent_accepted on YES reply, got %+v", outExp2)
	}
	var expCR ConsentRecord
	if err := db.Where("tenant_id = ? AND subject_hash = ? AND channel = ? AND consent_mode = ?", tenant.ID, hashConsentValue(phoneExplicit), "whatsapp", "explicit").First(&expCR).Error; err != nil {
		t.Fatalf("expected WhatsApp explicit ConsentRecord: %v", err)
	}

	// Now booking proceeds and links Appointment to expCR.ID
	for idx, msg := range []string{"Book me", "Dr. Ali", targetDate, "11:00", "checkup", "yes"} {
		_ = executeChatwootWebhookMessage(tenant, buildPayload(203+idx, 601, phoneExplicit, msg), 20, 10, 601, msg)
	}

	var waExpAppt Appointment
	if err := db.Where("tenant_id = ? AND patient_phone = ?", tenant.ID, phoneExplicit).Order("id DESC").First(&waExpAppt).Error; err != nil {
		t.Fatalf("expected confirmed WhatsApp appointment under explicit mode: %v", err)
	}
	if waExpAppt.ConsentRecordID == nil || *waExpAppt.ConsentRecordID != expCR.ID {
		t.Fatalf("expected WhatsApp appointment linked to explicit ConsentRecord %d, got %+v", expCR.ID, waExpAppt.ConsentRecordID)
	}
}
