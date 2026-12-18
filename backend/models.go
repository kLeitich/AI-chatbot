package main

import (
	"encoding/json"
	"time"
)

// Tenant represents a logical clinic / organization in a multitenant setup.
// All users, appointments and chat sessions are scoped to a tenant.
type Tenant struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	Slug                string    `gorm:"uniqueIndex;size:100;not null" json:"slug"` // e.g. "default", "clinic-a"
	Name                string    `gorm:"size:255;not null" json:"name"`
	EmergencyNumber     string    `gorm:"size:100" json:"emergency_number,omitempty"`
	EmergencyMessage    string    `gorm:"size:500" json:"emergency_message,omitempty"`
	BookingLinkEnabled  bool      `gorm:"default:true" json:"booking_link_enabled"`
	AllowedEmbedOrigins string    `gorm:"type:text;default:'[]'" json:"allowed_embed_origins"`
	PrivacyURL          string    `gorm:"size:300" json:"privacy_url,omitempty"`

	// Chatwoot & WhatsApp Integration
	ChatwootEnabled                bool       `gorm:"default:false" json:"chatwoot_enabled"`
	ChatwootBaseURL                string     `gorm:"size:255" json:"chatwoot_base_url,omitempty"`
	ChatwootAPIToken               string     `gorm:"type:text" json:"-"`
	ChatwootAccountID              int        `json:"chatwoot_account_id,omitempty"`
	ChatwootInboxID                int        `json:"chatwoot_inbox_id,omitempty"`
	ChatwootWebhookSecret          string     `gorm:"type:text" json:"-"`
	ChatwootWebhookPrevSecret      string     `gorm:"type:text" json:"-"`
	ChatwootWebhookToken           string     `gorm:"type:text" json:"-"`
	ChatwootWebhookPrevToken       string     `gorm:"type:text" json:"-"`
	ChatwootWebhookPrevExpiresAt   *time.Time `json:"chatwoot_webhook_prev_expires_at,omitempty"`
	ChatwootWebhookEnforcementMode string     `gorm:"size:20" json:"chatwoot_webhook_enforcement_mode,omitempty"`
	ChatwootLastUnsignedAt         *time.Time `json:"chatwoot_last_unsigned_at,omitempty"`
	ChatwootUnsignedCount          int64      `gorm:"default:0" json:"chatwoot_unsigned_count"`

	// Provider Metadata & Omnichannel Configuration
	ProviderType          string `gorm:"size:100;default:'clinic'" json:"provider_type"` // "hospital", "clinic", "medical_center", "specialist_practice"
	Description           string `gorm:"size:1000" json:"description,omitempty"`
	LogoURL               string `gorm:"type:text" json:"logo_url,omitempty"`
	Address               string `gorm:"size:500" json:"address,omitempty"`
	Phone                 string `gorm:"size:50" json:"phone,omitempty"`
	WhatsAppNumber        string `gorm:"size:50" json:"whatsapp_number,omitempty"`
	BusinessHours         string `gorm:"size:500" json:"business_hours,omitempty"`
	CancellationPolicy    string `gorm:"size:1000" json:"cancellation_policy,omitempty"`
	ReschedulingPolicy    string `gorm:"size:1000" json:"rescheduling_policy,omitempty"`
	Timezone              string `gorm:"size:100;default:'Africa/Nairobi'" json:"timezone,omitempty"`
	AIReceptionistEnabled bool   `gorm:"default:true" json:"ai_receptionist_enabled"`
	MarketplaceEnabled    bool   `gorm:"default:false" json:"marketplace_enabled"`
	HandoffKeywords       string `gorm:"size:255;default:'human,agent,receptionist,speak to someone'" json:"handoff_keywords,omitempty"`

	// Google Calendar Integration
	GoogleCalendarEnabled bool   `gorm:"default:false" json:"google_calendar_enabled"`
	GoogleCalendarID      string `gorm:"size:255" json:"google_calendar_id,omitempty"`
	GoogleConnectedEmail  string `gorm:"size:255" json:"google_connected_email,omitempty"`
	GoogleCalendarToken   string `gorm:"type:text" json:"-"`
	GoogleClientID        string `gorm:"size:255" json:"google_client_id,omitempty"`
	GoogleClientSecret    string `gorm:"type:text" json:"-"`
	GcalEventDetail       string `gorm:"size:24;default:'minimal'" json:"gcal_event_detail,omitempty"` // minimal|initials|full

	// Clerk SSO Integration
	ClerkEnabled        bool   `gorm:"default:false" json:"clerk_enabled"`
	ClerkPublishableKey string `gorm:"size:255" json:"clerk_publishable_key,omitempty"`
	ClerkSecretKey      string `gorm:"type:text" json:"-"`

	// WhatsApp Business Cloud API Integration (Script 5 Part 3)
	WhatsAppWABAID        string `gorm:"size:128" json:"whatsapp_waba_id,omitempty"`
	WhatsAppPhoneNumberID string `gorm:"size:128" json:"whatsapp_phone_number_id,omitempty"`
	WhatsAppAccessToken   string `gorm:"type:text" json:"-"`

	// Consent & privacy defaults
	WhatsAppConsentMode  string `gorm:"size:20;default:'notice'" json:"whatsapp_consent_mode,omitempty"`
	ConsentPolicyVersion string `gorm:"size:40;default:'2026-12'" json:"consent_policy_version,omitempty"`

	// Booking confirmation & rebook waiver settings (Script 5 Part 1)
	BookingConfirmationMode string `gorm:"size:20;default:'auto'" json:"booking_confirmation_mode,omitempty"`
	PendingExpiryHours      *int   `gorm:"default:24" json:"pending_expiry_hours,omitempty"`
	RebookCreditWaiverDays  int    `gorm:"default:0" json:"rebook_credit_waiver_days"`

	// Clinic Onboarding & Clinical Migration Notice
	OnboardingCompleted          bool       `gorm:"default:false" json:"onboarding_completed"`
	OnboardingStep               int        `gorm:"default:1" json:"onboarding_step"`
	BaselineNoShowPercent        *float64   `json:"baseline_no_show_percent,omitempty"`
	ClinicalMigrationNotice      string     `gorm:"type:text" json:"-"`
	ClinicalMigrationDismissed   bool       `gorm:"default:false" json:"-"`

	// Signup Attribution, Clinic Profile & Lifecycle Timestamps (Script 6 PR3)
	SignupSource                 string     `gorm:"size:40;default:'direct';index" json:"signup_source,omitempty"`
	SignupMedium                 string     `gorm:"size:40" json:"signup_medium,omitempty"`
	SignupCampaign               string     `gorm:"size:40" json:"signup_campaign,omitempty"`
	SignupRef                    string     `gorm:"size:40" json:"signup_ref,omitempty"`
	ClinicType                   string     `gorm:"size:32;index" json:"clinic_type,omitempty"`
	County                       string     `gorm:"size:64;index" json:"county,omitempty"`
	BranchCount                  int        `gorm:"default:1" json:"branch_count"`
	ExpectedMonthlyBookingsBand  string     `gorm:"size:32" json:"expected_monthly_bookings_band,omitempty"`
	HighestOnboardingStep        int        `gorm:"default:1" json:"highest_onboarding_step"`
	OnboardingStepTimestampsJSON string     `gorm:"type:text" json:"-"`
	LastLoginAt                  *time.Time `gorm:"index" json:"last_login_at,omitempty"`
	LastBookingAt                *time.Time `gorm:"index" json:"last_booking_at,omitempty"`
	FirstConfirmedBookingAt      *time.Time `gorm:"index" json:"first_confirmed_booking_at,omitempty"`
	GoogleEverConnected          bool       `gorm:"default:false" json:"-"`
	GoogleLastTokenErrorAt       *time.Time `json:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (t *Tenant) GetAllowedEmbedOrigins() []string {
	if t.AllowedEmbedOrigins == "" || t.AllowedEmbedOrigins == "[]" {
		return []string{}
	}
	var origins []string
	if err := json.Unmarshal([]byte(t.AllowedEmbedOrigins), &origins); err != nil {
		return []string{}
	}
	return origins
}

func (t *Tenant) SetAllowedEmbedOrigins(origins []string) {
	if origins == nil {
		origins = []string{}
	}
	data, _ := json.Marshal(origins)
	t.AllowedEmbedOrigins = string(data)
}

type User struct {
	ID                      uint      `gorm:"primaryKey" json:"id"`
	Email                   string    `gorm:"uniqueIndex:idx_user_email_tenant;size:255;not null" json:"email"`
	FullName                string    `gorm:"size:255" json:"full_name,omitempty"`
	JobTitle                string    `gorm:"size:120" json:"job_title,omitempty"`
	Specialty               string    `gorm:"size:120" json:"specialty,omitempty"`
	Phone                   string    `gorm:"size:50" json:"phone,omitempty"`
	DoctorID                *uint     `gorm:"index" json:"doctor_id,omitempty"`
	UserOnboardingCompleted bool      `gorm:"default:false" json:"user_onboarding_completed"`
	GoogleCalendarID        string    `gorm:"size:255" json:"google_calendar_id,omitempty"`
	GoogleConnectedEmail    string    `gorm:"size:255" json:"google_connected_email,omitempty"`
	GoogleCalendarToken     string    `gorm:"type:text" json:"-"`
	CalendarScope           string    `gorm:"size:32;default:'all'" json:"calendar_scope"` // "all" or "own"
	CanSyncOwnCalendar      bool      `gorm:"default:true" json:"can_sync_own_calendar"`
	Password             string     `json:"-"`
	Role                 string     `gorm:"size:100;default:staff" json:"role"`
	Status               string     `gorm:"size:50;default:active" json:"status"` // "active", "disabled"
	MustChangePassword   bool       `gorm:"default:false" json:"must_change_password"`
	TokenVersion         int        `gorm:"default:1" json:"token_version"`
	TenantID             uint       `gorm:"index" json:"tenant_id"`
	ClerkUserID          string     `gorm:"index;size:255" json:"clerk_user_id,omitempty"`
	InviteTokenHash      string     `gorm:"size:128;index" json:"-"`
	InviteTokenExpiresAt *time.Time `json:"-"`
	LastLoginAt          *time.Time `gorm:"index" json:"last_login_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

const (
	RolePlatformAdmin = "platform_admin"
	RoleTenantAdmin   = "tenant_admin"
	RoleStaff         = "staff"
)

type Appointment struct {
	ID                     uint      `gorm:"primaryKey" json:"id"`
	TenantID               uint      `gorm:"index;index:idx_appt_tenant_date_status,priority:1;index:idx_appt_tenant_created,priority:1" json:"tenant_id"`
	PatientID              *uint     `gorm:"index" json:"patient_id,omitempty"`
	PatientName            string    `gorm:"size:255;not null" json:"patient_name"`
	PatientPhone           string    `gorm:"size:50" json:"patient_phone,omitempty"`
	PatientEmail           string    `gorm:"size:255" json:"patient_email,omitempty"`
	Doctor                 string    `gorm:"size:255;not null" json:"doctor"`
	DoctorID               *uint     `gorm:"index" json:"doctor_id,omitempty"`
	BranchID               *uint     `gorm:"index" json:"branch_id,omitempty"`
	BranchName             string    `gorm:"size:255" json:"branch_name,omitempty"`
	Date                   string    `gorm:"size:10;not null;index:idx_appt_tenant_date_status,priority:2" json:"date"`
	Time                   string    `gorm:"size:5;not null" json:"time"`
	Reason                 string    `gorm:"size:500" json:"reason"`
	Status                 string    `gorm:"size:50;default:pending;index:idx_appt_tenant_date_status,priority:3" json:"status"`
	ConsultationFee        float64   `json:"consultation_fee,omitempty"`
	CancellationReason     string    `gorm:"size:500" json:"cancellation_reason,omitempty"`
	Source                 *string   `gorm:"size:30;index" json:"source,omitempty"`
	GoogleEventID          string    `gorm:"size:255" json:"google_event_id,omitempty"`
	ClinicGoogleEventID    string    `gorm:"size:255" json:"clinic_google_event_id,omitempty"`
	DoctorGoogleEventID    string    `gorm:"size:255" json:"doctor_google_event_id,omitempty"`
	ChatwootConversationID *int      `json:"chatwoot_conversation_id,omitempty"`
	ChatwootMessageID      *int      `json:"chatwoot_message_id,omitempty"`
	ConsentRecordID        *uint     `gorm:"index" json:"consent_record_id,omitempty"`
	Reminder24hSent        bool       `gorm:"column:reminder_24h_sent;default:false" json:"reminder_24h_sent"`
	Reminder3hSent         bool       `gorm:"column:reminder_3h_sent;default:false" json:"reminder_3h_sent"`
	ConfirmedAt            *time.Time `json:"confirmed_at,omitempty"`
	ConfirmedByUserID      *uint      `gorm:"index" json:"confirmed_by_user_id,omitempty"`
	ConfirmationMethod     string     `gorm:"size:20" json:"confirmation_method,omitempty"`
	Version                int        `gorm:"default:1" json:"version"`
	CancelReason           string     `gorm:"size:40" json:"cancel_reason,omitempty"`
	CancelledBy            string     `gorm:"size:120" json:"cancelled_by,omitempty"`
	StaffBooking           bool       `gorm:"-" json:"-"`
	WaiverToken            string     `gorm:"-" json:"waiver_token,omitempty"`
	PendingWaiverToken     string     `gorm:"size:512" json:"-"`
	CreatedAt              time.Time  `gorm:"index:idx_appt_tenant_created,priority:2" json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

// Appointment status constants
const (
	StatusPending    = "pending"
	StatusConfirmed  = "confirmed"
	StatusCheckedIn  = "checked_in"
	StatusInProgress = "in_progress"
	StatusCancelled  = "cancelled"
	StatusCompleted  = "completed"
	StatusNoShow     = "no_show"
)

func isValidStatus(status string) bool {
	switch status {
	case StatusPending, StatusConfirmed, StatusCheckedIn, StatusInProgress, StatusCancelled, StatusCompleted, StatusNoShow:
		return true
	default:
		return false
	}
}

type Doctor struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	TenantID         uint      `gorm:"index" json:"tenant_id"`
	Name             string    `gorm:"size:255;not null" json:"name"`
	Specialty        string    `gorm:"size:255" json:"specialty"`
	Bio              string    `gorm:"size:500" json:"bio"`
	WorkDays         string    `gorm:"size:100;default:'Mon,Tue,Wed,Thu,Fri,Sat'" json:"work_days"`
	WorkStart        string    `gorm:"size:5;default:'09:00'" json:"work_start"`
	WorkEnd          string    `gorm:"size:5;default:'17:00'" json:"work_end"`
	SlotMinutes      int       `gorm:"default:30" json:"slot_minutes"`
	Active           bool      `gorm:"default:true" json:"active"`
	ConsultationFee  float64   `gorm:"default:0" json:"consultation_fee"`
	BranchID         *uint     `gorm:"index" json:"branch_id,omitempty"`
	BranchName       string    `gorm:"size:255" json:"branch_name,omitempty"`
	GoogleCalendarID      string    `gorm:"size:255" json:"google_calendar_id,omitempty"`
	GoogleConnectedEmail  string    `gorm:"size:255" json:"google_connected_email,omitempty"`
	GoogleCalendarToken   string    `gorm:"type:text" json:"-"`
	GoogleCalendarSynced  bool      `gorm:"-" json:"google_calendar_connected"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Branch represents a physical hospital/clinic branch or facility location
type Branch struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TenantID  uint      `gorm:"index;not null" json:"tenant_id"`
	Name      string    `gorm:"size:255;not null" json:"name"`
	Address   string    `gorm:"size:500" json:"address,omitempty"`
	Phone     string    `gorm:"size:50" json:"phone,omitempty"`
	Active    bool      `gorm:"default:true" json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Patient represents an identified patient record linked to phone and Chatwoot contact
type Patient struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	TenantID          uint      `gorm:"index:idx_patient_phone_tenant;not null" json:"tenant_id"`
	Name              string    `gorm:"size:255;not null" json:"name"`
	Phone             string    `gorm:"index:idx_patient_phone_tenant;size:50;not null" json:"phone"`
	Email             string    `gorm:"size:255" json:"email,omitempty"`
	Gender            string    `gorm:"size:32" json:"gender,omitempty"`
	DOB               string    `gorm:"size:20" json:"dob,omitempty"`
	BloodType         string    `gorm:"size:12" json:"blood_type,omitempty"`
	Insurance         string    `gorm:"size:120" json:"insurance,omitempty"`
	ChatwootContactID *int      `gorm:"index" json:"chatwoot_contact_id,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ChatSession represents persistent conversation state across messages and server restarts
type ChatSession struct {
	ID                     uint      `gorm:"primaryKey" json:"id"`
	SessionID              string    `gorm:"uniqueIndex;size:120;not null" json:"session_id"`
	TenantID               uint      `gorm:"index;not null" json:"tenant_id"`
	ProviderID             uint      `gorm:"index" json:"provider_id"`
	PatientID              *uint     `gorm:"index" json:"patient_id,omitempty"`
	PatientPhone           string    `gorm:"size:50" json:"patient_phone,omitempty"`
	PatientName            string    `gorm:"size:255" json:"patient_name,omitempty"`
	ChatwootAccountID      int       `json:"chatwoot_account_id,omitempty"`
	ChatwootInboxID        int       `gorm:"index" json:"chatwoot_inbox_id,omitempty"`
	ChatwootConversationID int       `gorm:"index" json:"chatwoot_conversation_id,omitempty"`
	ChatwootContactID      int       `json:"chatwoot_contact_id,omitempty"`
	CurrentIntent          string    `gorm:"size:100" json:"current_intent,omitempty"`
	SelectedDoctorID       *uint     `json:"selected_doctor_id,omitempty"`
	SelectedDoctorName     string    `gorm:"size:255" json:"selected_doctor_name,omitempty"`
	SelectedBranchID       *uint     `json:"selected_branch_id,omitempty"`
	SelectedBranchName     string    `gorm:"size:255" json:"selected_branch_name,omitempty"`
	SelectedDate           string    `gorm:"size:20" json:"selected_date,omitempty"`
	SelectedTime           string    `gorm:"size:20" json:"selected_time,omitempty"`
	SelectedReason         string    `gorm:"size:500" json:"selected_reason,omitempty"`
	SelectedAppointmentID  *uint     `json:"selected_appointment_id,omitempty"`
	WorkflowState          string    `gorm:"size:50;default:'initial'" json:"workflow_state"`
	AwaitingConfirmation   bool      `gorm:"default:false" json:"awaiting_confirmation"`
	AIEnabled              bool      `gorm:"default:true" json:"ai_enabled"`
	HumanHandover          bool      `gorm:"default:false" json:"human_handover"`
	HandoverReason         string    `gorm:"size:255" json:"handover_reason,omitempty"`
	ConversationSummary    string    `gorm:"type:text" json:"conversation_summary,omitempty"`
	LastUserMessage        string    `gorm:"type:text" json:"last_user_message,omitempty"`
	LastAIMessage          string    `gorm:"type:text" json:"last_ai_message,omitempty"`
	LastProcessedMessageID int       `json:"last_processed_message_id,omitempty"`
	UnreadCount            int       `gorm:"default:0" json:"unread_count"`
	ConsentRecordID        *uint      `gorm:"index" json:"consent_record_id,omitempty"`
	ConsentState           string     `gorm:"size:24;default:''" json:"consent_state,omitempty"`
	LastInboundAt          *time.Time `json:"last_inbound_at,omitempty"`
	PreferredLanguage      string     `gorm:"size:10;default:'en'" json:"preferred_language,omitempty"`
	UpdatedAt              time.Time  `json:"updated_at"`
	CreatedAt              time.Time  `json:"created_at"`
}

// ChatwootProcessedMessage stores idempotency keys for webhook deduplication
type ChatwootProcessedMessage struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	MessageID      int       `gorm:"uniqueIndex:idx_chatwoot_msg;not null" json:"message_id"`
	ConversationID int       `gorm:"index" json:"conversation_id"`
	InboxID        int       `gorm:"index" json:"inbox_id"`
	TenantID       uint      `gorm:"index" json:"tenant_id"`
	ProcessedAt    time.Time `gorm:"not null" json:"processed_at"`
}

type AuditLog struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	At          time.Time `gorm:"not null;index" json:"at"`
	ActorUserID uint      `gorm:"index" json:"actor_user_id"`
	ActorRole   string    `gorm:"size:100;index" json:"actor_role"`
	TenantID    uint      `gorm:"index" json:"tenant_id"` // 0 if platform-wide
	Action      string    `gorm:"size:100;not null;index" json:"action"`
	Entity      string    `gorm:"size:100;not null;index" json:"entity"`
	EntityID    uint      `gorm:"index" json:"entity_id"`
	Details     string    `gorm:"type:text" json:"details,omitempty"`
	IP          string    `gorm:"size:100" json:"ip"`
}

type ReasonOption struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TenantID  uint      `gorm:"index" json:"tenant_id"`
	Label     string    `gorm:"size:255;not null" json:"label"`
	Active    bool      `gorm:"default:true" json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type PasswordResetToken struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	Email     string    `gorm:"index;size:255;not null" json:"email"`
	TokenHash string    `gorm:"uniqueIndex;size:64;not null" json:"token_hash"`
	ExpiresAt time.Time `gorm:"index;not null" json:"expires_at"`
	Used      bool      `gorm:"default:false" json:"used"`
	CreatedAt time.Time `json:"created_at"`
}

type ChatContext struct {
	DoctorID *uint   `json:"doctor_id"`
	ReasonID *uint   `json:"reason_id"`
	Source   *string `json:"source"`
}

type ChatRequest struct {
	Message         string       `json:"message"`
	SessionID       string       `json:"session_id"`
	Context         *ChatContext `json:"context,omitempty"`
	ConsentAccepted bool         `json:"consent_accepted,omitempty"`
	PolicyVersion   string       `json:"policy_version,omitempty"`
	WaiverToken     string       `json:"waiver_token,omitempty"`
}

type ChatResponse struct {
	Message           string       `json:"message,omitempty"`
	Reply             string       `json:"reply,omitempty"`
	SessionID         string       `json:"session_id,omitempty"`
	Appointment       *Appointment `json:"appointment,omitempty"`
	Emergency         bool         `json:"emergency,omitempty"`
	EmergencyCategory string       `json:"emergency_category,omitempty"`
	EmergencyNumber   string       `json:"emergency_number,omitempty"`
}

// ConsentRecord stores minimal pseudonymous patient consent metadata for web and WhatsApp channels.
type ConsentRecord struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	TenantID      uint      `gorm:"index;not null" json:"tenant_id"`
	SubjectHash   string    `gorm:"size:64;index;not null" json:"subject_hash"`
	Channel       string    `gorm:"size:20;index;not null" json:"channel"` // "web" | "whatsapp"
	ConsentMode   string    `gorm:"size:20;default:'explicit'" json:"consent_mode"`
	PolicyVersion string    `gorm:"size:40;not null" json:"policy_version"`
	AcceptedAt    time.Time `gorm:"not null" json:"accepted_at"`
	IPHash        string    `gorm:"size:64" json:"ip_hash,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// In-memory conversation state per session
// This is non-persistent and intended for short-lived conversational context.
// For production, consider Redis or a DB table to persist context across replicas.
type ConversationState struct {
	LastUserMessage       string
	LastAIMessage         string
	Draft                 Appointment
	AwaitingConfirmation  bool
	Expecting             string // "name" | "doctor" | "date" | "time" | "reason" | ""
	ConsentRecordID       *uint
	UpdatedAt             time.Time
}

// PatientAllergy stores clinically documented or patient-reported allergies.
type PatientAllergy struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	TenantID     uint      `gorm:"index;not null" json:"tenant_id"`
	PatientID    uint      `gorm:"index;not null" json:"patient_id"`
	Allergen     string    `gorm:"size:255;not null" json:"allergen"`
	Reaction     string    `gorm:"size:500" json:"reaction"`
	Severity     string    `gorm:"size:32;default:'Moderate'" json:"severity"`
	Verified     bool      `gorm:"default:false" json:"verified"`
	DocumentedBy string    `gorm:"size:255" json:"documented_by,omitempty"`
	RecordedAt   string    `gorm:"size:20" json:"recorded_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// PatientPrescription tracks medications prescribed to a clinic patient.
type PatientPrescription struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	TenantID    uint      `gorm:"index;not null" json:"tenant_id"`
	PatientID   uint      `gorm:"index;not null" json:"patient_id"`
	Medication  string    `gorm:"size:255;not null" json:"medication"`
	Dosage      string    `gorm:"size:255" json:"dosage"`
	Prescriber  string    `gorm:"size:255" json:"prescriber"`
	IssuedAt    string    `gorm:"size:20" json:"issued_at"`
	RefillsLeft int       `gorm:"default:0" json:"refills_left"`
	Status      string    `gorm:"size:40;default:'Active'" json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// VisitRecord captures clinical encounters, vitals, diagnoses, notes, and visit prep checklists.
type VisitRecord struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	TenantID      uint      `gorm:"index;not null" json:"tenant_id"`
	PatientID     *uint     `gorm:"index" json:"patient_id,omitempty"`
	PatientName   string    `gorm:"size:255" json:"patient_name"`
	AppointmentID *uint     `gorm:"index" json:"appointment_id,omitempty"`
	Doctor        string    `gorm:"size:255" json:"doctor"`
	BranchName    string    `gorm:"size:255" json:"branch_name,omitempty"`
	Date          string    `gorm:"size:20" json:"date"`
	Time          string    `gorm:"size:10" json:"time"`
	Diagnosis     string    `gorm:"size:500" json:"diagnosis"`
	BloodPressure string    `gorm:"size:40" json:"bp,omitempty"`
	HeartRate     string    `gorm:"size:40" json:"hr,omitempty"`
	Temperature   string    `gorm:"size:40" json:"temp,omitempty"`
	SpO2          string    `gorm:"size:40" json:"spo2,omitempty"`
	FastingGlucose string   `gorm:"size:40" json:"fast_glucose,omitempty"`
	ClinicalNote  string    `gorm:"type:text" json:"clinical_note"`
	ChecklistJSON string    `gorm:"type:text" json:"checklist_json,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// DoctorTimeOff stores date-specific blocked days / leave for doctors.
type DoctorTimeOff struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TenantID  uint      `gorm:"index;not null" json:"tenant_id"`
	DoctorID  uint      `gorm:"index;not null" json:"doctor_id"`
	Date      string    `gorm:"size:20;index;not null" json:"date"`
	Reason    string    `gorm:"size:255" json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// ChatMessage persists full multi-turn WhatsApp/Chatwoot messages per ChatSession.
type ChatMessage struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	TenantID          uint      `gorm:"index;not null" json:"tenant_id"`
	SessionID         string    `gorm:"index;size:120;not null" json:"session_id"`
	Sender            string    `gorm:"size:20;not null" json:"sender"` // "patient" | "ai" | "human"
	Text              string    `gorm:"type:text;not null" json:"text"`
	ExternalMessageID int       `gorm:"index" json:"external_message_id,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

const (
	FlowStageTriage     = "triage"
	FlowStageDoctor     = "doctor"
	FlowStageLab        = "lab"
	FlowStagePharmacy   = "pharmacy"
	FlowStageDischarged = "discharged"
)

func isValidFlowStage(stage string) bool {
	switch stage {
	case FlowStageTriage, FlowStageDoctor, FlowStageLab, FlowStagePharmacy, FlowStageDischarged:
		return true
	default:
		return false
	}
}

// PatientFlow tracks a patient's real-time journey across Triage -> Doctor -> Lab / Pharmacy -> Discharged.
type PatientFlow struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	TenantID       uint      `gorm:"index;not null" json:"tenant_id"`
	PatientID      *uint     `gorm:"index" json:"patient_id,omitempty"`
	AppointmentID  *uint     `gorm:"index" json:"appointment_id,omitempty"`
	PatientName    string    `gorm:"size:255;not null" json:"patient_name"`
	PatientPhone   string    `gorm:"size:50" json:"patient_phone,omitempty"`
	Doctor         string    `gorm:"size:255" json:"doctor,omitempty"`
	Stage          string    `gorm:"size:32;index;default:'triage'" json:"stage"`
	Priority       string    `gorm:"size:32;default:'routine'" json:"priority"` // routine | urgent | emergency
	TriageVitals   string    `gorm:"size:255" json:"triage_vitals,omitempty"`
	ChiefComplaint string    `gorm:"size:500" json:"chief_complaint,omitempty"`
	LabOrders      string    `gorm:"type:text" json:"lab_orders,omitempty"`
	PharmacyNotes  string    `gorm:"type:text" json:"pharmacy_notes,omitempty"`
	Notes          string    `gorm:"type:text" json:"notes,omitempty"`
	EnteredStageAt time.Time `gorm:"not null" json:"entered_stage_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// PatientFlowEvent records audit/handoff transitions between hospital stages.
type PatientFlowEvent struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TenantID  uint      `gorm:"index;not null" json:"tenant_id"`
	FlowID    uint      `gorm:"index;not null" json:"flow_id"`
	FromStage string    `gorm:"size:32" json:"from_stage"`
	ToStage   string    `gorm:"size:32;not null" json:"to_stage"`
	MovedBy   string    `gorm:"size:255" json:"moved_by,omitempty"`
	Note      string    `gorm:"size:500" json:"note,omitempty"`
	MovedAt   time.Time `gorm:"not null" json:"moved_at"`
}

// ChatwootUnsignedWebhookEvent records timestamps of unsigned Chatwoot webhook deliveries in log rollout mode.
type ChatwootUnsignedWebhookEvent struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	TenantID   uint      `gorm:"index;not null" json:"tenant_id"`
	ReceivedAt time.Time `gorm:"index;not null" json:"received_at"`
}

// AppMetadata stores lightweight deployment-wide metadata (e.g. rollout defaults).
type AppMetadata struct {
	Key       string    `gorm:"primaryKey;size:100" json:"key"`
	Value     string    `gorm:"size:255;not null" json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RebookWaiverUse tracks single-use doctor_unavailable rebooking waiver token redemptions.
type RebookWaiverUse struct {
	ID                    uint      `gorm:"primaryKey" json:"id"`
	TenantID              uint      `gorm:"index;not null" json:"tenant_id"`
	TokenHash             string    `gorm:"uniqueIndex;size:64;not null" json:"token_hash"`
	BatchID               uint      `gorm:"index" json:"batch_id"`
	OriginalAppointmentID uint      `gorm:"index" json:"original_appointment_id"`
	NewAppointmentID      uint      `gorm:"index" json:"new_appointment_id"`
	UsedAt                time.Time `gorm:"not null" json:"used_at"`
}

// NotificationTemplate stores per-tenant event/language templates and Meta template metadata.
type NotificationTemplate struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	TenantID             uint       `gorm:"uniqueIndex:idx_notif_tpl_tenant_evt_lang;not null" json:"tenant_id"`
	EventType            string     `gorm:"uniqueIndex:idx_notif_tpl_tenant_evt_lang;size:64;not null" json:"event_type"`
	Language             string     `gorm:"uniqueIndex:idx_notif_tpl_tenant_evt_lang;size:8;not null" json:"language"`
	Body                 string     `gorm:"type:text;not null" json:"body"`
	Enabled              bool       `gorm:"default:true" json:"enabled"`
	WhatsAppTemplateName string     `gorm:"size:128" json:"whatsapp_template_name,omitempty"`
	WhatsAppTemplateID   string     `gorm:"size:128;index" json:"whatsapp_template_id,omitempty"`
	WhatsAppStatus       string     `gorm:"size:32;default:'draft'" json:"whatsapp_status"` // draft|PENDING|APPROVED|REJECTED|PAUSED|DISABLED
	WhatsAppCategory     string     `gorm:"size:32;default:'UTILITY'" json:"whatsapp_category,omitempty"`
	CategoryMismatch     bool       `gorm:"default:false" json:"category_mismatch"`
	CategoryAccepted     bool       `gorm:"default:false" json:"category_accepted"`
	RejectionReason      string     `gorm:"type:text" json:"rejection_reason,omitempty"`
	TemplateVersion      int        `gorm:"default:1" json:"template_version"`
	NeedsNativeReview    bool       `gorm:"default:false" json:"needs_native_review"`
	ReviewedByUserID     *uint      `gorm:"index" json:"reviewed_by_user_id,omitempty"`
	ReviewedAt           *time.Time `json:"reviewed_at,omitempty"`
	UpdatedAt            time.Time  `json:"updated_at"`
	CreatedAt            time.Time  `json:"created_at"`
}

// NotificationBatch groups doctor_unavailable or bulk_notice notifications.
type NotificationBatch struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	TenantID       uint       `gorm:"index;not null" json:"tenant_id"`
	Kind           string     `gorm:"size:40;not null" json:"kind"` // doctor_unavailable | bulk_notice
	CreatedBy      uint       `gorm:"index" json:"created_by"`
	FiltersJSON    string     `gorm:"type:text" json:"filters_json,omitempty"`
	ReasonCategory string     `gorm:"size:40" json:"reason_category,omitempty"`
	Action         string     `gorm:"size:40" json:"action,omitempty"`
	CountsJSON     string     `gorm:"type:text" json:"counts_json,omitempty"`
	Status         string     `gorm:"size:24;default:'draft'" json:"status"` // draft|confirmed|sending|done|cancelled
	CreatedAt      time.Time  `json:"created_at"`
	ConfirmedAt    *time.Time `json:"confirmed_at,omitempty"`
}

// Notification records queued and dispatched patient notifications with strict idempotency.
type Notification struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	TenantID         uint       `gorm:"index;not null" json:"tenant_id"`
	AppointmentID    uint       `gorm:"index;not null" json:"appointment_id"`
	BatchID          *uint      `gorm:"index" json:"batch_id,omitempty"`
	EventType        string     `gorm:"size:64;index;not null" json:"event_type"`
	Channel          string     `gorm:"size:32;not null" json:"channel"` // whatsapp_session|whatsapp_template|sms|email|none
	ToMasked         string     `gorm:"size:64" json:"to_masked"`
	Status           string     `gorm:"size:32;index;not null" json:"status"` // queued|sending|sent|delivered|failed|unreachable|skipped|opted_out|skipped_billing
	ProviderRef      string     `gorm:"size:255" json:"provider_ref,omitempty"`
	ErrorCode        string     `gorm:"size:120" json:"error_code,omitempty"`
	Attempts         int        `gorm:"default:0" json:"attempts"`
	NextAttemptAt    *time.Time `gorm:"index" json:"next_attempt_at,omitempty"`
	Language         string     `gorm:"size:8;default:'en'" json:"language"`
	Urgent           bool       `gorm:"default:false" json:"urgent"`
	RenderedVarsJSON string     `gorm:"type:text" json:"-"`
	CustomBody       string     `gorm:"type:text" json:"-"`
	IdempotencyKey   string     `gorm:"uniqueIndex;size:180;not null" json:"idempotency_key"`
	CreatedAt        time.Time  `json:"created_at"`
	SentAt           *time.Time `json:"sent_at,omitempty"`
}

// NotificationOptOut records per-tenant hashed phone opt-outs (STOP / ACHA).
type NotificationOptOut struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TenantID  uint      `gorm:"uniqueIndex:idx_notif_optout_tenant_phone;not null" json:"tenant_id"`
	PhoneHash string    `gorm:"uniqueIndex:idx_notif_optout_tenant_phone;size:64;not null" json:"phone_hash"`
	CreatedAt time.Time `json:"created_at"`
}

// CalendarConflict tracks external Google Calendar overlaps with active Booka appointments (zero event titles stored).
type CalendarConflict struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	TenantID          uint       `gorm:"index;not null" json:"tenant_id"`
	AppointmentID     uint       `gorm:"index;not null" json:"appointment_id"`
	DoctorID          uint       `gorm:"index;not null" json:"doctor_id"`
	Start             string     `gorm:"size:40;not null" json:"start"`
	End               string     `gorm:"size:40;not null" json:"end"`
	Status            string     `gorm:"size:20;default:'open';index" json:"status"` // open | dismissed
	DetectedAt        time.Time  `json:"detected_at"`
	DismissedByUserID *uint      `json:"dismissed_by_user_id,omitempty"`
	DismissedAt       *time.Time `json:"dismissed_at,omitempty"`
}

// ============================================================
// Script 6 PR3: Platform Telemetry, Health & Clinic CRM Models
// ============================================================

// MetricDaily stores daily pre-aggregated platform or per-tenant integer/float counters (Africa/Nairobi date).
type MetricDaily struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Date        string    `gorm:"size:10;uniqueIndex:idx_metric_daily_uniq,priority:1;index;not null" json:"date"`
	TenantID    *uint     `gorm:"index" json:"tenant_id,omitempty"`
	TenantScope string    `gorm:"size:32;uniqueIndex:idx_metric_daily_uniq,priority:2;not null" json:"-"` // "platform" or "t:<id>"
	Key         string    `gorm:"size:80;uniqueIndex:idx_metric_daily_uniq,priority:3;index;not null" json:"key"`
	DimsJSON    string    `gorm:"type:text" json:"dims_json,omitempty"`
	DimsHash    string    `gorm:"size:64;uniqueIndex:idx_metric_daily_uniq,priority:4;not null" json:"-"`
	Value       float64   `gorm:"not null" json:"value"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// LLMUsageDaily stores daily Groq token counts and latencies per tenant (zero prompt/response content).
type LLMUsageDaily struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Date         string    `gorm:"size:10;uniqueIndex:idx_llm_daily_uniq,priority:1;not null" json:"date"`
	TenantID     uint      `gorm:"uniqueIndex:idx_llm_daily_uniq,priority:2;index;not null" json:"tenant_id"`
	Calls        int64     `gorm:"default:0" json:"calls"`
	InputTokens  int64     `gorm:"default:0" json:"input_tokens"`
	OutputTokens int64     `gorm:"default:0" json:"output_tokens"`
	Errors       int64     `gorm:"default:0" json:"errors"`
	Timeouts     int64     `gorm:"default:0" json:"timeouts"`
	P95Ms        float64   `gorm:"default:0" json:"p95_ms"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// RequestStatDaily stores daily HTTP request counts, 5xx counts, and latency percentiles by route group (no raw URLs).
type RequestStatDaily struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Date       string    `gorm:"size:10;uniqueIndex:idx_req_stat_uniq,priority:1;not null" json:"date"`
	RouteGroup string    `gorm:"size:80;uniqueIndex:idx_req_stat_uniq,priority:2;not null" json:"route_group"`
	Count      int64     `gorm:"default:0" json:"count"`
	Errors5xx  int64     `gorm:"default:0" json:"errors_5xx"`
	P50Ms      float64   `gorm:"default:0" json:"p50_ms"`
	P95Ms      float64   `gorm:"default:0" json:"p95_ms"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// JobRun records background worker executions and failures.
type JobRun struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	Name       string     `gorm:"size:80;index:idx_job_run_name_start,priority:1;not null" json:"name"`
	StartedAt  time.Time  `gorm:"index:idx_job_run_name_start,priority:2;not null" json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Status     string     `gorm:"size:24;index;not null" json:"status"` // ok | error | running
	ErrorCode  string     `gorm:"size:120" json:"error_code,omitempty"`
	Items      int        `gorm:"default:0" json:"items"`
}

// WebhookStatDaily records daily inbound webhook success and signature failure counts per provider.
type WebhookStatDaily struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	Date              string    `gorm:"size:10;uniqueIndex:idx_webhook_stat_uniq,priority:1;not null" json:"date"`
	Provider          string    `gorm:"size:32;uniqueIndex:idx_webhook_stat_uniq,priority:2;not null" json:"provider"` // chatwoot | daraja | paystack | ratiba
	TenantID          *uint     `gorm:"index" json:"tenant_id,omitempty"`
	TenantScope       string    `gorm:"size:32;uniqueIndex:idx_webhook_stat_uniq,priority:3;not null" json:"-"`
	SuccessCount      int64     `gorm:"default:0" json:"success_count"`
	FailureCount      int64     `gorm:"default:0" json:"failure_count"`
	SignatureFailures int64     `gorm:"default:0" json:"signature_failures"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// GoogleTokenFailure records OAuth token refresh errors without logging tokens.
type GoogleTokenFailure struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	TenantID   uint      `gorm:"index;not null" json:"tenant_id"`
	DoctorID   *uint     `gorm:"index" json:"doctor_id,omitempty"`
	UserID     *uint     `gorm:"index" json:"user_id,omitempty"`
	ErrorCode  string    `gorm:"size:80;not null" json:"error_code"`
	OccurredAt time.Time `gorm:"index;not null" json:"occurred_at"`
}

// ClientAccount tracks each prospect or onboarded clinic in the platform CRM.
type ClientAccount struct {
	ID                 uint       `gorm:"primaryKey" json:"id"`
	TenantID           *uint      `gorm:"uniqueIndex" json:"tenant_id,omitempty"`
	Name               string     `gorm:"size:255;index;not null" json:"name"`
	Stage              string     `gorm:"size:32;index;default:'lead';not null" json:"stage"` // lead|signed_up|onboarding|trial|customer|at_risk|past_due|churned|lost
	StageOverride      bool       `gorm:"default:false" json:"stage_override"`
	StageChangedAt     time.Time  `gorm:"index" json:"stage_changed_at"`
	OwnerUserID        *uint      `gorm:"index" json:"owner_user_id,omitempty"`
	Source             string     `gorm:"size:64;index;default:'direct'" json:"source"`
	TagsJSON           string     `gorm:"type:text" json:"tags_json,omitempty"`
	LostReason         string     `gorm:"size:255" json:"lost_reason,omitempty"`
	LostReasonCategory string     `gorm:"size:64" json:"lost_reason_category,omitempty"`
	PilotUntil         *time.Time `json:"pilot_until,omitempty"`
	PilotNotes         string     `gorm:"size:500" json:"pilot_notes,omitempty"`
	LastActivityAt     *time.Time `gorm:"index" json:"last_activity_at,omitempty"`
	CreatedAt          time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// CRMContact stores clinic staff business contacts (never patient contacts).
type CRMContact struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	AccountID uint      `gorm:"index;not null" json:"account_id"`
	Name      string    `gorm:"size:255;not null" json:"name"`
	Role      string    `gorm:"size:120" json:"role,omitempty"`
	Phone     string    `gorm:"size:64;index" json:"phone,omitempty"`
	Email     string    `gorm:"size:255;index" json:"email,omitempty"`
	IsPrimary bool      `gorm:"default:false" json:"is_primary"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CRMNote stores platform staff notes on a ClientAccount (max 2000 chars, never patient PII).
type CRMNote struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	AccountID uint      `gorm:"index;not null" json:"account_id"`
	AuthorID  uint      `gorm:"index;not null" json:"author_id"`
	Body      string    `gorm:"type:text;not null" json:"body"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

// CRMTask tracks follow-up tasks (manual or auto-created by lifecycle rules).
type CRMTask struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	AccountID  uint       `gorm:"index;not null" json:"account_id"`
	AssigneeID *uint      `gorm:"index" json:"assignee_id,omitempty"`
	Title      string     `gorm:"size:255;not null" json:"title"`
	DueAt      *time.Time `gorm:"index" json:"due_at,omitempty"`
	Status     string     `gorm:"size:20;index;default:'open';not null" json:"status"` // open|done|snoozed
	CreatedBy  string     `gorm:"size:20;default:'manual';not null" json:"created_by"` // auto|manual
	RuleKey    string     `gorm:"size:80;index" json:"rule_key,omitempty"`
	DedupeKey  *string    `gorm:"uniqueIndex;size:160" json:"-"`
	DoneAt     *time.Time `json:"done_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// CRMActivity stores append-only manual and automated lifecycle events on a ClientAccount.
type CRMActivity struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	AccountID uint      `gorm:"index;not null" json:"account_id"`
	Type      string    `gorm:"size:48;index;not null" json:"type"` // call|whatsapp|visit|email|demo|other|system_*
	IsSystem  bool      `gorm:"default:false;index" json:"is_system"`
	Outcome   string    `gorm:"size:120" json:"outcome,omitempty"`
	Summary   string    `gorm:"size:500;not null" json:"summary"`
	At        time.Time `gorm:"index;not null" json:"at"`
	ActorID   *uint     `gorm:"index" json:"actor_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// PlatformSavedFilter stores saved filter presets per platform admin user.
type PlatformSavedFilter struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	UserID      uint      `gorm:"index;not null" json:"user_id"`
	Name        string    `gorm:"size:80;not null" json:"name"`
	FiltersJSON string    `gorm:"type:text;not null" json:"filters_json"`
	CreatedAt   time.Time `json:"created_at"`
}
