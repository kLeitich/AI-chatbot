package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

type BillingMetricsResponse struct {
	From                 string                         `json:"from"`
	To                   string                         `json:"to"`
	TrialToPaid          TrialConversionMetrics         `json:"trial_to_paid_conversion"`
	LimitHits            LimitHitMetrics                `json:"limit_hits"`
	CreditUsagePerClinic []ClinicCreditUsageMetric      `json:"credit_usage_per_clinic"`
	PaymentFailureRate   PaymentFailureMetrics          `json:"payment_failure_rate"`
	Revenue              RevenueMetrics                 `json:"revenue"`
	NoShowByClinic       []ClinicNoShowComparisonMetric `json:"no_show_by_clinic"`
}

type TrialConversionMetrics struct {
	TrialsStarted int     `json:"trials_started"`
	Converted     int     `json:"converted"`
	RatePercent   float64 `json:"rate_percent"`
}

type LimitHitMetrics struct {
	NoCredits          int     `json:"no_credits"`
	GraceUse           int     `json:"grace_use"`
	UpgradeRequired    int     `json:"upgrade_required"`
	TotalHits          int     `json:"total_hits"`
	UpgradedWithin14d  int     `json:"upgraded_within_14d"`
	UpgradeRatePercent float64 `json:"upgrade_rate_percent"`
}

type ClinicCreditUsageMetric struct {
	TenantID uint   `json:"tenant_id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Granted  int    `json:"granted"`
	Spent    int    `json:"spent"`
	Expired  int    `json:"expired"`
}

type PaymentFailureMetrics struct {
	TotalAttempts      int     `json:"total_attempts"`
	Succeeded          int     `json:"succeeded"`
	Failed             int     `json:"failed"`
	FailureRatePercent float64 `json:"failure_rate_percent"`
}

type RevenueMetrics struct {
	MRRKES                int     `json:"mrr_kes"`
	ARRKES                int     `json:"arr_kes"`
	ARPAKES               int     `json:"arpa_kes"`
	ActivePaidClinics     int     `json:"active_paid_clinics"`
	CancelledInPeriod     int     `json:"cancelled_in_period"`
	ChurnRatePercent      float64 `json:"churn_rate_percent"`
	ExtraDoctorRevenueKES int     `json:"extra_doctor_revenue_kes"`
}

type ClinicNoShowComparisonMetric struct {
	TenantID             uint     `json:"tenant_id"`
	Slug                 string   `json:"slug"`
	Name                 string   `json:"name"`
	BaselineNoShowPct    *float64 `json:"baseline_no_show_percent,omitempty"`
	CurrentAppointments  int      `json:"current_appointments"`
	CurrentNoShows       int      `json:"current_no_shows"`
	CurrentNoShowPercent float64  `json:"current_no_show_percent"`
	ChangePercent        *float64 `json:"change_percent,omitempty"`
}

func roundTwoDecimals(v float64) float64 {
	return math.Round(v*100) / 100
}

func parseMetricsDateRange(fromRaw, toRaw string, now time.Time) (time.Time, time.Time) {
	nowUTC := now.UTC()
	from := nowUTC.AddDate(0, 0, -30)
	to := nowUTC

	if clean := strings.TrimSpace(fromRaw); clean != "" {
		if t, err := time.Parse(time.RFC3339, clean); err == nil {
			from = t.UTC()
		} else if t, err := time.Parse("2006-01-02", clean); err == nil {
			from = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
	}
	if clean := strings.TrimSpace(toRaw); clean != "" {
		if t, err := time.Parse(time.RFC3339, clean); err == nil {
			to = t.UTC()
		} else if t, err := time.Parse("2006-01-02", clean); err == nil {
			to = time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), time.UTC)
		}
	}
	if to.Before(from) {
		to = from.Add(24 * time.Hour)
	}
	return from, to
}

func computeBillingMetrics(from, to time.Time) BillingMetricsResponse {
	res := BillingMetricsResponse{
		From: from.Format("2006-01-02"),
		To:   to.Format("2006-01-02"),
	}

	var tenants []Tenant
	_ = db.Order("id ASC").Find(&tenants).Error
	tenantMap := make(map[uint]Tenant, len(tenants))
	for _, t := range tenants {
		tenantMap[t.ID] = t
	}

	// 1. Trial-to-paid conversion
	var subs []Subscription
	_ = db.Find(&subs).Error
	trialsStarted := 0
	for _, s := range subs {
		if s.CreatedAt.UTC().Before(from) || s.CreatedAt.UTC().After(to) {
			if s.TrialStartedAt == nil || s.TrialStartedAt.UTC().Before(from) || s.TrialStartedAt.UTC().After(to) {
				continue
			}
		}
		trialsStarted++
	}
	var convertedCount int64
	_ = db.Model(&BillingMetricEvent{}).
		Where("event_type = ? AND created_at >= ? AND created_at <= ?", "trial_converted", from, to).
		Count(&convertedCount).Error
	// Also count tenants whose subscription turned active on a paid plan during window if metric row wasn't captured manually
	if convertedCount == 0 {
		for _, s := range subs {
			if s.Plan != "" && s.Plan != "free" && s.Status == SubStatusActive && !s.PeriodStart.UTC().Before(from) && !s.PeriodStart.UTC().After(to) {
				convertedCount++
			}
		}
	}
	convRate := 0.0
	if trialsStarted > 0 {
		convRate = roundTwoDecimals(float64(convertedCount) / float64(trialsStarted) * 100.0)
	}
	res.TrialToPaid = TrialConversionMetrics{
		TrialsStarted: trialsStarted,
		Converted:     int(convertedCount),
		RatePercent:   convRate,
	}

	// 2. Limit hits & upgrades within 14 days
	var hitEvents []BillingMetricEvent
	_ = db.Where("event_type = ? AND created_at >= ? AND created_at <= ?", "limit_hit", from, to).
		Order("created_at ASC").Find(&hitEvents).Error

	var upgradeEvents []BillingMetricEvent
	_ = db.Where("event_type IN ? AND created_at >= ? AND created_at <= ?",
		[]string{"trial_converted", "plan_upgrade"}, from, to.AddDate(0, 0, 14)).
		Order("created_at ASC").Find(&upgradeEvents).Error

	firstHitByTenant := make(map[uint]time.Time)
	var noCredits, graceUse, upgradeReq int
	for _, ev := range hitEvents {
		switch ev.Detail {
		case ErrCodeNoCredits, ErrCodeTenantSuspended:
			noCredits++
		case "grace_use":
			graceUse++
		case ErrCodeUpgradeRequired:
			upgradeReq++
		}
		if prev, ok := firstHitByTenant[ev.TenantID]; !ok || ev.CreatedAt.Before(prev) {
			firstHitByTenant[ev.TenantID] = ev.CreatedAt
		}
	}
	upgradedWithin14d := 0
	countedUpgradeTenants := make(map[uint]bool)
	for _, up := range upgradeEvents {
		if countedUpgradeTenants[up.TenantID] {
			continue
		}
		if hitAt, ok := firstHitByTenant[up.TenantID]; ok {
			diff := up.CreatedAt.Sub(hitAt)
			if diff >= 0 && diff <= 14*24*time.Hour {
				upgradedWithin14d++
				countedUpgradeTenants[up.TenantID] = true
			}
		}
	}
	hitTenantCount := len(firstHitByTenant)
	upgradeRate := 0.0
	if hitTenantCount > 0 {
		upgradeRate = roundTwoDecimals(float64(upgradedWithin14d) / float64(hitTenantCount) * 100.0)
	}
	res.LimitHits = LimitHitMetrics{
		NoCredits:          noCredits,
		GraceUse:           graceUse,
		UpgradeRequired:    upgradeReq,
		TotalHits:          len(hitEvents),
		UpgradedWithin14d:  upgradedWithin14d,
		UpgradeRatePercent: upgradeRate,
	}

	// 3. Credit usage per clinic (granted, spent, expired)
	var ledgerRows []CreditLedger
	_ = db.Where("created_at >= ? AND created_at <= ?", from, to).Find(&ledgerRows).Error
	usageByTenant := make(map[uint]*ClinicCreditUsageMetric)
	for _, t := range tenants {
		usageByTenant[t.ID] = &ClinicCreditUsageMetric{
			TenantID: t.ID,
			Slug:     t.Slug,
			Name:     t.Name,
		}
	}
	for _, l := range ledgerRows {
		row, ok := usageByTenant[l.TenantID]
		if !ok {
			row = &ClinicCreditUsageMetric{TenantID: l.TenantID}
			usageByTenant[l.TenantID] = row
		}
		switch l.EntryType {
		case LedgerTypeGrant:
			if l.Qty > 0 {
				row.Granted += l.Qty
			}
		case LedgerTypeSpend:
			if l.Qty < 0 {
				row.Spent += -l.Qty
			} else {
				row.Spent += l.Qty
			}
		case LedgerTypeExpire:
			if l.Qty < 0 {
				row.Expired += -l.Qty
			} else {
				row.Expired += l.Qty
			}
		}
	}
	creditUsage := make([]ClinicCreditUsageMetric, 0, len(usageByTenant))
	for _, t := range tenants {
		if row, ok := usageByTenant[t.ID]; ok {
			creditUsage = append(creditUsage, *row)
		}
	}
	res.CreditUsagePerClinic = creditUsage

	// 4. Payment failure rate & extra doctor revenue
	var payments []Payment
	_ = db.Where("created_at >= ? AND created_at <= ?", from, to).Find(&payments).Error
	var totalAttempts, succeededPay, failedPay, extraDocRev int
	for _, p := range payments {
		switch p.Status {
		case PaymentStatusSucceeded:
			totalAttempts++
			succeededPay++
			if p.Kind == PaymentKindExtraDoctor {
				extraDocRev += p.AmountKES
			} else if p.Kind == PaymentKindPlan && p.ExtraDoctors > 0 {
				var sub Subscription
				if db.Where("tenant_id = ?", p.TenantID).First(&sub).Error == nil {
					eff, _, _ := EffectivePlanSnapshot(db, sub, to)
					if eff.ExtraDoctorKES != nil {
						extraDocRev += p.ExtraDoctors * (*eff.ExtraDoctorKES)
					}
				}
			}
		case PaymentStatusFailed, PaymentStatusExpired, PaymentStatusAmountMismatch:
			totalAttempts++
			failedPay++
		}
	}
	failRate := 0.0
	if totalAttempts > 0 {
		failRate = roundTwoDecimals(float64(failedPay) / float64(totalAttempts) * 100.0)
	}
	res.PaymentFailureRate = PaymentFailureMetrics{
		TotalAttempts:      totalAttempts,
		Succeeded:          succeededPay,
		Failed:             failedPay,
		FailureRatePercent: failRate,
	}

	// 5. MRR, ARR, ARPA, Churn
	var mrrKES, activePaid, cancelledInPeriod int
	nowUTC := billingNow()
	for _, s := range subs {
		plKey := strings.ToLower(strings.TrimSpace(s.Plan))
		if plKey == "" || plKey == "free" {
			continue
		}
		if s.Status == SubStatusCancelled && !s.UpdatedAt.UTC().Before(from) && !s.UpdatedAt.UTC().After(to) {
			cancelledInPeriod++
		}
		if s.Status != SubStatusActive && s.Status != SubStatusPastDue {
			continue
		}
		eff, _, _ := EffectivePlanSnapshot(db, s, nowUTC)
		monthlyEquiv := eff.MonthlyKES
		if strings.EqualFold(s.BillingInterval, BillingIntervalAnnual) && eff.AnnualKES > 0 {
			monthlyEquiv = eff.AnnualKES / 12
		}
		activeDocs := CountActiveDoctorsTx(db, s.TenantID)
		if eff.IncludedDoctors > 0 && activeDocs > eff.IncludedDoctors && eff.ExtraDoctorKES != nil {
			monthlyEquiv += (activeDocs - eff.IncludedDoctors) * (*eff.ExtraDoctorKES)
		}
		mrrKES += monthlyEquiv
		activePaid++
	}
	arrKES := mrrKES * 12
	arpaKES := 0
	if activePaid > 0 {
		arpaKES = mrrKES / activePaid
	}
	churnDenom := activePaid + cancelledInPeriod
	churnRate := 0.0
	if churnDenom > 0 {
		churnRate = roundTwoDecimals(float64(cancelledInPeriod) / float64(churnDenom) * 100.0)
	}
	res.Revenue = RevenueMetrics{
		MRRKES:                mrrKES,
		ARRKES:                arrKES,
		ARPAKES:               arpaKES,
		ActivePaidClinics:     activePaid,
		CancelledInPeriod:     cancelledInPeriod,
		ChurnRatePercent:      churnRate,
		ExtraDoctorRevenueKES: extraDocRev,
	}

	// 6. Per-clinic no-show rate vs baseline
	fromDateStr := from.Format("2006-01-02")
	toDateStr := to.Format("2006-01-02")
	var appts []Appointment
	_ = db.Where("date >= ? AND date <= ?", fromDateStr, toDateStr).Find(&appts).Error
	type counts struct {
		total  int
		noShow int
	}
	apptCounts := make(map[uint]*counts)
	for _, a := range appts {
		cRow, ok := apptCounts[a.TenantID]
		if !ok {
			cRow = &counts{}
			apptCounts[a.TenantID] = cRow
		}
		cRow.total++
		if strings.EqualFold(a.Status, StatusNoShow) {
			cRow.noShow++
		}
	}
	noShows := make([]ClinicNoShowComparisonMetric, 0, len(tenants))
	for _, t := range tenants {
		cRow := apptCounts[t.ID]
		totalA := 0
		noShowA := 0
		if cRow != nil {
			totalA = cRow.total
			noShowA = cRow.noShow
		}
		curPct := 0.0
		if totalA > 0 {
			curPct = roundTwoDecimals(float64(noShowA) / float64(totalA) * 100.0)
		}
		var changePtr *float64
		if t.BaselineNoShowPercent != nil {
			diff := roundTwoDecimals(curPct - *t.BaselineNoShowPercent)
			changePtr = &diff
		}
		noShows = append(noShows, ClinicNoShowComparisonMetric{
			TenantID:             t.ID,
			Slug:                 t.Slug,
			Name:                 t.Name,
			BaselineNoShowPct:    t.BaselineNoShowPercent,
			CurrentAppointments:  totalA,
			CurrentNoShows:       noShowA,
			CurrentNoShowPercent: curPct,
			ChangePercent:        changePtr,
		})
	}
	res.NoShowByClinic = noShows

	return res
}

func formatBillingMetricsCSV(m BillingMetricsResponse) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Section", "TenantSlug", "Metric", "Value"})
	_ = w.Write([]string{"summary", "all", "from", m.From})
	_ = w.Write([]string{"summary", "all", "to", m.To})
	_ = w.Write([]string{"conversion", "all", "trials_started", strconv.Itoa(m.TrialToPaid.TrialsStarted)})
	_ = w.Write([]string{"conversion", "all", "converted", strconv.Itoa(m.TrialToPaid.Converted)})
	_ = w.Write([]string{"conversion", "all", "rate_percent", fmt.Sprintf("%.2f", m.TrialToPaid.RatePercent)})
	_ = w.Write([]string{"limit_hits", "all", "no_credits", strconv.Itoa(m.LimitHits.NoCredits)})
	_ = w.Write([]string{"limit_hits", "all", "grace_use", strconv.Itoa(m.LimitHits.GraceUse)})
	_ = w.Write([]string{"limit_hits", "all", "upgrade_required", strconv.Itoa(m.LimitHits.UpgradeRequired)})
	_ = w.Write([]string{"limit_hits", "all", "upgraded_within_14d", strconv.Itoa(m.LimitHits.UpgradedWithin14d)})
	_ = w.Write([]string{"limit_hits", "all", "upgrade_rate_percent", fmt.Sprintf("%.2f", m.LimitHits.UpgradeRatePercent)})
	_ = w.Write([]string{"payments", "all", "total_attempts", strconv.Itoa(m.PaymentFailureRate.TotalAttempts)})
	_ = w.Write([]string{"payments", "all", "failed", strconv.Itoa(m.PaymentFailureRate.Failed)})
	_ = w.Write([]string{"payments", "all", "failure_rate_percent", fmt.Sprintf("%.2f", m.PaymentFailureRate.FailureRatePercent)})
	_ = w.Write([]string{"revenue", "all", "mrr_kes", strconv.Itoa(m.Revenue.MRRKES)})
	_ = w.Write([]string{"revenue", "all", "arr_kes", strconv.Itoa(m.Revenue.ARRKES)})
	_ = w.Write([]string{"revenue", "all", "arpa_kes", strconv.Itoa(m.Revenue.ARPAKES)})
	_ = w.Write([]string{"revenue", "all", "churn_rate_percent", fmt.Sprintf("%.2f", m.Revenue.ChurnRatePercent)})
	_ = w.Write([]string{"revenue", "all", "extra_doctor_revenue_kes", strconv.Itoa(m.Revenue.ExtraDoctorRevenueKES)})

	for _, cu := range m.CreditUsagePerClinic {
		_ = w.Write([]string{"credit_usage", cu.Slug, "granted", strconv.Itoa(cu.Granted)})
		_ = w.Write([]string{"credit_usage", cu.Slug, "spent", strconv.Itoa(cu.Spent)})
		_ = w.Write([]string{"credit_usage", cu.Slug, "expired", strconv.Itoa(cu.Expired)})
	}
	for _, ns := range m.NoShowByClinic {
		base := ""
		if ns.BaselineNoShowPct != nil {
			base = fmt.Sprintf("%.2f", *ns.BaselineNoShowPct)
		}
		chg := ""
		if ns.ChangePercent != nil {
			chg = fmt.Sprintf("%.2f", *ns.ChangePercent)
		}
		_ = w.Write([]string{"no_show", ns.Slug, "baseline_percent", base})
		_ = w.Write([]string{"no_show", ns.Slug, "current_percent", fmt.Sprintf("%.2f", ns.CurrentNoShowPercent)})
		_ = w.Write([]string{"no_show", ns.Slug, "change_percent", chg})
	}
	w.Flush()
	return buf.Bytes()
}

// GET /platform/billing/metrics?from=&to=[&format=csv]
func getPlatformBillingMetricsHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "read", "platform_billing_metrics", 0, c.IP())

	now := billingNow()
	from, to := parseMetricsDateRange(c.Query("from"), c.Query("to"), now)
	metrics := computeBillingMetrics(from, to)

	if strings.EqualFold(strings.TrimSpace(c.Query("format")), "csv") {
		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"booka-billing-metrics-%s-to-%s.csv\"", metrics.From, metrics.To))
		return c.Send(formatBillingMetricsCSV(metrics))
	}
	return c.JSON(metrics)
}

// GET /platform/billing/metrics/export?from=&to=
func exportPlatformBillingMetricsCSVHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "export", "platform_billing_metrics", 0, c.IP())

	now := billingNow()
	from, to := parseMetricsDateRange(c.Query("from"), c.Query("to"), now)
	metrics := computeBillingMetrics(from, to)
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"booka-billing-metrics-%s-to-%s.csv\"", metrics.From, metrics.To))
	return c.Send(formatBillingMetricsCSV(metrics))
}
