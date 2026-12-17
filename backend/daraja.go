package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DarajaSandboxBaseURL    = "https://sandbox.safaricom.co.ke"
	DarajaProductionBaseURL = "https://api.safaricom.co.ke"

	// Neutral webhook paths avoiding Safaricom's forbidden URL keywords ("mpesa", "safaricom", "query", "sql", "cmd", "exec")
	darajaExpressCallbackPath = "/webhooks/payments/express/"
	darajaRatibaCallbackPath  = "/webhooks/payments/ratiba/"
	darajaC2BConfirmationPath = "/webhooks/payments/c2b/confirmation/"
	darajaC2BValidationPath   = "/webhooks/payments/c2b/validation/"
)

var darajaEATZone = time.FixedZone("EAT", 3*3600)

// DarajaProvider implements PaymentProvider for Safaricom M-Pesa Daraja (STK Push, STK Query, C2B, Ratiba).
type DarajaProvider struct {
	BaseURL         string
	ConsumerKey     string
	ConsumerSecret  string
	ShortCode       string
	PartyB          string
	TransactionType string
	Passkey         string
	CallbackBaseURL string
	CallbackToken   string
	HTTPClient      *http.Client

	tokenMu     sync.Mutex
	accessToken string
	expiresAt   time.Time
}

var (
	defaultDarajaMu       sync.Mutex
	defaultDarajaInstance *DarajaProvider
)

func normalizeDarajaTransactionType(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "CustomerPayBillOnline", nil
	}
	switch strings.ToLower(trimmed) {
	case "customerpaybillonline", "paybill":
		return "CustomerPayBillOnline", nil
	case "customerbuygoodsonline", "buygoods", "till":
		return "CustomerBuyGoodsOnline", nil
	default:
		return "", fmt.Errorf("DARAJA_TRANSACTION_TYPE must be 'CustomerPayBillOnline' or 'CustomerBuyGoodsOnline'")
	}
}

// getDarajaProvider returns a singleton DarajaProvider initialized from environment variables.
// Note: if base env changes across tests, resetDarajaProviderCache resets the cached instance/token.
func getDarajaProvider() *DarajaProvider {
	defaultDarajaMu.Lock()
	defer defaultDarajaMu.Unlock()

	env := strings.ToLower(strings.TrimSpace(os.Getenv("DARAJA_ENV")))
	base := DarajaSandboxBaseURL
	if env == "production" {
		base = DarajaProductionBaseURL
	}
	if override := strings.TrimSpace(os.Getenv("DARAJA_BASE_URL")); override != "" {
		base = strings.TrimRight(override, "/")
	}

	consumerKey := strings.TrimSpace(os.Getenv("DARAJA_CONSUMER_KEY"))
	consumerSecret := strings.TrimSpace(os.Getenv("DARAJA_CONSUMER_SECRET"))
	shortCode := strings.TrimSpace(os.Getenv("DARAJA_SHORTCODE"))
	partyB := strings.TrimSpace(os.Getenv("DARAJA_PARTYB"))
	if partyB == "" {
		partyB = shortCode
	}
	txType, err := normalizeDarajaTransactionType(os.Getenv("DARAJA_TRANSACTION_TYPE"))
	if err != nil {
		txType = "CustomerPayBillOnline"
	}
	passkey := strings.TrimSpace(os.Getenv("DARAJA_PASSKEY"))
	callbackBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_BASE_URL")), "/")
	callbackToken := strings.TrimSpace(os.Getenv("DARAJA_CALLBACK_TOKEN"))

	if defaultDarajaInstance != nil &&
		defaultDarajaInstance.BaseURL == base &&
		defaultDarajaInstance.ConsumerKey == consumerKey &&
		defaultDarajaInstance.ConsumerSecret == consumerSecret &&
		defaultDarajaInstance.ShortCode == shortCode &&
		defaultDarajaInstance.PartyB == partyB &&
		defaultDarajaInstance.TransactionType == txType &&
		defaultDarajaInstance.Passkey == passkey &&
		defaultDarajaInstance.CallbackBaseURL == callbackBaseURL &&
		defaultDarajaInstance.CallbackToken == callbackToken {
		return defaultDarajaInstance
	}

	defaultDarajaInstance = &DarajaProvider{
		BaseURL:         base,
		ConsumerKey:     consumerKey,
		ConsumerSecret:  consumerSecret,
		ShortCode:       shortCode,
		PartyB:          partyB,
		TransactionType: txType,
		Passkey:         passkey,
		CallbackBaseURL: callbackBaseURL,
		CallbackToken:   callbackToken,
		HTTPClient:      &http.Client{Timeout: 10 * time.Second},
	}
	return defaultDarajaInstance
}

func resetDarajaProviderCache() {
	defaultDarajaMu.Lock()
	defaultDarajaInstance = nil
	defaultDarajaMu.Unlock()
}

func (d *DarajaProvider) Name() string {
	return PaymentProviderDaraja
}

func (d *DarajaProvider) httpClient() *http.Client {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (d *DarajaProvider) stkPassword(timestamp string) string {
	raw := d.ShortCode + d.Passkey + timestamp
	return base64.StdEncoding.EncodeToString([]byte(raw))
}

func (d *DarajaProvider) nairobiTimestamp() string {
	loc, err := time.LoadLocation("Africa/Nairobi")
	if err != nil {
		loc = darajaEATZone
	}
	return time.Now().In(loc).Format("20060102150405")
}

func (d *DarajaProvider) resolvedTransactionType() string {
	if strings.TrimSpace(d.TransactionType) != "" {
		return strings.TrimSpace(d.TransactionType)
	}
	return "CustomerPayBillOnline"
}

func (d *DarajaProvider) resolvedPartyB() string {
	if strings.TrimSpace(d.PartyB) != "" {
		return strings.TrimSpace(d.PartyB)
	}
	return strings.TrimSpace(d.ShortCode)
}

func (d *DarajaProvider) invalidateAccessToken() {
	d.tokenMu.Lock()
	d.accessToken = ""
	d.expiresAt = time.Time{}
	d.tokenMu.Unlock()
}

func parseDarajaAPIError(body []byte) (string, string) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "", ""
	}
	var parsed struct {
		ErrorCode           string `json:"errorCode"`
		ErrorMessage        string `json:"errorMessage"`
		ResponseCode        string `json:"ResponseCode"`
		ResponseDescription string `json:"ResponseDescription"`
		Fault               *struct {
			FaultString string `json:"faultstring"`
		} `json:"fault"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil {
		code := strings.TrimSpace(parsed.ErrorCode)
		if code == "" {
			code = strings.TrimSpace(parsed.ResponseCode)
		}
		msg := strings.TrimSpace(parsed.ErrorMessage)
		if msg == "" {
			msg = strings.TrimSpace(parsed.ResponseDescription)
		}
		if msg == "" && parsed.Fault != nil {
			msg = strings.TrimSpace(parsed.Fault.FaultString)
		}
		return code, msg
	}
	if len(trimmed) > 200 {
		trimmed = trimmed[:200] + "..."
	}
	return "", trimmed
}

func formatDarajaHTTPError(op string, status int, body []byte) error {
	code, msg := parseDarajaAPIError(body)
	switch {
	case code != "" && msg != "":
		return fmt.Errorf("%s (HTTP %d, %s): %s", op, status, code, msg)
	case msg != "":
		return fmt.Errorf("%s (HTTP %d): %s", op, status, msg)
	default:
		return fmt.Errorf("%s failed with HTTP %d", op, status)
	}
}

func (d *DarajaProvider) doBearerJSON(ctx context.Context, method, path string, payload interface{}) (int, []byte, error) {
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	endpoint := strings.TrimRight(d.BaseURL, "/") + path

	for attempt := 0; attempt < 2; attempt++ {
		token, err := d.GetAccessToken(ctx)
		if err != nil {
			return 0, nil, err
		}

		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(rawPayload))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")

		resp, err := d.httpClient().Do(req)
		if err != nil {
			return 0, nil, err
		}
		respBytes, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			d.invalidateAccessToken()
			continue
		}
		return resp.StatusCode, respBytes, nil
	}
	return 0, nil, fmt.Errorf("daraja request retry exhausted")
}

// GetAccessToken returns a cached OAuth access token or fetches a fresh one until shortly before expiry.
func (d *DarajaProvider) GetAccessToken(ctx context.Context) (string, error) {
	d.tokenMu.Lock()
	defer d.tokenMu.Unlock()

	now := time.Now().UTC()
	if d.accessToken != "" && now.Add(60*time.Second).Before(d.expiresAt) {
		return d.accessToken, nil
	}

	if d.ConsumerKey == "" || d.ConsumerSecret == "" {
		return "", fmt.Errorf("daraja consumer key/secret not configured")
	}

	endpoint := strings.TrimRight(d.BaseURL, "/") + "/oauth/v1/generate?grant_type=client_credentials"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	creds := base64.StdEncoding.EncodeToString([]byte(d.ConsumerKey + ":" + d.ConsumerSecret))
	req.Header.Set("Authorization", "Basic "+creds)

	resp, err := d.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("daraja oauth request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", formatDarajaHTTPError("daraja oauth failed", resp.StatusCode, body)
	}

	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   string `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || strings.TrimSpace(parsed.AccessToken) == "" {
		return "", fmt.Errorf("invalid daraja oauth token response")
	}

	ttlSec, err := strconv.Atoi(strings.TrimSpace(parsed.ExpiresIn))
	if err != nil || ttlSec <= 0 {
		ttlSec = 3599
	}

	d.accessToken = parsed.AccessToken
	d.expiresAt = now.Add(time.Duration(ttlSec) * time.Second)
	return d.accessToken, nil
}

// Initiate triggers an M-Pesa Express (STK Push) payment request.
func (d *DarajaProvider) Initiate(ctx context.Context, input InitiateCheckoutInput) (InitiateCheckoutResult, error) {
	normPhone, err := NormalizeKenyanPhone(input.Phone)
	if err != nil {
		return InitiateCheckoutResult{}, err
	}
	if input.Payment.AmountKES <= 0 {
		return InitiateCheckoutResult{}, fmt.Errorf("amount must be positive integer KES")
	}

	ts := d.nairobiTimestamp()
	callbackURL := input.CallbackURL
	if callbackURL == "" {
		callbackURL = fmt.Sprintf("%s%s%s", strings.TrimRight(d.CallbackBaseURL, "/"), darajaExpressCallbackPath, d.CallbackToken)
	}
	accountRef := input.Tenant.Slug
	if accountRef == "" {
		accountRef = fmt.Sprintf("TENANT-%d", input.Tenant.ID)
	}
	if len(accountRef) > 12 {
		accountRef = accountRef[:12]
	}
	desc := strings.TrimSpace(input.Description)
	if desc == "" {
		desc = "Booka Credits"
	}
	if len(desc) > 13 {
		desc = desc[:13]
	}

	payload := map[string]interface{}{
		"BusinessShortCode": d.ShortCode,
		"Password":          d.stkPassword(ts),
		"Timestamp":         ts,
		"TransactionType":   d.resolvedTransactionType(),
		"Amount":            input.Payment.AmountKES,
		"PartyA":            normPhone,
		"PartyB":            d.resolvedPartyB(),
		"PhoneNumber":       normPhone,
		"CallBackURL":       callbackURL,
		"AccountReference":  accountRef,
		"TransactionDesc":   desc,
	}

	statusCode, respBytes, err := d.doBearerJSON(ctx, http.MethodPost, "/mpesa/stkpush/v1/processrequest", payload)
	if err != nil {
		return InitiateCheckoutResult{}, fmt.Errorf("daraja stk push failed: %w", err)
	}
	if statusCode < 200 || statusCode >= 300 {
		return InitiateCheckoutResult{}, formatDarajaHTTPError("daraja stk push rejected", statusCode, respBytes)
	}

	var parsed struct {
		MerchantRequestID   string `json:"MerchantRequestID"`
		CheckoutRequestID   string `json:"CheckoutRequestID"`
		ResponseCode        string `json:"ResponseCode"`
		ResponseDescription string `json:"ResponseDescription"`
		CustomerMessage     string `json:"CustomerMessage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return InitiateCheckoutResult{}, fmt.Errorf("invalid daraja stk push response")
	}
	if parsed.ResponseCode != "0" || strings.TrimSpace(parsed.CheckoutRequestID) == "" {
		return InitiateCheckoutResult{}, fmt.Errorf("daraja stk push error (%s): %s", parsed.ResponseCode, parsed.ResponseDescription)
	}

	return InitiateCheckoutResult{
		ProviderRef:     parsed.CheckoutRequestID,
		CustomerMessage: parsed.CustomerMessage,
		Status:          PaymentStatusPending,
	}, nil
}

// Verify checks STK Push transaction state directly with Daraja STK Push Query.
func (d *DarajaProvider) Verify(ctx context.Context, checkoutRequestID string) (VerifyPaymentResult, error) {
	if strings.TrimSpace(checkoutRequestID) == "" {
		return VerifyPaymentResult{}, fmt.Errorf("missing checkout request id")
	}

	ts := d.nairobiTimestamp()
	payload := map[string]interface{}{
		"BusinessShortCode": d.ShortCode,
		"Password":          d.stkPassword(ts),
		"Timestamp":         ts,
		"CheckoutRequestID": checkoutRequestID,
	}

	statusCode, respBytes, err := d.doBearerJSON(ctx, http.MethodPost, "/mpesa/stkpushquery/v1/query", payload)
	if err != nil {
		return VerifyPaymentResult{}, fmt.Errorf("daraja stk query failed: %w", err)
	}

	var parsed struct {
		ResponseCode        string      `json:"ResponseCode"`
		ResponseDescription string      `json:"ResponseDescription"`
		MerchantRequestID   string      `json:"MerchantRequestID"`
		CheckoutRequestID   string      `json:"CheckoutRequestID"`
		ResultCode          interface{} `json:"ResultCode"`
		ResultDesc          string      `json:"ResultDesc"`
		Amount              interface{} `json:"Amount"`
		MpesaReceiptNumber  string      `json:"MpesaReceiptNumber"`
		ErrorCode           string      `json:"errorCode"`
		ErrorMessage        string      `json:"errorMessage"`
	}
	unmarshalErr := json.Unmarshal(respBytes, &parsed)

	// Safaricom returns HTTP 500 with errorCode 500.001.1001 ("The transaction is being processed")
	// while an STK push is still in progress or settling before callback/query consistency.
	if unmarshalErr == nil && parsed.ErrorCode != "" {
		if parsed.ErrorCode == "500.001.1001" || strings.Contains(strings.ToLower(parsed.ErrorMessage), "being processed") || (statusCode >= 200 && statusCode < 300) {
			return VerifyPaymentResult{
				Status:     PaymentStatusPending,
				ResultCode: parsed.ErrorCode,
				ResultDesc: parsed.ErrorMessage,
			}, nil
		}
		return VerifyPaymentResult{Status: PaymentStatusPending}, formatDarajaHTTPError("daraja stk query", statusCode, respBytes)
	}

	if statusCode < 200 || statusCode >= 300 {
		return VerifyPaymentResult{Status: PaymentStatusPending}, formatDarajaHTTPError("daraja stk query", statusCode, respBytes)
	}
	if unmarshalErr != nil {
		return VerifyPaymentResult{}, fmt.Errorf("invalid daraja stk query response")
	}

	resCodeStr := stringifyJSONCode(parsed.ResultCode)
	if resCodeStr == "" {
		return VerifyPaymentResult{
			Status:     PaymentStatusPending,
			ResultDesc: parsed.ResponseDescription,
		}, nil
	}

	amt, hasAmt := parseIntAmount(parsed.Amount)
	status, friendlyDesc := mapDarajaResultCode(resCodeStr, parsed.ResultDesc)

	return VerifyPaymentResult{
		Status:        status,
		AmountKES:     amt,
		HasAmount:     hasAmt,
		Currency:      "KES",
		ReceiptNumber: strings.TrimSpace(parsed.MpesaReceiptNumber),
		ResultCode:    resCodeStr,
		ResultDesc:    friendlyDesc,
	}, nil
}

// HandleCallback parses Safaricom's STK Push callback JSON into a normalized CallbackEvent.
func (d *DarajaProvider) HandleCallback(rawBody []byte) (CallbackEvent, error) {
	var body struct {
		Body struct {
			StkCallback struct {
				MerchantRequestID string `json:"MerchantRequestID"`
				CheckoutRequestID string `json:"CheckoutRequestID"`
				ResultCode        int    `json:"ResultCode"`
				ResultDesc        string `json:"ResultDesc"`
				CallbackMetadata  *struct {
					Item []struct {
						Name  string      `json:"Name"`
						Value interface{} `json:"Value"`
					} `json:"Item"`
				} `json:"CallbackMetadata"`
			} `json:"stkCallback"`
		} `json:"Body"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		return CallbackEvent{}, fmt.Errorf("invalid stk callback payload: %w", err)
	}
	cb := body.Body.StkCallback
	if strings.TrimSpace(cb.CheckoutRequestID) == "" {
		return CallbackEvent{}, fmt.Errorf("missing CheckoutRequestID in stk callback")
	}

	ev := CallbackEvent{
		EventID:     cb.CheckoutRequestID,
		EventType:   "stk_callback",
		ProviderRef: strings.TrimSpace(cb.CheckoutRequestID),
		ResultCode:  strconv.Itoa(cb.ResultCode),
		ResultDesc:  strings.TrimSpace(cb.ResultDesc),
		Success:     cb.ResultCode == 0,
	}

	if cb.CallbackMetadata != nil {
		for _, item := range cb.CallbackMetadata.Item {
			switch item.Name {
			case "Amount":
				if amt, ok := parseIntAmount(item.Value); ok {
					ev.AmountKES = amt
					ev.HasAmount = true
				}
			case "MpesaReceiptNumber":
				if s, ok := item.Value.(string); ok {
					ev.ReceiptNumber = strings.TrimSpace(s)
				}
			}
		}
	}

	return ev, nil
}

// RegisterC2BUrls registers validation and confirmation URLs for Paybill C2B fallback.
func (d *DarajaProvider) RegisterC2BUrls(ctx context.Context, confirmationURL, validationURL string) error {
	payload := map[string]interface{}{
		"ShortCode":       d.ShortCode,
		"ResponseType":    "Completed",
		"ConfirmationURL": confirmationURL,
		"ValidationURL":   validationURL,
	}
	statusCode, respBytes, err := d.doBearerJSON(ctx, http.MethodPost, "/mpesa/c2b/v1/registerurl", payload)
	if err != nil {
		return fmt.Errorf("c2b registerurl request failed: %w", err)
	}
	if statusCode < 200 || statusCode >= 300 {
		return formatDarajaHTTPError("c2b registerurl failed", statusCode, respBytes)
	}
	return nil
}

// InitiateRatibaStandingOrder attempts to establish a monthly or annual M-Pesa Ratiba standing order.
// Callers must fall back to standard STK push renewals if this fails or is unsupported on the shortcode.
func (d *DarajaProvider) InitiateRatibaStandingOrder(ctx context.Context, tenant Tenant, plan PriceBookPlan, billingInterval string, phone string, callbackURL string) (string, error) {
	normPhone, err := NormalizeKenyanPhone(phone)
	if err != nil {
		return "", err
	}

	loc := getAppLocation()
	start := time.Now().In(loc)
	interval := strings.ToLower(strings.TrimSpace(billingInterval))
	if interval != BillingIntervalAnnual {
		interval = BillingIntervalMonthly
	}
	amountKES := plan.MonthlyKES
	frequencyCode := "5" // Monthly
	txDesc := "Monthly Plan"
	end := start.AddDate(1, 0, 0)
	if interval == BillingIntervalAnnual {
		amountKES = plan.AnnualKES
		if amountKES <= 0 {
			amountKES = plan.MonthlyKES * 10
		}
		frequencyCode = "9" // Yearly
		txDesc = "Annual Plan"
		end = start.AddDate(5, 0, 0)
	}
	if amountKES <= 0 {
		return "", fmt.Errorf("plan %s price must be positive for Ratiba standing order", plan.Key)
	}

	orderName := fmt.Sprintf("Booka-%s-%s", tenant.Slug, plan.Key)
	if len(orderName) > 30 {
		orderName = orderName[:30]
	}

	ratibaTxType := "Standing Order Customer Pay Bill"
	receiverType := "4"
	if d.resolvedTransactionType() == "CustomerBuyGoodsOnline" {
		ratibaTxType = "Standing Order Customer Buy Goods"
		receiverType = "2"
	}

	payload := map[string]interface{}{
		"StandingOrderName":           orderName,
		"BusinessShortCode":           d.resolvedPartyB(),
		"TransactionType":             ratibaTxType,
		"Amount":                      strconv.Itoa(amountKES),
		"PartyA":                      normPhone,
		"ReceiverPartyIdentifierType": receiverType,
		"CallBackURL":                 callbackURL,
		"AccountReference":            tenant.Slug,
		"TransactionDesc":             txDesc,
		"Frequency":                   frequencyCode,
		"StartDate":                   start.Format("20060102"),
		"EndDate":                     end.Format("20060102"),
	}

	statusCode, respBytes, err := d.doBearerJSON(ctx, http.MethodPost, "/standingorder/v1/createStandingOrderExternal", payload)
	if err != nil {
		log.Printf("[DARAJA RATIBA] Standing order rejected/unreachable for tenant=%d; falling back to STK renewals: %v", tenant.ID, err)
		return "", err
	}
	if statusCode < 200 || statusCode >= 300 {
		log.Printf("[DARAJA RATIBA] Standing order HTTP %d for tenant=%d; falling back to STK renewals", statusCode, tenant.ID)
		return "", formatDarajaHTTPError("ratiba rejected", statusCode, respBytes)
	}

	var parsed struct {
		ResponseCode             string `json:"ResponseCode"`
		ResponseDescription      string `json:"ResponseDescription"`
		ConversationID           string `json:"ConversationID"`
		OriginatorConversationID string `json:"OriginatorConversationID"`
		CheckoutRequestID        string `json:"CheckoutRequestID"`
		StandingOrderID          string `json:"StandingOrderID"`
	}
	if json.Unmarshal(respBytes, &parsed) == nil {
		rc := strings.TrimSpace(parsed.ResponseCode)
		if rc != "" && rc != "0" {
			log.Printf("[DARAJA RATIBA] Standing order rejected code=%s for tenant=%d; falling back to STK renewals", rc, tenant.ID)
			return "", fmt.Errorf("ratiba rejected (%s): %s", rc, parsed.ResponseDescription)
		}
		for _, cand := range []string{parsed.StandingOrderID, parsed.OriginatorConversationID, parsed.ConversationID, parsed.CheckoutRequestID} {
			if strings.TrimSpace(cand) != "" {
				return strings.TrimSpace(cand), nil
			}
		}
	}
	return orderName, nil
}

func mapDarajaResultCode(code string, rawDesc string) (status string, desc string) {
	c := strings.TrimSpace(code)
	cleanDesc := strings.TrimSpace(rawDesc)
	switch c {
	case "0":
		return PaymentStatusSucceeded, "Payment confirmed"
	case "4999":
		// Safaricom live STK Push Query returns 4999 while the prompt is still awaiting PIN / settlement
		if cleanDesc != "" {
			return PaymentStatusPending, cleanDesc
		}
		return PaymentStatusPending, "Transaction is still being processed"
	case "1":
		return PaymentStatusFailed, "Insufficient funds"
	case "1032":
		return PaymentStatusFailed, "Cancelled by user"
	case "1037":
		return PaymentStatusFailed, "Request timed out"
	case "2001":
		return PaymentStatusFailed, "Wrong M-Pesa PIN"
	default:
		lowerDesc := strings.ToLower(cleanDesc)
		if strings.Contains(lowerDesc, "still under processing") || strings.Contains(lowerDesc, "being processed") {
			return PaymentStatusPending, cleanDesc
		}
		if cleanDesc != "" {
			return PaymentStatusFailed, fmt.Sprintf("Payment failed (code %s): %s", c, cleanDesc)
		}
		return PaymentStatusFailed, fmt.Sprintf("Payment failed (code %s)", c)
	}
}

func stringifyJSONCode(v interface{}) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		return strconv.Itoa(int(val))
	case int:
		return strconv.Itoa(val)
	default:
		return ""
	}
}

func parseIntAmount(v interface{}) (int, bool) {
	switch val := v.(type) {
	case float64:
		return int(val), true
	case int:
		return val, true
	case string:
		clean := strings.TrimSpace(val)
		if clean == "" {
			return 0, false
		}
		if f, err := strconv.ParseFloat(clean, 64); err == nil {
			return int(f), true
		}
		return 0, false
	default:
		return 0, false
	}
}
