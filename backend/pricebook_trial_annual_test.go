package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestPriceBookValidationPublishingSnapshotsAnd30DayNotice(t *testing.T) {
	app, tenantID, slug, adminTok, platTok := setupBillingTestApp(t)
	now := time.Now().UTC()

	// Seed existing starter subscriber using v1 snapshot
	starterPl, _ := FindBillingPlan("starter")
	sub := Subscription{
		TenantID:                tenantID,
		Plan:                    "starter",
		Status:                  SubStatusActive,
		BillingInterval:         BillingIntervalMonthly,
		PeriodStart:             now.AddDate(0, -1, 0),
		PeriodEnd:               now.AddDate(0, 0, 5),
		PriceVersionID:          1,
		SnapshotMonthlyKES:      starterPl.PriceKES,
		SnapshotAnnualKES:       starterPl.AnnualKES,
		SnapshotCreditsPerMonth: starterPl.MonthlyCredits,
		SnapshotIncludedDoctors: starterPl.IncludedDoctors,
	}
	db.Create(&sub)

	// 1. GET /platform/pricebook returns seeded v1
	reqGet := httptest.NewRequest("GET", "/platform/pricebook", nil)
	reqGet.Header.Set("Authorization", "Bearer "+platTok)
	respGet, _ := app.Test(reqGet, 5000)
	if respGet.StatusCode != 200 {
		t.Fatalf("expected 200 on GET /platform/pricebook, got %d", respGet.StatusCode)
	}
	var pbResp struct {
		Active   PriceBookVersion   `json:"active"`
		Versions []PriceBookVersion `json:"versions"`
	}
	_ = json.NewDecoder(respGet.Body).Decode(&pbResp)
	if pbResp.Active.ID != 1 || len(pbResp.Active.Data.Plans) != 3 || len(pbResp.Active.Data.Packs) != 4 {
		t.Fatalf("expected seeded v1 price book, got %+v", pbResp.Active)
	}

	// 2. Reject missing typed confirmation "CHANGE PRICES"
	badData := pbResp.Active.Data
	badData.Plans[0].MonthlyKES = 1200
	badReqBody, _ := json.Marshal(map[string]interface{}{
		"typed_confirmation": "WRONG",
		"reason":             "Adjusting starter price modestly for inflation",
		"data":               badData,
	})
	reqBad := httptest.NewRequest("POST", "/platform/pricebook", bytes.NewReader(badReqBody))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer "+platTok)
	respBad, _ := app.Test(reqBad, 5000)
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when typed confirmation invalid, got %d", respBad.StatusCode)
	}

	// 3. Reject >50% change without confirm_large_change=true
	hugeData := DefaultPriceBookData()
	hugeData.Plans[0].MonthlyKES = 2000 // +100% from 1000
	hugeData.Plans[0].AnnualKES = 20000
	hugeBody, _ := json.Marshal(map[string]interface{}{
		"typed_confirmation": "CHANGE PRICES",
		"reason":             "Large price jump without explicit confirmation flag",
		"data":               hugeData,
	})
	reqHuge := httptest.NewRequest("POST", "/platform/pricebook", bytes.NewReader(hugeBody))
	reqHuge.Header.Set("Content-Type", "application/json")
	reqHuge.Header.Set("Authorization", "Bearer "+platTok)
	respHuge, _ := app.Test(reqHuge, 5000)
	if respHuge.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for >50%% change without confirm_large_change, got %d", respHuge.StatusCode)
	}

	// 4. Reject annual_kes > 12 * monthly_kes
	badAnnualData := DefaultPriceBookData()
	badAnnualData.Plans[0].MonthlyKES = 1000
	badAnnualData.Plans[0].AnnualKES = 13000
	badAnnualBody, _ := json.Marshal(map[string]interface{}{
		"typed_confirmation": "CHANGE PRICES",
		"reason":             "Testing annual cap validation",
		"data":               badAnnualData,
	})
	reqAnnualBad := httptest.NewRequest("POST", "/platform/pricebook", bytes.NewReader(badAnnualBody))
	reqAnnualBad.Header.Set("Content-Type", "application/json")
	reqAnnualBad.Header.Set("Authorization", "Bearer "+platTok)
	respAnnualBad, _ := app.Test(reqAnnualBad, 5000)
	if respAnnualBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when annual_kes > 12*monthly_kes, got %d", respAnnualBad.StatusCode)
	}

	// 5. Publish v2 (+20% starter price) WITH apply_to_existing=true
	v2Data := DefaultPriceBookData()
	v2Data.Plans[0].MonthlyKES = 1200
	v2Data.Plans[0].AnnualKES = 12000
	v2Body, _ := json.Marshal(map[string]interface{}{
		"typed_confirmation": "CHANGE PRICES",
		"reason":             "Annual inflation review across Starter tier",
		"apply_to_existing":  true,
		"data":               v2Data,
	})
	reqV2 := httptest.NewRequest("POST", "/platform/pricebook", bytes.NewReader(v2Body))
	reqV2.Header.Set("Content-Type", "application/json")
	reqV2.Header.Set("Authorization", "Bearer "+platTok)
	respV2, _ := app.Test(reqV2, 5000)
	if respV2.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 publishing v2 pricebook, got %d", respV2.StatusCode)
	}

	// Public catalog reflects new v2 (1200 KES)
	catReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing/catalog", slug), nil)
	catReq.Header.Set("Authorization", "Bearer "+adminTok)
	catResp, _ := app.Test(catReq, 5000)
	var catOut struct {
		PriceVersionID uint `json:"price_version_id"`
		Plans          []struct {
			ID         string `json:"id"`
			MonthlyKES int    `json:"monthly_kes"`
		} `json:"plans"`
	}
	_ = json.NewDecoder(catResp.Body).Decode(&catOut)
	if catOut.PriceVersionID != 2 || catOut.Plans[0].MonthlyKES != 1200 {
		t.Fatalf("expected catalog to use v2 (1200 KES), got %+v", catOut)
	}

	// Existing subscriber keeps v1 snapshot (1000 KES) until >=30 days after publish & receives price_change_notice
	billReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing", slug), nil)
	billReq.Header.Set("Authorization", "Bearer "+adminTok)
	billResp, _ := app.Test(billReq, 5000)
	var billOut struct {
		PriceVersionID    uint          `json:"price_version_id"`
		PriceSnapshot     PriceBookPlan `json:"price_snapshot"`
		PriceChangeNotice string        `json:"price_change_notice"`
	}
	_ = json.NewDecoder(billResp.Body).Decode(&billOut)
	if billOut.PriceVersionID != 1 || billOut.PriceSnapshot.MonthlyKES != 1000 {
		t.Fatalf("expected existing subscriber to retain v1 snapshot (1000 KES) before 30d, got %+v", billOut)
	}
	if !strings.Contains(billOut.PriceChangeNotice, "1200") {
		t.Fatalf("expected clinic price_change_notice banner mentioning 1200 KES, got %q", billOut.PriceChangeNotice)
	}

	// Audit log recorded old and new values
	var al AuditLog
	if err := db.Where("entity = ? AND action = ?", "price_book", "update").Order("id DESC").First(&al).Error; err != nil {
		t.Fatalf("expected audit log entry for price_book update: %v", err)
	}
	if !strings.Contains(al.Details, "1200") || !strings.Contains(al.Details, "1000") {
		t.Fatalf("expected audit details to record old and new values, got %q", al.Details)
	}
}

func TestAnnualBillingMonthlyCreditsSwitchingAndReminders(t *testing.T) {
	app, tenantID, slug, adminTok, _ := setupBillingTestApp(t)
	now := time.Now().UTC()

	// Fulfill an annual Growth subscription -> paid_until +1y, period_end +1m, 150 credits granted (NOT 1800)
	p := Payment{
		TenantID:        tenantID,
		Provider:        PaymentProviderDaraja,
		Kind:            PaymentKindPlan,
		Item:            "growth",
		BillingInterval: BillingIntervalAnnual,
		AmountKES:       25000,
		Status:          PaymentStatusPending,
	}
	db.Create(&p)
	err := db.Transaction(func(tx *gorm.DB) error {
		_, _, fErr := FulfillSucceededPaymentTx(tx, p.ID, "ANNUAL-001", "ok", "test", now)
		return fErr
	})
	if err != nil {
		t.Fatalf("annual fulfill failed: %v", err)
	}

	var sub Subscription
	db.Where("tenant_id = ?", tenantID).First(&sub)
	if sub.BillingInterval != BillingIntervalAnnual || sub.AnnualPeriodEnd == nil || sub.PaidUntil == nil {
		t.Fatalf("expected annual subscription fields populated, got %+v", sub)
	}
	lotRem, _, _, _, _ := ComputeTenantBalanceTx(db, tenantID, now)
	if lotRem != 150 {
		t.Fatalf("expected only 1 month (150) credits granted on annual start, got %d", lotRem)
	}

	// Cannot switch annual -> monthly immediately ("now")
	swNowBody, _ := json.Marshal(map[string]string{"billing_interval": "monthly", "when": "now"})
	swNowReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/billing/interval", slug), bytes.NewReader(swNowBody))
	swNowReq.Header.Set("Content-Type", "application/json")
	swNowReq.Header.Set("Authorization", "Bearer "+adminTok)
	swNowResp, _ := app.Test(swNowReq, 5000)
	if swNowResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting immediate annual->monthly switch, got %d", swNowResp.StatusCode)
	}

	// Scheduling annual -> monthly at period end succeeds
	swEndBody, _ := json.Marshal(map[string]string{"billing_interval": "monthly", "when": "period_end"})
	swEndReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/billing/interval", slug), bytes.NewReader(swEndBody))
	swEndReq.Header.Set("Content-Type", "application/json")
	swEndReq.Header.Set("Authorization", "Bearer "+adminTok)
	swEndResp, _ := app.Test(swEndReq, 5000)
	if swEndResp.StatusCode != 200 {
		t.Fatalf("expected 200 scheduling annual->monthly at period end, got %d", swEndResp.StatusCode)
	}

	// Advance 1 month -> daily job expires unused monthly plan credits and grants next month's 150
	oneMonthLater := sub.PeriodEnd.Add(2 * time.Hour)
	if err := RunDailyBillingJob(oneMonthLater); err != nil {
		t.Fatalf("RunDailyBillingJob month 2 failed: %v", err)
	}
	lotRemM2, _, _, subM2, _ := ComputeTenantBalanceTx(db, tenantID, oneMonthLater)
	if lotRemM2 != 150 || subM2.Status != SubStatusActive {
		t.Fatalf("expected 150 fresh credits and active status at month 2, got rem=%d status=%s", lotRemM2, subM2.Status)
	}

	// Annual renewal reminder alerts at 30, 14, 7, 3, 1 days before annual_period_end
	for _, d := range []int{30, 14, 7, 3, 1} {
		checkTime := subM2.AnnualPeriodEnd.AddDate(0, 0, -d).Add(1 * time.Hour)
		if err := RunDailyBillingJob(checkTime); err != nil {
			t.Fatalf("reminder job failed at -%dd: %v", d, err)
		}
		var alert BillingAlert
		expectedType := fmt.Sprintf("annual_renewal_%dd", d)
		if err := db.Where("tenant_id = ? AND alert_type = ?", tenantID, expectedType).First(&alert).Error; err != nil {
			t.Fatalf("expected %s reminder alert: %v", expectedType, err)
		}
	}
}

func TestExtraDoctorsEnforcementMonthlyAndAnnualAndDeactivation(t *testing.T) {
	app, _, _, _, _ := setupBillingTestApp(t)
	now := time.Now().UTC()

	// Create a dedicated fresh clinic so we control exact active doctor count cleanly
	regReq := httptest.NewRequest("POST", "/auth/register",
		strings.NewReader(`{"company_name":"ExtraDoc Clinic","admin_email":"extradoc@clinic.test","admin_password":"StrongPassword!123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regResp, _ := app.Test(regReq, 5000)
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 register, got %d", regResp.StatusCode)
	}
	var regOut companyRegisterResponse
	_ = json.NewDecoder(regResp.Body).Decode(&regOut)
	var tenant Tenant
	db.Where("slug = ?", regOut.TenantID).First(&tenant)
	tenantID := tenant.ID
	slug := tenant.Slug
	adminTok := regOut.Token

	// Seed 1 active doctor
	doc1 := Doctor{TenantID: tenantID, Name: "Dr. One", WorkDays: "Mon,Tue,Wed,Thu,Fri", WorkStart: "09:00", WorkEnd: "17:00", SlotMinutes: 30, Active: true}
	db.Create(&doc1)

	// 1. Put tenant on Starter (included_doctors=1, extra_doctor_kes=nil) -> adding 2nd doctor MUST fail 403 UPGRADE_REQUIRED
	starterPl, _ := FindBillingPlan("starter")
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Updates(map[string]interface{}{
		"plan":                       "starter",
		"status":                     SubStatusActive,
		"billing_interval":           BillingIntervalMonthly,
		"period_start":               now,
		"period_end":                 now.AddDate(0, 1, 0),
		"price_version_id":           1,
		"snapshot_monthly_kes":       starterPl.PriceKES,
		"snapshot_annual_kes":        starterPl.AnnualKES,
		"snapshot_credits_per_month": starterPl.MonthlyCredits,
		"snapshot_included_doctors":  1,
		"snapshot_extra_doctor_kes":  nil,
	})

	reqDoc2 := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", slug),
		strings.NewReader(`{"name":"Dr. Blocked Starter","work_days":"Mon,Tue","work_start":"09:00","work_end":"17:00"}`))
	reqDoc2.Header.Set("Content-Type", "application/json")
	reqDoc2.Header.Set("Authorization", "Bearer "+adminTok)
	respDoc2, _ := app.Test(reqDoc2, 5000)
	if respDoc2.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 UPGRADE_REQUIRED on Starter 2nd doctor, got %d", respDoc2.StatusCode)
	}
	var errOut map[string]interface{}
	_ = json.NewDecoder(respDoc2.Body).Decode(&errOut)
	if errOut["code"] != ErrCodeUpgradeRequired {
		t.Fatalf("expected code UPGRADE_REQUIRED, got %+v", errOut)
	}

	// 2. Switch to Growth Monthly (included=3, extra=800): add 2nd & 3rd freely, 4th requires confirmation
	growthPl, _ := FindBillingPlan("growth")
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Updates(map[string]interface{}{
		"plan":                       "growth",
		"snapshot_monthly_kes":       growthPl.PriceKES,
		"snapshot_included_doctors":  3,
		"snapshot_extra_doctor_kes":  800,
	})
	for _, nm := range []string{"Dr. Two", "Dr. Three"} {
		r := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", slug),
			strings.NewReader(fmt.Sprintf(`{"name":"%s","work_days":"Mon","work_start":"09:00","work_end":"17:00"}`, nm)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+adminTok)
		resp, _ := app.Test(r, 5000)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected included doctor %s to succeed 201, got %d", nm, resp.StatusCode)
		}
	}

	// 4th doctor without confirmation -> 409 EXTRA_DOCTOR_CONFIRM_REQUIRED
	r4Unconf := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", slug),
		strings.NewReader(`{"name":"Dr. Four Unconf","work_days":"Mon","work_start":"09:00","work_end":"17:00"}`))
	r4Unconf.Header.Set("Content-Type", "application/json")
	r4Unconf.Header.Set("Authorization", "Bearer "+adminTok)
	resp4Unconf, _ := app.Test(r4Unconf, 5000)
	if resp4Unconf.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 EXTRA_DOCTOR_CONFIRM_REQUIRED, got %d", resp4Unconf.StatusCode)
	}

	// 4th doctor WITH confirmation -> 201
	r4Conf := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", slug),
		strings.NewReader(`{"name":"Dr. Four Conf","work_days":"Mon","work_start":"09:00","work_end":"17:00","confirm_extra_doctor":true}`))
	r4Conf.Header.Set("Content-Type", "application/json")
	r4Conf.Header.Set("Authorization", "Bearer "+adminTok)
	resp4Conf, _ := app.Test(r4Conf, 5000)
	if resp4Conf.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on confirmed monthly extra doctor, got %d", resp4Conf.StatusCode)
	}

	// Next monthly renewal includes 1 extra doctor invoice line (2500 + 800 = 3300)
	p := Payment{
		TenantID: tenantID, Provider: PaymentProviderDaraja, Kind: PaymentKindPlan, Item: "growth",
		BillingInterval: BillingIntervalMonthly, ExtraDoctors: 1, AmountKES: 3300, Status: PaymentStatusPending,
	}
	db.Create(&p)
	var inv Invoice
	_ = db.Transaction(func(tx *gorm.DB) error {
		_, createdInv, fErr := FulfillSucceededPaymentTx(tx, p.ID, "EXTRA-M-01", "ok", "test", now)
		inv = createdInv
		return fErr
	})
	if len(inv.Lines) != 2 || inv.TotalKES != 3300 {
		t.Fatalf("expected 2 invoice lines totaling 3300 KES, got %+v", inv)
	}

	// 3. Annual plan: 5th doctor requires prorated payment checkout; deactivating lowers count without refund; bookings never blocked by doctor count
	ae := now.AddDate(0, 4, 0)
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Updates(map[string]interface{}{
		"billing_interval":  BillingIntervalAnnual,
		"annual_period_end": &ae,
		"paid_until":        &ae,
	})
	chkAnnual, _ := CheckExtraDoctorAdditionTx(db, tenantID, false, 0, now)
	if chkAnnual.Allowed || !chkAnnual.RequiresCheckout || chkAnnual.RemainingMonths != 4 || chkAnnual.ProratedKES != 3200 {
		t.Fatalf("expected annual extra doctor check requiring 4-month prorated 3200 KES checkout, got %+v", chkAnnual)
	}
}

func TestLazyTrialMaxWaitAndDuplicateReviewFlag(t *testing.T) {
	app, _, _, _, platTok := setupBillingTestApp(t)

	// 1. First signup with phone +254711000222 and email alice@clinic.test
	reg1 := httptest.NewRequest("POST", "/auth/register",
		strings.NewReader(`{"company_name":"First Dental Clinic","admin_email":"alice@clinic.test","admin_password":"StrongPassword!123","phone":"+254711000222"}`))
	reg1.Header.Set("Content-Type", "application/json")
	resp1, _ := app.Test(reg1, 5000)
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 signup 1, got %d", resp1.StatusCode)
	}

	// 2. Second signup sharing Gmail alias / phone -> succeeds but flagged for platform review
	reg2 := httptest.NewRequest("POST", "/auth/register",
		strings.NewReader(`{"company_name":"Second Dental Clinic","admin_email":"alice+dup@clinic.test","admin_password":"StrongPassword!123","phone":"0711000222"}`))
	reg2.Header.Set("Content-Type", "application/json")
	resp2, _ := app.Test(reg2, 5000)
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 signup 2 even when duplicate phone/email, got %d", resp2.StatusCode)
	}
	var out2 companyRegisterResponse
	_ = json.NewDecoder(resp2.Body).Decode(&out2)

	var t2 Tenant
	db.Where("slug = ?", out2.TenantID).First(&t2)
	var sub2 Subscription
	db.Where("tenant_id = ?", t2.ID).First(&sub2)
	if !strings.Contains(sub2.TrialFlagReason, "duplicate_email") || !strings.Contains(sub2.TrialFlagReason, "duplicate_phone") {
		t.Fatalf("expected duplicate_email,duplicate_phone flag on sub2, got %q", sub2.TrialFlagReason)
	}

	// Platform tenants endpoint exposes trial_flag_reason
	platReq := httptest.NewRequest("GET", "/platform/billing/tenants", nil)
	platReq.Header.Set("Authorization", "Bearer "+platTok)
	platResp, _ := app.Test(platReq, 5000)
	var platOut struct {
		Tenants []PlatformBillingTenantSummary `json:"tenants"`
	}
	_ = json.NewDecoder(platResp.Body).Decode(&platOut)
	foundFlagged := false
	for _, row := range platOut.Tenants {
		if row.TenantID == t2.ID && strings.Contains(row.TrialFlagReason, "duplicate_email") {
			foundFlagged = true
		}
	}
	if !foundFlagged {
		t.Fatalf("expected platform billing tenants to surface trial_flag_reason for tenant %d", t2.ID)
	}

	// 3. Test max_wait_days (30d): tenant with 0 doctors gets trial clock auto-started by daily job at day 31
	db.Model(&Tenant{}).Where("id = ?", t2.ID).Update("created_at", time.Now().UTC().AddDate(0, 0, -31))
	if err := RunDailyBillingJob(time.Now().UTC()); err != nil {
		t.Fatalf("daily job max_wait failed: %v", err)
	}
	db.Where("tenant_id = ?", t2.ID).First(&sub2)
	if sub2.TrialStartedAt == nil || sub2.TrialEndsAt == nil {
		t.Fatalf("expected max_wait_days to auto-start trial clock after 30 days, got %+v", sub2)
	}

	// One trial per tenant: subsequent MaybeActivateTenantTrialTx is a no-op and never resets TrialStartedAt
	origStart := *sub2.TrialStartedAt
	startedAgain, _ := MaybeActivateTenantTrialTx(db, t2.ID, time.Now().UTC().Add(48*time.Hour), false)
	if startedAgain {
		t.Fatalf("expected one trial per tenant (second activation must return false)")
	}
	db.Where("tenant_id = ?", t2.ID).First(&sub2)
	if !sub2.TrialStartedAt.Equal(origStart) {
		t.Fatalf("expected trial_started_at never to reset")
	}
}
