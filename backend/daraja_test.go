package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func setupDarajaTestEnv(t *testing.T, serverURL string) (*fiber.App, uint, string, string, string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("JWT_SECRET", "test-daraja-jwt-secret-key-1234567890")
	t.Setenv("DARAJA_ENABLED", "true")
	t.Setenv("DARAJA_ENV", "sandbox")
	t.Setenv("DARAJA_BASE_URL", serverURL)
	t.Setenv("DARAJA_CONSUMER_KEY", "test-consumer-key")
	t.Setenv("DARAJA_CONSUMER_SECRET", "test-consumer-secret")
	t.Setenv("DARAJA_SHORTCODE", "174379")
	t.Setenv("DARAJA_PASSKEY", "test-sandbox-passkey")
	t.Setenv("DARAJA_CALLBACK_BASE_URL", "https://example.test")
	t.Setenv("DARAJA_CALLBACK_TOKEN", "secret-daraja-cb-token-123")
	t.Setenv("DARAJA_C2B_ENABLED", "true")
	t.Setenv("DARAJA_RATIBA_ENABLED", "true")
	resetDarajaProviderCache()
	t.Cleanup(resetDarajaProviderCache)

	setupTestDB(t)

	var tenant Tenant
	if err := db.Where("slug = ?", defaultTenantSlug).First(&tenant).Error; err != nil {
		t.Fatalf("failed to load default tenant: %v", err)
	}
	tenant.Phone = "0712345678"
	db.Save(&tenant)

	adminUser := User{
		Email:        "daraja-admin@clinic.test",
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenant.ID,
	}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenant.ID, RoleTenantAdmin, adminUser.TokenVersion)

	platUser := User{
		Email:        "daraja-platform@platform.internal",
		Role:         RolePlatformAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     0,
	}
	db.Create(&platUser)
	platTok, _ := createPlatformAdminToken(platUser.ID, platUser.Email)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	registerPlatformRoutes(app)
	app.Post("/webhooks/payments/express/:token", darajaSTKCallbackHandler)
	app.Post("/webhooks/payments/ratiba/:token", darajaRatibaCallbackHandler)
	app.Post("/webhooks/payments/c2b/validation/:token", darajaC2BValidationHandler)
	app.Post("/webhooks/payments/c2b/confirmation/:token", darajaC2BConfirmationHandler)
	app.Post("/webhooks/mpesa/stk/:token", darajaSTKCallbackHandler)
	app.Post("/webhooks/mpesa/c2b/validation/:token", darajaC2BValidationHandler)
	app.Post("/webhooks/mpesa/c2b/confirmation/:token", darajaC2BConfirmationHandler)

	admin := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware, requireBillingActiveWrite)
	billing := admin.Group("/billing")
	billing.Get("/", requirePermission(PermBillingView), getTenantBillingHandler)
	billing.Get("/payments/:id", requirePermission(PermBillingView), getTenantPaymentStatusHandler)
	billing.Get("/invoices", requirePermission(PermBillingView), listTenantInvoicesHandler)
	billing.Post("/checkout/mpesa", requirePermission(PermBillingManage), initiateMpesaCheckoutHandler)
	billing.Post("/ratiba", requirePermission(PermBillingManage), initiateDarajaRatibaHandler)
	billing.Post("/c2b/register", requirePermission(PermBillingManage), registerDarajaC2BHandler)

	return app, tenant.ID, tenant.Slug, adminTok, platTok
}

func makeMockDarajaServer(
	t *testing.T,
	oauthCalls *int32,
	stkResultCode string,
	stkQueryAmount int,
	ratibaStatus int,
) *httptest.Server {
	t.Helper()
	var stkSeq int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/oauth/v1/generate"):
			if oauthCalls != nil {
				atomic.AddInt32(oauthCalls, 1)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "mock-daraja-oauth-token",
				"expires_in":   "3599",
			})
		case r.URL.Path == "/mpesa/stkpush/v1/processrequest":
			seq := atomic.AddInt32(&stkSeq, 1)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"MerchantRequestID":   "mr-mock-1",
				"CheckoutRequestID":   "ws_CO_mock_" + string(rune('0'+seq)),
				"ResponseCode":        "0",
				"ResponseDescription": "Success. Request accepted for processing",
				"CustomerMessage":     "Success. Request accepted for processing",
			})
		case r.URL.Path == "/mpesa/stkpushquery/v1/query":
			if stkResultCode == "PENDING" {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"errorCode":    "500.001.1001",
					"errorMessage": "The transaction is being processed",
				})
				return
			}
			resp := map[string]interface{}{
				"ResponseCode":        "0",
				"ResponseDescription": "The service request has been accepted successfully",
				"MerchantRequestID":   "mr-mock-1",
				"CheckoutRequestID":   "ws_CO_mock_1",
				"ResultCode":          stkResultCode,
				"ResultDesc":          "The service request is processed successfully.",
			}
			if stkQueryAmount > 0 {
				resp["Amount"] = stkQueryAmount
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.URL.Path == "/mpesa/c2b/v1/registerurl":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ResponseDescription": "Success",
			})
		case r.URL.Path == "/standingorder/v1/createStandingOrderExternal":
			if ratibaStatus >= 400 {
				w.WriteHeader(ratibaStatus)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"errorMessage": "Standing order not enabled for shortcode"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"ResponseCode": "0", "ResponseDescription": "Success"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func makeSTKCallbackPayload(checkoutID string, resultCode int, resultDesc string, amount int, receipt string) []byte {
	items := []map[string]interface{}{
		{"Name": "Amount", "Value": amount},
	}
	if receipt != "" {
		items = append(items, map[string]interface{}{"Name": "MpesaReceiptNumber", "Value": receipt})
	}
	payload := map[string]interface{}{
		"Body": map[string]interface{}{
			"stkCallback": map[string]interface{}{
				"MerchantRequestID": "mr-mock-1",
				"CheckoutRequestID": checkoutID,
				"ResultCode":        resultCode,
				"ResultDesc":        resultDesc,
				"CallbackMetadata": map[string]interface{}{
					"Item": items,
				},
			},
		},
	}
	b, _ := json.Marshal(payload)
	return b
}

func TestDarajaPhoneNormalisationAndMasking(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"0712345678", "254712345678", false},
		{"0112345678", "254112345678", false},
		{"+254712345678", "254712345678", false},
		{"254 712-345-678", "254712345678", false},
		{"712345678", "254712345678", false},
		{"112345678", "254112345678", false},
		{"0812345678", "", true},
		{"071234", "", true},
		{"+14155552671", "", true},
		{"", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeKenyanPhone(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("NormalizeKenyanPhone(%q) expected error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("NormalizeKenyanPhone(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	if got := MaskPhoneNumber("254712345678"); got != "***678" {
		t.Fatalf("expected ***678, got %q", got)
	}
	if got := MaskPhoneNumber("12"); got != "**" {
		t.Fatalf("expected **, got %q", got)
	}
}

func TestDarajaConfigValidation(t *testing.T) {
	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("DARAJA_ENABLED", "true")
	t.Setenv("DARAJA_ENV", "sandbox")
	t.Setenv("DARAJA_CONSUMER_KEY", "")
	t.Setenv("DARAJA_CONSUMER_SECRET", "sec")
	t.Setenv("DARAJA_SHORTCODE", "174379")
	t.Setenv("DARAJA_PASSKEY", "pass")
	t.Setenv("DARAJA_CALLBACK_BASE_URL", "https://example.test")
	t.Setenv("DARAJA_CALLBACK_TOKEN", "tok")

	if err := validateBillingConfig("development"); err == nil {
		t.Fatalf("expected error when DARAJA_CONSUMER_KEY is empty")
	}

	t.Setenv("DARAJA_CONSUMER_KEY", "key")
	if err := validateBillingConfig("production"); err == nil {
		t.Fatalf("expected error rejecting sandbox/174379 when APP_ENV=production")
	}

	t.Setenv("DARAJA_ENV", "production")
	t.Setenv("DARAJA_SHORTCODE", "600123")
	if err := validateBillingConfig("development"); err == nil {
		t.Fatalf("expected error rejecting production Daraja keys when APP_ENV=development")
	}
	if err := validateBillingConfig("production"); err != nil {
		t.Fatalf("expected valid production Daraja config, got %v", err)
	}
}

func TestDarajaHappyPathOAuthCacheReplayAndMaskedLogging(t *testing.T) {
	var oauthCalls int32
	srv := makeMockDarajaServer(t, &oauthCalls, "0", 500, 400)
	defer srv.Close()

	app, tenantID, slug, adminTok, _ := setupDarajaTestEnv(t, srv.URL)

	// Grant baseline 0 credits by clearing signup grant so we assert exact +20 from pack_20
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	rawPhone := "0712345678"
	req := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/mpesa",
		strings.NewReader(`{"kind":"pack","item":"pack_20","phone":"`+rawPhone+`"}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 10000)
	if err != nil {
		t.Fatalf("checkout request error: %v", err)
	}
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var initBody struct {
		PaymentID         uint   `json:"payment_id"`
		CheckoutRequestID string `json:"checkout_request_id"`
		MaskedPhone       string `json:"masked_phone"`
		AmountKES         int    `json:"amount_kes"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initBody)
	if initBody.PaymentID == 0 || initBody.CheckoutRequestID == "" || initBody.MaskedPhone != "***678" || initBody.AmountKES != 500 {
		t.Fatalf("unexpected checkout response: %+v", initBody)
	}

	// Send STK Callback (Pack 20 = 500 KES)
	cbPayload := makeSTKCallbackPayload(initBody.CheckoutRequestID, 0, "Success", 500, "QBC12345XY")
	cbReq := httptest.NewRequest("POST", "/webhooks/mpesa/stk/secret-daraja-cb-token-123", bytes.NewReader(cbPayload))
	cbReq.Header.Set("Content-Type", "application/json")
	cbResp, err := app.Test(cbReq, 10000)
	if err != nil || cbResp.StatusCode != 200 {
		t.Fatalf("callback failed: status=%v err=%v", cbResp, err)
	}

	// Verify OAuth token was cached across Initiate + Verify (1 OAuth request total)
	if atomic.LoadInt32(&oauthCalls) != 1 {
		t.Fatalf("expected 1 cached OAuth request across Initiate+Verify, got %d", oauthCalls)
	}

	// Poll payment status endpoint
	pollReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing/payments/%d", slug, initBody.PaymentID), nil)
	pollReq.Header.Set("Authorization", "Bearer "+adminTok)
	pollResp, _ := app.Test(pollReq, 10000)
	if pollResp.StatusCode != 200 {
		t.Fatalf("expected poll 200, got %d", pollResp.StatusCode)
	}

	var p Payment
	if err := db.First(&p, initBody.PaymentID).Error; err != nil {
		t.Fatalf("failed loading payment: %v", err)
	}
	if p.Status != PaymentStatusSucceeded || p.ReceiptNumber == nil || *p.ReceiptNumber != "QBC12345XY" || p.MaskedPhone != "***678" {
		t.Fatalf("unexpected fulfilled payment: %+v", p)
	}

	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 20 {
		t.Fatalf("expected 20 credits after pack_20 fulfillment, got %d", bal)
	}

	var invCount int64
	db.Model(&Invoice{}).Where("tenant_id = ? AND payment_id = ?", tenantID, p.ID).Count(&invCount)
	if invCount != 1 {
		t.Fatalf("expected 1 invoice issued, got %d", invCount)
	}

	// Replay the exact same callback -> idempotent (no duplicate credits or invoice)
	cbReq2 := httptest.NewRequest("POST", "/webhooks/mpesa/stk/secret-daraja-cb-token-123", bytes.NewReader(cbPayload))
	cbReq2.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(cbReq2, 10000)

	_, _, balAfterReplay, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if balAfterReplay != 20 {
		t.Fatalf("replayed callback double-credited! balance=%d", balAfterReplay)
	}

	// Ensure full phone number was NEVER logged or stored
	logs := logBuf.String()
	if strings.Contains(logs, "254712345678") || strings.Contains(logs, "0712345678") {
		t.Fatalf("full phone number leaked into logs: %s", logs)
	}
	// Reset output explicitly in case os.Stderr checks happen elsewhere
	log.SetOutput(os.Stderr)
}

func TestDarajaPlanActivationFlow(t *testing.T) {
	srv := makeMockDarajaServer(t, nil, "0", 1000, 400)
	defer srv.Close()
	app, tenantID, slug, adminTok, _ := setupDarajaTestEnv(t, srv.URL)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	req := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/mpesa",
		strings.NewReader(`{"kind":"plan","item":"starter","phone":"254112345678"}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, _ := app.Test(req, 10000)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected 201 for plan checkout, got %d", resp.StatusCode)
	}
	var out struct {
		CheckoutRequestID string `json:"checkout_request_id"`
		MaskedPhone       string `json:"masked_phone"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.MaskedPhone != "***678" {
		t.Fatalf("expected ***678, got %q", out.MaskedPhone)
	}

	cb := makeSTKCallbackPayload(out.CheckoutRequestID, 0, "Success", 1000, "QBCPLAN001")
	cbReq := httptest.NewRequest("POST", "/webhooks/mpesa/stk/secret-daraja-cb-token-123", bytes.NewReader(cb))
	cbReq.Header.Set("Content-Type", "application/json")
	cbResp, _ := app.Test(cbReq, 10000)
	if cbResp.StatusCode != 200 {
		t.Fatalf("expected 200 on plan callback, got %d", cbResp.StatusCode)
	}

	var sub Subscription
	if err := db.Where("tenant_id = ?", tenantID).First(&sub).Error; err != nil {
		t.Fatalf("expected subscription created, got %v", err)
	}
	if sub.Plan != "starter" || sub.Status != SubStatusActive || sub.Provider != PaymentProviderDaraja {
		t.Fatalf("unexpected subscription state: %+v", sub)
	}
	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 50 {
		t.Fatalf("expected 50 starter plan credits, got %d", bal)
	}
}

func TestDarajaSecurityForgedTokenUnknownPaymentDisagreeingQueryAndAmountMismatch(t *testing.T) {
	srv := makeMockDarajaServer(t, nil, "0", 0, 400)
	defer srv.Close()
	app, tenantID, _, _, platTok := setupDarajaTestEnv(t, srv.URL)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	// 1. Forged callback token -> 401
	forgedReq := httptest.NewRequest("POST", "/webhooks/mpesa/stk/wrong-token",
		bytes.NewReader(makeSTKCallbackPayload("ws_forged", 0, "Success", 500, "RCP1")))
	forgedReq.Header.Set("Content-Type", "application/json")
	forgedResp, _ := app.Test(forgedReq, 10000)
	if forgedResp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected 401 for forged token, got %d", forgedResp.StatusCode)
	}

	// 2. Callback with no matching pending payment -> Accepted but grants nothing
	unknownReq := httptest.NewRequest("POST", "/webhooks/mpesa/stk/secret-daraja-cb-token-123",
		bytes.NewReader(makeSTKCallbackPayload("ws_unknown_999", 0, "Success", 500, "RCP2")))
	unknownReq.Header.Set("Content-Type", "application/json")
	unknownResp, _ := app.Test(unknownReq, 10000)
	if unknownResp.StatusCode != 200 {
		t.Fatalf("expected 200 ack for unknown payment, got %d", unknownResp.StatusCode)
	}
	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 0 {
		t.Fatalf("expected 0 credits for unknown callback, got %d", bal)
	}

	// 3. Amount mismatch -> Payment status becomes amount_mismatch, zero credits, audit logged & visible in platform
	pMismatch := Payment{
		TenantID:    tenantID,
		Provider:    PaymentProviderDaraja,
		Kind:        PaymentKindPack,
		Item:        "pack_20", // catalogue = 500 KES
		AmountKES:   500,
		Status:      PaymentStatusPending,
		ProviderRef: "ws_CO_mismatch",
		MaskedPhone: "***678",
	}
	db.Create(&pMismatch)
	mmReq := httptest.NewRequest("POST", "/webhooks/mpesa/stk/secret-daraja-cb-token-123",
		bytes.NewReader(makeSTKCallbackPayload("ws_CO_mismatch", 0, "Success", 100, "RCP_MM")))
	mmReq.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(mmReq, 10000)

	db.First(&pMismatch, pMismatch.ID)
	if pMismatch.Status != PaymentStatusAmountMismatch {
		t.Fatalf("expected amount_mismatch, got %s", pMismatch.Status)
	}
	_, _, bal, _, _ = ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 0 {
		t.Fatalf("expected 0 credits on amount mismatch, got %d", bal)
	}

	platReq := httptest.NewRequest("GET", "/platform/billing/payments?status=amount_mismatch", nil)
	platReq.Header.Set("Authorization", "Bearer "+platTok)
	platResp, _ := app.Test(platReq, 10000)
	if platResp.StatusCode != 200 {
		t.Fatalf("expected 200 on platform mismatch endpoint, got %d", platResp.StatusCode)
	}
	var listed []Payment
	_ = json.NewDecoder(platResp.Body).Decode(&listed)
	if len(listed) != 1 || listed[0].ID != pMismatch.ID {
		t.Fatalf("expected amount_mismatch payment in platform view, got %+v", listed)
	}

	// 4. STK Query disagrees with callback (callback says 0, query says 1032 cancelled)
	disagreeSrv := makeMockDarajaServer(t, nil, "1032", 0, 400)
	defer disagreeSrv.Close()
	t.Setenv("DARAJA_BASE_URL", disagreeSrv.URL)
	resetDarajaProviderCache()

	pDisagree := Payment{
		TenantID:    tenantID,
		Provider:    PaymentProviderDaraja,
		Kind:        PaymentKindPack,
		Item:        "pack_20",
		AmountKES:   500,
		Status:      PaymentStatusPending,
		ProviderRef: "ws_CO_disagree",
		MaskedPhone: "***678",
	}
	db.Create(&pDisagree)
	disReq := httptest.NewRequest("POST", "/webhooks/mpesa/stk/secret-daraja-cb-token-123",
		bytes.NewReader(makeSTKCallbackPayload("ws_CO_disagree", 0, "Success", 500, "RCP_DISAGREE")))
	disReq.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(disReq, 10000)

	db.First(&pDisagree, pDisagree.ID)
	if pDisagree.Status == PaymentStatusSucceeded {
		t.Fatalf("must not mark succeeded when STK Query disagrees")
	}
	_, _, bal, _, _ = ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 0 {
		t.Fatalf("must not credit when STK Query disagrees, got balance=%d", bal)
	}
}

func TestDarajaResultCodeMappings(t *testing.T) {
	codes := []struct {
		code   string
		substr string
	}{
		{"1", "Insufficient"},
		{"1032", "Cancelled"},
		{"1037", "timed out"},
		{"2001", "Wrong M-Pesa PIN"},
		{"9999", "code 9999"},
	}
	for _, tc := range codes {
		st, desc := mapDarajaResultCode(tc.code, "Gateway raw")
		if st != PaymentStatusFailed || !strings.Contains(desc, tc.substr) {
			t.Fatalf("mapDarajaResultCode(%s) = (%s, %q), expected failed containing %q", tc.code, st, desc, tc.substr)
		}
	}
	if st, desc := mapDarajaResultCode("4999", ""); st != PaymentStatusPending || desc == "" {
		t.Fatalf("mapDarajaResultCode(4999) = (%s, %q), expected pending", st, desc)
	}
	if st, _ := mapDarajaResultCode("5001", "The transaction is still under processing"); st != PaymentStatusPending {
		t.Fatalf("expected 'still under processing' desc to stay pending, got %s", st)
	}
}

func TestDarajaPendingExpiryAfterThreeMinutes(t *testing.T) {
	srv := makeMockDarajaServer(t, nil, "PENDING", 0, 400)
	defer srv.Close()
	_, tenantID, _, _, _ := setupDarajaTestEnv(t, srv.URL)

	now := time.Now().UTC()
	oldPending := Payment{
		TenantID:    tenantID,
		Provider:    PaymentProviderDaraja,
		Kind:        PaymentKindPack,
		Item:        "pack_20",
		AmountKES:   500,
		Status:      PaymentStatusPending,
		ProviderRef: "ws_CO_old_pending",
		CreatedAt:   now.Add(-4 * time.Minute),
	}
	freshPending := Payment{
		TenantID:    tenantID,
		Provider:    PaymentProviderDaraja,
		Kind:        PaymentKindPack,
		Item:        "pack_20",
		AmountKES:   500,
		Status:      PaymentStatusPending,
		ProviderRef: "ws_CO_fresh_pending",
		CreatedAt:   now.Add(-1 * time.Minute),
	}
	db.Create(&oldPending)
	db.Create(&freshPending)

	if err := VerifyPendingDarajaPayments(now, getDarajaProvider()); err != nil {
		t.Fatalf("VerifyPendingDarajaPayments failed: %v", err)
	}

	db.First(&oldPending, oldPending.ID)
	db.First(&freshPending, freshPending.ID)
	if oldPending.Status != PaymentStatusExpired {
		t.Fatalf("expected old pending payment to expire, got %s", oldPending.Status)
	}
	if freshPending.Status != PaymentStatusPending {
		t.Fatalf("expected fresh pending payment to stay pending, got %s", freshPending.Status)
	}
}

func TestDarajaC2BFallbackAndUnallocated(t *testing.T) {
	srv := makeMockDarajaServer(t, nil, "0", 500, 400)
	defer srv.Close()
	app, tenantID, slug, adminTok, platTok := setupDarajaTestEnv(t, srv.URL)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	regReq := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/c2b/register", nil)
	regReq.Header.Set("Authorization", "Bearer "+adminTok)
	regResp, _ := app.Test(regReq, 10000)
	if regResp.StatusCode != 200 {
		t.Fatalf("expected C2B register 200, got %d", regResp.StatusCode)
	}

	// Matched C2B payment by tenant slug + exact pack amount (500 KES -> 20 credits)
	matchedBody := `{"TransID":"C2B_MATCH_1","TransAmount":500,"BillRefNumber":"` + slug + `","MSISDN":"254712345678"}`
	c2bReq := httptest.NewRequest("POST", "/webhooks/mpesa/c2b/confirmation/secret-daraja-cb-token-123", strings.NewReader(matchedBody))
	c2bReq.Header.Set("Content-Type", "application/json")
	c2bResp, _ := app.Test(c2bReq, 10000)
	if c2bResp.StatusCode != 200 {
		t.Fatalf("expected 200 on matched C2B, got %d", c2bResp.StatusCode)
	}
	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 20 {
		t.Fatalf("expected 20 credits from C2B pack_20, got %d", bal)
	}

	// Unmatched C2B payment goes to unallocated list visible only to platform admin
	unmatchedBody := `{"TransID":"C2B_UNMATCH_1","TransAmount":750,"BillRefNumber":"UNKNOWN_REF","MSISDN":"254712345678"}`
	uReq := httptest.NewRequest("POST", "/webhooks/mpesa/c2b/confirmation/secret-daraja-cb-token-123", strings.NewReader(unmatchedBody))
	uReq.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(uReq, 10000)

	platReq := httptest.NewRequest("GET", "/platform/billing/unallocated", nil)
	platReq.Header.Set("Authorization", "Bearer "+platTok)
	platResp, _ := app.Test(platReq, 10000)
	var unalloc []UnallocatedPayment
	_ = json.NewDecoder(platResp.Body).Decode(&unalloc)
	if len(unalloc) != 1 || unalloc[0].TransID != "C2B_UNMATCH_1" || unalloc[0].MaskedPhone != "***678" {
		t.Fatalf("expected unallocated C2B record with masked phone, got %+v", unalloc)
	}
}

func TestDarajaRatibaFallbackAndSTKRenewalAttempts(t *testing.T) {
	// Ratiba returns 400 -> fallback to STK renewals; STK initiation succeeds
	srv := makeMockDarajaServer(t, nil, "0", 1000, 400)
	defer srv.Close()
	app, tenantID, slug, adminTok, _ := setupDarajaTestEnv(t, srv.URL)

	now := time.Now().UTC()
	sub := Subscription{
		TenantID:    tenantID,
		Plan:        "starter",
		Status:      SubStatusActive,
		Provider:    PaymentProviderDaraja,
		PeriodStart: now.AddDate(0, -1, 0),
		PeriodEnd:   now.Add(48 * time.Hour), // Within 3 days before due date
	}
	db.Create(&sub)

	ratReq := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/ratiba",
		strings.NewReader(`{"plan":"starter","phone":"0712345678"}`))
	ratReq.Header.Set("Authorization", "Bearer "+adminTok)
	ratReq.Header.Set("Content-Type", "application/json")
	ratResp, _ := app.Test(ratReq, 10000)
	if ratResp.StatusCode != 200 {
		t.Fatalf("expected 200 Ratiba fallback response, got %d", ratResp.StatusCode)
	}
	var ratOut struct {
		RatibaEnabled bool   `json:"ratiba_enabled"`
		Fallback      string `json:"fallback"`
	}
	_ = json.NewDecoder(ratResp.Body).Decode(&ratOut)
	if ratOut.RatibaEnabled || ratOut.Fallback != "stk_renewal" {
		t.Fatalf("expected stk_renewal fallback, got %+v", ratOut)
	}

	// Simulate renewal passes on daytime EAT (10:00 Nairobi) at due date (+0), +1d, +3d, +5d; max 3 STK attempts should be created
	loc := getAppLocation()
	baseDay := time.Date(2026, 6, 15, 10, 0, 0, 0, loc).UTC()
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Updates(map[string]interface{}{
		"period_start": baseDay.AddDate(0, -1, 0),
		"period_end":   baseDay,
		"paid_until":   baseDay,
	})
	provider := getDarajaProvider()
	for _, offsetDays := range []int{0, 1, 3, 5} {
		if err := RunDarajaSubscriptionRenewals(baseDay.AddDate(0, 0, offsetDays), provider); err != nil {
			t.Fatalf("renewal pass +%dd failed: %v", offsetDays, err)
		}
	}
	var attempts int64
	db.Model(&Payment{}).Where("tenant_id = ? AND kind = ? AND item = ?", tenantID, PaymentKindPlan, "starter").Count(&attempts)
	if attempts != 3 {
		t.Fatalf("expected max 3 STK renewal attempts, got %d", attempts)
	}
}

func TestDarajaProductionBuyGoodsNeutralCallbackHTTP500PendingAndErrorPropagation(t *testing.T) {
	var capturedSTKPayload map[string]interface{}
	var oauthSeq int32
	var stkRetryOn401 int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/oauth/v1/generate"):
			if r.URL.Query().Get("fail") == "1" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"errorCode":    "400.008.02",
					"errorMessage": "Invalid Authentication passed",
				})
				return
			}
			n := atomic.AddInt32(&oauthSeq, 1)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": fmt.Sprintf("tok-%d", n),
				"expires_in":   "3599",
			})
		case r.URL.Path == "/mpesa/stkpush/v1/processrequest":
			// First call with tok-1 returns 401 to verify automatic OAuth token invalidation + retry
			if r.Header.Get("Authorization") == "Bearer tok-1" && atomic.AddInt32(&stkRetryOn401, 1) == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"errorCode":    "404.001.03",
					"errorMessage": "Invalid Access Token",
				})
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&capturedSTKPayload)
			if capturedSTKPayload["AccountReference"] == "bad-cb" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"errorCode":    "400.002.02",
					"errorMessage": "Bad Request - Invalid CallBackURL",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"MerchantRequestID":   "mr-prod-1",
				"CheckoutRequestID":   "ws_CO_prod_till_1",
				"ResponseCode":        "0",
				"ResponseDescription": "Success",
				"CustomerMessage":     "Success",
			})
		case r.URL.Path == "/mpesa/stkpushquery/v1/query":
			var q map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q["CheckoutRequestID"] == "ws_CO_4999_pending" {
				// Safaricom live STK Query returns ResultCode 4999 while user is still entering PIN
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"ResponseCode":        "0",
					"ResponseDescription": "The service request has been accepted successfully",
					"MerchantRequestID":   "mr-prod-4999",
					"CheckoutRequestID":   "ws_CO_4999_pending",
					"ResultCode":          "4999",
					"ResultDesc":          "",
				})
				return
			}
			if q["CheckoutRequestID"] == "ws_CO_http500_pending" {
				// Real Safaricom returns HTTP 500 JSON for in-progress STK queries
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"requestId":    "req-500",
					"errorCode":    "500.001.1001",
					"errorMessage": "The transaction is being processed",
				})
				return
			}
			// Real Safaricom STK Query often returns ResultCode=0 without Amount/ReceiptNumber
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ResponseCode":        "0",
				"ResponseDescription": "The service request has been accepted successfully",
				"MerchantRequestID":   "mr-prod-1",
				"CheckoutRequestID":   q["CheckoutRequestID"],
				"ResultCode":          "0",
				"ResultDesc":          "The service request is processed successfully.",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	app, tenantID, slug, adminTok, _ := setupDarajaTestEnv(t, srv.URL)
	db.Where("tenant_id = ?", tenantID).Delete(&CreditLot{})

	// 1. Production config validations: BuyGoods allowed, http:// & forbidden 'mpesa' rejected
	t.Setenv("DARAJA_ENV", "production")
	t.Setenv("DARAJA_SHORTCODE", "800100")
	t.Setenv("DARAJA_PARTYB", "900200")
	t.Setenv("DARAJA_TRANSACTION_TYPE", "CustomerBuyGoodsOnline")
	t.Setenv("DARAJA_CALLBACK_BASE_URL", "https://api.booka.co.ke")
	if err := validateBillingConfig("production"); err != nil {
		t.Fatalf("expected valid BuyGoods production config, got %v", err)
	}
	t.Setenv("DARAJA_CALLBACK_BASE_URL", "http://api.booka.co.ke")
	if err := validateBillingConfig("production"); err == nil {
		t.Fatalf("expected non-HTTPS callback base URL to be rejected in production")
	}
	t.Setenv("DARAJA_CALLBACK_BASE_URL", "https://mpesa.booka.co.ke")
	if err := validateBillingConfig("production"); err == nil {
		t.Fatalf("expected callback URL containing 'mpesa' to be rejected in production")
	}
	t.Setenv("DARAJA_TRANSACTION_TYPE", "InvalidType")
	if err := validateBillingConfig("production"); err == nil {
		t.Fatalf("expected invalid DARAJA_TRANSACTION_TYPE to be rejected")
	}

	// Restore valid BuyGoods Till test env (keeping APP_ENV=development for test server)
	t.Setenv("APP_ENV", "development")
	t.Setenv("DARAJA_ENV", "sandbox")
	t.Setenv("DARAJA_TRANSACTION_TYPE", "CustomerBuyGoodsOnline")
	t.Setenv("DARAJA_SHORTCODE", "800100")
	t.Setenv("DARAJA_PARTYB", "900200")
	t.Setenv("DARAJA_CALLBACK_BASE_URL", "https://api.booka.co.ke/")
	resetDarajaProviderCache()

	// 2. Verify CustomerBuyGoodsOnline, PartyB till, neutral CallBackURL, and 401 token refresh
	req := httptest.NewRequest("POST", "/t/"+slug+"/admin/billing/checkout/mpesa",
		strings.NewReader(`{"kind":"pack","item":"pack_20","phone":"0712345678"}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 10000)
	if err != nil || resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected 201 after 401 refresh, got status=%v err=%v", resp.StatusCode, err)
	}
	if atomic.LoadInt32(&oauthSeq) != 2 {
		t.Fatalf("expected 2 OAuth calls after 401 refresh, got %d", oauthSeq)
	}
	if capturedSTKPayload["TransactionType"] != "CustomerBuyGoodsOnline" {
		t.Fatalf("expected CustomerBuyGoodsOnline, got %v", capturedSTKPayload["TransactionType"])
	}
	if capturedSTKPayload["BusinessShortCode"] != "800100" || capturedSTKPayload["PartyB"] != "900200" {
		t.Fatalf("expected ShortCode=800100 PartyB=900200, got BusinessShortCode=%v PartyB=%v",
			capturedSTKPayload["BusinessShortCode"], capturedSTKPayload["PartyB"])
	}
	cbURL, _ := capturedSTKPayload["CallBackURL"].(string)
	wantCB := "https://api.booka.co.ke/webhooks/payments/express/secret-daraja-cb-token-123"
	if cbURL != wantCB || strings.Contains(strings.ToLower(cbURL), "mpesa") {
		t.Fatalf("expected neutral callback URL %q without 'mpesa', got %q", wantCB, cbURL)
	}

	// 3. Verify neutral callback path fulfills payment cleanly
	cbPayload := makeSTKCallbackPayload("ws_CO_prod_till_1", 0, "Success", 500, "RCDLIVE001")
	cbReq := httptest.NewRequest("POST", "/webhooks/payments/express/secret-daraja-cb-token-123", bytes.NewReader(cbPayload))
	cbReq.Header.Set("Content-Type", "application/json")
	cbResp, _ := app.Test(cbReq, 10000)
	if cbResp.StatusCode != 200 {
		t.Fatalf("expected 200 on neutral callback endpoint, got %d", cbResp.StatusCode)
	}
	_, _, bal, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if bal != 20 {
		t.Fatalf("expected 20 credits after neutral callback, got %d", bal)
	}

	// 4. Verify Safaricom HTTP 500 (500.001.1001) & ResultCode 4999 return PaymentStatusPending with nil error
	provider := getDarajaProvider()
	vRes, vErr := provider.Verify(context.Background(), "ws_CO_http500_pending")
	if vErr != nil || vRes.Status != PaymentStatusPending || vRes.ResultCode != "500.001.1001" {
		t.Fatalf("expected HTTP 500 500.001.1001 to return PaymentStatusPending without error, got res=%+v err=%v", vRes, vErr)
	}
	pending4999 := Payment{
		TenantID:    tenantID,
		Provider:    PaymentProviderDaraja,
		Kind:        PaymentKindPack,
		Item:        "pack_20",
		AmountKES:   500,
		Status:      PaymentStatusPending,
		ProviderRef: "ws_CO_4999_pending",
		MaskedPhone: "***678",
		CreatedAt:   time.Now().UTC().Add(-10 * time.Second),
	}
	db.Create(&pending4999)
	p4999Req := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing/payments/%d", slug, pending4999.ID), nil)
	p4999Req.Header.Set("Authorization", "Bearer "+adminTok)
	p4999Resp, _ := app.Test(p4999Req, 10000)
	var out4999 Payment
	_ = json.NewDecoder(p4999Resp.Body).Decode(&out4999)
	if out4999.Status != PaymentStatusPending {
		t.Fatalf("expected ResultCode 4999 to keep payment pending instead of failing, got status=%s desc=%q", out4999.Status, out4999.ResultDesc)
	}

	// 5. Verify Safaricom STK Push rejection surfaces exact errorCode & errorMessage
	_, stkErr := provider.Initiate(context.Background(), InitiateCheckoutInput{
		Tenant:  Tenant{ID: tenantID, Slug: "bad-cb"},
		Payment: Payment{AmountKES: 500},
		Phone:   "0712345678",
	})
	if stkErr == nil || !strings.Contains(stkErr.Error(), "400.002.02") || !strings.Contains(stkErr.Error(), "Invalid CallBackURL") {
		t.Fatalf("expected propagated Safaricom error message, got %v", stkErr)
	}

	// 6. Verify active polling fallback resolves a >=6s old pending payment without needing webhook callback
	pollPayment := Payment{
		TenantID:    tenantID,
		Provider:    PaymentProviderDaraja,
		Kind:        PaymentKindPack,
		Item:        "pack_20",
		AmountKES:   500,
		Status:      PaymentStatusPending,
		ProviderRef: "ws_CO_poll_fallback_1",
		MaskedPhone: "***678",
		CreatedAt:   time.Now().UTC().Add(-10 * time.Second),
	}
	db.Create(&pollPayment)
	pollReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing/payments/%d", slug, pollPayment.ID), nil)
	pollReq.Header.Set("Authorization", "Bearer "+adminTok)
	pollResp, _ := app.Test(pollReq, 10000)
	if pollResp.StatusCode != 200 {
		t.Fatalf("expected 200 from poll endpoint, got %d", pollResp.StatusCode)
	}
	var updated Payment
	_ = json.NewDecoder(pollResp.Body).Decode(&updated)
	if updated.Status != PaymentStatusSucceeded {
		t.Fatalf("expected active poll fallback to fulfill payment, got status=%s (%s)", updated.Status, updated.ResultDesc)
	}
	_, _, balAfterPoll, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if balAfterPoll != 40 {
		t.Fatalf("expected 40 total credits after poll fallback, got %d", balAfterPoll)
	}
}
