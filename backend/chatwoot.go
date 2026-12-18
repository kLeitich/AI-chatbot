package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const (
	chatwootMaxWebhookBodyBytes = 256 * 1024
	chatwootSignatureMaxSkew    = 300 * time.Second
	chatwootRotationOverlap     = 24 * time.Hour
	appMetaChatwootDefaultKey   = "deployment_chatwoot_default"
)

var (
	chatwootAuditMu   sync.Mutex
	chatwootAuditLast = map[string]time.Time{}
	chatwootNowFunc   = time.Now
)

func generateChatwootSecretToken(numBytes int) (string, error) {
	if numBytes < 32 {
		numBytes = 32
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func maskChatwootSecret(val string) string {
	clean := strings.TrimSpace(val)
	if clean == "" {
		return ""
	}
	if len(clean) <= 4 {
		return "••••"
	}
	return "••••" + clean[len(clean)-4:]
}

func migrateChatwootWebhookSecurity(hasPreExistingTenants bool) {
	if db == nil {
		return
	}
	var existing AppMetadata
	if err := db.Where("key = ?", appMetaChatwootDefaultKey).First(&existing).Error; err == nil {
		return
	}

	mode := "enforce"
	if hasPreExistingTenants {
		mode = "log"
		_ = db.Model(&Tenant{}).
			Where("chatwoot_webhook_enforcement_mode IS NULL OR chatwoot_webhook_enforcement_mode = ''").
			Update("chatwoot_webhook_enforcement_mode", "log").Error
	} else {
		_ = db.Model(&Tenant{}).
			Where("chatwoot_webhook_enforcement_mode IS NULL OR chatwoot_webhook_enforcement_mode = ''").
			Update("chatwoot_webhook_enforcement_mode", "enforce").Error
	}

	_ = db.Create(&AppMetadata{
		Key:   appMetaChatwootDefaultKey,
		Value: mode,
	}).Error
}

func resolveChatwootEnforcementMode(tenant Tenant) string {
	if envMode := strings.ToLower(strings.TrimSpace(os.Getenv("CHATWOOT_WEBHOOK_ENFORCEMENT"))); envMode == "log" || envMode == "enforce" {
		return envMode
	}
	if tMode := strings.ToLower(strings.TrimSpace(tenant.ChatwootWebhookEnforcementMode)); tMode == "log" || tMode == "enforce" {
		return tMode
	}
	if db != nil {
		var meta AppMetadata
		if err := db.Where("key = ?", appMetaChatwootDefaultKey).First(&meta).Error; err == nil {
			if m := strings.ToLower(strings.TrimSpace(meta.Value)); m == "log" || m == "enforce" {
				return m
			}
		}
	}
	return "enforce"
}

func ensureTenantChatwootSecrets(tenant *Tenant, rotate bool) (revealedSecret, revealedToken string, changed bool, err error) {
	if tenant == nil {
		return "", "", false, fmt.Errorf("nil tenant")
	}
	now := chatwootNowFunc().UTC()

	needSecret := rotate || strings.TrimSpace(tenant.ChatwootWebhookSecret) == ""
	needToken := rotate || strings.TrimSpace(tenant.ChatwootWebhookToken) == ""
	if !needSecret && !needToken {
		return "", "", false, nil
	}

	if rotate || (strings.TrimSpace(tenant.ChatwootWebhookSecret) != "" && needSecret) || (strings.TrimSpace(tenant.ChatwootWebhookToken) != "" && needToken) {
		if prevSec := strings.TrimSpace(tenant.ChatwootWebhookSecret); prevSec != "" && needSecret {
			tenant.ChatwootWebhookPrevSecret = mustEncryptSecret(decryptSecretOrPlaintext(prevSec))
		}
		if prevTok := strings.TrimSpace(tenant.ChatwootWebhookToken); prevTok != "" && needToken {
			tenant.ChatwootWebhookPrevToken = mustEncryptSecret(decryptSecretOrPlaintext(prevTok))
		}
		if tenant.ChatwootWebhookPrevSecret != "" || tenant.ChatwootWebhookPrevToken != "" {
			exp := now.Add(chatwootRotationOverlap)
			tenant.ChatwootWebhookPrevExpiresAt = &exp
		}
	}

	if needSecret {
		sec, err := generateChatwootSecretToken(32)
		if err != nil {
			return "", "", false, err
		}
		encSec, encErr := encryptSecretStrict(sec)
		if encErr != nil {
			return "", "", false, encErr
		}
		tenant.ChatwootWebhookSecret = encSec
		revealedSecret = sec
		changed = true
	}
	if needToken {
		tok, err := generateChatwootSecretToken(32)
		if err != nil {
			return "", "", false, err
		}
		encTok, encErr := encryptSecretStrict(tok)
		if encErr != nil {
			return "", "", false, encErr
		}
		tenant.ChatwootWebhookToken = encTok
		revealedToken = tok
		changed = true
	}
	return revealedSecret, revealedToken, changed, nil
}

func countTenantUnsignedLast24h(tenantID uint, now time.Time) int64 {
	if db == nil || tenantID == 0 {
		return 0
	}
	var cnt int64
	cutoff := now.UTC().Add(-24 * time.Hour)
	_ = db.Model(&ChatwootUnsignedWebhookEvent{}).
		Where("tenant_id = ? AND received_at >= ?", tenantID, cutoff).
		Count(&cnt).Error
	return cnt
}

func isTenantChatwootWebhookNotSecured(tenant Tenant, unsignedLast24h int64) bool {
	if !tenant.ChatwootEnabled {
		return false
	}
	if strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootWebhookSecret)) == "" {
		return true
	}
	return unsignedLast24h > 0
}

func recordRateLimitedChatwootWebhookAudit(tenantID uint, ip string) {
	if db == nil {
		return
	}
	now := chatwootNowFunc().UTC()
	key := fmt.Sprintf("%d:%s", tenantID, ip)

	chatwootAuditMu.Lock()
	if last, ok := chatwootAuditLast[key]; ok && now.Sub(last) < 60*time.Second {
		chatwootAuditMu.Unlock()
		return
	}
	if len(chatwootAuditLast) > 2000 {
		cutoff := now.Add(-10 * time.Minute)
		for k, ts := range chatwootAuditLast {
			if ts.Before(cutoff) {
				delete(chatwootAuditLast, k)
			}
		}
	}
	chatwootAuditLast[key] = now
	chatwootAuditMu.Unlock()

	recordAuditLog(0, "webhook_security", tenantID, "webhook_rejected", "chatwoot_webhook", tenantID, ip)
}

func scrubChatwootLogString(msg string, secrets ...string) string {
	out := msg
	for _, s := range secrets {
		clean := strings.TrimSpace(s)
		if clean != "" {
			out = strings.ReplaceAll(out, clean, "[REDACTED]")
		}
	}
	return out
}

// ChatwootWebhookPayload represents incoming webhook payloads from Chatwoot
type ChatwootWebhookPayload struct {
	ID           int                  `json:"id"`
	Event        string               `json:"event"`
	MessageType  interface{}          `json:"message_type"` // Can be string ("incoming"/"outgoing") or int (0/1)
	Content      string               `json:"content"`
	Private      bool                 `json:"private"`
	Status       string               `json:"status"` // For conversation_status_changed / conversation_updated
	Conversation ChatwootConversation `json:"conversation"`
	Sender       ChatwootSender       `json:"sender"`
	Account      ChatwootAccount      `json:"account"`
	Inbox        ChatwootInbox        `json:"inbox"`
}

type ChatwootConversation struct {
	ID           int                 `json:"id"`
	AccountID    int                 `json:"account_id"`
	InboxID      int                 `json:"inbox_id"`
	Status       string              `json:"status"`
	ContactInbox struct {
		SourceID string `json:"source_id"` // WhatsApp phone number e.g. "+254712345678"
	} `json:"contact_inbox"`
}

type ChatwootSender struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phone_number"`
	Type        string `json:"type"` // "contact" or "user"
}

type ChatwootAccount struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type ChatwootInbox struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ChannelType string `json:"channel_type"`
}

var chatwootHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
}

// isIncomingMessage checks whether the message is from a customer/contact (not from our bot or staff)
func (p *ChatwootWebhookPayload) isIncomingMessage() bool {
	if p.Private {
		return false
	}
	if p.Sender.Type == "user" {
		return false
	}

	switch v := p.MessageType.(type) {
	case string:
		return strings.EqualFold(v, "incoming")
	case float64:
		return int(v) == 0
	case int:
		return v == 0
	default:
		return false
	}
}

// resolveTenantForChatwootWebhook identifies the exact healthcare provider from Chatwoot InboxID or URL slug
func resolveTenantForChatwootWebhook(inboxID, accountID int, urlSlug string) (Tenant, error) {
	var tenant Tenant

	// 1. Trusted inbox mapping (highest priority)
	if inboxID > 0 {
		if accountID > 0 {
			if err := db.Where("chatwoot_inbox_id = ? AND chatwoot_account_id = ?", inboxID, accountID).First(&tenant).Error; err == nil {
				if urlSlug != "" && tenant.Slug != urlSlug {
					return Tenant{}, fmt.Errorf("inbox mismatch: url tenant '%s' does not match inbox %d", urlSlug, inboxID)
				}
				return tenant, nil
			}
		}
		if err := db.Where("chatwoot_inbox_id = ?", inboxID).First(&tenant).Error; err == nil {
			if urlSlug != "" && tenant.Slug != urlSlug {
				return Tenant{}, fmt.Errorf("inbox mismatch: url tenant '%s' does not match inbox %d", urlSlug, inboxID)
			}
			return tenant, nil
		}
	}

	// 2. Fallback to URL parameter (/t/:tenant/webhooks/chatwoot)
	if urlSlug != "" {
		if err := db.Where("slug = ?", urlSlug).First(&tenant).Error; err == nil {
			if tenant.ChatwootInboxID > 0 && inboxID > 0 && tenant.ChatwootInboxID != inboxID {
				return Tenant{}, fmt.Errorf("inbox mismatch: url tenant '%s' requires inbox %d, got %d", urlSlug, tenant.ChatwootInboxID, inboxID)
			}
			return tenant, nil
		}
	}

	return Tenant{}, fmt.Errorf("no clinic/hospital mapped to inbox_id=%d account_id=%d slug=%s", inboxID, accountID, urlSlug)
}

func verifyChatwootHMACWithSecret(secret, tsHeader string, rawBody []byte, sigHeader string) bool {
	if secret == "" || tsHeader == "" || sigHeader == "" {
		return false
	}
	cleanSig := strings.ToLower(strings.TrimSpace(sigHeader))
	if !strings.HasPrefix(cleanSig, "sha256=") {
		return false
	}
	hexSig := strings.TrimPrefix(cleanSig, "sha256=")
	sigBytes, err := hex.DecodeString(hexSig)
	if err != nil || len(sigBytes) != sha256.Size {
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsHeader))
	mac.Write([]byte("."))
	mac.Write(rawBody)
	expectedMAC := mac.Sum(nil)
	return hmac.Equal(sigBytes, expectedMAC)
}

func verifyChatwootTimestamp(tsHeader string, now time.Time) bool {
	clean := strings.TrimSpace(tsHeader)
	if clean == "" {
		return false
	}
	tsSec, err := strconv.ParseInt(clean, 10, 64)
	if err != nil {
		return false
	}
	skew := now.UTC().Sub(time.Unix(tsSec, 0).UTC())
	if skew < 0 {
		skew = -skew
	}
	return skew <= chatwootSignatureMaxSkew
}

// verifyChatwootWebhookSecret validates Chatwoot's HMAC-SHA256 signature (X-Chatwoot-Signature + X-Chatwoot-Timestamp)
// over "{timestamp}.{raw_body}" or an unguessable per-tenant path token (:token).
// Supports 24-hour rotation overlap via PrevSecret/PrevToken and fails closed when no secret/token is configured.
func verifyChatwootWebhookSecret(c *fiber.Ctx, tenant Tenant, rawBody []byte) bool {
	now := chatwootNowFunc().UTC()
	prevValid := tenant.ChatwootWebhookPrevExpiresAt != nil && now.Before(*tenant.ChatwootWebhookPrevExpiresAt)

	sigHeader := strings.TrimSpace(c.Get("X-Chatwoot-Signature"))
	tsHeader := strings.TrimSpace(c.Get("X-Chatwoot-Timestamp"))
	pathToken := strings.TrimSpace(c.Params("token"))

	if sigHeader != "" {
		if !verifyChatwootTimestamp(tsHeader, now) {
			return false
		}
		curSecret := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootWebhookSecret))
		if curSecret != "" && verifyChatwootHMACWithSecret(curSecret, tsHeader, rawBody, sigHeader) {
			return true
		}
		if prevValid {
			prevSecret := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootWebhookPrevSecret))
			if prevSecret != "" && verifyChatwootHMACWithSecret(prevSecret, tsHeader, rawBody, sigHeader) {
				return true
			}
		}
		return false
	}

	if pathToken != "" {
		curTok := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootWebhookToken))
		if curTok != "" && subtle.ConstantTimeCompare([]byte(pathToken), []byte(curTok)) == 1 {
			return true
		}
		if prevValid {
			prevTok := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootWebhookPrevToken))
			if prevTok != "" && subtle.ConstantTimeCompare([]byte(pathToken), []byte(prevTok)) == 1 {
				return true
			}
		}
		return false
	}

	return false
}

// SendChatwootMessage sends an outgoing reply into the Chatwoot conversation
func SendChatwootMessage(baseURL, token string, accountID, conversationID int, content string) error {
	if baseURL == "" || token == "" || accountID == 0 || conversationID == 0 {
		return fmt.Errorf("missing chatwoot credentials: baseURL=%s accountID=%d convID=%d", baseURL, accountID, conversationID)
	}

	baseURL = strings.TrimRight(baseURL, "/")
	apiURL := fmt.Sprintf("%s/api/v1/accounts/%d/conversations/%d/messages", baseURL, accountID, conversationID)

	body := map[string]interface{}{
		"content":      content,
		"message_type": "outgoing",
		"private":      false,
	}
	payloadBytes, err := json.Marshal(body)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api_access_token", token)

	resp, err := chatwootHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to dispatch chatwoot message: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("chatwoot API error %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// SendChatwootPrivateNote sends an internal note visible only to clinic agents in Chatwoot
func SendChatwootPrivateNote(baseURL, token string, accountID, conversationID int, note string) error {
	if baseURL == "" || token == "" || accountID == 0 || conversationID == 0 {
		return nil
	}

	baseURL = strings.TrimRight(baseURL, "/")
	apiURL := fmt.Sprintf("%s/api/v1/accounts/%d/conversations/%d/messages", baseURL, accountID, conversationID)

	body := map[string]interface{}{
		"content":      note,
		"message_type": "outgoing",
		"private":      true,
	}
	payloadBytes, _ := json.Marshal(body)

	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api_access_token", token)

	resp, err := chatwootHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// ToggleChatwootConversationStatus changes conversation status to open or resolved
func ToggleChatwootConversationStatus(baseURL, token string, accountID, conversationID int, status string) error {
	if baseURL == "" || token == "" || accountID == 0 || conversationID == 0 {
		return nil
	}

	baseURL = strings.TrimRight(baseURL, "/")
	apiURL := fmt.Sprintf("%s/api/v1/accounts/%d/conversations/%d/toggle_status", baseURL, accountID, conversationID)

	body := map[string]string{"status": status}
	payloadBytes, _ := json.Marshal(body)

	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api_access_token", token)

	resp, err := chatwootHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// SendAppointmentNotificationWhatsApp dispatches appointment notifications (booking/reminder/cancel) via Chatwoot
func SendAppointmentNotificationWhatsApp(tenant Tenant, app *Appointment, message string) error {
	if app == nil || app.ChatwootConversationID == nil || *app.ChatwootConversationID == 0 {
		return nil
	}
	baseURL := tenant.ChatwootBaseURL
	if baseURL == "" {
		baseURL = getEnv("CHATWOOT_BASE_URL", "https://app.chatwoot.com")
	}
	apiToken := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootAPIToken))
	if apiToken == "" {
		apiToken = os.Getenv("CHATWOOT_API_TOKEN")
	}
	if tenant.ChatwootAccountID == 0 || apiToken == "" {
		return nil
	}
	return SendChatwootMessage(baseURL, apiToken, tenant.ChatwootAccountID, *app.ChatwootConversationID, message)
}

// testChatwootConnectionHandler verifies Chatwoot API access token & inbox connectivity
func testChatwootConnectionHandler(c *fiber.Ctx) error {
	tenantSlug := strings.TrimSpace(c.Params("tenant"))
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	baseURL := strings.TrimRight(tenant.ChatwootBaseURL, "/")
	if baseURL == "" {
		baseURL = getEnv("CHATWOOT_BASE_URL", "https://app.chatwoot.com")
	}
	apiToken := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootAPIToken))
	if apiToken == "" {
		apiToken = os.Getenv("CHATWOOT_API_TOKEN")
	}

	if apiToken == "" || tenant.ChatwootAccountID == 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "Chatwoot API Token and Account ID must be saved before testing connectivity")
	}

	apiURL := fmt.Sprintf("%s/api/v1/accounts/%d/inboxes", baseURL, tenant.ChatwootAccountID)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, err.Error())
	}
	req.Header.Set("api_access_token", apiToken)

	resp, err := chatwootHTTPClient.Do(req)
	if err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Failed to reach Chatwoot server: %v", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Chatwoot returned HTTP %d: %s", resp.StatusCode, string(body)))
	}

	var inboxesResp struct {
		Payload []ChatwootInbox `json:"payload"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&inboxesResp)

	inboxFound := false
	matchedInboxName := ""
	for _, inb := range inboxesResp.Payload {
		if inb.ID == tenant.ChatwootInboxID {
			inboxFound = true
			matchedInboxName = inb.Name
			break
		}
	}

	return c.JSON(fiber.Map{
		"status":             "connected",
		"account_id":         tenant.ChatwootAccountID,
		"configured_inbox":   tenant.ChatwootInboxID,
		"inbox_verified":     inboxFound,
		"matched_inbox_name": matchedInboxName,
		"total_inboxes":      len(inboxesResp.Payload),
	})
}

// chatwootWebhookHandler handles incoming webhooks from Chatwoot for WhatsApp messages
func chatwootWebhookHandler(c *fiber.Ctx) error {
	rawBody := c.Body()
	if len(rawBody) > chatwootMaxWebhookBodyBytes {
		return sendError(c, fiber.StatusRequestEntityTooLarge, ErrCodeValidationError, "payload too large")
	}

	var payload ChatwootWebhookPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid webhook payload")
	}

	inboxID := payload.Inbox.ID
	if inboxID == 0 {
		inboxID = payload.Conversation.InboxID
	}
	accountID := payload.Account.ID
	if accountID == 0 {
		accountID = payload.Conversation.AccountID
	}
	urlSlug := strings.TrimSpace(c.Params("tenant"))
	pathToken := strings.TrimSpace(c.Params("token"))
	sigHeader := strings.TrimSpace(c.Get("X-Chatwoot-Signature"))
	tsHeader := strings.TrimSpace(c.Get("X-Chatwoot-Timestamp"))

	tenant, err := resolveTenantForChatwootWebhook(inboxID, accountID, urlSlug)
	if err != nil {
		if pathToken != "" || sigHeader != "" || strings.EqualFold(strings.TrimSpace(os.Getenv("CHATWOOT_WEBHOOK_ENFORCEMENT")), "enforce") {
			RecordWebhookStat("chatwoot", nil, false, true)
			recordRateLimitedChatwootWebhookAudit(0, c.IP())
			return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "unauthorized")
		}
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, err.Error())
	}

	if !verifyChatwootWebhookSecret(c, tenant, rawBody) {
		isUnsigned := pathToken == "" && sigHeader == "" && tsHeader == ""
		if isUnsigned && resolveChatwootEnforcementMode(tenant) == "log" {
			now := chatwootNowFunc().UTC()
			RecordWebhookStat("chatwoot", &tenant.ID, true, true)
			log.Printf("[CHATWOOT SECURITY] Unsigned webhook accepted in log mode tenant_id=%d", tenant.ID)
			if db != nil {
				_ = db.Model(&Tenant{}).Where("id = ?", tenant.ID).Updates(map[string]interface{}{
					"chatwoot_last_unsigned_at": now,
					"chatwoot_unsigned_count":   gorm.Expr("COALESCE(chatwoot_unsigned_count, 0) + ?", 1),
				}).Error
				_ = db.Create(&ChatwootUnsignedWebhookEvent{
					TenantID:   tenant.ID,
					ReceivedAt: now,
				}).Error
			}
		} else {
			RecordWebhookStat("chatwoot", &tenant.ID, false, true)
			recordRateLimitedChatwootWebhookAudit(tenant.ID, c.IP())
			return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "unauthorized")
		}
	} else {
		RecordWebhookStat("chatwoot", &tenant.ID, true, false)
	}

	convID := payload.Conversation.ID

	// Handle conversation status transitions (e.g. human resolved -> resume AI)
	if payload.Event == "conversation_status_changed" || payload.Event == "conversation_updated" {
		status := payload.Status
		if status == "" {
			status = payload.Conversation.Status
		}
		if strings.EqualFold(status, "resolved") && convID > 0 {
			sessionKey := fmt.Sprintf("chatwoot-%d-%d", tenant.ID, convID)
			db.Model(&ChatSession{}).Where("session_id = ?", sessionKey).Updates(map[string]interface{}{
				"human_handover": false,
				"ai_enabled":     tenant.AIReceptionistEnabled,
				"workflow_state": "initial",
			})
		}
		return c.JSON(fiber.Map{"status": "ignored", "reason": "conversation event processed"})
	}

	// 1. Only process message_created events beyond this point
	if payload.Event != "message_created" {
		return c.JSON(fiber.Map{"status": "ignored", "reason": "unhandled event type"})
	}

	// 2. Only process incoming customer messages (ignore bot's own replies or private notes)
	if !payload.isIncomingMessage() {
		return c.JSON(fiber.Map{"status": "ignored", "reason": "not incoming contact message"})
	}

	messageText := strings.TrimSpace(payload.Content)
	if messageText == "" {
		return c.JSON(fiber.Map{"status": "ignored", "reason": "empty message"})
	}

	// 3. Idempotency Guard: Deduplicate repeated webhooks for the same message ID
	if payload.ID > 0 {
		var existing int64
		db.Model(&ChatwootProcessedMessage{}).Where("message_id = ?", payload.ID).Count(&existing)
		if existing > 0 {
			return c.JSON(fiber.Map{"status": "ignored", "reason": "duplicate_message"})
		}
		_ = db.Create(&ChatwootProcessedMessage{
			MessageID:      payload.ID,
			ConversationID: convID,
			InboxID:        inboxID,
			TenantID:       tenant.ID,
			ProcessedAt:    time.Now(),
		}).Error
	}

	// 4. Synchronous processing in test runs, non-blocking background execution in production
	isTestMode := flag.Lookup("test.v") != nil
	if isTestMode {
		resMap := executeChatwootWebhookMessage(tenant, payload, inboxID, accountID, convID, messageText)
		return c.JSON(resMap)
	}

	go func() {
		_ = executeChatwootWebhookMessage(tenant, payload, inboxID, accountID, convID, messageText)
	}()

	return c.JSON(fiber.Map{"status": "accepted", "tenant": tenant.Slug})
}

func executeChatwootWebhookMessage(tenant Tenant, payload ChatwootWebhookPayload, inboxID, accountID, convID int, messageText string) fiber.Map {
	if accountID == 0 {
		accountID = tenant.ChatwootAccountID
	}
	baseURL := tenant.ChatwootBaseURL
	if baseURL == "" {
		baseURL = getEnv("CHATWOOT_BASE_URL", "https://app.chatwoot.com")
	}
	apiToken := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootAPIToken))
	if apiToken == "" {
		apiToken = os.Getenv("CHATWOOT_API_TOKEN")
	}

	phone := strings.TrimSpace(payload.Sender.PhoneNumber)
	if phone == "" {
		phone = strings.TrimSpace(payload.Conversation.ContactInbox.SourceID)
	}
	senderName := strings.TrimSpace(payload.Sender.Name)

	convKey := fmt.Sprintf("cw:%d:%d", tenant.ID, convID)
	unlock := acquireSessionLock(convKey)
	defer unlock()

	session, err := loadOrCreateChatSession(tenant, convID, inboxID, accountID, payload.Sender.ID, phone, senderName)
	if err != nil {
		log.Printf("[CHATWOOT ERROR] Failed to load session: %v", err)
		return fiber.Map{"status": "error"}
	}

	appendChatMessage(tenant.ID, session.SessionID, "patient", messageText, payload.ID)
	session.UnreadCount++
	nowInbound := chatwootNowFunc().UTC()
	session.LastInboundAt = &nowInbound
	if sw := detectSwahiliLanguage(messageText); sw == "sw" {
		session.PreferredLanguage = "sw"
	} else if session.PreferredLanguage == "" {
		session.PreferredLanguage = "en"
	}

	if handleInboundNotificationOptOut(tenant.ID, phone, messageText) {
		session.LastUserMessage = messageText
		_ = db.Save(session).Error
		return fiber.Map{"status": "opted_out"}
	}

	// If AI receptionist is disabled for this tenant or conversation is handed off to a human agent:
	if !tenant.AIReceptionistEnabled || session.HumanHandover {
		session.LastUserMessage = messageText
		_ = db.Save(session).Error
		return fiber.Map{"status": "skipped_human_active"}
	}

	// Deterministic Emergency Check before LLM
	if isEmergency, category := DetectEmergency(messageText); isEmergency {
		LogEmergencyDetected(tenant.Slug, session.SessionID, category)
		emergMsg := EmergencyResponse(tenant, category)
		session.HumanHandover = true
		session.WorkflowState = "handed_off"
		session.HandoverReason = "Emergency detected: " + string(category)
		session.LastUserMessage = messageText
		session.LastAIMessage = emergMsg
		_ = db.Save(session).Error
		appendChatMessage(tenant.ID, session.SessionID, "ai", emergMsg, 0)

		_ = SendChatwootMessage(baseURL, apiToken, accountID, convID, emergMsg)
		_ = SendChatwootPrivateNote(baseURL, apiToken, accountID, convID,
			fmt.Sprintf("🚨 [EMERGENCY DETECTED] Category: %s. Phone: %s Name: %s. Immediate staff intervention required.", category, phone, senderName))
		_ = ToggleChatwootConversationStatus(baseURL, apiToken, accountID, convID, "open")
		return fiber.Map{"status": "emergency_handled", "reply": emergMsg}
	}

	// Deterministic Handover Keywords Check
	lowerText := strings.ToLower(messageText)
	keywords := strings.Split(tenant.HandoffKeywords, ",")
	if len(keywords) == 0 || (len(keywords) == 1 && keywords[0] == "") {
		keywords = []string{"human", "agent", "receptionist", "speak to someone"}
	}
	for _, kw := range keywords {
		cleanKW := strings.TrimSpace(strings.ToLower(kw))
		if cleanKW != "" && strings.Contains(lowerText, cleanKW) {
			handoffMsg := fmt.Sprintf("I have notified our team at %s. A human representative will assist you here on WhatsApp shortly.", tenant.Name)
			session.HumanHandover = true
			session.WorkflowState = "handed_off"
			session.HandoverReason = "Patient keyword match: " + cleanKW
			session.LastUserMessage = messageText
			session.LastAIMessage = handoffMsg
			_ = db.Save(session).Error
			appendChatMessage(tenant.ID, session.SessionID, "ai", handoffMsg, 0)

			_ = SendChatwootMessage(baseURL, apiToken, accountID, convID, handoffMsg)
			_ = SendChatwootPrivateNote(baseURL, apiToken, accountID, convID,
				fmt.Sprintf("👋 [Booka Bot Handover] Patient requested human support. Phone: %s Name: %s\nLast message: %s", phone, senderName, messageText))
			_ = ToggleChatwootConversationStatus(baseURL, apiToken, accountID, convID, "open")
			return fiber.Map{"status": "handoff_initiated", "reply": handoffMsg}
		}
	}

	consentSubject := phone
	if strings.TrimSpace(consentSubject) == "" {
		consentSubject = fmt.Sprintf("conv:%d:%d", tenant.ID, convID)
	}
	consentMode := resolveTenantWhatsAppConsentMode(tenant)
	includeNoticeInReply := false
	if session.ConsentRecordID == nil {
		if consentMode == "explicit" {
			if session.ConsentState == "pending_explicit" && isAffirmative(strings.ToLower(strings.TrimSpace(messageText))) {
				if cr, cErr := recordWhatsAppConsent(tenant, consentSubject, "explicit"); cErr == nil && cr != nil {
					session.ConsentRecordID = &cr.ID
					session.ConsentState = "accepted"
					_ = db.Save(session).Error
				}
				ackText := "Thank you for agreeing. How can I help you book or manage an appointment today?"
				if payload.ID > 0 {
					session.LastProcessedMessageID = payload.ID
				}
				session.LastUserMessage = messageText
				session.LastAIMessage = ackText
				_ = db.Save(session).Error
				appendChatMessage(tenant.ID, session.SessionID, "ai", ackText, 0)
				_ = SendChatwootMessage(baseURL, apiToken, accountID, convID, ackText)
				return fiber.Map{"status": "consent_accepted", "reply": ackText}
			}
			session.ConsentState = "pending_explicit"
			if payload.ID > 0 {
				session.LastProcessedMessageID = payload.ID
			}
			session.LastUserMessage = messageText
			promptMsg := formatWhatsAppConsentNotice(tenant, true)
			session.LastAIMessage = promptMsg
			_ = db.Save(session).Error
			appendChatMessage(tenant.ID, session.SessionID, "ai", promptMsg, 0)
			_ = SendChatwootMessage(baseURL, apiToken, accountID, convID, promptMsg)
			return fiber.Map{"status": "consent_prompt_sent", "reply": promptMsg}
		}

		// Default 'notice' mode: record consent_mode=notice and include notice + privacy link on first reply
		if cr, cErr := recordWhatsAppConsent(tenant, consentSubject, "notice"); cErr == nil && cr != nil {
			session.ConsentRecordID = &cr.ID
			session.ConsentState = "notice_sent"
			_ = db.Save(session).Error
		}
		includeNoticeInReply = true
	}

	// Execute AI Agent & Tool-Calling Orchestration
	if session.LastUserMessage == "" {
		tid := tenant.ID
		dStr := nairobiDateStr(telemetryNowFunc())
		IncrementMetricDaily(dStr, &tid, "funnel_chat_started", nil, 1)
		IncrementMetricDaily(dStr, nil, "funnel_chat_started", nil, 1)
	}
	replyText, confirmedApp, aiHandover, handoverReason := RunChatwootAIAgent(tenant, session, messageText)
	if includeNoticeInReply && replyText != "" {
		replyText = replyText + "\n\n" + formatWhatsAppConsentNotice(tenant, false)
	}

	if payload.ID > 0 {
		session.LastProcessedMessageID = payload.ID
	}
	session.LastUserMessage = messageText
	if replyText != "" {
		session.LastAIMessage = replyText
		appendChatMessage(tenant.ID, session.SessionID, "ai", replyText, 0)
	}
	_ = db.Save(session).Error

	if replyText != "" {
		if err := SendChatwootMessage(baseURL, apiToken, accountID, convID, replyText); err != nil {
			log.Printf("[Chatwoot Error] Failed to send reply: %v", err)
		}
	}

	if aiHandover {
		_ = SendChatwootPrivateNote(baseURL, apiToken, accountID, convID,
			fmt.Sprintf("👋 [Booka AI Escalation] Reason: %s\nPhone: %s Name: %s", handoverReason, phone, senderName))
		_ = ToggleChatwootConversationStatus(baseURL, apiToken, accountID, convID, "open")
	}

	if confirmedApp != nil {
		if confirmedApp.Status == StatusConfirmed {
			tid := tenant.ID
			dStr := nairobiDateStr(telemetryNowFunc())
			IncrementMetricDaily(dStr, &tid, "funnel_booking_confirmed", nil, 1)
			IncrementMetricDaily(dStr, nil, "funnel_booking_confirmed", nil, 1)
		}
		_ = SendChatwootPrivateNote(baseURL, apiToken, accountID, convID,
			fmt.Sprintf("✅ [Booka Booking #%d] Confirmed for %s with %s on %s at %s. Phone: %s",
				confirmedApp.ID, confirmedApp.PatientName, confirmedApp.Doctor, confirmedApp.Date, confirmedApp.Time, phone))

		// Trigger Google Calendar Sync (clinic + individual doctor calendars)
		if shouldSyncGoogleCalendar(tenant, confirmedApp) {
			go func(t Tenant, ap Appointment) {
				_ = syncAppointmentToGoogleCalendar(t, &ap)
			}(tenant, *confirmedApp)
		}
	}

	return fiber.Map{"status": "processed", "reply": replyText}
}

// listChatwootSessionsHandler lists active WhatsApp/Chatwoot sessions for the clinic admin dashboard
func listChatwootSessionsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	var sessions []ChatSession
	if err := db.Where("tenant_id = ?", tenantID).Order("updated_at DESC").Limit(50).Find(&sessions).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load WhatsApp sessions")
	}
	return c.JSON(sessions)
}

// resumeChatwootAISessionHandler allows an authorized clinic agent to re-enable AI assistance after human handover
func resumeChatwootAISessionHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	sessionID := strings.TrimSpace(c.Params("sessionID"))
	if sessionID == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing sessionID")
	}
	var session ChatSession
	if err := db.Where("session_id = ? AND tenant_id = ?", sessionID, tenantID).First(&session).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "session not found")
	}

	session.HumanHandover = false
	session.AIEnabled = true
	session.WorkflowState = "initial"
	session.HandoverReason = ""
	if err := db.Save(&session).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to resume AI session")
	}

	return c.JSON(session)
}

// handoverChatwootSessionHandler lets an authorized clinic staff member take over a conversation from the AI receptionist.
func handoverChatwootSessionHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	sessionID := strings.TrimSpace(c.Params("sessionID"))
	if sessionID == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing sessionID")
	}
	var session ChatSession
	if err := db.Where("session_id = ? AND tenant_id = ?", sessionID, tenantID).First(&session).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "session not found")
	}

	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.BodyParser(&req)

	session.HumanHandover = true
	session.AIEnabled = false
	session.HandoverReason = choose(strings.TrimSpace(req.Reason), "Manual takeover from AI Conversations Inbox")
	if err := db.Save(&session).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to switch session to human handover")
	}

	return c.JSON(session)
}

func appendChatMessage(tenantID uint, sessionID, sender, text string, extID int) {
	if strings.TrimSpace(text) == "" || strings.TrimSpace(sessionID) == "" || db == nil {
		return
	}
	msg := ChatMessage{
		TenantID:          tenantID,
		SessionID:         sessionID,
		Sender:            sender,
		Text:              strings.TrimSpace(text),
		ExternalMessageID: extID,
	}
	_ = db.Create(&msg).Error
}

// listChatwootSessionMessagesHandler returns persisted multi-turn messages for a ChatSession.
func listChatwootSessionMessagesHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	sessionID := strings.TrimSpace(c.Params("sessionID"))
	var session ChatSession
	if err := db.Where("session_id = ? AND tenant_id = ?", sessionID, tenantID).First(&session).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "session not found")
	}

	var messages []ChatMessage
	if err := db.Where("session_id = ? AND tenant_id = ?", sessionID, tenantID).Order("created_at ASC, id ASC").Find(&messages).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load messages")
	}
	if len(messages) == 0 {
		if strings.TrimSpace(session.LastUserMessage) != "" {
			messages = append(messages, ChatMessage{
				TenantID:  tenantID,
				SessionID: sessionID,
				Sender:    "patient",
				Text:      session.LastUserMessage,
				CreatedAt: session.UpdatedAt,
			})
		}
		if strings.TrimSpace(session.LastAIMessage) != "" {
			sender := "ai"
			if session.HumanHandover {
				sender = "human"
			}
			messages = append(messages, ChatMessage{
				TenantID:  tenantID,
				SessionID: sessionID,
				Sender:    sender,
				Text:      session.LastAIMessage,
				CreatedAt: session.UpdatedAt,
			})
		}
	}
	return c.JSON(messages)
}

// replyChatwootSessionHandler persists a staff reply, switches session to human mode, clears unread, and forwards to Chatwoot if configured.
func replyChatwootSessionHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	sessionID := strings.TrimSpace(c.Params("sessionID"))
	var session ChatSession
	if err := db.Where("session_id = ? AND tenant_id = ?", sessionID, tenantID).First(&session).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "session not found")
	}

	var req struct {
		Text string `json:"text"`
	}
	if err := c.BodyParser(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reply text is required")
	}
	replyText := strings.TrimSpace(req.Text)

	msg := ChatMessage{
		TenantID:  tenantID,
		SessionID: session.SessionID,
		Sender:    "human",
		Text:      replyText,
	}
	if err := db.Create(&msg).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to store reply message")
	}

	session.HumanHandover = true
	session.AIEnabled = false
	session.UnreadCount = 0
	session.LastAIMessage = replyText
	_ = db.Save(&session).Error

	dispatched := false
	var tenant Tenant
	if err := db.Where("id = ?", tenantID).First(&tenant).Error; err == nil && session.ChatwootConversationID > 0 {
		baseURL := choose(tenant.ChatwootBaseURL, getEnv("CHATWOOT_BASE_URL", "https://app.chatwoot.com"))
		apiToken := choose(decryptSecretOrPlaintext(tenant.ChatwootAPIToken), os.Getenv("CHATWOOT_API_TOKEN"))
		accountID := session.ChatwootAccountID
		if accountID == 0 {
			accountID = tenant.ChatwootAccountID
		}
		if apiToken != "" && accountID > 0 {
			if err := SendChatwootMessage(baseURL, apiToken, accountID, session.ChatwootConversationID, replyText); err == nil {
				dispatched = true
			}
		}
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message":    msg,
		"session":    session,
		"dispatched": dispatched,
	})
}

// markChatwootSessionReadHandler resets unread_count to zero when opened by clinic staff.
func markChatwootSessionReadHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	sessionID := strings.TrimSpace(c.Params("sessionID"))
	var session ChatSession
	if err := db.Where("session_id = ? AND tenant_id = ?", sessionID, tenantID).First(&session).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "session not found")
	}
	session.UnreadCount = 0
	_ = db.Save(&session).Error
	return c.JSON(session)
}

