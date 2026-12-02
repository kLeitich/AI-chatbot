package main

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

type paystackMockBehavior struct {
	VerifyStatus       string // "success" | "failed" | "abandoned" | "pending"
	VerifyAmountSub    int    // amount in subunit (KES * 100), 0 uses expected
	VerifyCurrency     string // default "KES"
	PlanCreateCalls    int32
	DisableCalls       int32
	LastInitBody       map[string]interface{}
	LastDisableBody    map[string]interface{}
}

func makeMockPaystackServer(t *testing.T, behavior *paystackMockBehavior) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/transaction/initialize":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]interface{}
			_ = json.Unmarshal(raw, &body)
			if behavior != nil {
				behavior.LastInitBody = body
			}
			ref, _ := body["reference"].(string)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  true,
				"message": "Authorization URL created",
				"data": map[string]interface{}{
					"authorization_url": "https://checkout.paystack.com/" + ref,
					"access_code":       "acc_" + ref,
					"reference":         ref,
				},
			})

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/transaction/verify/"):
			ref := strings.TrimPrefix(r.URL.Path, "/transaction/verify/")
			st := "success"
			amt := 50000
			curr := "KES"
			if behavior != nil {
				if behavior.VerifyStatus != "" {
					st = behavior.VerifyStatus
				}
				if behavior.VerifyAmountSub > 0 {
					amt = behavior.VerifyAmountSub
				}
				if behavior.VerifyCurrency != "" {
					curr = behavior.VerifyCurrency
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  true,
				"message": "Verification successful",
				"data": map[string]interface{}{
					"id":               987654,
					"status":           st,
					"reference":        ref,
					"amount":           amt,
					"currency":         curr,
					"gateway_response": "Successful",
					"customer": map[string]interface{}{
						"customer_code": "CUS_mock123",
						"email":         "billing@clinic.test",
					},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/plan":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status": true,
				"data":   []interface{}{},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/plan":
			if behavior != nil {
				atomic.AddInt32(&behavior.PlanCreateCalls, 1)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  true,
				"message": "Plan created",
				"data": map[string]interface{}{
					"plan_code": "PLN_starter_mock",
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/subscription/disable":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]interface{}
			_ = json.Unmarshal(raw, &body)
			if behavior != nil {
				atomic.AddInt32(&behavior.DisableCalls, 1)
				behavior.LastDisableBody = body
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  true,
				"message": "Subscription disabled successfully",
			})

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/subscription/") && strings.HasSuffix(r.URL.Path, "/manage/link"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  true,
				"message": "Link generated",
				"data": map[string]interface{}{
					"link": "https://paystack.com/manage/subscriptions/token123",
				},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func signPaystackPayload(secret string, payload []byte) string {
	mac := hmac.New(sha512.New, []byte(secret))
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func setupPaystackTestEnv(t *testing.T, serverURL string, darajaEnabled bool) (*fiber.App, uint, string, string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("PAYSTACK_ENABLED", "true")
	t.Setenv("PAYSTACK_BASE_URL", serverURL)
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_test_mock_secret_key_12345")
	t.Setenv("PAYSTACK_PUBLIC_URL", "https://clinic.booka.test")
	if darajaEnabled {
		t.Setenv("DARAJA_ENABLED", "true")
		t.Setenv("DARAJA_ENV", "sandbox")
		t.Setenv("DARAJA_CONSUMER_KEY", "k")
		t.Setenv("DARAJA_CONSUMER_SECRET", "s")
		t.Setenv("DARAJA_SHORTCODE", "174379")
		t.Setenv("DARAJA_PASSKEY", "p")
		t.Setenv("DARAJA_CALLBACK_BASE_URL", "https://cb.test")
		t.Setenv("DARAJA_CALLBACK_TOKEN", "t")
	} else {
		t.Setenv("DARAJA_ENABLED", "false")
	}
	resetPaystackProviderCache()
	t.Cleanup(resetPaystackProviderCache)

	setupTestDB(t)

	var tenant Tenant
	if err := db.Where("slug = ?", defaultTenantSlug).First(&tenant).Error; err != nil {
		t.Fatalf("failed loading default tenant: %v", err)
	}

	adminUser := User{
		Email:        "paystack-admin@clinic.test",
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenant.ID,
	}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenant.ID, RoleTenantAdmin, adminUser.TokenVersion)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	app.Post("/webhooks/paystack", paystackWebhookHandler)

	admin := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware, requireBillingActiveWrite)
	billing := admin.Group("/billing")
	billing.Get("/", requirePermission(PermBillingView), getTenantBillingHandler)
	billing.Get("/catalog", requirePermission(PermBillingView), getBillingCatalogHandler)
	billing.Get("/payments/:id", requirePermission(PermBillingView), getTenantPaymentStatusHandler)
	billing.Get("/paystack/verify", requirePermission(PermBillingView), verifyPaystackTransactionHandler)
	billing.Post("/checkout/paystack", requirePermission(PermBillingManage), initiatePaystackCheckoutHandler)
	billing.Post("/subscriptions/cancel", requirePermission(PermBillingManage), cancelTenantSubscriptionHandler)
	billing.Get("/subscriptions/manage-link", requirePermission(PermBillingManage), getPaystackManageLinkHandler)

	return app, tenant.ID, tenant.Slug, adminTok
}

func TestPaystackKESConversionAndKeyModeValidation(t *testing.T) {
	if got := KESToSubunit(500); got != 50000 {
		t.Fatalf("expected 50000 subunit, got %d", got)
	}
	if kes, ok := SubunitToKES(250000); !ok || kes != 2500 {
		t.Fatalf("expected (2500, true), got (%d, %v)", kes, ok)
	}
	if _, ok := SubunitToKES(50050); ok {
		t.Fatalf("expected non-whole subunit remainder to return ok=false")
	}

	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("DARAJA_ENABLED", "false")
	t.Setenv("PAYSTACK_ENABLED", "true")
	t.Setenv("PAYSTACK_PUBLIC_URL", "https://booka.co.ke")
	t.Setenv("PAYSTACK_SECRET_KEY", "")
	if err := validateBillingConfig("development"); err == nil {
		t.Fatalf("expected missing PAYSTACK_SECRET_KEY error")
	}

	t.Setenv("PAYSTACK_SECRET_KEY", "sk_test_abc")
	if err := validateBillingConfig("production"); err == nil {
		t.Fatalf("expected sk_test_ rejected in production")
	}
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_live_abc")
	if err := validateBillingConfig("development"); err == nil {
		t.Fatalf("expected sk_live_ rejected in development")
	}
	if err := validateBillingConfig("production"); err != nil {
		t.Fatalf("expected sk_live_ accepted in production, got %v", err)
	}
}

func TestPaystackPackCheckoutAndWebhookVerifyHappyPathAndReplay(t *testing.T) {
	behavior := &paystackMockBehavior{VerifyStatus: "success", VerifyAmountSub: 50000, VerifyCurrency: "KES"}
	srv := makeMockPaystackServer(t, behavior)
	defer srv.Close()

	app, tenantID, slug, adminTok := setupPaystackTestEnv(t, srv.URL, false)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	req := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/paystack",
		strings.NewReader(`{"kind":"pack","item":"pack_20"}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, _ := app.Test(req, 10000)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	var initOut struct {
		PaymentID        uint     `json:"payment_id"`
		Reference        string   `json:"reference"`
		AuthorizationURL string   `json:"authorization_url"`
		AmountKES        int      `json:"amount_kes"`
		Channels         []string `json:"channels"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initOut)
	if initOut.PaymentID == 0 || initOut.Reference == "" || !strings.Contains(initOut.AuthorizationURL, initOut.Reference) || initOut.AmountKES != 500 {
		t.Fatalf("unexpected paystack init response: %+v", initOut)
	}

	// Verify KES x 100, channels card + mobile_money, and metadata sent to Paystack
	if amt, _ := behavior.LastInitBody["amount"].(float64); int(amt) != 50000 {
		t.Fatalf("expected amount=50000 (KES*100) sent to Paystack, got %v", behavior.LastInitBody["amount"])
	}
	if behavior.LastInitBody["currency"] != "KES" {
		t.Fatalf("expected currency=KES, got %v", behavior.LastInitBody["currency"])
	}
	if len(initOut.Channels) != 2 || initOut.Channels[0] != "card" || initOut.Channels[1] != "mobile_money" {
		t.Fatalf("expected [card, mobile_money], got %v", initOut.Channels)
	}

	// Send signed charge.success webhook
	whBody, _ := json.Marshal(map[string]interface{}{
		"event": "charge.success",
		"data": map[string]interface{}{
			"id":        10101,
			"reference": initOut.Reference,
			"amount":    50000,
			"currency":  "KES",
			"status":    "success",
		},
	})
	whReq := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(whBody)))
	whReq.Header.Set("Content-Type", "application/json")
	whReq.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", whBody))
	whResp, _ := app.Test(whReq, 10000)
	if whResp.StatusCode != 200 {
		t.Fatalf("expected 200 on webhook, got %d", whResp.StatusCode)
	}

	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 20 {
		t.Fatalf("expected 20 credits after webhook verify, got %d", bal)
	}

	// Replay exact webhook -> idempotent (still 20 credits, 1 invoice)
	whReq2 := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(whBody)))
	whReq2.Header.Set("Content-Type", "application/json")
	whReq2.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", whBody))
	_, _ = app.Test(whReq2, 10000)

	_, _, bal2, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal2 != 20 {
		t.Fatalf("replayed Paystack webhook double-credited! bal=%d", bal2)
	}
}

func TestPaystackWebhookSignatureAmountCurrencyAndVerifyFailures(t *testing.T) {
	behavior := &paystackMockBehavior{VerifyStatus: "success", VerifyAmountSub: 50000, VerifyCurrency: "KES"}
	srv := makeMockPaystackServer(t, behavior)
	defer srv.Close()

	app, tenantID, slug, adminTok := setupPaystackTestEnv(t, srv.URL, false)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	// 1. Bad signature -> 401
	badBody := []byte(`{"event":"charge.success","data":{"id":1,"reference":"ref_bad"}}`)
	badReq := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(badBody)))
	badReq.Header.Set("x-paystack-signature", "deadbeef0000")
	badResp, _ := app.Test(badReq, 10000)
	if badResp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid x-paystack-signature, got %d", badResp.StatusCode)
	}

	// Helper to create pending payment via checkout endpoint
	createPending := func() (uint, string) {
		r := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/paystack",
			strings.NewReader(`{"kind":"pack","item":"pack_20"}`))
		r.Header.Set("Authorization", "Bearer "+adminTok)
		r.Header.Set("Content-Type", "application/json")
		res, _ := app.Test(r, 10000)
		var out struct {
			PaymentID uint   `json:"payment_id"`
			Reference string `json:"reference"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out.PaymentID, out.Reference
	}

	// 2. Amount mismatch (Verify returns 40000 subunit instead of 50000) -> amount_mismatch, 0 credits
	pAmtID, pAmtRef := createPending()
	behavior.VerifyAmountSub = 40000
	whAmt, _ := json.Marshal(map[string]interface{}{
		"event": "charge.success",
		"data":  map[string]interface{}{"id": 201, "reference": pAmtRef, "amount": 50000, "currency": "KES"},
	})
	rAmt := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(whAmt)))
	rAmt.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", whAmt))
	_, _ = app.Test(rAmt, 10000)
	var pAmt Payment
	db.First(&pAmt, pAmtID)
	if pAmt.Status != PaymentStatusAmountMismatch {
		t.Fatalf("expected amount_mismatch, got %s", pAmt.Status)
	}

	// 3. Currency mismatch (Verify returns NGN instead of KES) -> amount_mismatch, 0 credits
	pCurrID, pCurrRef := createPending()
	behavior.VerifyAmountSub = 50000
	behavior.VerifyCurrency = "NGN"
	whCurr, _ := json.Marshal(map[string]interface{}{
		"event": "charge.success",
		"data":  map[string]interface{}{"id": 202, "reference": pCurrRef, "amount": 50000, "currency": "KES"},
	})
	rCurr := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(whCurr)))
	rCurr.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", whCurr))
	_, _ = app.Test(rCurr, 10000)
	var pCurr Payment
	db.First(&pCurr, pCurrID)
	if pCurr.Status != PaymentStatusAmountMismatch {
		t.Fatalf("expected amount_mismatch on wrong currency NGN, got %s", pCurr.Status)
	}

	// 4. Verify returns failed even though webhook claimed charge.success -> MUST NOT credit!
	pFailID, pFailRef := createPending()
	behavior.VerifyStatus = "failed"
	behavior.VerifyCurrency = "KES"
	whFail, _ := json.Marshal(map[string]interface{}{
		"event": "charge.success",
		"data":  map[string]interface{}{"id": 203, "reference": pFailRef, "amount": 50000, "currency": "KES"},
	})
	rFail := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(whFail)))
	rFail.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", whFail))
	_, _ = app.Test(rFail, 10000)
	var pFail Payment
	db.First(&pFail, pFailID)
	if pFail.Status != PaymentStatusFailed {
		t.Fatalf("expected failed when Verify disagrees with webhook, got %s", pFail.Status)
	}

	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 0 {
		t.Fatalf("expected 0 total credits after failed/mismatched verifications, got %d", bal)
	}
}

func TestPaystackPlansRenewalsFailureCancelAndManageLink(t *testing.T) {
	behavior := &paystackMockBehavior{VerifyStatus: "success", VerifyAmountSub: 100000, VerifyCurrency: "KES"}
	srv := makeMockPaystackServer(t, behavior)
	defer srv.Close()

	app, tenantID, slug, adminTok := setupPaystackTestEnv(t, srv.URL, false)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	// Recurring plan rejects mobile_money on Paystack
	mobPlanReq := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/paystack",
		strings.NewReader(`{"kind":"plan","item":"starter","channel":"mobile_money"}`))
	mobPlanReq.Header.Set("Authorization", "Bearer "+adminTok)
	mobPlanReq.Header.Set("Content-Type", "application/json")
	mobPlanResp, _ := app.Test(mobPlanReq, 10000)
	if mobPlanResp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("expected 400 rejecting Paystack M-Pesa plan checkout, got %d", mobPlanResp.StatusCode)
	}

	// Call plan checkout twice -> Paystack /plan create called only ONCE (idempotent plan caching)
	var ref1 string
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/paystack",
			strings.NewReader(`{"kind":"plan","item":"starter","channel":"card"}`))
		r.Header.Set("Authorization", "Bearer "+adminTok)
		r.Header.Set("Content-Type", "application/json")
		res, _ := app.Test(r, 10000)
		if res.StatusCode != fiber.StatusCreated {
			t.Fatalf("plan checkout %d failed: %d", i, res.StatusCode)
		}
		var out struct {
			Reference string `json:"reference"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		if i == 0 {
			ref1 = out.Reference
		}
	}
	if atomic.LoadInt32(&behavior.PlanCreateCalls) != 1 {
		t.Fatalf("expected Paystack Plan to be created idempotently once, got %d calls", behavior.PlanCreateCalls)
	}
	if behavior.LastInitBody["plan"] != "PLN_starter_mock" {
		t.Fatalf("expected plan=PLN_starter_mock passed on initialize, got %v", behavior.LastInitBody["plan"])
	}

	// Verify return endpoint activates plan + credits 50
	verReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing/paystack/verify?reference=%s", slug, ref1), nil)
	verReq.Header.Set("Authorization", "Bearer "+adminTok)
	verResp, _ := app.Test(verReq, 10000)
	if verResp.StatusCode != 200 {
		t.Fatalf("expected 200 on verify endpoint, got %d", verResp.StatusCode)
	}

	// subscription.create webhook stores SUB_mock_1 and email_token
	subCreateBody, _ := json.Marshal(map[string]interface{}{
		"event": "subscription.create",
		"data": map[string]interface{}{
			"subscription_code": "SUB_mock_1",
			"email_token":       "emtok_secret_1",
			"customer":          map[string]interface{}{"customer_code": "CUS_mock123", "email": "paystack-admin@clinic.test"},
		},
	})
	subCreateReq := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(subCreateBody)))
	subCreateReq.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", subCreateBody))
	_, _ = app.Test(subCreateReq, 10000)

	// Renewal invoice.update grants new period's 50 credits (total expires prior plan credits first -> fresh 50)
	renewBody, _ := json.Marshal(map[string]interface{}{
		"event": "invoice.update",
		"data": map[string]interface{}{
			"paid":         true,
			"invoice_code": "INV_PS_1",
			"subscription": map[string]interface{}{"subscription_code": "SUB_mock_1"},
			"transaction":  map[string]interface{}{"reference": "ref_renew_1", "amount": 100000, "currency": "KES"},
		},
	})
	renewReq := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(renewBody)))
	renewReq.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", renewBody))
	_, _ = app.Test(renewReq, 10000)

	_, _, bal, sub, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 50 || sub.ProviderRef != "SUB_mock_1" {
		t.Fatalf("expected 50 credits and SUB_mock_1 preserved after renewal, got bal=%d ref=%s", bal, sub.ProviderRef)
	}

	// Manage card link endpoint
	lnkReq := httptest.NewRequest("GET", "/t/"+slug+"/admin/billing/subscriptions/manage-link", nil)
	lnkReq.Header.Set("Authorization", "Bearer "+adminTok)
	lnkResp, _ := app.Test(lnkReq, 10000)
	if lnkResp.StatusCode != 200 {
		t.Fatalf("expected 200 manage-link, got %d", lnkResp.StatusCode)
	}

	// invoice.payment_failed moves subscription to past_due
	failInvBody, _ := json.Marshal(map[string]interface{}{
		"event": "invoice.payment_failed",
		"data": map[string]interface{}{
			"invoice_code": "INV_FAIL_1",
			"subscription": map[string]interface{}{"subscription_code": "SUB_mock_1"},
		},
	})
	failInvReq := httptest.NewRequest("POST", "/webhooks/paystack", strings.NewReader(string(failInvBody)))
	failInvReq.Header.Set("x-paystack-signature", signPaystackPayload("sk_test_mock_secret_key_12345", failInvBody))
	_, _ = app.Test(failInvReq, 10000)

	db.Where("tenant_id = ?", tenantID).First(&sub)
	if sub.Status != SubStatusPastDue || sub.PastDueSince == nil {
		t.Fatalf("expected past_due after invoice.payment_failed, got %+v", sub)
	}

	// Cancel subscription calls POST /subscription/disable with code + email_token and marks cancelled
	canReq := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/subscriptions/cancel", nil)
	canReq.Header.Set("Authorization", "Bearer "+adminTok)
	canResp, _ := app.Test(canReq, 10000)
	if canResp.StatusCode != 200 {
		t.Fatalf("expected 200 cancel subscription, got %d", canResp.StatusCode)
	}
	if atomic.LoadInt32(&behavior.DisableCalls) != 1 || behavior.LastDisableBody["token"] != "emtok_secret_1" {
		t.Fatalf("expected Paystack /subscription/disable called with emtok_secret_1, got %+v", behavior.LastDisableBody)
	}
}

func TestProviderRoutingCatalogOptions(t *testing.T) {
	srv := makeMockPaystackServer(t, nil)
	defer srv.Close()

	// Case 1: Paystack=true, Daraja=false -> mpesa routes to paystack, card routes to paystack
	app, _, slug, adminTok := setupPaystackTestEnv(t, srv.URL, false)
	req := httptest.NewRequest("GET", "/t/"+slug+"/admin/billing/catalog", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	resp, _ := app.Test(req, 10000)
	var cat1 struct {
		PaymentOptions struct {
			Card          bool   `json:"card"`
			Mpesa         bool   `json:"mpesa"`
			CardProvider  string `json:"card_provider"`
			MpesaProvider string `json:"mpesa_provider"`
		} `json:"payment_options"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&cat1)
	if !cat1.PaymentOptions.Card || !cat1.PaymentOptions.Mpesa || cat1.PaymentOptions.MpesaProvider != PaymentProviderPaystack {
		t.Fatalf("expected paystack fallback for M-Pesa when daraja disabled, got %+v", cat1.PaymentOptions)
	}

	// Case 2: Both Paystack=true & Daraja=true -> mpesa routes to mpesa_daraja, card routes to paystack
	t.Setenv("DARAJA_ENABLED", "true")
	req2 := httptest.NewRequest("GET", "/t/"+slug+"/admin/billing/catalog", nil)
	req2.Header.Set("Authorization", "Bearer "+adminTok)
	resp2, _ := app.Test(req2, 10000)
	var cat2 struct {
		PaymentOptions struct {
			Card          bool   `json:"card"`
			Mpesa         bool   `json:"mpesa"`
			MpesaProvider string `json:"mpesa_provider"`
		} `json:"payment_options"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&cat2)
	if cat2.PaymentOptions.MpesaProvider != PaymentProviderDaraja || !cat2.PaymentOptions.Card {
		t.Fatalf("expected mpesa_daraja priority over paystack when both enabled, got %+v", cat2.PaymentOptions)
	}
}
