package main

import (
	"context"
	"fmt"
	"strings"
)

// InitiateCheckoutInput passes validated order parameters to a PaymentProvider.
type InitiateCheckoutInput struct {
	Tenant      Tenant
	Payment     Payment
	Phone       string // Normalized MSISDN (254...) for mobile money providers; never logged/persisted raw.
	Email       string // Customer/admin email for card/Paystack checkouts.
	Description string
	CallbackURL string
	ReturnURL   string
	PlanCode    string
	Channels    []string
}

// InitiateCheckoutResult is returned by PaymentProvider.Initiate.
type InitiateCheckoutResult struct {
	ProviderRef      string
	AuthorizationURL string
	CustomerMessage  string
	Status           string
}

// VerifyPaymentResult is returned by PaymentProvider.Verify when confirming a transaction directly with the provider.
type VerifyPaymentResult struct {
	Status        string // succeeded | pending | failed | expired | amount_mismatch
	AmountKES     int
	HasAmount     bool
	Currency      string
	ReceiptNumber string
	ResultCode    string
	ResultDesc    string
	PlanCode      string
	SubscriptionCode string
	CustomerCode     string
}

// CallbackEvent is a normalized event parsed from a provider callback/webhook body.
type CallbackEvent struct {
	EventID       string
	EventType     string
	ProviderRef   string
	ReceiptNumber string
	AmountKES     int
	HasAmount     bool
	Currency      string
	ResultCode    string
	ResultDesc    string
	Success       bool
}

// PaymentProvider abstracts external payment gateways (Daraja, Paystack, and future adapters such as Stripe).
type PaymentProvider interface {
	Name() string
	Initiate(ctx context.Context, input InitiateCheckoutInput) (InitiateCheckoutResult, error)
	Verify(ctx context.Context, providerRef string) (VerifyPaymentResult, error)
	HandleCallback(rawBody []byte) (CallbackEvent, error)
}

// NormalizeKenyanPhone normalizes Kenyan mobile numbers to 2547XXXXXXXX or 2541XXXXXXXX.
func NormalizeKenyanPhone(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", fmt.Errorf("phone number is required")
	}

	var digits strings.Builder
	for _, r := range cleaned {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		} else if r == '+' || r == ' ' || r == '-' || r == '(' || r == ')' {
			continue
		} else {
			return "", fmt.Errorf("phone number contains invalid characters")
		}
	}

	d := digits.String()
	switch {
	case len(d) == 12 && (strings.HasPrefix(d, "2547") || strings.HasPrefix(d, "2541")):
		return d, nil
	case len(d) == 10 && (strings.HasPrefix(d, "07") || strings.HasPrefix(d, "01")):
		return "254" + d[1:], nil
	case len(d) == 9 && (strings.HasPrefix(d, "7") || strings.HasPrefix(d, "1")):
		return "254" + d, nil
	default:
		return "", fmt.Errorf("phone number must be a valid Kenyan Safaricom/Airtel mobile number (e.g. 07XXXXXXXX or 2547XXXXXXXX)")
	}
}
