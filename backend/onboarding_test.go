package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func setupOnboardingTestApp() *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	app.Post("/auth/register", companyRegisterHandler)
	tenant := app.Group("/t/:tenant")
	tenant.Get("/doctors", listDoctors)
	admin := tenant.Group("/admin", jwtMiddleware, tenantUserMiddleware)
	admin.Post("/doctors", requirePermission(PermDoctorsManage), createDoctor)
	admin.Get("/onboarding", getClinicOnboardingHandler)
	admin.Patch("/onboarding", requirePermission(PermSettingsManage), updateClinicOnboardingHandler)
	admin.Get("/settings", requirePermission(PermSettingsManage), getTenantSettingsHandler)
	admin.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	return app
}

func TestClinicOnboardingLifecycleAndDoctorVisibility(t *testing.T) {
	setupTestDB(t)
	t.Setenv("JWT_SECRET", "test-secret-onboarding-key")
	app := setupOnboardingTestApp()

	// 1. Register new clinic -> onboarding starts incomplete at step 1
	regPayload, _ := json.Marshal(map[string]string{
		"company_name":   "Horizon Family Care",
		"admin_email":    "founder@horizoncare.test",
		"admin_password": "StrongPassword!123",
	})
	regReq := httptest.NewRequest("POST", "/auth/register", bytes.NewReader(regPayload))
	regReq.Header.Set("Content-Type", "application/json")
	regResp, err := app.Test(regReq, 10000)
	if err != nil {
		t.Fatalf("register request failed: %v", err)
	}
	if regResp.StatusCode != 201 {
		t.Fatalf("expected 201 on register, got %d", regResp.StatusCode)
	}

	var regBody companyRegisterResponse
	if err := json.NewDecoder(regResp.Body).Decode(&regBody); err != nil {
		t.Fatalf("failed to decode register response: %v", err)
	}
	if regBody.OnboardingCompleted {
		t.Fatalf("expected newly registered clinic to have onboarding_completed=false")
	}

	// 2. Fetch onboarding status -> incomplete, step 1, 0 doctors
	obReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/onboarding", regBody.TenantID), nil)
	obReq.Header.Set("Authorization", "Bearer "+regBody.Token)
	obResp, err := app.Test(obReq, 10000)
	if err != nil || obResp.StatusCode != 200 {
		t.Fatalf("expected 200 on GET onboarding, got err=%v status=%d", err, obResp.StatusCode)
	}
	if obResp.Header.Get("Cache-Control") == "" {
		t.Fatalf("expected Cache-Control header on onboarding endpoint")
	}

	// 3. Add a doctor and verify GET /t/:tenant/doctors returns it with Cache-Control: no-store
	docPayload, _ := json.Marshal(map[string]interface{}{
		"name":         "Dr. Paul Oboth",
		"specialty":    "Cardiology",
		"work_days":    "Mon,Tue,Wed,Thu,Fri",
		"work_start":   "09:00",
		"work_end":     "17:00",
		"slot_minutes": 30,
	})
	docReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", regBody.TenantID), bytes.NewReader(docPayload))
	docReq.Header.Set("Content-Type", "application/json")
	docReq.Header.Set("Authorization", "Bearer "+regBody.Token)
	docResp, err := app.Test(docReq, 10000)
	if err != nil || docResp.StatusCode != 201 {
		t.Fatalf("expected 201 on create doctor, got err=%v status=%d", err, docResp.StatusCode)
	}

	listReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/doctors", regBody.TenantID), nil)
	listResp, err := app.Test(listReq, 10000)
	if err != nil || listResp.StatusCode != 200 {
		t.Fatalf("expected 200 on GET /t/:tenant/doctors, got err=%v status=%d", err, listResp.StatusCode)
	}
	if listResp.Header.Get("Cache-Control") != "no-store, no-cache, must-revalidate" {
		t.Fatalf("expected no-store Cache-Control on /doctors, got %q", listResp.Header.Get("Cache-Control"))
	}
	var docs []Doctor
	if err := json.NewDecoder(listResp.Body).Decode(&docs); err != nil {
		t.Fatalf("failed to decode doctors list: %v", err)
	}
	if len(docs) != 1 || docs[0].Name != "Dr. Paul Oboth" {
		t.Fatalf("expected newly created doctor 'Dr. Paul Oboth' in /doctors, got %+v", docs)
	}

	// 4. Advance through step 5 (WhatsApp + Subscription) and complete clinic onboarding at step 6
	step5Payload, _ := json.Marshal(map[string]interface{}{
		"onboarding_step": 5,
	})
	step5Req := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/onboarding", regBody.TenantID), bytes.NewReader(step5Payload))
	step5Req.Header.Set("Content-Type", "application/json")
	step5Req.Header.Set("Authorization", "Bearer "+regBody.Token)
	step5Resp, _ := app.Test(step5Req, 10000)
	if step5Resp.StatusCode != 200 {
		t.Fatalf("expected 200 on onboarding_step 5, got %d", step5Resp.StatusCode)
	}

	settingsPayload, _ := json.Marshal(map[string]interface{}{
		"name":                 "Horizon Family Clinic",
		"phone":                "+254712345678",
		"chatwoot_enabled":     true,
		"chatwoot_api_token":   "cw-token-123",
		"chatwoot_inbox_id":    5,
		"onboarding_step":      6,
		"onboarding_completed": true,
	})
	patchReq := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", regBody.TenantID), bytes.NewReader(settingsPayload))
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("Authorization", "Bearer "+regBody.Token)
	patchResp, err := app.Test(patchReq, 10000)
	if err != nil || patchResp.StatusCode != 200 {
		t.Fatalf("expected 200 on PATCH settings, got err=%v status=%d", err, patchResp.StatusCode)
	}

	obReq2 := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/onboarding", regBody.TenantID), nil)
	obReq2.Header.Set("Authorization", "Bearer "+regBody.Token)
	obResp2, _ := app.Test(obReq2, 10000)
	var obState map[string]interface{}
	if err := json.NewDecoder(obResp2.Body).Decode(&obState); err != nil {
		t.Fatalf("failed to decode onboarding response: %v", err)
	}
	if obState["onboarding_completed"] != true {
		t.Fatalf("expected onboarding_completed=true after completion, got %v", obState["onboarding_completed"])
	}
	if int(obState["doctor_count"].(float64)) != 1 {
		t.Fatalf("expected doctor_count=1, got %v", obState["doctor_count"])
	}
	if obState["whatsapp_connected"] != true {
		t.Fatalf("expected whatsapp_connected=true, got %v", obState["whatsapp_connected"])
	}
	if obState["subscription_status"] != SubStatusTrialing {
		t.Fatalf("expected subscription_status=trialing, got %v", obState["subscription_status"])
	}
}
