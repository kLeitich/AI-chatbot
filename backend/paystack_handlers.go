package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type paystackCheckoutRequest struct {
	Kind            string `json:"kind"`                       // pack | plan | extra_doctor
	Item            string `json:"item"`                       // pack_20 | starter | extra_doctor
	BillingInterval string `json:"billing_interval,omitempty"` // monthly | annual
	ExtraDoctors    int    `json:"extra_doctors,omitempty"`
	Channel         string `json:"channel,omitempty"`          // card | mobile_money | ""
	Email           string `json:"email,omitempty"`
}

type paystackWebhookEnvelope struct {
	Event string `json:"event"`
	Data  struct {
		ID               interface{} `json:"id"`
		Reference        string      `json:"reference"`
		Amount           int         `json:"amount"`
		Currency         string      `json:"currency"`
		Status           string      `json:"status"`
		GatewayResponse  string      `json:"gateway_response"`
		Paid             bool        `json:"paid"`
		InvoiceCode      string      `json:"invoice_code"`
		SubscriptionCode string      `json:"subscription_code"`
		EmailToken       string      `json:"email_token"`
		Plan             interface{} `json:"plan"`
		Metadata         struct {
			TenantID interface{} `json:"tenant_id"`
			Item     string      `json:"item"`
			Kind     string      `json:"kind"`
		} `json:"metadata"`
		Customer *struct {
			CustomerCode string `json:"customer_code"`
			Email        string `json:"email"`
		} `json:"customer"`
		Subscription *struct {
			SubscriptionCode string `json:"subscription_code"`
			EmailToken       string `json:"email_token"`
		} `json:"subscription"`
		Transaction *struct {
			Reference string `json:"reference"`
			Amount    int    `json:"amount"`
			Currency  string `json:"currency"`
		} `json:"transaction"`
	} `json:"data"`
}

func generatePaystackReference(tenantID uint) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("psk_%d_%d_%s", tenantID, time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

// initiatePaystackCheckoutHandler creates a pending Payment and returns a Paystack authorization URL.
// Enforces provider routing: cards always use Paystack; Paystack M-Pesa packs apply when Daraja is disabled; recurring plans are card-only.
func initiatePaystackCheckoutHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isPaystackEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "Paystack payments are not enabled")
	}

	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req paystackCheckoutRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	item := strings.ToLower(strings.TrimSpace(req.Item))
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	interval := strings.ToLower(strings.TrimSpace(req.BillingInterval))
	if interval == "" {
		interval = BillingIntervalMonthly
	}

	now := billingNow()
	pb, _ := GetActivePriceBookTx(db, now)
	sub, _ := EnsureTenantSubscriptionTx(db, tenantID)

	var amountKES int
	var desc string
	var channels []string
	var planCode string
	var priceVersionID uint
	var extraDoctors int
	var extraMonths int

	provider := getPaystackProvider()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	switch kind {
	case PaymentKindPack:
		pack, okPack := FindPackInPriceBook(pb.Data, item)
		if !okPack {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid credit pack item")
		}
		packName := pack.Name
		if packName == "" {
			packName = pack.Key
		}
		amountKES = pack.PriceKES
		desc = packName
		priceVersionID = pb.ID
		switch channel {
		case "card":
			channels = []string{"card"}
		case "mobile_money":
			if isDarajaEnabled() {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "M-Pesa checkout is routed via Daraja when DARAJA_ENABLED=true")
			}
			channels = []string{"mobile_money"}
		case "":
			channels = []string{"card", "mobile_money"}
		default:
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "unsupported payment channel")
		}

	case PaymentKindPlan:
		if interval != BillingIntervalMonthly && interval != BillingIntervalAnnual {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "billing_interval must be 'monthly' or 'annual'")
		}
		plan, okPlan := FindPlanInPriceBook(pb.Data, item)
		if !okPlan {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid or manual-only billing plan")
		}
		if channel == "mobile_money" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "recurring M-Pesa plans use the M-Pesa Daraja flow; Paystack plans are card-only")
		}
		priceVersionID = pb.ID
		if strings.EqualFold(sub.Plan, plan.Key) && sub.PriceVersionID > 0 && sub.SnapshotMonthlyKES > 0 && sub.Status != SubStatusTrialing {
			pendingDue := sub.PendingPriceVersionID != nil && sub.PendingPriceEffectiveAt != nil && !now.Before(*sub.PendingPriceEffectiveAt)
			if !pendingDue {
				plan, priceVersionID, _ = EffectivePlanSnapshot(db, sub, now)
			}
		}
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
		channels = []string{"card"}
		var pErr error
		planCode, pErr = provider.EnsurePlanWithInterval(ctx, plan, interval)
		if pErr != nil {
			return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Failed to prepare Paystack plan: %v", pErr))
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
		channels = []string{"card"}

	default:
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "kind must be 'pack', 'plan', or 'extra_doctor'")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	email := strings.TrimSpace(req.Email)
	if email == "" {
		email, _ = c.Locals("email").(string)
	}
	if strings.TrimSpace(email) == "" {
		uid, _ := c.Locals("user_id").(uint)
		if uid > 0 {
			var u User
			if err := db.First(&u, uid).Error; err == nil {
				email = u.Email
			}
		}
	}
	if strings.TrimSpace(email) == "" {
		email = fmt.Sprintf("billing+%s@booka.co.ke", tenant.Slug)
	}

	ref := generatePaystackReference(tenantID)
	payment := Payment{
		TenantID:        tenantID,
		Provider:        PaymentProviderPaystack,
		Kind:            kind,
		Item:            item,
		BillingInterval: interval,
		PriceVersionID:  priceVersionID,
		ExtraDoctors:    extraDoctors,
		ExtraMonths:     extraMonths,
		AmountKES:       amountKES,
		Status:          PaymentStatusPending,
		ProviderRef:     ref,
	}
	if err := db.Create(&payment).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create pending payment")
	}

	pubBase := strings.TrimRight(provider.PublicURL, "/")
	cbURL := fmt.Sprintf("%s/billing/paystack/return?tenant=%s&payment_id=%d&reference=%s",
		pubBase, url.QueryEscape(tenant.Slug), payment.ID, url.QueryEscape(ref))
	cancelURL := fmt.Sprintf("%s/billing/paystack/cancel?tenant=%s&payment_id=%d&reference=%s",
		pubBase, url.QueryEscape(tenant.Slug), payment.ID, url.QueryEscape(ref))

	initRes, err := provider.Initiate(ctx, InitiateCheckoutInput{
		Tenant:      tenant,
		Payment:     payment,
		Email:       email,
		Description: desc,
		CallbackURL: cbURL,
		ReturnURL:   cancelURL,
		PlanCode:    planCode,
		Channels:    channels,
	})
	if err != nil {
		_ = db.Model(&Payment{}).Where("id = ?", payment.ID).Updates(map[string]interface{}{
			"status":      PaymentStatusFailed,
			"result_desc": err.Error(),
		}).Error
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Failed to initiate Paystack checkout: %v", err))
	}

	if initRes.ProviderRef != "" && initRes.ProviderRef != ref {
		ref = initRes.ProviderRef
		_ = db.Model(&Payment{}).Where("id = ?", payment.ID).Update("provider_ref", ref).Error
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"payment_id":        payment.ID,
		"status":            PaymentStatusPending,
		"provider":          PaymentProviderPaystack,
		"reference":         ref,
		"authorization_url": initRes.AuthorizationURL,
		"amount_kes":        amountKES,
		"channels":          channels,
	})
}

// verifyPaystackTransactionHandler verifies a tenant's Paystack checkout directly via Paystack Verify API.
func verifyPaystackTransactionHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isPaystackEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "Paystack payments are not enabled")
	}
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	ref := strings.TrimSpace(c.Query("reference"))
	if ref == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reference query parameter is required")
	}

	var payment Payment
	if err := db.Where("tenant_id = ? AND provider = ? AND provider_ref = ?", tenantID, PaymentProviderPaystack, ref).
		First(&payment).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "payment not found")
	}

	if payment.Status == PaymentStatusPending {
		if err := reconcilePaystackCharge(payment.ID, ref, "paystack_verify", c.IP()); err != nil {
			return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, err.Error())
		}
		_ = db.First(&payment, payment.ID).Error
	}

	return c.JSON(payment)
}

func reconcilePaystackCharge(paymentID uint, reference, actor, ip string) error {
	provider := getPaystackProvider()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	vRes, vErr := provider.Verify(ctx, reference)
	cancel()
	if vErr != nil {
		return vErr
	}

	var payment Payment
	if err := db.First(&payment, paymentID).Error; err != nil {
		return err
	}

	unlock := acquireTenantBillingLock(payment.TenantID)
	defer unlock()

	if err := db.First(&payment, paymentID).Error; err != nil || payment.Status != PaymentStatusPending {
		return nil
	}

	expectedKES, okPrice := lookupExpectedPaymentAmountKES(&payment)
	if !okPrice {
		expectedKES = payment.AmountKES
	}

	switch vRes.Status {
	case PaymentStatusPending:
		return nil
	case PaymentStatusFailed, PaymentStatusExpired:
		return db.Model(&Payment{}).Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).Updates(map[string]interface{}{
			"status":      vRes.Status,
			"result_code": vRes.ResultCode,
			"result_desc": vRes.ResultDesc,
		}).Error
	case PaymentStatusAmountMismatch:
		_ = db.Model(&Payment{}).Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).Updates(map[string]interface{}{
			"status":      PaymentStatusAmountMismatch,
			"result_code": vRes.ResultCode,
			"result_desc": vRes.ResultDesc,
		}).Error
		recordAuditLog(0, actor, payment.TenantID, "amount_mismatch", "payment", payment.ID, ip)
		return nil
	}

	if strings.ToUpper(strings.TrimSpace(vRes.Currency)) != "KES" || !vRes.HasAmount || vRes.AmountKES != expectedKES || payment.AmountKES != expectedKES {
		_ = db.Model(&Payment{}).Where("id = ? AND status = ?", payment.ID, PaymentStatusPending).Updates(map[string]interface{}{
			"status":      PaymentStatusAmountMismatch,
			"result_code": vRes.ResultCode,
			"result_desc": fmt.Sprintf("Currency/amount mismatch: expected KES %d, got %s %d", expectedKES, vRes.Currency, vRes.AmountKES),
		}).Error
		recordAuditLog(0, actor, payment.TenantID, "amount_mismatch", "payment", payment.ID, ip)
		return nil
	}

	receipt := strings.TrimSpace(vRes.ReceiptNumber)
	if receipt == "" {
		receipt = reference
	}

	nowUTC := time.Now().UTC()
	return db.Transaction(func(tx *gorm.DB) error {
		evID := "charge.verify:" + reference
		var existingEv BillingEvent
		if err := tx.Where("provider = ? AND event_id = ?", PaymentProviderPaystack, evID).First(&existingEv).Error; err == nil {
			return nil
		}
		if err := tx.Create(&BillingEvent{
			Provider:    PaymentProviderPaystack,
			EventID:     evID,
			ProcessedAt: nowUTC,
		}).Error; err != nil {
			return nil
		}
		if _, _, err := FulfillSucceededPaymentTx(tx, payment.ID, receipt, "Paystack Payment Confirmed", actor, nowUTC); err != nil {
			return err
		}
		if vRes.CustomerCode != "" {
			_ = tx.Model(&Subscription{}).Where("tenant_id = ?", payment.TenantID).Update("customer_code", vRes.CustomerCode).Error
		}
		return nil
	})
}

// paystackWebhookHandler handles Paystack webhook events with strict HMAC-SHA512 signature verification and Verify Transaction calls.
func paystackWebhookHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isPaystackEnabled() {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "Paystack webhook disabled")
	}

	rawBody := c.Body()
	provider := getPaystackProvider()
	sig := c.Get("x-paystack-signature")
	if sig == "" {
		sig = c.Get("Paystack-Signature")
	}
	if !provider.VerifySignature(rawBody, sig) {
		RecordWebhookStat("paystack", nil, false, true)
		return sendError(c, fiber.StatusUnauthorized, ErrCodePermissionDenied, "invalid Paystack webhook signature")
	}

	var env paystackWebhookEnvelope
	if err := json.Unmarshal(rawBody, &env); err != nil || strings.TrimSpace(env.Event) == "" {
		RecordWebhookStat("paystack", nil, false, false)
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid Paystack webhook payload")
	}

	ev, err := provider.HandleCallback(rawBody)
	if err != nil {
		RecordWebhookStat("paystack", nil, false, false)
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, err.Error())
	}
	RecordWebhookStat("paystack", nil, true, false)
	if strings.HasSuffix(ev.EventID, ":") {
		sum := sha256.Sum256(rawBody)
		ev.EventID += hex.EncodeToString(sum[:8])
	}

	// Idempotent event check
	var existing BillingEvent
	if err := db.Where("provider = ? AND event_id = ?", PaymentProviderPaystack, ev.EventID).First(&existing).Error; err == nil {
		return c.JSON(fiber.Map{"received": true, "duplicate": true})
	}

	nowUTC := time.Now().UTC()

	switch env.Event {
	case "charge.success":
		ref := strings.TrimSpace(env.Data.Reference)
		if ref == "" {
			return c.JSON(fiber.Map{"received": true})
		}

		var payment Payment
		if err := db.Where("provider = ? AND provider_ref = ?", PaymentProviderPaystack, ref).First(&payment).Error; err == nil {
			if err := reconcilePaystackCharge(payment.ID, ref, "paystack_webhook", c.IP()); err != nil {
				log.Printf("[PAYSTACK WEBHOOK] Verify failed for ref=%s: %v", ref, err)
				return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, "verification error")
			}
			_ = db.Where("provider = ? AND event_id = ?", PaymentProviderPaystack, ev.EventID).
				FirstOrCreate(&BillingEvent{Provider: PaymentProviderPaystack, EventID: ev.EventID, ProcessedAt: nowUTC}).Error
			return c.JSON(fiber.Map{"received": true})
		}

		// Recurring subscription renewal charge without a pre-existing pending Payment record
		if err := handlePaystackRenewalCharge(ref, &env, ev.EventID, c.IP(), nowUTC); err != nil {
			log.Printf("[PAYSTACK WEBHOOK] Renewal charge handling failed ref=%s: %v", ref, err)
		}
		return c.JSON(fiber.Map{"received": true})

	case "invoice.update":
		if !env.Data.Paid && !strings.EqualFold(strings.TrimSpace(env.Data.Status), "success") {
			return c.JSON(fiber.Map{"received": true})
		}
		ref := strings.TrimSpace(env.Data.Reference)
		if ref == "" && env.Data.Transaction != nil {
			ref = strings.TrimSpace(env.Data.Transaction.Reference)
		}
		if ref == "" {
			return c.JSON(fiber.Map{"received": true})
		}
		if err := handlePaystackRenewalCharge(ref, &env, ev.EventID, c.IP(), nowUTC); err != nil {
			log.Printf("[PAYSTACK WEBHOOK] invoice.update renewal failed ref=%s: %v", ref, err)
		}
		return c.JSON(fiber.Map{"received": true})

	case "invoice.payment_failed":
		sub := resolvePaystackSubscriptionFromEvent(&env)
		if sub != nil {
			unlock := acquireTenantBillingLock(sub.TenantID)
			_ = db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&BillingEvent{
					Provider:    PaymentProviderPaystack,
					EventID:     ev.EventID,
					ProcessedAt: nowUTC,
				}).Error; err != nil {
					return nil
				}
				return MoveSubscriptionPastDueTx(tx, sub.TenantID, nowUTC,
					"Your subscription card charge failed. Please update your card within 7 days to avoid suspension.")
			})
			unlock()
		}
		return c.JSON(fiber.Map{"received": true})

	case "subscription.create":
		subCode := strings.TrimSpace(env.Data.SubscriptionCode)
		if subCode == "" && env.Data.Subscription != nil {
			subCode = strings.TrimSpace(env.Data.Subscription.SubscriptionCode)
		}
		emailTok := strings.TrimSpace(env.Data.EmailToken)
		if emailTok == "" && env.Data.Subscription != nil {
			emailTok = strings.TrimSpace(env.Data.Subscription.EmailToken)
		}
		custCode := ""
		if env.Data.Customer != nil {
			custCode = strings.TrimSpace(env.Data.Customer.CustomerCode)
		}

		tenantID := resolvePaystackTenantIDFromEvent(&env)
		if tenantID > 0 && subCode != "" {
			unlock := acquireTenantBillingLock(tenantID)
			_ = db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&BillingEvent{
					Provider:    PaymentProviderPaystack,
					EventID:     ev.EventID,
					ProcessedAt: nowUTC,
				}).Error; err != nil {
					return nil
				}
				_, _ = EnsureTenantSubscriptionTx(tx, tenantID)
				updates := map[string]interface{}{
					"provider":     PaymentProviderPaystack,
					"provider_ref": subCode,
				}
				if emailTok != "" {
					updates["email_token"] = emailTok
				}
				if custCode != "" {
					updates["customer_code"] = custCode
				}
				return tx.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Updates(updates).Error
			})
			unlock()
		}
		return c.JSON(fiber.Map{"received": true})

	case "subscription.disable", "subscription.not_renew":
		sub := resolvePaystackSubscriptionFromEvent(&env)
		if sub != nil {
			unlock := acquireTenantBillingLock(sub.TenantID)
			_ = db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&BillingEvent{
					Provider:    PaymentProviderPaystack,
					EventID:     ev.EventID,
					ProcessedAt: nowUTC,
				}).Error; err != nil {
					return nil
				}
				if env.Event == "subscription.disable" {
					return tx.Model(&Subscription{}).Where("id = ?", sub.ID).Update("status", SubStatusCancelled).Error
				}
				// subscription.not_renew -> stop auto-renew flag cleanly, emit in-app notice
				if billingNotifier != nil {
					_ = billingNotifier.Notify(tx, sub.TenantID, "subscription_not_renew",
						fmt.Sprintf("not_renew:%d:%s", sub.TenantID, sub.ProviderRef),
						"Your subscription is set not to renew at the end of the current period.")
				}
				return nil
			})
			unlock()
		}
		return c.JSON(fiber.Map{"received": true})

	default:
		_ = db.Where("provider = ? AND event_id = ?", PaymentProviderPaystack, ev.EventID).
			FirstOrCreate(&BillingEvent{Provider: PaymentProviderPaystack, EventID: ev.EventID, ProcessedAt: nowUTC}).Error
		return c.JSON(fiber.Map{"received": true})
	}
}

func handlePaystackRenewalCharge(ref string, env *paystackWebhookEnvelope, eventID, ip string, nowUTC time.Time) error {
	provider := getPaystackProvider()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	vRes, err := provider.Verify(ctx, ref)
	cancel()
	if err != nil {
		return err
	}

	sub := resolvePaystackSubscriptionFromEvent(env)
	if sub == nil && vRes.CustomerCode != "" {
		var s Subscription
		if db.Where("provider = ? AND customer_code = ?", PaymentProviderPaystack, vRes.CustomerCode).First(&s).Error == nil {
			sub = &s
		}
	}
	if sub == nil {
		return nil
	}

	effPlan, _, _ := EffectivePlanSnapshot(db, *sub, nowUTC)
	expectedKES := effPlan.MonthlyKES
	interval := strings.ToLower(strings.TrimSpace(sub.BillingInterval))
	if interval == BillingIntervalAnnual {
		expectedKES = effPlan.AnnualKES
	}
	if expectedKES <= 0 {
		return nil
	}

	unlock := acquireTenantBillingLock(sub.TenantID)
	defer unlock()

	if vRes.Status != PaymentStatusSucceeded {
		if vRes.Status == PaymentStatusFailed {
			return db.Transaction(func(tx *gorm.DB) error {
				return MoveSubscriptionPastDueTx(tx, sub.TenantID, nowUTC,
					"Your subscription card charge failed. Please update your card within 7 days to avoid suspension.")
			})
		}
		return nil
	}

	if strings.ToUpper(strings.TrimSpace(vRes.Currency)) != "KES" || !vRes.HasAmount || vRes.AmountKES != expectedKES {
		pMismatch := Payment{
			TenantID:        sub.TenantID,
			Provider:        PaymentProviderPaystack,
			Kind:            PaymentKindPlan,
			Item:            effPlan.Key,
			BillingInterval: interval,
			AmountKES:       vRes.AmountKES,
			Status:          PaymentStatusAmountMismatch,
			ProviderRef:     ref,
			ResultDesc:      fmt.Sprintf("Renewal mismatch: expected KES %d, got %s %d", expectedKES, vRes.Currency, vRes.AmountKES),
		}
		_ = db.Create(&pMismatch).Error
		recordAuditLog(0, "paystack_webhook", sub.TenantID, "amount_mismatch", "payment", pMismatch.ID, ip)
		return nil
	}

	receipt := strings.TrimSpace(vRes.ReceiptNumber)
	if receipt == "" {
		receipt = ref
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// Prevent double renewal fulfillment across invoice.update + charge.success for the same reference
		var existingPay Payment
		if err := tx.Where("provider = ? AND provider_ref = ?", PaymentProviderPaystack, ref).First(&existingPay).Error; err == nil {
			return nil
		}
		if err := tx.Create(&BillingEvent{
			Provider:    PaymentProviderPaystack,
			EventID:     eventID,
			ProcessedAt: nowUTC,
		}).Error; err != nil {
			return nil
		}

		p := Payment{
			TenantID:        sub.TenantID,
			Provider:        PaymentProviderPaystack,
			Kind:            PaymentKindPlan,
			Item:            effPlan.Key,
			BillingInterval: interval,
			PriceVersionID:  sub.PriceVersionID,
			AmountKES:       expectedKES,
			Status:          PaymentStatusPending,
			ProviderRef:     ref,
		}
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		_, _, fErr := FulfillSucceededPaymentTx(tx, p.ID, receipt, "Paystack Subscription Renewal", "paystack_renewal", nowUTC)
		return fErr
	})
}

func resolvePaystackTenantIDFromEvent(env *paystackWebhookEnvelope) uint {
	if env.Data.Metadata.TenantID != nil {
		switch v := env.Data.Metadata.TenantID.(type) {
		case float64:
			if v > 0 {
				return uint(v)
			}
		case string:
			if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil && n > 0 {
				return uint(n)
			}
		}
	}
	if ref := strings.TrimSpace(env.Data.Reference); ref != "" {
		var p Payment
		if db.Where("provider = ? AND provider_ref = ?", PaymentProviderPaystack, ref).First(&p).Error == nil {
			return p.TenantID
		}
	}
	if env.Data.Customer != nil && strings.TrimSpace(env.Data.Customer.Email) != "" {
		var u User
		if db.Where("LOWER(email) = LOWER(?)", strings.TrimSpace(env.Data.Customer.Email)).First(&u).Error == nil && u.TenantID > 0 {
			return u.TenantID
		}
	}
	return 0
}

func resolvePaystackSubscriptionFromEvent(env *paystackWebhookEnvelope) *Subscription {
	subCode := strings.TrimSpace(env.Data.SubscriptionCode)
	if subCode == "" && env.Data.Subscription != nil {
		subCode = strings.TrimSpace(env.Data.Subscription.SubscriptionCode)
	}
	if subCode != "" {
		var sub Subscription
		if db.Where("provider = ? AND provider_ref = ?", PaymentProviderPaystack, subCode).First(&sub).Error == nil {
			return &sub
		}
	}
	if tid := resolvePaystackTenantIDFromEvent(env); tid > 0 {
		var sub Subscription
		if db.Where("tenant_id = ?", tid).First(&sub).Error == nil {
			return &sub
		}
	}
	return nil
}

// cancelTenantSubscriptionHandler cancels the active subscription (Paystack disable API + local cancelled status).
func cancelTenantSubscriptionHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "Billing is disabled")
	}
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	unlock := acquireTenantBillingLock(tenantID)
	defer unlock()

	var sub Subscription
	if err := db.Where("tenant_id = ?", tenantID).First(&sub).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "subscription not found")
	}
	if sub.Status == SubStatusCancelled {
		return c.JSON(fiber.Map{"status": SubStatusCancelled, "message": "Subscription already cancelled"})
	}

	if sub.Provider == PaymentProviderPaystack && isPaystackEnabled() && strings.HasPrefix(sub.ProviderRef, "SUB_") {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := getPaystackProvider().DisableSubscription(ctx, sub.ProviderRef, sub.EmailToken)
		cancel()
		if err != nil {
			return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Failed to cancel Paystack subscription: %v", err))
		}
	}

	if err := db.Model(&Subscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
		"status":        SubStatusCancelled,
		"ratiba_active": false,
	}).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update subscription status")
	}

	actorID, actorRole := getActorInfo(c)
	recordAuditLog(actorID, actorRole, tenantID, "cancel", "subscription", sub.ID, c.IP())

	if strings.EqualFold(sub.BillingInterval, BillingIntervalAnnual) {
		return c.JSON(fiber.Map{
			"status":  SubStatusCancelled,
			"plan":    sub.Plan,
			"message": "Annual subscription cancelled; no mid-year refund is issued automatically (contact support/platform admin for adjustments). Remaining credit balance remains usable until expiry.",
		})
	}
	return c.JSON(fiber.Map{
		"status":  SubStatusCancelled,
		"plan":    sub.Plan,
		"message": "Subscription cancelled; remaining credit balance remains usable until expiry.",
	})
}

// getPaystackManageLinkHandler retrieves Paystack's hosted subscription card-update link.
func getPaystackManageLinkHandler(c *fiber.Ctx) error {
	if !isBillingEnabled() || !isPaystackEnabled() {
		return sendError(c, fiber.StatusServiceUnavailable, ErrCodeExternalError, "Paystack is not enabled")
	}
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var sub Subscription
	if err := db.Where("tenant_id = ?", tenantID).First(&sub).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "subscription not found")
	}
	if sub.Provider != PaymentProviderPaystack || !strings.HasPrefix(sub.ProviderRef, "SUB_") {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "no active Paystack subscription code found; subscribe by card first")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	link, err := getPaystackProvider().GetManageLink(ctx, sub.ProviderRef)
	cancel()
	if err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeExternalError, fmt.Sprintf("Failed to generate card management link: %v", err))
	}

	return c.JSON(fiber.Map{
		"url":      link,
		"provider": PaymentProviderPaystack,
	})
}
