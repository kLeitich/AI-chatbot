package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestSevenDayTrialEnforcementAndPlatformManagement(t *testing.T) {
	app, _, _, _, platTok := setupBillingTestApp(t)

	// 1. Register new clinic -> starts in 7-day free trial with 10 signup credits
	regBody := []byte(`{"company_name":"Kilimani Clinic","admin_email":"founder@kilimani.test","admin_password":"StrongPassword!123"}`)
	regReq := httptest.NewRequest("POST", "/auth/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regResp, err := app.Test(regReq, 10000)
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed: err=%v status=%v", err, regResp)
	}
	var regOut companyRegisterResponse
	_ = json.NewDecoder(regResp.Body).Decode(&regOut)

	var kilimani Tenant
	if err := db.Where("slug = ?", regOut.TenantID).First(&kilimani).Error; err != nil {
		t.Fatalf("failed loading tenant: %v", err)
	}
	kilimani.EmergencyNumber = "+254799000111"
	db.Save(&kilimani)

	var sub Subscription
	if err := db.Where("tenant_id = ?", kilimani.ID).First(&sub).Error; err != nil {
		t.Fatalf("expected subscription created on signup: %v", err)
	}
	if sub.Status != SubStatusTrialing || sub.Plan != "free" || sub.TrialEndsAt == nil {
		t.Fatalf("expected trialing subscription on free plan with trial_ends_at, got %+v", sub)
	}
	if diff := sub.TrialEndsAt.Sub(sub.PeriodStart); diff < 6*24*time.Hour || diff > 8*24*time.Hour {
		t.Fatalf("expected ~7-day trial duration, got %v", diff)
	}

	// Verify active trial allows online booking
	allowed, _, _ := CanTenantBookOnline(kilimani.ID, time.Now().UTC())
	if !allowed {
		t.Fatalf("expected online booking allowed during 7-day trial")
	}

	// 2. Expire the 7-day trial -> online booking & dashboard writes must be enforced/blocked
	expiredAt := time.Now().UTC().Add(-2 * time.Hour)
	db.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
		"trial_ends_at": &expiredAt,
		"period_end":    expiredAt,
	})

	allowedAfter, codeAfter, _ := CanTenantBookOnline(kilimani.ID, time.Now().UTC())
	if allowedAfter || codeAfter != ErrCodeTenantSuspended {
		t.Fatalf("expected booking blocked with TENANT_SUSPENDED after trial expiry, got allowed=%v code=%s", allowedAfter, codeAfter)
	}

	// Direct bookSlot fails with TENANT_SUSPENDED
	doc := Doctor{
		TenantID: kilimani.ID, Name: "Dr. Trial Test", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true,
	}
	db.Create(&doc)
	targetDate := nowInAppLocation().Add(48 * time.Hour).Format("2006-01-02")
	appt := Appointment{
		TenantID: kilimani.ID, PatientName: "Trial Blocked", Doctor: doc.Name,
		Date: targetDate, Time: "10:00", Reason: "checkup", Status: StatusConfirmed,
	}
	bErr := db.Transaction(func(tx *gorm.DB) error {
		_, innerErr := bookSlot(tx, kilimani.ID, &appt)
		return innerErr
	})
	var ce *InsufficientCreditsError
	if !errors.As(bErr, &ce) || ce.Code != ErrCodeTenantSuspended {
		t.Fatalf("expected TENANT_SUSPENDED on bookSlot after trial expiry, got %v", bErr)
	}

	// Dashboard write mutation blocked with 403 TENANT_SUSPENDED
	docReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", kilimani.Slug),
		strings.NewReader(`{"name":"Dr. Blocked","work_days":"Mon","work_start":"09:00","work_end":"17:00"}`))
	docReq.Header.Set("Authorization", "Bearer "+regOut.Token)
	docReq.Header.Set("Content-Type", "application/json")
	docResp, _ := app.Test(docReq, 10000)
	if docResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 read-only enforcement after trial expiry, got %d", docResp.StatusCode)
	}

	// Emergency safety path MUST stay unaffected even when trial expired & zero credits!
	emergReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/chat", kilimani.Slug),
		strings.NewReader(`{"message":"severe chest pain"}`))
	emergReq.Header.Set("Content-Type", "application/json")
	emergResp, _ := app.Test(emergReq, 10000)
	if emergResp.StatusCode != 200 {
		t.Fatalf("expected emergency chat 200 after trial expiry, got %d", emergResp.StatusCode)
	}

	// Daily job transitions expired trial -> suspended and emits trial_expired alert
	if err := RunDailyBillingJob(time.Now().UTC()); err != nil {
		t.Fatalf("RunDailyBillingJob failed: %v", err)
	}
	db.First(&sub, sub.ID)
	if sub.Status != SubStatusSuspended {
		t.Fatalf("expected suspended after daily job processed expired trial, got %s", sub.Status)
	}

	// 3. Platform admin can inspect plans + manage clinic subscription (set_trial, set_plan, set_status)
	plansReq := httptest.NewRequest("GET", "/platform/billing/plans", nil)
	plansReq.Header.Set("Authorization", "Bearer "+platTok)
	plansResp, _ := app.Test(plansReq, 10000)
	if plansResp.StatusCode != 200 {
		t.Fatalf("expected 200 on /platform/billing/plans, got %d", plansResp.StatusCode)
	}

	// Grant fresh 7-day trial via platform adjust
	trialAdjBody, _ := json.Marshal(map[string]interface{}{
		"type":     "set_trial",
		"quantity": 7,
		"reason":   "Granting fresh 7-day evaluation window for clinic onboarding",
	})
	trialAdjReq := httptest.NewRequest("POST", fmt.Sprintf("/platform/billing/tenants/%d/adjust", kilimani.ID), bytes.NewReader(trialAdjBody))
	trialAdjReq.Header.Set("Authorization", "Bearer "+platTok)
	trialAdjReq.Header.Set("Content-Type", "application/json")
	trialAdjResp, _ := app.Test(trialAdjReq, 10000)
	if trialAdjResp.StatusCode != 200 {
		t.Fatalf("expected 200 on set_trial adjust, got %d", trialAdjResp.StatusCode)
	}
	db.First(&sub, sub.ID)
	if sub.Status != SubStatusTrialing || sub.TrialEndsAt == nil || !sub.TrialEndsAt.After(time.Now().UTC()) {
		t.Fatalf("expected active trialing restored, got %+v", sub)
	}

	// Platform admin assigns Starter plan then updates status cleanly
	planAdjBody, _ := json.Marshal(map[string]interface{}{
		"type":   "set_plan",
		"plan":   "starter",
		"reason": "Clinic paid offline via bank transfer for Starter subscription",
	})
	planAdjReq := httptest.NewRequest("POST", fmt.Sprintf("/platform/billing/tenants/%d/adjust", kilimani.ID), bytes.NewReader(planAdjBody))
	planAdjReq.Header.Set("Authorization", "Bearer "+platTok)
	planAdjReq.Header.Set("Content-Type", "application/json")
	planAdjResp, _ := app.Test(planAdjReq, 10000)
	if planAdjResp.StatusCode != 200 {
		t.Fatalf("expected 200 on set_plan adjust, got %d", planAdjResp.StatusCode)
	}
	db.First(&sub, sub.ID)
	if sub.Plan != "starter" || sub.Status != SubStatusActive {
		t.Fatalf("expected starter active subscription, got %+v", sub)
	}

	stAdjBody, _ := json.Marshal(map[string]interface{}{
		"type":   "set_status",
		"status": "suspended",
		"reason": "Temporary compliance suspension pending clinic verification",
	})
	stAdjReq := httptest.NewRequest("POST", fmt.Sprintf("/platform/billing/tenants/%d/adjust", kilimani.ID), bytes.NewReader(stAdjBody))
	stAdjReq.Header.Set("Authorization", "Bearer "+platTok)
	stAdjReq.Header.Set("Content-Type", "application/json")
	stAdjResp, _ := app.Test(stAdjReq, 10000)
	if stAdjResp.StatusCode != 200 {
		t.Fatalf("expected 200 on set_status adjust, got %d", stAdjResp.StatusCode)
	}
	db.First(&sub, sub.ID)
	if sub.Status != SubStatusSuspended {
		t.Fatalf("expected suspended after set_status, got %s", sub.Status)
	}
}
