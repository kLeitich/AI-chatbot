package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

var (
	darajaPollMu   sync.Mutex
	darajaPollLast = map[uint]time.Time{}
)

func shouldPollDarajaPayment(paymentID uint, now time.Time) bool {
	darajaPollMu.Lock()
	defer darajaPollMu.Unlock()
	if last, ok := darajaPollLast[paymentID]; ok && now.Sub(last) < 5*time.Second {
		return false
	}
	if len(darajaPollLast) > 2000 {
		cutoff := now.Add(-5 * time.Minute)
		for k, ts := range darajaPollLast {
			if ts.Before(cutoff) {
				delete(darajaPollLast, k)
			}
		}
	}
	darajaPollLast[paymentID] = now
	return true
}

func verifyDarajaCallbackToken(c *fiber.Ctx) bool {
	expected := strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_TOKEN"))
	provided := strings.TrimSpace(c.Params("token"))
	if expected == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

type mpesaCheckoutRequest struct {
	Kind            string `json:"kind"`                       // pack | plan | extra_doctor
	Item            string `json:"item"`                       // e.g. pack_20 | starter | extra_doctor
	BillingInterval string `json:"billing_interval,omitempty"` // monthly | annual
	ExtraDoctors    int    `json:"extra_doctors,omitempty"`    // count of extra doctors (default 1)
	Phone           string `json:"phone"`                      // e.g. 0712345678 | 254712345678
}

// initiateMpesaCheckoutHandler triggers an M-Pesa Express STK Push checkout for a credit pack, plan, or extra doctor proration.
func initiateMpesaCheckoutHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isDarajaEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "M-Pesa Daraja payments are not enabled")
	}

	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req mpesaCheckoutRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	item := strings.ToLower(strings.TrimSpace(req.Item))
	interval := strings.ToLower(strings.TrimSpace(req.BillingInterval))
	if interval == "" {
		interval = BillingIntervalMonthly
	}

	normPhone, err := NormalizeKenyanPhone(req.Phone)
	if err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, err.Error())
	}

	now := billingNow()
	pb, _ := GetActivePriceBookTx(db, now)
	sub, _ := EnsureTenantSubscriptionTx(db, tenantID)

	var amountKES int
	var desc string
	var priceVersionID uint
	var extraDoctors int
	var extraMonths int

	switch kind {
	case PaymentKindPack:
		pack, ok := FindPackInPriceBook(pb.Data, item)
		if !ok {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid credit pack item")
		}
		packName := pack.Name
		if packName == "" {
			packName = pack.Key
		}
		amountKES = pack.PriceKES
		desc = packName
		priceVersionID = pb.ID
	case PaymentKindPlan:
		if interval != BillingIntervalMonthly && interval != BillingIntervalAnnual {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "billing_interval must be 'monthly' or 'annual'")
		}
		plan, ok := FindPlanInPriceBook(pb.Data, item)
		if !ok {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid or manual-only billing plan")
		}
		priceVersionID = pb.ID
		if strings.EqualFold(sub.Plan, plan.Key) && sub.PriceVersionID > 0 && sub.SnapshotMonthlyKES > 0 && sub.Status != SubStatusTrialing {
			pendingDue := sub.PendingPriceVersionID != nil && sub.PendingPriceEffectiveAt != nil && !now.Before(*sub.PendingPriceEffectiveAt)
			if !pendingDue {
				plan, priceVersionID, _ = EffectivePlanSnapshot(db, sub, now)
			}
		}
		// Enforce monthly->annual switch timing if currently active on same paid monthly plan
		if interval == BillingIntervalAnnual &&
			strings.EqualFold(sub.Plan, plan.Key) &&
			sub.Status == SubStatusActive &&
			strings.EqualFold(sub.BillingInterval, BillingIntervalMonthly) &&
			!sub.PeriodEnd.IsZero() &&
			sub.PeriodEnd.Sub(now) > 3*24*time.Hour {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "monthly plans can only switch to annual at renewal or within 3 days before renewal")
		}

		planName := plan.Name
		if planName == "" {
			planName = strings.Title(plan.Key)
		}
		if interval == BillingIntervalAnnual {
			amountKES = plan.AnnualKES
			desc = planName + " Annual Plan"
		} else {
			amountKES = plan.MonthlyKES
			activeDocs := CountActiveDoctorsTx(db, tenantID)
			if plan.IncludedDoctors > 0 && activeDocs > plan.IncludedDoctors && plan.ExtraDoctorKES != nil {
				extraDoctors = activeDocs - plan.IncludedDoctors
				amountKES += extraDoctors * (*plan.ExtraDoctorKES)
			}
			desc = planName + " Plan"
		}
	case PaymentKindExtraDoctor:
		if strings.ToLower(strings.TrimSpace(sub.Plan)) == "" || sub.Plan == "free" || sub.Plan == "group" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "active paid plan required for extra doctor checkout")
		}
		effPlan, verID, _ := EffectivePlanSnapshot(db, sub, now)
		if effPlan.ExtraDoctorKES == nil || *effPlan.ExtraDoctorKES <= 0 {
			return sendError(c, fiber.StatusForbidden, ErrCodeUpgradeRequired, "Your current plan does not support extra doctors; upgrade to Growth.")
		}
		qty := req.ExtraDoctors
		if qty <= 0 {
			qty = 1
		}
		termEnd := sub.PeriodEnd
		if sub.AnnualPeriodEnd != nil {
			termEnd = *sub.AnnualPeriodEnd
		} else if sub.PaidUntil != nil {
			termEnd = *sub.PaidUntil
		}
		months := WholeMonthsRemaining(termEnd, now)
		extraDoctors = qty
		extraMonths = months
		amountKES = (*effPlan.ExtraDoctorKES) * qty * months
		priceVersionID = verID
		item = "extra_doctor"
		desc = fmt.Sprintf("Extra doctor (%d mo)", months)
	default:
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "kind must be 'pack', 'plan', or 'extra_doctor'")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	masked := MaskPhoneNumber(normPhone)
	payment := Payment{
		TenantID:        tenantID,
		Provider:        PaymentProviderDaraja,
		Kind:            kind,
		Item:            item,
		BillingInterval: interval,
		PriceVersionID:  priceVersionID,
		ExtraDoctors:    extraDoctors,
		ExtraMonths:     extraMonths,
		AmountKES:       amountKES,
		Status:          PaymentStatusPending,
		MaskedPhone:     masked,
	}
	if err := db.Create(&payment).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create payment record")
	}

	provider := getDarajaProvider()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	initRes, err := provider.Initiate(ctx, InitiateCheckoutInput{
		Tenant:      tenant,
		Payment:     payment,
		Phone:       normPhone,
		Description: desc,
	})
	if err != nil {
		_ = db.Model(&Payment{}).Where("id = ?", payment.ID).Updates(map[string]interface{}{
			"status":      PaymentStatusFailed,
			"result_desc": err.Error(),
		}).Error
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Failed to initiate M-Pesa STK Push: %v", err))
	}

	_ = db.Model(&Payment{}).Where("id = ?", payment.ID).Update("provider_ref", initRes.ProviderRef).Error

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"payment_id":          payment.ID,
		"status":              PaymentStatusPending,
		"provider":            PaymentProviderDaraja,
		"checkout_request_id": initRes.ProviderRef,
		"masked_phone":        masked,
		"amount_kes":          amountKES,
		"message":             initRes.CustomerMessage,
	})
}

func applyDarajaConfirmedOutcomeLocked(
	payment *Payment,
	vRes VerifyPaymentResult,
	evReceipt string,
	evResultCode string,
	evAmt int,
	evHasAmt bool,
	source string,
	ip string,
	now time.Time,
) error {
	expectedAmountKES, okPrice := lookupCatalogPriceKES(payment.Kind, payment.Item)
	if !okPrice {
		expectedAmountKES = payment.AmountKES
	}

	if vRes.Status == PaymentStatusFailed {
		return db.Model(&Payment{}).Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).Updates(map[string]interface{}{
			"status":      PaymentStatusFailed,
			"result_code": vRes.ResultCode,
			"result_desc": vRes.ResultDesc,
		}).Error
	}

	if vRes.Status != PaymentStatusSucceeded {
		return nil
	}

	if (evHasAmt && evAmt != expectedAmountKES) ||
		(vRes.HasAmount && vRes.AmountKES != expectedAmountKES) ||
		payment.AmountKES != expectedAmountKES {
		gotAmt := evAmt
		if !evHasAmt {
			gotAmt = payment.AmountKES
		}
		if vRes.HasAmount {
			gotAmt = vRes.AmountKES
		}
		resCode := strings.TrimSpace(evResultCode)
		if resCode == "" {
			resCode = vRes.ResultCode
		}
		err := db.Model(&Payment{}).Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).Updates(map[string]interface{}{
			"status":      PaymentStatusAmountMismatch,
			"result_code": resCode,
			"result_desc": fmt.Sprintf("Amount mismatch: expected %d KES, got %d KES", expectedAmountKES, gotAmt),
		}).Error
		recordAuditLog(0, source, payment.TenantID, "amount_mismatch", "payment", payment.ID, ip)
		return err
	}

	receipt := strings.TrimSpace(evReceipt)
	if receipt == "" {
		receipt = strings.TrimSpace(vRes.ReceiptNumber)
	}
	if receipt == "" {
		receipt = "STK-" + payment.ProviderRef
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var existingEv BillingEvent
		evID := payment.ProviderRef + ":" + receipt
		if err := tx.Where("provider = ? AND event_id = ?", PaymentProviderDaraja, evID).First(&existingEv).Error; err == nil {
			return nil
		}
		if err := tx.Create(&BillingEvent{
			Provider:    PaymentProviderDaraja,
			EventID:     evID,
			ProcessedAt: now,
		}).Error; err != nil {
			return nil // duplicate event_id
		}
		_, _, fErr := FulfillSucceededPaymentTx(tx, payment.ID, receipt, vRes.ResultDesc, source, now)
		return fErr
	})
}

// getTenantPaymentStatusHandler allows frontend polling for a tenant-scoped payment.
// For pending M-Pesa Daraja payments older than 6 seconds, it opportunistically checks STK Push Query
// (debounced per payment) so delayed or unreachable callbacks still resolve promptly.
func getTenantPaymentStatusHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	pid, err := c.ParamsInt("id")
	if err != nil || pid <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid payment id")
	}

	var p Payment
	if err := db.Where("id = ? AND tenant_id = ?", pid, tenantID).First(&p).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "payment not found")
	}

	now := time.Now().UTC()
	if p.Status == PaymentStatusPending &&
		p.Provider == PaymentProviderDaraja &&
		strings.TrimSpace(p.ProviderRef) != "" &&
		isDarajaEnabled() &&
		now.Sub(p.CreatedAt) >= 6*time.Second &&
		shouldPollDarajaPayment(p.ID, now) {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		vRes, vErr := getDarajaProvider().Verify(ctx, p.ProviderRef)
		cancel()

		if vErr == nil && vRes.Status != PaymentStatusPending {
			unlock := acquireTenantBillingLock(p.TenantID)
			var latest Payment
			if err := db.Where("id = ? AND tenant_id = ?", p.ID, p.TenantID).First(&latest).Error; err == nil && latest.Status == PaymentStatusPending {
				if err := applyDarajaConfirmedOutcomeLocked(&latest, vRes, "", "", 0, false, "daraja_poll", c.IP(), now); err != nil {
					log.Printf("[DARAJA POLL] Failed updating payment=%d: %v", latest.ID, err)
				}
			}
			unlock()
			_ = db.Where("id = ? AND tenant_id = ?", pid, tenantID).First(&p).Error
		}
	}

	return c.JSON(p)
}

// darajaSTKCallbackHandler handles Safaricom STK Push callbacks with constant-time token verification and mandatory STK Query confirmation.
func darajaSTKCallbackHandler(c *fiber.Ctx) error {
	if !verifyDarajaCallbackToken(c) {
		return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "invalid callback token")
	}

	provider := getDarajaProvider()
	ev, err := provider.HandleCallback(c.Body())
	if err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, err.Error())
	}

	acceptResp := fiber.Map{
		"ResultCode": 0,
		"ResultDesc": "Accepted",
	}

	var payment Payment
	if err := db.Where("provider = ? AND provider_ref = ?", PaymentProviderDaraja, ev.ProviderRef).
		First(&payment).Error; err != nil {
		log.Printf("[DARAJA STK] Callback received for unknown CheckoutRequestID=%s; ignoring", ev.ProviderRef)
		return c.JSON(acceptResp)
	}

	if payment.Status != PaymentStatusPending {
		return c.JSON(acceptResp) // Idempotent replay
	}

	if ev.ReceiptNumber != "" {
		var dupReceipt Payment
		if err := db.Where("receipt_number = ?", ev.ReceiptNumber).First(&dupReceipt).Error; err == nil {
			return c.JSON(acceptResp)
		}
	}

	// Never credit from callback alone — confirm transaction directly via STK Push Query
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	vRes, vErr := provider.Verify(ctx, ev.ProviderRef)
	cancel()

	// Production race guard: callback can arrive milliseconds before Safaricom STK Query settles (500.001.1001).
	if vErr == nil && vRes.Status == PaymentStatusPending && ev.Success {
		time.Sleep(1200 * time.Millisecond)
		rCtx, rCancel := context.WithTimeout(context.Background(), 6*time.Second)
		vRes, vErr = provider.Verify(rCtx, ev.ProviderRef)
		rCancel()
	}

	unlock := acquireTenantBillingLock(payment.TenantID)
	defer unlock()

	// Re-fetch under lock
	if err := db.First(&payment, payment.ID).Error; err != nil || payment.Status != PaymentStatusPending {
		return c.JSON(acceptResp)
	}

	// Check whether callback & STK Query agree on failure/success
	if vErr != nil {
		log.Printf("[DARAJA STK] STK Query error for payment=%d (%s): %v", payment.ID, ev.ProviderRef, vErr)
		return c.JSON(acceptResp)
	}

	if vRes.Status == PaymentStatusFailed {
		_ = applyDarajaConfirmedOutcomeLocked(&payment, vRes, ev.ReceiptNumber, ev.ResultCode, ev.AmountKES, ev.HasAmount, "daraja_webhook", c.IP(), time.Now().UTC())
		return c.JSON(acceptResp)
	}

	if !ev.Success {
		// Callback reported non-zero ResultCode and STK Query did not mark succeeded
		_, friendlyDesc := mapDarajaResultCode(ev.ResultCode, ev.ResultDesc)
		_ = db.Model(&Payment{}).Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).Updates(map[string]interface{}{
			"status":      PaymentStatusFailed,
			"result_code": ev.ResultCode,
			"result_desc": friendlyDesc,
		}).Error
		return c.JSON(acceptResp)
	}

	if vRes.Status != PaymentStatusSucceeded {
		// STK Query still reports pending while callback claimed 0 -> disagreeing, do NOT credit
		log.Printf("[DARAJA STK] STK Query status=%s disagrees with callback ResultCode=0 for payment=%d", vRes.Status, payment.ID)
		return c.JSON(acceptResp)
	}

	if err := applyDarajaConfirmedOutcomeLocked(&payment, vRes, ev.ReceiptNumber, ev.ResultCode, ev.AmountKES, ev.HasAmount, "daraja_webhook", c.IP(), time.Now().UTC()); err != nil {
		log.Printf("[DARAJA STK ERROR] Failed to fulfill payment=%d: %v", payment.ID, err)
	}

	return c.JSON(acceptResp)
}

func lookupCatalogPriceKES(kind, item string) (int, bool) {
	switch kind {
	case PaymentKindPack:
		if p, ok := FindCreditPack(item); ok {
			return p.PriceKES, true
		}
	case PaymentKindPlan:
		if pl, ok := FindBillingPlan(item); ok && !pl.ManualOnly {
			return pl.PriceKES, true
		}
	}
	return 0, false
}

// Optional C2B Paybill Handlers (behind DARAJA_C2B_ENABLED)

func registerDarajaC2BHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isDarajaEnabled() || !isDarajaC2BEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "Daraja C2B fallback is not enabled")
	}
	provider := getDarajaProvider()
	token := strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_TOKEN"))
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_BASE_URL")), "/")
	confURL := fmt.Sprintf("%s%s%s", base, darajaC2BConfirmationPath, token)
	valURL := fmt.Sprintf("%s%s%s", base, darajaC2BValidationPath, token)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := provider.RegisterC2BUrls(ctx, confURL, valURL); err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, err.Error())
	}
	return c.JSON(fiber.Map{"registered": true})
}

type darajaC2BPayload struct {
	TransactionType   string      `json:"TransactionType"`
	TransID           string      `json:"TransID"`
	TransTime         string      `json:"TransTime"`
	TransAmount       interface{} `json:"TransAmount"`
	BusinessShortCode string      `json:"BusinessShortCode"`
	BillRefNumber     string      `json:"BillRefNumber"`
	MSISDN            string      `json:"MSISDN"`
}

func darajaC2BValidationHandler(c *fiber.Ctx) error {
	if !isDarajaC2BEnabled() {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "C2B disabled")
	}
	if !verifyDarajaCallbackToken(c) {
		return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "invalid callback token")
	}
	var payload darajaC2BPayload
	if err := json.Unmarshal(c.Body(), &payload); err != nil {
		return c.JSON(fiber.Map{"ResultCode": 1, "ResultDesc": "Rejected invalid payload"})
	}
	amt, ok := parseIntAmount(payload.TransAmount)
	if !ok || amt <= 0 {
		return c.JSON(fiber.Map{"ResultCode": 1, "ResultDesc": "Rejected invalid amount"})
	}
	return c.JSON(fiber.Map{"ResultCode": 0, "ResultDesc": "Accepted"})
}

func darajaC2BConfirmationHandler(c *fiber.Ctx) error {
	if !isDarajaC2BEnabled() {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "C2B disabled")
	}
	if !verifyDarajaCallbackToken(c) {
		return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "invalid callback token")
	}
	var payload darajaC2BPayload
	if err := json.Unmarshal(c.Body(), &payload); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid C2B confirmation body")
	}
	transID := strings.TrimSpace(payload.TransID)
	if transID == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing TransID")
	}

	amt, _ := parseIntAmount(payload.TransAmount)
	billRef := strings.TrimSpace(payload.BillRefNumber)
	maskedPhone := MaskPhoneNumber(payload.MSISDN)
	acceptResp := fiber.Map{"ResultCode": 0, "ResultDesc": "Success"}

	// Replay idempotency on BillingEvent / TransID
	var existingEv BillingEvent
	if err := db.Where("provider = ? AND event_id = ?", "mpesa_c2b", transID).First(&existingEv).Error; err == nil {
		return c.JSON(acceptResp)
	}

	// Match BillRefNumber against tenant slug or invoice number
	var matchedTenant *Tenant
	var inv Invoice
	if billRef != "" {
		var t Tenant
		if err := db.Where("LOWER(slug) = LOWER(?)", billRef).First(&t).Error; err == nil {
			matchedTenant = &t
		} else if err := db.Where("LOWER(invoice_number) = LOWER(?)", billRef).First(&inv).Error; err == nil {
			if err := db.First(&t, inv.TenantID).Error; err == nil {
				matchedTenant = &t
			}
		}
	}

	now := time.Now().UTC()
	if matchedTenant != nil && amt > 0 {
		// Allocate payment and grant matching pack if amount equals pack price, else grant proportional/exact credits?
		// Check exact pack match first; if not exact pack match, record unallocated if invalid amount, or match pack!
		var matchedPack *CreditPack
		for i := range CreditPackCatalog {
			if CreditPackCatalog[i].PriceKES == amt {
				matchedPack = &CreditPackCatalog[i]
				break
			}
		}
		if matchedPack != nil {
			unlock := acquireTenantBillingLock(matchedTenant.ID)
			_ = db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&BillingEvent{Provider: "mpesa_c2b", EventID: transID, ProcessedAt: now}).Error; err != nil {
					return nil
				}
				p := Payment{
					TenantID:    matchedTenant.ID,
					Provider:    PaymentProviderDaraja,
					Kind:        PaymentKindPack,
					Item:        matchedPack.ID,
					AmountKES:   amt,
					Status:      PaymentStatusPending,
					ProviderRef: transID,
					MaskedPhone: maskedPhone,
				}
				if err := tx.Create(&p).Error; err != nil {
					return err
				}
				_, _, fErr := FulfillSucceededPaymentTx(tx, p.ID, transID, "C2B Paybill Payment", "daraja_c2b", now)
				return fErr
			})
			unlock()
			return c.JSON(acceptResp)
		}
	}

	// Unmatched Paybill payment -> store in unallocated list visible only to platform admin
	_ = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&BillingEvent{Provider: "mpesa_c2b", EventID: transID, ProcessedAt: now}).Error; err != nil {
			return nil
		}
		u := UnallocatedPayment{
			Provider:      PaymentProviderDaraja,
			TransID:       transID,
			BillRefNumber: billRef,
			AmountKES:     amt,
			MaskedPhone:   maskedPhone,
			Status:        "unallocated",
		}
		if matchedTenant != nil {
			idCopy := matchedTenant.ID
			u.AllocatedTenantID = &idCopy
		}
		return tx.Create(&u).Error
	})

	return c.JSON(acceptResp)
}

// initiateDarajaRatibaHandler sets up a Ratiba standing order if enabled and supported by shortcode, falling back to STK renewals if rejected.
func initiateDarajaRatibaHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isDarajaEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "M-Pesa Daraja is not enabled")
	}
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req struct {
		Plan  string `json:"plan"`
		Phone string `json:"phone"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	plan, okPlan := FindBillingPlan(req.Plan)
	if !okPlan || plan.ManualOnly {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid recurring plan")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	if !isDarajaRatibaEnabled() {
		return c.JSON(fiber.Map{
			"ratiba_enabled": false,
			"fallback":       "stk_renewal",
			"message":        "Ratiba disabled; monthly STK Push prompts will be sent before and on due date.",
		})
	}

	token := strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_TOKEN"))
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_BASE_URL")), "/")
	cbURL := fmt.Sprintf("%s%s%s", base, darajaExpressCallbackPath, token)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := getDarajaProvider().InitiateRatibaStandingOrder(ctx, tenant, plan, req.Phone, cbURL)
	if err != nil {
		// Fall back to STK push renewals seamlessly
		_ = db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Update("ratiba_active", false).Error
		return c.JSON(fiber.Map{
			"ratiba_enabled": false,
			"fallback":       "stk_renewal",
			"message":        "Standing order not enabled for shortcode; falling back to STK Push monthly renewals.",
		})
	}

	_ = db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Update("ratiba_active", true).Error
	return c.JSON(fiber.Map{
		"ratiba_enabled": true,
		"plan":           plan.ID,
		"message":        "Ratiba standing order prompt sent to your phone.",
	})
}

// Platform Read-Only Payment & Unallocated Views (support B3 amount_mismatch & B5 unallocated list)

func listPlatformBillingPaymentsHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "read", "platform_billing_payments", 0, c.IP())

	query := db.Model(&Payment{})
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if tParam := strings.TrimSpace(c.Query("tenant_id")); tParam != "" {
		if tid, err := strconv.ParseUint(tParam, 10, 64); err == nil && tid > 0 {
			query = query.Where("tenant_id = ?", uint(tid))
		}
	}

	var payments []Payment
	if err := query.Order("created_at DESC, id DESC").Limit(200).Find(&payments).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load payments")
	}
	return c.JSON(payments)
}

func listPlatformUnallocatedPaymentsHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	defer recordAuditLog(actorID, actorRole, 0, "read", "platform_unallocated_payments", 0, c.IP())

	var list []UnallocatedPayment
	if err := db.Order("created_at DESC, id DESC").Limit(200).Find(&list).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load unallocated payments")
	}
	return c.JSON(list)
}
