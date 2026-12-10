package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func genTestBase64AESKey(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("failed generating random 32-byte key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestSecretboxRoundTripAndWrongKey(t *testing.T) {
	key1 := genTestBase64AESKey(t)
	key2 := genTestBase64AESKey(t)

	t.Setenv("APP_ENV", "production")
	t.Setenv("SECRETS_ENCRYPTION_KEY", key1)
	t.Setenv("SECRETS_ENCRYPTION_KEY_ID", "v1")

	plaintext := "1//0g_super_secret_google_refresh_token_xyz"
	ct, err := encryptSecretStrict(plaintext)
	if err != nil {
		t.Fatalf("encryptSecretStrict failed: %v", err)
	}
	if !strings.HasPrefix(ct, "v1:") || !isEncryptedSecret(ct) {
		t.Fatalf("expected v1:-prefixed ciphertext, got %q", ct)
	}
	if strings.Contains(ct, plaintext) {
		t.Fatalf("ciphertext must not contain plaintext")
	}

	got, err := decryptSecretStrict(ct)
	if err != nil {
		t.Fatalf("decryptSecretStrict failed: %v", err)
	}
	if got != plaintext {
		t.Fatalf("expected round-trip %q, got %q", plaintext, got)
	}

	// Wrong key must fail
	t.Setenv("SECRETS_ENCRYPTION_KEY", key2)
	if _, err := decryptSecretStrict(ct); err == nil {
		t.Fatalf("expected decryption with wrong key to fail")
	}

	// Invalid key length must fail validateSecretsConfig
	t.Setenv("SECRETS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte("too-short")))
	if err := validateSecretsConfig("production"); err == nil {
		t.Fatalf("expected invalid AES-256 key length to fail config validation")
	}
}

func TestSecretboxPlaintextMigrationRotationStartupAndAPIMasking(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "secretbox_mig_test.db")
	keyV1 := genTestBase64AESKey(t)
	keyV2 := genTestBase64AESKey(t)

	t.Setenv("APP_ENV", "development")
	t.Setenv("SECRETS_ENCRYPTION_KEY", keyV1)
	t.Setenv("SECRETS_ENCRYPTION_KEY_ID", "v1")

	tenantID := initDatabase(dbPath, "development")

	// Capture log output during plaintext migration & key rotation to verify zero secrets are logged
	var logBuf bytes.Buffer
	prevLogOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevLogOut)

	secretCWToken := "cw_secret_api_token_9988"
	secretCWHook := "cw_webhook_hmac_secret_6655"
	secretGCal := "1//0g_gcal_refresh_4433"
	secretGClient := "gclient_secret_3322"
	secretClerk := "sk_test_clerk_secret_1100"
	secretDocTok := "1//0g_doc_refresh_7766"
	secretUserTok := "1//0g_user_refresh_5544"

	// Inject legacy plaintext rows directly via SQL to simulate pre-4.5 database
	if err := db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]any{
		"chatwoot_enabled":        true,
		"chatwoot_api_token":      secretCWToken,
		"chatwoot_webhook_secret": secretCWHook,
		"google_calendar_token":   secretGCal,
		"google_client_secret":    secretGClient,
		"clerk_secret_key":        secretClerk,
	}).Error; err != nil {
		t.Fatalf("failed seeding plaintext tenant secrets: %v", err)
	}
	doc := Doctor{TenantID: tenantID, Name: "Dr. Secret", WorkDays: "Mon,Tue", WorkStart: "08:00", WorkEnd: "17:00", SlotMinutes: 30, GoogleCalendarToken: secretDocTok}
	db.Create(&doc)
	staff := User{Email: "secstaff@clinic.test", TenantID: tenantID, Role: RoleStaff, Status: "active", TokenVersion: 1, GoogleCalendarToken: secretUserTok}
	db.Create(&staff)

	// 1. Run idempotent plaintext migration
	if err := migrateEncryptPlaintextSecrets(); err != nil {
		t.Fatalf("migrateEncryptPlaintextSecrets failed: %v", err)
	}
	// Running second time must be a safe no-op (not double-encrypt)
	if err := migrateEncryptPlaintextSecrets(); err != nil {
		t.Fatalf("second migrateEncryptPlaintextSecrets failed: %v", err)
	}

	var tAfter Tenant
	db.First(&tAfter, tenantID)
	for name, col := range map[string]string{
		"chatwoot_api_token":      tAfter.ChatwootAPIToken,
		"chatwoot_webhook_secret": tAfter.ChatwootWebhookSecret,
		"google_calendar_token":   tAfter.GoogleCalendarToken,
		"google_client_secret":    tAfter.GoogleClientSecret,
		"clerk_secret_key":        tAfter.ClerkSecretKey,
	} {
		if !strings.HasPrefix(col, "v1:") || !isEncryptedSecret(col) {
			t.Fatalf("expected %s to be encrypted with v1:, got %q", name, col)
		}
	}
	if decryptSecretOrPlaintext(tAfter.ChatwootAPIToken) != secretCWToken ||
		decryptSecretOrPlaintext(tAfter.ChatwootWebhookSecret) != secretCWHook ||
		decryptSecretOrPlaintext(tAfter.GoogleCalendarToken) != secretGCal ||
		decryptSecretOrPlaintext(tAfter.GoogleClientSecret) != secretGClient ||
		decryptSecretOrPlaintext(tAfter.ClerkSecretKey) != secretClerk {
		t.Fatalf("decrypted tenant secrets do not match originals")
	}

	var docAfter Doctor
	db.First(&docAfter, doc.ID)
	var userAfter User
	db.First(&userAfter, staff.ID)
	if !strings.HasPrefix(docAfter.GoogleCalendarToken, "v1:") || decryptSecretOrPlaintext(docAfter.GoogleCalendarToken) != secretDocTok {
		t.Fatalf("doctor calendar token migration mismatch: %q", docAfter.GoogleCalendarToken)
	}
	if !strings.HasPrefix(userAfter.GoogleCalendarToken, "v1:") || decryptSecretOrPlaintext(userAfter.GoogleCalendarToken) != secretUserTok {
		t.Fatalf("user calendar token migration mismatch: %q", userAfter.GoogleCalendarToken)
	}

	// 2. Production startup must FAIL when encrypted fields exist and SECRETS_ENCRYPTION_KEY is missing
	t.Setenv("APP_ENV", "production")
	t.Setenv("SECRETS_ENCRYPTION_KEY", "")
	if err := validateSecretsStartup("production"); !errors.Is(err, errSecretsKeyMissing) {
		t.Fatalf("expected validateSecretsStartup('production') to fail with errSecretsKeyMissing, got %v", err)
	}

	// 3. Key rotation v1 -> v2 re-encrypts all records with v2: prefix
	t.Setenv("APP_ENV", "development")
	t.Setenv("SECRETS_ENCRYPTION_KEY_ID", "v2")
	t.Setenv("SECRETS_ENCRYPTION_KEY", keyV2)
	t.Setenv("SECRETS_ENCRYPTION_KEYS", "v1:"+keyV1+",v2:"+keyV2)

	rotatedCount, err := rotateAllStoredSecrets()
	if err != nil {
		t.Fatalf("rotateAllStoredSecrets failed: %v", err)
	}
	if rotatedCount != 7 {
		t.Fatalf("expected 7 rotated fields (5 tenant + 1 doctor + 1 user), got %d", rotatedCount)
	}

	db.First(&tAfter, tenantID)
	db.First(&docAfter, doc.ID)
	db.First(&userAfter, staff.ID)
	if !strings.HasPrefix(tAfter.ChatwootAPIToken, "v2:") ||
		!strings.HasPrefix(tAfter.ClerkSecretKey, "v2:") ||
		!strings.HasPrefix(docAfter.GoogleCalendarToken, "v2:") ||
		!strings.HasPrefix(userAfter.GoogleCalendarToken, "v2:") {
		t.Fatalf("expected all rotated rows to have v2: prefix")
	}

	// Decryptable with ONLY v2 key now
	t.Setenv("SECRETS_ENCRYPTION_KEYS", "")
	if decryptSecretOrPlaintext(tAfter.ChatwootAPIToken) != secretCWToken ||
		decryptSecretOrPlaintext(tAfter.ClerkSecretKey) != secretClerk ||
		decryptSecretOrPlaintext(docAfter.GoogleCalendarToken) != secretDocTok {
		t.Fatalf("expected v2-only key to decrypt rotated secrets cleanly")
	}

	// 4. API GET /admin/settings NEVER returns raw secrets (only masked last-4)
	_ = validateConfig("development", "")
	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	adminUser := User{Email: "secadmin@clinic.test", Role: RoleTenantAdmin, TenantID: tenantID, Status: "active", TokenVersion: 1}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenantID, RoleTenantAdmin, 1)
	app.Get("/t/:tenant/admin/settings", jwtMiddleware, tenantUserMiddleware, requirePermission(PermSettingsManage), getTenantSettingsHandler)

	req := httptest.NewRequest("GET", "/t/default/admin/settings", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	resp, err := app.Test(req, 5000)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET settings failed: err=%v status=%d", err, resp.StatusCode)
	}
	rawBody, _ := io.ReadAll(resp.Body)
	bodyStr := string(rawBody)
	for _, secret := range []string{secretCWToken, secretCWHook, secretGCal, secretGClient, secretClerk, secretDocTok, secretUserTok} {
		if strings.Contains(bodyStr, secret) {
			t.Fatalf("API /admin/settings response leaked plaintext secret %q: %s", secret, bodyStr)
		}
		if strings.Contains(logBuf.String(), secret) {
			t.Fatalf("Logs leaked secret %q: %s", secret, logBuf.String())
		}
	}

	var parsed map[string]any
	_ = json.Unmarshal(rawBody, &parsed)
	if parsed["chatwoot_api_token_masked"] != "••••9988" ||
		parsed["chatwoot_webhook_secret_masked"] != "••••6655" ||
		parsed["google_calendar_token_masked"] != "••••4433" ||
		parsed["google_client_secret_masked"] != "••••3322" ||
		parsed["clerk_secret_key_masked"] != "••••1100" {
		t.Fatalf("Unexpected masked last-4 response fields: %+v", parsed)
	}
}
