package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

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
		},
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

	return c.JSON(fiber.Map{
		"billing_enabled":  isBillingEnabled(),
		"vat_registered":   isVATRegistered(),
		"vat_rate":         getVATRate(),
		"daraja_enabled":   isDarajaEnabled(),
		"paystack_enabled": isPaystackEnabled(),
		"subscription":     sub,
		"plan":             sub.Plan,
		"status":           sub.Status,
		"balance":          netBal,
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
	Balance             int        `json:"balance"`
	GraceDebt           int        `json:"grace_debt"`
	PeriodEnd           *time.Time `json:"period_end,omitempty"`
	PastDueSince        *time.Time `json:"past_due_since,omitempty"`
	ExpiringSoonCredits int        `json:"expiring_soon_credits"`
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

		out = append(out, PlatformBillingTenantSummary{
			TenantID:            t.ID,
			Slug:                t.Slug,
			Name:                t.Name,
			Plan:                sub.Plan,
			Status:              sub.Status,
			Balance:             netBal,
			GraceDebt:           graceDebt,
			PeriodEnd:           pEnd,
			PastDueSince:        sub.PastDueSince,
			ExpiringSoonCredits: int(expCredits),
		})
	}

	return c.JSON(fiber.Map{
		"billing_enabled": isBillingEnabled(),
		"tenants":         out,
	})
}

type platformBillingAdjustRequest struct {
	Type     string `json:"type"`     // grant_credits | set_plan | extend_period
	Quantity int    `json:"quantity"` // credits count or days
	Plan     string `json:"plan"`     // starter | growth | clinic | group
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
			if err := tx.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
				"status":         SubStatusActive,
				"period_end":     newEnd,
				"paid_until":     &newEnd,
				"past_due_since": nil,
			}).Error; err != nil {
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

		default:
			return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, "type must be grant_credits, set_plan, or extend_period")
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
