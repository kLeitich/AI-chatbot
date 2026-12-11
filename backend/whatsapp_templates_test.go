package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func setupWhatsAppTemplateTestEnv(t *testing.T) (*fiber.App, Tenant, string, string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	tenantID := setupTestDB(t)

	db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]interface{}{
		"name":                      "WA Template Clinic",
		"whats_app_waba_id":         "waba_12345",
		"whats_app_phone_number_id": "phone_98765",
		"whats_app_access_token":    mustEncryptSecret("EAA-super-secret-meta-token-xyz99"),
		"chatwoot_enabled":          true,
		"chatwoot_account_id":       7,
		"chatwoot_inbox_id":         20,
		"chatwoot_api_token":        mustEncryptSecret("cw-super-secret-token-123"),
	})
	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		t.Fatalf("load tenant: %v", err)
	}
	if err := seedDefaultNotificationTemplatesTx(db, tenant.ID); err != nil {
		t.Fatalf("seed templates: %v", err)
	}

	adminUser := User{
		TenantID:     tenant.ID,
		Email:        "watpl-admin@clinic.test",
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
	}
	if err := db.Create(&adminUser).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	adminTok, err := createTenantJWTToken(adminUser.ID, adminUser.Email, tenant.ID, RoleTenantAdmin, 1)
	if err != nil {
		t.Fatalf("admin jwt: %v", err)
	}

	viewerUser := User{
		TenantID:     tenant.ID,
		Email:        "watpl-viewer@clinic.test",
		Role:         RoleStaff,
		Status:       "active",
		TokenVersion: 1,
	}
	if err := db.Create(&viewerUser).Error; err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	viewerTok, err := createTenantJWTToken(viewerUser.ID, viewerUser.Email, tenant.ID, RoleStaff, 1)
	if err != nil {
		t.Fatalf("viewer jwt: %v", err)
	}

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	app.Get("/webhooks/meta/whatsapp", metaTemplateStatusWebhookHandler)
	app.Post("/webhooks/meta/whatsapp", metaTemplateStatusWebhookHandler)

	adminGrp := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware)
	adminGrp.Get("/settings", requirePermission(PermSettingsManage), getTenantSettingsHandler)
	adminGrp.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	adminGrp.Post("/whatsapp/test", requirePermission(PermSettingsManage), testWhatsAppCloudConnectionHandler)
	adminGrp.Post("/notification-templates/refresh", requirePermission(PermSettingsManage), refreshAllTenantWhatsAppTemplatesHandler)
	adminGrp.Post("/notification-templates/:id/review", requirePermission(PermSettingsManage), reviewSwahiliTemplateHandler)
	adminGrp.Post("/notification-templates/:id/accept-category", requirePermission(PermSettingsManage), acceptTemplateCategoryMismatchHandler)
	adminGrp.Post("/notification-templates/:id/submit", requirePermission(PermSettingsManage), submitWhatsAppTemplateHandler)
	adminGrp.Post("/notification-templates/:id/refresh", requirePermission(PermSettingsManage), refreshSingleWhatsAppTemplateHandler)

	return app, tenant, adminTok, viewerTok
}

func TestLintTemplateGuardrailsAndDefaultTemplates(t *testing.T) {
	for _, def := range defaultNotificationTemplates {
		tpl := NotificationTemplate{
			EventType: def.EventType,
			Language:  def.Language,
			Body:      def.Body,
		}
		examples := defaultTemplateSampleValues(def.EventType)
		if err := lintTemplateForMetaSubmission(tpl, examples); err != nil {
			t.Fatalf("expected default template %s/%s to pass lint, got: %v", def.EventType, def.Language, err)
		}
	}

	badCases := []struct {
		name     string
		tpl      NotificationTemplate
		examples []string
	}{
		{
			name: "leading variable",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "{{1}}, your booking at {{2}} on {{3}} at {{4}} with {{5}} is confirmed.",
			},
			examples: defaultTemplateSampleValues(EventAppointmentConfirmed),
		},
		{
			name: "trailing variable",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "Hello {{1}}, your booking at {{2}} on {{3}} at {{4}} with {{5}}",
			},
			examples: defaultTemplateSampleValues(EventAppointmentConfirmed),
		},
		{
			name: "adjacent variables",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "Hello {{1}}{{2}}, on {{3}} at {{4}} with {{5}} confirmed.",
			},
			examples: defaultTemplateSampleValues(EventAppointmentConfirmed),
		},
		{
			name: "marketing word discount",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "Hello {{1}}, get a 20% discount at {{2}} on {{3}} at {{4}} with {{5}}!",
			},
			examples: defaultTemplateSampleValues(EventAppointmentConfirmed),
		},
		{
			name: "marketing word free",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "Hello {{1}}, free consultation at {{2}} on {{3}} at {{4}} with {{5}}.",
			},
			examples: defaultTemplateSampleValues(EventAppointmentConfirmed),
		},
		{
			name: "emoji rejected",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "Hello {{1}}, your appointment at {{2}} on {{3}} at {{4}} with {{5}} is ready 🎉.",
			},
			examples: defaultTemplateSampleValues(EventAppointmentConfirmed),
		},
		{
			name: "example count mismatch",
			tpl: NotificationTemplate{
				EventType: EventAppointmentConfirmed,
				Language:  "en",
				Body:      "Hello {{1}}, your appointment at {{2}} on {{3}} at {{4}} with {{5}} is confirmed.",
			},
			examples: []string{"only-one"},
		},
	}

	for _, tc := range badCases {
		if err := lintTemplateForMetaSubmission(tc.tpl, tc.examples); err == nil {
			t.Fatalf("expected lint failure for %s, got nil", tc.name)
		}
	}
}

func TestWhatsAppTemplateLifecycleMockedMeta(t *testing.T) {
	app, tenant, adminTok, viewerTok := setupWhatsAppTemplateTestEnv(t)

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	var (
		mu             sync.Mutex
		submittedNames []string
		metaStatus     = "PENDING"
		metaCategory   = "UTILITY"
		metaRejected   = ""
		metaCalls      []string
	)

	mockMeta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		metaCalls = append(metaCalls, r.Method+" "+r.URL.Path)

		if got := r.Header.Get("Authorization"); got != "Bearer EAA-super-secret-meta-token-xyz99" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/waba_12345") {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":   "waba_12345",
				"name": "WA Template Clinic WABA",
			})
			return
		}
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/waba_12345/message_templates") {
			var reqBody map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			if n, ok := reqBody["name"].(string); ok {
				submittedNames = append(submittedNames, n)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":       "meta_tpl_1001",
				"status":   metaStatus,
				"category": metaCategory,
			})
			return
		}
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/meta_tpl_1001") {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":          metaStatus,
				"category":        metaCategory,
				"rejected_reason": metaRejected,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockMeta.Close()

	origBase := metaGraphAPIBaseURL
	metaGraphAPIBaseURL = mockMeta.URL
	defer func() { metaGraphAPIBaseURL = origBase }()

	// 1. Permission matrix: viewer blocked from settings.manage template routes
	for _, ep := range []struct {
		method string
		path   string
	}{
		{"POST", "/t/" + tenant.Slug + "/admin/whatsapp/test"},
		{"POST", "/t/" + tenant.Slug + "/admin/notification-templates/refresh"},
	} {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		req.Header.Set("Authorization", "Bearer "+viewerTok)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("viewer req %s err: %v", ep.path, err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for viewer on %s, got %d", ep.path, resp.StatusCode)
		}
	}

	// 2. Test Connection succeeds and does not expose token
	reqTest := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/whatsapp/test", nil)
	reqTest.Header.Set("Authorization", "Bearer "+adminTok)
	respTest, err := app.Test(reqTest)
	if err != nil {
		t.Fatalf("test conn err: %v", err)
	}
	if respTest.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 test conn, got %d", respTest.StatusCode)
	}
	var connOut map[string]interface{}
	_ = json.NewDecoder(respTest.Body).Decode(&connOut)
	if connOut["status"] != "connected" || connOut["waba_name"] != "WA Template Clinic WABA" {
		t.Fatalf("unexpected connection response: %+v", connOut)
	}

	// Verify /admin/settings returns masked token only
	reqSettings := httptest.NewRequest("GET", "/t/"+tenant.Slug+"/admin/settings", nil)
	reqSettings.Header.Set("Authorization", "Bearer "+adminTok)
	respSettings, _ := app.Test(reqSettings)
	var settingsMap map[string]interface{}
	_ = json.NewDecoder(respSettings.Body).Decode(&settingsMap)
	if settingsMap["whatsapp_access_token_configured"] != true {
		t.Fatalf("expected whatsapp_access_token_configured=true, got %+v", settingsMap["whatsapp_access_token_configured"])
	}
	settingsRaw, _ := json.Marshal(settingsMap)
	if strings.Contains(string(settingsRaw), "EAA-super-secret") {
		t.Fatalf("settings leaked raw WhatsApp access token: %s", string(settingsRaw))
	}

	// 3. Swahili gate blocks submit before native review
	var swTpl NotificationTemplate
	if err := db.Where("tenant_id = ? AND event_type = ? AND language = ?", tenant.ID, EventAppointmentConfirmed, "sw").First(&swTpl).Error; err != nil {
		t.Fatalf("load sw tpl: %v", err)
	}
	if !swTpl.NeedsNativeReview {
		t.Fatalf("expected Swahili template to start with NeedsNativeReview=true")
	}

	swIDStr := strconv.FormatUint(uint64(swTpl.ID), 10)
	reqSubSwBlocked := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/"+swIDStr+"/submit", nil)
	reqSubSwBlocked.Header.Set("Authorization", "Bearer "+adminTok)
	respSubSwBlocked, _ := app.Test(reqSubSwBlocked)
	if respSubSwBlocked.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when Swahili template unreviewed, got %d", respSubSwBlocked.StatusCode)
	}

	// Review Swahili template -> cleared + audit-logged
	reqRev := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/"+swIDStr+"/review", bytes.NewBufferString(`{"reviewed":true}`))
	reqRev.Header.Set("Content-Type", "application/json")
	reqRev.Header.Set("Authorization", "Bearer "+adminTok)
	respRev, _ := app.Test(reqRev)
	if respRev.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for review, got %d", respRev.StatusCode)
	}
	var auditCount int64
	db.Model(&AuditLog{}).Where("tenant_id = ? AND action = ?", tenant.ID, "review_swahili_template").Count(&auditCount)
	if auditCount != 1 {
		t.Fatalf("expected review_swahili_template audit entry, got %d", auditCount)
	}

	// Submit Swahili template -> PENDING, v1
	reqSubSw := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/"+swIDStr+"/submit", nil)
	reqSubSw.Header.Set("Authorization", "Bearer "+adminTok)
	respSubSw, _ := app.Test(reqSubSw)
	if respSubSw.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 submit after review, got %d", respSubSw.StatusCode)
	}
	var submittedSw NotificationTemplate
	_ = json.NewDecoder(respSubSw.Body).Decode(&submittedSw)
	if submittedSw.WhatsAppStatus != "PENDING" || submittedSw.WhatsAppTemplateName != "booka_appointment_confirmed_sw_v1" {
		t.Fatalf("unexpected submitted sw template: status=%s name=%s", submittedSw.WhatsAppStatus, submittedSw.WhatsAppTemplateName)
	}

	// Duplicate submit while PENDING blocked with 409 Conflict
	reqDup := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/"+swIDStr+"/submit", nil)
	reqDup.Header.Set("Authorization", "Bearer "+adminTok)
	respDup, _ := app.Test(reqDup)
	if respDup.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 duplicate submit prevention, got %d", respDup.StatusCode)
	}

	// 4. Polling transitions PENDING -> REJECTED with rejection reason
	mu.Lock()
	metaStatus = "REJECTED"
	metaRejected = "INVALID_FORMAT"
	mu.Unlock()

	syncNonFinalMetaTemplates()
	_ = db.First(&swTpl, swTpl.ID).Error
	if swTpl.WhatsAppStatus != "REJECTED" || swTpl.RejectionReason != "INVALID_FORMAT" {
		t.Fatalf("expected REJECTED with reason after sync, got status=%s reason=%s", swTpl.WhatsAppStatus, swTpl.RejectionReason)
	}

	// Resubmit after rejection bumps version to v2!
	mu.Lock()
	metaStatus = "PENDING"
	metaCategory = "MARKETING"
	metaRejected = ""
	mu.Unlock()

	reqResub := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/"+swIDStr+"/submit", nil)
	reqResub.Header.Set("Authorization", "Bearer "+adminTok)
	respResub, _ := app.Test(reqResub)
	if respResub.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 resubmit after rejection, got %d", respResub.StatusCode)
	}
	var resubSw NotificationTemplate
	_ = json.NewDecoder(respResub.Body).Decode(&resubSw)
	if resubSw.TemplateVersion != 2 || resubSw.WhatsAppTemplateName != "booka_appointment_confirmed_sw_v2" || !resubSw.CategoryMismatch {
		t.Fatalf("expected v2 + CategoryMismatch=true, got ver=%d name=%s mismatch=%v", resubSw.TemplateVersion, resubSw.WhatsAppTemplateName, resubSw.CategoryMismatch)
	}

	// 5. Polling updates to APPROVED, but CategoryMismatch blocks CanSendTemplate until accepted
	mu.Lock()
	metaStatus = "APPROVED"
	mu.Unlock()
	reqRefreshAll := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/refresh", nil)
	reqRefreshAll.Header.Set("Authorization", "Bearer "+adminTok)
	respRefreshAll, _ := app.Test(reqRefreshAll)
	if respRefreshAll.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 refresh all, got %d", respRefreshAll.StatusCode)
	}
	sender := &metaAndChatwootTemplateSender{}
	if sender.CanSendTemplate(tenant, EventAppointmentConfirmed, "sw") {
		t.Fatalf("expected CanSendTemplate=false when CategoryMismatch=true and CategoryAccepted=false")
	}

	reqAccept := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-templates/"+swIDStr+"/accept-category", nil)
	reqAccept.Header.Set("Authorization", "Bearer "+adminTok)
	respAccept, _ := app.Test(reqAccept)
	if respAccept.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 accept-category, got %d", respAccept.StatusCode)
	}
	if !sender.CanSendTemplate(tenant, EventAppointmentConfirmed, "sw") {
		t.Fatalf("expected CanSendTemplate=true after accepting category mismatch")
	}

	// 6. Optional Meta webhook updates status cleanly with HMAC verification
	t.Setenv("META_TEMPLATE_WEBHOOK_ENABLED", "true")
	t.Setenv("META_APP_SECRET", "app-secret-hmac")
	hookBody := []byte(`{"entry":[{"id":"waba_12345","changes":[{"field":"message_template_status_update","value":{"event":"PAUSED","message_template_id":"meta_tpl_1001","reason":"QUALITY_SCORE"}}]}]}`)
	mac := hmac.New(sha256.New, []byte("app-secret-hmac"))
	mac.Write(hookBody)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	reqHook := httptest.NewRequest("POST", "/webhooks/meta/whatsapp", bytes.NewReader(hookBody))
	reqHook.Header.Set("X-Hub-Signature-256", sig)
	respHook, _ := app.Test(reqHook)
	if respHook.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 webhook, got %d", respHook.StatusCode)
	}
	_ = db.First(&swTpl, swTpl.ID).Error
	if swTpl.WhatsAppStatus != "PAUSED" {
		t.Fatalf("expected PAUSED from webhook, got %s", swTpl.WhatsAppStatus)
	}

	if strings.Contains(logBuf.String(), "EAA-super-secret") {
		t.Fatalf("logs leaked WhatsApp access token")
	}
	_ = metaCalls
	_ = submittedNames
}

func TestWhatsAppTemplateSenderChatwootAndMetaFallback(t *testing.T) {
	_, tenant, _, _ := setupWhatsAppTemplateTestEnv(t)

	var enTpl NotificationTemplate
	if err := db.Where("tenant_id = ? AND event_type = ? AND language = ?", tenant.ID, EventAppointmentConfirmed, "en").First(&enTpl).Error; err != nil {
		t.Fatalf("load en tpl: %v", err)
	}
	enTpl.WhatsAppTemplateID = "meta_en_1"
	enTpl.WhatsAppTemplateName = "booka_appointment_confirmed_en_v1"
	enTpl.WhatsAppStatus = "APPROVED"
	enTpl.WhatsAppCategory = "UTILITY"
	if err := db.Save(&enTpl).Error; err != nil {
		t.Fatalf("save en tpl: %v", err)
	}

	var cwCalled, metaCalled int
	mockChatwoot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cwCalled++
		var payload map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		tp, ok := payload["template_params"].(map[string]interface{})
		if !ok || tp["name"] != "booka_appointment_confirmed_en_v1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]int{"id": 991})
	}))
	defer mockChatwoot.Close()

	mockMeta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		metaCalled++
		if !strings.HasSuffix(r.URL.Path, "/phone_98765/messages") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"messages": []map[string]string{{"id": "wamid.HBgLMjU0NzAw"}},
		})
	}))
	defer mockMeta.Close()

	origMetaBase := metaGraphAPIBaseURL
	metaGraphAPIBaseURL = mockMeta.URL
	defer func() { metaGraphAPIBaseURL = origMetaBase }()

	tenant.ChatwootBaseURL = mockChatwoot.URL
	db.Save(&tenant)

	convID := 42
	ap := &Appointment{
		ID:                     101,
		TenantID:               tenant.ID,
		PatientName:            "Amina",
		PatientPhone:           "+254712345678",
		ChatwootConversationID: &convID,
	}
	sender := &metaAndChatwootTemplateSender{}
	vars := []string{"Amina", "Clinic", "2026-12-20", "10:00", "Dr. Kim"}

	// Case 1: Chatwoot preferred when conversation ID exists
	ref1, err := sender.SendTemplate(tenant, ap, enTpl, vars)
	if err != nil {
		t.Fatalf("expected chatwoot template send success, got %v", err)
	}
	if ref1 != "cw-tpl:991" || cwCalled != 1 || metaCalled != 0 {
		t.Fatalf("expected cw-tpl:991 via chatwoot only, got ref=%s cw=%d meta=%d", ref1, cwCalled, metaCalled)
	}

	// Case 2: No Chatwoot conversation ID -> direct Meta Cloud API /messages
	apNoConv := &Appointment{
		ID:           102,
		TenantID:     tenant.ID,
		PatientName:  "John",
		PatientPhone: "+254722111222",
	}
	ref2, err := sender.SendTemplate(tenant, apNoConv, enTpl, vars)
	if err != nil {
		t.Fatalf("expected meta direct send success, got %v", err)
	}
	if ref2 != "wamid.HBgLMjU0NzAw" || metaCalled != 1 {
		t.Fatalf("expected Meta message id wamid.HBgLMjU0NzAw, got %s (metaCalled=%d)", ref2, metaCalled)
	}
}
