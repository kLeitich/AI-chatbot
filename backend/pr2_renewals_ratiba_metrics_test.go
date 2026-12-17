package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDarajaRenewalScheduleQuietHoursIdempotencyEarlyPayAndMidLadder(t *testing.T) {
	var stkCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/oauth/v1/generate"):
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-ren", "expires_in": "3599"})
		case r.URL.Path == "/mpesa/stkpush/v1/processrequest":
			n := atomic.AddInt32(&stkCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"MerchantRequestID":   fmt.Sprintf("mr-r-%d", n),
				"CheckoutRequestID":   fmt.Sprintf("ws_CO_r_%d", n),
				"ResponseCode":        "0",
				"ResponseDescription": "Accepted",
				"CustomerMessage":     "Confirm payment",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	app, tenantID, slug, adminTok, _ := setupDarajaTestEnv(t, srv.URL)
	// Wire /renew-now route
	app.Post("/t/:tenant/admin/billing/renew-now", jwtMiddleware, tenantUserMiddleware, requirePermission(PermBillingManage), renewNowHandler)

	loc := getAppLocation()
	dueNairobi := time.Date(2026, 7, 10, 10, 0, 0, 0, loc).UTC()
	starterPl, _ := FindBillingPlan("starter")
	sub := Subscription{
		TenantID:                tenantID,
		Plan:                    "starter",
		Status:                  SubStatusActive,
		BillingInterval:         BillingIntervalMonthly,
		Provider:                PaymentProviderDaraja,
		PeriodStart:             dueNairobi.AddDate(0, -1, 0),
		PeriodEnd:               dueNairobi,
		PaidUntil:               &dueNairobi,
		PriceVersionID:          1,
		SnapshotMonthlyKES:      starterPl.PriceKES,
		SnapshotAnnualKES:       starterPl.AnnualKES,
		SnapshotCreditsPerMonth: starterPl.MonthlyCredits,
		SnapshotIncludedDoctors: 1,
	}
	db.Create(&sub)

	// 1. In-app reminders at 7, 3, and 1 days before due date
	for _, d := range []int{7, 3, 1} {
		checkAt := dueNairobi.AddDate(0, 0, -d)
		if err := RunDailyBillingJob(checkAt); err != nil {
			t.Fatalf("daily job reminder -%dd failed: %v", d, err)
		}
		var alert BillingAlert
		if err := db.Where("tenant_id = ? AND alert_type = ?", tenantID, fmt.Sprintf("mpesa_renewal_%dd", d)).First(&alert).Error; err != nil {
			t.Fatalf("expected mpesa_renewal_%dd alert: %v", d, err)
		}
	}

	// 2. Quiet hours (22:30 Nairobi on due date) -> MUST NOT send STK push; schedules 08:00 Nairobi
	quietNight := time.Date(2026, 7, 10, 22, 30, 0, 0, loc).UTC()
	provider := getDarajaProvider()
	if err := RunDarajaSubscriptionRenewals(quietNight, provider); err != nil {
		t.Fatalf("quiet hours run failed: %v", err)
	}
	if atomic.LoadInt32(&stkCalls) != 0 {
		t.Fatalf("expected 0 STK pushes during 21:00-07:00 quiet hours, got %d", stkCalls)
	}
	db.First(&sub, sub.ID)
	if sub.NextRenewalAttemptAt == nil || sub.NextRenewalAttemptAt.In(loc).Hour() != 8 {
		t.Fatalf("expected deferred NextRenewalAttemptAt at 08:00 Nairobi, got %v", sub.NextRenewalAttemptAt)
	}

	// 3. After 08:00 next morning (+1 day, 08:15 Nairobi) -> deferred STK attempt #1 executes once; re-run same period is idempotent
	morning0815 := time.Date(2026, 7, 11, 8, 15, 0, 0, loc).UTC()
	if err := RunDarajaSubscriptionRenewals(morning0815, provider); err != nil {
		t.Fatalf("morning run 1 failed: %v", err)
	}
	if err := RunDarajaSubscriptionRenewals(morning0815.Add(30*time.Minute), provider); err != nil {
		t.Fatalf("morning run 2 failed: %v", err)
	}
	if atomic.LoadInt32(&stkCalls) != 1 {
		t.Fatalf("expected 1 STK push (idempotent per day & period attempt), got %d", stkCalls)
	}

	// 4. Day +2 skipped (only +0, +1, +3, +5 retries); wait since attempt #1 ran on Jul 11, reset PeriodEnd to Jul 10 and test +2 vs +3
	dayPlus2 := time.Date(2026, 7, 12, 10, 0, 0, 0, loc).UTC()
	_ = RunDarajaSubscriptionRenewals(dayPlus2, provider)
	if atomic.LoadInt32(&stkCalls) != 1 {
		t.Fatalf("expected day +2 to be skipped, got %d STK calls", stkCalls)
	}

	// Day +3 retry fires attempt #2
	dayPlus3 := time.Date(2026, 7, 13, 10, 0, 0, 0, loc).UTC()
	_ = RunDarajaSubscriptionRenewals(dayPlus3, provider)
	if atomic.LoadInt32(&stkCalls) != 2 {
		t.Fatalf("expected attempt #2 at day +3, got %d", stkCalls)
	}

	// 5. Simulate mid-ladder payment succeeding on day +3 -> day +5 retry MUST NOT fire!
	var payMid Payment
	db.Where("tenant_id = ? AND provider_ref = ?", tenantID, "ws_CO_r_2").First(&payMid)
	_ = db.Model(&Subscription{}).Where("id = ?", sub.ID).Update("period_end", dayPlus3).Error
	_, _, _ = FulfillSucceededPaymentTx(db, payMid.ID, "STK-MID-LADDER-OK", "Paid", "test", dayPlus3)

	dayPlus5 := time.Date(2026, 7, 15, 10, 0, 0, 0, loc).UTC()
	_ = RunDarajaSubscriptionRenewals(dayPlus5, provider)
	if atomic.LoadInt32(&stkCalls) != 2 {
		t.Fatalf("expected no STK push on day +5 after mid-ladder payment succeeded, got %d", stkCalls)
	}

	// 6. "Renew now" early payment extends from current PeriodEnd (preserving remaining days)
	db.First(&sub, sub.ID)
	prevEnd := sub.PeriodEnd
	renewReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/billing/renew-now", slug),
		strings.NewReader(`{"provider":"mpesa_daraja"}`))
	renewReq.Header.Set("Authorization", "Bearer "+adminTok)
	renewReq.Header.Set("Content-Type", "application/json")
	renewResp, _ := app.Test(renewReq, 5000)
	if renewResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 from POST /billing/renew-now, got %d", renewResp.StatusCode)
	}
	var rnOut struct {
		PaymentID uint `json:"payment_id"`
	}
	_ = json.NewDecoder(renewResp.Body).Decode(&rnOut)
	_, _, fErr := FulfillSucceededPaymentTx(db, rnOut.PaymentID, "RENEW-NOW-01", "Paid early", "test", dayPlus5)
	if fErr != nil {
		t.Fatalf("renew-now fulfill failed: %v", fErr)
	}
	db.First(&sub, sub.ID)
	expectedExtended := prevEnd.AddDate(0, 1, 0)
	if sub.PeriodEnd.Sub(expectedExtended) > time.Minute || expectedExtended.Sub(sub.PeriodEnd) > time.Minute {
		t.Fatalf("expected PeriodEnd extended from current PeriodEnd %v to %v (no lost days), got %v", prevEnd, expectedExtended, sub.PeriodEnd)
	}
}

func TestDarajaRatibaCreationCallbackVerificationIdempotencyAndFailure(t *testing.T) {
	var capturedFreq string
	var capturedAmt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/oauth/v1/generate"):
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok-rtb", "expires_in": "3599"})
		case r.URL.Path == "/standingorder/v1/createStandingOrderExternal":
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			capturedFreq, _ = body["Frequency"].(string)
			capturedAmt, _ = body["Amount"].(string)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"ResponseCode":             "0",
				"ResponseDescription":      "Success",
				"OriginatorConversationID": "ORIG-RATIBA-100",
				"ConversationID":           "CONV-RATIBA-100",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	app, tenantID, slug, adminTok, _ := setupDarajaTestEnv(t, srv.URL)
	growthPl, _ := FindBillingPlan("growth")
	now := time.Now().UTC()
	db.Create(&Subscription{
		TenantID:                tenantID,
		Plan:                    "growth",
		Status:                  SubStatusActive,
		BillingInterval:         BillingIntervalAnnual,
		PeriodStart:             now,
		PeriodEnd:               now.AddDate(0, 1, 0),
		PriceVersionID:          1,
		SnapshotMonthlyKES:      growthPl.PriceKES,
		SnapshotAnnualKES:       growthPl.AnnualKES,
		SnapshotCreditsPerMonth: growthPl.MonthlyCredits,
	})

	// 1. Create Annual Ratiba standing order -> stores RatibaRef on subscription
	req := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/billing/ratiba", slug),
		strings.NewReader(`{"plan":"growth","billing_interval":"annual","phone":"0712345678"}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, _ := app.Test(req, 5000)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 Ratiba init, got %d", resp.StatusCode)
	}
	if capturedFreq != "9" || capturedAmt != "25000" {
		t.Fatalf("expected annual Ratiba Frequency=9 & Amount=25000, got freq=%q amt=%q", capturedFreq, capturedAmt)
	}
	var sub Subscription
	db.Where("tenant_id = ?", tenantID).First(&sub)
	if !sub.RatibaActive || sub.RatibaRef != "ORIG-RATIBA-100" || sub.RatibaInterval != BillingIntervalAnnual {
		t.Fatalf("expected Ratiba fields stored on subscription, got %+v", sub)
	}

	// 2. Callback with bad token rejected with 401
	badTokReq := httptest.NewRequest("POST", "/webhooks/payments/ratiba/wrong-tok", strings.NewReader(`{}`))
	badTokResp, _ := app.Test(badTokReq, 5000)
	if badTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid Ratiba callback token, got %d", badTokResp.StatusCode)
	}

	// 3. Callback with amount mismatch MUST NOT credit
	mismatchBody := []byte(`{"Result":{"OriginatorConversationID":"ORIG-RATIBA-100","ResultCode":"0","ResultDesc":"Ok","StandingOrderDetails":{"Amount":"500","AccountReference":"default","TransID":"RTB-MISMATCH-1","Msisdn":"254712345678"}}}`)
	misReq := httptest.NewRequest("POST", "/webhooks/payments/ratiba/secret-daraja-cb-token-123", bytes.NewReader(mismatchBody))
	misReq.Header.Set("Content-Type", "application/json")
	misResp, _ := app.Test(misReq, 5000)
	if misResp.StatusCode != 200 {
		t.Fatalf("expected 200 on mismatch ack, got %d", misResp.StatusCode)
	}
	var balAfterMis int
	balAfterMis, _, _, _, _ = ComputeTenantBalanceTx(db, tenantID, now)
	if balAfterMis != 0 {
		t.Fatalf("expected 0 credits on Ratiba amount mismatch, got %d", balAfterMis)
	}

	// 4. Valid Ratiba collection callback credits once & ignores duplicate replay
	validBody := []byte(`{"Result":{"OriginatorConversationID":"ORIG-RATIBA-100","ResultCode":"0","ResultDesc":"Ok","StandingOrderDetails":{"Amount":"25000","AccountReference":"default","TransID":"RTB-OK-1","Msisdn":"254712345678"}}}`)
	for i := 0; i < 2; i++ {
		cbReq := httptest.NewRequest("POST", "/webhooks/payments/ratiba/secret-daraja-cb-token-123", bytes.NewReader(validBody))
		cbReq.Header.Set("Content-Type", "application/json")
		cbResp, _ := app.Test(cbReq, 5000)
		if cbResp.StatusCode != 200 {
			t.Fatalf("expected 200 on valid Ratiba callback pass %d, got %d", i+1, cbResp.StatusCode)
		}
	}
	balAfterValid, _, _, _, _ := ComputeTenantBalanceTx(db, tenantID, now)
	if balAfterValid != 150 {
		t.Fatalf("expected 150 monthly credits granted once (idempotent replay), got %d", balAfterValid)
	}

	// 5. Failed Ratiba callback sets ratiba_active=false and moves past_due for 6.5 fallback
	failBody := []byte(`{"Result":{"OriginatorConversationID":"ORIG-RATIBA-100","ResultCode":"1","ResultDesc":"Insufficient Funds","StandingOrderDetails":{"Amount":"25000","AccountReference":"default","TransID":"RTB-FAIL-1","Msisdn":"254712345678"}}}`)
	failReq := httptest.NewRequest("POST", "/webhooks/payments/ratiba/secret-daraja-cb-token-123", bytes.NewReader(failBody))
	failReq.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(failReq, 5000)
	db.Where("tenant_id = ?", tenantID).First(&sub)
	if sub.RatibaActive || sub.Status != SubStatusPastDue {
		t.Fatalf("expected ratiba_active=false and status=past_due on failed Ratiba debit, got %+v", sub)
	}
}

func TestPlatformBillingMetricsAndOnboardingBaselineNoShow(t *testing.T) {
	app, tenantID, slug, adminTok, platTok := setupBillingTestApp(t)
	app.Patch("/t/:tenant/admin/settings", jwtMiddleware, tenantUserMiddleware, requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	now := time.Now().UTC()

	// Ensure default clinic has active trial credits / active paid subscription before onboarding PATCH
	growthPl, _ := FindBillingPlan("growth")
	db.Create(&Subscription{
		TenantID:                tenantID,
		Plan:                    "growth",
		Status:                  SubStatusActive,
		BillingInterval:         BillingIntervalMonthly,
		PeriodStart:             now,
		PeriodEnd:               now.AddDate(0, 1, 0),
		PriceVersionID:          1,
		SnapshotMonthlyKES:      growthPl.PriceKES,
		SnapshotIncludedDoctors: 3,
		SnapshotExtraDoctorKES:  growthPl.ExtraDoctorKES,
	})

	// 1. Clinic sets baseline_no_show_percent via settings (onboarding)
	setReq := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", slug),
		strings.NewReader(`{"baseline_no_show_percent":18.5}`))
	setReq.Header.Set("Content-Type", "application/json")
	setReq.Header.Set("Authorization", "Bearer "+adminTok)
	setResp, _ := app.Test(setReq, 5000)
	if setResp.StatusCode != 200 {
		t.Fatalf("expected 200 saving baseline_no_show_percent, got %d", setResp.StatusCode)
	}

	// Clear any sample appointments seeded by initDatabase on default tenant, then seed 4 total (1 no_show) => 25.00% vs 18.5% => +6.5%
	db.Where("tenant_id = ?", tenantID).Delete(&Appointment{})
	todayStr := now.Format("2006-01-02")
	for i := 0; i < 3; i++ {
		db.Create(&Appointment{TenantID: tenantID, PatientName: fmt.Sprintf("P%d", i), Doctor: "Dr. Kim", Date: todayStr, Time: fmt.Sprintf("1%d:00", i), Status: StatusCompleted})
	}
	db.Create(&Appointment{TenantID: tenantID, PatientName: "P NoShow", Doctor: "Dr. Kim", Date: todayStr, Time: "15:00", Status: StatusNoShow})

	// Seed payments + limit_hit -> upgrade within 14d
	_ = RecordBillingMetricEventTx(db, tenantID, "limit_hit", "starter", ErrCodeUpgradeRequired)
	_ = RecordBillingMetricEventTx(db, tenantID, "plan_upgrade", "growth", "starter->growth")
	db.Create(&Payment{TenantID: tenantID, Provider: PaymentProviderDaraja, Kind: PaymentKindPlan, Item: "growth", AmountKES: 2500, Status: PaymentStatusSucceeded})
	db.Create(&Payment{TenantID: tenantID, Provider: PaymentProviderDaraja, Kind: PaymentKindPlan, Item: "growth", AmountKES: 2500, Status: PaymentStatusFailed})
	db.Create(&Payment{TenantID: tenantID, Provider: PaymentProviderDaraja, Kind: PaymentKindExtraDoctor, Item: "extra_doctor", ExtraDoctors: 1, ExtraMonths: 2, AmountKES: 1600, Status: PaymentStatusSucceeded})

	// 2. Fetch JSON metrics
	fromStr := now.AddDate(0, 0, -7).Format("2006-01-02")
	toStr := now.AddDate(0, 0, 1).Format("2006-01-02")
	mReq := httptest.NewRequest("GET", fmt.Sprintf("/platform/billing/metrics?from=%s&to=%s", fromStr, toStr), nil)
	mReq.Header.Set("Authorization", "Bearer "+platTok)
	mResp, _ := app.Test(mReq, 5000)
	if mResp.StatusCode != 200 {
		t.Fatalf("expected 200 on GET /platform/billing/metrics, got %d", mResp.StatusCode)
	}
	var mOut BillingMetricsResponse
	_ = json.NewDecoder(mResp.Body).Decode(&mOut)

	if mOut.LimitHits.UpgradeRequired != 1 || mOut.LimitHits.UpgradedWithin14d != 1 {
		t.Fatalf("expected 1 upgrade_required hit and 1 upgraded_within_14d, got %+v", mOut.LimitHits)
	}
	if mOut.PaymentFailureRate.TotalAttempts != 3 || mOut.PaymentFailureRate.Failed != 1 {
		t.Fatalf("expected 3 total payment attempts and 1 failed, got %+v", mOut.PaymentFailureRate)
	}
	if mOut.Revenue.MRRKES != 2500 || mOut.Revenue.ARRKES != 30000 || mOut.Revenue.ExtraDoctorRevenueKES != 1600 {
		t.Fatalf("unexpected revenue metrics: %+v", mOut.Revenue)
	}
	if len(mOut.NoShowByClinic) == 0 || mOut.NoShowByClinic[0].CurrentNoShowPercent != 25 {
		t.Fatalf("expected 25%% current no-show percent, got %+v", mOut.NoShowByClinic)
	}
	if mOut.NoShowByClinic[0].ChangePercent == nil || *mOut.NoShowByClinic[0].ChangePercent != 6.5 {
		t.Fatalf("expected +6.5%% no-show change vs 18.5%% baseline, got %+v", mOut.NoShowByClinic[0].ChangePercent)
	}

	// 3. Export CSV
	csvReq := httptest.NewRequest("GET", fmt.Sprintf("/platform/billing/metrics/export?from=%s&to=%s", fromStr, toStr), nil)
	csvReq.Header.Set("Authorization", "Bearer "+platTok)
	csvResp, _ := app.Test(csvReq, 5000)
	if csvResp.StatusCode != 200 || !strings.Contains(csvResp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("expected 200 text/csv export, got status=%d ct=%s", csvResp.StatusCode, csvResp.Header.Get("Content-Type"))
	}
}
