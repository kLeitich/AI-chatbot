package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestValidateConfig(t *testing.T) {
	tests := []struct {
		name      string
		appEnv    string
		jwtSecret string
		wantErr   bool
		errSubstr string
	}{
		// Development environment allows empty or short secrets for local testing convenience
		{
			name:      "Dev allows empty secret",
			appEnv:    "development",
			jwtSecret: "",
			wantErr:   false,
		},
		{
			name:      "Dev allows short secret",
			appEnv:    "development",
			jwtSecret: "short",
			wantErr:   false,
		},
		{
			name:      "Dev allows default secret",
			appEnv:    "development",
			jwtSecret: "supersecret",
			wantErr:   false,
		},

		// Unset APP_ENV fails closed to production
		{
			name:      "Unset APP_ENV fails closed and rejects empty secret",
			appEnv:    "",
			jwtSecret: "",
			wantErr:   true,
			errSubstr: "must not be empty",
		},
		{
			name:      "Unset APP_ENV fails closed and rejects weak secret",
			appEnv:    "",
			jwtSecret: "weak-secret",
			wantErr:   true,
			errSubstr: "at least 32 characters",
		},
		{
			name:      "Unset APP_ENV fails closed and accepts valid 32+ char secret",
			appEnv:    "",
			jwtSecret: "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!",
			wantErr:   false,
		},

		// Invalid APP_ENV is rejected
		{
			name:      "Invalid APP_ENV is rejected",
			appEnv:    "invalid_env",
			jwtSecret: "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!",
			wantErr:   true,
			errSubstr: "invalid APP_ENV",
		},
		{
			name:      "Arbitrary APP_ENV like 'test' is rejected",
			appEnv:    "test",
			jwtSecret: "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!",
			wantErr:   true,
			errSubstr: "invalid APP_ENV",
		},

		// Production environment strictly enforces non-empty, >=32 length, non-default
		{
			name:      "Prod rejects empty secret",
			appEnv:    "production",
			jwtSecret: "",
			wantErr:   true,
			errSubstr: "must not be empty",
		},
		{
			name:      "Prod rejects whitespace-only secret",
			appEnv:    "production",
			jwtSecret: "    ",
			wantErr:   true,
			errSubstr: "must not be empty",
		},
		{
			name:      "Prod rejects secret under 32 chars",
			appEnv:    "production",
			jwtSecret: "too-short-jwt-secret-under-32",
			wantErr:   true,
			errSubstr: "at least 32 characters",
		},
		{
			name:      "Prod rejects known default supersecret",
			appEnv:    "production",
			jwtSecret: "supersecret",
			wantErr:   true,
			errSubstr: "at least 32 characters",
		},
		{
			name:      "Prod rejects known 32-char default numeric secret",
			appEnv:    "production",
			jwtSecret: "12345678901234567890123456789012",
			wantErr:   true,
			errSubstr: "insecure known default",
		},
		{
			name:      "Prod rejects compose dev default key",
			appEnv:    "production",
			jwtSecret: "your-development-only-jwt-secret-key-32-chars!",
			wantErr:   true,
			errSubstr: "insecure known default",
		},
		{
			name:      "Prod rejects known dev default key",
			appEnv:    "production",
			jwtSecret: "dev_insecure_jwt_secret_change_in_production",
			wantErr:   true,
			errSubstr: "insecure known default",
		},
		{
			name:      "Staging rejects weak secret",
			appEnv:    "staging",
			jwtSecret: "weak-staging-secret",
			wantErr:   true,
			errSubstr: "at least 32 characters",
		},
		{
			name:      "Prod accepts strong 32+ char secret",
			appEnv:    "production",
			jwtSecret: "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!",
			wantErr:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateConfig(tc.appEnv, tc.jwtSecret)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Expected error for env=%s, secret=%q, but got nil", tc.appEnv, tc.jwtSecret)
				}
				if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
					t.Errorf("Expected error containing %q, got: %v", tc.errSubstr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("Expected no error for env=%s, secret=%q, got: %v", tc.appEnv, tc.jwtSecret, err)
				}
			}
		})
	}
}

func TestIsAllowedCORSOrigin(t *testing.T) {
	// 1. Strict exact-origin mode (without *.booka.co.ke listed)
	exactOnly := []string{
		"https://www.booka.co.ke",
		"https://custom-clinic.com",
		"https://ai-chatbot-prod.vercel.app",
		"*.partner-health.org", // wildcards other than listed *.booka.co.ke must never expand
		"*.vercel.app",         // wildcard Vercel origins must never be accepted
	}

	exactTests := []struct {
		origin  string
		allowed bool
	}{
		{"https://www.booka.co.ke", true},
		{"https://custom-clinic.com", true},
		{"https://ai-chatbot-prod.vercel.app", true},
		// *.booka.co.ke NOT listed -> subdomains & root must be rejected unless exact-listed
		{"https://admin.booka.co.ke", false},
		{"https://booka.co.ke", false},
		// Arbitrary / wildcard vercel.app rejected
		{"https://ai-chatbot-gamma-blue-98.vercel.app", false},
		{"https://booka-preview.vercel.app", false},
		{"https://random-attacker.vercel.app", false},
		{"https://evil-vercel.app.attacker.com", false},
		{"http://vercel.app", false},
		// Generic *.domain wildcards rejected
		{"https://sub.partner-health.org", false},
		// Unlisted localhost & render origins rejected unless configured
		{"http://localhost:3000", false},
		{"https://ai-chatbot-1vkx.onrender.com", false},
		{"https://malicious-site.com", false},
		{"", false},
	}

	for _, tc := range exactTests {
		got := isAllowedCORSOrigin(tc.origin, exactOnly)
		if got != tc.allowed {
			t.Errorf("exactOnly isAllowedCORSOrigin(%q) = %v, want %v", tc.origin, got, tc.allowed)
		}
	}

	// 2. Allowing *.booka.co.ke ONLY when explicitly listed
	withBookaWildcard := []string{
		"https://booka.co.ke",
		"*.booka.co.ke",
	}
	bookaTests := []struct {
		origin  string
		allowed bool
	}{
		{"https://booka.co.ke", true},
		{"https://www.booka.co.ke", true},
		{"https://admin.booka.co.ke", true},
		{"https://clinic-1.app.booka.co.ke", true},
		{"http://admin.booka.co.ke", false},               // must be HTTPS
		{"https://evil-booka.co.ke", false},               // suffix spoof
		{"https://sub.booka.co.ke.attacker.com", false},   // suffix spoof
		{"https://evil.com/@www.booka.co.ke", false},      // userinfo injection
		{"https://ai-chatbot-preview.vercel.app", false},  // no Vercel wildcard
		{"https://sub.booka.co.ke:8443", false},           // unexpected port
	}
	for _, tc := range bookaTests {
		got := isAllowedCORSOrigin(tc.origin, withBookaWildcard)
		if got != tc.allowed {
			t.Errorf("withBookaWildcard isAllowedCORSOrigin(%q) = %v, want %v", tc.origin, got, tc.allowed)
		}
	}
}

func TestResolveConfiguredCORSOriginsAndMiddleware(t *testing.T) {
	// Production env with explicit CORS_ALLOWED_ORIGINS drops wildcard Vercel origins and allows exact + listed *.booka.co.ke
	t.Setenv("APP_ENV", "production")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://custom-clinic.com, *.vercel.app, https://ai-chatbot*.vercel.app, *.booka.co.ke, *.evil.org")
	t.Setenv("FRONTEND_URL", "https://ignored-when-explicit.example.com")

	resolved := resolveConfiguredCORSOrigins("production")
	if !isAllowedCORSOrigin("https://custom-clinic.com", resolved) {
		t.Fatalf("expected exact origin from CORS_ALLOWED_ORIGINS to be allowed; resolved=%v", resolved)
	}
	if !isAllowedCORSOrigin("https://portal.booka.co.ke", resolved) {
		t.Fatalf("expected https://portal.booka.co.ke when *.booka.co.ke is listed; resolved=%v", resolved)
	}
	for _, forbidden := range []string{
		"https://ai-chatbot-preview.vercel.app",
		"https://booka-front.vercel.app",
		"https://sub.evil.org",
		"http://localhost:3000",
		"https://ignored-when-explicit.example.com",
	} {
		if isAllowedCORSOrigin(forbidden, resolved) {
			t.Fatalf("expected %q to be rejected in production, resolved=%v", forbidden, resolved)
		}
	}

	// Production env with empty CORS_ALLOWED_ORIGINS does NOT auto-allow *.vercel.app or *.booka.co.ke
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("FRONTEND_URL", "")
	t.Setenv("ALLOWED_ORIGINS", "https://evil-*.vercel.app")
	prodEmpty := resolveConfiguredCORSOrigins("production")
	if len(prodEmpty) != 0 {
		t.Fatalf("expected no origins in production when unset/wildcard-only, got %v", prodEmpty)
	}

	// Middleware HTTP enforcement check
	app := fiber.New()
	app.Use(newCORSMiddleware(resolved))
	app.Get("/ping", func(c *fiber.Ctx) error { return c.SendString("ok") })

	okReq := httptest.NewRequest("GET", "/ping", nil)
	okReq.Header.Set("Origin", "https://portal.booka.co.ke")
	okResp, err := app.Test(okReq, 5000)
	if err != nil {
		t.Fatalf("middleware request failed: %v", err)
	}
	if got := okResp.Header.Get("Access-Control-Allow-Origin"); got != "https://portal.booka.co.ke" {
		t.Fatalf("expected Access-Control-Allow-Origin=https://portal.booka.co.ke, got %q", got)
	}

	badReq := httptest.NewRequest("GET", "/ping", nil)
	badReq.Header.Set("Origin", "https://ai-chatbot-gamma.vercel.app")
	badResp, err := app.Test(badReq, 5000)
	if err != nil {
		t.Fatalf("middleware request failed: %v", err)
	}
	if got := badResp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty Access-Control-Allow-Origin for Vercel wildcard in production, got %q", got)
	}
}
