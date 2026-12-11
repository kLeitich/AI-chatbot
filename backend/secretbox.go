package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
)

var (
	secretBoxModeMu         sync.RWMutex
	secretsAllowDevFallback bool
)

func setSecretsAppEnv(appEnv string) {
	secretBoxModeMu.Lock()
	secretsAllowDevFallback = strings.EqualFold(strings.TrimSpace(appEnv), "development")
	secretBoxModeMu.Unlock()
}

func isSecretsDevFallbackAllowed() bool {
	rawEnv := strings.TrimSpace(os.Getenv("APP_ENV"))
	if rawEnv != "" {
		return strings.EqualFold(rawEnv, "development")
	}
	secretBoxModeMu.RLock()
	allowed := secretsAllowDevFallback
	secretBoxModeMu.RUnlock()
	return allowed
}

var (
	errSecretsKeyMissing  = errors.New("SECRETS_ENCRYPTION_KEY is required in non-development environments once encrypted secrets are used or stored")
	errSecretsKeyInvalid  = errors.New("SECRETS_ENCRYPTION_KEY must be base64-encoded 32 bytes (AES-256)")
	errSecretDecryptError = errors.New("failed to decrypt secret with configured encryption keys")
	secretPrefixRegex     = regexp.MustCompile(`^(v[0-9]+):([A-Za-z0-9+/=]+)$`)
)

// MetaWhatsAppTokenExtensionDoc documents the Script 5 extension point for encrypting
// WhatsApp Cloud / Meta platform credentials at rest.
//
// When adding Meta/WhatsApp token fields to Tenant (e.g., MetaAccessToken, MetaAppSecret,
// MetaWebhookVerifyToken) in Script 5:
//  1. Tag model columns with `gorm:"type:text" json:"-"` so raw values are never serialized.
//  2. Encrypt before write with encryptSecretStrict / mustEncryptSecret and decrypt at read-time
//     with decryptSecretOrPlaintext inside the Meta API client wrapper.
//  3. Mask API settings responses with maskSecretLast4(decryptSecretOrPlaintext(...)).
//  4. Append those column accessors to encryptedSecretColumnsForTenant in secretbox.go so both
//     migrateEncryptPlaintextSecrets() and rotateAllStoredSecrets() cover them automatically.
type MetaWhatsAppTokenExtensionDoc struct{}

type secretKeyRing struct {
	activeID  string
	activeKey []byte
	keys      map[string][]byte
	fromEnv   bool
}

func decodeAES256Key(rawB64 string) ([]byte, error) {
	trimmed := strings.Trim(strings.TrimSpace(rawB64), "\"'")
	if trimmed == "" {
		return nil, errSecretsKeyMissing
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(trimmed)
		if err != nil {
			return nil, errSecretsKeyInvalid
		}
	}
	if len(decoded) != 32 {
		return nil, fmt.Errorf("%w (got %d bytes)", errSecretsKeyInvalid, len(decoded))
	}
	return decoded, nil
}

func resolveDevFallbackSecretKey() []byte {
	// Derive deterministic 32-byte key ONLY for local development/unit tests when SECRETS_ENCRYPTION_KEY is unset.
	seed := "booka_dev_local_secrets_key_never_use_in_production!"
	sum := sha256.Sum256([]byte(seed))
	out := make([]byte, 32)
	copy(out, sum[:])
	return out
}

func loadSecretKeyRing() (secretKeyRing, error) {
	activeID := strings.TrimSpace(os.Getenv("SECRETS_ENCRYPTION_KEY_ID"))
	if activeID == "" {
		activeID = "v1"
	}
	ring := secretKeyRing{
		activeID: activeID,
		keys:     map[string][]byte{},
	}

	// Optional multi-key rotation list: "v1:<b64>,v2:<b64>"
	if rawList := strings.TrimSpace(os.Getenv("SECRETS_ENCRYPTION_KEYS")); rawList != "" {
		for _, entry := range strings.Split(rawList, ",") {
			part := strings.TrimSpace(entry)
			if part == "" {
				continue
			}
			kv := strings.SplitN(part, ":", 2)
			if len(kv) != 2 {
				return ring, fmt.Errorf("invalid SECRETS_ENCRYPTION_KEYS entry format (expected id:base64)")
			}
			kID := strings.TrimSpace(kv[0])
			if kID == "" {
				return ring, fmt.Errorf("empty key id in SECRETS_ENCRYPTION_KEYS")
			}
			kBytes, err := decodeAES256Key(kv[1])
			if err != nil {
				return ring, err
			}
			ring.keys[kID] = kBytes
		}
	}

	if prevRaw := strings.TrimSpace(os.Getenv("SECRETS_PREVIOUS_ENCRYPTION_KEY")); prevRaw != "" {
		kBytes, err := decodeAES256Key(prevRaw)
		if err != nil {
			return ring, err
		}
		if _, ok := ring.keys["v1"]; !ok && activeID != "v1" {
			ring.keys["v1"] = kBytes
		} else {
			prevID := strings.TrimSpace(os.Getenv("SECRETS_PREVIOUS_ENCRYPTION_KEY_ID"))
			if prevID != "" {
				ring.keys[prevID] = kBytes
			} else {
				ring.keys["prev"] = kBytes
			}
		}
	}

	rawActive := strings.TrimSpace(os.Getenv("SECRETS_ENCRYPTION_KEY"))
	if rawActive != "" {
		activeBytes, err := decodeAES256Key(rawActive)
		if err != nil {
			return ring, err
		}
		ring.activeKey = activeBytes
		ring.keys[activeID] = activeBytes
		ring.fromEnv = true
		return ring, nil
	}

	if len(ring.keys) > 0 {
		if k, ok := ring.keys[activeID]; ok {
			ring.activeKey = k
			ring.fromEnv = true
			return ring, nil
		}
	}

	// In development, fall back cleanly so local workflows don't require base64 setup unless encrypting prod data
	if isSecretsDevFallbackAllowed() {
		devKey := resolveDevFallbackSecretKey()
		ring.activeKey = devKey
		if _, exists := ring.keys[activeID]; !exists {
			ring.keys[activeID] = devKey
		}
		ring.fromEnv = false
		return ring, nil
	}

	return ring, nil
}

// isEncryptedSecret detects ciphertext values matching "<key_id>:<base64(nonce+ciphertext+tag)>".
func isEncryptedSecret(value string) bool {
	trimmed := strings.TrimSpace(value)
	m := secretPrefixRegex.FindStringSubmatch(trimmed)
	if len(m) != 3 {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(m[2])
	if err != nil {
		return false
	}
	// AES-GCM minimum length = 12-byte nonce + 16-byte tag = 28 bytes
	return len(raw) >= 28
}

func encryptWithKey(keyID string, key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", errSecretsKeyInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return fmt.Sprintf("%s:%s", keyID, base64.StdEncoding.EncodeToString(sealed)), nil
}

func decryptWithRing(ring secretKeyRing, ciphertext string) (string, string, error) {
	trimmed := strings.TrimSpace(ciphertext)
	if trimmed == "" {
		return "", "", nil
	}
	m := secretPrefixRegex.FindStringSubmatch(trimmed)
	if len(m) != 3 {
		return trimmed, "", nil
	}
	keyID := m[1]
	payload, err := base64.StdEncoding.DecodeString(m[2])
	if err != nil {
		return "", keyID, errSecretDecryptError
	}

	tryDecrypt := func(key []byte) (string, bool) {
		if len(key) != 32 {
			return "", false
		}
		block, bErr := aes.NewCipher(key)
		if bErr != nil {
			return "", false
		}
		gcm, gErr := cipher.NewGCM(block)
		if gErr != nil {
			return "", false
		}
		ns := gcm.NonceSize()
		if len(payload) < ns+gcm.Overhead() {
			return "", false
		}
		nonce, ct := payload[:ns], payload[ns:]
		pt, oErr := gcm.Open(nil, nonce, ct, nil)
		if oErr != nil {
			return "", false
		}
		return string(pt), true
	}

	if key, ok := ring.keys[keyID]; ok {
		if pt, ok2 := tryDecrypt(key); ok2 {
			return pt, keyID, nil
		}
		return "", keyID, errSecretDecryptError
	}

	// Support fallback against previous key if key ID wasn't explicitly keyed under the old ID
	if prevRaw := strings.TrimSpace(os.Getenv("SECRETS_PREVIOUS_ENCRYPTION_KEY")); prevRaw != "" {
		if prevKey, pErr := decodeAES256Key(prevRaw); pErr == nil {
			if pt, ok2 := tryDecrypt(prevKey); ok2 {
				return pt, keyID, nil
			}
		}
	}

	return "", keyID, fmt.Errorf("%w: unknown key id %q", errSecretDecryptError, keyID)
}

func encryptSecretStrict(plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", nil
	}
	ring, err := loadSecretKeyRing()
	if err != nil {
		return "", err
	}
	if len(ring.activeKey) != 32 {
		return "", errSecretsKeyMissing
	}
	return encryptWithKey(ring.activeID, ring.activeKey, plaintext)
}

func decryptSecretStrict(stored string) (string, error) {
	if strings.TrimSpace(stored) == "" {
		return "", nil
	}
	ring, err := loadSecretKeyRing()
	if err != nil {
		return "", err
	}
	if !isEncryptedSecret(stored) {
		return stored, nil
	}
	pt, _, err := decryptWithRing(ring, stored)
	return pt, err
}

func mustEncryptSecret(plaintext string) string {
	trimmed := strings.TrimSpace(plaintext)
	if trimmed == "" {
		return ""
	}
	if isEncryptedSecret(trimmed) {
		return trimmed
	}
	out, err := encryptSecretStrict(trimmed)
	if err != nil {
		log.Printf("[SECRETBOX ERROR] Failed to encrypt secret field: %v", err)
		return trimmed
	}
	return out
}

func decryptSecretOrPlaintext(stored string) string {
	trimmed := strings.TrimSpace(stored)
	if trimmed == "" {
		return ""
	}
	if !isEncryptedSecret(trimmed) {
		return trimmed
	}
	pt, err := decryptSecretStrict(trimmed)
	if err != nil {
		return ""
	}
	return pt
}

// maskSecretLast4 returns a masked representation exposing at most the last 4 characters.
// Never reveals the underlying secret.
func maskSecretLast4(raw string) string {
	plain := strings.TrimSpace(decryptSecretOrPlaintext(raw))
	if plain == "" {
		return ""
	}
	if len(plain) <= 4 {
		return "••••"
	}
	return "••••" + plain[len(plain)-4:]
}

func validateSecretsConfig(rawAppEnv string) error {
	appEnv, err := normalizeAndValidateAppEnv(rawAppEnv)
	if err != nil {
		return err
	}
	setSecretsAppEnv(appEnv)
	if strings.TrimSpace(os.Getenv("SECRETS_ENCRYPTION_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("SECRETS_ENCRYPTION_KEYS")) != "" ||
		strings.TrimSpace(os.Getenv("SECRETS_PREVIOUS_ENCRYPTION_KEY")) != "" {
		if _, err := loadSecretKeyRing(); err != nil {
			return err
		}
	}
	return nil
}

func hasAnyStoredSecretOrEncryptedField() bool {
	if db == nil {
		return false
	}
	var tCount int64
	_ = db.Model(&Tenant{}).Where(
		"COALESCE(chatwoot_api_token, '') <> '' OR " +
			"COALESCE(chatwoot_webhook_secret, '') <> '' OR " +
			"COALESCE(chatwoot_webhook_prev_secret, '') <> '' OR " +
			"COALESCE(chatwoot_webhook_token, '') <> '' OR " +
			"COALESCE(chatwoot_webhook_prev_token, '') <> '' OR " +
			"COALESCE(google_calendar_token, '') <> '' OR " +
			"COALESCE(google_client_secret, '') <> '' OR " +
			"COALESCE(clerk_secret_key, '') <> '' OR " +
			"COALESCE(whats_app_access_token, '') <> ''",
	).Count(&tCount).Error
	if tCount > 0 {
		return true
	}

	var dCount int64
	_ = db.Model(&Doctor{}).Where("COALESCE(google_calendar_token, '') <> ''").Count(&dCount).Error
	if dCount > 0 {
		return true
	}

	var uCount int64
	_ = db.Model(&User{}).Where("COALESCE(google_calendar_token, '') <> ''").Count(&uCount).Error
	return uCount > 0
}

// validateSecretsStartup fails closed in production/staging if encrypted/secret DB rows exist
// without SECRETS_ENCRYPTION_KEY configured.
func validateSecretsStartup(appEnv string) error {
	if strings.EqualFold(appEnv, "development") {
		return nil
	}
	if !hasAnyStoredSecretOrEncryptedField() {
		return nil
	}
	ring, err := loadSecretKeyRing()
	if err != nil {
		return err
	}
	if !ring.fromEnv || len(ring.activeKey) != 32 {
		return errSecretsKeyMissing
	}
	return nil
}

// migrateEncryptPlaintextSecrets idempotently encrypts any plaintext tenant, doctor, or user secrets at rest.
func migrateEncryptPlaintextSecrets() error {
	if db == nil {
		return nil
	}
	if !hasAnyStoredSecretOrEncryptedField() {
		return nil
	}
	ring, err := loadSecretKeyRing()
	if err != nil {
		return err
	}
	if len(ring.activeKey) != 32 {
		// Wait for validateSecretsStartup to fail production or skip when dev has no key
		if !isSecretsDevFallbackAllowed() {
			return errSecretsKeyMissing
		}
		return nil
	}

	encryptedFields := 0

	var tenants []Tenant
	if err := db.Find(&tenants).Error; err == nil {
		for _, t := range tenants {
			updates := map[string]interface{}{}
			checkCol := func(col string, val string) {
				trimmed := strings.TrimSpace(val)
				if trimmed == "" || isEncryptedSecret(trimmed) {
					return
				}
				enc, encErr := encryptWithKey(ring.activeID, ring.activeKey, trimmed)
				if encErr == nil {
					updates[col] = enc
					encryptedFields++
				}
			}
			checkCol("chatwoot_api_token", t.ChatwootAPIToken)
			checkCol("chatwoot_webhook_secret", t.ChatwootWebhookSecret)
			checkCol("chatwoot_webhook_prev_secret", t.ChatwootWebhookPrevSecret)
			checkCol("chatwoot_webhook_token", t.ChatwootWebhookToken)
			checkCol("chatwoot_webhook_prev_token", t.ChatwootWebhookPrevToken)
			checkCol("google_calendar_token", t.GoogleCalendarToken)
			checkCol("google_client_secret", t.GoogleClientSecret)
			checkCol("clerk_secret_key", t.ClerkSecretKey)
			checkCol("whats_app_access_token", t.WhatsAppAccessToken)
			if len(updates) > 0 {
				if uErr := db.Model(&Tenant{}).Where("id = ?", t.ID).Updates(updates).Error; uErr != nil {
					return uErr
				}
			}
		}
	}

	var doctors []Doctor
	if err := db.Where("COALESCE(google_calendar_token, '') <> ''").Find(&doctors).Error; err == nil {
		for _, d := range doctors {
			trimmed := strings.TrimSpace(d.GoogleCalendarToken)
			if trimmed == "" || isEncryptedSecret(trimmed) {
				continue
			}
			if enc, encErr := encryptWithKey(ring.activeID, ring.activeKey, trimmed); encErr == nil {
				if uErr := db.Model(&Doctor{}).Where("id = ?", d.ID).Update("google_calendar_token", enc).Error; uErr != nil {
					return uErr
				}
				encryptedFields++
			}
		}
	}

	var users []User
	if err := db.Where("COALESCE(google_calendar_token, '') <> ''").Find(&users).Error; err == nil {
		for _, u := range users {
			trimmed := strings.TrimSpace(u.GoogleCalendarToken)
			if trimmed == "" || isEncryptedSecret(trimmed) {
				continue
			}
			if enc, encErr := encryptWithKey(ring.activeID, ring.activeKey, trimmed); encErr == nil {
				if uErr := db.Model(&User{}).Where("id = ?", u.ID).Update("google_calendar_token", enc).Error; uErr != nil {
					return uErr
				}
				encryptedFields++
			}
		}
	}

	if encryptedFields > 0 {
		log.Printf("[MIGRATION 4.5] Encrypted %d plaintext secret field(s) at rest with key %s", encryptedFields, ring.activeID)
	}
	return nil
}

// rotateAllStoredSecrets decrypts every secret using the configured key ring and re-encrypts
// with the current active SECRETS_ENCRYPTION_KEY_ID + SECRETS_ENCRYPTION_KEY.
func rotateAllStoredSecrets() (int, error) {
	if db == nil {
		return 0, errors.New("database is not initialized")
	}
	ring, err := loadSecretKeyRing()
	if err != nil {
		return 0, err
	}
	if len(ring.activeKey) != 32 {
		return 0, errSecretsKeyMissing
	}

	rotatedFields := 0

	var tenants []Tenant
	if err := db.Find(&tenants).Error; err != nil {
		return 0, err
	}
	for _, t := range tenants {
		updates := map[string]interface{}{}
		rotateCol := func(col string, val string) error {
			trimmed := strings.TrimSpace(val)
			if trimmed == "" {
				return nil
			}
			var plaintext string
			if isEncryptedSecret(trimmed) {
				pt, _, dErr := decryptWithRing(ring, trimmed)
				if dErr != nil {
					return fmt.Errorf("tenant id=%d column=%s: %w", t.ID, col, dErr)
				}
				plaintext = pt
			} else {
				plaintext = trimmed
			}
			reenc, eErr := encryptWithKey(ring.activeID, ring.activeKey, plaintext)
			if eErr != nil {
				return eErr
			}
			updates[col] = reenc
			rotatedFields++
			return nil
		}
		for _, field := range []struct {
			col string
			val string
		}{
			{"chatwoot_api_token", t.ChatwootAPIToken},
			{"chatwoot_webhook_secret", t.ChatwootWebhookSecret},
			{"chatwoot_webhook_prev_secret", t.ChatwootWebhookPrevSecret},
			{"chatwoot_webhook_token", t.ChatwootWebhookToken},
			{"chatwoot_webhook_prev_token", t.ChatwootWebhookPrevToken},
			{"google_calendar_token", t.GoogleCalendarToken},
			{"google_client_secret", t.GoogleClientSecret},
			{"clerk_secret_key", t.ClerkSecretKey},
			{"whats_app_access_token", t.WhatsAppAccessToken},
		} {
			if err := rotateCol(field.col, field.val); err != nil {
				return rotatedFields, err
			}
		}
		if len(updates) > 0 {
			if err := db.Model(&Tenant{}).Where("id = ?", t.ID).Updates(updates).Error; err != nil {
				return rotatedFields, err
			}
		}
	}

	rotateDoctorOrUser := func(table interface{}, id uint, stored string) error {
		trimmed := strings.TrimSpace(stored)
		if trimmed == "" {
			return nil
		}
		plaintext := trimmed
		if isEncryptedSecret(trimmed) {
			pt, _, dErr := decryptWithRing(ring, trimmed)
			if dErr != nil {
				return dErr
			}
			plaintext = pt
		}
		reenc, eErr := encryptWithKey(ring.activeID, ring.activeKey, plaintext)
		if eErr != nil {
			return eErr
		}
		rotatedFields++
		return db.Model(table).Where("id = ?", id).Update("google_calendar_token", reenc).Error
	}

	var doctors []Doctor
	if err := db.Where("COALESCE(google_calendar_token, '') <> ''").Find(&doctors).Error; err != nil {
		return rotatedFields, err
	}
	for _, d := range doctors {
		if err := rotateDoctorOrUser(&Doctor{}, d.ID, d.GoogleCalendarToken); err != nil {
			return rotatedFields, fmt.Errorf("doctor id=%d: %w", d.ID, err)
		}
	}

	var users []User
	if err := db.Where("COALESCE(google_calendar_token, '') <> ''").Find(&users).Error; err != nil {
		return rotatedFields, err
	}
	for _, u := range users {
		if err := rotateDoctorOrUser(&User{}, u.ID, u.GoogleCalendarToken); err != nil {
			return rotatedFields, fmt.Errorf("user id=%d: %w", u.ID, err)
		}
	}

	return rotatedFields, nil
}

func runRotateSecretsCLI() {
	if _, err := loadSecretKeyRing(); err != nil {
		log.Fatalf("[ROTATE-SECRETS] Invalid encryption configuration: %v", err)
	}
	count, err := rotateAllStoredSecrets()
	if err != nil {
		log.Fatalf("[ROTATE-SECRETS] Failed after rotating %d field(s): %v", count, err)
	}
	keyID := strings.TrimSpace(os.Getenv("SECRETS_ENCRYPTION_KEY_ID"))
	if keyID == "" {
		keyID = "v1"
	}
	log.Printf("[ROTATE-SECRETS] Successfully re-encrypted %d secret field(s) under key id %q", count, keyID)
}
