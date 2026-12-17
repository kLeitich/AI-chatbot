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

func TestFourteenDayLazyTrialEnforcementAndPlatformManagement(t *testing.T) {
	app, _, _, _, platTok := setupBillingTestApp(t)

	// 1. Register new clinic -> starts in lazy-clock free trial with 10 signup credits (clock does NOT tick until doctor + booking link enabled)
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
	if sub.Status != SubStatusTrialing || sub.Plan != "free" || sub.TrialStartedAt != nil || sub.TrialEndsAt != nil {
		t.Fatalf("expected lazy trialing subscription on free plan with nil trial_started_at/trial_ends_at before doctor setup, got %+v", sub)
	}
	lotRem, _, netBal, _, _ := ComputeTenantBalanceTx(db, kilimani.ID, time.Now().UTC())
	if lotRem != SignupGrantCredits || netBal != 10 {
		t.Fatalf("expected %d (10) signup trial credits, got lotRem=%d netBal=%d", SignupGrantCredits, lotRem, netBal)
	}

	// Creating an active doctor with working hours + booking_link_enabled starts the 14-day clock
	docAddReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", kilimani.Slug),
		strings.NewReader(`{"name":"Dr. Trial Test","work_days":"Mon,Tue,Wed,Thu,Fri,Sat,Sun","work_start":"08:00","work_end":"18:00","slot_minutes":30}`))
	docAddReq.Header.Set("Authorization", "Bearer "+regOut.Token)
	docAddReq.Header.Set("Content-Type", "application/json")
	docAddResp, _ := app.Test(docAddReq, 10000)
	if docAddResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating first doctor, got %d", docAddResp.StatusCode)
	}

	db.Where("tenant_id = ?", kilimani.ID).First(&sub)
	if sub.TrialStartedAt == nil || sub.TrialEndsAt == nil {
		t.Fatalf("expected trial clock to start once active doctor + booking_link_enabled present, got %+v", sub)
	}
	if diff := sub.TrialEndsAt.Sub(*sub.TrialStartedAt); diff < 13*24*time.Hour || diff > 15*24*time.Hour {
		t.Fatalf("expected ~14-day trial duration, got %v", diff)
	}

	// Verify active trial allows online booking
	allowed, _, _ := CanTenantBookOnline(kilimani.ID, time.Now().UTC())
	if !allowed {
		t.Fatalf("expected online booking allowed during 14-day trial")
	}

	// 2. Expire the 14-day trial -> online booking & dashboard writes must be enforced/blocked
	expiredAt := time.Now().UTC().Add(-2 * time.Hour)
	db.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
		"trial_ends_at": &expiredAt,
		"period_end":    expiredAt,
	})

	allowedAfter, codeAfter, _ := CanTenantBookOnline(kilimani.ID, time.Now().UTC())
	if allowedAfter || codeAfter != ErrCodeTenantSuspended {
		t.Fatalf("expected booking blocked with TENANT_SUSPENDED after trial expiry, got allowed=%v code=%s", allowedAfter, codeAfter)
	}

	targetDate := nowInAppLocation().Add(48 * time.Hour).Format("2006-01-02")
	appt := Appointment{
		TenantID: kilimani.ID, PatientName: "Trial Blocked", Doctor: "Dr. Trial Test",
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

func TestTrialEndsImmediatelyWhenTenCreditsExhaustedBeforeFourteenDays(t *testing.T) {
	app, _, _, _, _ := setupBillingTestApp(t)

	// 1. Register clinic -> 14-day trial + 10 free credits
	regBody := []byte(`{"company_name":"Westlands Trial Clinic","admin_email":"trial10@westlands.test","admin_password":"StrongPassword!123"}`)
	regReq := httptest.NewRequest("POST", "/auth/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regResp, err := app.Test(regReq, 10000)
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed: err=%v status=%v", err, regResp)
	}
	var regOut companyRegisterResponse
	_ = json.NewDecoder(regResp.Body).Decode(&regOut)

	var tenant Tenant
	if err := db.Where("slug = ?", regOut.TenantID).First(&tenant).Error; err != nil {
		t.Fatalf("failed loading tenant: %v", err)
	}
	doc := Doctor{
		TenantID: tenant.ID, Name: "Dr. Ten Credits", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart: "08:00", WorkEnd: "20:00", SlotMinutes: 30, Active: true,
	}
	db.Create(&doc)

	targetDate := nowInAppLocation().Add(48 * time.Hour).Format("2006-01-02")
	slots := []string{"09:00", "09:30", "10:00", "10:30", "11:00", "11:30", "12:00", "12:30", "13:00", "13:30"}

	// Book 9 appointments -> trial remains active with 1 credit remaining
	for i := 0; i < 9; i++ {
		appt := Appointment{
			TenantID: tenant.ID, PatientName: fmt.Sprintf("Trial P%d", i+1), Doctor: doc.Name,
			Date: targetDate, Time: slots[i], Reason: "checkup", Status: StatusConfirmed,
		}
		bErr := db.Transaction(func(tx *gorm.DB) error {
			_, innerErr := bookSlot(tx, tenant.ID, &appt)
			return innerErr
		})
		if bErr != nil {
			t.Fatalf("booking %d of 10 failed: %v", i+1, bErr)
		}
	}

	var subMid Subscription
	db.Where("tenant_id = ?", tenant.ID).First(&subMid)
	if subMid.Status != SubStatusTrialing {
		t.Fatalf("expected status=trialing while 1 credit remains before 14 days, got %s", subMid.Status)
	}
	if allowed, _, _ := CanTenantBookOnline(tenant.ID, time.Now().UTC()); !allowed {
		t.Fatalf("expected online booking allowed while 1 trial credit remains")
	}

	// 10th booking consumes last free credit -> trial period MUST end immediately (even though <14 days elapsed)
	appt10 := Appointment{
		TenantID: tenant.ID, PatientName: "Trial P10", Doctor: doc.Name,
		Date: targetDate, Time: slots[9], Reason: "checkup", Status: StatusConfirmed,
	}
	bErr10 := db.Transaction(func(tx *gorm.DB) error {
		_, innerErr := bookSlot(tx, tenant.ID, &appt10)
		return innerErr
	})
	if bErr10 != nil {
		t.Fatalf("10th booking should succeed using the last trial credit, got %v", bErr10)
	}

	var subAfter Subscription
	db.Where("tenant_id = ?", tenant.ID).First(&subAfter)
	if subAfter.Status != SubStatusSuspended || subAfter.GraceDebt != 0 {
		t.Fatalf("expected trial to end immediately (status=suspended, grace_debt=0) after 10th credit spent, got %+v", subAfter)
	}

	// 11th online booking must be blocked (no grace bookings allowed on free trial)
	allowed11, code11, _ := CanTenantBookOnline(tenant.ID, time.Now().UTC())
	if allowed11 || code11 != ErrCodeTenantSuspended {
		t.Fatalf("expected 11th online booking blocked with TENANT_SUSPENDED, got allowed=%v code=%s", allowed11, code11)
	}
	appt11 := Appointment{
		TenantID: tenant.ID, PatientName: "Trial P11 Blocked", Doctor: doc.Name,
		Date: targetDate, Time: "14:00", Reason: "checkup", Status: StatusConfirmed,
	}
	bErr11 := db.Transaction(func(tx *gorm.DB) error {
		_, innerErr := bookSlot(tx, tenant.ID, &appt11)
		return innerErr
	})
	var ce *InsufficientCreditsError
	if !errors.As(bErr11, &ce) || ce.Code != ErrCodeTenantSuspended {
		t.Fatalf("expected 11th bookSlot blocked with TENANT_SUSPENDED, got %v", bErr11)
	}

	// Billing status reports trial_active=false, trial_expired=true, balance=0
	billReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing", tenant.Slug), nil)
	billReq.Header.Set("Authorization", "Bearer "+regOut.Token)
	billResp, _ := app.Test(billReq, 10000)
	if billResp.StatusCode != 200 {
		t.Fatalf("expected 200 GET /admin/billing, got %d", billResp.StatusCode)
	}
	var billData map[string]interface{}
	_ = json.NewDecoder(billResp.Body).Decode(&billData)
	if billData["trial_active"] != false || billData["trial_expired"] != true || billData["status"] != SubStatusSuspended {
		t.Fatalf("expected trial_active=false, trial_expired=true, status=suspended; got %+v", billData)
	}

	// Dashboard write mutations become read-only (403) while emergency safety chat remains 200
	docReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", tenant.Slug),
		strings.NewReader(`{"name":"Dr. Blocked After 5","work_days":"Mon","work_start":"09:00","work_end":"17:00"}`))
	docReq.Header.Set("Authorization", "Bearer "+regOut.Token)
	docReq.Header.Set("Content-Type", "application/json")
	docResp, _ := app.Test(docReq, 10000)
	if docResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 read-only dashboard after 5 credits exhausted, got %d", docResp.StatusCode)
	}

	emergReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/chat", tenant.Slug),
		strings.NewReader(`{"message":"severe chest pain"}`))
	emergReq.Header.Set("Content-Type", "application/json")
	emergResp, _ := app.Test(emergReq, 10000)
	if emergResp.StatusCode != 200 {
		t.Fatalf("expected emergency chat 200 after trial credits exhausted, got %d", emergResp.StatusCode)
	}
}
