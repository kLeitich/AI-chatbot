package main

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	SubStatusTrialing  = "trialing"
	SubStatusActive    = "active"
	SubStatusPastDue   = "past_due"
	SubStatusSuspended = "suspended"
	SubStatusCancelled = "cancelled"

	LotSourceSignup = "signup"
	LotSourcePlan   = "plan"
	LotSourcePack   = "pack"
	LotSourceAdmin  = "admin"

	LedgerTypeGrant  = "grant"
	LedgerTypeSpend  = "spend"
	LedgerTypeRefund = "refund"
	LedgerTypeExpire = "expire"
	LedgerTypeAdjust = "adjust"

	PaymentProviderDaraja   = "mpesa_daraja"
	PaymentProviderPaystack = "paystack"

	PaymentKindPack        = "pack"
	PaymentKindPlan        = "plan"
	PaymentKindExtraDoctor = "extra_doctor"

	BillingIntervalMonthly = "monthly"
	BillingIntervalAnnual  = "annual"

	PriceBookStatusActive    = "active"
	PriceBookStatusScheduled = "scheduled"
	PriceBookStatusArchived  = "archived"

	PaymentStatusPending        = "pending"
	PaymentStatusSucceeded      = "succeeded"
	PaymentStatusFailed         = "failed"
	PaymentStatusExpired        = "expired"
	PaymentStatusAmountMismatch = "amount_mismatch"
	PaymentStatusRefunded       = "refunded"
)

type Subscription struct {
	ID                       uint       `gorm:"primaryKey" json:"id"`
	TenantID                 uint       `gorm:"uniqueIndex;not null" json:"tenant_id"`
	Plan                     string     `gorm:"size:50;default:'free'" json:"plan"`
	Status                   string     `gorm:"size:30;default:'active';not null" json:"status"`
	BillingInterval          string     `gorm:"size:20;default:'monthly';not null" json:"billing_interval"`
	PendingBillingInterval   string     `gorm:"size:20" json:"pending_billing_interval,omitempty"`
	PeriodStart              time.Time  `json:"period_start"`
	PeriodEnd                time.Time  `json:"period_end"`
	AnnualPeriodEnd          *time.Time `json:"annual_period_end,omitempty"`
	TrialStartedAt           *time.Time `json:"trial_started_at,omitempty"`
	TrialEndsAt              *time.Time `json:"trial_ends_at,omitempty"`
	TrialFlagReason          string     `gorm:"size:255" json:"trial_flag_reason,omitempty"`
	TrialFlagReviewed        bool       `gorm:"default:false" json:"trial_flag_reviewed"`
	PaidUntil                *time.Time `json:"paid_until,omitempty"`
	GraceDebt                int        `gorm:"default:0" json:"grace_debt"`
	PastDueSince             *time.Time `json:"past_due_since,omitempty"`
	RenewalAttempts          int        `gorm:"default:0" json:"renewal_attempts"`
	LastRenewalAttemptAt     *time.Time `json:"last_renewal_attempt_at,omitempty"`
	NextRenewalAttemptAt     *time.Time `json:"next_renewal_attempt_at,omitempty"`
	RatibaActive             bool       `gorm:"default:false" json:"ratiba_active"`
	RatibaRef                string     `gorm:"size:120" json:"ratiba_ref,omitempty"`
	RatibaInterval           string     `gorm:"size:20" json:"ratiba_interval,omitempty"`
	Provider                 string     `gorm:"size:30" json:"provider,omitempty"`
	ProviderRef              string     `gorm:"size:120" json:"provider_ref,omitempty"`
	EmailToken               string     `gorm:"size:120" json:"-"`
	CustomerCode             string     `gorm:"size:120" json:"customer_code,omitempty"`
	PriceVersionID           uint       `gorm:"default:1" json:"price_version_id"`
	SnapshotMonthlyKES       int        `gorm:"default:0" json:"snapshot_monthly_kes"`
	SnapshotAnnualKES        int        `gorm:"default:0" json:"snapshot_annual_kes"`
	SnapshotCreditsPerMonth  int        `gorm:"default:0" json:"snapshot_credits_per_month"`
	SnapshotIncludedDoctors  int        `gorm:"default:0" json:"snapshot_included_doctors"`
	SnapshotExtraDoctorKES   *int       `json:"snapshot_extra_doctor_kes,omitempty"`
	SnapshotAppliedFrom      *time.Time `json:"snapshot_applied_from,omitempty"`
	PendingPriceVersionID    *uint      `json:"pending_price_version_id,omitempty"`
	PendingPriceEffectiveAt  *time.Time `json:"pending_price_effective_at,omitempty"`
	PendingPriceNoticeSeen   bool       `gorm:"default:false" json:"pending_price_notice_seen"`
	LastExtraDoctorsBilled   int        `gorm:"default:0" json:"last_extra_doctors_billed"`
	AnnualReminderDaysSent   string     `gorm:"size:100" json:"-"`
	CreatedAt                time.Time  `json:"created_at"`
	UpdatedAt                time.Time  `json:"updated_at"`
}

type PriceBookPlan struct {
	Key             string `json:"key"`
	Name            string `json:"name,omitempty"`
	MonthlyKES      int    `json:"monthly_kes"`
	AnnualKES       int    `json:"annual_kes"`
	CreditsPerMonth int    `json:"credits_per_month"`
	IncludedDoctors int    `json:"included_doctors"`
	ExtraDoctorKES  *int   `json:"extra_doctor_kes"`
}

type PriceBookPack struct {
	Key      string `json:"key"`
	Name     string `json:"name,omitempty"`
	Credits  int    `json:"credits"`
	PriceKES int    `json:"price_kes"`
}

type PriceBookTrial struct {
	Days        int `json:"days"`
	Credits     int `json:"credits"`
	MaxWaitDays int `json:"max_wait_days"`
}

type PriceBookData struct {
	Plans            []PriceBookPlan `json:"plans"`
	Packs            []PriceBookPack `json:"packs"`
	Trial            PriceBookTrial  `json:"trial"`
	GraceCredits     int             `json:"grace_credits"`
	AnnualMonthsFree int             `json:"annual_months_free"`
}

type PriceBookVersion struct {
	ID              uint          `gorm:"primaryKey" json:"id"`
	EffectiveFrom   time.Time     `gorm:"index;not null" json:"effective_from"`
	Status          string        `gorm:"index;size:20;not null;default:'active'" json:"status"`
	CreatedBy       uint          `gorm:"not null" json:"created_by"`
	Note            string        `gorm:"size:500" json:"note"`
	ApplyToExisting bool          `gorm:"default:false" json:"apply_to_existing"`
	DataJSON        string        `gorm:"type:text;not null" json:"-"`
	Data            PriceBookData `gorm:"-" json:"data"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

// BillingMetricEvent records conversion / limit-hit / upgrade funnel events with zero PII.
type BillingMetricEvent struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TenantID  uint      `gorm:"index;not null" json:"tenant_id"`
	EventType string    `gorm:"index;size:50;not null" json:"event_type"`
	Plan      string    `gorm:"size:50" json:"plan,omitempty"`
	Detail    string    `gorm:"size:120" json:"detail,omitempty"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

// ProviderPlan caches idempotent external billing plan mappings (e.g., Paystack plan_code) created from BillingPlanCatalog.
type ProviderPlan struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	Provider         string    `gorm:"uniqueIndex:idx_provider_plan;size:30;not null" json:"provider"`
	PlanID           string    `gorm:"uniqueIndex:idx_provider_plan;size:50;not null" json:"plan_id"`
	ProviderPlanCode string    `gorm:"size:120;not null" json:"provider_plan_code"`
	AmountKES        int       `gorm:"not null" json:"amount_kes"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type CreditLot struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	TenantID         uint      `gorm:"index;not null" json:"tenant_id"`
	Source           string    `gorm:"size:30;not null" json:"source"`
	QtyGranted       int       `gorm:"not null" json:"qty_granted"`
	QtyRemaining     int       `gorm:"not null" json:"qty_remaining"`
	ExpiresAt        time.Time `gorm:"index;not null" json:"expires_at"`
	ExpiredProcessed bool      `gorm:"default:false" json:"expired_processed"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type CreditLedger struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	TenantID       uint      `gorm:"index;not null" json:"tenant_id"`
	EntryType      string    `gorm:"size:20;not null" json:"entry_type"`
	Qty            int       `gorm:"not null" json:"qty"`
	LotID          *uint     `gorm:"index" json:"lot_id,omitempty"`
	AppointmentID  *uint     `gorm:"index" json:"appointment_id,omitempty"`
	IdempotencyKey string    `gorm:"uniqueIndex;size:120;not null" json:"idempotency_key"`
	Actor          string    `gorm:"size:255" json:"actor,omitempty"`
	Note           string    `gorm:"size:500" json:"note,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Payment struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	TenantID        uint      `gorm:"index;not null" json:"tenant_id"`
	Provider        string    `gorm:"size:30;not null" json:"provider"`
	Kind            string    `gorm:"size:20;not null" json:"kind"`
	Item            string    `gorm:"size:50;not null" json:"item"`
	BillingInterval string    `gorm:"size:20;default:'monthly'" json:"billing_interval,omitempty"`
	PriceVersionID  uint      `gorm:"default:0" json:"price_version_id,omitempty"`
	ExtraDoctors    int       `gorm:"default:0" json:"extra_doctors,omitempty"`
	ExtraMonths     int       `gorm:"default:0" json:"extra_months,omitempty"`
	MetaNote        string    `gorm:"size:255" json:"meta_note,omitempty"`
	AmountKES       int       `gorm:"not null" json:"amount_kes"`
	Status        string    `gorm:"size:30;not null;default:'pending'" json:"status"`
	ProviderRef   string    `gorm:"index;size:120" json:"provider_ref,omitempty"`
	ReceiptNumber *string   `gorm:"uniqueIndex;size:120" json:"receipt_number,omitempty"`
	ResultCode            string  `gorm:"size:50" json:"result_code,omitempty"`
	ResultDesc            string  `gorm:"size:255" json:"result_desc,omitempty"`
	MaskedPhone           string  `gorm:"size:30" json:"masked_phone,omitempty"`
	RenewalIdempotencyKey *string `gorm:"uniqueIndex;size:120" json:"renewal_idempotency_key,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type InvoiceLine struct {
	Description string `json:"description"`
	Quantity    int    `json:"quantity"`
	UnitKES     int    `json:"unit_kes"`
	TotalKES    int    `json:"total_kes"`
}

type Invoice struct {
	ID            uint          `gorm:"primaryKey" json:"id"`
	InvoiceNumber string        `gorm:"uniqueIndex;size:50;not null" json:"invoice_number"`
	SequenceNum   int           `gorm:"uniqueIndex;not null" json:"sequence_num"`
	TenantID      uint          `gorm:"index;not null" json:"tenant_id"`
	PaymentID     uint          `gorm:"uniqueIndex;not null" json:"payment_id"`
	LinesJSON     string        `gorm:"type:text;not null" json:"-"`
	Lines         []InvoiceLine `gorm:"-" json:"lines"`
	SubtotalKES   int           `gorm:"not null" json:"subtotal_kes"`
	VATKES        int           `gorm:"not null" json:"vat_kes"`
	TotalKES      int           `gorm:"not null" json:"total_kes"`
	VATRegistered bool          `gorm:"default:false" json:"vat_registered"`
	VATRate       int           `gorm:"default:16" json:"vat_rate"`
	IssuedAt      time.Time     `json:"issued_at"`
	ETIMSStatus   string        `gorm:"size:30;default:'not_submitted';not null" json:"etims_status"`
	CreatedAt     time.Time     `json:"created_at"`
}

func (inv *Invoice) HydrateLines() {
	if strings.TrimSpace(inv.LinesJSON) == "" {
		inv.Lines = []InvoiceLine{}
		return
	}
	var parsed []InvoiceLine
	if err := json.Unmarshal([]byte(inv.LinesJSON), &parsed); err != nil {
		inv.Lines = []InvoiceLine{}
		return
	}
	inv.Lines = parsed
}

type BillingEvent struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Provider    string    `gorm:"uniqueIndex:idx_billing_event_provider_id;size:30;not null" json:"provider"`
	EventID     string    `gorm:"uniqueIndex:idx_billing_event_provider_id;size:120;not null" json:"event_id"`
	Payload     string    `gorm:"type:text" json:"payload,omitempty"`
	ProcessedAt time.Time `json:"processed_at"`
	CreatedAt   time.Time `json:"created_at"`
}

type BillingAlert struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	TenantID     uint      `gorm:"index;not null" json:"tenant_id"`
	AlertType    string    `gorm:"size:50;not null" json:"alert_type"`
	ThresholdKey string    `gorm:"uniqueIndex:idx_tenant_alert_key;size:120;not null" json:"threshold_key"`
	Message      string    `gorm:"size:500;not null" json:"message"`
	Dismissed    bool      `gorm:"default:false" json:"dismissed"`
	CreatedAt    time.Time `json:"created_at"`
}

type JobLock struct {
	Name        string    `gorm:"primaryKey;size:100" json:"name"`
	LastRunDate string    `gorm:"size:20" json:"last_run_date"`
	LockedUntil time.Time `json:"locked_until"`
	LockedBy    string    `gorm:"size:120" json:"locked_by"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type UnallocatedPayment struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	Provider          string    `gorm:"size:30;not null" json:"provider"`
	TransID           string    `gorm:"uniqueIndex;size:120;not null" json:"trans_id"`
	BillRefNumber     string    `gorm:"index;size:120" json:"bill_ref_number"`
	AmountKES         int       `gorm:"not null" json:"amount_kes"`
	MaskedPhone       string    `gorm:"size:30" json:"masked_phone"`
	Status            string    `gorm:"size:30;default:'unallocated';not null" json:"status"`
	AllocatedTenantID *uint     `gorm:"index" json:"allocated_tenant_id,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// MaskPhoneNumber masks all digits except the last 3 digits to avoid storing or logging full phone numbers.
func MaskPhoneNumber(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	digits := make([]rune, 0, len(clean))
	for _, r := range clean {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	if len(digits) <= 3 {
		return strings.Repeat("*", len(digits))
	}
	return "***" + string(digits[len(digits)-3:])
}

// IsStaffDashboardSource returns true when the appointment was explicitly entered via staff dashboard.
func IsStaffDashboardSource(source *string) bool {
	if source == nil {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(*source))
	return s == "dashboard" || s == "staff" || s == "admin"
}
