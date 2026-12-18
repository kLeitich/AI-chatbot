package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InsufficientCreditsError is returned when a clinic has no credits remaining beyond grace or is suspended.
type InsufficientCreditsError struct {
	Code    string
	Message string
}

func (e *InsufficientCreditsError) Error() string {
	return e.Message
}

// ClinicAdminWarningNotifier delivers urgent billing/expiry warnings directly to clinic admins via SMS/WhatsApp.
// Platform-level SMS/WhatsApp sender integration is a later task; StubClinicAdminWarningNotifier logs structured threshold events only.
type ClinicAdminWarningNotifier interface {
	NotifyClinicAdminWarning(tenant Tenant, threshold string, message string) error
}

// StubClinicAdminWarningNotifier is a placeholder until a platform-level SMS/WhatsApp sender is wired.
type StubClinicAdminWarningNotifier struct{}

func (s *StubClinicAdminWarningNotifier) NotifyClinicAdminWarning(tenant Tenant, threshold string, message string) error {
	log.Printf("[BILLING_ADMIN_WARNING_STUB] tenant_id=%d threshold=%s (platform sender pending)", tenant.ID, threshold)
	return nil
}

var clinicAdminWarningNotifier ClinicAdminWarningNotifier = &StubClinicAdminWarningNotifier{}

// BillingNotifier delivers billing threshold, expiry, and past-due notifications.
type BillingNotifier interface {
	Notify(tx *gorm.DB, tenantID uint, alertType string, thresholdKey string, message string) error
}

// StructuredLogNotifier writes billing alerts cleanly to structured logs (never logging PII/secrets).
type StructuredLogNotifier struct{}

func (n *StructuredLogNotifier) Notify(_ *gorm.DB, tenantID uint, alertType string, thresholdKey string, message string) error {
	log.Printf("[BILLING_ALERT] tenant_id=%d type=%s key=%s message=%q", tenantID, alertType, thresholdKey, message)
	return nil
}

// InAppBannerNotifier persists idempotent alert banners in billing_alerts for the dashboard UI.
type InAppBannerNotifier struct{}

func (n *InAppBannerNotifier) Notify(tx *gorm.DB, tenantID uint, alertType string, thresholdKey string, message string) error {
	targetDB := tx
	if targetDB == nil {
		targetDB = db
	}
	if targetDB == nil {
		return nil
	}
	var existing int64
	targetDB.Model(&BillingAlert{}).Where("tenant_id = ? AND threshold_key = ?", tenantID, thresholdKey).Count(&existing)
	if existing > 0 {
		return nil
	}
	alert := BillingAlert{
		TenantID:     tenantID,
		AlertType:    alertType,
		ThresholdKey: thresholdKey,
		Message:      message,
	}
	return targetDB.Create(&alert).Error
}

// CombinedBillingNotifier dispatches notifications across multiple notifier implementations.
type CombinedBillingNotifier struct {
	Notifiers []BillingNotifier
}

func (c *CombinedBillingNotifier) Notify(tx *gorm.DB, tenantID uint, alertType string, thresholdKey string, message string) error {
	var firstErr error
	for _, n := range c.Notifiers {
		if n == nil {
			continue
		}
		if err := n.Notify(tx, tenantID, alertType, thresholdKey, message); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

var billingNotifier BillingNotifier = &CombinedBillingNotifier{
	Notifiers: []BillingNotifier{
		&InAppBannerNotifier{},
		&StructuredLogNotifier{},
	},
}

var (
	tenantBillingMuMap sync.Mutex
	tenantBillingLocks = make(map[uint]*sync.Mutex)
)

func acquireTenantBillingLock(tenantID uint) func() {
	tenantBillingMuMap.Lock()
	mu, ok := tenantBillingLocks[tenantID]
	if !ok {
		mu = &sync.Mutex{}
		tenantBillingLocks[tenantID] = mu
	}
	tenantBillingMuMap.Unlock()

	mu.Lock()
	return mu.Unlock
}

// isPostgresDB returns true when running against PostgreSQL (supporting SELECT ... FOR UPDATE).
func isPostgresDB(tx *gorm.DB) bool {
	if tx == nil || tx.Dialector == nil {
		return false
	}
	return tx.Dialector.Name() == "postgres"
}

// EnsureTenantSubscriptionTx ensures a Subscription record exists for tenantID.
func EnsureTenantSubscriptionTx(tx *gorm.DB, tenantID uint) (Subscription, error) {
	var sub Subscription
	q := tx.Where("tenant_id = ?", tenantID)
	if isPostgresDB(tx) {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&sub).Error; err == nil {
		return sub, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Subscription{}, err
	}

	nowUTC := time.Now().UTC()
	pb, _ := GetActivePriceBookTx(tx, nowUTC)
	trialDays := pb.Data.Trial.Days
	if trialDays <= 0 {
		trialDays = TrialPeriodDays
	}
	trialEnd := nowUTC.AddDate(0, 0, trialDays)
	sub = Subscription{
		TenantID:        tenantID,
		Plan:            "free",
		Status:          SubStatusTrialing,
		BillingInterval: BillingIntervalMonthly,
		PeriodStart:     nowUTC,
		PeriodEnd:       trialEnd,
		TrialStartedAt:  nil,
		TrialEndsAt:     nil,
		PriceVersionID:  pb.ID,
	}
	if err := tx.Create(&sub).Error; err != nil {
		if err2 := tx.Where("tenant_id = ?", tenantID).First(&sub).Error; err2 == nil {
			return sub, nil
		}
		return Subscription{}, err
	}
	return sub, nil
}

// GrantCreditsTx creates a CreditLot, settles any existing grace debt, and appends a CreditLedger entry.
func GrantCreditsTx(tx *gorm.DB, tenantID uint, source string, qty int, expiresAt time.Time, idempotencyKey, actor, note string) (CreditLot, error) {
	if qty <= 0 {
		return CreditLot{}, fmt.Errorf("credit quantity must be positive, got %d", qty)
	}
	if idempotencyKey != "" {
		var existing CreditLedger
		if err := tx.Where("idempotency_key = ?", idempotencyKey).First(&existing).Error; err == nil {
			if existing.LotID != nil {
				var lot CreditLot
				if lErr := tx.First(&lot, *existing.LotID).Error; lErr == nil {
					return lot, nil
				}
			}
			return CreditLot{}, nil
		}
	}

	sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return CreditLot{}, err
	}

	remaining := qty
	if sub.GraceDebt > 0 {
		if remaining >= sub.GraceDebt {
			remaining -= sub.GraceDebt
			sub.GraceDebt = 0
		} else {
			sub.GraceDebt -= remaining
			remaining = 0
		}
		if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Update("grace_debt", sub.GraceDebt).Error; err != nil {
			return CreditLot{}, err
		}
	}

	lot := CreditLot{
		TenantID:     tenantID,
		Source:       source,
		QtyGranted:   qty,
		QtyRemaining: remaining,
		ExpiresAt:    expiresAt.UTC(),
	}
	if err := tx.Create(&lot).Error; err != nil {
		return CreditLot{}, err
	}

	if idempotencyKey == "" {
		idempotencyKey = fmt.Sprintf("grant:%s:%d:%d", source, tenantID, lot.ID)
	}
	entry := CreditLedger{
		TenantID:       tenantID,
		EntryType:      LedgerTypeGrant,
		Qty:            qty,
		LotID:          &lot.ID,
		IdempotencyKey: idempotencyKey,
		Actor:          actor,
		Note:           note,
	}
	if err := tx.Create(&entry).Error; err != nil {
		return CreditLot{}, err
	}

	return lot, nil
}

// GrantSignupCreditsIfEnabledTx grants active price-book trial credits on signup idempotently when BILLING_ENABLED=true.
// Enforces one trial per tenant.
func GrantSignupCreditsIfEnabledTx(tx *gorm.DB, tenantID uint, actor string) error {
	if !isBillingEnabled() || tenantID == 0 {
		return nil
	}
	now := time.Now().UTC()
	sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return err
	}
	// One trial per tenant: never re-grant signup credits if a trial has already started or been granted.
	if sub.TrialStartedAt != nil {
		return nil
	}
	pb, _ := GetActivePriceBookTx(tx, now)
	grantQty := pb.Data.Trial.Credits
	if grantQty <= 0 {
		grantQty = SignupGrantCredits
	}
	idemKey := fmt.Sprintf("grant:signup:tenant:%d", tenantID)
	_, err = GrantCreditsTx(
		tx,
		tenantID,
		LotSourceSignup,
		grantQty,
		now.AddDate(0, SignupGrantExpiryMonths, 0),
		idemKey,
		actor,
		fmt.Sprintf("Initial %d free trial credits", grantQty),
	)
	return err
}

// MaybeActivateTenantTrialTx starts the trial clock once when the clinic has >= 1 active doctor with working hours and booking link enabled (or after max_wait_days).
// One trial per tenant: if trial_started_at is already set, this is a no-op.
func MaybeActivateTenantTrialTx(tx *gorm.DB, tenantID uint, now time.Time, forceMaxWait bool) (bool, error) {
	if tx == nil || tenantID == 0 {
		return false, nil
	}
	nowUTC := now.UTC()
	sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return false, err
	}
	if sub.Status != SubStatusTrialing || (sub.Plan != "" && sub.Plan != "free") {
		return false, nil
	}
	if sub.TrialStartedAt != nil {
		return false, nil // Already started once
	}

	var tenant Tenant
	if err := tx.First(&tenant, tenantID).Error; err != nil {
		return false, err
	}

	if !forceMaxWait {
		if !tenant.BookingLinkEnabled {
			return false, nil
		}
		var docCount int64
		if err := tx.Model(&Doctor{}).
			Where("tenant_id = ? AND active = ? AND TRIM(work_days) <> '' AND TRIM(work_start) <> '' AND TRIM(work_end) <> ''", tenantID, true).
			Count(&docCount).Error; err != nil {
			return false, err
		}
		if docCount == 0 {
			return false, nil
		}
	}

	pb, _ := GetActivePriceBookTx(tx, nowUTC)
	trialDays := pb.Data.Trial.Days
	if trialDays <= 0 {
		trialDays = TrialPeriodDays
	}
	startAt := nowUTC
	endAt := nowUTC.AddDate(0, 0, trialDays)
	if err := tx.Model(&Subscription{}).Where("id = ? AND trial_started_at IS NULL", sub.ID).Updates(map[string]interface{}{
		"trial_started_at": &startAt,
		"trial_ends_at":    &endAt,
		"period_start":     startAt,
		"period_end":       endAt,
	}).Error; err != nil {
		return false, err
	}
	return true, nil
}

func activeLotRemainingTx(tx *gorm.DB, tenantID uint, nowUTC time.Time) (int, error) {
	var total int64
	if err := tx.Model(&CreditLot{}).
		Where("tenant_id = ? AND qty_remaining > 0 AND expires_at > ?", tenantID, nowUTC).
		Select("COALESCE(SUM(qty_remaining), 0)").
		Scan(&total).Error; err != nil {
		return 0, err
	}
	return int(total), nil
}

// isTrialEnded reports whether a trialing subscription has ended via either 7-day expiry
// or exhausting its free trial credits before 7 days (when billing is enabled).
func isTrialEnded(sub Subscription, lotRemaining int, nowUTC time.Time) bool {
	if sub.Status != SubStatusTrialing {
		return false
	}
	if sub.TrialEndsAt != nil && nowUTC.After(*sub.TrialEndsAt) {
		return true
	}
	return isBillingEnabled() && lotRemaining <= 0
}

// isFreeTrialExpired reports whether a free-plan account has an expired trial
// (either still trialing with ended trial conditions or already moved to suspended from free trial).
func isFreeTrialExpired(sub Subscription, lotRemaining int, nowUTC time.Time) bool {
	if isTrialEnded(sub, lotRemaining, nowUTC) {
		return true
	}
	return sub.Status == SubStatusSuspended && (sub.Plan == "" || sub.Plan == "free") && sub.TrialEndsAt != nil
}

// ComputeTenantBalanceTx returns active non-expired lot remaining credits, grace_debt, and net balance (can be negative down to -10).
func ComputeTenantBalanceTx(tx *gorm.DB, tenantID uint, now time.Time) (lotRemaining int, graceDebt int, netBalance int, sub Subscription, err error) {
	sub, err = EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return 0, 0, 0, Subscription{}, err
	}

	lotRemaining, err = activeLotRemainingTx(tx, tenantID, now.UTC())
	if err != nil {
		return 0, 0, 0, sub, err
	}

	graceDebt = sub.GraceDebt
	netBalance = lotRemaining - graceDebt
	return lotRemaining, graceDebt, netBalance, sub, nil
}

// SpendCreditForBookingTx atomically consumes 1 credit FEFO (plan lots before pack lots when tied) or up to BookingGraceLimit below zero.
func SpendCreditForBookingTx(tx *gorm.DB, tenantID uint, app *Appointment, actor string, now time.Time) error {
	if app == nil || app.ID == 0 {
		return errors.New("appointment ID required before spending billing credit")
	}
	nowUTC := now.UTC()
	idemKey := fmt.Sprintf("spend:appointment:%d", app.ID)

	// Idempotency guard: if this appointment already spent a credit, do nothing.
	var existingLedger CreditLedger
	if err := tx.Where("idempotency_key = ?", idemKey).First(&existingLedger).Error; err == nil {
		return nil
	}

	sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return err
	}

	if sub.Status == SubStatusSuspended || sub.Status == SubStatusCancelled {
		return &InsufficientCreditsError{
			Code:    ErrCodeTenantSuspended,
			Message: "Online booking is unavailable, please call the clinic.",
		}
	}
	if sub.Status == SubStatusTrialing && sub.TrialEndsAt != nil && nowUTC.After(*sub.TrialEndsAt) {
		return &InsufficientCreditsError{
			Code:    ErrCodeTenantSuspended,
			Message: "Online booking is unavailable, please call the clinic.",
		}
	}

	// FEFO selection: earliest expiring first; tied expirations prefer plan lots over pack/signup/admin lots.
	var lots []CreditLot
	q := tx.Where("tenant_id = ? AND qty_remaining > 0 AND expires_at > ?", tenantID, nowUTC).
		Order("expires_at ASC, CASE WHEN source = 'plan' THEN 0 ELSE 1 END ASC, id ASC")
	if isPostgresDB(tx) {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Find(&lots).Error; err != nil {
		return err
	}

	var spentLotID *uint
	note := ""
	for _, lot := range lots {
		res := tx.Model(&CreditLot{}).
			Where("id = ? AND qty_remaining >= 1", lot.ID).
			Update("qty_remaining", gorm.Expr("qty_remaining - 1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			idCopy := lot.ID
			spentLotID = &idCopy
			break
		}
	}

	if spentLotID == nil {
		// Free trials end once their credits run out — do not extend grace bookings during trial.
		if sub.Status == SubStatusTrialing {
			_ = tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
				"status":         SubStatusSuspended,
				"trial_ends_at":  &nowUTC,
				"period_end":     nowUTC,
				"past_due_since": &nowUTC,
			}).Error
			return &InsufficientCreditsError{
				Code:    ErrCodeTenantSuspended,
				Message: "Online booking is unavailable, please call the clinic.",
			}
		}
		// Paid/active clinics: check grace allowance (up to BookingGraceLimit bookings below zero)
		res := tx.Model(&Subscription{}).
			Where("id = ? AND grace_debt < ?", sub.ID, BookingGraceLimit).
			Update("grace_debt", gorm.Expr("grace_debt + 1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			_ = RecordBillingMetricEventTx(tx, tenantID, "limit_hit", sub.Plan, ErrCodeNoCredits)
			return &InsufficientCreditsError{
				Code:    ErrCodeNoCredits,
				Message: "Online booking is unavailable, please call the clinic.",
			}
		}
		_ = RecordBillingMetricEventTx(tx, tenantID, "limit_hit", sub.Plan, "grace_use")
		note = "grace_credit"
	}

	apptID := app.ID
	entry := CreditLedger{
		TenantID:       tenantID,
		EntryType:      LedgerTypeSpend,
		Qty:            -1,
		LotID:          spentLotID,
		AppointmentID:  &apptID,
		IdempotencyKey: idemKey,
		Actor:          actor,
		Note:           note,
	}
	if err := tx.Create(&entry).Error; err != nil {
		return err
	}

	// If a trialing clinic just used its final trial credit before trial_ends_at, end the trial immediately.
	if sub.Status == SubStatusTrialing {
		if remAfter, remErr := activeLotRemainingTx(tx, tenantID, nowUTC); remErr == nil && remAfter <= 0 {
			_ = tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
				"status":         SubStatusSuspended,
				"trial_ends_at":  &nowUTC,
				"period_end":     nowUTC,
				"past_due_since": &nowUTC,
			}).Error
			_ = RecordBillingMetricEventTx(tx, tenantID, "limit_hit", sub.Plan, ErrCodeTenantSuspended)
			if billingNotifier != nil {
				key := fmt.Sprintf("trial_expired_credits:%d:%s", tenantID, nowUTC.Format("2006-01-02"))
				_ = billingNotifier.Notify(tx, tenantID, "trial_expired", key,
					"Your free trial credits have been used, so your free trial has ended. Subscribe to a plan or purchase credits to reactivate online booking.")
			}
		}
	}

	// Check threshold alerts (20%, 10%, 0% remaining)
	checkAndFireCreditThresholdAlertsTx(tx, tenantID, nowUTC)
	return nil
}

func checkAndFireCreditThresholdAlertsTx(tx *gorm.DB, tenantID uint, nowUTC time.Time) {
	if billingNotifier == nil {
		return
	}
	var agg struct {
		TotalGranted   int64
		TotalRemaining int64
		LatestLotID    uint
	}
	_ = tx.Model(&CreditLot{}).
		Where("tenant_id = ? AND expires_at > ?", tenantID, nowUTC).
		Select("COALESCE(SUM(qty_granted), 0) as total_granted, COALESCE(SUM(qty_remaining), 0) as total_remaining, COALESCE(MAX(id), 0) as latest_lot_id").
		Scan(&agg).Error

	if agg.TotalRemaining == 0 {
		key := fmt.Sprintf("zero_credits:%d:%d", tenantID, agg.LatestLotID)
		_ = billingNotifier.Notify(tx, tenantID, "zero_credits", key,
			"Your clinic has reached 0 remaining booking credits. Up to 10 grace bookings are available before online booking is paused.")
		return
	}

	if agg.TotalGranted <= 0 {
		return
	}
	pctRemaining := int((agg.TotalRemaining * 100) / agg.TotalGranted)
	if pctRemaining <= 10 {
		key := fmt.Sprintf("low_10:%d:%d", tenantID, agg.LatestLotID)
		_ = billingNotifier.Notify(tx, tenantID, "low_10", key,
			fmt.Sprintf("Low booking credits: %d credits remaining (<=10%%).", agg.TotalRemaining))
	} else if pctRemaining <= 20 {
		key := fmt.Sprintf("low_20:%d:%d", tenantID, agg.LatestLotID)
		_ = billingNotifier.Notify(tx, tenantID, "low_20", key,
			fmt.Sprintf("Low booking credits: %d credits remaining (<=20%%).", agg.TotalRemaining))
	}
}

// RefundCreditForCancellationTx refunds 1 credit if ap spent a credit and is cancelled within 24 hours after ConfirmedAt.
func RefundCreditForCancellationTx(tx *gorm.DB, ap *Appointment, actor string, now time.Time) error {
	if !isBillingEnabled() || ap == nil || ap.ID == 0 {
		return nil
	}
	nowUTC := now.UTC()

	// Never refund unconfirmed appointments or appointments cancelled > 24h after confirmation.
	if ap.ConfirmedAt == nil || nowUTC.Sub(ap.ConfirmedAt.UTC()) > 24*time.Hour {
		return nil
	}

	// Must have been spent on confirmation
	spendKey := fmt.Sprintf("spend:appointment:%d", ap.ID)
	var spendEntry CreditLedger
	if err := tx.Where("idempotency_key = ?", spendKey).First(&spendEntry).Error; err != nil {
		return nil // Staff booking, waiver, or pre-billing appointment: nothing to refund
	}

	refundKey := fmt.Sprintf("refund:appointment:%d", ap.ID)
	var existingRefund CreditLedger
	if err := tx.Where("idempotency_key = ?", refundKey).First(&existingRefund).Error; err == nil {
		return nil // Already refunded
	}

	var restoredLotID *uint
	if spendEntry.LotID != nil {
		var lot CreditLot
		if err := tx.First(&lot, *spendEntry.LotID).Error; err == nil && lot.ExpiresAt.After(nowUTC) {
			if uErr := tx.Model(&CreditLot{}).Where("id = ?", lot.ID).
				Update("qty_remaining", gorm.Expr("qty_remaining + 1")).Error; uErr != nil {
				return uErr
			}
			lotIDCopy := lot.ID
			restoredLotID = &lotIDCopy
		}
	}

	if restoredLotID == nil {
		// Check if tenant has grace debt to decrement
		sub, err := EnsureTenantSubscriptionTx(tx, ap.TenantID)
		if err != nil {
			return err
		}
		if sub.GraceDebt > 0 {
			if uErr := tx.Model(&Subscription{}).Where("id = ? AND grace_debt > 0", sub.ID).
				Update("grace_debt", gorm.Expr("grace_debt - 1")).Error; uErr != nil {
				return uErr
			}
		} else {
			// Original lot expired since booking: issue a 1-credit refund lot
			refundLot := CreditLot{
				TenantID:     ap.TenantID,
				Source:       LotSourceAdmin,
				QtyGranted:   1,
				QtyRemaining: 1,
				ExpiresAt:    nowUTC.AddDate(1, 0, 0),
			}
			if cErr := tx.Create(&refundLot).Error; cErr != nil {
				return cErr
			}
			idCopy := refundLot.ID
			restoredLotID = &idCopy
		}
	}

	apptID := ap.ID
	refundEntry := CreditLedger{
		TenantID:       ap.TenantID,
		EntryType:      LedgerTypeRefund,
		Qty:            1,
		LotID:          restoredLotID,
		AppointmentID:  &apptID,
		IdempotencyKey: refundKey,
		Actor:          actor,
		Note:           "Cancellation within 24 hours",
	}
	return tx.Create(&refundEntry).Error
}

// CanTenantBookOnline checks whether billing allows an online (chat/link/embed) booking for tenantID.
func CanTenantBookOnline(tenantID uint, now time.Time) (allowed bool, code string, err error) {
	if !isBillingEnabled() || db == nil || tenantID == 0 {
		return true, "", nil
	}
	nowUTC := now.UTC()
	lotRem, graceDebt, _, sub, err := ComputeTenantBalanceTx(db, tenantID, nowUTC)
	if err != nil {
		return false, "", err
	}
	if sub.Status == SubStatusSuspended || sub.Status == SubStatusCancelled || isTrialEnded(sub, lotRem, nowUTC) {
		return false, ErrCodeTenantSuspended, nil
	}
	if lotRem == 0 && graceDebt >= BookingGraceLimit {
		return false, ErrCodeNoCredits, nil
	}
	return true, "", nil
}

// IsTenantDashboardReadOnly returns true when billing is enabled and the tenant is suspended or trial ended.
func IsTenantDashboardReadOnly(tenantID uint) bool {
	if !isBillingEnabled() || db == nil || tenantID == 0 {
		return false
	}
	nowUTC := time.Now().UTC()
	lotRem, _, _, sub, err := ComputeTenantBalanceTx(db, tenantID, nowUTC)
	if err != nil {
		return false
	}
	if isTrialEnded(sub, lotRem, nowUTC) {
		return true
	}
	return sub.Status == SubStatusSuspended || sub.Status == SubStatusCancelled
}

// IssueInvoiceForPaymentTx creates a sequential invoice with optional VAT for a succeeded payment.
func IssueInvoiceForPaymentTx(tx *gorm.DB, payment *Payment, lines []InvoiceLine, now time.Time) (Invoice, error) {
	if payment == nil || payment.ID == 0 {
		return Invoice{}, errors.New("valid payment required for invoice")
	}

	var existing Invoice
	if err := tx.Where("payment_id = ?", payment.ID).First(&existing).Error; err == nil {
		existing.HydrateLines()
		return existing, nil
	}

	var maxSeq int
	if err := tx.Model(&Invoice{}).Select("COALESCE(MAX(sequence_num), 0)").Scan(&maxSeq).Error; err != nil {
		return Invoice{}, err
	}
	nextSeq := maxSeq + 1
	invNum := fmt.Sprintf("INV-%06d", nextSeq)

	vatReg := isVATRegistered()
	vatRate := getVATRate()
	vatKES, totalKES := CalculateInvoiceAmounts(payment.AmountKES, vatReg, vatRate)

	linesBytes, _ := json.Marshal(lines)
	inv := Invoice{
		InvoiceNumber: invNum,
		SequenceNum:   nextSeq,
		TenantID:      payment.TenantID,
		PaymentID:     payment.ID,
		LinesJSON:     string(linesBytes),
		Lines:         lines,
		SubtotalKES:   payment.AmountKES,
		VATKES:        vatKES,
		TotalKES:      totalKES,
		VATRegistered: vatReg,
		VATRate:       vatRate,
		IssuedAt:      now.UTC(),
		ETIMSStatus:   "not_submitted",
	}
	if err := tx.Create(&inv).Error; err != nil {
		return Invoice{}, err
	}
	return inv, nil
}

// RunDailyBillingJob runs lot expirations, expiry alerts, plan renewals, past_due transitions, and 7-day suspensions idempotently per day with a DB lock.
func RunDailyBillingJob(now time.Time) error {
	if db == nil || !isBillingEnabled() {
		return nil
	}

	nowUTC := now.UTC()
	dayStr := now.In(getAppLocation()).Format("2006-01-02")
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "instance"
	}

	// Acquire DB lock so multiple instances do not double-run on the same day.
	acquired := false
	err := db.Transaction(func(tx *gorm.DB) error {
		var lock JobLock
		err := tx.Where("name = ?", "daily_billing_job").First(&lock).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			lock = JobLock{
				Name:        "daily_billing_job",
				LastRunDate: "",
				LockedUntil: nowUTC.Add(5 * time.Minute),
				LockedBy:    hostname,
			}
			if cErr := tx.Create(&lock).Error; cErr != nil {
				return nil
			}
			acquired = true
			return nil
		} else if err != nil {
			return err
		}

		if lock.LastRunDate == dayStr {
			return nil // Already completed today
		}
		if lock.LockedUntil.After(nowUTC) {
			return nil // Currently locked by another instance
		}

		res := tx.Model(&JobLock{}).
			Where("name = ? AND (last_run_date <> ? OR last_run_date IS NULL) AND locked_until <= ?",
				"daily_billing_job", dayStr, nowUTC).
			Updates(map[string]interface{}{
				"locked_until": nowUTC.Add(5 * time.Minute),
				"locked_by":    hostname,
			})
		if res.Error != nil {
			return res.Error
		}
		acquired = res.RowsAffected == 1
		return nil
	})
	if err != nil || !acquired {
		return err
	}

	// Release / record completion at exit
	jobStarted := time.Now().UTC()
	jobSucceeded := false
	jobItems := 0
	defer func() {
		updates := map[string]interface{}{
			"locked_until": nowUTC.Add(-1 * time.Second),
		}
		if jobSucceeded {
			updates["last_run_date"] = dayStr
			RecordJobRun("daily_billing_job", jobStarted, time.Now().UTC(), "ok", "", jobItems)
		} else {
			RecordJobRun("daily_billing_job", jobStarted, time.Now().UTC(), "error", "DAILY_JOB_FAILED", jobItems)
		}
		_ = db.Model(&JobLock{}).Where("name = ?", "daily_billing_job").Updates(updates).Error
	}()

	// 1. Write expire entries for lapsed lots
	var lapsedLots []CreditLot
	if err := db.Where("qty_remaining > 0 AND expires_at <= ?", nowUTC).Find(&lapsedLots).Error; err != nil {
		return err
	}
	jobItems += len(lapsedLots)
	for _, lot := range lapsedLots {
		unlock := acquireTenantBillingLock(lot.TenantID)
		_ = db.Transaction(func(tx *gorm.DB) error {
			var cur CreditLot
			if err := tx.First(&cur, lot.ID).Error; err != nil || cur.QtyRemaining <= 0 {
				return nil
			}
			idemKey := fmt.Sprintf("expire:lot:%d", cur.ID)
			var existing CreditLedger
			if err := tx.Where("idempotency_key = ?", idemKey).First(&existing).Error; err == nil {
				return nil
			}
			lotID := cur.ID
			entry := CreditLedger{
				TenantID:       cur.TenantID,
				EntryType:      LedgerTypeExpire,
				Qty:            -cur.QtyRemaining,
				LotID:          &lotID,
				IdempotencyKey: idemKey,
				Actor:          "system:daily_job",
				Note:           fmt.Sprintf("Expired %s credit lot", cur.Source),
			}
			if err := tx.Create(&entry).Error; err != nil {
				return err
			}
			return tx.Model(&CreditLot{}).Where("id = ?", cur.ID).Updates(map[string]interface{}{
				"qty_remaining":     0,
				"expired_processed": true,
			}).Error
		})
		unlock()
	}

	// 2. 30-day pack expiry alerts
	windowEnd := nowUTC.AddDate(0, 0, PackExpiryAlertDays)
	var expiringPacks []CreditLot
	if err := db.Where("source = ? AND qty_remaining > 0 AND expires_at > ? AND expires_at <= ?",
		LotSourcePack, nowUTC, windowEnd).Find(&expiringPacks).Error; err == nil && billingNotifier != nil {
		for _, lot := range expiringPacks {
			key := fmt.Sprintf("pack_expiring_30d:%d", lot.ID)
			_ = billingNotifier.Notify(db, lot.TenantID, "pack_expiring_30d", key,
				fmt.Sprintf("%d pack credits expire on %s.", lot.QtyRemaining, lot.ExpiresAt.Format("2006-01-02")))
		}
	}

	// 2b. Activate lazy trials that exceeded max_wait_days (default 30) since tenant creation
	pbActive, _ := GetActivePriceBookTx(db, nowUTC)
	maxWaitDays := pbActive.Data.Trial.MaxWaitDays
	if maxWaitDays <= 0 {
		maxWaitDays = TrialMaxWaitDays
	}
	var waitingTrials []Subscription
	if err := db.Where("status = ? AND (plan = '' OR plan = 'free') AND trial_started_at IS NULL", SubStatusTrialing).
		Find(&waitingTrials).Error; err == nil {
		for _, sub := range waitingTrials {
			var ten Tenant
			if err := db.First(&ten, sub.TenantID).Error; err != nil {
				continue
			}
			waitCutoff := ten.CreatedAt.UTC().AddDate(0, 0, maxWaitDays)
			if !nowUTC.Before(waitCutoff) {
				unlock := acquireTenantBillingLock(sub.TenantID)
				_ = db.Transaction(func(tx *gorm.DB) error {
					_, mErr := MaybeActivateTenantTrialTx(tx, sub.TenantID, nowUTC, true)
					return mErr
				})
				unlock()
			}
		}
	}

	// 2c. Renewal reminders: annual reminders at 30, 14, 7, 3, 1 days; M-Pesa monthly reminders at 7, 3, 1 days before due date
	var reminderSubs []Subscription
	if err := db.Where("status = ? AND plan IN ?", SubStatusActive, []string{"starter", "growth", "clinic"}).
		Find(&reminderSubs).Error; err == nil && billingNotifier != nil {
		for _, sub := range reminderSubs {
			if strings.EqualFold(sub.BillingInterval, BillingIntervalAnnual) && sub.AnnualPeriodEnd != nil && sub.AnnualPeriodEnd.After(nowUTC) {
				daysLeft := int((sub.AnnualPeriodEnd.Sub(nowUTC).Hours() + 23.999) / 24)
				for _, step := range []int{30, 14, 7, 3, 1} {
					if daysLeft == step {
						key := fmt.Sprintf("annual_renewal_%dd:%d:%s", step, sub.TenantID, sub.AnnualPeriodEnd.Format("2006-01-02"))
						msg := fmt.Sprintf("Your annual %s plan renews in %d day(s) on %s.", strings.Title(sub.Plan), step, sub.AnnualPeriodEnd.Format("2006-01-02"))
						_ = billingNotifier.Notify(db, sub.TenantID, fmt.Sprintf("annual_renewal_%dd", step), key, msg)
					}
				}
			} else if sub.Provider == PaymentProviderDaraja && !sub.PeriodEnd.IsZero() && sub.PeriodEnd.After(nowUTC) {
				daysLeft := int((sub.PeriodEnd.Sub(nowUTC).Hours() + 23.999) / 24)
				for _, step := range []int{7, 3, 1} {
					if daysLeft == step {
						key := fmt.Sprintf("mpesa_renewal_%dd:%d:%s", step, sub.TenantID, sub.PeriodEnd.Format("2006-01-02"))
						msg := fmt.Sprintf("Reminder: your %s plan (M-Pesa) is due for renewal in %d day(s) on %s.", strings.Title(sub.Plan), step, sub.PeriodEnd.Format("2006-01-02"))
						_ = billingNotifier.Notify(db, sub.TenantID, fmt.Sprintf("mpesa_renewal_%dd", step), key, msg)
					}
				}
			}
		}
	}

	// 3. Process active paid subscriptions at period end -> renew if pre-paid, else past_due
	var activeSubs []Subscription
	if err := db.Where("status = ? AND plan IN ?", SubStatusActive, []string{"starter", "growth", "clinic", "group"}).
		Find(&activeSubs).Error; err != nil {
		return err
	}
	for _, sub := range activeSubs {
		if sub.PeriodEnd.IsZero() || nowUTC.Before(sub.PeriodEnd) {
			continue
		}
		unlock := acquireTenantBillingLock(sub.TenantID)
		_ = db.Transaction(func(tx *gorm.DB) error {
			var cur Subscription
			if err := tx.First(&cur, sub.ID).Error; err != nil || cur.Status != SubStatusActive {
				return nil
			}
			// Expire any remaining monthly plan credits at period end
			expireRemainingPlanLotsTx(tx, cur.TenantID, cur.PeriodEnd)

			// Apply pending price-book version if scheduled >= 30d notice has elapsed
			if cur.PendingPriceVersionID != nil && cur.PendingPriceEffectiveAt != nil && !nowUTC.Before(*cur.PendingPriceEffectiveAt) {
				var pVer PriceBookVersion
				if tx.First(&pVer, *cur.PendingPriceVersionID).Error == nil {
					hydratePriceBookVersion(&pVer)
					if newPl, okPl := FindPlanInPriceBook(pVer.Data, cur.Plan); okPl {
						SnapshotPlanIntoSubscription(&cur, pVer.ID, newPl, nowUTC)
						_ = tx.Model(&Subscription{}).Where("id = ?", cur.ID).Updates(map[string]interface{}{
							"price_version_id":          cur.PriceVersionID,
							"snapshot_monthly_kes":      cur.SnapshotMonthlyKES,
							"snapshot_annual_kes":       cur.SnapshotAnnualKES,
							"snapshot_credits_per_month": cur.SnapshotCreditsPerMonth,
							"snapshot_included_doctors": cur.SnapshotIncludedDoctors,
							"snapshot_extra_doctor_kes": cur.SnapshotExtraDoctorKES,
							"snapshot_applied_from":     cur.SnapshotAppliedFrom,
							"pending_price_version_id":  nil,
							"pending_price_effective_at": nil,
						}).Error
						RecordSystemCRMActivityTx(tx, cur.TenantID, "system_pricebook_applied", fmt.Sprintf("Scheduled price book v%d applied at renewal", pVer.ID), nil)
					}
				}
			}

			effPlan, _, _ := EffectivePlanSnapshot(tx, cur, nowUTC)

			if cur.PaidUntil != nil && cur.PaidUntil.After(cur.PeriodEnd) {
				// Funded for next monthly period (e.g., annual plan monthly credit grant): renew 1 month of credits
				newStart := cur.PeriodEnd
				newEnd := cur.PeriodEnd.AddDate(0, 1, 0)
				if cur.PaidUntil.Before(newEnd) {
					newEnd = *cur.PaidUntil
				}
				if err := tx.Model(&Subscription{}).Where("id = ?", cur.ID).Updates(map[string]interface{}{
					"period_start": newStart,
					"period_end":   newEnd,
				}).Error; err != nil {
					return err
				}
				if effPlan.CreditsPerMonth > 0 {
					idemKey := fmt.Sprintf("grant:plan:%d:%s", cur.TenantID, newStart.Format("2006-01-02"))
					_, _ = GrantCreditsTx(tx, cur.TenantID, LotSourcePlan, effPlan.CreditsPerMonth, newEnd, idemKey, "system:daily_job", fmt.Sprintf("Monthly %s renewal", effPlan.Key))
				}
			} else {
				// Unpaid at period end -> past_due (apply pending interval switch if scheduled for period end)
				updates := map[string]interface{}{
					"status":         SubStatusPastDue,
					"past_due_since": &nowUTC,
				}
				if cur.PendingBillingInterval == BillingIntervalMonthly && cur.BillingInterval == BillingIntervalAnnual {
					updates["billing_interval"] = BillingIntervalMonthly
					updates["pending_billing_interval"] = ""
					updates["annual_period_end"] = nil
					updates["last_extra_doctors_billed"] = 0
				}
				if err := tx.Model(&Subscription{}).Where("id = ?", cur.ID).Updates(updates).Error; err != nil {
					return err
				}
				if billingNotifier != nil {
					key := fmt.Sprintf("past_due:%d:%s", cur.TenantID, dayStr)
					msg := "Your clinic subscription payment is past due. Please renew within 7 days to avoid suspension."
					_ = billingNotifier.Notify(tx, cur.TenantID, "past_due", key, msg)
					if clinicAdminWarningNotifier != nil {
						var ten Tenant
						if db.First(&ten, cur.TenantID).Error == nil {
							_ = clinicAdminWarningNotifier.NotifyClinicAdminWarning(ten, "past_due", msg)
						}
					}
				}
			}
			return nil
		})
		unlock()
	}

	// 4. Move past_due to suspended after 7 days past due, and suspend expired trials without paid subscription
	var expiredTrials []Subscription
	if err := db.Where("status = ? AND trial_ends_at IS NOT NULL AND trial_ends_at <= ?", SubStatusTrialing, nowUTC).
		Find(&expiredTrials).Error; err == nil {
		for _, sub := range expiredTrials {
			if sub.Plan != "" && sub.Plan != "free" {
				continue
			}
			unlock := acquireTenantBillingLock(sub.TenantID)
			_ = db.Transaction(func(tx *gorm.DB) error {
				var cur Subscription
				if err := tx.First(&cur, sub.ID).Error; err != nil || cur.Status != SubStatusTrialing {
					return nil
				}
				pdAt := nowUTC
				if cur.TrialEndsAt != nil {
					pdAt = *cur.TrialEndsAt
				}
				if err := tx.Model(&Subscription{}).Where("id = ?", cur.ID).Updates(map[string]interface{}{
					"status":         SubStatusSuspended,
					"past_due_since": &pdAt,
				}).Error; err != nil {
					return err
				}
				if billingNotifier != nil {
					key := fmt.Sprintf("trial_expired:%d:%s", cur.TenantID, dayStr)
					_ = billingNotifier.Notify(tx, cur.TenantID, "trial_expired", key,
						"Your free trial has ended. Subscribe to a plan or purchase credits to reactivate online booking.")
				}
				return nil
			})
			unlock()
		}
	}

	var pastDueSubs []Subscription
	if err := db.Where("status = ? AND past_due_since IS NOT NULL", SubStatusPastDue).Find(&pastDueSubs).Error; err != nil {
		return err
	}
	for _, sub := range pastDueSubs {
		if sub.PastDueSince == nil {
			continue
		}
		if nowUTC.Sub(sub.PastDueSince.UTC()) < time.Duration(PastDueGraceDays)*24*time.Hour {
			continue
		}
		unlock := acquireTenantBillingLock(sub.TenantID)
		_ = db.Transaction(func(tx *gorm.DB) error {
			var cur Subscription
			if err := tx.First(&cur, sub.ID).Error; err != nil || cur.Status != SubStatusPastDue {
				return nil
			}
			if err := tx.Model(&Subscription{}).Where("id = ?", cur.ID).Update("status", SubStatusSuspended).Error; err != nil {
				return err
			}
			RecordSystemCRMActivityTx(tx, cur.TenantID, "system_suspension", "Subscription moved to suspended due to non-payment", nil)
			if billingNotifier != nil {
				key := fmt.Sprintf("suspended:%d:%s", cur.TenantID, dayStr)
				_ = billingNotifier.Notify(tx, cur.TenantID, "suspended", key,
					"Your clinic account is suspended due to non-payment. Dashboard actions are read-only and online booking is paused until settled.")
			}
			return nil
		})
		unlock()
	}

	jobSucceeded = true
	return nil
}

func expireRemainingPlanLotsTx(tx *gorm.DB, tenantID uint, periodEnd time.Time) {
	var planLots []CreditLot
	if err := tx.Where("tenant_id = ? AND source = ? AND qty_remaining > 0 AND expires_at <= ?",
		tenantID, LotSourcePlan, periodEnd.Add(time.Second)).Find(&planLots).Error; err != nil {
		return
	}
	for _, lot := range planLots {
		idemKey := fmt.Sprintf("expire:lot:%d", lot.ID)
		var existing CreditLedger
		if err := tx.Where("idempotency_key = ?", idemKey).First(&existing).Error; err == nil {
			continue
		}
		lotID := lot.ID
		_ = tx.Create(&CreditLedger{
			TenantID:       tenantID,
			EntryType:      LedgerTypeExpire,
			Qty:            -lot.QtyRemaining,
			LotID:          &lotID,
			IdempotencyKey: idemKey,
			Actor:          "system:daily_job",
			Note:           "Monthly plan credits expired at period end",
		}).Error
		_ = tx.Model(&CreditLot{}).Where("id = ?", lot.ID).Updates(map[string]interface{}{
			"qty_remaining":     0,
			"expired_processed": true,
		}).Error
	}
}

func startDailyBillingWorker() {
	go func() {
		dailyTicker := time.NewTicker(24 * time.Hour)
		hourlyTicker := time.NewTicker(1 * time.Hour)
		pendingTicker := time.NewTicker(1 * time.Minute)
		defer dailyTicker.Stop()
		defer hourlyTicker.Stop()
		defer pendingTicker.Stop()

		if isBillingEnabled() {
			_ = RunDailyBillingJob(time.Now().UTC())
			if isDarajaEnabled() {
				_ = RunDarajaSubscriptionRenewals(time.Now().UTC(), getDarajaProvider())
			}
		}
		for {
			select {
			case <-dailyTicker.C:
				if isBillingEnabled() {
					_ = RunDailyBillingJob(time.Now().UTC())
					if isDarajaEnabled() {
						_ = RunDarajaSubscriptionRenewals(time.Now().UTC(), getDarajaProvider())
					}
				}
			case <-hourlyTicker.C:
				if isBillingEnabled() && isDarajaEnabled() {
					_ = RunDarajaSubscriptionRenewals(time.Now().UTC(), getDarajaProvider())
				}
			case <-pendingTicker.C:
				if isBillingEnabled() && isDarajaEnabled() {
					_ = VerifyPendingDarajaPayments(time.Now().UTC(), getDarajaProvider())
				}
			}
		}
	}()
}

// FulfillSucceededPaymentTx atomically marks a pending payment succeeded, grants pack/plan credits, and issues an invoice.
func FulfillSucceededPaymentTx(tx *gorm.DB, paymentID uint, receiptNumber string, resultDesc string, actor string, now time.Time) (Payment, Invoice, error) {
	nowUTC := now.UTC()
	var payment Payment
	q := tx.Where("id = ?", paymentID)
	if isPostgresDB(tx) {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&payment).Error; err != nil {
		return Payment{}, Invoice{}, err
	}

	if payment.Status != PaymentStatusPending {
		var inv Invoice
		_ = tx.Where("payment_id = ?", payment.ID).First(&inv).Error
		inv.HydrateLines()
		return payment, inv, nil
	}

	cleanReceipt := strings.TrimSpace(receiptNumber)
	var receiptPtr *string
	if cleanReceipt != "" {
		receiptPtr = &cleanReceipt
		var existingCnt int64
		tx.Model(&Payment{}).Where("receipt_number = ? AND id <> ?", cleanReceipt, payment.ID).Count(&existingCnt)
		if existingCnt > 0 {
			return payment, Invoice{}, fmt.Errorf("duplicate payment receipt %s", cleanReceipt)
		}
	}

	res := tx.Model(&Payment{}).
		Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).
		Updates(map[string]interface{}{
			"status":         PaymentStatusSucceeded,
			"receipt_number": receiptPtr,
			"result_code":    "0",
			"result_desc":    resultDesc,
		})
	if res.Error != nil {
		return Payment{}, Invoice{}, res.Error
	}
	if res.RowsAffected == 0 {
		return payment, Invoice{}, nil
	}
	payment.Status = PaymentStatusSucceeded
	payment.ReceiptNumber = receiptPtr
	payment.ResultCode = "0"
	payment.ResultDesc = resultDesc

	var lines []InvoiceLine
	idemKey := fmt.Sprintf("grant:payment:%d", payment.ID)

	switch payment.Kind {
	case PaymentKindPack:
		pb, _ := GetActivePriceBookTx(tx, nowUTC)
		pack, ok := FindPackInPriceBook(pb.Data, payment.Item)
		if !ok {
			return payment, Invoice{}, fmt.Errorf("unknown pack item %q", payment.Item)
		}
		packName := pack.Name
		if strings.TrimSpace(packName) == "" {
			packName = pack.Key
		}
		if _, err := GrantCreditsTx(tx, payment.TenantID, LotSourcePack, pack.Credits, nowUTC.AddDate(0, PackExpiryMonths, 0), idemKey, actor, fmt.Sprintf("Purchased %s", packName)); err != nil {
			return payment, Invoice{}, err
		}
		if curSub, sErr := EnsureTenantSubscriptionTx(tx, payment.TenantID); sErr == nil {
			if (curSub.Status == SubStatusTrialing || curSub.Status == SubStatusSuspended) && (curSub.Plan == "" || curSub.Plan == "free") {
				_ = tx.Model(&Subscription{}).Where("id = ?", curSub.ID).Updates(map[string]interface{}{
					"status":         SubStatusActive,
					"past_due_since": nil,
				}).Error
			}
		}
		lines = []InvoiceLine{{
			Description: packName,
			Quantity:    1,
			UnitKES:     pack.PriceKES,
			TotalKES:    pack.PriceKES,
		}}

	case PaymentKindPlan:
		sub, err := EnsureTenantSubscriptionTx(tx, payment.TenantID)
		if err != nil {
			return payment, Invoice{}, err
		}
		wasFree := sub.Plan == "" || sub.Plan == "free" || sub.Status == SubStatusTrialing

		pb, _ := GetActivePriceBookTx(tx, nowUTC)
		plan, ok := FindPlanInPriceBook(pb.Data, payment.Item)
		if !ok {
			return payment, Invoice{}, fmt.Errorf("invalid online plan item %q", payment.Item)
		}
		snapVer := pb.ID
		// Preserve subscriber's existing price snapshot on same-plan renewal unless a scheduled price update is due.
		if !wasFree && strings.EqualFold(sub.Plan, plan.Key) && sub.PriceVersionID > 0 && sub.SnapshotMonthlyKES > 0 {
			pendingDue := sub.PendingPriceVersionID != nil && sub.PendingPriceEffectiveAt != nil && !nowUTC.Before(*sub.PendingPriceEffectiveAt)
			if pendingDue {
				var pVer PriceBookVersion
				if tx.First(&pVer, *sub.PendingPriceVersionID).Error == nil {
					hydratePriceBookVersion(&pVer)
					if newPl, okPl := FindPlanInPriceBook(pVer.Data, plan.Key); okPl {
						plan = newPl
						snapVer = pVer.ID
					}
				}
			} else {
				plan, snapVer, _ = EffectivePlanSnapshot(tx, sub, nowUTC)
			}
		}

		interval := strings.ToLower(strings.TrimSpace(payment.BillingInterval))
		if interval == "" {
			if sub.PendingBillingInterval == BillingIntervalAnnual {
				interval = BillingIntervalAnnual
			} else {
				interval = BillingIntervalMonthly
			}
		}
		expireRemainingPlanLotsTx(tx, payment.TenantID, nowUTC)

		baseStart := nowUTC
		if !wasFree && strings.EqualFold(sub.Plan, plan.Key) && sub.Status == SubStatusActive && sub.PeriodEnd.After(nowUTC) {
			if interval == BillingIntervalAnnual && sub.AnnualPeriodEnd != nil && sub.AnnualPeriodEnd.After(nowUTC) {
				baseStart = *sub.AnnualPeriodEnd
			} else if interval == BillingIntervalMonthly {
				baseStart = sub.PeriodEnd
			}
		}
		periodEnd := baseStart.AddDate(0, 1, 0)
		var annualEndPtr *time.Time
		paidUntil := &periodEnd
		extraBilled := payment.ExtraDoctors
		if interval == BillingIntervalAnnual {
			ae := baseStart.AddDate(1, 0, 0)
			annualEndPtr = &ae
			paidUntil = &ae
			periodEnd = nowUTC.AddDate(0, 1, 0)
		}

		providerRef := sub.ProviderRef
		if !(payment.Provider == PaymentProviderPaystack && strings.HasPrefix(providerRef, "SUB_")) {
			providerRef = payment.ProviderRef
		}

		SnapshotPlanIntoSubscription(&sub, snapVer, plan, nowUTC)
		updates := map[string]interface{}{
			"plan":                       plan.Key,
			"status":                     SubStatusActive,
			"billing_interval":           interval,
			"pending_billing_interval":   "",
			"period_start":               nowUTC,
			"period_end":                 periodEnd,
			"annual_period_end":          annualEndPtr,
			"paid_until":                 paidUntil,
			"past_due_since":             nil,
			"renewal_attempts":           0,
			"last_renewal_attempt_at":    nil,
			"next_renewal_attempt_at":    nil,
			"provider":                   payment.Provider,
			"provider_ref":               providerRef,
			"price_version_id":           sub.PriceVersionID,
			"snapshot_monthly_kes":       sub.SnapshotMonthlyKES,
			"snapshot_annual_kes":        sub.SnapshotAnnualKES,
			"snapshot_credits_per_month": sub.SnapshotCreditsPerMonth,
			"snapshot_included_doctors":  sub.SnapshotIncludedDoctors,
			"snapshot_extra_doctor_kes":  sub.SnapshotExtraDoctorKES,
			"snapshot_applied_from":      sub.SnapshotAppliedFrom,
			"pending_price_version_id":   nil,
			"pending_price_effective_at": nil,
		}
		if interval == BillingIntervalAnnual {
			updates["last_extra_doctors_billed"] = extraBilled
		}
		if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(updates).Error; err != nil {
			return payment, Invoice{}, err
		}

		planDisplay := plan.Name
		if strings.TrimSpace(planDisplay) == "" {
			planDisplay = strings.Title(plan.Key)
		}
		// Annual subscriptions ALSO grant credits monthly (one month at a time, never all 12 months at once).
		if plan.CreditsPerMonth > 0 {
			if _, err := GrantCreditsTx(tx, payment.TenantID, LotSourcePlan, plan.CreditsPerMonth, periodEnd, idemKey, actor, fmt.Sprintf("%s monthly plan credits", planDisplay)); err != nil {
				return payment, Invoice{}, err
			}
		}
		if wasFree {
			_ = RecordBillingMetricEventTx(tx, payment.TenantID, "trial_converted", plan.Key, interval)
		} else if planRank(plan.Key) > planRank(sub.Plan) {
			_ = RecordBillingMetricEventTx(tx, payment.TenantID, "plan_upgrade", plan.Key, strings.ToLower(strings.TrimSpace(sub.Plan))+"->"+plan.Key)
		}
		if interval == BillingIntervalAnnual {
			lines = []InvoiceLine{{
				Description: fmt.Sprintf("%s Plan (Annual)", planDisplay),
				Quantity:    1,
				UnitKES:     plan.AnnualKES,
				TotalKES:    plan.AnnualKES,
			}}
		} else {
			lines = []InvoiceLine{{
				Description: fmt.Sprintf("%s Plan (Monthly)", planDisplay),
				Quantity:    1,
				UnitKES:     plan.MonthlyKES,
				TotalKES:    plan.MonthlyKES,
			}}
			if payment.ExtraDoctors > 0 && plan.ExtraDoctorKES != nil && *plan.ExtraDoctorKES > 0 {
				lines = append(lines, InvoiceLine{
					Description: "Extra active doctor seats",
					Quantity:    payment.ExtraDoctors,
					UnitKES:     *plan.ExtraDoctorKES,
					TotalKES:    payment.ExtraDoctors * (*plan.ExtraDoctorKES),
				})
			}
		}

	case PaymentKindExtraDoctor:
		sub, err := EnsureTenantSubscriptionTx(tx, payment.TenantID)
		if err != nil {
			return payment, Invoice{}, err
		}
		qty := payment.ExtraDoctors
		if qty <= 0 {
			qty = 1
		}
		months := payment.ExtraMonths
		if months <= 0 {
			months = 1
		}
		_ = tx.Model(&Subscription{}).Where("id = ?", sub.ID).
			Update("last_extra_doctors_billed", gorm.Expr("last_extra_doctors_billed + ?", qty)).Error
		_ = RecordBillingMetricEventTx(tx, payment.TenantID, "extra_doctor_paid", sub.Plan, fmt.Sprintf("doctors=%d;months=%d", qty, months))
		unitKES := payment.AmountKES / qty
		lines = []InvoiceLine{{
			Description: fmt.Sprintf("Extra doctor seat(s) (%d mo remaining)", months),
			Quantity:    qty,
			UnitKES:     unitKES,
			TotalKES:    payment.AmountKES,
		}}

	default:
		return payment, Invoice{}, fmt.Errorf("unsupported payment kind %q", payment.Kind)
	}

	inv, err := IssueInvoiceForPaymentTx(tx, &payment, lines, nowUTC)
	if err != nil {
		return payment, Invoice{}, err
	}

	_ = tx.Create(&AuditLog{
		At:          nowUTC,
		ActorUserID: 0,
		ActorRole:   actor,
		TenantID:    payment.TenantID,
		Action:      "succeed",
		Entity:      "payment",
		EntityID:    payment.ID,
	}).Error
	RecordSystemCRMActivityTx(tx, payment.TenantID, "system_payment", fmt.Sprintf("Payment received: KES %d (%s/%s)", payment.AmountKES, payment.Kind, payment.Item), nil)
	if payment.Kind == PaymentKindPlan {
		RecordSystemCRMActivityTx(tx, payment.TenantID, "system_plan_change", fmt.Sprintf("Plan updated to %s (%s)", payment.Item, choose(payment.BillingInterval, BillingIntervalMonthly)), nil)
	}
	EvaluateCRMStageAndTasksForTenant(tx, payment.TenantID, nowUTC)
	return payment, inv, nil
}

// MoveSubscriptionPastDueTx transitions an active/unpaid subscription into past_due preserving the Part A 7-day suspension ladder.
func MoveSubscriptionPastDueTx(tx *gorm.DB, tenantID uint, nowUTC time.Time, message string) error {
	sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return err
	}
	if sub.Status == SubStatusSuspended || sub.Status == SubStatusCancelled {
		return nil
	}
	pdTime := nowUTC
	if sub.PastDueSince != nil {
		pdTime = *sub.PastDueSince
	}
	if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
		"status":         SubStatusPastDue,
		"past_due_since": &pdTime,
	}).Error; err != nil {
		return err
	}
	if billingNotifier != nil {
		if strings.TrimSpace(message) == "" {
			message = "Your clinic subscription renewal payment failed. Please update your payment method within 7 days to avoid suspension."
		}
		dayStr := nowUTC.In(getAppLocation()).Format("2006-01-02")
		key := fmt.Sprintf("past_due:%d:%s", tenantID, dayStr)
		_ = billingNotifier.Notify(tx, tenantID, "past_due", key, message)
	}
	return nil
}

// VerifyPendingDarajaPayments reconciles pending M-Pesa Daraja STK payments older than 3 minutes via STK Query and marks unknown ones expired.
func VerifyPendingDarajaPayments(now time.Time, provider PaymentProvider) error {
	if db == nil || provider == nil {
		return nil
	}
	nowUTC := now.UTC()
	cutoff := nowUTC.Add(-3 * time.Minute)

	var pending []Payment
	if err := db.Where("provider = ? AND status = ? AND created_at <= ?", PaymentProviderDaraja, PaymentStatusPending, cutoff).
		Find(&pending).Error; err != nil {
		return err
	}

	for _, p := range pending {
		if strings.TrimSpace(p.ProviderRef) == "" {
			_ = db.Model(&Payment{}).Where("id = ? AND status = ?", p.ID, PaymentStatusPending).Updates(map[string]interface{}{
				"status":      PaymentStatusExpired,
				"result_desc": "Expired: missing CheckoutRequestID after 3 minutes",
			}).Error
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		vRes, err := provider.Verify(ctx, p.ProviderRef)
		cancel()

		unlock := acquireTenantBillingLock(p.TenantID)
		if err != nil || vRes.Status == PaymentStatusPending {
			_ = db.Model(&Payment{}).Where("id = ? AND status = ?", p.ID, PaymentStatusPending).Updates(map[string]interface{}{
				"status":      PaymentStatusExpired,
				"result_code": vRes.ResultCode,
				"result_desc": "Expired: payment status unconfirmed after 3 minutes",
			}).Error
			unlock()
			continue
		}

		if vRes.Status == PaymentStatusSucceeded {
			if vRes.HasAmount && vRes.AmountKES != p.AmountKES {
				_ = db.Model(&Payment{}).Where("id = ? AND status = ?", p.ID, PaymentStatusPending).Updates(map[string]interface{}{
					"status":      PaymentStatusAmountMismatch,
					"result_code": vRes.ResultCode,
					"result_desc": fmt.Sprintf("Amount mismatch: expected %d KES, got %d KES", p.AmountKES, vRes.AmountKES),
				}).Error
				recordAuditLog(0, "daraja_reconcile", p.TenantID, "amount_mismatch", "payment", p.ID, "")
			} else {
				receipt := strings.TrimSpace(vRes.ReceiptNumber)
				if receipt == "" {
					receipt = "STK-" + p.ProviderRef
				}
				_ = db.Transaction(func(tx *gorm.DB) error {
					_, _, fErr := FulfillSucceededPaymentTx(tx, p.ID, receipt, vRes.ResultDesc, "daraja_reconcile", nowUTC)
					return fErr
				})
			}
		} else {
			_ = db.Model(&Payment{}).Where("id = ? AND status = ?", p.ID, PaymentStatusPending).Updates(map[string]interface{}{
				"status":      PaymentStatusFailed,
				"result_code": vRes.ResultCode,
				"result_desc": vRes.ResultDesc,
			}).Error
		}
		unlock()
	}

	return nil
}

func isNairobiQuietHours(now time.Time) bool {
	h := now.In(getAppLocation()).Hour()
	return h >= 21 || h < 7
}

func nextNairobi0800UTC(now time.Time) time.Time {
	loc := getAppLocation()
	local := now.In(loc)
	targetDate := local
	if local.Hour() >= 21 {
		targetDate = local.AddDate(0, 0, 1)
	}
	return time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), 8, 0, 0, 0, loc).UTC()
}

func planRank(planKey string) int {
	switch strings.ToLower(strings.TrimSpace(planKey)) {
	case "starter":
		return 1
	case "growth":
		return 2
	case "clinic":
		return 3
	case "group":
		return 4
	default:
		return 0
	}
}

func subscriptionRenewalDueAt(sub Subscription) time.Time {
	if strings.EqualFold(sub.BillingInterval, BillingIntervalAnnual) && sub.AnnualPeriodEnd != nil {
		return sub.AnnualPeriodEnd.UTC()
	}
	return sub.PeriodEnd.UTC()
}

func isDarajaRenewalDueOnDate(sub Subscription, nowUTC time.Time) bool {
	// If deferred from quiet hours to NextRenewalAttemptAt, allow once that time arrives.
	if sub.NextRenewalAttemptAt != nil && !nowUTC.Before(sub.NextRenewalAttemptAt.UTC()) {
		return true
	}
	dueAt := subscriptionRenewalDueAt(sub)
	if dueAt.IsZero() {
		return false
	}
	loc := getAppLocation()
	nowDay := time.Date(nowUTC.In(loc).Year(), nowUTC.In(loc).Month(), nowUTC.In(loc).Day(), 0, 0, 0, 0, loc)
	dueDay := time.Date(dueAt.In(loc).Year(), dueAt.In(loc).Month(), dueAt.In(loc).Day(), 0, 0, 0, 0, loc)
	daysSinceDue := int(nowDay.Sub(dueDay).Hours() / 24)
	if daysSinceDue < 0 {
		// Pre-due unless exact timestamp already passed
		if !nowUTC.Before(dueAt) {
			daysSinceDue = 0
		} else {
			return false
		}
	}
	switch daysSinceDue {
	case 0, 1, 3, 5:
		return true
	default:
		return false
	}
}

// RunDarajaSubscriptionRenewals prompts STK Push renewals on the due date (+0) and retries on days +1, +3, +5 (max 3 attempts),
// respecting Africa/Nairobi 21:00-07:00 quiet hours (deferring to 08:00), idempotent per (subscription, period, attempt), skipping active Ratiba & already-paid subscriptions.
func RunDarajaSubscriptionRenewals(now time.Time, provider PaymentProvider) error {
	if db == nil || provider == nil {
		return nil
	}
	started := time.Now().UTC()
	attempted := 0
	nowUTC := now.UTC()
	loc := getAppLocation()
	todayStr := nowUTC.In(loc).Format("2006-01-02")

	var subs []Subscription
	if err := db.Where("provider = ? AND plan IN ? AND status IN ? AND renewal_attempts < 3 AND ratiba_active = ?",
		PaymentProviderDaraja,
		[]string{"starter", "growth", "clinic"},
		[]string{SubStatusActive, SubStatusPastDue},
		false,
	).Find(&subs).Error; err != nil {
		RecordJobRun("daraja_renewals", started, time.Now().UTC(), "error", "QUERY_FAILED", 0)
		return err
	}

	quietNow := isNairobiQuietHours(nowUTC)

	for _, sub := range subs {
		dueAt := subscriptionRenewalDueAt(sub)
		if dueAt.IsZero() {
			continue
		}
		// Stop when already paid past current due cycle
		if sub.PaidUntil != nil && sub.PaidUntil.After(nowUTC) && nowUTC.Before(dueAt) {
			continue
		}
		if !isDarajaRenewalDueOnDate(sub, nowUTC) {
			continue
		}
		// At most 1 attempt per calendar day
		if sub.LastRenewalAttemptAt != nil && sub.LastRenewalAttemptAt.In(loc).Format("2006-01-02") == todayStr {
			continue
		}

		// Quiet hours 21:00-07:00 Africa/Nairobi: schedule for 08:00 without sending STK push
		if quietNow {
			sched := nextNairobi0800UTC(nowUTC)
			_ = db.Model(&Subscription{}).Where("id = ?", sub.ID).Update("next_renewal_attempt_at", &sched).Error
			continue
		}

		attemptNum := sub.RenewalAttempts + 1
		idemKey := fmt.Sprintf("renew:sub:%d:period:%s:attempt:%d", sub.ID, dueAt.In(loc).Format("2006-01-02"), attemptNum)
		var existingPay Payment
		if err := db.Where("renewal_idempotency_key = ?", idemKey).First(&existingPay).Error; err == nil {
			continue
		}

		effPlan, verID, _ := EffectivePlanSnapshot(db, sub, nowUTC)
		targetInterval := sub.BillingInterval
		if sub.PendingBillingInterval == BillingIntervalAnnual {
			targetInterval = BillingIntervalAnnual
		} else if sub.PendingBillingInterval == BillingIntervalMonthly {
			targetInterval = BillingIntervalMonthly
		}
		amountKES := effPlan.MonthlyKES
		extraDocs := 0
		if targetInterval == BillingIntervalAnnual {
			amountKES = effPlan.AnnualKES
		} else {
			activeDocs := CountActiveDoctorsTx(db, sub.TenantID)
			if effPlan.IncludedDoctors > 0 && activeDocs > effPlan.IncludedDoctors && effPlan.ExtraDoctorKES != nil {
				extraDocs = activeDocs - effPlan.IncludedDoctors
				amountKES += extraDocs * (*effPlan.ExtraDoctorKES)
			}
		}
		if amountKES <= 0 {
			continue
		}

		var tenant Tenant
		if err := db.First(&tenant, sub.TenantID).Error; err != nil {
			continue
		}
		normPhone, pErr := NormalizeKenyanPhone(tenant.Phone)
		if pErr != nil {
			continue
		}

		idemCopy := idemKey
		payment := Payment{
			TenantID:              sub.TenantID,
			Provider:              PaymentProviderDaraja,
			Kind:                  PaymentKindPlan,
			Item:                  effPlan.Key,
			BillingInterval:       targetInterval,
			PriceVersionID:        verID,
			ExtraDoctors:          extraDocs,
			AmountKES:             amountKES,
			Status:                PaymentStatusPending,
			MaskedPhone:           MaskPhoneNumber(normPhone),
			RenewalIdempotencyKey: &idemCopy,
		}
		if err := db.Create(&payment).Error; err != nil {
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		initRes, err := provider.Initiate(ctx, InitiateCheckoutInput{
			Tenant:      tenant,
			Payment:     payment,
			Phone:       normPhone,
			Description: strings.Title(effPlan.Key) + " Renew",
		})
		cancel()

		attemptTime := nowUTC
		_ = db.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
			"renewal_attempts":        gorm.Expr("renewal_attempts + 1"),
			"last_renewal_attempt_at": &attemptTime,
			"next_renewal_attempt_at": nil,
		}).Error

		if err != nil {
			_ = db.Model(&Payment{}).Where("id = ?", payment.ID).Updates(map[string]interface{}{
				"status":      PaymentStatusFailed,
				"result_desc": err.Error(),
			}).Error
			continue
		}

		_ = db.Model(&Payment{}).Where("id = ?", payment.ID).Update("provider_ref", initRes.ProviderRef).Error
		attempted++
	}

	RecordJobRun("daraja_renewals", started, time.Now().UTC(), "ok", "", attempted)
	return nil
}

// RecordBillingMetricEventTx stores an anonymized billing funnel event (no personal data).
func RecordBillingMetricEventTx(tx *gorm.DB, tenantID uint, eventType, plan, detail string) error {
	if tx == nil || tenantID == 0 || strings.TrimSpace(eventType) == "" {
		return nil
	}
	return tx.Create(&BillingMetricEvent{
		TenantID:  tenantID,
		EventType: strings.TrimSpace(eventType),
		Plan:      strings.TrimSpace(plan),
		Detail:    strings.TrimSpace(detail),
	}).Error
}

// CountActiveDoctorsTx returns the number of active doctors for a tenant.
func CountActiveDoctorsTx(tx *gorm.DB, tenantID uint) int {
	if tx == nil || tenantID == 0 {
		return 0
	}
	var cnt int64
	_ = tx.Model(&Doctor{}).Where("tenant_id = ? AND active = ?", tenantID, true).Count(&cnt).Error
	return int(cnt)
}

// WholeMonthsRemaining computes whole months remaining until end (rounded up, min 1, max 12).
func WholeMonthsRemaining(end time.Time, now time.Time) int {
	if !end.After(now) {
		return 1
	}
	cur := now.UTC()
	months := 0
	for cur.Before(end.UTC()) && months < 12 {
		cur = cur.AddDate(0, 1, 0)
		months++
	}
	if months < 1 {
		months = 1
	}
	return months
}

type ExtraDoctorSummary struct {
	Plan             string `json:"plan"`
	BillingInterval  string `json:"billing_interval"`
	DoctorsUsed      int    `json:"doctors_used"`
	IncludedDoctors  int    `json:"included_doctors"`
	ExtraDoctors     int    `json:"extra_doctors"`
	ExtraDoctorKES   *int   `json:"extra_doctor_kes"`
	ExtraMonthlyKES  int    `json:"extra_monthly_kes"`
	CanAddWithoutPay bool   `json:"can_add_without_checkout"`
}

func ComputeExtraDoctorSummaryTx(tx *gorm.DB, tenantID uint, sub Subscription, now time.Time) ExtraDoctorSummary {
	used := CountActiveDoctorsTx(tx, tenantID)
	effPlan, _, _ := EffectivePlanSnapshot(tx, sub, now)
	included := effPlan.IncludedDoctors
	extra := 0
	if included > 0 && used > included {
		extra = used - included
	}
	monthlyExtraCost := 0
	if extra > 0 && effPlan.ExtraDoctorKES != nil {
		monthlyExtraCost = extra * (*effPlan.ExtraDoctorKES)
	}
	interval := strings.ToLower(strings.TrimSpace(sub.BillingInterval))
	if interval == "" {
		interval = BillingIntervalMonthly
	}
	return ExtraDoctorSummary{
		Plan:             strings.ToLower(strings.TrimSpace(sub.Plan)),
		BillingInterval:  interval,
		DoctorsUsed:      used,
		IncludedDoctors:  included,
		ExtraDoctors:     extra,
		ExtraDoctorKES:   effPlan.ExtraDoctorKES,
		ExtraMonthlyKES:  monthlyExtraCost,
		CanAddWithoutPay: interval != BillingIntervalAnnual || used < included+sub.LastExtraDoctorsBilled,
	}
}

type ExtraDoctorCheckResult struct {
	Allowed              bool   `json:"allowed"`
	Code                 string `json:"code,omitempty"`
	Message              string `json:"message,omitempty"`
	Plan                 string `json:"plan"`
	DoctorsUsed          int    `json:"doctors_used"`
	IncludedDoctors      int    `json:"included_doctors"`
	ExtraDoctorKES       *int   `json:"extra_doctor_kes,omitempty"`
	BillingInterval      string `json:"billing_interval"`
	RequiresConfirmation bool   `json:"requires_confirmation,omitempty"`
	RequiresCheckout     bool   `json:"requires_checkout,omitempty"`
	RemainingMonths      int    `json:"remaining_months,omitempty"`
	ProratedKES          int    `json:"prorated_kes,omitempty"`
}

// CheckExtraDoctorAdditionTx evaluates plan limits when adding or reactivating a doctor.
// Never blocks free/trial or group plans, and never affects booking availability.
func CheckExtraDoctorAdditionTx(tx *gorm.DB, tenantID uint, confirmExtra bool, extraPaymentID uint, now time.Time) (ExtraDoctorCheckResult, error) {
	sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
	if err != nil {
		return ExtraDoctorCheckResult{Allowed: true}, err
	}
	used := CountActiveDoctorsTx(tx, tenantID)
	planKey := strings.ToLower(strings.TrimSpace(sub.Plan))
	if planKey == "" || planKey == "free" || planKey == "group" {
		return ExtraDoctorCheckResult{Allowed: true, Plan: planKey, DoctorsUsed: used}, nil
	}

	effPlan, _, err := EffectivePlanSnapshot(tx, sub, now)
	if err != nil || effPlan.IncludedDoctors <= 0 {
		return ExtraDoctorCheckResult{Allowed: true, Plan: planKey, DoctorsUsed: used}, nil
	}

	if used < effPlan.IncludedDoctors {
		return ExtraDoctorCheckResult{
			Allowed:         true,
			Plan:            planKey,
			DoctorsUsed:     used,
			IncludedDoctors: effPlan.IncludedDoctors,
			ExtraDoctorKES:  effPlan.ExtraDoctorKES,
		}, nil
	}

	// Exceeds included_doctors
	if effPlan.ExtraDoctorKES == nil {
		_ = RecordBillingMetricEventTx(tx, tenantID, "limit_hit", planKey, ErrCodeUpgradeRequired)
		return ExtraDoctorCheckResult{
			Allowed:         false,
			Code:            ErrCodeUpgradeRequired,
			Message:         fmt.Sprintf("%s includes %d doctor(s). Upgrade to Growth to add more doctors.", strings.Title(planKey), effPlan.IncludedDoctors),
			Plan:            planKey,
			DoctorsUsed:     used,
			IncludedDoctors: effPlan.IncludedDoctors,
		}, nil
	}

	extraPerMo := *effPlan.ExtraDoctorKES
	interval := strings.ToLower(strings.TrimSpace(sub.BillingInterval))
	if interval == "" {
		interval = BillingIntervalMonthly
	}

	if interval == BillingIntervalAnnual {
		// Check if already covered by paid extra doctor seats
		if used < effPlan.IncludedDoctors+sub.LastExtraDoctorsBilled {
			return ExtraDoctorCheckResult{
				Allowed:         true,
				Plan:            planKey,
				BillingInterval: interval,
				DoctorsUsed:     used,
				IncludedDoctors: effPlan.IncludedDoctors,
				ExtraDoctorKES:  effPlan.ExtraDoctorKES,
			}, nil
		}
		termEnd := sub.PeriodEnd
		if sub.AnnualPeriodEnd != nil {
			termEnd = *sub.AnnualPeriodEnd
		} else if sub.PaidUntil != nil {
			termEnd = *sub.PaidUntil
		}
		remMonths := WholeMonthsRemaining(termEnd, now)
		proratedKES := extraPerMo * remMonths

		if extraPaymentID > 0 {
			var p Payment
			if err := tx.Where("id = ? AND tenant_id = ? AND kind = ? AND status = ?",
				extraPaymentID, tenantID, PaymentKindExtraDoctor, PaymentStatusSucceeded).First(&p).Error; err == nil && p.AmountKES >= proratedKES {
				return ExtraDoctorCheckResult{
					Allowed:         true,
					Plan:            planKey,
					BillingInterval: interval,
					DoctorsUsed:     used,
					IncludedDoctors: effPlan.IncludedDoctors,
					ExtraDoctorKES:  effPlan.ExtraDoctorKES,
					RemainingMonths: remMonths,
					ProratedKES:     proratedKES,
				}, nil
			}
		}

		return ExtraDoctorCheckResult{
			Allowed:              false,
			Code:                 ErrCodeExtraDoctorConfirm,
			Message:              fmt.Sprintf("Adding an extra doctor on your annual plan costs KES %d (KES %d/mo x %d remaining month(s)). Complete checkout to add this doctor.", proratedKES, extraPerMo, remMonths),
			Plan:                 planKey,
			BillingInterval:      interval,
			DoctorsUsed:          used,
			IncludedDoctors:      effPlan.IncludedDoctors,
			ExtraDoctorKES:       effPlan.ExtraDoctorKES,
			RequiresConfirmation: true,
			RequiresCheckout:     true,
			RemainingMonths:      remMonths,
			ProratedKES:          proratedKES,
		}, nil
	}

	// Monthly plan: confirm extra monthly line item at next renewal
	if !confirmExtra {
		return ExtraDoctorCheckResult{
			Allowed:              false,
			Code:                 ErrCodeExtraDoctorConfirm,
			Message:              fmt.Sprintf("Adding an extra doctor adds KES %d/month at your next renewal.", extraPerMo),
			Plan:                 planKey,
			BillingInterval:      interval,
			DoctorsUsed:          used,
			IncludedDoctors:      effPlan.IncludedDoctors,
			ExtraDoctorKES:       effPlan.ExtraDoctorKES,
			RequiresConfirmation: true,
			RequiresCheckout:     false,
		}, nil
	}

	return ExtraDoctorCheckResult{
		Allowed:         true,
		Plan:            planKey,
		BillingInterval: interval,
		DoctorsUsed:     used,
		IncludedDoctors: effPlan.IncludedDoctors,
		ExtraDoctorKES:  effPlan.ExtraDoctorKES,
	}, nil
}
