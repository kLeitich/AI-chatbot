package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func setupPR3TestApp(t *testing.T) (*fiber.App, string, string, uint, uint) {
	t.Helper()
	t.Setenv("JWT_SECRET", "pr3-test-secret-key-at-least-32-chars-long")
	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("APP_ENV", "development")

	app, tenantID, _, platTok := setupPlatformTestApp(t)
	_ = db.AutoMigrate(
		&MetricDaily{}, &LLMUsageDaily{}, &RequestStatDaily{}, &JobRun{},
		&WebhookStatDaily{}, &GoogleTokenFailure{}, &ClientAccount{},
		&CRMContact{}, &CRMNote{}, &CRMTask{}, &CRMActivity{},
		&PlatformSavedFilter{}, &Notification{}, &NotificationTemplate{}, &UnallocatedPayment{},
	)
	_ = seedDefaultPriceBookVersionTx(db)

	app.Use(RequestTelemetryMiddleware())
	app.Get("/internal/metrics", internalPrometheusMetricsHandler)
	app.Post("/auth/register", companyRegisterHandler)

	// Reset in-memory telemetry buffers between tests
	telemetryMu.Lock()
	reqBuffers = make(map[string]*reqAccumulator)
	llmBuffers = make(map[string]*llmAccumulator)
	recent15MinReqs = nil
	telemetryMu.Unlock()

	var platUser User
	_ = db.Where("role = ?", RolePlatformAdmin).First(&platUser).Error
	tenantAdmin := User{
		Email: "tenantadmin@default.test", TenantID: tenantID, Role: RoleTenantAdmin, Status: "active", TokenVersion: 1,
	}
	_ = db.Create(&tenantAdmin).Error
	tenantTok, _ := createTenantJWTToken(tenantAdmin.ID, tenantAdmin.Email, tenantID, RoleTenantAdmin, 1)
	return app, platTok, tenantTok, tenantID, platUser.ID
}

func doJSONReq(t *testing.T, app *fiber.App, method, path, token string, body interface{}) (*http.Response, []byte) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := app.Test(req, 10000)
	if err != nil {
		t.Fatalf("app.Test %s %s failed: %v", method, path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func TestPR3RollupIdempotencyAndBackfill(t *testing.T) {
	_, _, _, tid, _ := setupPR3TestApp(t)
	now := time.Now().UTC()
	src := "whatsapp"
	for i := 0; i < 3; i++ {
		_ = db.Create(&Appointment{
			TenantID: tid, PatientName: "Secret Patient", Doctor: "Dr. A",
			Date: nairobiDateStr(now), Time: fmt.Sprintf("1%d:00", i),
			Reason: "Checkup", Status: StatusConfirmed, Source: &src, CreatedAt: now,
		}).Error
	}

	if _, err := BackfillMetricsDaily90Days(now, 90); err != nil {
		t.Fatalf("backfill 1 failed: %v", err)
	}
	var count1 int64
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ?", "platform", "bookings_created").Count(&count1)

	if _, err := BackfillMetricsDaily90Days(now, 90); err != nil {
		t.Fatalf("backfill 2 failed: %v", err)
	}
	var count2 int64
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ?", "platform", "bookings_created").Count(&count2)

	if count1 == 0 || count1 != count2 {
		t.Fatalf("expected idempotent MetricDaily count, got %d then %d", count1, count2)
	}

	var row MetricDaily
	if err := db.Where("tenant_scope = ? AND key = ? AND date = ?", "platform", "bookings_created", nairobiDateStr(now)).First(&row).Error; err != nil {
		t.Fatalf("missing rolled-up platform row: %v", err)
	}
	if row.Value < 3 {
		t.Fatalf("expected bookings_created >= 3, got %v", row.Value)
	}
	if err := RunMetricsRollupJob(now); err != nil {
		t.Fatalf("RunMetricsRollupJob failed: %v", err)
	}
	var jr JobRun
	if err := db.Where("name = ? AND status = ?", "metrics_rollup", "ok").First(&jr).Error; err != nil {
		t.Fatalf("expected metrics_rollup JobRun ok entry, got %v", err)
	}
}

func TestPR3MiddlewareRoutePatternsAndLLMZeroContent(t *testing.T) {
	app, platTok, _, tid, _ := setupPR3TestApp(t)
	app.Get("/health", func(c *fiber.Ctx) error { return c.SendString("ok") })
	app.Get("/t/:tenant/secret-check", func(c *fiber.Ctx) error { return c.SendString("ok") })

	// Send request with sensitive query string — middleware must NOT store raw URL or query string.
	req := httptest.NewRequest(http.MethodGet, "/t/alpha-clinic/secret-check?phone=0712345678&token=SUPERSECRET", nil)
	_, _ = app.Test(req, 5000)

	// Record LLM usage (no prompt/response content stored)
	RecordLLMUsage(tid, 145, 320, 120, nil, false)
	FlushTelemetryBuffers()

	var stats []RequestStatDaily
	_ = db.Find(&stats).Error
	for _, s := range stats {
		if strings.Contains(s.RouteGroup, "0712345678") || strings.Contains(s.RouteGroup, "SUPERSECRET") || strings.Contains(s.RouteGroup, "?") {
			t.Fatalf("RequestStatDaily leaked raw URL/query: %q", s.RouteGroup)
		}
	}

	var llm LLMUsageDaily
	if err := db.Where("tenant_id = ?", tid).First(&llm).Error; err != nil {
		t.Fatalf("expected LLMUsageDaily record, got %v", err)
	}
	if llm.Calls != 1 || llm.InputTokens != 320 || llm.OutputTokens != 120 {
		t.Fatalf("unexpected LLM usage row: %+v", llm)
	}

	// Prometheus /internal/metrics off when unset
	t.Setenv("METRICS_TOKEN", "")
	respOff, _ := doJSONReq(t, app, http.MethodGet, "/internal/metrics", "", nil)
	if respOff.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when METRICS_TOKEN unset, got %d", respOff.StatusCode)
	}

	t.Setenv("METRICS_TOKEN", "prom-tok-123")
	respBad, _ := doJSONReq(t, app, http.MethodGet, "/internal/metrics", "wrong", nil)
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong METRICS_TOKEN, got %d", respBad.StatusCode)
	}
	respOK, bodyOK := doJSONReq(t, app, http.MethodGet, "/internal/metrics", "prom-tok-123", nil)
	if respOK.StatusCode != http.StatusOK || !strings.Contains(string(bodyOK), "booka_llm_calls_total 1") {
		t.Fatalf("expected 200 prometheus metrics, got %d body=%s", respOK.StatusCode, string(bodyOK))
	}

	// Health endpoint reachable by platform check
	respH, _ := doJSONReq(t, app, http.MethodGet, "/platform/metrics/health", platTok, nil)
	if respH.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 health metrics, got %d", respH.StatusCode)
	}
}

func TestPR3RevenueMRRAnnualAndLTVGuard(t *testing.T) {
	app, platTok, _, tid1, _ := setupPR3TestApp(t)
	now := time.Now().UTC()

	// Create second tenant on annual plan (annual / 12 counted in MRR)
	t2 := Tenant{Slug: "annual-clinic", Name: "Annual Clinic", OnboardingCompleted: true, CreatedAt: now.AddDate(0, -1, 0)}
	_ = db.Create(&t2).Error
	_ = db.Where("tenant_id = ?", tid1).Delete(&Subscription{}).Error
	_ = db.Create(&Subscription{
		TenantID: tid1, Plan: "growth", Status: SubStatusActive, BillingInterval: BillingIntervalMonthly,
		SnapshotMonthlyKES: 2500, PeriodStart: now.AddDate(0, 0, -5), PeriodEnd: now.AddDate(0, 0, 25),
	}).Error
	_ = db.Create(&Subscription{
		TenantID: t2.ID, Plan: "clinic", Status: SubStatusActive, BillingInterval: BillingIntervalAnnual,
		SnapshotMonthlyKES: 6000, SnapshotAnnualKES: 60000, PeriodStart: now.AddDate(0, 0, -5), PeriodEnd: now.AddDate(0, 0, 25),
	}).Error
	_ = db.Create(&Payment{
		TenantID: tid1, Provider: PaymentProviderDaraja, Kind: PaymentKindPack, Item: "pack_1",
		AmountKES: 500, Status: PaymentStatusSucceeded, CreatedAt: now,
	}).Error

	resp, raw := doJSONReq(t, app, http.MethodGet, "/platform/metrics/revenue?range=30d", platTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revenue status=%d body=%s", resp.StatusCode, string(raw))
	}
	var out struct {
		MRRKES       float64 `json:"mrr_kes"`
		ARRKES       float64 `json:"arr_kes"`
		LTVAvailable bool    `json:"ltv_available"`
		RevBySource  map[string]int64 `json:"revenue_by_source"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode revenue: %v", err)
	}
	// MRR = 2500 (monthly growth) + 60000/12 (5000 annual clinic) = 7500; pack 500 excluded from MRR!
	if out.MRRKES != 7500 {
		t.Fatalf("expected MRR=7500 (pack excluded, annual/12), got %.2f", out.MRRKES)
	}
	if out.ARRKES != 90000 {
		t.Fatalf("expected ARR=90000, got %.2f", out.ARRKES)
	}
	if out.LTVAvailable {
		t.Fatalf("expected LTV unavailable with <3 months of history")
	}
	if out.RevBySource["packs"] != 500 {
		t.Fatalf("expected pack revenue=500, got %d", out.RevBySource["packs"])
	}

	// Pipeline MRR reconciles with metrics total MRR
	BackfillCRMAccounts()
	pResp, pRaw := doJSONReq(t, app, http.MethodGet, "/platform/crm/pipeline", platTok, nil)
	if pResp.StatusCode != http.StatusOK {
		t.Fatalf("pipeline status=%d", pResp.StatusCode)
	}
	var pOut struct {
		TotalPipelineMRR float64 `json:"total_pipeline_mrr"`
	}
	_ = json.Unmarshal(pRaw, &pOut)
	if pOut.TotalPipelineMRR != out.MRRKES {
		t.Fatalf("pipeline MRR (%.2f) must match metrics MRR (%.2f)", pOut.TotalPipelineMRR, out.MRRKES)
	}
}

func TestPR3AlertsFireAndClear(t *testing.T) {
	_, _, _, tid, _ := setupPR3TestApp(t)
	now := time.Now().UTC()

	// Seed conditions for key alerts:
	// 1. Overdue job
	_ = db.Create(&JobRun{Name: "pending_expiry", StartedAt: now.Add(-3 * time.Hour), Status: "ok"}).Error
	// 2. Old queued notification (>30m)
	n := Notification{
		TenantID: tid, AppointmentID: 1, EventType: "test", Channel: "sms", Status: NotifStatusQueued,
		IdempotencyKey: "alert-test-notif-1", CreatedAt: now.Add(-45 * time.Minute),
	}
	_ = db.Create(&n).Error
	// 3. Stale pending payment (>10m)
	p := Payment{TenantID: tid, Provider: "daraja", Kind: "pack", Item: "p1", AmountKES: 500, Status: PaymentStatusPending, CreatedAt: now.Add(-20 * time.Minute)}
	_ = db.Create(&p).Error
	// 4. Amount mismatch
	mm := Payment{TenantID: tid, Provider: "daraja", Kind: "pack", Item: "p1", AmountKES: 500, Status: "amount_mismatch", ResultCode: "AMOUNT_MISMATCH", CreatedAt: now}
	_ = db.Create(&mm).Error
	// 5. Webhook sig failure spike
	RecordWebhookStat("chatwoot", &tid, false, true)
	for i := 0; i < 5; i++ {
		RecordWebhookStat("chatwoot", &tid, false, true)
	}
	// 6. Google disconnected after ever connected
	_ = db.Model(&Tenant{}).Where("id = ?", tid).Updates(map[string]interface{}{
		"google_ever_connected": true, "google_calendar_enabled": false,
	}).Error

	alerts := computePlatformAlerts(now)
	codes := map[string]bool{}
	for _, a := range alerts {
		codes[a.Code] = true
	}
	for _, need := range []string{"JOB_OVERDUE", "NOTIFICATION_QUEUE_LAG", "PAYMENT_PENDING_STALE", "PAYMENT_AMOUNT_MISMATCH", "WEBHOOK_SIG_SPIKE", "GOOGLE_DISCONNECTED"} {
		if !codes[need] {
			t.Fatalf("expected alert %s to fire, got codes=%v", need, codes)
		}
	}

	// Clear conditions and verify alerts clear
	_ = db.Create(&JobRun{Name: "pending_expiry", StartedAt: now, Status: "ok"}).Error
	_ = db.Model(&Notification{}).Where("id = ?", n.ID).Update("status", NotifStatusSent).Error
	_ = db.Model(&Payment{}).Where("id IN ?", []uint{p.ID, mm.ID}).Updates(map[string]interface{}{"status": PaymentStatusSucceeded, "result_code": ""}).Error
	_ = db.Where("1 = 1").Delete(&WebhookStatDaily{}).Error
	_ = db.Model(&Tenant{}).Where("id = ?", tid).Updates(map[string]interface{}{
		"google_ever_connected": true, "google_calendar_enabled": true, "google_calendar_token": "v1:tok", "google_last_token_error_at": nil,
	}).Error

	alerts2 := computePlatformAlerts(now)
	for _, a := range alerts2 {
		for _, cleared := range []string{"JOB_OVERDUE", "NOTIFICATION_QUEUE_LAG", "PAYMENT_PENDING_STALE", "PAYMENT_AMOUNT_MISMATCH", "WEBHOOK_SIG_SPIKE", "GOOGLE_DISCONNECTED"} {
			if a.Code == cleared {
				t.Fatalf("expected alert %s to clear, still firing: %+v", cleared, a)
			}
		}
	}
}

func TestPR3SignupAttributionLeadConversionAndCRM(t *testing.T) {
	app, platTok, tenantTok, _, _ := setupPR3TestApp(t)

	// Tenant user MUST get 403 on all /platform/metrics/* and /platform/crm/* routes
	for _, path := range []string{"/platform/metrics/overview", "/platform/metrics/revenue", "/platform/crm/accounts", "/platform/crm/pipeline"} {
		resp, _ := doJSONReq(t, app, http.MethodGet, path, tenantTok, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for tenant user on %s, got %d", path, resp.StatusCode)
		}
	}

	// Create lead with email & phone
	lResp, lRaw := doJSONReq(t, app, http.MethodPost, "/platform/crm/leads", platTok, map[string]interface{}{
		"name": "Lead Clinic One", "source": "referral", "contact_name": "Jane Mgr",
		"contact_email": "lead1@example.com", "contact_phone": "0722111222",
	})
	if lResp.StatusCode != http.StatusCreated {
		t.Fatalf("create lead failed %d: %s", lResp.StatusCode, string(lRaw))
	}
	var leadAcct ClientAccount
	_ = json.Unmarshal(lRaw, &leadAcct)

	// Signup matching lead email + invalid UTM tags (falls back to direct)
	rResp, rRaw := doJSONReq(t, app, http.MethodPost, "/auth/register", "", map[string]interface{}{
		"company_name": "Lead Clinic One", "admin_email": "lead1@example.com",
		"admin_password": "StrongPassword#123", "phone": "0722111222",
		"signup_source": "INVALID SPACE!!", "signup_campaign": "spring_2026",
		"clinic_type": "dental", "county": "Nairobi", "branch_count": 2,
	})
	if rResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed %d: %s", rResp.StatusCode, string(rRaw))
	}

	var converted Tenant
	_ = db.Where("slug = ?", "lead-clinic-one").First(&converted).Error
	if converted.SignupSource != "direct" || converted.SignupCampaign != "spring_2026" || converted.ClinicType != "dental" || converted.BranchCount != 2 {
		t.Fatalf("unexpected attribution/profile fields: %+v", converted)
	}

	var updatedAcct ClientAccount
	_ = db.First(&updatedAcct, leadAcct.ID).Error
	if updatedAcct.TenantID == nil || *updatedAcct.TenantID != converted.ID || updatedAcct.Stage != CRMStageSignedUp {
		t.Fatalf("expected lead converted to tenant %d stage=signed_up, got %+v", converted.ID, updatedAcct)
	}

	// Note creation audit log must NOT contain note text!
	secretNote := "Confidential clinic discussion XYZ-NOTE-999"
	nResp, nRaw := doJSONReq(t, app, http.MethodPost, "/platform/crm/notes", platTok, map[string]interface{}{
		"account_id": updatedAcct.ID, "body": secretNote,
	})
	if nResp.StatusCode != http.StatusCreated {
		t.Fatalf("create note failed %d: %s", nResp.StatusCode, string(nRaw))
	}
	var audits []AuditLog
	_ = db.Where("action = ?", "crm_create_note").Find(&audits).Error
	if len(audits) == 0 {
		t.Fatalf("expected crm_create_note audit log")
	}
	for _, au := range audits {
		if strings.Contains(au.Details, secretNote) || strings.Contains(au.Details, "XYZ-NOTE-999") {
			t.Fatalf("CRM note audit log leaked note text: %q", au.Details)
		}
	}

	// Manual stage change requires reason; lost requires lost_reason
	badStage, _ := doJSONReq(t, app, http.MethodPatch, fmt.Sprintf("/platform/crm/accounts/%d", updatedAcct.ID), platTok, map[string]interface{}{
		"stage": "trial",
	})
	if badStage.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when stage change lacks reason, got %d", badStage.StatusCode)
	}
	badLost, _ := doJSONReq(t, app, http.MethodPatch, fmt.Sprintf("/platform/crm/accounts/%d", updatedAcct.ID), platTok, map[string]interface{}{
		"stage": "lost", "reason": "No fit right now",
	})
	if badLost.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when moving to lost without lost_reason, got %d", badLost.StatusCode)
	}
	okLost, _ := doJSONReq(t, app, http.MethodPatch, fmt.Sprintf("/platform/crm/accounts/%d", updatedAcct.ID), platTok, map[string]interface{}{
		"stage": "lost", "reason": "Budget freeze", "lost_reason": "Pricing",
	})
	if okLost.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 moving to lost with reason, got %d", okLost.StatusCode)
	}

	// Ensure CSV export contains zero patient PII columns/values
	csvResp, csvRaw := doJSONReq(t, app, http.MethodGet, "/platform/crm/accounts?format=csv", platTok, nil)
	if csvResp.StatusCode != http.StatusOK {
		t.Fatalf("crm csv failed %d", csvResp.StatusCode)
	}
	csvHeader := strings.SplitN(string(csvRaw), "\n", 2)[0]
	if strings.Contains(strings.ToLower(csvHeader), "patient") || strings.Contains(strings.ToLower(csvHeader), "phone") || strings.Contains(strings.ToLower(csvHeader), "email") {
		t.Fatalf("CRM CSV export must not contain patient/phone/email columns: %s", csvHeader)
	}

	// Auto follow-up task dedupe
	ensureAutoCRMTaskTx(db, updatedAcct.ID, nil, "new_signup", "once", "Call signup", time.Now().UTC().Add(24*time.Hour))
	ensureAutoCRMTaskTx(db, updatedAcct.ID, nil, "new_signup", "once", "Call signup", time.Now().UTC().Add(24*time.Hour))
	var taskCnt int64
	_ = db.Model(&CRMTask{}).Where("account_id = ? AND rule_key = ?", updatedAcct.ID, "new_signup").Count(&taskCnt)
	if taskCnt != 1 {
		t.Fatalf("expected deduped task count=1, got %d", taskCnt)
	}
}

func TestPR3OverviewPerformanceUnder1SecOn10kAppointments(t *testing.T) {
	app, platTok, _, tid, _ := setupPR3TestApp(t)
	now := time.Now().UTC()
	src := "chat"
	batch := make([]Appointment, 0, 500)
	for i := 0; i < 10000; i++ {
		d := now.AddDate(0, 0, -(i % 30))
		batch = append(batch, Appointment{
			TenantID: tid, PatientName: "Perf", Doctor: "Dr. Speed",
			Date: nairobiDateStr(d), Time: "09:00", Reason: "Checkup",
			Status: StatusConfirmed, Source: &src, CreatedAt: d,
		})
		if len(batch) == 500 {
			if err := db.CreateInBatches(&batch, 500).Error; err != nil {
				t.Fatalf("seed batch failed: %v", err)
			}
			batch = batch[:0]
		}
	}

	started := time.Now()
	resp, raw := doJSONReq(t, app, http.MethodGet, "/platform/metrics/overview?range=30d", platTok, nil)
	elapsed := time.Since(started)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", resp.StatusCode, string(raw))
	}
	if elapsed >= time.Second {
		t.Fatalf("expected Overview under 1s on 10,000 appointments, took %v", elapsed)
	}
	t.Logf("Overview response on 10,000 appointments: %v", elapsed)
}
