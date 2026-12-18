package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
)

const defaultMetaGraphAPIVersion = "v24.0"

var (
	metaGraphAPIBaseURL = "https://graph.facebook.com"
	metaHTTPClient      = &http.Client{Timeout: 15 * time.Second}

	marketingWordsRegex = regexp.MustCompile(`(?i)\b(offer|offers|discount|discounts|promo|promotion|free|limited time)\b`)
	adjacentVarsRegex   = regexp.MustCompile(`\{\{\d+\}\}\s*\{\{\d+\}\}`)
)

func resolveMetaGraphVersion() string {
	if v := strings.TrimSpace(os.Getenv("META_GRAPH_API_VERSION")); v != "" {
		return v
	}
	return defaultMetaGraphAPIVersion
}

func resolveTenantWhatsAppCloudCredentials(tenant Tenant) (wabaID, phoneID, token string) {
	wabaID = strings.TrimSpace(tenant.WhatsAppWABAID)
	phoneID = strings.TrimSpace(tenant.WhatsAppPhoneNumberID)
	token = strings.TrimSpace(decryptSecretOrPlaintext(tenant.WhatsAppAccessToken))
	return wabaID, phoneID, token
}

func defaultTemplateSampleValues(eventType string) []string {
	switch eventType {
	case EventAppointmentConfirmed:
		return []string{"Amina", "Kilimani Clinic", "2026-12-20", "10:30", "Dr. Kim"}
	case EventBookingUnconfirmed:
		return []string{"Amina", "Kilimani Clinic", "2026-12-20", "10:30", "https://www.booka.co.ke/book/kilimani", "+254700000000"}
	case EventAppointmentRescheduled:
		return []string{"Amina", "Kilimani Clinic", "2026-12-21", "11:00", "Dr. Kim", "+254700000000"}
	case EventAppointmentCancelledClinic:
		return []string{"Amina", "Kilimani Clinic", "2026-12-20", "10:30", "https://www.booka.co.ke/book/kilimani", "+254700000000"}
	case EventDoctorUnavailable:
		return []string{"Amina", "Dr. Kim", "2026-12-20", "10:30", "Kilimani Clinic", "https://www.booka.co.ke/book/kilimani", "+254700000000"}
	case EventDoctorChanged:
		return []string{"Amina", "2026-12-20", "10:30", "Kilimani Clinic", "Dr. Mercy", "+254700000000"}
	case EventBulkNotice:
		return []string{"Amina", "Kilimani Clinic", "2026-12-20", "10:30", "Clinic hours shifted slightly.", "+254700000000"}
	default:
		return nil
	}
}

func containsEmojiRune(s string) bool {
	for _, r := range s {
		if (r >= 0x1F300 && r <= 0x1FAFF) ||
			(r >= 0x2600 && r <= 0x27BF) ||
			(r >= 0x1F000 && r <= 0x1F2FF) ||
			unicode.Is(unicode.So, r) {
			return true
		}
	}
	return false
}

// lintTemplateForMetaSubmission validates Meta UTILITY template formatting guardrails before API submission.
func lintTemplateForMetaSubmission(tpl NotificationTemplate, examples []string) error {
	lang := strings.ToLower(strings.TrimSpace(tpl.Language))
	if lang != "en" && lang != "sw" {
		return fmt.Errorf("unsupported template language %q; only en and sw are allowed", tpl.Language)
	}
	clean := strings.TrimSpace(tpl.Body)
	if err := validateTemplateBodyPlaceholders(tpl.EventType, clean); err != nil {
		return err
	}
	expected := expectedTemplateParamCount(tpl.EventType)
	if len(examples) != expected {
		return fmt.Errorf("example values count (%d) does not match template variable count (%d)", len(examples), expected)
	}
	if strings.HasPrefix(clean, "{{") {
		return errors.New("template body cannot start with a variable placeholder")
	}
	if strings.HasSuffix(clean, "}}") {
		return errors.New("template body cannot end directly with a variable placeholder")
	}
	if adjacentVarsRegex.MatchString(clean) {
		return errors.New("template body cannot contain adjacent variable placeholders")
	}
	if m := marketingWordsRegex.FindString(clean); m != "" {
		return fmt.Errorf("utility template cannot contain marketing term %q", m)
	}
	if containsEmojiRune(clean) {
		return errors.New("utility template cannot contain emojis or symbol pictographs")
	}
	return nil
}

func nextTemplateVersionName(tpl *NotificationTemplate) string {
	ver := tpl.TemplateVersion
	if ver < 1 {
		ver = 1
	}
	return fmt.Sprintf("booka_%s_%s_v%d", tpl.EventType, tpl.Language, ver)
}

func normalizeMetaStatus(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PENDING", "IN_APPEAL":
		return "PENDING"
	case "APPROVED":
		return "APPROVED"
	case "REJECTED":
		return "REJECTED"
	case "PAUSED":
		return "PAUSED"
	case "DISABLED":
		return "DISABLED"
	default:
		if strings.EqualFold(strings.TrimSpace(raw), TemplateWAStatusDraft) {
			return TemplateWAStatusDraft
		}
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func testWhatsAppCloudConnectionHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}
	wabaID, phoneID, token := resolveTenantWhatsAppCloudCredentials(tenant)
	if wabaID == "" || token == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "WABA ID and Access Token must be configured before testing")
	}

	ver := resolveMetaGraphVersion()
	apiURL := fmt.Sprintf("%s/%s/%s?fields=id,name", strings.TrimRight(metaGraphAPIBaseURL, "/"), ver, wabaID)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to prepare Meta request")
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := metaHTTPClient.Do(req)
	if err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, "Failed to reach Meta Graph API")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Meta Graph API returned HTTP %d", resp.StatusCode))
	}

	var wabaResp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&wabaResp)

	return c.JSON(fiber.Map{
		"status":          "connected",
		"waba_id":         wabaResp.ID,
		"waba_name":       wabaResp.Name,
		"phone_number_id": phoneID,
		"graph_version":   ver,
	})
}

func reviewSwahiliTemplateHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	tplID := c.Params("id")

	var tpl NotificationTemplate
	if err := db.Where("id = ? AND tenant_id = ?", tplID, tenantID).First(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "template not found")
	}
	var body struct {
		Reviewed bool `json:"reviewed"`
	}
	if err := c.BodyParser(&body); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if !body.Reviewed {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reviewed=true confirmation is required")
	}
	now := time.Now().UTC()
	uid := userID
	tpl.NeedsNativeReview = false
	tpl.ReviewedByUserID = &uid
	tpl.ReviewedAt = &now
	tpl.UpdatedAt = now
	if err := db.Save(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to record review")
	}
	recordAuditLog(userID, role, tenantID, "review_swahili_template", "notification_template", tpl.ID, c.IP())
	return c.JSON(tpl)
}

func acceptTemplateCategoryMismatchHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	tplID := c.Params("id")

	var tpl NotificationTemplate
	if err := db.Where("id = ? AND tenant_id = ?", tplID, tenantID).First(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "template not found")
	}
	tpl.CategoryAccepted = true
	tpl.UpdatedAt = time.Now().UTC()
	if err := db.Save(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to accept template category")
	}
	recordAuditLog(userID, role, tenantID, "accept_template_category", "notification_template", tpl.ID, c.IP())
	return c.JSON(tpl)
}

func submitWhatsAppTemplateHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	tplID := c.Params("id")

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}
	var tpl NotificationTemplate
	if err := db.Where("id = ? AND tenant_id = ?", tplID, tenantID).First(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "template not found")
	}

	if tpl.Language == "sw" && tpl.NeedsNativeReview {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "Swahili templates must be reviewed by a native Swahili speaker before submission")
	}

	examples := defaultTemplateSampleValues(tpl.EventType)
	if err := lintTemplateForMetaSubmission(tpl, examples); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, err.Error())
	}

	wabaID, _, token := resolveTenantWhatsAppCloudCredentials(tenant)
	if wabaID == "" || token == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "Configure Meta WABA ID and Access Token before submitting templates")
	}

	// Duplicate-name prevention & resubmit versioning:
	// Never submit a duplicate active/pending name; bump v<n+1> when resubmitting a previously created template.
	if tpl.WhatsAppTemplateID != "" {
		if tpl.WhatsAppStatus == "PENDING" || tpl.WhatsAppStatus == TemplateWAStatusSubmitted || tpl.WhatsAppStatus == "APPROVED" {
			return sendError(c, fiber.StatusConflict, ErrCodeValidationError, "template name is already submitted or approved; edit the template to create a new version")
		}
		if tpl.TemplateVersion < 1 {
			tpl.TemplateVersion = 1
		}
		tpl.TemplateVersion++
		tpl.WhatsAppTemplateID = ""
	}
	if tpl.TemplateVersion < 1 {
		tpl.TemplateVersion = 1
	}
	tplName := nextTemplateVersionName(&tpl)
	var dupCount int64
	db.Model(&NotificationTemplate{}).
		Where("tenant_id = ? AND id <> ? AND whats_app_template_name = ? AND COALESCE(whats_app_template_id, '') <> ''", tenantID, tpl.ID, tplName).
		Count(&dupCount)
	if dupCount > 0 {
		tpl.TemplateVersion++
		tplName = nextTemplateVersionName(&tpl)
	}
	tpl.WhatsAppTemplateName = tplName

	payload := map[string]interface{}{
		"name":             tplName,
		"language":         tpl.Language,
		"category":         "UTILITY",
		"parameter_format": "POSITIONAL",
		"components": []map[string]interface{}{
			{
				"type": "BODY",
				"text": tpl.Body,
				"example": map[string]interface{}{
					"body_text": [][]string{examples},
				},
			},
		},
	}
	reqBytes, _ := json.Marshal(payload)

	ver := resolveMetaGraphVersion()
	apiURL := fmt.Sprintf("%s/%s/%s/message_templates", strings.TrimRight(metaGraphAPIBaseURL, "/"), ver, wabaID)
	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(reqBytes))
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to prepare Meta submission")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := metaHTTPClient.Do(req)
	if err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, "Failed to reach Meta Graph API")
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Meta template submission rejected (HTTP %d)", resp.StatusCode))
	}

	var metaResp struct {
		ID              string `json:"id"`
		Status          string `json:"status"`
		Category        string `json:"category"`
		RejectedReason  string `json:"rejected_reason"`
	}
	_ = json.Unmarshal(respBytes, &metaResp)

	status := normalizeMetaStatus(metaResp.Status)
	if status == "" || status == TemplateWAStatusDraft {
		status = "PENDING"
	}
	cat := strings.ToUpper(strings.TrimSpace(metaResp.Category))
	if cat == "" {
		cat = "UTILITY"
	}

	tpl.WhatsAppTemplateID = strings.TrimSpace(metaResp.ID)
	tpl.WhatsAppStatus = status
	tpl.WhatsAppCategory = cat
	tpl.CategoryMismatch = cat != "UTILITY"
	if tpl.CategoryMismatch {
		tpl.CategoryAccepted = false
	}
	tpl.RejectionReason = strings.TrimSpace(metaResp.RejectedReason)
	tpl.UpdatedAt = time.Now().UTC()

	if err := db.Save(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to store template status")
	}

	recordAuditLog(userID, role, tenantID, "submit_whatsapp_template", "notification_template", tpl.ID, c.IP())
	return c.JSON(tpl)
}

func fetchMetaTemplateStatus(tenant Tenant, tpl *NotificationTemplate) error {
	if tpl == nil || strings.TrimSpace(tpl.WhatsAppTemplateID) == "" {
		return nil
	}
	_, _, token := resolveTenantWhatsAppCloudCredentials(tenant)
	if token == "" {
		return errors.New("missing Meta access token")
	}
	ver := resolveMetaGraphVersion()
	apiURL := fmt.Sprintf("%s/%s/%s?fields=status,category,rejected_reason", strings.TrimRight(metaGraphAPIBaseURL, "/"), ver, tpl.WhatsAppTemplateID)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := metaHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Meta status poll HTTP %d", resp.StatusCode)
	}
	var res struct {
		Status         string `json:"status"`
		Category       string `json:"category"`
		RejectedReason string `json:"rejected_reason"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return err
	}
	prevStatus := tpl.WhatsAppStatus
	if st := normalizeMetaStatus(res.Status); st != "" {
		tpl.WhatsAppStatus = st
	}
	if cat := strings.ToUpper(strings.TrimSpace(res.Category)); cat != "" {
		tpl.WhatsAppCategory = cat
		tpl.CategoryMismatch = cat != "UTILITY"
	}
	tpl.RejectionReason = strings.TrimSpace(res.RejectedReason)
	tpl.UpdatedAt = time.Now().UTC()
	if err := db.Save(tpl).Error; err != nil {
		return err
	}
	if tpl.WhatsAppStatus != prevStatus {
		if tpl.WhatsAppStatus == "APPROVED" {
			RecordSystemCRMActivity(tenant.ID, "system_template_approved", fmt.Sprintf("WhatsApp template approved (%s/%s)", tpl.EventType, tpl.Language), nil)
		} else if tpl.WhatsAppStatus == "REJECTED" {
			RecordSystemCRMActivity(tenant.ID, "system_template_rejected", fmt.Sprintf("WhatsApp template rejected (%s/%s)", tpl.EventType, tpl.Language), nil)
		}
	}
	return nil
}

func refreshSingleWhatsAppTemplateHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	tplID := c.Params("id")

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}
	var tpl NotificationTemplate
	if err := db.Where("id = ? AND tenant_id = ?", tplID, tenantID).First(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "template not found")
	}
	if strings.TrimSpace(tpl.WhatsAppTemplateID) == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "template has not been submitted to Meta yet")
	}
	if err := fetchMetaTemplateStatus(tenant, &tpl); err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, err.Error())
	}
	return c.JSON(tpl)
}

func refreshAllTenantWhatsAppTemplatesHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}
	var tpls []NotificationTemplate
	_ = db.Where("tenant_id = ? AND COALESCE(whats_app_template_id, '') <> ''", tenantID).Find(&tpls).Error
	updated := 0
	for i := range tpls {
		if err := fetchMetaTemplateStatus(tenant, &tpls[i]); err == nil {
			updated++
		}
	}
	return c.JSON(fiber.Map{"refreshed": updated})
}

// syncNonFinalMetaTemplates polls every non-final template across tenants (every 15 minutes).
func syncNonFinalMetaTemplates() {
	if db == nil {
		return
	}
	started := time.Now().UTC()
	var tpls []NotificationTemplate
	if err := db.Where("COALESCE(whats_app_template_id, '') <> '' AND whats_app_status IN ?", []string{"PENDING", TemplateWAStatusSubmitted}).
		Find(&tpls).Error; err != nil {
		RecordJobRun("whatsapp_template_sync", started, time.Now().UTC(), "error", "QUERY_FAILED", 0)
		return
	}
	tenants := make(map[uint]Tenant)
	synced := 0
	for i := range tpls {
		t, ok := tenants[tpls[i].TenantID]
		if !ok {
			if err := db.First(&t, tpls[i].TenantID).Error; err != nil {
				continue
			}
			tenants[tpls[i].TenantID] = t
		}
		if err := fetchMetaTemplateStatus(t, &tpls[i]); err == nil {
			synced++
		}
	}
	RecordJobRun("whatsapp_template_sync", started, time.Now().UTC(), "ok", "", synced)
}

func startWhatsAppTemplateSyncWorker() {
	go func() {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			syncNonFinalMetaTemplates()
			<-ticker.C
		}
	}()
}

// metaTemplateStatusWebhookHandler optionally processes Meta message_template_status_update callbacks when META_TEMPLATE_WEBHOOK_ENABLED=true.
func metaTemplateStatusWebhookHandler(c *fiber.Ctx) error {
	if !envBool("META_TEMPLATE_WEBHOOK_ENABLED", false) {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "not enabled")
	}
	if c.Method() == "GET" {
		mode := c.Query("hub.mode")
		tok := c.Query("hub.verify_token")
		challenge := c.Query("hub.challenge")
		expected := strings.TrimSpace(os.Getenv("META_WEBHOOK_VERIFY_TOKEN"))
		if mode == "subscribe" && expected != "" && tok == expected {
			return c.SendString(challenge)
		}
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "invalid verify token")
	}

	rawBody := c.Body()
	if appSec := strings.TrimSpace(os.Getenv("META_APP_SECRET")); appSec != "" {
		sig := strings.TrimPrefix(strings.TrimSpace(c.Get("X-Hub-Signature-256")), "sha256=")
		mac := hmac.New(sha256.New, []byte(appSec))
		mac.Write(rawBody)
		expected := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(strings.ToLower(expected))) {
			return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "invalid signature")
		}
	}

	var payload struct {
		Entry []struct {
			ID      string `json:"id"`
			Changes []struct {
				Field string `json:"field"`
				Value struct {
					Event    string      `json:"event"`
					ID       interface{} `json:"message_template_id"`
					Name     string      `json:"message_template_name"`
					Language string      `json:"message_template_language"`
					Reason   string      `json:"reason"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid payload")
	}

	for _, e := range payload.Entry {
		for _, ch := range e.Changes {
			if ch.Field != "message_template_status_update" {
				continue
			}
			tplIDStr := fmt.Sprintf("%v", ch.Value.ID)
			if tplIDStr == "" || tplIDStr == "<nil>" {
				continue
			}
			status := normalizeMetaStatus(ch.Value.Event)
			if status == "" {
				continue
			}
			updates := map[string]interface{}{
				"whats_app_status": status,
				"updated_at":       time.Now().UTC(),
			}
			if strings.TrimSpace(ch.Value.Reason) != "" {
				updates["rejection_reason"] = strings.TrimSpace(ch.Value.Reason)
			}
			var tpls []NotificationTemplate
			_ = db.Where("whats_app_template_id = ?", tplIDStr).Find(&tpls).Error
			_ = db.Model(&NotificationTemplate{}).Where("whats_app_template_id = ?", tplIDStr).Updates(updates).Error
			for _, tp := range tpls {
				if status == "APPROVED" {
					RecordSystemCRMActivity(tp.TenantID, "system_template_approved", fmt.Sprintf("WhatsApp template approved (%s/%s)", tp.EventType, tp.Language), nil)
				} else if status == "REJECTED" {
					RecordSystemCRMActivity(tp.TenantID, "system_template_rejected", fmt.Sprintf("WhatsApp template rejected (%s/%s)", tp.EventType, tp.Language), nil)
				}
			}
		}
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

// --- Part 3.6 WhatsAppTemplateSender Implementation (Chatwoot preference -> Cloud API fallback) ---

type metaAndChatwootTemplateSender struct{}

func init() {
	whatsAppTemplateSender = &metaAndChatwootTemplateSender{}
}

func findApprovedUtilityTemplate(tenantID uint, eventType, lang string) (NotificationTemplate, bool) {
	if db == nil {
		return NotificationTemplate{}, false
	}
	var tpl NotificationTemplate
	if err := db.Where("tenant_id = ? AND event_type = ? AND language = ?", tenantID, eventType, lang).First(&tpl).Error; err != nil {
		return NotificationTemplate{}, false
	}
	if !tpl.Enabled {
		return NotificationTemplate{}, false
	}
	if normalizeMetaStatus(tpl.WhatsAppStatus) != "APPROVED" {
		return NotificationTemplate{}, false
	}
	if tpl.CategoryMismatch && !tpl.CategoryAccepted {
		return NotificationTemplate{}, false
	}
	if strings.TrimSpace(tpl.WhatsAppTemplateName) == "" {
		return NotificationTemplate{}, false
	}
	return tpl, true
}

func (s *metaAndChatwootTemplateSender) CanSendTemplate(tenant Tenant, eventType, language string) bool {
	if _, ok := findApprovedUtilityTemplate(tenant.ID, eventType, language); !ok {
		return false
	}
	if hasChatwootDeliveryCredentials(tenant) {
		return true
	}
	_, phoneID, token := resolveTenantWhatsAppCloudCredentials(tenant)
	return phoneID != "" && token != ""
}

func (s *metaAndChatwootTemplateSender) SendTemplate(tenant Tenant, ap *Appointment, tpl NotificationTemplate, vars []string) (string, error) {
	approved, ok := findApprovedUtilityTemplate(tenant.ID, tpl.EventType, tpl.Language)
	if !ok {
		return "", &permanentNotificationError{code: "TEMPLATE_NOT_APPROVED", msg: "approved UTILITY template is required"}
	}

	// Path 1: Prefer Chatwoot conversation template_params when conversation & credentials exist (keeps inbox history).
	if ap != nil && ap.ChatwootConversationID != nil && *ap.ChatwootConversationID > 0 && hasChatwootDeliveryCredentials(tenant) {
		cwRef, cwErr := sendChatwootTemplateMessage(tenant, *ap.ChatwootConversationID, approved, vars)
		if cwErr == nil {
			return cwRef, nil
		}
		log.Printf("[WA TEMPLATE] Chatwoot template send fallback check tenant_id=%d appt_id=%d err=%v", tenant.ID, ap.ID, cwErr)
	}

	// Path 2: Send directly through Meta WhatsApp Cloud API /{phone_number_id}/messages
	_, phoneID, token := resolveTenantWhatsAppCloudCredentials(tenant)
	if phoneID == "" || token == "" {
		return "", &permanentNotificationError{code: "CLOUD_API_NOT_CONFIGURED", msg: "WhatsApp Cloud API phone_number_id or access_token missing"}
	}
	if ap == nil || strings.TrimSpace(ap.PatientPhone) == "" {
		return "", &permanentNotificationError{code: "MISSING_PHONE", msg: "recipient phone missing"}
	}
	return sendMetaCloudTemplateMessage(phoneID, token, ap.PatientPhone, approved, vars)
}

func sendChatwootTemplateMessage(tenant Tenant, convID int, tpl NotificationTemplate, vars []string) (string, error) {
	baseURL := strings.TrimRight(tenant.ChatwootBaseURL, "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(getEnv("CHATWOOT_BASE_URL", "https://app.chatwoot.com"), "/")
	}
	apiToken := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootAPIToken))
	if apiToken == "" {
		apiToken = strings.TrimSpace(os.Getenv("CHATWOOT_API_TOKEN"))
	}
	if baseURL == "" || apiToken == "" || tenant.ChatwootAccountID == 0 || convID == 0 {
		return "", &permanentNotificationError{code: "MISSING_CHATWOOT_CREDENTIALS", msg: "missing Chatwoot credentials"}
	}

	bodyParams := make(map[string]string, len(vars))
	for i, v := range vars {
		bodyParams[strconv.Itoa(i+1)] = v
	}
	category := strings.ToUpper(strings.TrimSpace(tpl.WhatsAppCategory))
	if category == "" {
		category = "UTILITY"
	}

	payload := map[string]interface{}{
		"content":      renderNotificationTemplateBody(tpl.Body, vars),
		"message_type": "outgoing",
		"private":      false,
		"template_params": map[string]interface{}{
			"name":     tpl.WhatsAppTemplateName,
			"category": category,
			"language": tpl.Language,
			"processed_params": map[string]interface{}{
				"body": bodyParams,
			},
		},
	}
	raw, _ := json.Marshal(payload)
	apiURL := fmt.Sprintf("%s/api/v1/accounts/%d/conversations/%d/messages", baseURL, tenant.ChatwootAccountID, convID)
	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api_access_token", apiToken)

	resp, err := chatwootHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("chatwoot template API HTTP %d", resp.StatusCode)
	}
	var out struct {
		ID int `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return fmt.Sprintf("cw-tpl:%d", out.ID), nil
}

func sendMetaCloudTemplateMessage(phoneNumberID, accessToken, toPhone string, tpl NotificationTemplate, vars []string) (string, error) {
	digits := normalizePhoneDigits(toPhone)
	if digits == "" {
		return "", &permanentNotificationError{code: "INVALID_PHONE", msg: "invalid recipient phone"}
	}
	params := make([]map[string]string, 0, len(vars))
	for _, v := range vars {
		params = append(params, map[string]string{"type": "text", "text": v})
	}
	payload := map[string]interface{}{
		"messaging_product": "whatsapp",
		"to":                digits,
		"type":              "template",
		"template": map[string]interface{}{
			"name":     tpl.WhatsAppTemplateName,
			"language": map[string]string{"code": tpl.Language},
			"components": []map[string]interface{}{
				{
					"type":       "BODY",
					"parameters": params,
				},
			},
		},
	}
	raw, _ := json.Marshal(payload)
	ver := resolveMetaGraphVersion()
	apiURL := fmt.Sprintf("%s/%s/%s/messages", strings.TrimRight(metaGraphAPIBaseURL, "/"), ver, phoneNumberID)
	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := metaHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == 400 || resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 {
			return "", &permanentNotificationError{
				code: fmt.Sprintf("META_HTTP_%d", resp.StatusCode),
				msg:  fmt.Sprintf("Meta Cloud API rejected message (HTTP %d)", resp.StatusCode),
			}
		}
		return "", fmt.Errorf("Meta Cloud API transient HTTP %d", resp.StatusCode)
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if len(out.Messages) > 0 && out.Messages[0].ID != "" {
		return out.Messages[0].ID, nil
	}
	return "meta-sent", nil
}
