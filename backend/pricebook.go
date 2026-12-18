package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const (
	priceBookLargeChangeThreshold = 0.50
	priceBookNoticeLeadDays       = 30
	priceBookStaleDays            = 365
)

// DefaultPriceBookData builds version 1 of the price book from billing_catalog.go defaults.
func DefaultPriceBookData() PriceBookData {
	plans := make([]PriceBookPlan, 0, len(BillingPlanCatalog))
	for _, p := range BillingPlanCatalog {
		if p.ManualOnly {
			continue
		}
		var extraPtr *int
		if p.ExtraDoctorKES != nil {
			v := *p.ExtraDoctorKES
			extraPtr = &v
		}
		annual := p.AnnualKES
		if annual <= 0 {
			annual = p.PriceKES * 10
		}
		plans = append(plans, PriceBookPlan{
			Key:             p.ID,
			Name:            p.Name,
			MonthlyKES:      p.PriceKES,
			AnnualKES:       annual,
			CreditsPerMonth: p.MonthlyCredits,
			IncludedDoctors: p.IncludedDoctors,
			ExtraDoctorKES:  extraPtr,
		})
	}
	packs := make([]PriceBookPack, 0, len(CreditPackCatalog))
	for _, pk := range CreditPackCatalog {
		packs = append(packs, PriceBookPack{
			Key:      pk.ID,
			Name:     pk.Name,
			Credits:  pk.Credits,
			PriceKES: pk.PriceKES,
		})
	}
	return PriceBookData{
		Plans: plans,
		Packs: packs,
		Trial: PriceBookTrial{
			Days:        TrialPeriodDays,
			Credits:     SignupGrantCredits,
			MaxWaitDays: TrialMaxWaitDays,
		},
		GraceCredits:     BookingGraceLimit,
		AnnualMonthsFree: AnnualMonthsFree,
	}
}

func seedDefaultPriceBookVersionTx(tx *gorm.DB) error {
	if tx == nil {
		return nil
	}
	var count int64
	if err := tx.Model(&PriceBookVersion{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	data := DefaultPriceBookData()
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	ver := PriceBookVersion{
		ID:              1,
		EffectiveFrom:   now,
		Status:          PriceBookStatusActive,
		CreatedBy:       0,
		Note:            "Initial seeded price book v1",
		ApplyToExisting: false,
		DataJSON:        string(raw),
		Data:            data,
	}
	return tx.Create(&ver).Error
}

func hydratePriceBookVersion(v *PriceBookVersion) {
	if v == nil {
		return
	}
	if strings.TrimSpace(v.DataJSON) == "" {
		v.Data = DefaultPriceBookData()
		return
	}
	var parsed PriceBookData
	if err := json.Unmarshal([]byte(v.DataJSON), &parsed); err != nil {
		v.Data = DefaultPriceBookData()
		return
	}
	v.Data = parsed
}

// PromoteScheduledPriceBooksTx activates any scheduled version whose EffectiveFrom <= now.
func PromoteScheduledPriceBooksTx(tx *gorm.DB, now time.Time) error {
	if tx == nil {
		return nil
	}
	var due []PriceBookVersion
	if err := tx.Where("status = ? AND effective_from <= ?", PriceBookStatusScheduled, now).
		Order("effective_from ASC, id ASC").Find(&due).Error; err != nil {
		return err
	}
	if len(due) == 0 {
		return nil
	}
	latest := due[len(due)-1]
	// Mark all previously active or earlier due scheduled versions archived.
	if err := tx.Model(&PriceBookVersion{}).
		Where("status = ? OR (status = ? AND id < ?)", PriceBookStatusActive, PriceBookStatusScheduled, latest.ID).
		Update("status", PriceBookStatusArchived).Error; err != nil {
		return err
	}
	if err := tx.Model(&PriceBookVersion{}).Where("id = ?", latest.ID).
		Update("status", PriceBookStatusActive).Error; err != nil {
		return err
	}
	hydratePriceBookVersion(&latest)
	if latest.ApplyToExisting {
		if err := scheduleExistingSubscriptionsPriceUpdateTx(tx, latest, now); err != nil {
			return err
		}
	}
	return nil
}

// GetActivePriceBookTx returns the currently active PriceBookVersion (seeding v1 if missing and promoting scheduled due versions).
func GetActivePriceBookTx(tx *gorm.DB, now time.Time) (PriceBookVersion, error) {
	if tx == nil {
		tx = db
	}
	if err := seedDefaultPriceBookVersionTx(tx); err != nil {
		return PriceBookVersion{}, err
	}
	if err := PromoteScheduledPriceBooksTx(tx, now); err != nil {
		return PriceBookVersion{}, err
	}
	var active PriceBookVersion
	err := tx.Where("status = ?", PriceBookStatusActive).Order("effective_from DESC, id DESC").First(&active).Error
	if err != nil {
		// Fallback to latest version if none is active.
		if err2 := tx.Order("id DESC").First(&active).Error; err2 != nil {
			def := DefaultPriceBookData()
			return PriceBookVersion{ID: 1, Status: PriceBookStatusActive, Data: def}, nil
		}
	}
	hydratePriceBookVersion(&active)
	return active, nil
}

func FindPlanInPriceBook(data PriceBookData, planKey string) (PriceBookPlan, bool) {
	clean := strings.ToLower(strings.TrimSpace(planKey))
	for _, p := range data.Plans {
		if strings.ToLower(strings.TrimSpace(p.Key)) == clean {
			return p, true
		}
	}
	// Fallback to static catalog (handles group manual_only or custom lookups)
	if cat, ok := FindBillingPlan(clean); ok {
		var extraPtr *int
		if cat.ExtraDoctorKES != nil {
			v := *cat.ExtraDoctorKES
			extraPtr = &v
		}
		return PriceBookPlan{
			Key:             cat.ID,
			Name:            cat.Name,
			MonthlyKES:      cat.PriceKES,
			AnnualKES:       cat.AnnualKES,
			CreditsPerMonth: cat.MonthlyCredits,
			IncludedDoctors: cat.IncludedDoctors,
			ExtraDoctorKES:  extraPtr,
		}, true
	}
	return PriceBookPlan{}, false
}

func FindPackInPriceBook(data PriceBookData, packKey string) (PriceBookPack, bool) {
	clean := strings.ToLower(strings.TrimSpace(packKey))
	for _, pk := range data.Packs {
		if strings.ToLower(strings.TrimSpace(pk.Key)) == clean {
			return pk, true
		}
	}
	if cat, ok := FindCreditPack(clean); ok {
		return PriceBookPack{
			Key:      cat.ID,
			Name:     cat.Name,
			Credits:  cat.Credits,
			PriceKES: cat.PriceKES,
		}, true
	}
	return PriceBookPack{}, false
}

// EffectivePlanSnapshot resolves the plan pricing & doctor limits that apply to a subscription right now.
// Existing paid subscriptions keep their price snapshot until a new version with apply_to_existing takes effect on a due renewal.
func EffectivePlanSnapshot(tx *gorm.DB, sub Subscription, now time.Time) (PriceBookPlan, uint, error) {
	pb, err := GetActivePriceBookTx(tx, now)
	if err != nil {
		return PriceBookPlan{}, 1, err
	}
	planKey := strings.ToLower(strings.TrimSpace(sub.Plan))
	activePlan, hasActive := FindPlanInPriceBook(pb.Data, planKey)
	// Use snapshot if populated for an existing paid subscription
	if sub.PriceVersionID > 0 && sub.SnapshotMonthlyKES > 0 && planKey != "" && planKey != "free" && planKey != "group" {
		snap := PriceBookPlan{
			Key:             planKey,
			Name:            activePlan.Name,
			MonthlyKES:      sub.SnapshotMonthlyKES,
			AnnualKES:       sub.SnapshotAnnualKES,
			CreditsPerMonth: sub.SnapshotCreditsPerMonth,
			IncludedDoctors: sub.SnapshotIncludedDoctors,
			ExtraDoctorKES:  sub.SnapshotExtraDoctorKES,
		}
		if snap.AnnualKES <= 0 {
			snap.AnnualKES = snap.MonthlyKES * 10
		}
		if snap.IncludedDoctors <= 0 && hasActive {
			snap.IncludedDoctors = activePlan.IncludedDoctors
		}
		if snap.CreditsPerMonth <= 0 && hasActive {
			snap.CreditsPerMonth = activePlan.CreditsPerMonth
		}
		return snap, sub.PriceVersionID, nil
	}
	if hasActive {
		return activePlan, pb.ID, nil
	}
	return PriceBookPlan{Key: planKey}, pb.ID, nil
}

// SnapshotPlanIntoSubscription stamps the active price book version values onto a Subscription.
func SnapshotPlanIntoSubscription(sub *Subscription, pbVer uint, plan PriceBookPlan, now time.Time) {
	if sub == nil {
		return
	}
	sub.PriceVersionID = pbVer
	sub.SnapshotMonthlyKES = plan.MonthlyKES
	sub.SnapshotAnnualKES = plan.AnnualKES
	sub.SnapshotCreditsPerMonth = plan.CreditsPerMonth
	sub.SnapshotIncludedDoctors = plan.IncludedDoctors
	if plan.ExtraDoctorKES != nil {
		v := *plan.ExtraDoctorKES
		sub.SnapshotExtraDoctorKES = &v
	} else {
		sub.SnapshotExtraDoctorKES = nil
	}
	t := now
	sub.SnapshotAppliedFrom = &t
	sub.PendingPriceVersionID = nil
	sub.PendingPriceEffectiveAt = nil
}

func scheduleExistingSubscriptionsPriceUpdateTx(tx *gorm.DB, ver PriceBookVersion, publishedAt time.Time) error {
	effectiveAt := publishedAt.AddDate(0, 0, priceBookNoticeLeadDays)
	var subs []Subscription
	if err := tx.Where("plan NOT IN ? AND status IN ?", []string{"", "free", "group"}, []string{SubStatusActive, SubStatusPastDue}).
		Find(&subs).Error; err != nil {
		return err
	}
	for _, sub := range subs {
		newPlan, ok := FindPlanInPriceBook(ver.Data, sub.Plan)
		if !ok {
			continue
		}
		// Skip if prices did not change for this tenant's plan
		if sub.SnapshotMonthlyKES == newPlan.MonthlyKES &&
			sub.SnapshotAnnualKES == newPlan.AnnualKES &&
			sub.SnapshotCreditsPerMonth == newPlan.CreditsPerMonth &&
			sub.SnapshotIncludedDoctors == newPlan.IncludedDoctors &&
			intPtrEqual(sub.SnapshotExtraDoctorKES, newPlan.ExtraDoctorKES) {
			continue
		}
		vid := ver.ID
		eff := effectiveAt
		if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
			"pending_price_version_id":   vid,
			"pending_price_effective_at": eff,
			"pending_price_notice_seen":  false,
		}).Error; err != nil {
			return err
		}
		alertKey := fmt.Sprintf("price_change:v%d:tenant:%d", ver.ID, sub.TenantID)
		msg := fmt.Sprintf(
			"Plan pricing update: %s will update from KES %d/mo to KES %d/mo on your first renewal on or after %s.",
			strings.Title(strings.ToLower(sub.Plan)),
			sub.SnapshotMonthlyKES,
			newPlan.MonthlyKES,
			effectiveAt.Format("2006-01-02"),
		)
		var existing int64
		tx.Model(&BillingAlert{}).Where("threshold_key = ?", alertKey).Count(&existing)
		if existing == 0 {
			_ = tx.Create(&BillingAlert{
				TenantID:     sub.TenantID,
				AlertType:    "price_change_notice",
				ThresholdKey: alertKey,
				Message:      msg,
			}).Error
		}
	}
	return nil
}

func intPtrEqual(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

type PriceBookImpactPreview struct {
	SubscriptionsAffected int `json:"subscriptions_affected"`
	MonthlyRevenueDelta   int `json:"monthly_revenue_delta_kes"`
	CurrentMonthlyRevenue int `json:"current_monthly_revenue_kes"`
	NewMonthlyRevenue     int `json:"new_monthly_revenue_kes"`
}

func computePriceBookImpactPreviewTx(tx *gorm.DB, candidate PriceBookData) PriceBookImpactPreview {
	var subs []Subscription
	_ = tx.Where("plan NOT IN ? AND status IN ?", []string{"", "free", "group"}, []string{SubStatusActive, SubStatusPastDue}).
		Find(&subs).Error
	preview := PriceBookImpactPreview{}
	for _, sub := range subs {
		oldPlan, _, _ := EffectivePlanSnapshot(tx, sub, time.Now().UTC())
		newPlan, ok := FindPlanInPriceBook(candidate, sub.Plan)
		if !ok {
			continue
		}
		oldMonthly := oldPlan.MonthlyKES
		newMonthly := newPlan.MonthlyKES
		if strings.EqualFold(sub.BillingInterval, BillingIntervalAnnual) {
			oldMonthly = oldPlan.AnnualKES / 12
			newMonthly = newPlan.AnnualKES / 12
		}
		preview.CurrentMonthlyRevenue += oldMonthly
		preview.NewMonthlyRevenue += newMonthly
		if oldPlan.MonthlyKES != newPlan.MonthlyKES || oldPlan.AnnualKES != newPlan.AnnualKES || !intPtrEqual(oldPlan.ExtraDoctorKES, newPlan.ExtraDoctorKES) {
			preview.SubscriptionsAffected++
		}
	}
	preview.MonthlyRevenueDelta = preview.NewMonthlyRevenue - preview.CurrentMonthlyRevenue
	return preview
}

func exceedsPercentChange(oldVal, newVal int, threshold float64) bool {
	if oldVal <= 0 {
		return newVal != oldVal
	}
	ratio := math.Abs(float64(newVal-oldVal)) / float64(oldVal)
	return ratio > threshold
}

type createPriceBookRequest struct {
	EffectiveFrom       string        `json:"effective_from"`
	ApplyToExisting     bool          `json:"apply_to_existing"`
	ConfirmLargeChange  bool          `json:"confirm_large_change"`
	TypedConfirmation   string        `json:"typed_confirmation"`
	Reason              string        `json:"reason"`
	Data                PriceBookData `json:"data"`
}

func validatePriceBookData(candidate, current PriceBookData) ([]string, bool, error) {
	if len(candidate.Plans) == 0 || len(candidate.Packs) == 0 {
		return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "price book must include plans and packs")
	}
	if candidate.Trial.Days <= 0 || candidate.Trial.Credits <= 0 || candidate.Trial.MaxWaitDays <= 0 {
		return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "trial days, credits, and max_wait_days must be positive integers")
	}
	if candidate.GraceCredits < 0 || candidate.AnnualMonthsFree < 0 {
		return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "grace_credits and annual_months_free cannot be negative")
	}

	largeChanges := make([]string, 0)
	curPlans := make(map[string]PriceBookPlan, len(current.Plans))
	for _, p := range current.Plans {
		curPlans[strings.ToLower(p.Key)] = p
	}
	seenPlans := make(map[string]bool)
	for i := range candidate.Plans {
		p := &candidate.Plans[i]
		p.Key = strings.ToLower(strings.TrimSpace(p.Key))
		if p.Key == "" {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "plan key is required")
		}
		if seenPlans[p.Key] {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "duplicate plan key: "+p.Key)
		}
		seenPlans[p.Key] = true
		if p.MonthlyKES <= 0 || p.AnnualKES <= 0 || p.CreditsPerMonth <= 0 || p.IncludedDoctors <= 0 {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("plan %s prices, credits, and included_doctors must be positive integers", p.Key))
		}
		if p.AnnualKES > 12*p.MonthlyKES {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("plan %s annual_kes (%d) cannot exceed 12x monthly_kes (%d)", p.Key, p.AnnualKES, 12*p.MonthlyKES))
		}
		if p.ExtraDoctorKES != nil && *p.ExtraDoctorKES <= 0 {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("plan %s extra_doctor_kes must be positive when set", p.Key))
		}
		if prev, ok := curPlans[p.Key]; ok {
			if exceedsPercentChange(prev.MonthlyKES, p.MonthlyKES, priceBookLargeChangeThreshold) {
				largeChanges = append(largeChanges, fmt.Sprintf("%s monthly_kes %d -> %d", p.Key, prev.MonthlyKES, p.MonthlyKES))
			}
			if exceedsPercentChange(prev.AnnualKES, p.AnnualKES, priceBookLargeChangeThreshold) {
				largeChanges = append(largeChanges, fmt.Sprintf("%s annual_kes %d -> %d", p.Key, prev.AnnualKES, p.AnnualKES))
			}
			if exceedsPercentChange(prev.CreditsPerMonth, p.CreditsPerMonth, priceBookLargeChangeThreshold) {
				largeChanges = append(largeChanges, fmt.Sprintf("%s credits_per_month %d -> %d", p.Key, prev.CreditsPerMonth, p.CreditsPerMonth))
			}
			if prev.ExtraDoctorKES != nil && p.ExtraDoctorKES != nil && exceedsPercentChange(*prev.ExtraDoctorKES, *p.ExtraDoctorKES, priceBookLargeChangeThreshold) {
				largeChanges = append(largeChanges, fmt.Sprintf("%s extra_doctor_kes %d -> %d", p.Key, *prev.ExtraDoctorKES, *p.ExtraDoctorKES))
			}
		}
	}

	curPacks := make(map[string]PriceBookPack, len(current.Packs))
	for _, pk := range current.Packs {
		curPacks[strings.ToLower(pk.Key)] = pk
	}
	seenPacks := make(map[string]bool)
	for i := range candidate.Packs {
		pk := &candidate.Packs[i]
		pk.Key = strings.ToLower(strings.TrimSpace(pk.Key))
		if pk.Key == "" {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "pack key is required")
		}
		if seenPacks[pk.Key] {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "duplicate pack key: "+pk.Key)
		}
		seenPacks[pk.Key] = true
		if pk.Credits <= 0 || pk.PriceKES <= 0 {
			return nil, false, NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("pack %s credits and price_kes must be positive integers", pk.Key))
		}
		if prev, ok := curPacks[pk.Key]; ok {
			if exceedsPercentChange(prev.PriceKES, pk.PriceKES, priceBookLargeChangeThreshold) {
				largeChanges = append(largeChanges, fmt.Sprintf("%s price_kes %d -> %d", pk.Key, prev.PriceKES, pk.PriceKES))
			}
			if exceedsPercentChange(prev.Credits, pk.Credits, priceBookLargeChangeThreshold) {
				largeChanges = append(largeChanges, fmt.Sprintf("%s credits %d -> %d", pk.Key, prev.Credits, pk.Credits))
			}
		}
	}

	return largeChanges, len(largeChanges) > 0, nil
}

// GET /platform/pricebook
func getPlatformPriceBookHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "read", "price_book", 0, c.IP())

	now := billingNow()
	active, err := GetActivePriceBookTx(db, now)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load active price book")
	}

	var versions []PriceBookVersion
	if err := db.Order("id DESC").Find(&versions).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list price book history")
	}
	for i := range versions {
		hydratePriceBookVersion(&versions[i])
	}

	staleBanner := false
	daysSinceChange := int(now.Sub(active.EffectiveFrom).Hours() / 24)
	if daysSinceChange > priceBookStaleDays {
		staleBanner = true
	}
	impact := computePriceBookImpactPreviewTx(db, active.Data)

	return c.JSON(fiber.Map{
		"active":                   active,
		"versions":                 versions,
		"stale_price_book_banner":  staleBanner,
		"days_since_last_change":   daysSinceChange,
		"notice_lead_days":         priceBookNoticeLeadDays,
		"current_impact_preview":   impact,
	})
}

// POST /platform/pricebook
func createPlatformPriceBookHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	var req createPriceBookRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if strings.TrimSpace(req.TypedConfirmation) != "CHANGE PRICES" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "typed confirmation must be exactly 'CHANGE PRICES'")
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 10 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reason is required (minimum 10 characters)")
	}

	now := billingNow()
	effectiveFrom := now
	if strings.TrimSpace(req.EffectiveFrom) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(req.EffectiveFrom))
		if err != nil {
			if parsedDate, errDate := time.Parse("2006-01-02", strings.TrimSpace(req.EffectiveFrom)); errDate == nil {
				parsed = parsedDate.UTC()
			} else {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid effective_from timestamp (expected RFC3339 or YYYY-MM-DD)")
			}
		}
		// Allow small 1-minute clock skew for "now" submissions; reject backdated timestamps.
		if parsed.Before(now.Add(-1 * time.Minute)) {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "effective_from cannot be in the past")
		}
		effectiveFrom = parsed.UTC()
	}

	active, err := GetActivePriceBookTx(db, now)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load current price book")
	}
	largeChanges, hasLargeChange, valErr := validatePriceBookData(req.Data, active.Data)
	if valErr != nil {
		return valErr
	}
	if hasLargeChange && !req.ConfirmLargeChange {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError,
			"price changes exceed +/-50% ("+strings.Join(largeChanges, "; ")+"); confirm_large_change=true is required")
	}

	rawNew, err := json.Marshal(req.Data)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encode price book data")
	}
	rawOld, _ := json.Marshal(active.Data)

	status := PriceBookStatusActive
	if effectiveFrom.After(now.Add(1 * time.Minute)) {
		status = PriceBookStatusScheduled
	}

	var created PriceBookVersion
	err = db.Transaction(func(tx *gorm.DB) error {
		if status == PriceBookStatusActive {
			if err := tx.Model(&PriceBookVersion{}).Where("status = ?", PriceBookStatusActive).
				Update("status", PriceBookStatusArchived).Error; err != nil {
				return err
			}
		}
		created = PriceBookVersion{
			EffectiveFrom:   effectiveFrom,
			Status:          status,
			CreatedBy:       actorID,
			Note:            reason,
			ApplyToExisting: req.ApplyToExisting,
			DataJSON:        string(rawNew),
			Data:            req.Data,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		if status == PriceBookStatusActive && req.ApplyToExisting {
			if err := scheduleExistingSubscriptionsPriceUpdateTx(tx, created, now); err != nil {
				return err
			}
			var paidSubs []Subscription
			_ = tx.Select("tenant_id").Where("pending_price_version_id = ?", created.ID).Find(&paidSubs).Error
			for _, ps := range paidSubs {
				RecordSystemCRMActivityTx(tx, ps.TenantID, "system_pricebook_applied", fmt.Sprintf("Scheduled new price book v%d for upcoming renewal", created.ID), &actorID)
			}
		}
		return nil
	})
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save price book version")
	}

	details := fmt.Sprintf("version=%d status=%s apply_to_existing=%s reason=%q old=%s new=%s",
		created.ID, status, strconv.FormatBool(req.ApplyToExisting), reason, string(rawOld), string(rawNew))
	recordAuditLogWithDetails(actorID, actorRole, 0, "update", "price_book", created.ID, details, c.IP())

	impact := computePriceBookImpactPreviewTx(db, req.Data)
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"version":        created,
		"impact_preview": impact,
	})
}
