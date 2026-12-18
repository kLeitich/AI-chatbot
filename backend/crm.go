package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const (
	CRMStageLead       = "lead"
	CRMStageSignedUp   = "signed_up"
	CRMStageOnboarding = "onboarding"
	CRMStageTrial      = "trial"
	CRMStageCustomer   = "customer"
	CRMStageAtRisk     = "at_risk"
	CRMStagePastDue    = "past_due"
	CRMStageChurned    = "churned"
	CRMStageLost       = "lost"
)

var crmStageOrder = []string{
	CRMStageLead,
	CRMStageSignedUp,
	CRMStageOnboarding,
	CRMStageTrial,
	CRMStageCustomer,
	CRMStageAtRisk,
	CRMStagePastDue,
	CRMStageChurned,
	CRMStageLost,
}

var crmValidStageSet = map[string]bool{
	CRMStageLead:       true,
	CRMStageSignedUp:   true,
	CRMStageOnboarding: true,
	CRMStageTrial:      true,
	CRMStageCustomer:   true,
	CRMStageAtRisk:     true,
	CRMStagePastDue:    true,
	CRMStageChurned:    true,
	CRMStageLost:       true,
}

var crmValidManualActivityTypes = map[string]bool{
	"call":     true,
	"whatsapp": true,
	"visit":    true,
	"email":    true,
	"demo":     true,
	"other":    true,
}

var crmValidClinicTypes = map[string]bool{
	"general":     true,
	"dental":      true,
	"paediatric":  true,
	"dermatology": true,
	"eye":         true,
	"maternity":   true,
	"other":       true,
}

var attributionTagRegex = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

func sanitizeAttributionTag(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" || !attributionTagRegex.MatchString(clean) {
		return ""
	}
	return clean
}

func resolveAttributionValues(source, medium, campaign, ref string) (string, string, string, string) {
	s := sanitizeAttributionTag(source)
	if s == "" {
		s = "direct"
	}
	return s, sanitizeAttributionTag(medium), sanitizeAttributionTag(campaign), sanitizeAttributionTag(ref)
}

func sanitizeClinicType(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return ""
	}
	if crmValidClinicTypes[clean] {
		return clean
	}
	return "other"
}

// stripCRMControlChars removes unsafe ASCII control characters (and optionally newlines for single-line text).
func stripCRMControlChars(raw string, allowNewlines bool) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == 0x7F {
			continue
		}
		if unicode.IsControl(r) {
			if allowNewlines && (r == '\n' || r == '\t') {
				b.WriteRune(r)
			} else if r == '\r' || r == '\n' || r == '\t' {
				b.WriteRune(' ')
			}
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func normalizeCRMContactPhone(raw string) string {
	trimmed := stripCRMControlChars(raw, false)
	if trimmed == "" {
		return ""
	}
	if norm, err := NormalizeKenyanPhone(trimmed); err == nil {
		return norm
	}
	return trimmed
}

func phoneMatchKey(raw string) string {
	var digits strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if len(d) >= 9 {
		return d[len(d)-9:]
	}
	return d
}

// RecordSystemCRMActivityTx writes an append-only system event onto the tenant's ClientAccount timeline.
func RecordSystemCRMActivityTx(tx *gorm.DB, tenantID uint, activityType, summary string, actorID *uint) {
	if tx == nil || tenantID == 0 || strings.TrimSpace(activityType) == "" {
		return
	}
	var acct ClientAccount
	if err := tx.Where("tenant_id = ?", tenantID).First(&acct).Error; err != nil {
		return
	}
	now := time.Now().UTC()
	cleanSummary := stripCRMControlChars(summary, false)
	if len(cleanSummary) > 500 {
		cleanSummary = cleanSummary[:500]
	}
	_ = tx.Create(&CRMActivity{
		AccountID: acct.ID,
		Type:      activityType,
		IsSystem:  true,
		Summary:   cleanSummary,
		At:        now,
		ActorID:   actorID,
		CreatedAt: now,
	}).Error
	_ = tx.Model(&ClientAccount{}).Where("id = ?", acct.ID).Update("last_activity_at", &now).Error
}

// RecordSystemCRMActivity convenience wrapper using global db.
func RecordSystemCRMActivity(tenantID uint, activityType, summary string, actorID *uint) {
	if db == nil {
		return
	}
	RecordSystemCRMActivityTx(db, tenantID, activityType, summary, actorID)
}

// ProvisionCRMForNewTenant links an existing matching lead (by email or phone) or creates a new ClientAccount.
func ProvisionCRMForNewTenant(tx *gorm.DB, tenant Tenant, contactName, contactEmail, contactPhone string, actorID *uint) (*ClientAccount, error) {
	if tx == nil || tenant.ID == 0 {
		return nil, nil
	}
	now := time.Now().UTC()

	// Check if already provisioned
	var existing ClientAccount
	if err := tx.Where("tenant_id = ?", tenant.ID).First(&existing).Error; err == nil {
		return &existing, nil
	}

	normEmail := strings.ToLower(strings.TrimSpace(contactEmail))
	normPhoneKey := phoneMatchKey(contactPhone)

	// Lead conversion rule: match any CRMContact on an unconverted lead account
	var matchedAcct *ClientAccount
	if normEmail != "" || normPhoneKey != "" {
		var leads []ClientAccount
		if err := tx.Where("tenant_id IS NULL AND stage = ?", CRMStageLead).Find(&leads).Error; err == nil && len(leads) > 0 {
			leadIDs := make([]uint, 0, len(leads))
			leadMap := make(map[uint]*ClientAccount, len(leads))
			for i := range leads {
				leadIDs = append(leadIDs, leads[i].ID)
				leadMap[leads[i].ID] = &leads[i]
			}
			var contacts []CRMContact
			if err := tx.Where("account_id IN ?", leadIDs).Find(&contacts).Error; err == nil {
				for _, ct := range contacts {
					emailMatch := normEmail != "" && strings.ToLower(strings.TrimSpace(ct.Email)) == normEmail
					phoneMatch := normPhoneKey != "" && phoneMatchKey(ct.Phone) == normPhoneKey
					if emailMatch || phoneMatch {
						matchedAcct = leadMap[ct.AccountID]
						break
					}
				}
			}
		}
	}

	if matchedAcct != nil {
		tid := tenant.ID
		src := matchedAcct.Source
		if strings.TrimSpace(src) == "" || src == "direct" {
			if strings.TrimSpace(tenant.SignupSource) != "" {
				src = tenant.SignupSource
			}
		}
		updates := map[string]interface{}{
			"tenant_id":        tid,
			"stage":            CRMStageSignedUp,
			"stage_changed_at": now,
			"last_activity_at": &now,
			"source":           src,
			"updated_at":       now,
		}
		if strings.TrimSpace(matchedAcct.Name) == "" {
			updates["name"] = tenant.Name
		}
		if err := tx.Model(&ClientAccount{}).Where("id = ?", matchedAcct.ID).Updates(updates).Error; err != nil {
			return nil, err
		}
		matchedAcct.TenantID = &tid
		matchedAcct.Stage = CRMStageSignedUp
		matchedAcct.StageChangedAt = now
		_ = tx.Create(&CRMActivity{
			AccountID: matchedAcct.ID,
			Type:      "system_lead_converted",
			IsSystem:  true,
			Summary:   fmt.Sprintf("Lead converted to signed up clinic (%s)", tenant.Slug),
			At:        now,
			ActorID:   actorID,
			CreatedAt: now,
		}).Error
		_ = tx.Create(&CRMActivity{
			AccountID: matchedAcct.ID,
			Type:      "system_signup",
			IsSystem:  true,
			Summary:   fmt.Sprintf("Clinic signed up via %s", choose(tenant.SignupSource, "direct")),
			At:        now,
			ActorID:   actorID,
			CreatedAt: now,
		}).Error
		ensureAutoCRMTaskTx(tx, matchedAcct.ID, matchedAcct.OwnerUserID, "new_signup", "once", "Call new signup within 24 hours", now.Add(24*time.Hour))
		return matchedAcct, nil
	}

	tid := tenant.ID
	acct := ClientAccount{
		TenantID:       &tid,
		Name:           tenant.Name,
		Stage:          CRMStageSignedUp,
		StageChangedAt: now,
		Source:         choose(tenant.SignupSource, "direct"),
		TagsJSON:       "[]",
		LastActivityAt: &now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := tx.Create(&acct).Error; err != nil {
		return nil, err
	}
	if normEmail != "" || normPhoneKey != "" {
		cname := stripCRMControlChars(contactName, false)
		if cname == "" {
			cname = "Clinic Administrator"
		}
		_ = tx.Create(&CRMContact{
			AccountID: acct.ID,
			Name:      cname,
			Role:      "Clinic Administrator",
			Phone:     normalizeCRMContactPhone(contactPhone),
			Email:     normEmail,
			IsPrimary: true,
		}).Error
	}
	_ = tx.Create(&CRMActivity{
		AccountID: acct.ID,
		Type:      "system_signup",
		IsSystem:  true,
		Summary:   fmt.Sprintf("Clinic signed up via %s", choose(tenant.SignupSource, "direct")),
		At:        now,
		ActorID:   actorID,
		CreatedAt: now,
	}).Error
	ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "new_signup", "once", "Call new signup within 24 hours", now.Add(24*time.Hour))
	return &acct, nil
}

func defaultPlatformAssigneeIDTx(tx *gorm.DB, ownerUserID *uint) *uint {
	if ownerUserID != nil && *ownerUserID > 0 {
		return ownerUserID
	}
	var admin User
	if err := tx.Select("id").Where("role = ? AND status = ?", RolePlatformAdmin, "active").Order("id ASC").First(&admin).Error; err == nil {
		id := admin.ID
		return &id
	}
	return nil
}

func ensureAutoCRMTaskTx(tx *gorm.DB, accountID uint, ownerUserID *uint, ruleKey, periodKey, title string, dueAt time.Time) {
	if tx == nil || accountID == 0 || ruleKey == "" {
		return
	}
	dedupe := fmt.Sprintf("acct:%d:rule:%s:period:%s", accountID, ruleKey, periodKey)
	var existing CRMTask
	if err := tx.Where("dedupe_key = ?", dedupe).First(&existing).Error; err == nil {
		return
	}
	assignee := defaultPlatformAssigneeIDTx(tx, ownerUserID)
	dCopy := dueAt.UTC()
	_ = tx.Create(&CRMTask{
		AccountID:  accountID,
		AssigneeID: assignee,
		Title:      stripCRMControlChars(title, false),
		DueAt:      &dCopy,
		Status:     "open",
		CreatedBy:  "auto",
		RuleKey:    ruleKey,
		DedupeKey:  &dedupe,
	}).Error
}

// ============================================================
// Clinic Health Score Engine (6.13)
// ============================================================

type HealthScoreFactor struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Score    float64 `json:"score"`
	MaxScore float64 `json:"max_score"`
	Detail   string  `json:"detail"`
}

type ClinicHealthScore struct {
	Score   int                 `json:"score"`
	Label   string              `json:"label"` // healthy | watch | at-risk
	Factors []HealthScoreFactor `json:"factors"`
}

type clinicHealthInput struct {
	Tenant            Tenant
	Sub               Subscription
	CreditsRemaining  int64
	BookingsLast30    int64
	BookingsPrev30    int64
	HasActiveDoctor   bool
	HasWorkingHours   bool
	HasRecentGoogleErr bool
	Now               time.Time
}

func computeClinicHealthScore(in clinicHealthInput) ClinicHealthScore {
	factors := make([]HealthScoreFactor, 0, 5)
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ageDays := now.Sub(in.Tenant.CreatedAt).Hours() / 24.0

	// 1. Booking Trend (30 pts)
	var trendScore float64
	var trendDetail string
	if in.BookingsPrev30 > 0 {
		ratio := float64(in.BookingsLast30) / float64(in.BookingsPrev30)
		switch {
		case ratio >= 1.0:
			trendScore = 30
			trendDetail = fmt.Sprintf("Growing or steady (%d vs %d prev 30d)", in.BookingsLast30, in.BookingsPrev30)
		case ratio >= 0.7:
			trendScore = 22
			trendDetail = fmt.Sprintf("Slight dip (%d vs %d prev 30d)", in.BookingsLast30, in.BookingsPrev30)
		case ratio >= 0.4:
			trendScore = 14
			trendDetail = fmt.Sprintf("Moderate drop (%d vs %d prev 30d)", in.BookingsLast30, in.BookingsPrev30)
		default:
			trendScore = 5
			trendDetail = fmt.Sprintf("Sharp drop (%d vs %d prev 30d)", in.BookingsLast30, in.BookingsPrev30)
		}
	} else {
		switch {
		case in.BookingsLast30 >= 5:
			trendScore = 30
			trendDetail = fmt.Sprintf("%d bookings in last 30d", in.BookingsLast30)
		case in.BookingsLast30 >= 1:
			trendScore = 24
			trendDetail = fmt.Sprintf("%d early bookings in last 30d", in.BookingsLast30)
		case ageDays < 7:
			trendScore = 18
			trendDetail = "New clinic (< 7 days old)"
		default:
			trendScore = 0
			trendDetail = "0 bookings in last 30d"
		}
	}
	factors = append(factors, HealthScoreFactor{
		Key: "booking_trend", Label: "Booking Trend (30d vs prev 30d)", Score: trendScore, MaxScore: 30, Detail: trendDetail,
	})

	// 2. Credit Runway (20 pts)
	avgDailyBurn := float64(in.BookingsLast30) / 30.0
	var runwayScore float64
	var runwayDetail string
	if in.CreditsRemaining <= 0 {
		runwayScore = 0
		runwayDetail = "0 credits remaining"
	} else if avgDailyBurn > 0 {
		daysLeft := float64(in.CreditsRemaining) / avgDailyBurn
		switch {
		case daysLeft >= 14:
			runwayScore = 20
			runwayDetail = fmt.Sprintf("%d credits (~%.0fd runway)", in.CreditsRemaining, daysLeft)
		case daysLeft >= 7:
			runwayScore = 14
			runwayDetail = fmt.Sprintf("%d credits (~%.0fd runway)", in.CreditsRemaining, daysLeft)
		default:
			runwayScore = 7
			runwayDetail = fmt.Sprintf("%d credits (<7d runway)", in.CreditsRemaining)
		}
	} else {
		if in.CreditsRemaining >= 15 {
			runwayScore = 20
		} else if in.CreditsRemaining >= 5 {
			runwayScore = 14
		} else {
			runwayScore = 8
		}
		runwayDetail = fmt.Sprintf("%d credits remaining", in.CreditsRemaining)
	}
	factors = append(factors, HealthScoreFactor{
		Key: "credit_runway", Label: "Credit Runway", Score: runwayScore, MaxScore: 20, Detail: runwayDetail,
	})

	// 3. Payment Status (20 pts)
	var payScore float64
	var payDetail string
	switch in.Sub.Status {
	case SubStatusActive:
		payScore = 20
		payDetail = fmt.Sprintf("Active %s plan", choose(in.Sub.Plan, "paid"))
	case SubStatusTrialing, "":
		if in.Sub.TrialEndsAt != nil && in.Sub.TrialEndsAt.Sub(now) <= 3*24*time.Hour {
			payScore = 13
			payDetail = "Trial ending within 3 days"
		} else {
			payScore = 18
			payDetail = "In active trial"
		}
	case SubStatusPastDue:
		payScore = 5
		payDetail = "Subscription past due"
	default:
		payScore = 0
		payDetail = fmt.Sprintf("Subscription %s", in.Sub.Status)
	}
	factors = append(factors, HealthScoreFactor{
		Key: "payment_status", Label: "Payment Status", Score: payScore, MaxScore: 20, Detail: payDetail,
	})

	// 4. Setup Completeness (15 pts)
	var setupScore float64
	var setupParts []string
	if in.HasActiveDoctor && in.HasWorkingHours {
		setupScore += 5
	} else {
		setupParts = append(setupParts, "missing doctor/hours")
	}
	if in.Tenant.BookingLinkEnabled {
		setupScore += 5
	} else {
		setupParts = append(setupParts, "booking link disabled")
	}
	if in.Tenant.OnboardingCompleted {
		setupScore += 5
	} else {
		setupParts = append(setupParts, "onboarding incomplete")
	}
	setupDetail := "Complete"
	if len(setupParts) > 0 {
		setupDetail = strings.Join(setupParts, ", ")
	}
	factors = append(factors, HealthScoreFactor{
		Key: "setup_completeness", Label: "Setup Completeness", Score: setupScore, MaxScore: 15, Detail: setupDetail,
	})

	// 5. Integration Health (15 pts)
	var intScore float64
	var intParts []string
	// WhatsApp / Chatwoot (+8)
	if in.Tenant.ChatwootEnabled && strings.TrimSpace(in.Tenant.ChatwootAPIToken) != "" {
		if in.Tenant.ChatwootWebhookSecret != "" || in.Tenant.ChatwootWebhookToken != "" {
			intScore += 8
			intParts = append(intParts, "WhatsApp secured")
		} else {
			intScore += 5
			intParts = append(intParts, "WhatsApp webhook unsecured")
		}
	} else {
		intScore += 3
		intParts = append(intParts, "Web booking only")
	}
	// Google Calendar (+7)
	gcalTokenPresent := strings.TrimSpace(in.Tenant.GoogleCalendarToken) != ""
	if in.Tenant.GoogleCalendarEnabled && gcalTokenPresent && !in.HasRecentGoogleErr {
		intScore += 7
		intParts = append(intParts, "Google Calendar healthy")
	} else if in.Tenant.GoogleEverConnected && (!in.Tenant.GoogleCalendarEnabled || !gcalTokenPresent || in.HasRecentGoogleErr) {
		intScore += 0
		intParts = append(intParts, "Google Calendar disconnected/error")
	} else {
		intScore += 4
		intParts = append(intParts, "Google Calendar not configured")
	}
	factors = append(factors, HealthScoreFactor{
		Key: "integration_health", Label: "Integration Health", Score: intScore, MaxScore: 15, Detail: strings.Join(intParts, "; "),
	})

	total := int(math.Round(trendScore + runwayScore + payScore + setupScore + intScore))
	if total < 0 {
		total = 0
	} else if total > 100 {
		total = 100
	}

	label := "healthy"
	if in.Sub.Status == SubStatusPastDue || in.Sub.Status == SubStatusSuspended || in.Sub.Status == SubStatusCancelled || total < 50 {
		label = "at-risk"
	} else if total < 75 {
		label = "watch"
	}

	return ClinicHealthScore{
		Score:   total,
		Label:   label,
		Factors: factors,
	}
}

// EvaluateCRMStageAndTasksForTenant updates stage (respecting stage_override) and creates deduped follow-up tasks.
func EvaluateCRMStageAndTasksForTenant(tx *gorm.DB, tenantID uint, nowUTC time.Time) {
	if tx == nil || tenantID == 0 {
		return
	}
	var acct ClientAccount
	if err := tx.Where("tenant_id = ?", tenantID).First(&acct).Error; err != nil {
		return
	}
	var tenant Tenant
	if err := tx.First(&tenant, tenantID).Error; err != nil {
		return
	}
	var sub Subscription
	_ = tx.Where("tenant_id = ?", tenantID).First(&sub).Error

	var docCount int64
	_ = tx.Model(&Doctor{}).Where("tenant_id = ? AND active = ? AND TRIM(COALESCE(work_days,'')) <> ''", tenantID, true).Count(&docCount).Error

	// Query credit lots read-only so evaluation never side-effect creates a Subscription row during migrations/backfills.
	var remCredits int64
	_ = tx.Model(&CreditLot{}).Where("tenant_id = ? AND qty_remaining > 0 AND expires_at > ?", tenantID, nowUTC).
		Select("COALESCE(SUM(qty_remaining), 0)").Scan(&remCredits).Error

	since30 := nowUTC.Add(-30 * 24 * time.Hour)
	since60 := nowUTC.Add(-60 * 24 * time.Hour)
	var bLast30, bPrev30 int64
	_ = tx.Model(&Appointment{}).Where("tenant_id = ? AND status IN ? AND created_at >= ?",
		tenantID, []string{StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCompleted}, since30).Count(&bLast30).Error
	_ = tx.Model(&Appointment{}).Where("tenant_id = ? AND status IN ? AND created_at >= ? AND created_at < ?",
		tenantID, []string{StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCompleted}, since60, since30).Count(&bPrev30).Error

	var recentErrCount int64
	_ = tx.Model(&GoogleTokenFailure{}).Where("tenant_id = ? AND occurred_at >= ?", tenantID, nowUTC.Add(-24*time.Hour)).Count(&recentErrCount).Error

	health := computeClinicHealthScore(clinicHealthInput{
		Tenant:             tenant,
		Sub:                sub,
		CreditsRemaining:   remCredits,
		BookingsLast30:     bLast30,
		BookingsPrev30:     bPrev30,
		HasActiveDoctor:    docCount > 0,
		HasWorkingHours:    docCount > 0,
		HasRecentGoogleErr: recentErrCount > 0,
		Now:                nowUTC,
	})

	var paidCount int64
	_ = tx.Model(&Payment{}).Where("tenant_id = ? AND status = ?", tenantID, PaymentStatusSucceeded).Count(&paidCount).Error

	// Derive stage automatically unless manual override is set
	derivedStage := CRMStageSignedUp
	if (sub.Status == SubStatusCancelled || sub.Status == SubStatusSuspended) &&
		sub.PastDueSince != nil && nowUTC.Sub(*sub.PastDueSince) >= 30*24*time.Hour {
		derivedStage = CRMStageChurned
	} else if sub.Status == SubStatusCancelled && nowUTC.Sub(sub.UpdatedAt) >= 30*24*time.Hour {
		derivedStage = CRMStageChurned
	} else if sub.Status == SubStatusPastDue || sub.Status == SubStatusSuspended {
		derivedStage = CRMStagePastDue
	} else if health.Label == "at-risk" && nowUTC.Sub(tenant.CreatedAt) >= 7*24*time.Hour && (paidCount > 0 || tenant.OnboardingCompleted) {
		derivedStage = CRMStageAtRisk
	} else if paidCount > 0 || (sub.Status == SubStatusActive && sub.Plan != "" && sub.Plan != "free") {
		derivedStage = CRMStageCustomer
	} else if tenant.OnboardingCompleted || (docCount > 0 && tenant.BookingLinkEnabled) || sub.TrialStartedAt != nil {
		derivedStage = CRMStageTrial
	} else if tenant.HighestOnboardingStep > 1 || tenant.OnboardingStep > 1 {
		derivedStage = CRMStageOnboarding
	}

	if !acct.StageOverride && acct.Stage != CRMStageLost && acct.Stage != derivedStage {
		oldStage := acct.Stage
		_ = tx.Model(&ClientAccount{}).Where("id = ?", acct.ID).Updates(map[string]interface{}{
			"stage":            derivedStage,
			"stage_changed_at": nowUTC,
			"updated_at":       nowUTC,
		}).Error
		acct.Stage = derivedStage
		_ = tx.Create(&CRMActivity{
			AccountID: acct.ID,
			Type:      "system_stage_change",
			IsSystem:  true,
			Summary:   fmt.Sprintf("Stage auto-updated from %s to %s", oldStage, derivedStage),
			At:        nowUTC,
			CreatedAt: nowUTC,
		}).Error
	}

	// Auto follow-up task evaluation (6.16)
	isoY, isoW := nowUTC.ISOWeek()
	isoWeekKey := fmt.Sprintf("%d-W%02d", isoY, isoW)
	monthKey := nowUTC.Format("2006-01")

	// 1. New signup -> call within 24 hours
	if nowUTC.Sub(tenant.CreatedAt) <= 7*24*time.Hour && (acct.Stage == CRMStageSignedUp || acct.Stage == CRMStageOnboarding) {
		var manualCalls int64
		_ = tx.Model(&CRMActivity{}).Where("account_id = ? AND is_system = ?", acct.ID, false).Count(&manualCalls).Error
		if manualCalls == 0 {
			ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "new_signup", "once", "Call new signup within 24 hours", tenant.CreatedAt.Add(24*time.Hour))
		}
	}

	// 2. Onboarding stalled 3 days
	if !tenant.OnboardingCompleted && nowUTC.Sub(tenant.UpdatedAt) >= 72*time.Hour && nowUTC.Sub(tenant.CreatedAt) >= 72*time.Hour {
		ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "onboarding_stalled", monthKey, "Follow up on stalled onboarding (3+ days)", nowUTC.Add(24*time.Hour))
	}

	// 3. Trial ends in 3 days
	if sub.Status == SubStatusTrialing && sub.TrialEndsAt != nil {
		remDur := sub.TrialEndsAt.Sub(nowUTC)
		if remDur > 0 && remDur <= 3*24*time.Hour {
			ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "trial_ends_3d", sub.TrialEndsAt.Format("2006-01-02"), "Trial ends within 3 days - conversion check-in", *sub.TrialEndsAt)
		}
	}

	// 4. First payment failed
	if paidCount == 0 {
		var failedCount int64
		_ = tx.Model(&Payment{}).Where("tenant_id = ? AND status = ?", tenantID, PaymentStatusFailed).Count(&failedCount).Error
		if failedCount > 0 {
			ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "first_payment_failed", "once", "Help clinic complete failed first payment", nowUTC.Add(12*time.Hour))
		}
	}

	// 5. At-risk
	if health.Label == "at-risk" && acct.Stage == CRMStageAtRisk {
		ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "at_risk", isoWeekKey, "Review at-risk clinic health score", nowUTC.Add(24*time.Hour))
	}

	// 6. Activated clinic with no booking in 14 days
	if (tenant.OnboardingCompleted || tenant.FirstConfirmedBookingAt != nil) && nowUTC.Sub(tenant.CreatedAt) >= 14*24*time.Hour {
		since14 := nowUTC.Add(-14 * 24 * time.Hour)
		var b14 int64
		_ = tx.Model(&Appointment{}).Where("tenant_id = ? AND created_at >= ?", tenantID, since14).Count(&b14).Error
		if b14 == 0 {
			ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "no_booking_14d", isoWeekKey, "Clinic has had 0 bookings in last 14 days", nowUTC.Add(24*time.Hour))
		}
	}

	// 7. Past-due day 3
	if sub.Status == SubStatusPastDue && sub.PastDueSince != nil && nowUTC.Sub(*sub.PastDueSince) >= 72*time.Hour {
		ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "past_due_day3", sub.PastDueSince.Format("2006-01-02"), "Past-due day 3 billing follow-up", nowUTC.Add(12*time.Hour))
	}

	// 8. Customer with no CRM activity in 30 days
	if acct.Stage == CRMStageCustomer && nowUTC.Sub(acct.CreatedAt) >= 30*24*time.Hour {
		since30 := nowUTC.Add(-30 * 24 * time.Hour)
		var recentManual, recentNotes int64
		_ = tx.Model(&CRMActivity{}).Where("account_id = ? AND is_system = ? AND at >= ?", acct.ID, false, since30).Count(&recentManual).Error
		_ = tx.Model(&CRMNote{}).Where("account_id = ? AND created_at >= ?", acct.ID, since30).Count(&recentNotes).Error
		if recentManual == 0 && recentNotes == 0 {
			ensureAutoCRMTaskTx(tx, acct.ID, acct.OwnerUserID, "customer_no_crm_30d", monthKey, "30-day customer success check-in", nowUTC.Add(48*time.Hour))
		}
	}
}

// BackfillCRMAccounts ensures every existing Tenant has a ClientAccount + baseline activities (idempotent).
func BackfillCRMAccounts() {
	if db == nil {
		return
	}
	var tenants []Tenant
	if err := db.Find(&tenants).Error; err != nil {
		return
	}
	nowUTC := time.Now().UTC()
	for _, t := range tenants {
		var existing ClientAccount
		if err := db.Where("tenant_id = ?", t.ID).First(&existing).Error; err == nil {
			continue
		}
		var admin User
		_ = db.Where("tenant_id = ? AND role = ?", t.ID, RoleTenantAdmin).Order("id ASC").First(&admin).Error
		_ = db.Transaction(func(tx *gorm.DB) error {
			acct, err := ProvisionCRMForNewTenant(tx, t, admin.FullName, admin.Email, choose(t.Phone, admin.Phone), nil)
			if err != nil || acct == nil {
				return err
			}
			// Adjust initial signup timestamp to tenant creation time for accurate history
			_ = tx.Model(&ClientAccount{}).Where("id = ?", acct.ID).Update("created_at", t.CreatedAt).Error
			_ = tx.Model(&CRMActivity{}).Where("account_id = ? AND type = ?", acct.ID, "system_signup").
				Updates(map[string]interface{}{"at": t.CreatedAt, "created_at": t.CreatedAt}).Error
			EvaluateCRMStageAndTasksForTenant(tx, t.ID, nowUTC)
			return nil
		})
	}
}

// ============================================================
// Platform CRM Endpoints (platform_admin only, audit-logged IDs/fields only)
// ============================================================

func crmAuditDetails(accountID uint, fields []string) string {
	b, _ := json.Marshal(fiber.Map{
		"account_id": accountID,
		"fields":     fields,
	})
	return string(b)
}

func estimateSubscriptionMRRKES(tx *gorm.DB, sub Subscription, nowUTC time.Time) float64 {
	if sub.Status != SubStatusActive && sub.Status != SubStatusPastDue {
		return 0
	}
	if sub.Plan == "" || sub.Plan == "free" || sub.Plan == "payg" {
		return 0
	}
	eff, _, err := EffectivePlanSnapshot(tx, sub, nowUTC)
	if err != nil {
		return 0
	}
	if strings.EqualFold(sub.BillingInterval, BillingIntervalAnnual) && eff.AnnualKES > 0 {
		return math.Round((float64(eff.AnnualKES)/12.0)*100) / 100
	}
	return float64(eff.MonthlyKES)
}

func buildAccountSummaryMap(tenantsByID map[uint]Tenant, subsByTenant map[uint]Subscription, contactsByAcct map[uint][]CRMContact,
	openTaskCounts map[uint]int64, nextTasks map[uint]*CRMTask, lastManualAt map[uint]time.Time,
	bookings30 map[uint]int64, bookingsPrev30 map[uint]int64, creditsMap map[uint]int64, docHoursMap map[uint]bool,
	googleErrTenants map[uint]bool, ownersMap map[uint]string, acct ClientAccount, nowUTC time.Time) fiber.Map {

	var sub Subscription
	var tenant Tenant
	var hasTenant bool
	var mrr float64
	var health ClinicHealthScore
	var planLabel, intervalLabel, billingStatus, county, clinicType string
	var lastLoginAt, lastBookingAt *time.Time
	var onboardingStep int

	if acct.TenantID != nil && *acct.TenantID > 0 {
		if t, ok := tenantsByID[*acct.TenantID]; ok {
			tenant = t
			hasTenant = true
			county = t.County
			clinicType = t.ClinicType
			lastLoginAt = t.LastLoginAt
			lastBookingAt = t.LastBookingAt
			onboardingStep = t.HighestOnboardingStep
			if onboardingStep < t.OnboardingStep {
				onboardingStep = t.OnboardingStep
			}
			sub = subsByTenant[t.ID]
			mrr = estimateSubscriptionMRRKES(db, sub, nowUTC)
			planLabel = sub.Plan
			intervalLabel = choose(sub.BillingInterval, BillingIntervalMonthly)
			billingStatus = sub.Status
			health = computeClinicHealthScore(clinicHealthInput{
				Tenant:             t,
				Sub:                sub,
				CreditsRemaining:   creditsMap[t.ID],
				BookingsLast30:     bookings30[t.ID],
				BookingsPrev30:     bookingsPrev30[t.ID],
				HasActiveDoctor:    docHoursMap[t.ID],
				HasWorkingHours:    docHoursMap[t.ID],
				HasRecentGoogleErr: googleErrTenants[t.ID],
				Now:                nowUTC,
			})
		}
	}

	var tags []string
	if strings.TrimSpace(acct.TagsJSON) != "" {
		_ = json.Unmarshal([]byte(acct.TagsJSON), &tags)
	}
	if tags == nil {
		tags = []string{}
	}

	cts := contactsByAcct[acct.ID]
	if cts == nil {
		cts = []CRMContact{}
	}
	var primaryPhone, primaryEmail string
	for _, ct := range cts {
		if ct.IsPrimary || (primaryPhone == "" && ct.Phone != "") {
			primaryPhone = ct.Phone
		}
		if ct.IsPrimary || (primaryEmail == "" && ct.Email != "") {
			primaryEmail = ct.Email
		}
	}

	ownerEmail := ""
	if acct.OwnerUserID != nil && *acct.OwnerUserID > 0 {
		ownerEmail = ownersMap[*acct.OwnerUserID]
	}

	var daysSinceActivity *int
	refTime := acct.LastActivityAt
	if tLast, ok := lastManualAt[acct.ID]; ok {
		refTime = &tLast
	}
	if refTime != nil {
		d := int(nowUTC.Sub(*refTime).Hours() / 24.0)
		daysSinceActivity = &d
	}

	var slug string
	if hasTenant {
		slug = tenant.Slug
	}

	return fiber.Map{
		"id":                   acct.ID,
		"tenant_id":            acct.TenantID,
		"tenant_slug":          slug,
		"name":                 acct.Name,
		"stage":                acct.Stage,
		"stage_override":       acct.StageOverride,
		"stage_changed_at":     acct.StageChangedAt,
		"owner_user_id":        acct.OwnerUserID,
		"owner_email":          ownerEmail,
		"source":               acct.Source,
		"tags":                 tags,
		"lost_reason":          acct.LostReason,
		"lost_reason_category": acct.LostReasonCategory,
		"pilot_until":          acct.PilotUntil,
		"pilot_notes":          acct.PilotNotes,
		"last_activity_at":     acct.LastActivityAt,
		"last_contact_at":      lastManualAt[acct.ID],
		"days_since_activity":  daysSinceActivity,
		"created_at":           acct.CreatedAt,
		"plan":                 planLabel,
		"billing_interval":     intervalLabel,
		"billing_status":       billingStatus,
		"mrr_kes":              mrr,
		"health":               health,
		"county":               county,
		"clinic_type":          clinicType,
		"last_login_at":        lastLoginAt,
		"last_booking_at":      lastBookingAt,
		"onboarding_step":      onboardingStep,
		"open_task_count":      openTaskCounts[acct.ID],
		"next_task":            nextTasks[acct.ID],
		"primary_phone":        primaryPhone,
		"primary_email":        primaryEmail,
		"contacts":             cts,
	}
}

type crmBulkLoadCache struct {
	TenantsByID      map[uint]Tenant
	SubsByTenant     map[uint]Subscription
	ContactsByAcct   map[uint][]CRMContact
	OpenTaskCounts   map[uint]int64
	NextTasks        map[uint]*CRMTask
	LastManualAt     map[uint]time.Time
	Bookings30       map[uint]int64
	BookingsPrev30   map[uint]int64
	CreditsMap       map[uint]int64
	DocHoursMap      map[uint]bool
	GoogleErrTenants map[uint]bool
	OwnersMap        map[uint]string
}

func loadCRMBulkCache(nowUTC time.Time) crmBulkLoadCache {
	c := crmBulkLoadCache{
		TenantsByID:      make(map[uint]Tenant),
		SubsByTenant:     make(map[uint]Subscription),
		ContactsByAcct:   make(map[uint][]CRMContact),
		OpenTaskCounts:   make(map[uint]int64),
		NextTasks:        make(map[uint]*CRMTask),
		LastManualAt:     make(map[uint]time.Time),
		Bookings30:       make(map[uint]int64),
		BookingsPrev30:   make(map[uint]int64),
		CreditsMap:       make(map[uint]int64),
		DocHoursMap:      make(map[uint]bool),
		GoogleErrTenants: make(map[uint]bool),
		OwnersMap:        make(map[uint]string),
	}

	var tenants []Tenant
	_ = db.Find(&tenants).Error
	for _, t := range tenants {
		c.TenantsByID[t.ID] = t
	}

	var subs []Subscription
	_ = db.Find(&subs).Error
	for _, s := range subs {
		c.SubsByTenant[s.TenantID] = s
	}

	var contacts []CRMContact
	_ = db.Order("is_primary DESC, id ASC").Find(&contacts).Error
	for _, ct := range contacts {
		c.ContactsByAcct[ct.AccountID] = append(c.ContactsByAcct[ct.AccountID], ct)
	}

	var tasks []CRMTask
	_ = db.Where("status = ?", "open").Order("due_at ASC, id ASC").Find(&tasks).Error
	for i := range tasks {
		c.OpenTaskCounts[tasks[i].AccountID]++
		if _, ok := c.NextTasks[tasks[i].AccountID]; !ok {
			tCopy := tasks[i]
			c.NextTasks[tasks[i].AccountID] = &tCopy
		}
	}

	var manualRows []struct {
		AccountID uint
		MaxAt     string
	}
	_ = db.Model(&CRMActivity{}).Where("is_system = ?", false).
		Select("account_id, MAX(at) as max_at").Group("account_id").Scan(&manualRows).Error
	for _, mr := range manualRows {
		if parsed := parseFlexibleTimeString(mr.MaxAt); !parsed.IsZero() {
			c.LastManualAt[mr.AccountID] = parsed
		}
	}
	var noteRows []struct {
		AccountID uint
		MaxAt     string
	}
	_ = db.Model(&CRMNote{}).Select("account_id, MAX(created_at) as max_at").Group("account_id").Scan(&noteRows).Error
	for _, nr := range noteRows {
		if parsed := parseFlexibleTimeString(nr.MaxAt); !parsed.IsZero() {
			if cur, ok := c.LastManualAt[nr.AccountID]; !ok || parsed.After(cur) {
				c.LastManualAt[nr.AccountID] = parsed
			}
		}
	}

	since30 := nowUTC.Add(-30 * 24 * time.Hour)
	since60 := nowUTC.Add(-60 * 24 * time.Hour)
	var b30 []struct {
		TenantID uint
		Cnt      int64
	}
	_ = db.Model(&Appointment{}).Where("status IN ? AND created_at >= ?",
		[]string{StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCompleted}, since30).
		Select("tenant_id, COUNT(*) as cnt").Group("tenant_id").Scan(&b30).Error
	for _, r := range b30 {
		c.Bookings30[r.TenantID] = r.Cnt
	}
	var bp30 []struct {
		TenantID uint
		Cnt      int64
	}
	_ = db.Model(&Appointment{}).Where("status IN ? AND created_at >= ? AND created_at < ?",
		[]string{StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCompleted}, since60, since30).
		Select("tenant_id, COUNT(*) as cnt").Group("tenant_id").Scan(&bp30).Error
	for _, r := range bp30 {
		c.BookingsPrev30[r.TenantID] = r.Cnt
	}

	var creditRows []struct {
		TenantID uint
		Rem      int64
	}
	_ = db.Model(&CreditLot{}).Where("qty_remaining > 0 AND expires_at > ?", nowUTC).
		Select("tenant_id, SUM(qty_remaining) as rem").Group("tenant_id").Scan(&creditRows).Error
	for _, cr := range creditRows {
		c.CreditsMap[cr.TenantID] = cr.Rem
	}

	var docRows []struct {
		TenantID uint
	}
	_ = db.Model(&Doctor{}).Where("active = ? AND TRIM(COALESCE(work_days,'')) <> ''", true).
		Select("DISTINCT tenant_id").Scan(&docRows).Error
	for _, dr := range docRows {
		c.DocHoursMap[dr.TenantID] = true
	}

	var errRows []struct {
		TenantID uint
	}
	_ = db.Model(&GoogleTokenFailure{}).Where("occurred_at >= ?", nowUTC.Add(-24*time.Hour)).
		Select("DISTINCT tenant_id").Scan(&errRows).Error
	for _, er := range errRows {
		c.GoogleErrTenants[er.TenantID] = true
	}

	var admins []User
	_ = db.Select("id, email").Where("role = ?", RolePlatformAdmin).Find(&admins).Error
	for _, a := range admins {
		c.OwnersMap[a.ID] = a.Email
	}

	return c
}

func parseFlexibleTimeString(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// GET /platform/crm/accounts (filters + sort + pagination + CSV export)
func listPlatformCRMAccountsHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	var accts []ClientAccount
	if err := db.Order("id DESC").Find(&accts).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list CRM accounts")
	}

	cache := loadCRMBulkCache(nowUTC)
	stageFilter := strings.ToLower(strings.TrimSpace(c.Query("stage")))
	ownerFilter := strings.TrimSpace(c.Query("owner"))
	sourceFilter := strings.ToLower(strings.TrimSpace(c.Query("source")))
	tagFilter := strings.ToLower(strings.TrimSpace(c.Query("tag")))
	planFilter := strings.ToLower(strings.TrimSpace(c.Query("plan")))
	healthFilter := strings.ToLower(strings.TrimSpace(c.Query("health")))
	countyFilter := strings.ToLower(strings.TrimSpace(c.Query("county")))
	clinicTypeFilter := strings.ToLower(strings.TrimSpace(c.Query("clinic_type")))
	searchFilter := strings.ToLower(strings.TrimSpace(c.Query("search")))
	hasOpenTaskFilter := strings.ToLower(strings.TrimSpace(c.Query("has_open_task")))

	items := make([]fiber.Map, 0, len(accts))
	for _, a := range accts {
		m := buildAccountSummaryMap(cache.TenantsByID, cache.SubsByTenant, cache.ContactsByAcct,
			cache.OpenTaskCounts, cache.NextTasks, cache.LastManualAt, cache.Bookings30,
			cache.BookingsPrev30, cache.CreditsMap, cache.DocHoursMap, cache.GoogleErrTenants, cache.OwnersMap, a, nowUTC)

		if stageFilter != "" && strings.ToLower(a.Stage) != stageFilter {
			continue
		}
		if ownerFilter != "" {
			if a.OwnerUserID == nil || strconv.FormatUint(uint64(*a.OwnerUserID), 10) != ownerFilter {
				continue
			}
		}
		if sourceFilter != "" && strings.ToLower(a.Source) != sourceFilter {
			continue
		}
		if tagFilter != "" {
			tags, _ := m["tags"].([]string)
			foundTag := false
			for _, tg := range tags {
				if strings.ToLower(tg) == tagFilter {
					foundTag = true
					break
				}
			}
			if !foundTag {
				continue
			}
		}
		if planFilter != "" && strings.ToLower(fmt.Sprint(m["plan"])) != planFilter {
			continue
		}
		if healthFilter != "" {
			hs, _ := m["health"].(ClinicHealthScore)
			if strings.ToLower(hs.Label) != healthFilter {
				continue
			}
		}
		if countyFilter != "" && strings.ToLower(fmt.Sprint(m["county"])) != countyFilter {
			continue
		}
		if clinicTypeFilter != "" && strings.ToLower(fmt.Sprint(m["clinic_type"])) != clinicTypeFilter {
			continue
		}
		if hasOpenTaskFilter == "true" && cache.OpenTaskCounts[a.ID] == 0 {
			continue
		}
		if hasOpenTaskFilter == "false" && cache.OpenTaskCounts[a.ID] > 0 {
			continue
		}
		if searchFilter != "" {
			haystack := strings.ToLower(a.Name + " " + fmt.Sprint(m["tenant_slug"]) + " " + fmt.Sprint(m["county"]) + " " + fmt.Sprint(m["primary_email"]))
			if !strings.Contains(haystack, searchFilter) {
				continue
			}
		}

		items = append(items, m)
	}

	// Sorting
	sortBy := strings.ToLower(strings.TrimSpace(c.Query("sort", "created_at")))
	sortOrder := strings.ToLower(strings.TrimSpace(c.Query("order", "desc")))
	sort.Slice(items, func(i, j int) bool {
		asc := sortOrder == "asc"
		switch sortBy {
		case "mrr":
			vi, _ := items[i]["mrr_kes"].(float64)
			vj, _ := items[j]["mrr_kes"].(float64)
			if asc {
				return vi < vj
			}
			return vi > vj
		case "health":
			hi, _ := items[i]["health"].(ClinicHealthScore)
			hj, _ := items[j]["health"].(ClinicHealthScore)
			if asc {
				return hi.Score < hj.Score
			}
			return hi.Score > hj.Score
		case "name":
			si := strings.ToLower(fmt.Sprint(items[i]["name"]))
			sj := strings.ToLower(fmt.Sprint(items[j]["name"]))
			if asc {
				return si < sj
			}
			return si > sj
		default:
			ti, _ := items[i]["created_at"].(time.Time)
			tj, _ := items[j]["created_at"].(time.Time)
			if asc {
				return ti.Before(tj)
			}
			return ti.After(tj)
		}
	})

	if strings.EqualFold(c.Query("format"), "csv") {
		var buf strings.Builder
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"AccountID", "ClinicName", "Stage", "Source", "Plan", "BillingStatus", "MRR_KES", "HealthScore", "HealthLabel", "County", "ClinicType", "OpenTasks"})
		for _, it := range items {
			hs, _ := it["health"].(ClinicHealthScore)
			_ = w.Write([]string{
				fmt.Sprint(it["id"]),
				fmt.Sprint(it["name"]),
				fmt.Sprint(it["stage"]),
				fmt.Sprint(it["source"]),
				fmt.Sprint(it["plan"]),
				fmt.Sprint(it["billing_status"]),
				fmt.Sprintf("%.2f", it["mrr_kes"]),
				strconv.Itoa(hs.Score),
				hs.Label,
				fmt.Sprint(it["county"]),
				fmt.Sprint(it["clinic_type"]),
				fmt.Sprint(it["open_task_count"]),
			})
		}
		w.Flush()
		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", `attachment; filename="booka-crm-accounts.csv"`)
		return c.SendString(buf.String())
	}

	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "50"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	total := len(items)
	start := (page - 1) * limit
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	var ownerUsers []User
	_ = db.Select("id, email, full_name").Where("role = ? AND status = ?", RolePlatformAdmin, "active").Order("id ASC").Find(&ownerUsers).Error

	return c.JSON(fiber.Map{
		"items":       items[start:end],
		"total":       total,
		"page":        page,
		"limit":       limit,
		"owner_users": ownerUsers,
	})
}

// GET /platform/crm/accounts/:id
func getPlatformCRMAccountHandler(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid account id")
	}
	var acct ClientAccount
	if err := db.First(&acct, id).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM account not found")
	}
	nowUTC := time.Now().UTC()
	cache := loadCRMBulkCache(nowUTC)
	summary := buildAccountSummaryMap(cache.TenantsByID, cache.SubsByTenant, cache.ContactsByAcct,
		cache.OpenTaskCounts, cache.NextTasks, cache.LastManualAt, cache.Bookings30,
		cache.BookingsPrev30, cache.CreditsMap, cache.DocHoursMap, cache.GoogleErrTenants, cache.OwnersMap, acct, nowUTC)

	var notes []CRMNote
	_ = db.Where("account_id = ?", acct.ID).Order("created_at DESC").Find(&notes).Error

	var tasks []CRMTask
	_ = db.Where("account_id = ?", acct.ID).Order("status DESC, due_at ASC, id DESC").Find(&tasks).Error

	var activities []CRMActivity
	_ = db.Where("account_id = ?", acct.ID).Order("at DESC, id DESC").Limit(100).Find(&activities).Error

	// Merged timeline (notes + activities sorted desc)
	type timelineItem struct {
		Kind      string    `json:"kind"` // activity | note
		ID        uint      `json:"id"`
		Type      string    `json:"type"`
		IsSystem  bool      `json:"is_system"`
		Outcome   string    `json:"outcome,omitempty"`
		Body      string    `json:"body"`
		ActorID   *uint     `json:"actor_id,omitempty"`
		At        time.Time `json:"at"`
	}
	timeline := make([]timelineItem, 0, len(notes)+len(activities))
	for _, act := range activities {
		timeline = append(timeline, timelineItem{
			Kind:     "activity",
			ID:       act.ID,
			Type:     act.Type,
			IsSystem: act.IsSystem,
			Outcome:  act.Outcome,
			Body:     act.Summary,
			ActorID:  act.ActorID,
			At:       act.At,
		})
	}
	for _, n := range notes {
		aid := n.AuthorID
		timeline = append(timeline, timelineItem{
			Kind:    "note",
			ID:      n.ID,
			Type:    "note",
			Body:    n.Body,
			ActorID: &aid,
			At:      n.CreatedAt,
		})
	}
	sort.Slice(timeline, func(i, j int) bool {
		return timeline[i].At.After(timeline[j].At)
	})

	// Billing summary, usage trend (12 weeks), integrations, doctors & branches (counts/IDs only, zero patient PII)
	billingSummary := fiber.Map{}
	var integrations fiber.Map
	var weeklyUsage []fiber.Map
	var doctorsCount, branchesCount int64
	var priceSnapshot fiber.Map

	if acct.TenantID != nil && *acct.TenantID > 0 {
		tid := *acct.TenantID
		t := cache.TenantsByID[tid]
		sub := cache.SubsByTenant[tid]
		remCredits := cache.CreditsMap[tid]

		var lifetimeRev struct {
			Total int64
		}
		_ = db.Model(&Payment{}).Where("tenant_id = ? AND status = ?", tid, PaymentStatusSucceeded).
			Select("COALESCE(SUM(amount_kes), 0) as total").Scan(&lifetimeRev).Error

		billingSummary = fiber.Map{
			"plan":              sub.Plan,
			"billing_interval":  choose(sub.BillingInterval, BillingIntervalMonthly),
			"mrr_kes":           estimateSubscriptionMRRKES(db, sub, nowUTC),
			"lifetime_rev_kes":  lifetimeRev.Total,
			"status":            sub.Status,
			"credit_balance":    remCredits,
			"period_end":        sub.PeriodEnd,
			"trial_ends_at":     sub.TrialEndsAt,
			"ratiba_active":     sub.RatibaActive,
		}
		priceSnapshot = fiber.Map{
			"price_version_id":     sub.PriceVersionID,
			"locked_monthly_kes":   sub.SnapshotMonthlyKES,
			"locked_annual_kes":    sub.SnapshotAnnualKES,
			"locked_extra_doc_kes": sub.SnapshotExtraDoctorKES,
			"pending_notice":       sub.PendingPriceVersionID != nil && !sub.PendingPriceNoticeSeen,
		}
		_ = db.Model(&Doctor{}).Where("tenant_id = ? AND active = ?", tid, true).Count(&doctorsCount).Error
		_ = db.Model(&Branch{}).Where("tenant_id = ?", tid).Count(&branchesCount).Error

		var waTplApproved, waTplTotal int64
		_ = db.Model(&NotificationTemplate{}).Where("tenant_id = ?", tid).Count(&waTplTotal).Error
		_ = db.Model(&NotificationTemplate{}).Where("tenant_id = ? AND whats_app_status IN ?", tid, []string{"APPROVED", "approved"}).Count(&waTplApproved).Error

		integrations = fiber.Map{
			"google_calendar_enabled":     t.GoogleCalendarEnabled,
			"google_ever_connected":       t.GoogleEverConnected,
			"google_recent_token_error":   cache.GoogleErrTenants[tid],
			"whatsapp_chatwoot_enabled":   t.ChatwootEnabled && strings.TrimSpace(t.ChatwootAPIToken) != "",
			"chatwoot_webhook_secured":    t.ChatwootWebhookSecret != "" || t.ChatwootWebhookToken != "",
			"whatsapp_cloud_connected":    strings.TrimSpace(t.WhatsAppWABAID) != "" && strings.TrimSpace(t.WhatsAppAccessToken) != "",
			"whatsapp_templates_approved": waTplApproved,
			"whatsapp_templates_total":    waTplTotal,
			"booking_link_enabled":        t.BookingLinkEnabled,
		}

		// 12-week bookings trend
		loc := getAppLocation()
		start12w := nowUTC.AddDate(0, 0, -83)
		var appts []struct {
			CreatedAt time.Time
		}
		_ = db.Model(&Appointment{}).Where("tenant_id = ? AND created_at >= ?", tid, start12w).
			Select("created_at").Find(&appts).Error
		weekCounts := make(map[string]int64)
		for _, a := range appts {
			localT := a.CreatedAt.In(loc)
			offset := (int(localT.Weekday()) + 6) % 7 // Monday start
			weekStart := time.Date(localT.Year(), localT.Month(), localT.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -offset)
			wk := weekStart.Format("2006-01-02")
			weekCounts[wk]++
		}
		curLocal := nowUTC.In(loc)
		curOffset := (int(curLocal.Weekday()) + 6) % 7
		thisWeekStart := time.Date(curLocal.Year(), curLocal.Month(), curLocal.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -curOffset)
		weeklyUsage = make([]fiber.Map, 0, 12)
		for wIdx := 11; wIdx >= 0; wIdx-- {
			ws := thisWeekStart.AddDate(0, 0, -7*wIdx).Format("2006-01-02")
			weeklyUsage = append(weeklyUsage, fiber.Map{
				"week_start": ws,
				"bookings":   weekCounts[ws],
			})
		}
	}

	return c.JSON(fiber.Map{
		"account":         summary,
		"notes":           notes,
		"tasks":           tasks,
		"activities":      activities,
		"timeline":        timeline,
		"billing_summary": billingSummary,
		"usage_trend_12w": weeklyUsage,
		"doctors_count":   doctorsCount,
		"branches_count":  branchesCount,
		"integrations":    integrations,
		"price_snapshot":  priceSnapshot,
	})
}

// GET /platform/crm/pipeline
func getPlatformCRMPipelineHandler(c *fiber.Ctx) error {
	nowUTC := time.Now().UTC()
	var accts []ClientAccount
	if err := db.Order("stage_changed_at DESC").Find(&accts).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load pipeline")
	}
	cache := loadCRMBulkCache(nowUTC)

	columns := make([]fiber.Map, 0, len(crmStageOrder))
	grouped := make(map[string][]fiber.Map, len(crmStageOrder))
	stageMRR := make(map[string]float64, len(crmStageOrder))
	var totalPipelineMRR float64

	for _, st := range crmStageOrder {
		grouped[st] = []fiber.Map{}
	}
	for _, a := range accts {
		m := buildAccountSummaryMap(cache.TenantsByID, cache.SubsByTenant, cache.ContactsByAcct,
			cache.OpenTaskCounts, cache.NextTasks, cache.LastManualAt, cache.Bookings30,
			cache.BookingsPrev30, cache.CreditsMap, cache.DocHoursMap, cache.GoogleErrTenants, cache.OwnersMap, a, nowUTC)
		st := a.Stage
		if !crmValidStageSet[st] {
			st = CRMStageSignedUp
		}
		grouped[st] = append(grouped[st], m)
		mrr, _ := m["mrr_kes"].(float64)
		stageMRR[st] += mrr
		totalPipelineMRR += mrr
	}

	for _, st := range crmStageOrder {
		columns = append(columns, fiber.Map{
			"stage":   st,
			"count":   len(grouped[st]),
			"mrr_kes": math.Round(stageMRR[st]*100) / 100,
			"cards":   grouped[st],
		})
	}

	return c.JSON(fiber.Map{
		"stages":             crmStageOrder,
		"columns":            columns,
		"total_pipeline_mrr": math.Round(totalPipelineMRR*100) / 100,
		"total_accounts":     len(accts),
	})
}

// GET /platform/crm/tasks
func listPlatformCRMTasksHandler(c *fiber.Ctx) error {
	scope := strings.ToLower(strings.TrimSpace(c.Query("scope", "all"))) // mine | due_today | overdue | all
	statusFilter := strings.ToLower(strings.TrimSpace(c.Query("status", "")))
	userID, _ := c.Locals("user_id").(uint)
	nowUTC := time.Now().UTC()
	loc := getAppLocation()
	todayEnd := time.Date(nowUTC.In(loc).Year(), nowUTC.In(loc).Month(), nowUTC.In(loc).Day(), 23, 59, 59, 0, loc).UTC()

	var tasks []CRMTask
	q := db.Order("CASE WHEN due_at IS NULL THEN 1 ELSE 0 END ASC, due_at ASC, id DESC")
	if statusFilter != "" {
		q = q.Where("status = ?", statusFilter)
	}
	if err := q.Find(&tasks).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load CRM tasks")
	}

	var accts []ClientAccount
	_ = db.Select("id, name, stage").Find(&accts).Error
	acctMap := make(map[uint]ClientAccount, len(accts))
	for _, a := range accts {
		acctMap[a.ID] = a
	}

	var admins []User
	_ = db.Select("id, email").Where("role = ?", RolePlatformAdmin).Find(&admins).Error
	adminMap := make(map[uint]string, len(admins))
	for _, ad := range admins {
		adminMap[ad.ID] = ad.Email
	}

	items := make([]fiber.Map, 0, len(tasks))
	for _, t := range tasks {
		if scope == "mine" && (t.AssigneeID == nil || *t.AssigneeID != userID) {
			continue
		}
		if scope == "due_today" {
			if t.Status != "open" || t.DueAt == nil || t.DueAt.After(todayEnd) {
				continue
			}
		}
		if scope == "overdue" {
			if t.Status != "open" || t.DueAt == nil || !t.DueAt.Before(nowUTC) {
				continue
			}
		}
		acct := acctMap[t.AccountID]
		assigneeEmail := ""
		if t.AssigneeID != nil {
			assigneeEmail = adminMap[*t.AssigneeID]
		}
		overdue := t.Status == "open" && t.DueAt != nil && t.DueAt.Before(nowUTC)
		items = append(items, fiber.Map{
			"id":             t.ID,
			"account_id":     t.AccountID,
			"account_name":   acct.Name,
			"account_stage":  acct.Stage,
			"assignee_id":    t.AssigneeID,
			"assignee_email": assigneeEmail,
			"title":          t.Title,
			"due_at":         t.DueAt,
			"status":         t.Status,
			"created_by":     t.CreatedBy,
			"rule_key":       t.RuleKey,
			"overdue":        overdue,
			"done_at":        t.DoneAt,
			"created_at":     t.CreatedAt,
		})
	}

	return c.JSON(fiber.Map{
		"items": items,
		"total": len(items),
	})
}

// POST /platform/crm/leads
func createPlatformCRMLeadHandler(c *fiber.Ctx) error {
	var req struct {
		Name         string   `json:"name"`
		Source       string   `json:"source"`
		Tags         []string `json:"tags"`
		OwnerUserID  *uint    `json:"owner_user_id"`
		ContactName  string   `json:"contact_name"`
		ContactRole  string   `json:"contact_role"`
		ContactPhone string   `json:"contact_phone"`
		ContactEmail string   `json:"contact_email"`
		PilotNotes   string   `json:"pilot_notes"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	name := stripCRMControlChars(req.Name, false)
	if len(name) < 2 || len(name) > 255 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "lead clinic name must be 2..255 characters")
	}
	pilotNotes := stripCRMControlChars(req.PilotNotes, true)
	if len(pilotNotes) > 500 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "pilot_notes must not exceed 500 characters")
	}
	src := sanitizeAttributionTag(req.Source)
	if src == "" {
		src = "outbound"
	}
	cleanTags := make([]string, 0, len(req.Tags))
	for _, tg := range req.Tags {
		if ct := stripCRMControlChars(tg, false); ct != "" {
			cleanTags = append(cleanTags, ct)
		}
	}
	tagsBytes, _ := json.Marshal(cleanTags)
	now := time.Now().UTC()
	actorID, _ := c.Locals("user_id").(uint)
	ownerID := req.OwnerUserID
	if ownerID == nil && actorID > 0 {
		cp := actorID
		ownerID = &cp
	}

	acct := ClientAccount{
		Name:           name,
		Stage:          CRMStageLead,
		StageChangedAt: now,
		OwnerUserID:    ownerID,
		Source:         src,
		TagsJSON:       string(tagsBytes),
		PilotNotes:     pilotNotes,
		LastActivityAt: &now,
	}
	if err := db.Create(&acct).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create lead")
	}
	if strings.TrimSpace(req.ContactName) != "" || strings.TrimSpace(req.ContactEmail) != "" || strings.TrimSpace(req.ContactPhone) != "" {
		ctName := stripCRMControlChars(req.ContactName, false)
		if ctName == "" {
			ctName = "Primary Contact"
		}
		_ = db.Create(&CRMContact{
			AccountID: acct.ID,
			Name:      ctName,
			Role:      stripCRMControlChars(req.ContactRole, false),
			Phone:     normalizeCRMContactPhone(req.ContactPhone),
			Email:     strings.ToLower(stripCRMControlChars(req.ContactEmail, false)),
			IsPrimary: true,
		}).Error
	}
	_ = db.Create(&CRMActivity{
		AccountID: acct.ID,
		Type:      "system_lead_created",
		IsSystem:  true,
		Summary:   "Lead added to CRM pipeline",
		At:        now,
		ActorID:   &actorID,
		CreatedAt: now,
	}).Error

	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_create_lead", "crm_account", acct.ID,
		crmAuditDetails(acct.ID, []string{"name", "stage", "source"}), c.IP())
	return c.Status(fiber.StatusCreated).JSON(acct)
}

// PATCH /platform/crm/accounts/:id
func patchPlatformCRMAccountHandler(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid account id")
	}
	var acct ClientAccount
	if err := db.First(&acct, id).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM account not found")
	}

	var req struct {
		Stage              *string   `json:"stage"`
		StageOverride      *bool     `json:"stage_override"`
		Reason             string    `json:"reason"`
		OwnerUserID        *uint     `json:"owner_user_id"`
		Tags               *[]string `json:"tags"`
		LostReason         *string   `json:"lost_reason"`
		LostReasonCategory *string   `json:"lost_reason_category"`
		PilotUntil         *string   `json:"pilot_until"`
		PilotNotes         *string   `json:"pilot_notes"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	now := time.Now().UTC()
	actorID, _ := c.Locals("user_id").(uint)
	var changedFields []string

	if req.Stage != nil {
		newStage := strings.ToLower(strings.TrimSpace(*req.Stage))
		if !crmValidStageSet[newStage] {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid CRM stage")
		}
		if newStage != acct.Stage {
			reason := stripCRMControlChars(req.Reason, false)
			if len(reason) < 3 {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "stage change reason is required (min 3 characters)")
			}
			if newStage == CRMStageLost {
				lr := ""
				if req.LostReason != nil {
					lr = stripCRMControlChars(*req.LostReason, false)
				}
				lc := ""
				if req.LostReasonCategory != nil {
					lc = stripCRMControlChars(*req.LostReasonCategory, false)
				}
				if lr == "" && lc == "" {
					return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "lost_reason or lost_reason_category is required when moving stage to lost")
				}
				if len(lr) > 255 {
					return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "lost_reason must not exceed 255 characters")
				}
				acct.LostReason = lr
				acct.LostReasonCategory = lc
				changedFields = append(changedFields, "lost_reason")
			}
			oldStage := acct.Stage
			acct.Stage = newStage
			acct.StageChangedAt = now
			if req.StageOverride != nil {
				acct.StageOverride = *req.StageOverride
			} else {
				acct.StageOverride = true
			}
			changedFields = append(changedFields, "stage", "stage_override")
			_ = db.Create(&CRMActivity{
				AccountID: acct.ID,
				Type:      "other",
				IsSystem:  true,
				Outcome:   "stage_changed",
				Summary:   fmt.Sprintf("Stage changed manually: %s -> %s (%s)", oldStage, newStage, reason),
				At:        now,
				ActorID:   &actorID,
				CreatedAt: now,
			}).Error
			acct.LastActivityAt = &now
		}
	} else if req.StageOverride != nil {
		acct.StageOverride = *req.StageOverride
		changedFields = append(changedFields, "stage_override")
	}

	if req.OwnerUserID != nil {
		if *req.OwnerUserID == 0 {
			acct.OwnerUserID = nil
		} else {
			var owner User
			if err := db.Where("id = ? AND role = ?", *req.OwnerUserID, RolePlatformAdmin).First(&owner).Error; err != nil {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "owner_user_id must be an active platform_admin")
			}
			cp := *req.OwnerUserID
			acct.OwnerUserID = &cp
		}
		changedFields = append(changedFields, "owner_user_id")
	}
	if req.Tags != nil {
		cleanTags := make([]string, 0, len(*req.Tags))
		for _, tg := range *req.Tags {
			if ct := stripCRMControlChars(tg, false); ct != "" {
				cleanTags = append(cleanTags, ct)
			}
		}
		b, _ := json.Marshal(cleanTags)
		acct.TagsJSON = string(b)
		changedFields = append(changedFields, "tags")
	}
	if req.LostReason != nil && req.Stage == nil {
		lr := stripCRMControlChars(*req.LostReason, false)
		if len(lr) > 255 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "lost_reason must not exceed 255 characters")
		}
		acct.LostReason = lr
		changedFields = append(changedFields, "lost_reason")
	}
	if req.LostReasonCategory != nil && req.Stage == nil {
		acct.LostReasonCategory = stripCRMControlChars(*req.LostReasonCategory, false)
		changedFields = append(changedFields, "lost_reason_category")
	}
	if req.PilotNotes != nil {
		pn := stripCRMControlChars(*req.PilotNotes, true)
		if len(pn) > 500 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "pilot_notes must not exceed 500 characters")
		}
		acct.PilotNotes = pn
		changedFields = append(changedFields, "pilot_notes")
	}
	if req.PilotUntil != nil {
		rawPU := strings.TrimSpace(*req.PilotUntil)
		if rawPU == "" {
			acct.PilotUntil = nil
		} else {
			parsed := parseFlexibleTimeString(rawPU)
			if parsed.IsZero() {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid pilot_until date format")
			}
			acct.PilotUntil = &parsed
		}
		changedFields = append(changedFields, "pilot_until")
	}

	acct.UpdatedAt = now
	if err := db.Save(&acct).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update CRM account")
	}
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_update_account", "crm_account", acct.ID,
		crmAuditDetails(acct.ID, changedFields), c.IP())
	return c.JSON(acct)
}

// POST /platform/crm/contacts
func createPlatformCRMContactHandler(c *fiber.Ctx) error {
	var req struct {
		AccountID uint   `json:"account_id"`
		Name      string `json:"name"`
		Role      string `json:"role"`
		Phone     string `json:"phone"`
		Email     string `json:"email"`
		IsPrimary bool   `json:"is_primary"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	var acct ClientAccount
	if err := db.First(&acct, req.AccountID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM account not found")
	}
	name := stripCRMControlChars(req.Name, false)
	if len(name) < 2 || len(name) > 255 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "contact name must be 2..255 characters")
	}
	email := strings.ToLower(stripCRMControlChars(req.Email, false))
	if email != "" && !validateEmail(email) {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid contact email")
	}
	contact := CRMContact{
		AccountID: acct.ID,
		Name:      name,
		Role:      stripCRMControlChars(req.Role, false),
		Phone:     normalizeCRMContactPhone(req.Phone),
		Email:     email,
		IsPrimary: req.IsPrimary,
	}
	if contact.IsPrimary {
		_ = db.Model(&CRMContact{}).Where("account_id = ?", acct.ID).Update("is_primary", false).Error
	}
	if err := db.Create(&contact).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create contact")
	}
	actorID, _ := c.Locals("user_id").(uint)
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_create_contact", "crm_contact", contact.ID,
		crmAuditDetails(acct.ID, []string{"name", "role", "is_primary"}), c.IP())
	return c.Status(fiber.StatusCreated).JSON(contact)
}

// PATCH /platform/crm/contacts/:id
func patchPlatformCRMContactHandler(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid contact id")
	}
	var ct CRMContact
	if err := db.First(&ct, id).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM contact not found")
	}
	var req struct {
		Name      *string `json:"name"`
		Role      *string `json:"role"`
		Phone     *string `json:"phone"`
		Email     *string `json:"email"`
		IsPrimary *bool   `json:"is_primary"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	var changed []string
	if req.Name != nil {
		n := stripCRMControlChars(*req.Name, false)
		if len(n) < 2 || len(n) > 255 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "contact name must be 2..255 characters")
		}
		ct.Name = n
		changed = append(changed, "name")
	}
	if req.Role != nil {
		ct.Role = stripCRMControlChars(*req.Role, false)
		changed = append(changed, "role")
	}
	if req.Phone != nil {
		ct.Phone = normalizeCRMContactPhone(*req.Phone)
		changed = append(changed, "phone")
	}
	if req.Email != nil {
		em := strings.ToLower(stripCRMControlChars(*req.Email, false))
		if em != "" && !validateEmail(em) {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid email")
		}
		ct.Email = em
		changed = append(changed, "email")
	}
	if req.IsPrimary != nil {
		if *req.IsPrimary {
			_ = db.Model(&CRMContact{}).Where("account_id = ? AND id <> ?", ct.AccountID, ct.ID).Update("is_primary", false).Error
		}
		ct.IsPrimary = *req.IsPrimary
		changed = append(changed, "is_primary")
	}
	if err := db.Save(&ct).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update contact")
	}
	actorID, _ := c.Locals("user_id").(uint)
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_update_contact", "crm_contact", ct.ID,
		crmAuditDetails(ct.AccountID, changed), c.IP())
	return c.JSON(ct)
}

// POST /platform/crm/notes
func createPlatformCRMNoteHandler(c *fiber.Ctx) error {
	var req struct {
		AccountID uint   `json:"account_id"`
		Body      string `json:"body"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	var acct ClientAccount
	if err := db.First(&acct, req.AccountID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM account not found")
	}
	body := stripCRMControlChars(req.Body, true)
	if len(body) == 0 || len(body) > 2000 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "note body must be 1..2000 characters")
	}
	actorID, _ := c.Locals("user_id").(uint)
	now := time.Now().UTC()
	note := CRMNote{
		AccountID: acct.ID,
		AuthorID:  actorID,
		Body:      body,
		CreatedAt: now,
	}
	if err := db.Create(&note).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create CRM note")
	}
	_ = db.Model(&ClientAccount{}).Where("id = ?", acct.ID).Update("last_activity_at", &now).Error
	// Audit log contains IDs and field names ONLY — NEVER note text!
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_create_note", "crm_note", note.ID,
		crmAuditDetails(acct.ID, []string{"body"}), c.IP())
	return c.Status(fiber.StatusCreated).JSON(note)
}

// POST /platform/crm/activities
func createPlatformCRMActivityHandler(c *fiber.Ctx) error {
	var req struct {
		AccountID uint   `json:"account_id"`
		Type      string `json:"type"`
		Outcome   string `json:"outcome"`
		Summary   string `json:"summary"`
		At        string `json:"at"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	var acct ClientAccount
	if err := db.First(&acct, req.AccountID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM account not found")
	}
	actType := strings.ToLower(strings.TrimSpace(req.Type))
	if !crmValidManualActivityTypes[actType] {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "type must be one of: call, whatsapp, visit, email, demo, other")
	}
	summary := stripCRMControlChars(req.Summary, false)
	if len(summary) == 0 || len(summary) > 500 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "summary must be 1..500 characters")
	}
	outcome := stripCRMControlChars(req.Outcome, false)
	if len(outcome) > 120 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "outcome must not exceed 120 characters")
	}
	at := time.Now().UTC()
	if strings.TrimSpace(req.At) != "" {
		parsed := parseFlexibleTimeString(req.At)
		if parsed.IsZero() {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid timestamp format for at")
		}
		at = parsed
	}
	actorID, _ := c.Locals("user_id").(uint)
	act := CRMActivity{
		AccountID: acct.ID,
		Type:      actType,
		IsSystem:  false,
		Outcome:   outcome,
		Summary:   summary,
		At:        at,
		ActorID:   &actorID,
		CreatedAt: time.Now().UTC(),
	}
	if err := db.Create(&act).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create CRM activity")
	}
	_ = db.Model(&ClientAccount{}).Where("id = ?", acct.ID).Update("last_activity_at", &at).Error
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_create_activity", "crm_activity", act.ID,
		crmAuditDetails(acct.ID, []string{"type", "outcome"}), c.IP())
	return c.Status(fiber.StatusCreated).JSON(act)
}

// POST /platform/crm/tasks
func createPlatformCRMTaskHandler(c *fiber.Ctx) error {
	var req struct {
		AccountID  uint   `json:"account_id"`
		AssigneeID *uint  `json:"assignee_id"`
		Title      string `json:"title"`
		DueAt      string `json:"due_at"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	var acct ClientAccount
	if err := db.First(&acct, req.AccountID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM account not found")
	}
	title := stripCRMControlChars(req.Title, false)
	if len(title) < 2 || len(title) > 255 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "task title must be 2..255 characters")
	}
	var duePtr *time.Time
	if strings.TrimSpace(req.DueAt) != "" {
		parsed := parseFlexibleTimeString(req.DueAt)
		if parsed.IsZero() {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid due_at format")
		}
		duePtr = &parsed
	}
	actorID, _ := c.Locals("user_id").(uint)
	assignee := req.AssigneeID
	if assignee == nil {
		assignee = defaultPlatformAssigneeIDTx(db, acct.OwnerUserID)
	}
	task := CRMTask{
		AccountID:  acct.ID,
		AssigneeID: assignee,
		Title:      title,
		DueAt:      duePtr,
		Status:     "open",
		CreatedBy:  "manual",
	}
	if err := db.Create(&task).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create task")
	}
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_create_task", "crm_task", task.ID,
		crmAuditDetails(acct.ID, []string{"title", "due_at", "assignee_id"}), c.IP())
	return c.Status(fiber.StatusCreated).JSON(task)
}

// PATCH /platform/crm/tasks/:id
func patchPlatformCRMTaskHandler(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid task id")
	}
	var task CRMTask
	if err := db.First(&task, id).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "CRM task not found")
	}
	var req struct {
		Status     *string `json:"status"`
		Title      *string `json:"title"`
		DueAt      *string `json:"due_at"`
		AssigneeID *uint   `json:"assignee_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	var changed []string
	now := time.Now().UTC()
	if req.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*req.Status))
		if st != "open" && st != "done" && st != "snoozed" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "status must be open, done, or snoozed")
		}
		task.Status = st
		if st == "done" {
			task.DoneAt = &now
		} else {
			task.DoneAt = nil
		}
		changed = append(changed, "status")
	}
	if req.Title != nil {
		t := stripCRMControlChars(*req.Title, false)
		if len(t) < 2 || len(t) > 255 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "title must be 2..255 characters")
		}
		task.Title = t
		changed = append(changed, "title")
	}
	if req.DueAt != nil {
		rawDue := strings.TrimSpace(*req.DueAt)
		if rawDue == "" {
			task.DueAt = nil
		} else {
			parsed := parseFlexibleTimeString(rawDue)
			if parsed.IsZero() {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid due_at")
			}
			task.DueAt = &parsed
		}
		changed = append(changed, "due_at")
	}
	if req.AssigneeID != nil {
		if *req.AssigneeID == 0 {
			task.AssigneeID = nil
		} else {
			cp := *req.AssigneeID
			task.AssigneeID = &cp
		}
		changed = append(changed, "assignee_id")
	}
	task.UpdatedAt = now
	if err := db.Save(&task).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update CRM task")
	}
	actorID, _ := c.Locals("user_id").(uint)
	recordAuditLogWithDetails(actorID, RolePlatformAdmin, 0, "crm_update_task", "crm_task", task.ID,
		crmAuditDetails(task.AccountID, changed), c.IP())
	return c.JSON(task)
}

// Saved Filters under /platform/crm/filters
func listPlatformCRMSavedFiltersHandler(c *fiber.Ctx) error {
	userID, _ := c.Locals("user_id").(uint)
	var filters []PlatformSavedFilter
	if err := db.Where("user_id = ?", userID).Order("id DESC").Find(&filters).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load saved filters")
	}
	return c.JSON(filters)
}

func createPlatformCRMSavedFilterHandler(c *fiber.Ctx) error {
	userID, _ := c.Locals("user_id").(uint)
	var req struct {
		Name    string                 `json:"name"`
		Filters map[string]interface{} `json:"filters"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	name := stripCRMControlChars(req.Name, false)
	if len(name) == 0 || len(name) > 80 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "filter name must be 1..80 characters")
	}
	b, _ := json.Marshal(req.Filters)
	f := PlatformSavedFilter{
		UserID:      userID,
		Name:        name,
		FiltersJSON: string(b),
	}
	if err := db.Create(&f).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save filter")
	}
	recordAuditLogWithDetails(userID, RolePlatformAdmin, 0, "crm_save_filter", "crm_saved_filter", f.ID,
		crmAuditDetails(0, []string{"name", "filters_json"}), c.IP())
	return c.Status(fiber.StatusCreated).JSON(f)
}

func deletePlatformCRMSavedFilterHandler(c *fiber.Ctx) error {
	userID, _ := c.Locals("user_id").(uint)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid filter id")
	}
	res := db.Where("id = ? AND user_id = ?", id, userID).Delete(&PlatformSavedFilter{})
	if res.Error != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to delete filter")
	}
	if res.RowsAffected == 0 {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "saved filter not found")
	}
	recordAuditLogWithDetails(userID, RolePlatformAdmin, 0, "crm_delete_filter", "crm_saved_filter", uint(id),
		crmAuditDetails(0, []string{"id"}), c.IP())
	return c.SendStatus(fiber.StatusNoContent)
}


