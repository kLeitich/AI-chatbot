package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const (
	defaultConsentPolicyVersion = "2026-12"
	ErrCodeConsentRequired      = "CONSENT_REQUIRED"
)

// hashConsentValue computes an irreversible SHA-256 hex digest for pseudonymous consent records
// so raw session IDs, phone numbers, and client IP addresses are never stored in consent_records.
func hashConsentValue(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

func resolveTenantConsentPolicyVersion(tenant Tenant) string {
	if v := strings.TrimSpace(tenant.ConsentPolicyVersion); v != "" {
		return v
	}
	return defaultConsentPolicyVersion
}

func resolveTenantWhatsAppConsentMode(tenant Tenant) string {
	if strings.EqualFold(strings.TrimSpace(tenant.WhatsAppConsentMode), "explicit") {
		return "explicit"
	}
	return "notice"
}

func resolvePrivacyLink(tenant Tenant) string {
	if u := strings.TrimSpace(tenant.PrivacyURL); u != "" {
		return u
	}
	base := strings.TrimRight(getEnv("FRONTEND_URL", "https://www.booka.co.ke"), "/")
	return base + "/privacy"
}

func recordWebConsent(tenant Tenant, sessionID string, policyVersion string, clientIP string) (*ConsentRecord, error) {
	if db == nil || tenant.ID == 0 || strings.TrimSpace(sessionID) == "" {
		return nil, fmt.Errorf("cannot record web consent: missing tenant or session")
	}
	pv := strings.TrimSpace(policyVersion)
	if pv == "" {
		pv = resolveTenantConsentPolicyVersion(tenant)
	}
	subHash := hashConsentValue(sessionID)

	var existing ConsentRecord
	if err := db.Where("tenant_id = ? AND subject_hash = ? AND channel = ?", tenant.ID, subHash, "web").
		Order("id DESC").First(&existing).Error; err == nil {
		return &existing, nil
	}

	cr := ConsentRecord{
		TenantID:      tenant.ID,
		SubjectHash:   subHash,
		Channel:       "web",
		ConsentMode:   "explicit",
		PolicyVersion: pv,
		AcceptedAt:    time.Now().UTC(),
		IPHash:        hashConsentValue(clientIP),
	}
	if err := db.Create(&cr).Error; err != nil {
		return nil, err
	}
	return &cr, nil
}

func recordWhatsAppConsent(tenant Tenant, phone string, mode string) (*ConsentRecord, error) {
	if db == nil || tenant.ID == 0 || strings.TrimSpace(phone) == "" {
		return nil, fmt.Errorf("cannot record whatsapp consent: missing tenant or phone")
	}
	normMode := "notice"
	if strings.EqualFold(strings.TrimSpace(mode), "explicit") {
		normMode = "explicit"
	}
	subHash := hashConsentValue(phone)
	pv := resolveTenantConsentPolicyVersion(tenant)

	var existing ConsentRecord
	if err := db.Where("tenant_id = ? AND subject_hash = ? AND channel = ? AND consent_mode = ?", tenant.ID, subHash, "whatsapp", normMode).
		Order("id DESC").First(&existing).Error; err == nil {
		return &existing, nil
	}

	cr := ConsentRecord{
		TenantID:      tenant.ID,
		SubjectHash:   subHash,
		Channel:       "whatsapp",
		ConsentMode:   normMode,
		PolicyVersion: pv,
		AcceptedAt:    time.Now().UTC(),
		IPHash:        "",
	}
	if err := db.Create(&cr).Error; err != nil {
		return nil, err
	}
	return &cr, nil
}

func formatWhatsAppConsentNotice(tenant Tenant, explicitPrompt bool) string {
	clinicName := strings.TrimSpace(tenant.Name)
	if clinicName == "" {
		clinicName = "our clinic"
	}
	privacyURL := resolvePrivacyLink(tenant)
	if explicitPrompt {
		return fmt.Sprintf(
			"Before we help you schedule at %s, please review our Privacy Policy (%s) and reply YES to agree to our scheduling and automated assistant notice.",
			clinicName, privacyURL,
		)
	}
	return fmt.Sprintf(
		"Privacy notice: By messaging %s here, you agree to our appointment scheduling & AI assistant terms (%s).",
		clinicName, privacyURL,
	)
}
