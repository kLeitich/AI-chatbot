package main

import (
	"strings"
	"time"
)

var billingNow = func() time.Time {
	return time.Now().UTC()
}

const (
	SignupGrantCredits      = 10
	SignupGrantExpiryMonths = 12
	TrialPeriodDays         = 14
	TrialMaxWaitDays        = 30
	PackExpiryMonths        = 12
	BookingGraceLimit       = 10
	PastDueGraceDays        = 7
	PackExpiryAlertDays     = 30
	AnnualMonthsFree        = 2
)

func intPtr(v int) *int {
	return &v
}

var AlertRemainingPercents = []int{20, 10, 0}

// CreditPack defines a prepaid credit pack (prices are integer KES, VAT-exclusive).
type CreditPack struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Credits      int    `json:"credits"`
	PriceKES     int    `json:"price_kes"`
	ExpiryMonths int    `json:"expiry_months"`
}

// BillingPlan defines a recurring plan (prices are integer KES, VAT-exclusive).
type BillingPlan struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	MonthlyCredits  int    `json:"monthly_credits"`
	PriceKES        int    `json:"price_kes"`
	AnnualKES       int    `json:"annual_kes"`
	IncludedDoctors int    `json:"included_doctors"`
	ExtraDoctorKES  *int   `json:"extra_doctor_kes"`
	ManualOnly      bool   `json:"manual_only"`
}

var CreditPackCatalog = []CreditPack{
	{ID: "pack_20", Name: "20 Credits Pack", Credits: 20, PriceKES: 500, ExpiryMonths: PackExpiryMonths},
	{ID: "pack_50", Name: "50 Credits Pack", Credits: 50, PriceKES: 1100, ExpiryMonths: PackExpiryMonths},
	{ID: "pack_100", Name: "100 Credits Pack", Credits: 100, PriceKES: 2000, ExpiryMonths: PackExpiryMonths},
	{ID: "pack_250", Name: "250 Credits Pack", Credits: 250, PriceKES: 4500, ExpiryMonths: PackExpiryMonths},
}

var BillingPlanCatalog = []BillingPlan{
	{ID: "starter", Name: "Starter", MonthlyCredits: 50, PriceKES: 1000, AnnualKES: 10000, IncludedDoctors: 1, ExtraDoctorKES: nil, ManualOnly: false},
	{ID: "growth", Name: "Growth", MonthlyCredits: 150, PriceKES: 2500, AnnualKES: 25000, IncludedDoctors: 3, ExtraDoctorKES: intPtr(800), ManualOnly: false},
	{ID: "clinic", Name: "Clinic", MonthlyCredits: 400, PriceKES: 6000, AnnualKES: 60000, IncludedDoctors: 8, ExtraDoctorKES: intPtr(600), ManualOnly: false},
	{ID: "group", Name: "Group", MonthlyCredits: 0, PriceKES: 0, AnnualKES: 0, IncludedDoctors: 0, ExtraDoctorKES: nil, ManualOnly: true},
}

// FindCreditPack looks up a pack by ID.
func FindCreditPack(id string) (CreditPack, bool) {
	clean := strings.ToLower(strings.TrimSpace(id))
	for _, p := range CreditPackCatalog {
		if p.ID == clean {
			return p, true
		}
	}
	return CreditPack{}, false
}

// FindBillingPlan looks up a plan by ID.
func FindBillingPlan(id string) (BillingPlan, bool) {
	clean := strings.ToLower(strings.TrimSpace(id))
	for _, p := range BillingPlanCatalog {
		if p.ID == clean {
			return p, true
		}
	}
	return BillingPlan{}, false
}

// CalculateInvoiceAmounts computes integer KES VAT and total from a VAT-exclusive subtotal.
func CalculateInvoiceAmounts(subtotalKES int, vatRegistered bool, vatRate int) (vatKES int, totalKES int) {
	if subtotalKES < 0 {
		subtotalKES = 0
	}
	if !vatRegistered || vatRate <= 0 {
		return 0, subtotalKES
	}
	vatKES = (subtotalKES*vatRate + 50) / 100
	return vatKES, subtotalKES + vatKES
}
