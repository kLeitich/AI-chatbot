package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
)

var (
	jwtSecretKey []byte
	jwtSecretMu  sync.RWMutex
)

var knownDefaultSecrets = map[string]bool{
	"supersecret":                                           true,
	"secret":                                                true,
	"changeme":                                              true,
	"default":                                               true,
	"password":                                              true,
	"admin123":                                              true,
	"platform123":                                           true,
	"12345678901234567890123456789012":                     true,
	"dev_insecure_jwt_secret_change_in_production":          true,
	"your-development-only-jwt-secret-key-32-chars!":        true,
	"your-32-plus-character-secret-key-goes-here-min-32":    true,
	"your-production-jwt-secret-key-min-32-chars-long!":     true,
	"dev_local_jwt_secret_min_32_characters_for_testing_only!": true,
}

// normalizeAndValidateAppEnv validates APP_ENV and returns the normalized string.
// If unset, it fails closed by defaulting to "production".
// Accepted values are "development", "staging", "production" (case-insensitive).
// Any other value returns an error.
func normalizeAndValidateAppEnv(rawEnv string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(rawEnv))
	if trimmed == "" {
		return "production", nil
	}
	switch trimmed {
	case "development", "staging", "production":
		return trimmed, nil
	default:
		return "", fmt.Errorf("invalid APP_ENV '%s'. Accepted values are: development, staging, production", rawEnv)
	}
}

// isDevelopmentEnv returns true if and only if APP_ENV is explicitly set to "development".
// Fails closed to false if unset or set to any other environment.
func isDevelopmentEnv() bool {
	raw := os.Getenv("APP_ENV")
	env, err := normalizeAndValidateAppEnv(raw)
	return err == nil && env == "development"
}
func validateConfig(rawAppEnv, jwtSecret string) error {
	appEnv, err := normalizeAndValidateAppEnv(rawAppEnv)
	if err != nil {
		return err
	}

	if appEnv == "development" {
		jwtSecretMu.Lock()
		if strings.TrimSpace(jwtSecret) == "" {
			log.Println("[CONFIG] APP_ENV=development: JWT_SECRET unset, using local development fallback key")
			jwtSecretKey = []byte("dev_local_jwt_secret_min_32_characters_for_testing_only!")
		} else {
			jwtSecretKey = []byte(jwtSecret)
		}
		jwtSecretMu.Unlock()
		if err := validateSecretsConfig(appEnv); err != nil {
			return err
		}
		if err := validateLLMPIIConfig(appEnv); err != nil {
			return err
		}
		return validateBillingConfig(appEnv)
	}

	// Outside development (staging, production)
	if strings.TrimSpace(jwtSecret) == "" {
		return fmt.Errorf("JWT_SECRET must not be empty in %s environment", appEnv)
	}
	if len(jwtSecret) < 32 {
		return fmt.Errorf("JWT_SECRET must be at least 32 characters long in %s environment (got %d)", appEnv, len(jwtSecret))
	}
	if knownDefaultSecrets[strings.ToLower(jwtSecret)] {
		return fmt.Errorf("JWT_SECRET is set to an insecure known default in %s environment", appEnv)
	}

	jwtSecretMu.Lock()
	jwtSecretKey = []byte(jwtSecret)
	jwtSecretMu.Unlock()
	if err := validateSecretsConfig(appEnv); err != nil {
		return err
	}
	if err := validateLLMPIIConfig(appEnv); err != nil {
		return err
	}
	return validateBillingConfig(appEnv)
}

func envBool(key string, defaultVal bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return defaultVal
	}
	return strings.EqualFold(raw, "true") || raw == "1"
}

func isBillingEnabled() bool {
	return envBool("BILLING_ENABLED", false)
}

func isDarajaEnabled() bool {
	return envBool("DARAJA_ENABLED", false)
}

func isDarajaC2BEnabled() bool {
	return envBool("DARAJA_C2B_ENABLED", false)
}

func isDarajaRatibaEnabled() bool {
	return envBool("DARAJA_RATIBA_ENABLED", false)
}

func isPaystackEnabled() bool {
	return envBool("PAYSTACK_ENABLED", false)
}

func isVATRegistered() bool {
	return envBool("VAT_REGISTERED", false)
}

func getVATRate() int {
	raw := strings.TrimSpace(os.Getenv("VAT_RATE"))
	if raw == "" {
		return 16
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 || v > 100 {
		return 16
	}
	return v
}

func validateBillingConfig(appEnv string) error {
	if isDarajaEnabled() {
		darajaEnv := strings.ToLower(strings.TrimSpace(os.Getenv("DARAJA_ENV")))
		if darajaEnv != "sandbox" && darajaEnv != "production" {
			return fmt.Errorf("DARAJA_ENV must be 'sandbox' or 'production' when DARAJA_ENABLED=true")
		}
		required := []string{
			"DARAJA_CONSUMER_KEY",
			"DARAJA_CONSUMER_SECRET",
			"DARAJA_SHORTCODE",
			"DARAJA_PASSKEY",
			"DARAJA_CALLBACK_BASE_URL",
			"DARAJA_CALLBACK_TOKEN",
		}
		for _, k := range required {
			if strings.TrimSpace(os.Getenv(k)) == "" {
				return fmt.Errorf("%s is required when DARAJA_ENABLED=true", k)
			}
		}
		shortcode := strings.TrimSpace(os.Getenv("DARAJA_SHORTCODE"))
		if _, err := normalizeDarajaTransactionType(os.Getenv("DARAJA_TRANSACTION_TYPE")); err != nil {
			return err
		}
		cbBase := strings.ToLower(strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_BASE_URL")))
		if darajaEnv == "production" {
			if !strings.HasPrefix(cbBase, "https://") {
				return fmt.Errorf("DARAJA_CALLBACK_BASE_URL must use https:// when DARAJA_ENV=production")
			}
			if strings.Contains(cbBase, "localhost") || strings.Contains(cbBase, "127.0.0.1") {
				return fmt.Errorf("DARAJA_CALLBACK_BASE_URL cannot point to localhost in production")
			}
			if strings.Contains(cbBase, "mpesa") || strings.Contains(cbBase, "safaricom") {
				return fmt.Errorf("DARAJA_CALLBACK_BASE_URL must not contain forbidden words ('mpesa' or 'safaricom')")
			}
		}
		if appEnv == "production" && (darajaEnv != "production" || shortcode == "174379") {
			return fmt.Errorf("test/sandbox Daraja configuration is forbidden when APP_ENV=production")
		}
		if appEnv == "development" && darajaEnv == "production" {
			return fmt.Errorf("live production Daraja configuration is forbidden when APP_ENV=development")
		}
	}

	if rawCWMode := strings.ToLower(strings.TrimSpace(os.Getenv("CHATWOOT_WEBHOOK_ENFORCEMENT"))); rawCWMode != "" {
		if rawCWMode != "log" && rawCWMode != "enforce" {
			return fmt.Errorf("CHATWOOT_WEBHOOK_ENFORCEMENT must be 'log' or 'enforce' when set")
		}
	}

	if isPaystackEnabled() {
		secretKey := strings.TrimSpace(os.Getenv("PAYSTACK_SECRET_KEY"))
		publicURL := strings.TrimSpace(os.Getenv("PAYSTACK_PUBLIC_URL"))
		if secretKey == "" {
			return fmt.Errorf("PAYSTACK_SECRET_KEY is required when PAYSTACK_ENABLED=true")
		}
		if publicURL == "" {
			return fmt.Errorf("PAYSTACK_PUBLIC_URL is required when PAYSTACK_ENABLED=true")
		}
		if appEnv == "production" && strings.HasPrefix(secretKey, "sk_test_") {
			return fmt.Errorf("test Paystack key (sk_test_) is forbidden when APP_ENV=production")
		}
		if appEnv == "development" && strings.HasPrefix(secretKey, "sk_live_") {
			return fmt.Errorf("live Paystack key (sk_live_) is forbidden when APP_ENV=development")
		}
	}
	return nil
}

// getJWTSecret returns the validated JWT secret
func getJWTSecret() []byte {
	jwtSecretMu.RLock()
	if len(jwtSecretKey) > 0 {
		cp := append([]byte(nil), jwtSecretKey...)
		jwtSecretMu.RUnlock()
		return cp
	}
	jwtSecretMu.RUnlock()
	sec := os.Getenv("JWT_SECRET")
	if sec != "" {
		return []byte(sec)
	}
	return nil
}

func envFloat(key string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil || val < 0 {
		return fallback
	}
	return val
}

func getMetricsToken() string {
	return strings.TrimSpace(os.Getenv("METRICS_TOKEN"))
}

func getPlatformAlertEmail() string {
	return strings.TrimSpace(os.Getenv("PLATFORM_ALERT_EMAIL"))
}

func getLLMPriceInputPerM() float64 {
	return envFloat("LLM_PRICE_INPUT_PER_M", 0.59)
}

func getLLMPriceOutputPerM() float64 {
	return envFloat("LLM_PRICE_OUTPUT_PER_M", 0.79)
}

func getUSDKESRate() float64 {
	rate := envFloat("USD_KES_RATE", 129.0)
	if rate <= 0 {
		return 129.0
	}
	return rate
}
