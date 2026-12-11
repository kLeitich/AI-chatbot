package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// BillingWarningLadderItem represents an active 7/3/1-day expiry, past-due, or suspended warning (Part 6.3).
type BillingWarningLadderItem struct {
	Key          string `json:"key"`
	Threshold    string `json:"threshold"` // 7d | 3d | 1d | past_due | suspended
	Severity     string `json:"severity"`  // info | warning | danger | critical
	DaysLeft     int    `json:"days_left"`
	Title        string `json:"title"`
	Message      string `json:"message"`
	Consequences string `json:"consequences"`
}

const billingSuspensionConsequences = "After suspension you cannot cancel or reschedule appointments, message patients, run doctor-emergency notices or take online bookings; existing appointments stay; renewing restores everything immediately."

func computeBillingWarningLadder(tenantID uint, sub *Subscription, lotRem int, earliestExpiry *time.Time, now time.Time) []BillingWarningLadderItem {
	if !isBillingEnabled() || db == nil {
		return nil
	}
	nowUTC := now.UTC()
	var items []BillingWarningLadderItem

	if IsTenantDashboardReadOnly(tenantID) {
		items = append(items, BillingWarningLadderItem{
			Key:          fmt.Sprintf("ladder:suspended:%s", nowUTC.Format("2006-01-02")),
			Threshold:    "suspended",
			Severity:     "critical",
			DaysLeft:     0,
			Title:        "Clinic Account Suspended",
			Message:      "Your billing grace period has ended and clinic messaging/rescheduling is paused.",
			Consequences: billingSuspensionConsequences,
		})
		return items
	}

	if sub != nil && sub.Status == SubStatusPastDue && sub.PastDueSince != nil {
		elapsed := int(nowUTC.Sub(sub.PastDueSince.UTC()).Hours() / 24)
		daysLeft := PastDueGraceDays - elapsed
		if daysLeft < 0 {
			daysLeft = 0
		}
		items = append(items, BillingWarningLadderItem{
			Key:          fmt.Sprintf("ladder:past_due:%d", daysLeft),
			Threshold:    "past_due",
			Severity:     "danger",
			DaysLeft:     daysLeft,
			Title:        fmt.Sprintf("Payment Past Due (%d day(s) before suspension)", daysLeft),
			Message:      fmt.Sprintf("Subscription payment is overdue. Renew within %d day(s) to avoid suspension.", daysLeft),
			Consequences: billingSuspensionConsequences,
		})
	}

	checkExpiry := func(kind, label string, targetAt *time.Time) {
		if targetAt == nil || !targetAt.After(nowUTC) {
			return
		}
		hoursLeft := targetAt.Sub(nowUTC).Hours()
		daysLeft := int((hoursLeft + 23.999) / 24)
		var step string
		if daysLeft <= 1 {
			step = "1d"
		} else if daysLeft <= 3 {
			step = "3d"
		} else if daysLeft <= 7 {
			step = "7d"
		} else {
			return
		}
		items = append(items, BillingWarningLadderItem{
			Key:          fmt.Sprintf("ladder:%s:%s", kind, step),
			Threshold:    step,
			Severity:     "warning",
			DaysLeft:     daysLeft,
			Title:        fmt.Sprintf("%s expires in %d day(s)", label, daysLeft),
			Message:      fmt.Sprintf("Your %s ends in %d day(s). Renew now to prevent service interruption.", strings.ToLower(label), daysLeft),
			Consequences: billingSuspensionConsequences,
		})
	}

	if sub != nil && !sub.PeriodEnd.IsZero() {
		pe := sub.PeriodEnd
		checkExpiry("period", "Subscription period", &pe)
	}
	if sub != nil && sub.Status == SubStatusTrialing && sub.TrialEndsAt != nil {
		checkExpiry("trial", "Free trial", sub.TrialEndsAt)
	} else if lotRem > 0 && earliestExpiry != nil {
		checkExpiry("credits", "Credit pack balance", earliestExpiry)
	}
	return items
}

func isBillingSuspendedBlockedCommPath(path string) bool {
	p := strings.ToLower(path)
	return strings.Contains(p, "/decline") ||
		strings.Contains(p, "/confirm") ||
		strings.Contains(p, "/appointments/") ||
		strings.Contains(p, "/notifications") ||
		strings.Contains(p, "/notification-batches") ||
		strings.Contains(p, "/doctor-unavailability") ||
		strings.Contains(p, "/bulk-notice") ||
		strings.Contains(p, "/time-off")
}

// requireBillingActiveWrite enforces read-only mode on clinic dashboard mutations when billing status is suspended.
func requireBillingActiveWrite(c *fiber.Ctx) error {
	if !isBillingEnabled() {
		return c.Next()
	}
	method := strings.ToUpper(c.Method())
	if method == "GET" || method == "HEAD" || method == "OPTIONS" {
		return c.Next()
	}
	path := c.Path()
	if strings.Contains(path, "/billing/") || strings.HasSuffix(path, "/change-password") {
		return c.Next()
	}

	tenantID, _ := c.Locals("tenant_id").(uint)
	if IsTenantDashboardReadOnly(tenantID) {
		if isBillingSuspendedBlockedCommPath(path) {
			slug := strings.TrimSpace(c.Params("tenant"))
			if slug == "" {
				slug = "default"
			}
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"code":        ErrCodeBillingSuspended,
				"message":     "Clinic subscription is suspended. Cancel, reschedule, notification, emergency batch, bulk notice, and time-off actions are disabled until you renew in Billing.",
				"billing_url": fmt.Sprintf("/t/%s/admin/dashboard?tab=billing", slug),
			})
		}
		return sendError(c, fiber.StatusForbidden, ErrCodeTenantSuspended, "Clinic account is suspended due to non-payment. Dashboard is read-only until settled.")
	}
	return c.Next()
}

// getBillingCatalogHandler returns the single source of truth billing catalogue and enabled payment providers.
func getBillingCatalogHandler(c *fiber.Ctx) error {
	daraja := isDarajaEnabled()
	paystack := isPaystackEnabled()

	cardProvider := ""
	if paystack {
		cardProvider = PaymentProviderPaystack
	}
	mpesaProvider := ""
	if daraja {
		mpesaProvider = PaymentProviderDaraja
	} else if paystack {
		mpesaProvider = PaymentProviderPaystack
	}

	return c.JSON(fiber.Map{
		"billing_enabled":  isBillingEnabled(),
		"vat_registered":   isVATRegistered(),
		"vat_rate":         getVATRate(),
		"daraja_enabled":   daraja,
		"paystack_enabled": paystack,
		"payment_options": fiber.Map{
			"card":           paystack,
			"mpesa":          daraja || paystack,
			"card_provider":  cardProvider,
			"mpesa_provider": mpesaProvider,
		},
		"signup_grant": fiber.Map{
			"credits":       SignupGrantCredits,
			"expiry_months": SignupGrantExpiryMonths,
			"trial_days":    TrialPeriodDays,
		},
		"trial_days":             TrialPeriodDays,
		"grace_limit":            BookingGraceLimit,
		"alert_percents":         AlertRemainingPercents,
		"pack_expiry_alert_days": PackExpiryAlertDays,
		"past_due_grace_days":    PastDueGraceDays,
		"packs":                  CreditPackCatalog,
		"plans":                  BillingPlanCatalog,
	})
}

// getTenantBillingHandler returns current subscription, credit balance, lots, expiries, alerts, and usage ledger.
func getTenantBillingHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	now := time.Now().UTC()
	lotRem, graceDebt, netBal, sub, err := ComputeTenantBalanceTx(db, tenantID, now)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to compute billing balance")
	}

	var lots []CreditLot
	_ = db.Where("tenant_id = ?", tenantID).Order("expires_at ASC, id DESC").Find(&lots).Error

	windowEnd := now.AddDate(0, 0, PackExpiryAlertDays)
	var expiringSoon []CreditLot
	var earliestExpiry *time.Time
	for _, lot := range lots {
		if lot.QtyRemaining > 0 && lot.ExpiresAt.After(now) {
			if earliestExpiry == nil || lot.ExpiresAt.Before(*earliestExpiry) {
				tCopy := lot.ExpiresAt
				earliestExpiry = &tCopy
			}
			if !lot.ExpiresAt.After(windowEnd) {
				expiringSoon = append(expiringSoon, lot)
			}
		}
	}
	if expiringSoon == nil {
		expiringSoon = []CreditLot{}
	}

	var ledger []CreditLedger
	_ = db.Where("tenant_id = ?", tenantID).Order("created_at DESC, id DESC").Limit(100).Find(&ledger).Error

	var alerts []BillingAlert
	_ = db.Where("tenant_id = ? AND dismissed = ?", tenantID, false).Order("created_at DESC, id DESC").Find(&alerts).Error

	var invoiceCount int64
	db.Model(&Invoice{}).Where("tenant_id = ?", tenantID).Count(&invoiceCount)

	graceRemaining := BookingGraceLimit - graceDebt
	if graceRemaining < 0 {
		graceRemaining = 0
	}

	trialExpired := isFreeTrialExpired(sub, lotRem, now)
	trialActive := sub.Status == SubStatusTrialing && !trialExpired
	trialDaysRemaining := 0
	if !trialExpired && sub.TrialEndsAt != nil && sub.TrialEndsAt.After(now) {
		trialDaysRemaining = int(sub.TrialEndsAt.Sub(now).Hours()/24) + 1
	}

	warningLadder := computeBillingWarningLadder(tenantID, &sub, lotRem, earliestExpiry, now)

	return c.JSON(fiber.Map{
		"billing_enabled":      isBillingEnabled(),
		"vat_registered":       isVATRegistered(),
		"vat_rate":             getVATRate(),
		"daraja_enabled":       isDarajaEnabled(),
		"paystack_enabled":     isPaystackEnabled(),
		"subscription":         sub,
		"plan":                 sub.Plan,
		"status":               sub.Status,
		"is_suspended":         IsTenantDashboardReadOnly(tenantID),
		"warning_ladder":       warningLadder,
		"trial_ends_at":        sub.TrialEndsAt,
		"trial_active":         trialActive,
		"trial_expired":        trialExpired,
		"trial_days_remaining": trialDaysRemaining,
		"trial_days":           TrialPeriodDays,
		"balance":              netBal,
		"lot_remaining":    lotRem,
		"grace_debt":       graceDebt,
		"grace_limit":      BookingGraceLimit,
		"grace_remaining":  graceRemaining,
		"earliest_expiry":  earliestExpiry,
		"lots":             lots,
		"expiries":         expiringSoon,
		"alerts":           alerts,
		"ledger":           ledger,
		"invoices_count":   invoiceCount,
	})
}

func listTenantPaymentsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var payments []Payment
	if err := db.Where("tenant_id = ?", tenantID).Order("created_at DESC, id DESC").Find(&payments).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load payments")
	}
	return c.JSON(payments)
}

func listTenantInvoicesHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var invoices []Invoice
	if err := db.Where("tenant_id = ?", tenantID).Order("sequence_num DESC, id DESC").Find(&invoices).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load invoices")
	}
	for i := range invoices {
		invoices[i].HydrateLines()
	}
	return c.JSON(invoices)
}

func dismissBillingAlertHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	alertID, err := c.ParamsInt("id")
	if err != nil || alertID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid alert id")
	}
	res := db.Model(&BillingAlert{}).Where("id = ? AND tenant_id = ?", alertID, tenantID).Update("dismissed", true)
	if res.Error != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to dismiss alert")
	}
	return c.JSON(fiber.Map{"dismissed": true})
}

// Platform Billing Handlers (Read-Only + Single Adjust Route)

type PlatformBillingTenantSummary struct {
	TenantID            uint       `json:"tenant_id"`
	Slug                string     `json:"slug"`
	Name                string     `json:"name"`
	Plan                string     `json:"plan"`
	Status              string     `json:"status"`
	Provider            string     `json:"provider,omitempty"`
	ProviderRef         string     `json:"provider_ref,omitempty"`
	Balance             int        `json:"balance"`
	GraceDebt           int        `json:"grace_debt"`
	PeriodEnd           *time.Time `json:"period_end,omitempty"`
	TrialEndsAt         *time.Time `json:"trial_ends_at,omitempty"`
	PaidUntil           *time.Time `json:"paid_until,omitempty"`
	PastDueSince        *time.Time `json:"past_due_since,omitempty"`
	ExpiringSoonCredits int        `json:"expiring_soon_credits"`
	OnboardingCompleted bool       `json:"onboarding_completed"`
	WhatsappConnected   bool       `json:"whatsapp_connected"`
}

func listPlatformBillingPlansHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "read", "platform_billing_plans", 0, c.IP())

	var subs []Subscription
	_ = db.Find(&subs).Error

	counts := make(map[string]int)
	statusCounts := make(map[string]int)
	for _, s := range subs {
		p := strings.ToLower(strings.TrimSpace(s.Plan))
		if p == "" {
			p = "free"
		}
		counts[p]++
		statusCounts[s.Status]++
	}

	plansOut := make([]fiber.Map, 0, len(BillingPlanCatalog)+1)
	plansOut = append(plansOut, fiber.Map{
		"id":               "free",
		"name":             "7-Day Free Trial / Pay-as-you-go",
		"monthly_credits":  SignupGrantCredits,
		"price_kes":        0,
		"manual_only":      false,
		"trial_days":       TrialPeriodDays,
		"subscriber_count": counts["free"],
	})
	for _, pl := range BillingPlanCatalog {
		plansOut = append(plansOut, fiber.Map{
			"id":               pl.ID,
			"name":             pl.Name,
			"monthly_credits":  pl.MonthlyCredits,
			"price_kes":        pl.PriceKES,
			"manual_only":      pl.ManualOnly,
			"subscriber_count": counts[pl.ID],
		})
	}

	return c.JSON(fiber.Map{
		"billing_enabled": isBillingEnabled(),
		"trial_days":      TrialPeriodDays,
		"plans":           plansOut,
		"packs":           CreditPackCatalog,
		"status_counts":   statusCounts,
	})
}

func listPlatformBillingTenantsHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "read", "platform_billing_tenants", 0, c.IP())

	var tenants []Tenant
	if err := db.Order("created_at DESC").Find(&tenants).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load tenants")
	}

	now := time.Now().UTC()
	windowEnd := now.AddDate(0, 0, PackExpiryAlertDays)
	out := make([]PlatformBillingTenantSummary, 0, len(tenants))

	for _, t := range tenants {
		_, graceDebt, netBal, sub, err := ComputeTenantBalanceTx(db, t.ID, now)
		if err != nil {
			continue
		}
		var expCredits int64
		_ = db.Model(&CreditLot{}).
			Where("tenant_id = ? AND qty_remaining > 0 AND expires_at > ? AND expires_at <= ?", t.ID, now, windowEnd).
			Select("COALESCE(SUM(qty_remaining), 0)").
			Scan(&expCredits).Error

		var pEnd *time.Time
		if !sub.PeriodEnd.IsZero() {
			tCopy := sub.PeriodEnd
			pEnd = &tCopy
		}

		waConnected := t.ChatwootEnabled && strings.TrimSpace(t.ChatwootAPIToken) != "" && t.ChatwootInboxID > 0

		out = append(out, PlatformBillingTenantSummary{
			TenantID:            t.ID,
			Slug:                t.Slug,
			Name:                t.Name,
			Plan:                sub.Plan,
			Status:              sub.Status,
			Provider:            sub.Provider,
			ProviderRef:         sub.ProviderRef,
			Balance:             netBal,
			GraceDebt:           graceDebt,
			PeriodEnd:           pEnd,
			TrialEndsAt:         sub.TrialEndsAt,
			PaidUntil:           sub.PaidUntil,
			PastDueSince:        sub.PastDueSince,
			ExpiringSoonCredits: int(expCredits),
			OnboardingCompleted: t.OnboardingCompleted,
			WhatsappConnected:   waConnected,
		})
	}

	return c.JSON(fiber.Map{
		"billing_enabled": isBillingEnabled(),
		"trial_days":      TrialPeriodDays,
		"tenants":         out,
	})
}

type platformBillingAdjustRequest struct {
	Type     string `json:"type"`     // grant_credits | set_plan | extend_period | set_trial | set_status
	Quantity int    `json:"quantity"` // credits count or days
	Plan     string `json:"plan"`     // free | starter | growth | clinic | group
	Status   string `json:"status"`   // trialing | active | past_due | suspended | cancelled
	Reason   string `json:"reason"`   // required, min 10 chars
}

// platformBillingAdjustHandler is the ONLY write route on /platform.
func platformBillingAdjustHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	actorEmail, _ := c.Locals("email").(string)
	if actorEmail == "" {
		actorEmail = fmt.Sprintf("platform_admin:%d", actorID)
	}

	tidParam, err := c.ParamsInt("id")
	if err != nil || tidParam <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid tenant id")
	}
	tenantID := uint(tidParam)

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	var req platformBillingAdjustRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 10 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reason is required and must be at least 10 characters")
	}

	adjType := strings.ToLower(strings.TrimSpace(req.Type))
	now := time.Now().UTC()

	unlock := acquireTenantBillingLock(tenantID)
	defer unlock()

	var updatedSub Subscription
	var newBalance int

	txErr := db.Transaction(func(tx *gorm.DB) error {
		sub, err := EnsureTenantSubscriptionTx(tx, tenantID)
		if err != nil {
			return err
		}

		switch adjType {
		case "grant_credits":
			if req.Quantity <= 0 {
				return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "quantity must be greater than 0 for grant_credits")
			}
			idemKey := fmt.Sprintf("adjust:grant:%d:%d", tenantID, now.UnixNano())
			lot, err := GrantCreditsTx(tx, tenantID, LotSourceAdmin, req.Quantity, now.AddDate(1, 0, 0), idemKey, actorEmail, reason)
			if err != nil {
				return err
			}
			// Record explicit adjust audit entry linked via lot
			adjKey := fmt.Sprintf("adjust:note:%d:%d", tenantID, now.UnixNano())
			lotID := lot.ID
			_ = tx.Create(&CreditLedger{
				TenantID:       tenantID,
				EntryType:      LedgerTypeAdjust,
				Qty:            0,
				LotID:          &lotID,
				IdempotencyKey: adjKey,
				Actor:          actorEmail,
				Note:           fmt.Sprintf("Platform adjust (%s): %s", adjType, reason),
			}).Error

		case "set_plan":
			planObj, ok := FindBillingPlan(req.Plan)
			if !ok {
				return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "invalid plan; must be starter, growth, clinic, or group")
			}
			creditsToGrant := planObj.MonthlyCredits
			if planObj.ManualOnly && req.Quantity > 0 {
				creditsToGrant = req.Quantity
			} else if !planObj.ManualOnly && req.Quantity > 0 {
				creditsToGrant = req.Quantity
			}

			periodEnd := now.AddDate(0, 1, 0)
			if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
				"plan":           planObj.ID,
				"status":         SubStatusActive,
				"period_start":   now,
				"period_end":     periodEnd,
				"paid_until":     &periodEnd,
				"past_due_since": nil,
				"provider":       "manual",
			}).Error; err != nil {
				return err
			}

			if creditsToGrant > 0 {
				idemKey := fmt.Sprintf("adjust:plan:%d:%s:%d", tenantID, planObj.ID, now.UnixNano())
				if _, err := GrantCreditsTx(tx, tenantID, LotSourcePlan, creditsToGrant, periodEnd, idemKey, actorEmail, reason); err != nil {
					return err
				}
			}
			adjKey := fmt.Sprintf("adjust:set_plan:%d:%d", tenantID, now.UnixNano())
			_ = tx.Create(&CreditLedger{
				TenantID:       tenantID,
				EntryType:      LedgerTypeAdjust,
				Qty:            0,
				IdempotencyKey: adjKey,
				Actor:          actorEmail,
				Note:           fmt.Sprintf("Set plan to %s: %s", planObj.ID, reason),
			}).Error

		case "extend_period":
			if req.Quantity <= 0 {
				return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "quantity (days) must be greater than 0 for extend_period")
			}
			baseEnd := now
			if sub.PeriodEnd.After(now) {
				baseEnd = sub.PeriodEnd
			}
			newEnd := baseEnd.AddDate(0, 0, req.Quantity)
			updates := map[string]interface{}{
				"period_end":     newEnd,
				"paid_until":     &newEnd,
				"past_due_since": nil,
			}
			if sub.Status == SubStatusTrialing {
				updates["trial_ends_at"] = &newEnd
			} else {
				updates["status"] = SubStatusActive
			}
			if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(updates).Error; err != nil {
				return err
			}
			adjKey := fmt.Sprintf("adjust:extend:%d:%d", tenantID, now.UnixNano())
			_ = tx.Create(&CreditLedger{
				TenantID:       tenantID,
				EntryType:      LedgerTypeAdjust,
				Qty:            0,
				IdempotencyKey: adjKey,
				Actor:          actorEmail,
				Note:           fmt.Sprintf("Extended period by %d days: %s", req.Quantity, reason),
			}).Error

		case "set_trial":
			days := req.Quantity
			if days <= 0 {
				days = TrialPeriodDays
			}
			trialEnd := now.AddDate(0, 0, days)
			if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
				"plan":           "free",
				"status":         SubStatusTrialing,
				"period_start":   now,
				"period_end":     trialEnd,
				"trial_ends_at":  &trialEnd,
				"past_due_since": nil,
				"provider":       "trial",
			}).Error; err != nil {
				return err
			}
			// Ensure a depleted tenant granted a fresh trial gets SignupGrantCredits (5) if remaining is 0.
			if rem, remErr := activeLotRemainingTx(tx, tenantID, now); remErr == nil && rem <= 0 {
				grantKey := fmt.Sprintf("adjust:trial:grant:%d:%d", tenantID, now.UnixNano())
				_, _ = GrantCreditsTx(tx, tenantID, LotSourceSignup, SignupGrantCredits, now.AddDate(0, SignupGrantExpiryMonths, 0), grantKey, actorEmail, fmt.Sprintf("Granted %d trial credits on trial reset", SignupGrantCredits))
			}
			adjKey := fmt.Sprintf("adjust:trial:%d:%d", tenantID, now.UnixNano())
			_ = tx.Create(&CreditLedger{
				TenantID:       tenantID,
				EntryType:      LedgerTypeAdjust,
				Qty:            0,
				IdempotencyKey: adjKey,
				Actor:          actorEmail,
				Note:           fmt.Sprintf("Granted %d-day trial: %s", days, reason),
			}).Error

		case "set_status":
			targetStatus := strings.ToLower(strings.TrimSpace(req.Status))
			switch targetStatus {
			case SubStatusTrialing, SubStatusActive, SubStatusPastDue, SubStatusSuspended, SubStatusCancelled:
			default:
				return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "status must be trialing, active, past_due, suspended, or cancelled")
			}
			updates := map[string]interface{}{
				"status": targetStatus,
			}
			if targetStatus == SubStatusPastDue {
				pd := now
				updates["past_due_since"] = &pd
			} else if targetStatus == SubStatusActive || targetStatus == SubStatusTrialing {
				updates["past_due_since"] = nil
			}
			if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(updates).Error; err != nil {
				return err
			}
			adjKey := fmt.Sprintf("adjust:status:%d:%d", tenantID, now.UnixNano())
			_ = tx.Create(&CreditLedger{
				TenantID:       tenantID,
				EntryType:      LedgerTypeAdjust,
				Qty:            0,
				IdempotencyKey: adjKey,
				Actor:          actorEmail,
				Note:           fmt.Sprintf("Set subscription status to %s: %s", targetStatus, reason),
			}).Error

		default:
			return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "type must be grant_credits, set_plan, extend_period, set_trial, or set_status")
		}

		_, _, newBalance, updatedSub, err = ComputeTenantBalanceTx(tx, tenantID, now)
		return err
	})

	if txErr != nil {
		return txErr
	}

	recordAuditLog(actorID, actorRole, tenantID, "adjust", "billing", tenantID, c.IP())

	return c.JSON(fiber.Map{
		"tenant_id":    tenantID,
		"type":         adjType,
		"subscription": updatedSub,
		"balance":      newBalance,
		"reason":       reason,
	})
}
