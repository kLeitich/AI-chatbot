package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Job interval constants (used by Health view & Needs-Attention alerts when >2x overdue).
var jobExpectedIntervals = map[string]time.Duration{
	"daily_billing_job":      24 * time.Hour,
	"daraja_renewals":        2 * time.Hour,
	"pending_expiry":         30 * time.Minute,
	"notification_worker":    15 * time.Minute,
	"whatsapp_template_sync": 30 * time.Minute,
	"calendar_conflict_scan": 24 * time.Hour,
	"metrics_rollup":         24 * time.Hour,
}

var telemetryNowFunc = func() time.Time {
	return time.Now().UTC()
}

func nairobiDateStr(t time.Time) string {
	return t.In(getAppLocation()).Format("2006-01-02")
}

func dimsHashForMap(dims map[string]string) (string, string) {
	if len(dims) == 0 {
		sum := sha256.Sum256([]byte("{}"))
		return "{}", hex.EncodeToString(sum[:16])
	}
	keys := make([]string, 0, len(dims))
	for k := range dims {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := make(map[string]string, len(dims))
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		ordered[k] = dims[k]
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		vb, _ := json.Marshal(dims[k])
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	raw := b.String()
	sum := sha256.Sum256([]byte(raw))
	return raw, hex.EncodeToString(sum[:16])
}

func scopeKeyForTenant(tenantID *uint) string {
	if tenantID == nil || *tenantID == 0 {
		return "platform"
	}
	return fmt.Sprintf("t:%d", *tenantID)
}

// UpsertMetricDailyTx writes an exact daily counter value idempotently (unique on date, tenant_scope, key, dims_hash).
func UpsertMetricDailyTx(tx *gorm.DB, date string, tenantID *uint, key string, dims map[string]string, value float64) error {
	if tx == nil {
		return nil
	}
	dimsJSON, dimsHash := dimsHashForMap(dims)
	scope := scopeKeyForTenant(tenantID)
	var tidPtr *uint
	if tenantID != nil && *tenantID > 0 {
		cp := *tenantID
		tidPtr = &cp
	}
	now := telemetryNowFunc()
	rec := MetricDaily{
		Date:        date,
		TenantID:    tidPtr,
		TenantScope: scope,
		Key:         key,
		DimsJSON:    dimsJSON,
		DimsHash:    dimsHash,
		Value:       value,
		UpdatedAt:   now,
	}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "date"},
			{Name: "tenant_scope"},
			{Name: "key"},
			{Name: "dims_hash"},
		},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"value":      value,
			"dims_json":  dimsJSON,
			"updated_at": now,
		}),
	}).Create(&rec).Error
}

// IncrementMetricDaily atomically increments a daily counter (used for live aggregate event counts like funnel/emergencies).
func IncrementMetricDaily(date string, tenantID *uint, key string, dims map[string]string, delta float64) {
	if db == nil {
		return
	}
	if date == "" {
		date = nairobiDateStr(telemetryNowFunc())
	}
	dimsJSON, dimsHash := dimsHashForMap(dims)
	scope := scopeKeyForTenant(tenantID)
	var tidPtr *uint
	if tenantID != nil && *tenantID > 0 {
		cp := *tenantID
		tidPtr = &cp
	}
	now := telemetryNowFunc()
	rec := MetricDaily{
		Date:        date,
		TenantID:    tidPtr,
		TenantScope: scope,
		Key:         key,
		DimsJSON:    dimsJSON,
		DimsHash:    dimsHash,
		Value:       delta,
		UpdatedAt:   now,
	}
	_ = db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "date"},
			{Name: "tenant_scope"},
			{Name: "key"},
			{Name: "dims_hash"},
		},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"value":      gorm.Expr("metric_dailies.value + ?", delta),
			"updated_at": now,
		}),
	}).Create(&rec).Error
}

// ============================================================
// In-Memory Telemetry Buffers (Request patterns & LLM usage)
// ============================================================

type reqAccumulator struct {
	count     int64
	errors5xx int64
	latencies []float64
}

type llmAccumulator struct {
	calls        int64
	inputTokens  int64
	outputTokens int64
	errors       int64
	timeouts     int64
	latencies    []float64
}

type req15MinSample struct {
	at    time.Time
	is5xx bool
}

var (
	telemetryMu      sync.Mutex
	reqBuffers       = make(map[string]*reqAccumulator) // key: date|route_group
	llmBuffers       = make(map[string]*llmAccumulator) // key: date|tenant_id
	recent15MinReqs  []req15MinSample
)

func classifyRouteGroup(pattern string) string {
	p := strings.TrimSpace(pattern)
	if p == "" {
		return "unmatched"
	}
	switch {
	case strings.HasPrefix(p, "/health") || strings.HasPrefix(p, "/internal/metrics"):
		return "health"
	case strings.HasPrefix(p, "/platform"):
		return "platform"
	case strings.HasPrefix(p, "/webhooks"):
		return "webhooks"
	case strings.HasPrefix(p, "/auth") || p == "/login":
		return "auth"
	case strings.Contains(p, "/billing"):
		return "billing"
	case strings.HasSuffix(p, "/chat") || strings.Contains(p, "/chat/"):
		return "chat"
	case strings.Contains(p, "/admin"):
		return "tenant_admin"
	case strings.HasPrefix(p, "/t/:tenant"):
		return "public_booking"
	default:
		return "other"
	}
}

func percentileFloat64(vals []float64, pct float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	idx := int(math.Ceil((pct/100.0)*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return math.Round(cp[idx]*100) / 100
}

// RequestTelemetryMiddleware instruments HTTP requests grouped strictly by Fiber route pattern (never raw URL or query string).
func RequestTelemetryMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()

		status := c.Response().StatusCode()
		if err != nil {
			var fe *fiber.Error
			if strings.Contains(err.Error(), "") {
				if e, ok := err.(*fiber.Error); ok {
					fe = e
				}
			}
			if fe != nil {
				status = fe.Code
			} else if status < 400 {
				status = fiber.StatusInternalServerError
			}
		}

		// Record pattern only — NEVER raw URL, params, or query string.
		pattern := ""
		if r := c.Route(); r != nil {
			pattern = r.Path
		}
		if status == fiber.StatusNotFound && (pattern == "" || pattern == "/") {
			pattern = ""
		}
		routeGroup := classifyRouteGroup(pattern)
		durMs := float64(time.Since(start).Microseconds()) / 1000.0
		now := telemetryNowFunc()
		dayStr := nairobiDateStr(now)
		is5xx := status >= 500

		telemetryMu.Lock()
		key := dayStr + "|" + routeGroup
		acc, ok := reqBuffers[key]
		if !ok {
			acc = &reqAccumulator{}
			reqBuffers[key] = acc
		}
		acc.count++
		if is5xx {
			acc.errors5xx++
		}
		if len(acc.latencies) < 4096 {
			acc.latencies = append(acc.latencies, durMs)
		}

		// Maintain rolling 15-minute sample window for live alert evaluation
		recent15MinReqs = append(recent15MinReqs, req15MinSample{at: now, is5xx: is5xx})
		cutoff := now.Add(-15 * time.Minute)
		trimIdx := 0
		for trimIdx < len(recent15MinReqs) && recent15MinReqs[trimIdx].at.Before(cutoff) {
			trimIdx++
		}
		if trimIdx > 0 {
			recent15MinReqs = append([]req15MinSample(nil), recent15MinReqs[trimIdx:]...)
		}
		telemetryMu.Unlock()

		return err
	}
}

// GetRecent15Min5xxStats returns total requests and 5xx count in the last 15 minutes.
func GetRecent15Min5xxStats(now time.Time) (total int64, errs5xx int64, pct float64) {
	cutoff := now.Add(-15 * time.Minute)
	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	for _, s := range recent15MinReqs {
		if !s.at.Before(cutoff) {
			total++
			if s.is5xx {
				errs5xx++
			}
		}
	}
	if total > 0 {
		pct = math.Round((float64(errs5xx)/float64(total)*100)*100) / 100
	}
	return total, errs5xx, pct
}

// RecordLLMUsage records anonymized Groq token usage and timing for a tenant (never storing prompts/responses).
func RecordLLMUsage(tenantID uint, durationMs int64, inputTokens, outputTokens int, callErr error, timedOut bool) {
	if tenantID == 0 {
		return
	}
	now := telemetryNowFunc()
	dayStr := nairobiDateStr(now)

	telemetryMu.Lock()
	key := fmt.Sprintf("%s|%d", dayStr, tenantID)
	acc, ok := llmBuffers[key]
	if !ok {
		acc = &llmAccumulator{}
		llmBuffers[key] = acc
	}
	acc.calls++
	if inputTokens > 0 {
		acc.inputTokens += int64(inputTokens)
	}
	if outputTokens > 0 {
		acc.outputTokens += int64(outputTokens)
	}
	if callErr != nil {
		acc.errors++
	}
	if timedOut {
		acc.timeouts++
	}
	if len(acc.latencies) < 4096 {
		acc.latencies = append(acc.latencies, float64(durationMs))
	}
	telemetryMu.Unlock()
}

// FlushTelemetryBuffers flushes accumulated HTTP route-group stats and LLM usage to SQLite/Postgres safely.
func FlushTelemetryBuffers() {
	if db == nil {
		return
	}
	telemetryMu.Lock()
	reqSnap := reqBuffers
	reqBuffers = make(map[string]*reqAccumulator)
	llmSnap := llmBuffers
	llmBuffers = make(map[string]*llmAccumulator)
	telemetryMu.Unlock()

	now := telemetryNowFunc()

	for key, acc := range reqSnap {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		dayStr, routeGroup := parts[0], parts[1]
		p50 := percentileFloat64(acc.latencies, 50)
		p95 := percentileFloat64(acc.latencies, 95)

		var existing RequestStatDaily
		err := db.Where("date = ? AND route_group = ?", dayStr, routeGroup).First(&existing).Error
		if err != nil {
			rec := RequestStatDaily{
				Date:       dayStr,
				RouteGroup: routeGroup,
				Count:      acc.count,
				Errors5xx:  acc.errors5xx,
				P50Ms:      p50,
				P95Ms:      p95,
				UpdatedAt:  now,
			}
			_ = db.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "date"}, {Name: "route_group"}},
				DoUpdates: clause.Assignments(map[string]interface{}{
					"count":      gorm.Expr("request_stat_dailies.count + ?", acc.count),
					"errors5xx":  gorm.Expr("request_stat_dailies.errors5xx + ?", acc.errors5xx),
					"p50_ms":     p50,
					"p95_ms":     p95,
					"updated_at": now,
				}),
			}).Create(&rec).Error
		} else {
			// Smooth weighted update preserving higher percentile bounds when streaming batches flush
			newP50 := p50
			if existing.P50Ms > 0 && p50 > 0 {
				total := existing.Count + acc.count
				if total > 0 {
					newP50 = math.Round(((existing.P50Ms*float64(existing.Count)+p50*float64(acc.count))/float64(total))*100) / 100
				}
			} else if p50 == 0 {
				newP50 = existing.P50Ms
			}
			newP95 := math.Max(existing.P95Ms, p95)
			_ = db.Model(&RequestStatDaily{}).Where("id = ?", existing.ID).Updates(map[string]interface{}{
				"count":      gorm.Expr("count + ?", acc.count),
				"errors5xx":  gorm.Expr("errors5xx + ?", acc.errors5xx),
				"p50_ms":     newP50,
				"p95_ms":     newP95,
				"updated_at": now,
			}).Error
		}
	}

	for key, acc := range llmSnap {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		dayStr := parts[0]
		var tid uint
		_, _ = fmt.Sscanf(parts[1], "%d", &tid)
		if tid == 0 {
			continue
		}
		p95 := percentileFloat64(acc.latencies, 95)

		var existing LLMUsageDaily
		err := db.Where("date = ? AND tenant_id = ?", dayStr, tid).First(&existing).Error
		if err != nil {
			rec := LLMUsageDaily{
				Date:         dayStr,
				TenantID:     tid,
				Calls:        acc.calls,
				InputTokens:  acc.inputTokens,
				OutputTokens: acc.outputTokens,
				Errors:       acc.errors,
				Timeouts:     acc.timeouts,
				P95Ms:        p95,
				UpdatedAt:    now,
			}
			_ = db.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "date"}, {Name: "tenant_id"}},
				DoUpdates: clause.Assignments(map[string]interface{}{
					"calls":         gorm.Expr("llm_usage_dailies.calls + ?", acc.calls),
					"input_tokens":  gorm.Expr("llm_usage_dailies.input_tokens + ?", acc.inputTokens),
					"output_tokens": gorm.Expr("llm_usage_dailies.output_tokens + ?", acc.outputTokens),
					"errors":        gorm.Expr("llm_usage_dailies.errors + ?", acc.errors),
					"timeouts":      gorm.Expr("llm_usage_dailies.timeouts + ?", acc.timeouts),
					"p95_ms":        p95,
					"updated_at":    now,
				}),
			}).Create(&rec).Error
		} else {
			newP95 := math.Max(existing.P95Ms, p95)
			_ = db.Model(&LLMUsageDaily{}).Where("id = ?", existing.ID).Updates(map[string]interface{}{
				"calls":         gorm.Expr("calls + ?", acc.calls),
				"input_tokens":  gorm.Expr("input_tokens + ?", acc.inputTokens),
				"output_tokens": gorm.Expr("output_tokens + ?", acc.outputTokens),
				"errors":        gorm.Expr("errors + ?", acc.errors),
				"timeouts":      gorm.Expr("timeouts + ?", acc.timeouts),
				"p95_ms":        newP95,
				"updated_at":    now,
			}).Error
		}
	}
}

func startTelemetryFlushWorker() {
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			FlushTelemetryBuffers()
		}
	}()
}

// EstimateLLMCostKES estimates Kenyan Shilling LLM cost from token counts using configured prices & FX rate.
func EstimateLLMCostKES(inputTokens, outputTokens int64) float64 {
	inUSD := (float64(inputTokens) / 1_000_000.0) * getLLMPriceInputPerM()
	outUSD := (float64(outputTokens) / 1_000_000.0) * getLLMPriceOutputPerM()
	return math.Round(((inUSD+outUSD)*getUSDKESRate())*100) / 100
}

// ============================================================
// JobRun, WebhookStatDaily & GoogleTokenFailure Helpers
// ============================================================

// RecordJobRun writes an execution trace into JobRun.
func RecordJobRun(name string, startedAt, finishedAt time.Time, status, errorCode string, items int) {
	if db == nil || strings.TrimSpace(name) == "" {
		return
	}
	if status == "" {
		status = "ok"
	}
	if len(errorCode) > 120 {
		errorCode = errorCode[:120]
	}
	fin := finishedAt.UTC()
	_ = db.Create(&JobRun{
		Name:       name,
		StartedAt:  startedAt.UTC(),
		FinishedAt: &fin,
		Status:     status,
		ErrorCode:  errorCode,
		Items:      items,
	}).Error
}

// RecordWebhookStat persists daily inbound webhook delivery & signature failure counters.
func RecordWebhookStat(provider string, tenantID *uint, ok bool, sigFail bool) {
	if db == nil || strings.TrimSpace(provider) == "" {
		return
	}
	now := telemetryNowFunc()
	dayStr := nairobiDateStr(now)
	scope := scopeKeyForTenant(tenantID)
	var tidPtr *uint
	if tenantID != nil && *tenantID > 0 {
		cp := *tenantID
		tidPtr = &cp
	}
	var succ, fail, sig int64
	if ok {
		succ = 1
	} else {
		fail = 1
	}
	if sigFail {
		sig = 1
	}

	rec := WebhookStatDaily{
		Date:              dayStr,
		Provider:          strings.ToLower(strings.TrimSpace(provider)),
		TenantID:          tidPtr,
		TenantScope:       scope,
		SuccessCount:      succ,
		FailureCount:      fail,
		SignatureFailures: sig,
		UpdatedAt:         now,
	}
	_ = db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "date"}, {Name: "provider"}, {Name: "tenant_scope"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"success_count":      gorm.Expr("webhook_stat_dailies.success_count + ?", succ),
			"failure_count":      gorm.Expr("webhook_stat_dailies.failure_count + ?", fail),
			"signature_failures": gorm.Expr("webhook_stat_dailies.signature_failures + ?", sig),
			"updated_at":         now,
		}),
	}).Create(&rec).Error
}

func classifyGoogleOAuthErrorCode(rawErr string) string {
	low := strings.ToLower(rawErr)
	switch {
	case strings.Contains(low, "invalid_grant"):
		return "invalid_grant"
	case strings.Contains(low, "unauthorized_client"):
		return "unauthorized_client"
	case strings.Contains(low, "invalid_client"):
		return "invalid_client"
	case strings.Contains(low, "401") || strings.Contains(low, "403"):
		return "auth_rejected"
	case strings.Contains(low, "timeout"):
		return "timeout"
	default:
		return "token_refresh_error"
	}
}

// RecordGoogleTokenFailure logs an OAuth token refresh failure (without credentials) and marks the tenant error timestamp.
func RecordGoogleTokenFailure(tenantID uint, doctorID *uint, userID *uint, errMsg string) {
	if db == nil || tenantID == 0 {
		return
	}
	now := telemetryNowFunc()
	code := classifyGoogleOAuthErrorCode(errMsg)
	_ = db.Create(&GoogleTokenFailure{
		TenantID:   tenantID,
		DoctorID:   doctorID,
		UserID:     userID,
		ErrorCode:  code,
		OccurredAt: now,
	}).Error
	_ = db.Model(&Tenant{}).Where("id = ?", tenantID).Update("google_last_token_error_at", &now).Error
}

// ============================================================
// Metrics Daily Rollup Job (00:30 Africa/Nairobi) & 90-Day Backfill
// ============================================================

// BackfillMetricsDaily90Days idempotently fills MetricDaily for the last `days` days (up to today) from existing tables.
func BackfillMetricsDaily90Days(nowUTC time.Time, days int) (int, error) {
	if db == nil {
		return 0, nil
	}
	if days <= 0 {
		days = 90
	}
	loc := getAppLocation()
	todayLocal := nowUTC.In(loc)
	startLocal := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
	startUTC := startLocal.UTC()

	type tenantDayCount struct {
		count     float64
		confirmed float64
		cancelled float64
		noShow    float64
		bySource  map[string]float64
	}
	apptsByDateTenant := make(map[string]map[uint]*tenantDayCount)
	activeClinicsByDate := make(map[string]map[uint]bool)

	markActive := func(d string, tid uint) {
		if tid == 0 || d == "" {
			return
		}
		if _, ok := activeClinicsByDate[d]; !ok {
			activeClinicsByDate[d] = make(map[uint]bool)
		}
		activeClinicsByDate[d][tid] = true
	}

	var appts []struct {
		TenantID  uint
		Status    string
		Source    *string
		CreatedAt time.Time
	}
	if err := db.Model(&Appointment{}).
		Select("tenant_id, status, source, created_at").
		Where("created_at >= ?", startUTC).
		Find(&appts).Error; err == nil {
		for _, a := range appts {
			d := nairobiDateStr(a.CreatedAt)
			if _, ok := apptsByDateTenant[d]; !ok {
				apptsByDateTenant[d] = make(map[uint]*tenantDayCount)
			}
			tc, ok := apptsByDateTenant[d][a.TenantID]
			if !ok {
				tc = &tenantDayCount{bySource: make(map[string]float64)}
				apptsByDateTenant[d][a.TenantID] = tc
			}
			tc.count++
			switch a.Status {
			case StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCompleted:
				tc.confirmed++
			case StatusCancelled:
				tc.cancelled++
			case StatusNoShow:
				tc.noShow++
			}
			src := "unknown"
			if a.Source != nil && strings.TrimSpace(*a.Source) != "" {
				src = strings.ToLower(strings.TrimSpace(*a.Source))
			}
			tc.bySource[src]++
			markActive(d, a.TenantID)
		}
	}

	// Revenue payments
	revByDateTenant := make(map[string]map[uint]float64)
	var payments []struct {
		TenantID  uint
		AmountKES int
		CreatedAt time.Time
	}
	if err := db.Model(&Payment{}).
		Select("tenant_id, amount_kes, created_at").
		Where("status = ? AND created_at >= ?", PaymentStatusSucceeded, startUTC).
		Find(&payments).Error; err == nil {
		for _, p := range payments {
			d := nairobiDateStr(p.CreatedAt)
			if _, ok := revByDateTenant[d]; !ok {
				revByDateTenant[d] = make(map[uint]float64)
			}
			revByDateTenant[d][p.TenantID] += float64(p.AmountKES)
		}
	}

	// Credit ledger sums
	type ledgerDaySums struct {
		spent     float64
		expired   float64
		purchased float64
	}
	creditsByDateTenant := make(map[string]map[uint]*ledgerDaySums)
	var ledgers []struct {
		TenantID  uint
		EntryType string
		Qty       int
		CreatedAt time.Time
	}
	if err := db.Model(&CreditLedger{}).
		Select("tenant_id, entry_type, qty, created_at").
		Where("created_at >= ?", startUTC).
		Find(&ledgers).Error; err == nil {
		for _, l := range ledgers {
			d := nairobiDateStr(l.CreatedAt)
			if _, ok := creditsByDateTenant[d]; !ok {
				creditsByDateTenant[d] = make(map[uint]*ledgerDaySums)
			}
			cs, ok := creditsByDateTenant[d][l.TenantID]
			if !ok {
				cs = &ledgerDaySums{}
				creditsByDateTenant[d][l.TenantID] = cs
			}
			switch l.EntryType {
			case LedgerTypeSpend:
				cs.spent += math.Abs(float64(l.Qty))
			case LedgerTypeExpire:
				cs.expired += math.Abs(float64(l.Qty))
			case LedgerTypeGrant:
				if l.Qty > 0 {
					cs.purchased += float64(l.Qty)
				}
			}
		}
	}

	// Signups & logins
	signupsByDate := make(map[string]map[string]float64)
	var tenants []Tenant
	if err := db.Select("id, created_at, signup_source, last_login_at").Find(&tenants).Error; err == nil {
		for _, t := range tenants {
			if !t.CreatedAt.Before(startUTC) {
				d := nairobiDateStr(t.CreatedAt)
				src := strings.TrimSpace(t.SignupSource)
				if src == "" {
					src = "direct"
				}
				if _, ok := signupsByDate[d]; !ok {
					signupsByDate[d] = make(map[string]float64)
				}
				signupsByDate[d][src]++
			}
			if t.LastLoginAt != nil && !t.LastLoginAt.Before(startUTC) {
				markActive(nairobiDateStr(*t.LastLoginAt), t.ID)
			}
		}
	}

	written := 0
	err := db.Transaction(func(tx *gorm.DB) error {
		for d, perTenant := range apptsByDateTenant {
			var platTotal, platConf, platCancel, platNoShow float64
			platSources := make(map[string]float64)
			for tid, tc := range perTenant {
				tidCopy := tid
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "bookings_created", nil, tc.count)
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "bookings_confirmed", nil, tc.confirmed)
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "bookings_cancelled", nil, tc.cancelled)
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "bookings_no_show", nil, tc.noShow)
				platTotal += tc.count
				platConf += tc.confirmed
				platCancel += tc.cancelled
				platNoShow += tc.noShow
				for src, cnt := range tc.bySource {
					_ = UpsertMetricDailyTx(tx, d, &tidCopy, "bookings_by_source", map[string]string{"source": src}, cnt)
					platSources[src] += cnt
				}
				written += 4
			}
			_ = UpsertMetricDailyTx(tx, d, nil, "bookings_created", nil, platTotal)
			_ = UpsertMetricDailyTx(tx, d, nil, "bookings_confirmed", nil, platConf)
			_ = UpsertMetricDailyTx(tx, d, nil, "bookings_cancelled", nil, platCancel)
			_ = UpsertMetricDailyTx(tx, d, nil, "bookings_no_show", nil, platNoShow)
			for src, cnt := range platSources {
				_ = UpsertMetricDailyTx(tx, d, nil, "bookings_by_source", map[string]string{"source": src}, cnt)
			}
			written += 4
		}

		for d, perTenant := range revByDateTenant {
			var platRev float64
			for tid, amt := range perTenant {
				tidCopy := tid
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "revenue_cash_kes", nil, amt)
				platRev += amt
				written++
			}
			_ = UpsertMetricDailyTx(tx, d, nil, "revenue_cash_kes", nil, platRev)
			written++
		}

		for d, perTenant := range creditsByDateTenant {
			var pSpent, pExp, pPurch float64
			for tid, cs := range perTenant {
				tidCopy := tid
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "credits_spent", nil, cs.spent)
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "credits_expired", nil, cs.expired)
				_ = UpsertMetricDailyTx(tx, d, &tidCopy, "credits_granted", nil, cs.purchased)
				pSpent += cs.spent
				pExp += cs.expired
				pPurch += cs.purchased
				written += 3
			}
			_ = UpsertMetricDailyTx(tx, d, nil, "credits_spent", nil, pSpent)
			_ = UpsertMetricDailyTx(tx, d, nil, "credits_expired", nil, pExp)
			_ = UpsertMetricDailyTx(tx, d, nil, "credits_granted", nil, pPurch)
			written += 3
		}

		for d, activeMap := range activeClinicsByDate {
			_ = UpsertMetricDailyTx(tx, d, nil, "active_clinics_daily", nil, float64(len(activeMap)))
			written++
		}

		for d, bySrc := range signupsByDate {
			var total float64
			for src, cnt := range bySrc {
				_ = UpsertMetricDailyTx(tx, d, nil, "signups_by_source", map[string]string{"source": src}, cnt)
				total += cnt
				written++
			}
			_ = UpsertMetricDailyTx(tx, d, nil, "signups_total", nil, total)
			written++
		}
		return nil
	})
	return written, err
}

// RunMetricsRollupJob executes the daily telemetry rollup, keeps 13 months retention, and records JobRun.
func RunMetricsRollupJob(nowUTC time.Time) error {
	if db == nil {
		return nil
	}
	started := time.Now().UTC()
	items, err := BackfillMetricsDaily90Days(nowUTC, 2) // roll yesterday + today idempotently

	// Enforce 13-month retention window on daily metric/stat tables
	cutoffDate := nowUTC.In(getAppLocation()).AddDate(0, -13, 0).Format("2006-01-02")
	_ = db.Where("date < ?", cutoffDate).Delete(&MetricDaily{}).Error
	_ = db.Where("date < ?", cutoffDate).Delete(&LLMUsageDaily{}).Error
	_ = db.Where("date < ?", cutoffDate).Delete(&RequestStatDaily{}).Error
	_ = db.Where("date < ?", cutoffDate).Delete(&WebhookStatDaily{}).Error

	FlushTelemetryBuffers()

	if err != nil {
		RecordJobRun("metrics_rollup", started, time.Now().UTC(), "error", "ROLLUP_FAILED", items)
		return err
	}
	RecordJobRun("metrics_rollup", started, time.Now().UTC(), "ok", "", items)
	return nil
}

func acquireDailyRollupLock(dayStr string) bool {
	if db == nil {
		return false
	}
	nowUTC := time.Now().UTC()
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "instance"
	}
	acquired := false
	_ = db.Transaction(func(tx *gorm.DB) error {
		var lock JobLock
		err := tx.Where("name = ?", "metrics_rollup_daily").First(&lock).Error
		if err != nil {
			rec := JobLock{
				Name:        "metrics_rollup_daily",
				LastRunDate: dayStr,
				LockedUntil: nowUTC.Add(5 * time.Minute),
				LockedBy:    hostname,
			}
			if tx.Create(&rec).Error == nil {
				acquired = true
			}
			return nil
		}
		if lock.LastRunDate == dayStr || lock.LockedUntil.After(nowUTC) {
			return nil
		}
		res := tx.Model(&JobLock{}).Where("name = ? AND (last_run_date <> ? OR last_run_date IS NULL) AND locked_until <= ?",
			"metrics_rollup_daily", dayStr, nowUTC).Updates(map[string]interface{}{
			"last_run_date": dayStr,
			"locked_until":  nowUTC.Add(5 * time.Minute),
			"locked_by":     hostname,
		})
		if res.Error == nil && res.RowsAffected == 1 {
			acquired = true
		}
		return nil
	})
	return acquired
}

func startMetricsRollupWorker() {
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			loc := getAppLocation()
			nowLocal := time.Now().In(loc)
			// Schedule window at/after 00:30 Africa/Nairobi each day
			if nowLocal.Hour() > 0 || nowLocal.Minute() >= 30 {
				dayStr := nowLocal.Format("2006-01-02")
				if acquireDailyRollupLock(dayStr) {
					_ = RunMetricsRollupJob(nowLocal.UTC())
				}
			}
		}
	}()
}

// ============================================================
// Prometheus /internal/metrics Handler (Optional METRICS_TOKEN)
// ============================================================

func internalPrometheusMetricsHandler(c *fiber.Ctx) error {
	expected := getMetricsToken()
	if expected == "" {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "not found")
	}
	auth := strings.TrimSpace(c.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "missing bearer token")
	}
	provided := strings.TrimSpace(auth[7:])
	if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "invalid metrics token")
	}

	FlushTelemetryBuffers()
	today := nairobiDateStr(telemetryNowFunc())

	var reqStats []RequestStatDaily
	_ = db.Where("date = ?", today).Find(&reqStats).Error

	var llmStats struct {
		Calls    int64
		Errors   int64
		Timeouts int64
		InTok    int64
		OutTok   int64
	}
	_ = db.Model(&LLMUsageDaily{}).Where("date = ?", today).
		Select("COALESCE(SUM(calls),0) as calls, COALESCE(SUM(errors),0) as errors, COALESCE(SUM(timeouts),0) as timeouts, COALESCE(SUM(input_tokens),0) as in_tok, COALESCE(SUM(output_tokens),0) as out_tok").
		Scan(&llmStats).Error

	var notifQueued int64
	_ = db.Model(&Notification{}).Where("status = ?", NotifStatusQueued).Count(&notifQueued).Error

	var activeTenants int64
	_ = db.Model(&Tenant{}).Count(&activeTenants).Error

	var apptsToday int64
	_ = db.Model(&Appointment{}).Where("date = ?", today).Count(&apptsToday).Error

	var b strings.Builder
	b.WriteString("# HELP booka_http_requests_total Daily HTTP requests by route group.\n")
	b.WriteString("# TYPE booka_http_requests_total counter\n")
	for _, r := range reqStats {
		b.WriteString(fmt.Sprintf("booka_http_requests_total{route_group=%q} %d\n", r.RouteGroup, r.Count))
	}
	b.WriteString("# HELP booka_http_errors_5xx_total Daily HTTP 5xx responses by route group.\n")
	b.WriteString("# TYPE booka_http_errors_5xx_total counter\n")
	for _, r := range reqStats {
		b.WriteString(fmt.Sprintf("booka_http_errors_5xx_total{route_group=%q} %d\n", r.RouteGroup, r.Errors5xx))
	}
	b.WriteString("# HELP booka_llm_calls_total Daily LLM calls.\n# TYPE booka_llm_calls_total counter\n")
	b.WriteString(fmt.Sprintf("booka_llm_calls_total %d\n", llmStats.Calls))
	b.WriteString("# HELP booka_llm_errors_total Daily LLM errors.\n# TYPE booka_llm_errors_total counter\n")
	b.WriteString(fmt.Sprintf("booka_llm_errors_total %d\n", llmStats.Errors))
	b.WriteString("# HELP booka_llm_timeouts_total Daily LLM timeouts.\n# TYPE booka_llm_timeouts_total counter\n")
	b.WriteString(fmt.Sprintf("booka_llm_timeouts_total %d\n", llmStats.Timeouts))
	b.WriteString("# HELP booka_llm_tokens_total Daily LLM tokens.\n# TYPE booka_llm_tokens_total counter\n")
	b.WriteString(fmt.Sprintf("booka_llm_tokens_total{type=\"input\"} %d\n", llmStats.InTok))
	b.WriteString(fmt.Sprintf("booka_llm_tokens_total{type=\"output\"} %d\n", llmStats.OutTok))
	b.WriteString("# HELP booka_notifications_queued Current queued notifications.\n# TYPE booka_notifications_queued gauge\n")
	b.WriteString(fmt.Sprintf("booka_notifications_queued %d\n", notifQueued))
	b.WriteString("# HELP booka_tenants_total Registered clinics.\n# TYPE booka_tenants_total gauge\n")
	b.WriteString(fmt.Sprintf("booka_tenants_total %d\n", activeTenants))
	b.WriteString("# HELP booka_appointments_today Appointments scheduled for today.\n# TYPE booka_appointments_today gauge\n")
	b.WriteString(fmt.Sprintf("booka_appointments_today %d\n", apptsToday))

	c.Set(fiber.HeaderContentType, "text/plain; version=0.0.4; charset=utf-8")
	log.Printf("[METRICS] served /internal/metrics date=%s", today)
	return c.SendString(b.String())
}
