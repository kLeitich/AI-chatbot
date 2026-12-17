package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const PaystackDefaultBaseURL = "https://api.paystack.co"

// KESToSubunit converts an integer KES amount to the smallest currency unit (kobo-equivalent / cents = KES * 100).
func KESToSubunit(amountKES int) int {
	if amountKES <= 0 {
		return 0
	}
	return amountKES * 100
}

// SubunitToKES converts integer smallest currency unit back to integer KES, rejecting non-whole KES remainders.
func SubunitToKES(subunit int) (int, bool) {
	if subunit <= 0 || subunit%100 != 0 {
		return 0, false
	}
	return subunit / 100, true
}

// PaystackProvider implements PaymentProvider for Paystack (cards & mobile_money packs, card-only recurring plans).
type PaystackProvider struct {
	BaseURL    string
	SecretKey  string
	PublicURL  string
	HTTPClient *http.Client
}

var (
	defaultPaystackMu       sync.Mutex
	defaultPaystackInstance *PaystackProvider
)

func getPaystackProvider() *PaystackProvider {
	defaultPaystackMu.Lock()
	defer defaultPaystackMu.Unlock()

	base := PaystackDefaultBaseURL
	if override := strings.TrimSpace(os.Getenv("PAYSTACK_BASE_URL")); override != "" {
		base = strings.TrimRight(override, "/")
	}
	sec := strings.TrimSpace(os.Getenv("PAYSTACK_SECRET_KEY"))
	pub := strings.TrimRight(strings.TrimSpace(os.Getenv("PAYSTACK_PUBLIC_URL")), "/")

	if defaultPaystackInstance != nil &&
		defaultPaystackInstance.BaseURL == base &&
		defaultPaystackInstance.SecretKey == sec &&
		defaultPaystackInstance.PublicURL == pub {
		return defaultPaystackInstance
	}

	defaultPaystackInstance = &PaystackProvider{
		BaseURL:    base,
		SecretKey:  sec,
		PublicURL:  pub,
		HTTPClient: &http.Client{Timeout: 12 * time.Second},
	}
	return defaultPaystackInstance
}

func resetPaystackProviderCache() {
	defaultPaystackMu.Lock()
	defaultPaystackInstance = nil
	defaultPaystackMu.Unlock()
}

func (p *PaystackProvider) Name() string {
	return PaymentProviderPaystack
}

func (p *PaystackProvider) httpClient() *http.Client {
	if p.HTTPClient != nil {
		return p.HTTPClient
	}
	return &http.Client{Timeout: 12 * time.Second}
}

func (p *PaystackProvider) doRequest(ctx context.Context, method, path string, body interface{}) ([]byte, int, error) {
	if strings.TrimSpace(p.SecretKey) == "" {
		return nil, 0, fmt.Errorf("PAYSTACK_SECRET_KEY is not configured")
	}

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+p.SecretKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("paystack request %s %s failed: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	return respBytes, resp.StatusCode, nil
}

// VerifySignature validates x-paystack-signature (HMAC-SHA512 hex of the raw request body using SecretKey) in constant time.
func (p *PaystackProvider) VerifySignature(rawBody []byte, headerSig string) bool {
	secret := strings.TrimSpace(p.SecretKey)
	provided := strings.ToLower(strings.TrimSpace(headerSig))
	if secret == "" || provided == "" {
		return false
	}

	// Support comma-separated v1= formats if Paystack emits versioned signatures, otherwise pure hex
	if strings.Contains(provided, "v1=") {
		for _, part := range strings.Split(provided, ",") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) == 2 && kv[0] == "v1" {
				provided = strings.TrimSpace(kv[1])
				break
			}
		}
	}

	mac := hmac.New(sha512.New, []byte(secret))
	_, _ = mac.Write(rawBody)
	expectedHex := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(provided), []byte(expectedHex))
}

// EnsurePlan guarantees a Paystack Plan exists for the catalogue BillingPlan (monthly), storing its plan_code idempotently.
func (p *PaystackProvider) EnsurePlan(ctx context.Context, plan BillingPlan) (string, error) {
	var extraPtr *int
	if plan.ExtraDoctorKES != nil {
		v := *plan.ExtraDoctorKES
		extraPtr = &v
	}
	return p.EnsurePlanWithInterval(ctx, PriceBookPlan{
		Key:             plan.ID,
		Name:            plan.Name,
		MonthlyKES:      plan.PriceKES,
		AnnualKES:       plan.AnnualKES,
		CreditsPerMonth: plan.MonthlyCredits,
		IncludedDoctors: plan.IncludedDoctors,
		ExtraDoctorKES:  extraPtr,
	}, BillingIntervalMonthly)
}

// EnsurePlanWithInterval guarantees a Paystack Plan exists for the PriceBookPlan and billing interval.
func (p *PaystackProvider) EnsurePlanWithInterval(ctx context.Context, plan PriceBookPlan, interval string) (string, error) {
	intNorm := strings.ToLower(strings.TrimSpace(interval))
	if intNorm == "" {
		intNorm = BillingIntervalMonthly
	}
	amountKES := plan.MonthlyKES
	paystackInterval := "monthly"
	cacheKey := plan.Key
	labelSuffix := "Plan"
	if intNorm == BillingIntervalAnnual {
		amountKES = plan.AnnualKES
		if amountKES <= 0 {
			amountKES = plan.MonthlyKES * 10
		}
		paystackInterval = "annually"
		cacheKey = plan.Key + "_annual"
		labelSuffix = "Annual Plan"
	}
	if amountKES <= 0 {
		return "", fmt.Errorf("plan %s cannot be auto-created on Paystack", plan.Key)
	}

	// 1. Check local cache first so repeated checkouts remain completely idempotent
	if db != nil {
		var cached ProviderPlan
		if err := db.Where("provider = ? AND plan_id = ? AND amount_kes = ?", PaymentProviderPaystack, cacheKey, amountKES).
			First(&cached).Error; err == nil && strings.TrimSpace(cached.ProviderPlanCode) != "" {
			return cached.ProviderPlanCode, nil
		}
	}

	nameDisplay := plan.Name
	if strings.TrimSpace(nameDisplay) == "" {
		nameDisplay = strings.Title(plan.Key)
	}
	planName := fmt.Sprintf("Booka %s %s (KES %d)", nameDisplay, labelSuffix, amountKES)
	subunitAmt := KESToSubunit(amountKES)

	// 2. Check existing Paystack plans via GET /plan before creating
	if respBytes, status, err := p.doRequest(ctx, http.MethodGet, "/plan", nil); err == nil && status >= 200 && status < 300 {
		var listRes struct {
			Status bool `json:"status"`
			Data   []struct {
				PlanCode string `json:"plan_code"`
				Name     string `json:"name"`
				Amount   int    `json:"amount"`
				Interval string `json:"interval"`
				Currency string `json:"currency"`
			} `json:"data"`
		}
		if json.Unmarshal(respBytes, &listRes) == nil && listRes.Status {
			for _, existing := range listRes.Data {
				if strings.EqualFold(strings.TrimSpace(existing.Name), planName) &&
					existing.Amount == subunitAmt &&
					strings.EqualFold(existing.Interval, paystackInterval) &&
					existing.PlanCode != "" {
					cacheProviderPlan(PaymentProviderPaystack, cacheKey, existing.PlanCode, amountKES)
					return existing.PlanCode, nil
				}
			}
		}
	}

	// 3. Create new Paystack Plan
	payload := map[string]interface{}{
		"name":     planName,
		"amount":   subunitAmt,
		"interval": paystackInterval,
		"currency": "KES",
	}
	respBytes, status, err := p.doRequest(ctx, http.MethodPost, "/plan", payload)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("paystack plan create rejected with HTTP %d", status)
	}

	var createRes struct {
		Status  bool   `json:"status"`
		Message string `json:"message"`
		Data    struct {
			PlanCode string `json:"plan_code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &createRes); err != nil || !createRes.Status || strings.TrimSpace(createRes.Data.PlanCode) == "" {
		return "", fmt.Errorf("paystack plan create failed: %s", createRes.Message)
	}

	code := strings.TrimSpace(createRes.Data.PlanCode)
	cacheProviderPlan(PaymentProviderPaystack, cacheKey, code, amountKES)
	return code, nil
}

func cacheProviderPlan(provider, planID, code string, amountKES int) {
	if db == nil || strings.TrimSpace(code) == "" {
		return
	}
	var existing ProviderPlan
	if err := db.Where("provider = ? AND plan_id = ?", provider, planID).First(&existing).Error; err == nil {
		_ = db.Model(&ProviderPlan{}).Where("id = ?", existing.ID).Updates(map[string]interface{}{
			"provider_plan_code": code,
			"amount_kes":         amountKES,
		}).Error
		return
	}
	_ = db.Create(&ProviderPlan{
		Provider:         provider,
		PlanID:           planID,
		ProviderPlanCode: code,
		AmountKES:        amountKES,
	}).Error
}

// Initiate creates a hosted Paystack checkout transaction (amounts sent in KES * 100 smallest currency unit).
func (p *PaystackProvider) Initiate(ctx context.Context, input InitiateCheckoutInput) (InitiateCheckoutResult, error) {
	email := strings.TrimSpace(input.Email)
	if email == "" {
		return InitiateCheckoutResult{}, fmt.Errorf("customer email is required for Paystack checkout")
	}
	if input.Payment.AmountKES <= 0 {
		return InitiateCheckoutResult{}, fmt.Errorf("amount must be positive integer KES")
	}

	channels := input.Channels
	if len(channels) == 0 {
		if input.Payment.Kind == PaymentKindPlan {
			channels = []string{"card"}
		} else {
			channels = []string{"card", "mobile_money"}
		}
	}

	meta := map[string]interface{}{
		"tenant_id":  input.Tenant.ID,
		"tenant":     input.Tenant.Slug,
		"item":       input.Payment.Item,
		"kind":       input.Payment.Kind,
		"payment_id": input.Payment.ID,
	}
	if strings.TrimSpace(input.ReturnURL) != "" {
		meta["cancel_action"] = input.ReturnURL
	}

	payload := map[string]interface{}{
		"email":        email,
		"amount":       KESToSubunit(input.Payment.AmountKES),
		"currency":     "KES",
		"reference":    input.Payment.ProviderRef,
		"callback_url": input.CallbackURL,
		"channels":     channels,
		"metadata":     meta,
	}
	if strings.TrimSpace(input.PlanCode) != "" {
		payload["plan"] = strings.TrimSpace(input.PlanCode)
	}

	respBytes, status, err := p.doRequest(ctx, http.MethodPost, "/transaction/initialize", payload)
	if err != nil {
		return InitiateCheckoutResult{}, err
	}
	if status < 200 || status >= 300 {
		return InitiateCheckoutResult{}, fmt.Errorf("paystack initialize rejected with HTTP %d", status)
	}

	var parsed struct {
		Status  bool   `json:"status"`
		Message string `json:"message"`
		Data    struct {
			AuthorizationURL string `json:"authorization_url"`
			AccessCode       string `json:"access_code"`
			Reference        string `json:"reference"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || !parsed.Status || strings.TrimSpace(parsed.Data.AuthorizationURL) == "" {
		return InitiateCheckoutResult{}, fmt.Errorf("paystack initialize failed: %s", parsed.Message)
	}

	ref := strings.TrimSpace(parsed.Data.Reference)
	if ref == "" {
		ref = input.Payment.ProviderRef
	}
	return InitiateCheckoutResult{
		ProviderRef:      ref,
		AuthorizationURL: strings.TrimSpace(parsed.Data.AuthorizationURL),
		CustomerMessage:  parsed.Message,
		Status:           PaymentStatusPending,
	}, nil
}

// Verify confirms a Paystack transaction via GET /transaction/verify/:reference before any credit is granted.
func (p *PaystackProvider) Verify(ctx context.Context, reference string) (VerifyPaymentResult, error) {
	ref := strings.TrimSpace(reference)
	if ref == "" {
		return VerifyPaymentResult{}, fmt.Errorf("missing transaction reference")
	}

	respBytes, status, err := p.doRequest(ctx, http.MethodGet, "/transaction/verify/"+ref, nil)
	if err != nil {
		return VerifyPaymentResult{}, err
	}
	if status < 200 || status >= 300 {
		return VerifyPaymentResult{Status: PaymentStatusPending}, fmt.Errorf("paystack verify HTTP %d", status)
	}

	var parsed struct {
		Status  bool   `json:"status"`
		Message string `json:"message"`
		Data    struct {
			ID              interface{} `json:"id"`
			Status          string      `json:"status"`
			Reference       string      `json:"reference"`
			Amount          int         `json:"amount"`
			Currency        string      `json:"currency"`
			GatewayResponse string      `json:"gateway_response"`
			Plan            string      `json:"plan"`
			Customer        *struct {
				CustomerCode string `json:"customer_code"`
				Email        string `json:"email"`
			} `json:"customer"`
			PlanObject *struct {
				PlanCode string `json:"plan_code"`
			} `json:"plan_object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return VerifyPaymentResult{}, fmt.Errorf("invalid paystack verify response")
	}
	if !parsed.Status {
		return VerifyPaymentResult{
			Status:     PaymentStatusFailed,
			ResultDesc: parsed.Message,
		}, nil
	}

	d := parsed.Data
	if strings.TrimSpace(d.Reference) != "" && strings.TrimSpace(d.Reference) != ref {
		return VerifyPaymentResult{
			Status:     PaymentStatusAmountMismatch,
			ResultDesc: fmt.Sprintf("reference mismatch: requested %s got %s", ref, d.Reference),
		}, nil
	}

	txStatus := strings.ToLower(strings.TrimSpace(d.Status))
	var mappedStatus string
	switch txStatus {
	case "success":
		mappedStatus = PaymentStatusSucceeded
	case "failed", "reversed":
		mappedStatus = PaymentStatusFailed
	case "abandoned":
		mappedStatus = PaymentStatusExpired
	default:
		mappedStatus = PaymentStatusPending
	}

	amtKES, wholeKES := SubunitToKES(d.Amount)
	planCode := strings.TrimSpace(d.Plan)
	if planCode == "" && d.PlanObject != nil {
		planCode = strings.TrimSpace(d.PlanObject.PlanCode)
	}
	custCode := ""
	if d.Customer != nil {
		custCode = strings.TrimSpace(d.Customer.CustomerCode)
	}

	receipt := ref
	if idStr := stringifyJSONCode(d.ID); idStr != "" {
		receipt = "PSK-" + idStr
	}

	resDesc := strings.TrimSpace(d.GatewayResponse)
	if !wholeKES && mappedStatus == PaymentStatusSucceeded {
		resDesc = fmt.Sprintf("non-whole KES subunit amount %d", d.Amount)
	}

	return VerifyPaymentResult{
		Status:        mappedStatus,
		AmountKES:     amtKES,
		HasAmount:     wholeKES,
		Currency:      strings.ToUpper(strings.TrimSpace(d.Currency)),
		ReceiptNumber: receipt,
		ResultCode:    txStatus,
		ResultDesc:    resDesc,
		PlanCode:      planCode,
		CustomerCode:  custCode,
	}, nil
}

// DisableSubscription cancels a recurring Paystack subscription via POST /subscription/disable.
func (p *PaystackProvider) DisableSubscription(ctx context.Context, subCode, emailToken string) error {
	code := strings.TrimSpace(subCode)
	tok := strings.TrimSpace(emailToken)
	if code == "" {
		return fmt.Errorf("subscription code is required")
	}
	if tok == "" {
		// Try fetching subscription to get its email_token
		if respBytes, status, err := p.doRequest(ctx, http.MethodGet, "/subscription/"+code, nil); err == nil && status >= 200 && status < 300 {
			var subRes struct {
				Status bool `json:"status"`
				Data   struct {
					EmailToken string `json:"email_token"`
				} `json:"data"`
			}
			if json.Unmarshal(respBytes, &subRes) == nil && subRes.Status {
				tok = strings.TrimSpace(subRes.Data.EmailToken)
			}
		}
	}
	if tok == "" {
		return fmt.Errorf("paystack email_token unavailable for subscription %s", code)
	}

	respBytes, status, err := p.doRequest(ctx, http.MethodPost, "/subscription/disable", map[string]interface{}{
		"code":  code,
		"token": tok,
	})
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("paystack disable rejected with HTTP %d", status)
	}
	var res struct {
		Status  bool   `json:"status"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(respBytes, &res); err != nil || !res.Status {
		return fmt.Errorf("paystack subscription disable failed: %s", res.Message)
	}
	return nil
}

// GetManageLink fetches a customer's Paystack hosted card/subscription management URL.
func (p *PaystackProvider) GetManageLink(ctx context.Context, subCode string) (string, error) {
	code := strings.TrimSpace(subCode)
	if code == "" {
		return "", fmt.Errorf("subscription code is required")
	}
	respBytes, status, err := p.doRequest(ctx, http.MethodGet, "/subscription/"+code+"/manage/link", nil)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("paystack manage link rejected with HTTP %d", status)
	}
	var res struct {
		Status  bool   `json:"status"`
		Message string `json:"message"`
		Data    struct {
			Link string `json:"link"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &res); err != nil || !res.Status || strings.TrimSpace(res.Data.Link) == "" {
		return "", fmt.Errorf("paystack manage link unavailable: %s", res.Message)
	}
	return strings.TrimSpace(res.Data.Link), nil
}

// HandleCallback parses generic Paystack webhook JSON into a CallbackEvent.
func (p *PaystackProvider) HandleCallback(rawBody []byte) (CallbackEvent, error) {
	var parsed paystackWebhookEnvelope
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return CallbackEvent{}, fmt.Errorf("invalid paystack webhook json: %w", err)
	}
	if strings.TrimSpace(parsed.Event) == "" {
		return CallbackEvent{}, fmt.Errorf("missing paystack webhook event field")
	}

	ev := CallbackEvent{
		EventType: strings.TrimSpace(parsed.Event),
	}

	ref := strings.TrimSpace(parsed.Data.Reference)
	if ref == "" && parsed.Data.Transaction != nil {
		ref = strings.TrimSpace(parsed.Data.Transaction.Reference)
	}
	ev.ProviderRef = ref

	idPart := stringifyJSONCode(parsed.Data.ID)
	if idPart == "" {
		idPart = ref
	}
	if idPart == "" {
		idPart = strings.TrimSpace(parsed.Data.SubscriptionCode)
	}
	if idPart == "" && parsed.Data.Subscription != nil {
		idPart = strings.TrimSpace(parsed.Data.Subscription.SubscriptionCode)
	}
	if idPart == "" {
		idPart = strings.TrimSpace(parsed.Data.InvoiceCode)
	}
	ev.EventID = ev.EventType + ":" + idPart

	if amtKES, ok := SubunitToKES(parsed.Data.Amount); ok {
		ev.AmountKES = amtKES
		ev.HasAmount = true
	}
	ev.Currency = strings.ToUpper(strings.TrimSpace(parsed.Data.Currency))
	ev.ResultCode = strings.TrimSpace(parsed.Data.Status)
	ev.ResultDesc = strings.TrimSpace(parsed.Data.GatewayResponse)
	ev.Success = ev.EventType == "charge.success" || (ev.EventType == "invoice.update" && parsed.Data.Paid)
	return ev, nil
}
