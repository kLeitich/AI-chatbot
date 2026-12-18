package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Needs-attention alert thresholds (6.12 constants).
const (
	AlertThresh5xxPercent         = 2.0
	AlertThreshLLMErrorPercent    = 5.0
	AlertThreshJobOverdueMult     = 2.0
	AlertThreshNotifOldestMinutes = 30.0
	AlertThreshPayPendingMinutes  = 10.0
	AlertThreshWebhookSigSpike    = 5
	AlertThreshPayFailPercent     = 20.0
	AlertThreshLowCreditPercent   = 10.0
	AlertThreshNoBookingDays      = 14
)

type PlatformAlert struct {
	Code       string    `json:"code"`
	Severity   string    `json:"severity"` // critical | warning | info
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	TenantID   *uint     `json:"tenant_id,omitempty"`
	TenantSlug string    `json:"tenant_slug,omitempty"`
	ClinicLink string    `json:"clinic_link,omitempty"`
	Since      time.Time `json:"since"`
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func parseAnalyticsRange(c *fiber.Ctx, nowUTC time.Time) (fromTime, toTime, prevFrom, prevTo time.Time, fromStr, toStr string) {
	loc := getAppLocation()
	nowLocal := nowUTC.In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)

	rangeParam := strings.ToLower(strings.TrimSpace(c.Query("range", "")))
	rawFrom := strings.TrimSpace(c.Query("from", ""))
	rawTo := strings.TrimSpace(c.Query("to", ""))

	days := 30
	switch rangeParam {
	case "7d", "7":
		days = 7
	case "90d", "90":
		days = 90
	case "30d", "30":
		days = 30
	}

	if rawFrom != "" {
		if t, err := time.ParseInLocation("2006-01-02", rawFrom, loc); err == nil {
			fromTime = t.UTC()
		}
	}
	if rawTo != "" {
		if t, err := time.ParseInLocation("2006-01-02", rawTo, loc); err == nil {
			toTime = time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, loc).UTC()
		}
	}
	if toTime.IsZero() {
		toTime = todayStart.Add(24*time.Hour - time.Second).UTC()
	}
	if fromTime.IsZero() || fromTime.After(toTime) {
		fromTime = todayStart.AddDate(0, 0, -(days - 1)).UTC()
	}

	span := toTime.Sub(fromTime)
	if span < 24*time.Hour {
		span = 24 * time.Hour
	}
	prevTo = fromTime.Add(-time.Second)
	prevFrom = prevTo.Add(-span)
	fromStr = fromTime.In(loc).Format("2006-01-02")
	toStr = toTime.In(loc).Format("2006-01-02")
	return fromTime, toTime, prevFrom, prevTo, fromStr, toStr
}

func medianFloat64(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return round2(cp[mid])
	}
	return round2((cp[mid-1] + cp[mid]) / 2.0)
}

func computeDatabaseSizeBytes() int64 {
	if db == nil {
		return 0
	}
	if db.Dialector.Name() == "sqlite" {
		var pageCount, pageSize int64
		_ = db.Raw("PRAGMA page_count").Scan(&pageCount).Error
		_ = db.Raw("PRAGMA page_size").Scan(&pageSize).Error
		if pageCount > 0 && pageSize > 0 {
			return pageCount * pageSize
		}
		if fi, err := os.Stat(getEnv("DB_PATH", "appointments.db")); err == nil {
			return fi.Size()
		}
	}
	var pgSize int64
	_ = db.Raw("SELECT pg_database_size(current_database())").Scan(&pgSize).Error
	return pgSize
}

func computePlatformMRRMap(subs []Subscription, nowUTC time.Time) (map[uint]float64, float64, map[string]int, map[string]float64, int, int) {
	pb, _ := GetActivePriceBookTx(db, nowUTC)
	planMRR := func(sub Subscription) float64 {
		if sub.Status != SubStatusActive && sub.Status != SubStatusPastDue {
			return 0
		}
		pl := strings.ToLower(strings.TrimSpace(sub.Plan))
		if pl == "" || pl == "free" || pl == "payg" {
			return 0
		}
		var monthly, annual int
		if sub.SnapshotMonthlyKES > 0 {
			monthly = sub.SnapshotMonthlyKES
			annual = sub.SnapshotAnnualKES
		} else if p, ok := FindPlanInPriceBook(pb.Data, pl); ok {
			monthly = p.MonthlyKES
			annual = p.AnnualKES
		}
		if strings.EqualFold(sub.BillingInterval, BillingIntervalAnnual) && annual > 0 {
			return round2(float64(annual) / 12.0)
		}
		return float64(monthly)
	}

	byTenant := make(map[uint]float64, len(subs))
	byPlanCount := make(map[string]int)
	byPlanMRR := make(map[string]float64)
	var totalMRR float64
	var annualCount, monthlyCount int

	for _, s := range subs {
		m := planMRR(s)
		byTenant[s.TenantID] = m
		if m <= 0 {
			continue
		}
		totalMRR += m
		pl := strings.ToLower(strings.TrimSpace(s.Plan))
		byPlanCount[pl]++
		byPlanMRR[pl] = round2(byPlanMRR[pl] + m)
		if strings.EqualFold(s.BillingInterval, BillingIntervalAnnual) {
			annualCount++
		} else {
			monthlyCount++
		}
	}
	return byTenant, round2(totalMRR), byPlanCount, byPlanMRR, annualCount, monthlyCount
}

// ============================================================
// Needs-Attention Alerts Engine (6.12)
// ============================================================

func computePlatformAlerts(nowUTC time.Time) []PlatformAlert {
	alerts := make([]PlatformAlert, 0)
	if db == nil {
		return alerts
	}
	FlushTelemetryBuffers()

	// Preload tenants map for clinic links
	var tenants []Tenant
	_ = db.Select("id, slug, name, created_at, onboarding_completed, first_confirmed_booking_at, google_calendar_enabled, google_ever_connected, google_calendar_token, google_last_token_error_at").Find(&tenants).Error
	tenantByID := make(map[uint]Tenant, len(tenants))
	for _, t := range tenants {
		tenantByID[t.ID] = t
	}
	linkFor := func(tid uint) (string, string) {
		t := tenantByID[tid]
		return t.Slug, fmt.Sprintf("/platform/dashboard?clinic=%s", t.Slug)
	}

	// 1. 5xx over 2% in 15 min
	total15, errs15, pct15 := GetRecent15Min5xxStats(nowUTC)
	if total15 >= 5 && pct15 > AlertThresh5xxPercent {
		alerts = append(alerts, PlatformAlert{
			Code: "HIGH_5XX_RATE", Severity: "critical",
			Title:  fmt.Sprintf("API 5xx rate %.2f%% in last 15m", pct15),
			Detail: fmt.Sprintf("%d / %d requests returned 5xx (threshold > %.1f%%)", errs15, total15, AlertThresh5xxPercent),
			Since:  nowUTC.Add(-15 * time.Minute),
		})
	}

	// 2. LLM errors over 5% today
	todayStr := nairobiDateStr(nowUTC)
	var llmAgg struct {
		Calls  int64
		Errors int64
	}
	_ = db.Model(&LLMUsageDaily{}).Where("date = ?", todayStr).
		Select("COALESCE(SUM(calls),0) as calls, COALESCE(SUM(errors),0) as errors").Scan(&llmAgg).Error
	if llmAgg.Calls > 0 {
		errPct := float64(llmAgg.Errors) / float64(llmAgg.Calls) * 100.0
		if errPct > AlertThreshLLMErrorPercent {
			alerts = append(alerts, PlatformAlert{
				Code: "HIGH_LLM_ERROR_RATE", Severity: "critical",
				Title:  fmt.Sprintf("LLM error rate %.1f%% today", errPct),
				Detail: fmt.Sprintf("%d / %d Groq calls errored (threshold > %.1f%%)", llmAgg.Errors, llmAgg.Calls, AlertThreshLLMErrorPercent),
				Since:  nowUTC,
			})
		}
	}

	// 3. Job overdue by more than 2x its interval
	for name, interval := range jobExpectedIntervals {
		var jr JobRun
		err := db.Where("name = ?", name).Order("started_at DESC").First(&jr).Error
		if err != nil {
			continue // Only alert once a job has run at least once
		}
		if nowUTC.Sub(jr.StartedAt) > time.Duration(float64(interval)*AlertThreshJobOverdueMult) {
			alerts = append(alerts, PlatformAlert{
				Code: "JOB_OVERDUE", Severity: "critical",
				Title:  fmt.Sprintf("Background job overdue: %s", name),
				Detail: fmt.Sprintf("Last ran %s ago (expected every %s)", nowUTC.Sub(jr.StartedAt).Round(time.Minute), interval),
				Since:  jr.StartedAt,
			})
		}
	}

	// 4. Oldest queued notification over 30 min
	var oldestNotif Notification
	if err := db.Where("status = ?", NotifStatusQueued).Order("created_at ASC").First(&oldestNotif).Error; err == nil {
		if nowUTC.Sub(oldestNotif.CreatedAt).Minutes() > AlertThreshNotifOldestMinutes {
			slug, link := linkFor(oldestNotif.TenantID)
			tid := oldestNotif.TenantID
			alerts = append(alerts, PlatformAlert{
				Code: "NOTIFICATION_QUEUE_LAG", Severity: "warning",
				Title:      fmt.Sprintf("Notification queued %.0fm", nowUTC.Sub(oldestNotif.CreatedAt).Minutes()),
				Detail:     fmt.Sprintf("Oldest queued notification is waiting over %.0f min", AlertThreshNotifOldestMinutes),
				TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: oldestNotif.CreatedAt,
			})
		}
	}

	// 5. Payment pending over 10 min
	var pendingPay []Payment
	_ = db.Where("status = ? AND created_at <= ?", PaymentStatusPending, nowUTC.Add(-time.Duration(AlertThreshPayPendingMinutes)*time.Minute)).
		Order("created_at ASC").Limit(20).Find(&pendingPay).Error
	for _, p := range pendingPay {
		slug, link := linkFor(p.TenantID)
		tid := p.TenantID
		alerts = append(alerts, PlatformAlert{
			Code: "PAYMENT_PENDING_STALE", Severity: "warning",
			Title:      fmt.Sprintf("Payment #%d pending > 10m", p.ID),
			Detail:     fmt.Sprintf("Provider %s KES %d pending since %s", p.Provider, p.AmountKES, p.CreatedAt.Format("15:04")),
			TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: p.CreatedAt,
		})
	}

	// 6. Any amount mismatch
	var mismatches []Payment
	_ = db.Where("status = ? OR result_code = ? OR LOWER(COALESCE(result_desc,'')) LIKE ?", "amount_mismatch", "AMOUNT_MISMATCH", "%mismatch%").
		Order("created_at DESC").Limit(10).Find(&mismatches).Error
	for _, p := range mismatches {
		slug, link := linkFor(p.TenantID)
		tid := p.TenantID
		alerts = append(alerts, PlatformAlert{
			Code: "PAYMENT_AMOUNT_MISMATCH", Severity: "critical",
			Title:      fmt.Sprintf("Payment amount mismatch (#%d)", p.ID),
			Detail:     fmt.Sprintf("Expected KES %d on %s", p.AmountKES, p.Provider),
			TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: p.CreatedAt,
		})
	}

	// 7. Webhook signature-failure spike today (>= threshold)
	var whRows []WebhookStatDaily
	_ = db.Where("date = ? AND signature_failures >= ?", todayStr, AlertThreshWebhookSigSpike).Find(&whRows).Error
	for _, w := range whRows {
		var link, slug string
		if w.TenantID != nil {
			slug, link = linkFor(*w.TenantID)
		}
		alerts = append(alerts, PlatformAlert{
			Code: "WEBHOOK_SIG_SPIKE", Severity: "critical",
			Title:      fmt.Sprintf("Webhook signature failure spike: %s", w.Provider),
			Detail:     fmt.Sprintf("%d signature failures today", w.SignatureFailures),
			TenantID:   w.TenantID, TenantSlug: slug, ClinicLink: link, Since: w.UpdatedAt,
		})
	}

	// 8. Payment failure rate over 20% in a day
	dayStart := time.Date(nowUTC.In(getAppLocation()).Year(), nowUTC.In(getAppLocation()).Month(), nowUTC.In(getAppLocation()).Day(), 0, 0, 0, 0, getAppLocation()).UTC()
	var payTotal, payFail int64
	_ = db.Model(&Payment{}).Where("created_at >= ?", dayStart).Count(&payTotal).Error
	_ = db.Model(&Payment{}).Where("created_at >= ? AND status = ?", dayStart, PaymentStatusFailed).Count(&payFail).Error
	if payTotal >= 3 {
		failPct := float64(payFail) / float64(payTotal) * 100.0
		if failPct > AlertThreshPayFailPercent {
			alerts = append(alerts, PlatformAlert{
				Code: "HIGH_PAYMENT_FAILURE_RATE", Severity: "critical",
				Title:  fmt.Sprintf("Payment failure rate %.1f%% today", failPct),
				Detail: fmt.Sprintf("%d / %d payments failed today", payFail, payTotal),
				Since:  dayStart,
			})
		}
	}

	// 9. Clinic past due or suspended
	var subs []Subscription
	_ = db.Find(&subs).Error
	for _, s := range subs {
		if s.Status == SubStatusPastDue || s.Status == SubStatusSuspended {
			slug, link := linkFor(s.TenantID)
			tid := s.TenantID
			since := s.UpdatedAt
			if s.PastDueSince != nil {
				since = *s.PastDueSince
			}
			sev := "warning"
			if s.Status == SubStatusSuspended {
				sev = "critical"
			}
			alerts = append(alerts, PlatformAlert{
				Code: "CLINIC_BILLING_RISK", Severity: sev,
				Title:      fmt.Sprintf("Clinic %s is %s", choose(slug, fmt.Sprintf("#%d", tid)), s.Status),
				Detail:     fmt.Sprintf("Plan %s requires payment attention", s.Plan),
				TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: since,
			})
		}
	}

	// Batch stats for alerts 10 & 11
	var creditAggs []struct {
		TenantID uint
		Granted  int64
		Rem      int64
	}
	_ = db.Model(&CreditLot{}).Where("expires_at > ?", nowUTC).
		Select("tenant_id, COALESCE(SUM(qty_granted),0) as granted, COALESCE(SUM(qty_remaining),0) as rem").
		Group("tenant_id").Scan(&creditAggs).Error
	creditMap := make(map[uint]struct{ granted, rem int64 }, len(creditAggs))
	for _, ca := range creditAggs {
		creditMap[ca.TenantID] = struct{ granted, rem int64 }{ca.Granted, ca.Rem}
	}

	since14 := nowUTC.Add(-time.Duration(AlertThreshNoBookingDays) * 24 * time.Hour)
	var b14Rows []struct {
		TenantID uint
		Cnt      int64
	}
	_ = db.Model(&Appointment{}).Where("created_at >= ?", since14).
		Select("tenant_id, COUNT(*) as cnt").Group("tenant_id").Scan(&b14Rows).Error
	b14Map := make(map[uint]int64, len(b14Rows))
	for _, r := range b14Rows {
		b14Map[r.TenantID] = r.Cnt
	}

	for _, t := range tenants {
		slug, link := linkFor(t.ID)
		tid := t.ID
		// 10. Credits under 10% with recent bookings
		if cm, ok := creditMap[t.ID]; ok && cm.granted > 0 && b14Map[t.ID] > 0 {
			pct := float64(cm.rem) / float64(cm.granted) * 100.0
			if pct < AlertThreshLowCreditPercent {
				alerts = append(alerts, PlatformAlert{
					Code: "LOW_CREDITS_ACTIVE_CLINIC", Severity: "warning",
					Title:      fmt.Sprintf("Low credits for %s (%.1f%%)", slug, pct),
					Detail:     fmt.Sprintf("%d / %d credits left with %d bookings in 14d", cm.rem, cm.granted, b14Map[t.ID]),
					TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: nowUTC,
				})
			}
		}
		// 11. Activated clinic with no bookings in 14 days
		if (t.OnboardingCompleted || t.FirstConfirmedBookingAt != nil) &&
			nowUTC.Sub(t.CreatedAt) >= time.Duration(AlertThreshNoBookingDays)*24*time.Hour &&
			b14Map[t.ID] == 0 {
			alerts = append(alerts, PlatformAlert{
				Code: "NO_BOOKINGS_14D", Severity: "warning",
				Title:      fmt.Sprintf("No bookings in 14d: %s", slug),
				Detail:     "Activated clinic has received zero bookings in the past 14 days",
				TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: since14,
			})
		}
		// 12. Google disconnected after being connected
		if t.GoogleEverConnected && (!t.GoogleCalendarEnabled || strings.TrimSpace(t.GoogleCalendarToken) == "" || t.GoogleLastTokenErrorAt != nil) {
			since := nowUTC
			if t.GoogleLastTokenErrorAt != nil {
				since = *t.GoogleLastTokenErrorAt
			}
			alerts = append(alerts, PlatformAlert{
				Code: "GOOGLE_DISCONNECTED", Severity: "warning",
				Title:      fmt.Sprintf("Google Calendar disconnected: %s", slug),
				Detail:     "Clinic previously connected Google Calendar; sync disabled or token refresh failed",
				TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: since,
			})
		}
	}

	// 13. Negative gross margin (last 30d: LLM estimated cost > revenue)
	since30Str := nairobiDateStr(nowUTC.AddDate(0, 0, -29))
	var llmByTenant []struct {
		TenantID uint
		InTok    int64
		OutTok   int64
	}
	_ = db.Model(&LLMUsageDaily{}).Where("date >= ?", since30Str).
		Select("tenant_id, COALESCE(SUM(input_tokens),0) as in_tok, COALESCE(SUM(output_tokens),0) as out_tok").
		Group("tenant_id").Scan(&llmByTenant).Error
	var revByTenant []struct {
		TenantID uint
		Rev      int64
	}
	_ = db.Model(&Payment{}).Where("status = ? AND created_at >= ?", PaymentStatusSucceeded, nowUTC.AddDate(0, 0, -29)).
		Select("tenant_id, COALESCE(SUM(amount_kes),0) as rev").Group("tenant_id").Scan(&revByTenant).Error
	revMap := make(map[uint]float64, len(revByTenant))
	for _, r := range revByTenant {
		revMap[r.TenantID] = float64(r.Rev)
	}
	for _, l := range llmByTenant {
		cost := EstimateLLMCostKES(l.InTok, l.OutTok)
		if cost > 0 && cost > revMap[l.TenantID] {
			slug, link := linkFor(l.TenantID)
			tid := l.TenantID
			alerts = append(alerts, PlatformAlert{
				Code: "NEGATIVE_GROSS_MARGIN", Severity: "warning",
				Title:      fmt.Sprintf("Negative gross margin: %s", slug),
				Detail:     fmt.Sprintf("30d LLM cost KES %.2f exceeds revenue KES %.2f", cost, revMap[l.TenantID]),
				TenantID:   &tid, TenantSlug: slug, ClinicLink: link, Since: nowUTC,
			})
		}
	}

	return alerts
}

// ============================================================
// GET /platform/metrics/alerts
// ============================================================

func getPlatformMetricsAlertsHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	alerts := computePlatformAlerts(nowUTC)
	return c.JSON(fiber.Map{
		"generated_at": nowUTC,
		"total":        len(alerts),
		"alerts":       alerts,
	})
}

// SendPlatformDailyDigestEmail optionally mails the daily needs-attention summary to PLATFORM_ALERT_EMAIL (off when unset).
func SendPlatformDailyDigestEmail(nowUTC time.Time) error {
	if getPlatformAlertEmail() == "" {
		return nil
	}
	alerts := computePlatformAlerts(nowUTC)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Booka Platform Daily Digest (%s EAT)\n", nowUTC.In(getAppLocation()).Format("2006-01-02")))
	b.WriteString(fmt.Sprintf("Active alerts: %d\n\n", len(alerts)))
	for _, a := range alerts {
		b.WriteString(fmt.Sprintf("- [%s] %s (%s)\n", strings.ToUpper(a.Severity), a.Title, a.Detail))
	}
	return sendPlatformAlertEmail(fmt.Sprintf("Booka Daily Digest - %d alerts", len(alerts)), b.String())
}

// ============================================================
// GET /platform/metrics/overview (FAST <1s on 10,000+ seeded appointments!)
// ============================================================

func getPlatformMetricsOverviewHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	fromTime, toTime, prevFrom, prevTo, fromStr, toStr := parseAnalyticsRange(c, nowUTC)

	// Pure SQL aggregate counts (zero N+1 loops over 10k rows)
	var bookings30, bookingsPrev, bookingsToday int64
	since30 := nowUTC.AddDate(0, 0, -29)
	since60 := nowUTC.AddDate(0, 0, -59)
	todayLocal := nowUTC.In(getAppLocation())
	todayStartUTC := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 0, 0, 0, getAppLocation()).UTC()

	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).Count(&bookings30).Error
	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ?", prevFrom, prevTo).Count(&bookingsPrev).Error
	_ = db.Model(&Appointment{}).Where("created_at >= ?", todayStartUTC).Count(&bookingsToday).Error

	var activeClinics30 int64
	_ = db.Raw(`SELECT COUNT(DISTINCT id) FROM tenants WHERE last_login_at >= ? OR last_booking_at >= ? OR id IN (SELECT DISTINCT tenant_id FROM appointments WHERE created_at >= ?)`,
		since30, since30, since30).Scan(&activeClinics30).Error

	var newSignups, prevSignups int64
	_ = db.Model(&Tenant{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).Count(&newSignups).Error
	_ = db.Model(&Tenant{}).Where("created_at >= ? AND created_at <= ?", prevFrom, prevTo).Count(&prevSignups).Error

	var subs []Subscription
	_ = db.Find(&subs).Error
	mrrMap, totalMRR, _, _, _, _ := computePlatformMRRMap(subs, nowUTC)

	// At-risk MRR (past_due, suspended, or CRM stage at_risk/past_due)
	var atRiskAccts []ClientAccount
	_ = db.Where("tenant_id IS NOT NULL AND stage IN ?", []string{CRMStageAtRisk, CRMStagePastDue}).Find(&atRiskAccts).Error
	atRiskSet := make(map[uint]bool)
	for _, a := range atRiskAccts {
		if a.TenantID != nil {
			atRiskSet[*a.TenantID] = true
		}
	}
	for _, s := range subs {
		if s.Status == SubStatusPastDue || s.Status == SubStatusSuspended {
			atRiskSet[s.TenantID] = true
		}
	}
	var atRiskMRR float64
	for tid := range atRiskSet {
		atRiskMRR += mrrMap[tid]
	}

	// Gross margin % over selected period
	var revSum struct{ Total int64 }
	_ = db.Model(&Payment{}).Where("status = ? AND created_at >= ? AND created_at <= ?", PaymentStatusSucceeded, fromTime, toTime).
		Select("COALESCE(SUM(amount_kes),0) as total").Scan(&revSum).Error
	var llmSums struct {
		InTok  int64
		OutTok int64
	}
	_ = db.Model(&LLMUsageDaily{}).Where("date >= ? AND date <= ?", fromStr, toStr).
		Select("COALESCE(SUM(input_tokens),0) as in_tok, COALESCE(SUM(output_tokens),0) as out_tok").Scan(&llmSums).Error
	llmCostKES := EstimateLLMCostKES(llmSums.InTok, llmSums.OutTok)
	var grossMarginPct float64
	if revSum.Total > 0 {
		grossMarginPct = round2((float64(revSum.Total) - llmCostKES) / float64(revSum.Total) * 100.0)
	}

	// Live 5xx rate in 15m
	_, _, fiveXXPct := GetRecent15Min5xxStats(nowUTC)

	// CRM overdue tasks & at-risk/past-due accounts with no contact in 14d
	var overdueTasks int64
	_ = db.Model(&CRMTask{}).Where("status = ? AND due_at IS NOT NULL AND due_at < ?", "open", nowUTC).Count(&overdueTasks).Error

	since14 := nowUTC.Add(-14 * 24 * time.Hour)
	var noContactRisk int64
	for _, a := range atRiskAccts {
		var recentManual int64
		_ = db.Model(&CRMActivity{}).Where("account_id = ? AND is_system = ? AND at >= ?", a.ID, false, since14).Count(&recentManual).Error
		var recentNote int64
		_ = db.Model(&CRMNote{}).Where("account_id = ? AND created_at >= ?", a.ID, since14).Count(&recentNote).Error
		if recentManual == 0 && recentNote == 0 {
			noContactRisk++
		}
	}

	// Booking sparkline from MetricDaily (fallback single SQL group-by if not yet rolled up)
	type sparkPt struct {
		Date  string  `json:"date"`
		Value float64 `json:"value"`
	}
	var dailyRows []struct {
		Date  string
		Value float64
	}
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ? AND date >= ? AND date <= ?", "platform", "bookings_created", fromStr, toStr).
		Order("date ASC").Select("date, value").Scan(&dailyRows).Error
	spark := make([]sparkPt, 0, len(dailyRows))
	for _, r := range dailyRows {
		spark = append(spark, sparkPt{Date: r.Date, Value: r.Value})
	}

	// Silence unused var warning
	_ = since60

	alerts := computePlatformAlerts(nowUTC)
	return c.JSON(fiber.Map{
		"from":                 fromStr,
		"to":                   toStr,
		"generated_at":         nowUTC,
		"mrr_kes":              round2(totalMRR),
		"arr_kes":              round2(totalMRR * 12.0),
		"active_clinics_30d":   activeClinics30,
		"bookings_period":      bookings30,
		"bookings_prev_period": bookingsPrev,
		"bookings_today":       bookingsToday,
		"gross_margin_pct":     grossMarginPct,
		"llm_cost_kes":         llmCostKES,
		"revenue_cash_kes":     revSum.Total,
		"error_5xx_pct_15m":    fiveXXPct,
		"at_risk_mrr_kes":      round2(atRiskMRR),
		"new_signups":          newSignups,
		"new_signups_prev":     prevSignups,
		"no_contact_risk_14d":  noContactRisk,
		"overdue_tasks":        overdueTasks,
		"bookings_sparkline":   spark,
		"alerts":               alerts,
	})
}

// ============================================================
// GET /platform/metrics/revenue (6.9)
// ============================================================

func getPlatformMetricsRevenueHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	fromTime, toTime, _, _, fromStr, toStr := parseAnalyticsRange(c, nowUTC)

	var subs []Subscription
	_ = db.Find(&subs).Error
	mrrMap, totalMRR, byPlanCount, byPlanMRR, annualCount, monthlyCount := computePlatformMRRMap(subs, nowUTC)

	payingClinics := annualCount + monthlyCount
	var arpa float64
	if payingClinics > 0 {
		arpa = round2(totalMRR / float64(payingClinics))
	}

	// Payments breakdown in range
	var payments []Payment
	_ = db.Where("created_at >= ? AND created_at <= ?", fromTime, toTime).Find(&payments).Error
	revBySource := map[string]int64{"plans": 0, "packs": 0, "extra_doctors": 0, "annual": 0}
	revByProvider := map[string]int64{"mpesa": 0, "card": 0}
	var cashCollected int64
	var payTotal, paySucceeded, payFailed int64
	var ratibaCount, stkCount int64
	retryRecovery := map[string]int64{"attempt_0": 0, "attempt_1": 0, "attempt_3": 0, "attempt_5": 0}

	for _, p := range payments {
		payTotal++
		if p.Status == PaymentStatusSucceeded {
			paySucceeded++
			cashCollected += int64(p.AmountKES)
			if p.Kind == PaymentKindPack {
				revBySource["packs"] += int64(p.AmountKES)
			} else if p.Kind == PaymentKindExtraDoctor {
				revBySource["extra_doctors"] += int64(p.AmountKES)
			} else if strings.EqualFold(p.BillingInterval, BillingIntervalAnnual) {
				revBySource["annual"] += int64(p.AmountKES)
			} else {
				revBySource["plans"] += int64(p.AmountKES)
			}
			prov := strings.ToLower(p.Provider)
			if strings.Contains(prov, "paystack") || strings.Contains(prov, "card") {
				revByProvider["card"] += int64(p.AmountKES)
			} else {
				revByProvider["mpesa"] += int64(p.AmountKES)
			}
			if strings.Contains(prov, "ratiba") {
				ratibaCount++
			} else if strings.Contains(prov, "daraja") || strings.Contains(prov, "mpesa") {
				stkCount++
			}
			if p.RenewalIdempotencyKey != nil && *p.RenewalIdempotencyKey != "" {
				k := *p.RenewalIdempotencyKey
				switch {
				case strings.HasSuffix(k, ":attempt:1"):
					retryRecovery["attempt_0"]++
				case strings.HasSuffix(k, ":attempt:2"):
					retryRecovery["attempt_1"]++
				case strings.HasSuffix(k, ":attempt:3"):
					retryRecovery["attempt_3"]++
				default:
					retryRecovery["attempt_5"]++
				}
			}
		} else if p.Status == PaymentStatusFailed {
			payFailed++
		}
	}

	var invoicedTotal int64
	_ = db.Model(&Invoice{}).Where("issued_at >= ? AND issued_at <= ?", fromTime, toTime).
		Select("COALESCE(SUM(total_kes),0)").Scan(&invoicedTotal).Error

	var refundsCount int64
	var adjustTotal int64
	_ = db.Model(&CreditLedger{}).Where("entry_type = ? AND created_at >= ? AND created_at <= ?", LedgerTypeRefund, fromTime, toTime).Count(&refundsCount).Error
	_ = db.Model(&CreditLedger{}).Where("entry_type = ? AND created_at >= ? AND created_at <= ?", LedgerTypeAdjust, fromTime, toTime).
		Select("COALESCE(SUM(qty),0)").Scan(&adjustTotal).Error

	// Past due total & 30-day renewal forecast
	var pastDueAmount float64
	var forecastExpected, forecastAtRisk float64
	next30 := nowUTC.AddDate(0, 0, 30)
	for _, s := range subs {
		m := mrrMap[s.TenantID]
		if s.Status == SubStatusPastDue {
			pastDueAmount += m
		}
		if s.Status == SubStatusActive && !s.PeriodEnd.Before(nowUTC) && !s.PeriodEnd.After(next30) {
			forecastExpected += m
			if s.RenewalAttempts > 0 {
				forecastAtRisk += m
			}
		}
	}

	// MRR Bridge (from plan metrics / subscription transitions in period)
	var mrrNew, mrrExpansion, mrrContraction, mrrChurned, mrrReactivation float64
	var billingEvs []BillingMetricEvent
	_ = db.Where("created_at >= ? AND created_at <= ?", fromTime, toTime).Find(&billingEvs).Error
	var firstEverMonth time.Time
	for _, s := range subs {
		if firstEverMonth.IsZero() || s.CreatedAt.Before(firstEverMonth) {
			firstEverMonth = s.CreatedAt
		}
	}
	for _, ev := range billingEvs {
		switch ev.EventType {
		case "trial_converted":
			mrrNew += mrrMap[ev.TenantID]
		case "plan_upgrade":
			mrrExpansion += math.Max(0, mrrMap[ev.TenantID]*0.5)
		case "plan_downgrade":
			mrrContraction += math.Max(0, mrrMap[ev.TenantID]*0.3)
		case "reactivated":
			mrrReactivation += mrrMap[ev.TenantID]
		}
	}
	for _, s := range subs {
		if (s.Status == SubStatusCancelled || s.Status == SubStatusSuspended) && !s.UpdatedAt.Before(fromTime) && !s.UpdatedAt.After(toTime) {
			if s.SnapshotMonthlyKES > 0 {
				if strings.EqualFold(s.BillingInterval, BillingIntervalAnnual) && s.SnapshotAnnualKES > 0 {
					mrrChurned += float64(s.SnapshotAnnualKES) / 12.0
				} else {
					mrrChurned += float64(s.SnapshotMonthlyKES)
				}
			}
		}
	}
	startingMRR := math.Max(0, totalMRR-mrrNew-mrrExpansion-mrrReactivation+mrrContraction+mrrChurned)
	var nrr, grr, monthlyChurnPct float64
	if startingMRR > 0 {
		nrr = round2(((startingMRR + mrrExpansion + mrrReactivation - mrrContraction - mrrChurned) / startingMRR) * 100.0)
		grr = round2(((startingMRR - mrrContraction - mrrChurned) / startingMRR) * 100.0)
		monthlyChurnPct = round2((mrrChurned / startingMRR) * 100.0)
	}

	// Credits purchased vs spent vs expired (breakage)
	var crPurchased, crSpent, crExpired int64
	_ = db.Model(&CreditLedger{}).Where("entry_type = ? AND created_at >= ? AND created_at <= ?", LedgerTypeGrant, fromTime, toTime).
		Select("COALESCE(SUM(qty),0)").Scan(&crPurchased).Error
	_ = db.Model(&CreditLedger{}).Where("entry_type = ? AND created_at >= ? AND created_at <= ?", LedgerTypeSpend, fromTime, toTime).
		Select("COALESCE(SUM(ABS(qty)),0)").Scan(&crSpent).Error
	_ = db.Model(&CreditLedger{}).Where("entry_type = ? AND created_at >= ? AND created_at <= ?", LedgerTypeExpire, fromTime, toTime).
		Select("COALESCE(SUM(ABS(qty)),0)").Scan(&crExpired).Error

	// Gross margin per clinic & cost per booking
	var tenants []Tenant
	_ = db.Select("id, slug, name, created_at, onboarding_completed, first_confirmed_booking_at, booking_link_enabled").Find(&tenants).Error
	var llmByTenant []struct {
		TenantID uint
		InTok    int64
		OutTok   int64
	}
	_ = db.Model(&LLMUsageDaily{}).Where("date >= ? AND date <= ?", fromStr, toStr).
		Select("tenant_id, COALESCE(SUM(input_tokens),0) as in_tok, COALESCE(SUM(output_tokens),0) as out_tok").
		Group("tenant_id").Scan(&llmByTenant).Error
	llmCostMap := make(map[uint]float64)
	var totalLLMCost float64
	for _, l := range llmByTenant {
		c := EstimateLLMCostKES(l.InTok, l.OutTok)
		llmCostMap[l.TenantID] = c
		totalLLMCost += c
	}
	var revByTenant []struct {
		TenantID uint
		Rev      int64
	}
	_ = db.Model(&Payment{}).Where("status = ? AND created_at >= ? AND created_at <= ?", PaymentStatusSucceeded, fromTime, toTime).
		Select("tenant_id, COALESCE(SUM(amount_kes),0) as rev").Group("tenant_id").Scan(&revByTenant).Error
	revTenantMap := make(map[uint]int64)
	for _, r := range revByTenant {
		revTenantMap[r.TenantID] = r.Rev
	}
	var bookByTenant []struct {
		TenantID uint
		Cnt      int64
	}
	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).
		Select("tenant_id, COUNT(*) as cnt").Group("tenant_id").Scan(&bookByTenant).Error
	bookMap := make(map[uint]int64)
	var totalBookings int64
	for _, b := range bookByTenant {
		bookMap[b.TenantID] = b.Cnt
		totalBookings += b.Cnt
	}

	marginByClinic := make([]fiber.Map, 0, len(tenants))
	for _, t := range tenants {
		rev := float64(revTenantMap[t.ID])
		cost := llmCostMap[t.ID]
		gm := round2(rev - cost)
		var gmPct float64
		if rev > 0 {
			gmPct = round2(gm / rev * 100.0)
		}
		var costPerBook float64
		if bookMap[t.ID] > 0 {
			costPerBook = round2(cost / float64(bookMap[t.ID]))
		}
		marginByClinic = append(marginByClinic, fiber.Map{
			"tenant_id":        t.ID,
			"slug":             t.Slug,
			"name":             t.Name,
			"revenue_kes":      rev,
			"llm_cost_kes":     cost,
			"gross_margin_kes": gm,
			"gross_margin_pct": gmPct,
			"bookings":         bookMap[t.ID],
			"cost_per_booking": costPerBook,
		})
	}

	var overallGMPct, costPerBooking float64
	if cashCollected > 0 {
		overallGMPct = round2((float64(cashCollected) - totalLLMCost) / float64(cashCollected) * 100.0)
	}
	if totalBookings > 0 {
		costPerBooking = round2(totalLLMCost / float64(totalBookings))
	}

	// LTV guard: requires 3+ months of platform data
	var ltvAvailable bool
	var ltvKES float64
	if !firstEverMonth.IsZero() && nowUTC.Sub(firstEverMonth) >= 90*24*time.Hour && monthlyChurnPct > 0 {
		ltvAvailable = true
		ltvKES = round2(arpa * (overallGMPct / 100.0) / (monthlyChurnPct / 100.0))
	}

	// Trial funnel + median days between steps
	var setupDoneCnt, firstBookCnt, paidCnt int
	var daysSignupToSetup, daysSetupToBook, daysBookToPaid []float64
	paidByTenant := make(map[uint]time.Time)
	var firstPayments []struct {
		TenantID uint
		FirstAt  string
	}
	_ = db.Model(&Payment{}).Where("status = ?", PaymentStatusSucceeded).
		Select("tenant_id, MIN(created_at) as first_at").Group("tenant_id").Scan(&firstPayments).Error
	for _, fp := range firstPayments {
		paidByTenant[fp.TenantID] = parseFlexibleTimeString(fp.FirstAt)
	}
	for _, t := range tenants {
		if t.OnboardingCompleted {
			setupDoneCnt++
			daysSignupToSetup = append(daysSignupToSetup, math.Max(0, t.UpdatedAt.Sub(t.CreatedAt).Hours()/24.0))
		}
		if t.FirstConfirmedBookingAt != nil {
			firstBookCnt++
			if t.OnboardingCompleted {
				daysSetupToBook = append(daysSetupToBook, math.Max(0, t.FirstConfirmedBookingAt.Sub(t.CreatedAt).Hours()/24.0))
			}
		}
		if pAt, ok := paidByTenant[t.ID]; ok && !pAt.IsZero() {
			paidCnt++
			if t.FirstConfirmedBookingAt != nil {
				daysBookToPaid = append(daysBookToPaid, math.Max(0, pAt.Sub(*t.FirstConfirmedBookingAt).Hours()/24.0))
			}
		}
	}

	var paySuccessRate float64
	if payTotal > 0 {
		paySuccessRate = round2(float64(paySucceeded) / float64(payTotal) * 100.0)
	}
	var ratibaSharePct float64
	if ratibaCount+stkCount > 0 {
		ratibaSharePct = round2(float64(ratibaCount) / float64(ratibaCount+stkCount) * 100.0)
	}

	if strings.EqualFold(c.Query("format"), "csv") {
		var buf strings.Builder
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"TenantID", "Slug", "RevenueKES", "LLMCostKES", "GrossMarginKES", "Bookings", "CostPerBooking"})
		for _, m := range marginByClinic {
			_ = w.Write([]string{
				fmt.Sprint(m["tenant_id"]),
				fmt.Sprint(m["slug"]),
				fmt.Sprintf("%.2f", m["revenue_kes"]),
				fmt.Sprintf("%.2f", m["llm_cost_kes"]),
				fmt.Sprintf("%.2f", m["gross_margin_kes"]),
				fmt.Sprint(m["bookings"]),
				fmt.Sprintf("%.2f", m["cost_per_booking"]),
			})
		}
		w.Flush()
		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", `attachment; filename="booka-revenue-metrics.csv"`)
		return c.SendString(buf.String())
	}

	return c.JSON(fiber.Map{
		"from":                 fromStr,
		"to":                   toStr,
		"mrr_kes":              round2(totalMRR),
		"arr_kes":              round2(totalMRR * 12.0),
		"arpa_kes":             arpa,
		"paying_clinics":       payingClinics,
		"paying_by_plan":       byPlanCount,
		"mrr_by_plan":          byPlanMRR,
		"annual_count":         annualCount,
		"monthly_count":        monthlyCount,
		"mrr_bridge": fiber.Map{
			"starting_mrr": round2(startingMRR),
			"new":          round2(mrrNew),
			"expansion":    round2(mrrExpansion),
			"contraction":  round2(mrrContraction),
			"churned":      round2(mrrChurned),
			"reactivation": round2(mrrReactivation),
			"ending_mrr":   round2(totalMRR),
			"nrr_pct":      nrr,
			"grr_pct":      grr,
			"churn_pct":    monthlyChurnPct,
		},
		"revenue_by_source":    revBySource,
		"revenue_by_provider":  revByProvider,
		"cash_collected_kes":   cashCollected,
		"invoiced_kes":         invoicedTotal,
		"refunds_count":        refundsCount,
		"adjustments_qty":      adjustTotal,
		"past_due_amount_kes":  round2(pastDueAmount),
		"renewal_forecast_30d": fiber.Map{"expected_kes": round2(forecastExpected), "at_risk_kes": round2(forecastAtRisk)},
		"payment_success_rate": paySuccessRate,
		"payment_attempts":     payTotal,
		"payment_succeeded":    paySucceeded,
		"payment_failed":       payFailed,
		"retry_recovery":       retryRecovery,
		"ratiba_share_pct":     ratibaSharePct,
		"trial_funnel": fiber.Map{
			"signed_up":              len(tenants),
			"setup_complete":         setupDoneCnt,
			"first_confirmed_booking": firstBookCnt,
			"paid":                   paidCnt,
			"median_days_to_setup":   medianFloat64(daysSignupToSetup),
			"median_days_to_booking": medianFloat64(daysSetupToBook),
			"median_days_to_paid":    medianFloat64(daysBookToPaid),
		},
		"credits": fiber.Map{
			"purchased": crPurchased,
			"spent":     crSpent,
			"expired":   crExpired,
			"breakage_pct": func() float64 {
				if crPurchased == 0 {
					return 0
				}
				return round2(float64(crExpired) / float64(crPurchased) * 100.0)
			}(),
		},
		"gross_margin_pct": overallGMPct,
		"cost_per_booking": costPerBooking,
		"llm_cost_kes":     round2(totalLLMCost),
		"ltv_available":    ltvAvailable,
		"ltv_kes":          ltvKES,
		"margin_by_clinic": marginByClinic,
	})
}

// ============================================================
// GET /platform/metrics/usage (6.10)
// ============================================================

func getPlatformMetricsUsageHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	fromTime, toTime, _, _, fromStr, toStr := parseAnalyticsRange(c, nowUTC)

	since7 := nowUTC.AddDate(0, 0, -6)
	since30 := nowUTC.AddDate(0, 0, -29)
	var active7, active30 int64
	_ = db.Raw(`SELECT COUNT(DISTINCT id) FROM tenants WHERE last_login_at >= ? OR last_booking_at >= ? OR id IN (SELECT DISTINCT tenant_id FROM appointments WHERE created_at >= ?)`,
		since7, since7, since7).Scan(&active7).Error
	_ = db.Raw(`SELECT COUNT(DISTINCT id) FROM tenants WHERE last_login_at >= ? OR last_booking_at >= ? OR id IN (SELECT DISTINCT tenant_id FROM appointments WHERE created_at >= ?)`,
		since30, since30, since30).Scan(&active30).Error

	var srcRows []struct {
		Source string
		Cnt    int64
	}
	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).
		Select("COALESCE(NULLIF(TRIM(source),''), 'unknown') as source, COUNT(*) as cnt").
		Group("source").Scan(&srcRows).Error
	bySource := make(map[string]int64)
	for _, r := range srcRows {
		bySource[r.Source] = r.Cnt
	}

	var stRows []struct {
		Status string
		Cnt    int64
	}
	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).
		Select("status, COUNT(*) as cnt").Group("status").Scan(&stRows).Error
	byStatus := make(map[string]int64)
	var totalAppts, cancelledAppts, noShowAppts, confirmedAppts, expiredPending int64
	for _, r := range stRows {
		byStatus[r.Status] = r.Cnt
		totalAppts += r.Cnt
		switch r.Status {
		case StatusCancelled:
			cancelledAppts += r.Cnt
		case StatusNoShow:
			noShowAppts += r.Cnt
		case StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCompleted:
			confirmedAppts += r.Cnt
		}
	}
	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ? AND cancelled_by = ?", fromTime, toTime, "system:pending_expiry").Count(&expiredPending).Error

	var chatStarted, slotOffered, bookingConfirmed, remindersSent float64
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ? AND date >= ? AND date <= ?", "platform", "funnel_chat_started", fromStr, toStr).
		Select("COALESCE(SUM(value),0)").Scan(&chatStarted).Error
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ? AND date >= ? AND date <= ?", "platform", "funnel_slot_offered", fromStr, toStr).
		Select("COALESCE(SUM(value),0)").Scan(&slotOffered).Error
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ? AND date >= ? AND date <= ?", "platform", "funnel_booking_confirmed", fromStr, toStr).
		Select("COALESCE(SUM(value),0)").Scan(&bookingConfirmed).Error
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ? AND date >= ? AND date <= ?", "platform", "funnel_reminder_sent", fromStr, toStr).
		Select("COALESCE(SUM(value),0)").Scan(&remindersSent).Error

	var emergencyRows []struct {
		Date  string
		Value float64
	}
	_ = db.Model(&MetricDaily{}).Where("tenant_scope = ? AND key = ? AND date >= ? AND date <= ?", "platform", "emergencies", fromStr, toStr).
		Order("date ASC").Select("date, value").Scan(&emergencyRows).Error
	var emergencyTotal float64
	for _, e := range emergencyRows {
		emergencyTotal += e.Value
	}

	var tenants []Tenant
	_ = db.Select("id, slug, name, created_at, google_calendar_enabled, chatwoot_enabled, chatwoot_api_token, booking_confirmation_mode, allowed_embed_origins, baseline_no_show_percent, first_confirmed_booking_at").Find(&tenants).Error
	var featGCal, featWA, featApprovedTpl, featManual, featEmbed int
	var activationHours []float64
	var tplApprovedTenants []struct{ TenantID uint }
	_ = db.Model(&NotificationTemplate{}).Where("whats_app_status IN ?", []string{"APPROVED", "approved"}).
		Select("DISTINCT tenant_id").Scan(&tplApprovedTenants).Error
	featApprovedTpl = len(tplApprovedTenants)

	for _, t := range tenants {
		if t.GoogleCalendarEnabled {
			featGCal++
		}
		if t.ChatwootEnabled && strings.TrimSpace(t.ChatwootAPIToken) != "" {
			featWA++
		}
		if strings.EqualFold(t.BookingConfirmationMode, "manual") {
			featManual++
		}
		if len(t.GetAllowedEmbedOrigins()) > 0 {
			featEmbed++
		}
		if t.FirstConfirmedBookingAt != nil && t.FirstConfirmedBookingAt.After(t.CreatedAt) {
			activationHours = append(activationHours, t.FirstConfirmedBookingAt.Sub(t.CreatedAt).Hours())
		}
	}

	// Team size distribution
	var userCounts []struct {
		TenantID uint
		Cnt      int64
	}
	_ = db.Model(&User{}).Where("tenant_id > 0 AND status = ?", "active").Select("tenant_id, COUNT(*) as cnt").Group("tenant_id").Scan(&userCounts).Error
	var totalStaff int64
	for _, uc := range userCounts {
		totalStaff += uc.Cnt
	}
	var avgTeamSize float64
	if len(tenants) > 0 {
		avgTeamSize = round2(float64(totalStaff) / float64(len(tenants)))
	}

	var noShowPct, cancelPct, pendingExpiryPct, bookingsPerClinic, reminderConfirmPct float64
	if totalAppts > 0 {
		noShowPct = round2(float64(noShowAppts) / float64(totalAppts) * 100.0)
		cancelPct = round2(float64(cancelledAppts) / float64(totalAppts) * 100.0)
		pendingExpiryPct = round2(float64(expiredPending) / float64(totalAppts) * 100.0)
	}
	if len(tenants) > 0 {
		bookingsPerClinic = round2(float64(totalAppts) / float64(len(tenants)))
	}
	if remindersSent > 0 {
		reminderConfirmPct = round2(math.Min(100, float64(confirmedAppts)/remindersSent*100.0))
	}

	// Per-clinic baseline vs current no-show comparison
	var clinicNoShows []struct {
		TenantID uint
		Total    int64
		NoShows  int64
	}
	_ = db.Model(&Appointment{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).
		Select("tenant_id, COUNT(*) as total, SUM(CASE WHEN status = 'no_show' THEN 1 ELSE 0 END) as no_shows").
		Group("tenant_id").Scan(&clinicNoShows).Error
	nsMap := make(map[uint]struct{ total, ns int64 })
	for _, cn := range clinicNoShows {
		nsMap[cn.TenantID] = struct{ total, ns int64 }{cn.Total, cn.NoShows}
	}
	noShowCompare := make([]fiber.Map, 0, len(tenants))
	for _, t := range tenants {
		rec := nsMap[t.ID]
		var curPct float64
		if rec.total > 0 {
			curPct = round2(float64(rec.ns) / float64(rec.total) * 100.0)
		}
		var delta *float64
		if t.BaselineNoShowPercent != nil {
			d := round2(curPct - *t.BaselineNoShowPercent)
			delta = &d
		}
		noShowCompare = append(noShowCompare, fiber.Map{
			"tenant_id":            t.ID,
			"slug":                 t.Slug,
			"baseline_no_show_pct": t.BaselineNoShowPercent,
			"current_no_show_pct":  curPct,
			"delta_pct":            delta,
		})
	}

	if strings.EqualFold(c.Query("format"), "csv") {
		var buf strings.Builder
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"Source", "Count"})
		for k, v := range bySource {
			_ = w.Write([]string{k, strconv.FormatInt(v, 10)})
		}
		w.Flush()
		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", `attachment; filename="booka-usage-metrics.csv"`)
		return c.SendString(buf.String())
	}

	return c.JSON(fiber.Map{
		"from":                 fromStr,
		"to":                   toStr,
		"active_clinics_7d":    active7,
		"active_clinics_30d":   active30,
		"bookings_total":       totalAppts,
		"bookings_per_clinic":  bookingsPerClinic,
		"bookings_by_source":   bySource,
		"bookings_by_status":   byStatus,
		"booking_funnel": fiber.Map{
			"chat_started":      int64(chatStarted),
			"slot_offered":      int64(slotOffered),
			"booking_confirmed": int64(bookingConfirmed),
		},
		"reminders_sent":             int64(remindersSent),
		"reminder_confirm_rate_pct":  reminderConfirmPct,
		"pending_expiry_count":       expiredPending,
		"pending_expiry_rate_pct":    pendingExpiryPct,
		"no_show_rate_pct":           noShowPct,
		"cancellation_rate_pct":      cancelPct,
		"no_show_vs_baseline":        noShowCompare,
		"emergencies_total":          int64(emergencyTotal),
		"emergencies_daily":          emergencyRows,
		"median_activation_hours":    medianFloat64(activationHours),
		"feature_adoption": fiber.Map{
			"google_calendar":      featGCal,
			"whatsapp_chatwoot":    featWA,
			"approved_templates":   featApprovedTpl,
			"manual_confirmation":  featManual,
			"embed_widget":         featEmbed,
			"avg_team_size":        avgTeamSize,
			"total_clinics":        len(tenants),
		},
	})
}

// ============================================================
// GET /platform/metrics/health (6.11)
// ============================================================

func getPlatformMetricsHealthHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	FlushTelemetryBuffers()
	_, _, _, _, fromStr, toStr := parseAnalyticsRange(c, nowUTC)

	var reqRows []RequestStatDaily
	_ = db.Where("date >= ? AND date <= ?", fromStr, toStr).Order("date DESC, route_group ASC").Find(&reqRows).Error

	var llmAgg struct {
		Calls    int64
		Errors   int64
		Timeouts int64
		InTok    int64
		OutTok   int64
		MaxP95   float64
	}
	_ = db.Model(&LLMUsageDaily{}).Where("date >= ? AND date <= ?", fromStr, toStr).
		Select("COALESCE(SUM(calls),0) as calls, COALESCE(SUM(errors),0) as errors, COALESCE(SUM(timeouts),0) as timeouts, COALESCE(SUM(input_tokens),0) as in_tok, COALESCE(SUM(output_tokens),0) as out_tok, COALESCE(MAX(p95_ms),0) as max_p95").
		Scan(&llmAgg).Error

	var llmErrPct, llmTimeoutPct float64
	if llmAgg.Calls > 0 {
		llmErrPct = round2(float64(llmAgg.Errors) / float64(llmAgg.Calls) * 100.0)
		llmTimeoutPct = round2(float64(llmAgg.Timeouts) / float64(llmAgg.Calls) * 100.0)
	}

	var webhookRows []struct {
		Provider string
		Success  int64
		Failure  int64
		SigFail  int64
	}
	_ = db.Model(&WebhookStatDaily{}).Where("date >= ? AND date <= ?", fromStr, toStr).
		Select("provider, COALESCE(SUM(success_count),0) as success, COALESCE(SUM(failure_count),0) as failure, COALESCE(SUM(signature_failures),0) as sig_fail").
		Group("provider").Scan(&webhookRows).Error

	var notifByChannel []struct {
		Channel string
		Total   int64
		Sent    int64
	}
	_ = db.Model(&Notification{}).
		Select("channel, COUNT(*) as total, SUM(CASE WHEN status IN ('sent','delivered') THEN 1 ELSE 0 END) as sent").
		Group("channel").Scan(&notifByChannel).Error

	var queueDepth int64
	_ = db.Model(&Notification{}).Where("status = ?", NotifStatusQueued).Count(&queueDepth).Error
	var oldestQueued Notification
	var oldestAgeMin float64
	if db.Where("status = ?", NotifStatusQueued).Order("created_at ASC").First(&oldestQueued).Error == nil {
		oldestAgeMin = round2(nowUTC.Sub(oldestQueued.CreatedAt).Minutes())
	}

	// Job last run and overdue status
	jobs := make([]fiber.Map, 0, len(jobExpectedIntervals))
	jobNames := make([]string, 0, len(jobExpectedIntervals))
	for k := range jobExpectedIntervals {
		jobNames = append(jobNames, k)
	}
	sort.Strings(jobNames)
	for _, jn := range jobNames {
		interval := jobExpectedIntervals[jn]
		var jr JobRun
		err := db.Where("name = ?", jn).Order("started_at DESC").First(&jr).Error
		if err != nil {
			jobs = append(jobs, fiber.Map{
				"name": jn, "status": "never_run", "overdue": false, "expected_interval_min": interval.Minutes(),
			})
			continue
		}
		overdue := nowUTC.Sub(jr.StartedAt) > time.Duration(float64(interval)*AlertThreshJobOverdueMult)
		jobs = append(jobs, fiber.Map{
			"name":                  jn,
			"last_started_at":       jr.StartedAt,
			"last_finished_at":      jr.FinishedAt,
			"status":                jr.Status,
			"error_code":            jr.ErrorCode,
			"items":                 jr.Items,
			"expected_interval_min": interval.Minutes(),
			"overdue":               overdue,
		})
	}

	var payPending10m, mismatches, unallocatedC2B int64
	_ = db.Model(&Payment{}).Where("status = ? AND created_at <= ?", PaymentStatusPending, nowUTC.Add(-10*time.Minute)).Count(&payPending10m).Error
	_ = db.Model(&Payment{}).Where("status = ? OR result_code = ? OR LOWER(COALESCE(result_desc,'')) LIKE ?", "amount_mismatch", "AMOUNT_MISMATCH", "%mismatch%").Count(&mismatches).Error
	_ = db.Model(&UnallocatedPayment{}).Where("status = ?", "unallocated").Count(&unallocatedC2B).Error

	var googleTokenErrs24h, googleDisconnected int64
	_ = db.Model(&GoogleTokenFailure{}).Where("occurred_at >= ?", nowUTC.Add(-24*time.Hour)).Count(&googleTokenErrs24h).Error
	_ = db.Model(&Tenant{}).Where("google_ever_connected = ? AND (google_calendar_enabled = ? OR TRIM(COALESCE(google_calendar_token,'')) = '' OR google_last_token_error_at IS NOT NULL)", true, false).Count(&googleDisconnected).Error

	var tplCounts []struct {
		Status string
		Cnt    int64
	}
	_ = db.Model(&NotificationTemplate{}).Select("whats_app_status as status, COUNT(*) as cnt").Group("whats_app_status").Scan(&tplCounts).Error
	waTemplates := make(map[string]int64)
	for _, tc := range tplCounts {
		waTemplates[tc.Status] = tc.Cnt
	}

	t15, e15, pct15 := GetRecent15Min5xxStats(nowUTC)
	dbSizeBytes := computeDatabaseSizeBytes()

	return c.JSON(fiber.Map{
		"from":              fromStr,
		"to":                toStr,
		"recent_15m_reqs":   t15,
		"recent_15m_5xx":    e15,
		"recent_15m_5xx_pct": pct15,
		"requests_by_group": reqRows,
		"llm": fiber.Map{
			"calls":         llmAgg.Calls,
			"errors":        llmAgg.Errors,
			"error_pct":     llmErrPct,
			"timeouts":      llmAgg.Timeouts,
			"timeout_pct":   llmTimeoutPct,
			"input_tokens":  llmAgg.InTok,
			"output_tokens": llmAgg.OutTok,
			"p95_ms":        llmAgg.MaxP95,
			"est_cost_kes":  EstimateLLMCostKES(llmAgg.InTok, llmAgg.OutTok),
		},
		"webhooks":                 webhookRows,
		"notification_channels":    notifByChannel,
		"notification_queue_depth": queueDepth,
		"notification_oldest_min":  oldestAgeMin,
		"jobs":                     jobs,
		"payments_pending_10m":     payPending10m,
		"amount_mismatches":        mismatches,
		"unallocated_c2b":          unallocatedC2B,
		"google_token_errors_24h":  googleTokenErrs24h,
		"google_disconnected":      googleDisconnected,
		"whatsapp_templates":       waTemplates,
		"database_size_bytes":      dbSizeBytes,
	})
}

// ============================================================
// GET /platform/metrics/signups (6.14 + 6.19 CRM Extra Metrics)
// ============================================================

func getPlatformMetricsSignupsHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	loc := getAppLocation()
	fromTime, toTime, prevFrom, prevTo, fromStr, toStr := parseAnalyticsRange(c, nowUTC)

	nowLocal := nowUTC.In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc).UTC()
	since7 := todayStart.AddDate(0, 0, -6)
	since30 := todayStart.AddDate(0, 0, -29)

	var signupsToday, signups7d, signups30d, signupsPeriod, signupsPrev int64
	_ = db.Model(&Tenant{}).Where("created_at >= ?", todayStart).Count(&signupsToday).Error
	_ = db.Model(&Tenant{}).Where("created_at >= ?", since7).Count(&signups7d).Error
	_ = db.Model(&Tenant{}).Where("created_at >= ?", since30).Count(&signups30d).Error
	_ = db.Model(&Tenant{}).Where("created_at >= ? AND created_at <= ?", fromTime, toTime).Count(&signupsPeriod).Error
	_ = db.Model(&Tenant{}).Where("created_at >= ? AND created_at <= ?", prevFrom, prevTo).Count(&signupsPrev).Error

	var tenants []Tenant
	_ = db.Order("created_at DESC").Find(&tenants).Error

	bySource := make(map[string]int64)
	byCampaign := make(map[string]int64)
	byRef := make(map[string]int64)
	byClinicType := make(map[string]int64)
	byCounty := make(map[string]int64)
	stepDropOff := map[string]int64{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0, "6": 0}
	var stalled []fiber.Map

	// Fetch staff primary contacts for stalled signups
	var accts []ClientAccount
	_ = db.Find(&accts).Error
	acctByTenant := make(map[uint]ClientAccount)
	for _, a := range accts {
		if a.TenantID != nil {
			acctByTenant[*a.TenantID] = a
		}
	}
	var contacts []CRMContact
	_ = db.Order("is_primary DESC, id ASC").Find(&contacts).Error
	contactByAcct := make(map[uint]CRMContact)
	for _, ct := range contacts {
		if _, ok := contactByAcct[ct.AccountID]; !ok {
			contactByAcct[ct.AccountID] = ct
		}
	}

	var firstPaidMap = make(map[uint]time.Time)
	var paidRows []struct {
		TenantID uint
		FirstAt  string
	}
	_ = db.Model(&Payment{}).Where("status = ?", PaymentStatusSucceeded).
		Select("tenant_id, MIN(created_at) as first_at").Group("tenant_id").Scan(&paidRows).Error
	for _, pr := range paidRows {
		firstPaidMap[pr.TenantID] = parseFlexibleTimeString(pr.FirstAt)
	}

	type cohortAgg struct {
		WeekStart     string
		SignedUp      int
		SetupComplete int
		FirstBooking  int
		Paid          int
		DaysToSetup   []float64
		DaysToBook    []float64
		DaysToPaid    []float64
	}
	cohortsMap := make(map[string]*cohortAgg)
	var timeToFirstBookingHours []float64

	for _, t := range tenants {
		inRange := !t.CreatedAt.Before(fromTime) && !t.CreatedAt.After(toTime)
		if inRange {
			bySource[choose(t.SignupSource, "direct")]++
			if t.SignupCampaign != "" {
				byCampaign[t.SignupCampaign]++
			}
			if t.SignupRef != "" {
				byRef[t.SignupRef]++
			}
			byClinicType[choose(t.ClinicType, "unspecified")]++
			byCounty[choose(t.County, "unspecified")]++
		}
		hStep := t.HighestOnboardingStep
		if hStep < t.OnboardingStep {
			hStep = t.OnboardingStep
		}
		if hStep < 1 {
			hStep = 1
		}
		if hStep > 6 {
			hStep = 6
		}
		stepDropOff[strconv.Itoa(hStep)]++

		if !t.OnboardingCompleted && nowUTC.Sub(t.UpdatedAt) >= 72*time.Hour {
			acct := acctByTenant[t.ID]
			ct := contactByAcct[acct.ID]
			stalled = append(stalled, fiber.Map{
				"tenant_id":     t.ID,
				"tenant_slug":   t.Slug,
				"name":          t.Name,
				"account_id":    acct.ID,
				"signup_source": choose(t.SignupSource, "direct"),
				"highest_step":  hStep,
				"updated_at":    t.UpdatedAt,
				"contact_email": ct.Email,
				"contact_phone": choose(ct.Phone, t.Phone),
			})
		}

		// Cohort bucketing (weekly ISO Monday)
		localT := t.CreatedAt.In(loc)
		offset := (int(localT.Weekday()) + 6) % 7
		wk := time.Date(localT.Year(), localT.Month(), localT.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -offset).Format("2006-01-02")
		cg, ok := cohortsMap[wk]
		if !ok {
			cg = &cohortAgg{WeekStart: wk}
			cohortsMap[wk] = cg
		}
		cg.SignedUp++
		if t.OnboardingCompleted {
			cg.SetupComplete++
			cg.DaysToSetup = append(cg.DaysToSetup, math.Max(0, t.UpdatedAt.Sub(t.CreatedAt).Hours()/24.0))
		}
		if t.FirstConfirmedBookingAt != nil {
			cg.FirstBooking++
			hr := math.Max(0, t.FirstConfirmedBookingAt.Sub(t.CreatedAt).Hours())
			timeToFirstBookingHours = append(timeToFirstBookingHours, hr)
			cg.DaysToBook = append(cg.DaysToBook, hr/24.0)
		}
		if pAt, ok := firstPaidMap[t.ID]; ok && !pAt.IsZero() {
			cg.Paid++
			cg.DaysToPaid = append(cg.DaysToPaid, math.Max(0, pAt.Sub(t.CreatedAt).Hours()/24.0))
		}
	}

	cohorts := make([]fiber.Map, 0, len(cohortsMap))
	for _, cg := range cohortsMap {
		cohorts = append(cohorts, fiber.Map{
			"week_start":             cg.WeekStart,
			"signed_up":              cg.SignedUp,
			"setup_complete":         cg.SetupComplete,
			"first_booking":          cg.FirstBooking,
			"paid":                   cg.Paid,
			"median_days_to_setup":   medianFloat64(cg.DaysToSetup),
			"median_days_to_booking": medianFloat64(cg.DaysToBook),
			"median_days_to_paid":    medianFloat64(cg.DaysToPaid),
		})
	}
	sort.Slice(cohorts, func(i, j int) bool {
		return fmt.Sprint(cohorts[i]["week_start"]) > fmt.Sprint(cohorts[j]["week_start"])
	})

	// Extra CRM metrics (6.19)
	var convertedLeads, totalLeadsEver int64
	var leadConvertDays []float64
	stageCounts := make(map[string]int64)
	lossReasons := make(map[string]int64)
	ownerCounts := make(map[uint]int64)

	var convActs []CRMActivity
	_ = db.Where("type = ?", "system_lead_converted").Find(&convActs).Error
	convMap := make(map[uint]time.Time)
	for _, ca := range convActs {
		convMap[ca.AccountID] = ca.At
	}
	for _, a := range accts {
		stageCounts[a.Stage]++
		if a.Stage == CRMStageLead {
			totalLeadsEver++
		}
		if caAt, ok := convMap[a.ID]; ok {
			totalLeadsEver++
			convertedLeads++
			leadConvertDays = append(leadConvertDays, math.Max(0, caAt.Sub(a.CreatedAt).Hours()/24.0))
		}
		if a.Stage == CRMStageLost {
			lr := choose(a.LostReasonCategory, choose(a.LostReason, "unspecified"))
			lossReasons[lr]++
		}
		if a.OwnerUserID != nil && *a.OwnerUserID > 0 {
			ownerCounts[*a.OwnerUserID]++
		}
	}
	var leadToSignupRate float64
	if totalLeadsEver > 0 {
		leadToSignupRate = round2(float64(convertedLeads) / float64(totalLeadsEver) * 100.0)
	}

	var tasksTotal, tasksDone, tasksOverdue int64
	_ = db.Model(&CRMTask{}).Count(&tasksTotal).Error
	_ = db.Model(&CRMTask{}).Where("status = ?", "done").Count(&tasksDone).Error
	_ = db.Model(&CRMTask{}).Where("status = ? AND due_at IS NOT NULL AND due_at < ?", "open", nowUTC).Count(&tasksOverdue).Error
	var taskCompPct, taskOverduePct float64
	if tasksTotal > 0 {
		taskCompPct = round2(float64(tasksDone) / float64(tasksTotal) * 100.0)
		taskOverduePct = round2(float64(tasksOverdue) / float64(tasksTotal) * 100.0)
	}

	// Monthly logo retention cohorts by signup month
	type retCohort struct {
		Month    string
		Signups  int
		Retained int
	}
	var subs []Subscription
	_ = db.Find(&subs).Error
	subByTenant := make(map[uint]Subscription)
	for _, s := range subs {
		subByTenant[s.TenantID] = s
	}
	retMap := make(map[string]*retCohort)
	for _, t := range tenants {
		mk := t.CreatedAt.In(loc).Format("2006-01")
		rc, ok := retMap[mk]
		if !ok {
			rc = &retCohort{Month: mk}
			retMap[mk] = rc
		}
		rc.Signups++
		s := subByTenant[t.ID]
		if s.Status == SubStatusActive || s.Status == SubStatusTrialing || s.Status == "" {
			rc.Retained++
		}
	}
	retention := make([]fiber.Map, 0, len(retMap))
	for _, rc := range retMap {
		pct := 0.0
		if rc.Signups > 0 {
			pct = round2(float64(rc.Retained) / float64(rc.Signups) * 100.0)
		}
		retention = append(retention, fiber.Map{
			"cohort_month":  rc.Month,
			"signups":       rc.Signups,
			"retained":      rc.Retained,
			"retention_pct": pct,
		})
	}
	sort.Slice(retention, func(i, j int) bool {
		return fmt.Sprint(retention[i]["cohort_month"]) > fmt.Sprint(retention[j]["cohort_month"])
	})

	if strings.EqualFold(c.Query("format"), "csv") {
		var buf strings.Builder
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"WeekStart", "SignedUp", "SetupComplete", "FirstBooking", "Paid", "MedianDaysToSetup", "MedianDaysToPaid"})
		for _, cg := range cohorts {
			_ = w.Write([]string{
				fmt.Sprint(cg["week_start"]),
				fmt.Sprint(cg["signed_up"]),
				fmt.Sprint(cg["setup_complete"]),
				fmt.Sprint(cg["first_booking"]),
				fmt.Sprint(cg["paid"]),
				fmt.Sprint(cg["median_days_to_setup"]),
				fmt.Sprint(cg["median_days_to_paid"]),
			})
		}
		w.Flush()
		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", `attachment; filename="booka-signup-cohorts.csv"`)
		return c.SendString(buf.String())
	}

	return c.JSON(fiber.Map{
		"from":                        fromStr,
		"to":                          toStr,
		"signups_today":               signupsToday,
		"signups_7d":                  signups7d,
		"signups_30d":                 signups30d,
		"signups_period":              signupsPeriod,
		"signups_prev_period":         signupsPrev,
		"by_source":                   bySource,
		"by_campaign":                 byCampaign,
		"by_ref":                      byRef,
		"by_clinic_type":              byClinicType,
		"by_county":                   byCounty,
		"onboarding_step_dropoff":     stepDropOff,
		"stalled_signups":             stalled,
		"weekly_cohorts":              cohorts,
		"median_time_to_first_booking_h": medianFloat64(timeToFirstBookingHours),
		"crm_metrics": fiber.Map{
			"lead_to_signup_rate_pct": leadToSignupRate,
			"lead_to_signup_med_days": medianFloat64(leadConvertDays),
			"stage_counts":            stageCounts,
			"loss_reasons":            lossReasons,
			"task_completion_pct":     taskCompPct,
			"task_overdue_pct":        taskOverduePct,
			"tasks_total":             tasksTotal,
			"tasks_overdue":           tasksOverdue,
			"accounts_per_owner":      ownerCounts,
			"monthly_logo_retention":  retention,
		},
	})
}
