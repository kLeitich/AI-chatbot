package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Notification event types, channels, and statuses.
const (
	EventAppointmentConfirmed       = "appointment_confirmed"
	EventBookingUnconfirmed         = "booking_unconfirmed"
	EventAppointmentRescheduled     = "appointment_rescheduled"
	EventAppointmentCancelledClinic = "appointment_cancelled_by_clinic"
	EventDoctorUnavailable          = "doctor_unavailable"
	EventDoctorChanged              = "doctor_changed"
	EventBulkNotice                 = "bulk_notice"
	EventAppointmentReminder24h     = "appointment_reminder_24h"
	EventAppointmentReminder3h      = "appointment_reminder_3h"

	NotifChannelWhatsAppSession  = "whatsapp_session"
	NotifChannelWhatsAppTemplate = "whatsapp_template"
	NotifChannelSMS              = "sms"
	NotifChannelEmail            = "email"
	NotifChannelNone             = "none"

	NotifStatusQueued         = "queued"
	NotifStatusSending        = "sending"
	NotifStatusSent           = "sent"
	NotifStatusDelivered      = "delivered"
	NotifStatusFailed         = "failed"
	NotifStatusUnreachable    = "unreachable"
	NotifStatusSkipped        = "skipped"
	NotifStatusOptedOut       = "opted_out"
	NotifStatusSkippedBilling = "skipped_billing"

	TemplateWAStatusDraft     = "draft"
	TemplateWAStatusSubmitted = "submitted"
	TemplateWAStatusApproved  = "approved"
	TemplateWAStatusRejected  = "rejected"
)

type NotificationParams struct {
	BatchID        *uint
	NoticeText     string
	CustomBody     string
	IdempotencyKey string
	OverrideLang   string
	ForceUrgent    bool
}

type DefaultTemplateSpec struct {
	EventType         string
	Language          string
	Body              string
	ParamCount        int
	NeedsNativeReview bool
}

var defaultNotificationTemplates = []DefaultTemplateSpec{
	{
		EventType:         EventAppointmentConfirmed,
		Language:          "en",
		Body:              "Hello {{1}}, your appointment at {{2}} on {{3}} at {{4}} with {{5}} is confirmed.",
		ParamCount:        5,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventAppointmentConfirmed,
		Language:          "sw",
		Body:              "Habari {{1}}, miadi yako katika {{2}} ya {{3}} saa {{4}} na {{5}} imethibitishwa.",
		ParamCount:        5,
		NeedsNativeReview: true,
	},
	{
		EventType:         EventBookingUnconfirmed,
		Language:          "en",
		Body:              "Hello {{1}}, we could not confirm your appointment request at {{2}} for {{3}} at {{4}}. Please choose another time: {{5}} or call {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventBookingUnconfirmed,
		Language:          "sw",
		Body:              "Habari {{1}}, hatukuweza kuthibitisha ombi lako la miadi katika {{2}} la {{3}} saa {{4}}. Tafadhali chagua wakati mwingine: {{5}} au piga {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: true,
	},
	{
		EventType:         EventAppointmentRescheduled,
		Language:          "en",
		Body:              "Hello {{1}}, your appointment at {{2}} has been moved to {{3}} at {{4}} with {{5}}. If this time does not work, please reply or call {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventAppointmentRescheduled,
		Language:          "sw",
		Body:              "Habari {{1}}, miadi yako katika {{2}} imehamishwa hadi {{3}} saa {{4}} na {{5}}. Kama muda huu haukufai, tafadhali jibu ujumbe huu au piga {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: true,
	},
	{
		EventType:         EventAppointmentCancelledClinic,
		Language:          "en",
		Body:              "Hello {{1}}, we are sorry, your appointment at {{2}} on {{3}} at {{4}} has been cancelled. To rebook, visit {{5}} or call {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventAppointmentCancelledClinic,
		Language:          "sw",
		Body:              "Habari {{1}}, samahani, miadi yako katika {{2}} ya {{3}} saa {{4}} imeghairiwa. Ili kupanga upya, tembelea {{5}} au piga {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: true,
	},
	{
		EventType:         EventDoctorUnavailable,
		Language:          "en",
		Body:              "Hello {{1}}, {{2}} is unexpectedly unavailable, so your appointment on {{3}} at {{4}} at {{5}} cannot go ahead. We apologise. Please rebook here: {{6}} or call {{7}}.",
		ParamCount:        7,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventDoctorUnavailable,
		Language:          "sw",
		Body:              "Habari {{1}}, {{2}} hapatikani kwa dharura, kwa hiyo miadi yako ya {{3}} saa {{4}} katika {{5}} haitaendelea. Tunaomba radhi. Tafadhali panga upya hapa: {{6}} au piga {{7}}.",
		ParamCount:        7,
		NeedsNativeReview: true,
	},
	{
		EventType:         EventDoctorChanged,
		Language:          "en",
		Body:              "Hello {{1}}, your appointment on {{2}} at {{3}} at {{4}} will now be with {{5}}. Reply or call {{6}} if you need to change it.",
		ParamCount:        6,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventDoctorChanged,
		Language:          "sw",
		Body:              "Habari {{1}}, miadi yako ya {{2}} saa {{3}} katika {{4}} sasa itakuwa na {{5}}. Jibu au piga {{6}} ukihitaji kubadilisha.",
		ParamCount:        6,
		NeedsNativeReview: true,
	},
	{
		EventType:         EventBulkNotice,
		Language:          "en",
		Body:              "Hello {{1}}, a notice from {{2}} about your appointment on {{3}} at {{4}}: {{5}} For help call {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: false,
	},
	{
		EventType:         EventBulkNotice,
		Language:          "sw",
		Body:              "Habari {{1}}, taarifa kutoka {{2}} kuhusu miadi yako ya {{3}} saa {{4}}: {{5}} Kwa msaada piga {{6}}.",
		ParamCount:        6,
		NeedsNativeReview: true,
	},
}

func expectedTemplateParamCount(eventType string) int {
	for _, spec := range defaultNotificationTemplates {
		if spec.EventType == eventType {
			return spec.ParamCount
		}
	}
	return 0
}

// WhatsAppTemplateSender abstracts sending pre-approved UTILITY templates (implemented in Part 3).
type WhatsAppTemplateSender interface {
	CanSendTemplate(tenant Tenant, eventType, language string) bool
	SendTemplate(tenant Tenant, ap *Appointment, tpl NotificationTemplate, vars []string) (providerRef string, err error)
}

type noopWhatsAppTemplateSender struct{}

func (n *noopWhatsAppTemplateSender) CanSendTemplate(_ Tenant, _, _ string) bool {
	return false
}

func (n *noopWhatsAppTemplateSender) SendTemplate(_ Tenant, _ *Appointment, _ NotificationTemplate, _ []string) (string, error) {
	return "", &permanentNotificationError{code: "WA_TEMPLATE_NOT_CONFIGURED", msg: "WhatsApp template sender is not configured"}
}

// SMSProvider abstracts optional SMS fallback (out of scope for live implementation in Script 5).
type SMSProvider interface {
	IsConfigured(tenant Tenant) bool
	SendSMS(tenant Tenant, toPhone, body string) (providerRef string, err error)
}

type noopSMSProvider struct{}

func (n *noopSMSProvider) IsConfigured(_ Tenant) bool {
	return false
}

func (n *noopSMSProvider) SendSMS(_ Tenant, _, _ string) (string, error) {
	return "", &permanentNotificationError{code: "SMS_NOT_CONFIGURED", msg: "SMS provider is not configured"}
}

type permanentNotificationError struct {
	code string
	msg  string
}

func (e *permanentNotificationError) Error() string {
	return e.msg
}

func isPermanentNotificationError(err error) (string, bool) {
	var pe *permanentNotificationError
	if errors.As(err, &pe) {
		return pe.code, true
	}
	return "", false
}

var (
	whatsAppTemplateSender WhatsAppTemplateSender = &noopWhatsAppTemplateSender{}
	smsProvider            SMSProvider            = &noopSMSProvider{}
	notifWorkerNowFunc                            = func() time.Time { return time.Now().UTC() }

	notifRateMu        sync.Mutex
	notifTenantLastAt  = map[uint]time.Time{}
	notifRatePerSec    = 5
	notifWorkerLockMu  sync.Mutex
	templateVarPattern = regexp.MustCompile(`\{\{(\d+)\}\}`)
)

// AfterCreate seeds the 14 default UTILITY notification templates whenever a clinic tenant is created.
func (t *Tenant) AfterCreate(tx *gorm.DB) error {
	if t == nil || t.ID == 0 {
		return nil
	}
	return seedDefaultNotificationTemplatesTx(tx, t.ID)
}

func seedDefaultNotificationTemplatesTx(tx *gorm.DB, tenantID uint) error {
	if tx == nil || tenantID == 0 {
		return nil
	}
	for _, spec := range defaultNotificationTemplates {
		tpl := NotificationTemplate{
			TenantID:             tenantID,
			EventType:            spec.EventType,
			Language:             spec.Language,
			Body:                 spec.Body,
			Enabled:              true,
			WhatsAppTemplateName: fmt.Sprintf("booka_%s_%s_v1", spec.EventType, spec.Language),
			WhatsAppStatus:       TemplateWAStatusDraft,
			WhatsAppCategory:     "UTILITY",
			TemplateVersion:      1,
			NeedsNativeReview:    spec.NeedsNativeReview,
		}
		_ = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&tpl).Error
	}
	return nil
}

// maskPhoneLast3 masks every character except the final 3 digits so full phone numbers are never logged.
func maskPhoneLast3(phone string) string {
	clean := strings.TrimSpace(phone)
	if clean == "" {
		return ""
	}
	digits := make([]byte, 0, len(clean))
	for i := 0; i < len(clean); i++ {
		if clean[i] >= '0' && clean[i] <= '9' {
			digits = append(digits, clean[i])
		}
	}
	if len(digits) <= 3 {
		return "***" + string(digits)
	}
	return strings.Repeat("*", len(digits)-3) + string(digits[len(digits)-3:])
}

func normalizePhoneDigits(phone string) string {
	var b strings.Builder
	for i := 0; i < len(phone); i++ {
		if phone[i] >= '0' && phone[i] <= '9' {
			b.WriteByte(phone[i])
		}
	}
	digits := b.String()
	if strings.HasPrefix(digits, "0") && len(digits) == 10 {
		return "254" + digits[1:]
	}
	return digits
}

func hashPhoneForOptOut(phone string) string {
	norm := normalizePhoneDigits(phone)
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func isPhoneOptedOut(tenantID uint, phone string) bool {
	if db == nil || tenantID == 0 {
		return false
	}
	ph := hashPhoneForOptOut(phone)
	if ph == "" {
		return false
	}
	var cnt int64
	_ = db.Model(&NotificationOptOut{}).Where("tenant_id = ? AND phone_hash = ?", tenantID, ph).Count(&cnt).Error
	return cnt > 0
}

// handleInboundNotificationOptOut adds a NotificationOptOut when a patient texts STOP or ACHA.
func handleInboundNotificationOptOut(tenantID uint, phone, messageText string) bool {
	clean := strings.ToUpper(strings.TrimSpace(messageText))
	if clean != "STOP" && clean != "ACHA" {
		return false
	}
	if db == nil || tenantID == 0 {
		return false
	}
	ph := hashPhoneForOptOut(phone)
	if ph == "" {
		return false
	}
	opt := NotificationOptOut{
		TenantID:  tenantID,
		PhoneHash: ph,
		CreatedAt: time.Now().UTC(),
	}
	_ = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&opt).Error
	log.Printf("[NOTIFY OPT-OUT] tenant_id=%d masked_phone=%s opted_out=true", tenantID, maskPhoneLast3(phone))
	return true
}

func detectSwahiliLanguage(messageText string) string {
	lower := strings.ToLower(" " + messageText + " ")
	swHints := []string{" habari ", " hujambo ", " miadi ", " daktari ", " tafadhali ", " asante ", " kesho ", " leo ", " saa ", " acha ", " ndio ", " hapana "}
	for _, kw := range swHints {
		if strings.Contains(lower, kw) {
			return "sw"
		}
	}
	return ""
}

func resolvePatientNotificationLanguage(tenantID uint, ap *Appointment, overrideLang string) string {
	if overrideLang == "sw" || overrideLang == "en" {
		return overrideLang
	}
	if db == nil || ap == nil {
		return "en"
	}
	var sess ChatSession
	if ap.ChatwootConversationID != nil && *ap.ChatwootConversationID > 0 {
		if err := db.Where("tenant_id = ? AND chatwoot_conversation_id = ?", tenantID, *ap.ChatwootConversationID).
			Order("updated_at DESC").First(&sess).Error; err == nil && sess.PreferredLanguage == "sw" {
			return "sw"
		}
	}
	if strings.TrimSpace(ap.PatientPhone) != "" {
		if err := db.Where("tenant_id = ? AND patient_phone = ?", tenantID, ap.PatientPhone).
			Order("updated_at DESC").First(&sess).Error; err == nil && sess.PreferredLanguage == "sw" {
			return "sw"
		}
	}
	return "en"
}

func buildPublicBookingBaseURL(tenant Tenant) string {
	base := strings.TrimRight(getEnv("FRONTEND_URL", "https://www.booka.co.ke"), "/")
	return fmt.Sprintf("%s/book/%s", base, url.PathEscape(tenant.Slug))
}

// buildDoctorUnavailableRebookURL builds the rebooking link and appends a signed waiver token if enabled.
func buildDoctorUnavailableRebookURL(tenant Tenant, ap *Appointment, batchID uint, nowUTC time.Time) string {
	base := buildPublicBookingBaseURL(tenant)
	q := url.Values{}
	if ap != nil && ap.DoctorID != nil && *ap.DoctorID > 0 {
		q.Set("doctor", fmt.Sprintf("%d", *ap.DoctorID))
	}
	q.Set("source", "doctor_unavailable")
	if tenant.RebookCreditWaiverDays > 0 && ap != nil && ap.ID > 0 {
		if tok, err := signRebookWaiverToken(tenant, batchID, ap.ID, nowUTC); err == nil && tok != "" {
			q.Set("waiver_token", tok)
		}
	}
	return base + "?" + q.Encode()
}

func resolveClinicFallbackPhone(tenant Tenant) string {
	if p := strings.TrimSpace(tenant.Phone); p != "" {
		return p
	}
	if p := strings.TrimSpace(tenant.EmergencyNumber); p != "" {
		return p
	}
	return "999"
}

// buildTemplateVars constructs positional parameters for eventType.
// It deliberately NEVER reads Appointment.Reason (medical reasons must never enter messages).
func buildTemplateVars(tenant Tenant, ap *Appointment, eventType string, params NotificationParams, nowUTC time.Time) []string {
	if ap == nil {
		return nil
	}
	clinicName := strings.TrimSpace(tenant.Name)
	if clinicName == "" {
		clinicName = tenant.Slug
	}
	clinicPhone := resolveClinicFallbackPhone(tenant)
	rebookBase := buildPublicBookingBaseURL(tenant)

	switch eventType {
	case EventAppointmentConfirmed:
		return []string{ap.PatientName, clinicName, ap.Date, ap.Time, ap.Doctor}
	case EventBookingUnconfirmed:
		return []string{ap.PatientName, clinicName, ap.Date, ap.Time, rebookBase, clinicPhone}
	case EventAppointmentRescheduled:
		return []string{ap.PatientName, clinicName, ap.Date, ap.Time, ap.Doctor, clinicPhone}
	case EventAppointmentCancelledClinic:
		return []string{ap.PatientName, clinicName, ap.Date, ap.Time, rebookBase, clinicPhone}
	case EventDoctorUnavailable:
		var batchID uint
		if params.BatchID != nil {
			batchID = *params.BatchID
		}
		rebookURL := buildDoctorUnavailableRebookURL(tenant, ap, batchID, nowUTC)
		return []string{ap.PatientName, ap.Doctor, ap.Date, ap.Time, clinicName, rebookURL, clinicPhone}
	case EventDoctorChanged:
		return []string{ap.PatientName, ap.Date, ap.Time, clinicName, ap.Doctor, clinicPhone}
	case EventBulkNotice:
		return []string{ap.PatientName, clinicName, ap.Date, ap.Time, strings.TrimSpace(params.NoticeText), clinicPhone}
	default:
		return nil
	}
}

func renderNotificationTemplateBody(body string, vars []string) string {
	out := body
	for i, val := range vars {
		placeholder := fmt.Sprintf("{{%d}}", i+1)
		out = strings.ReplaceAll(out, placeholder, val)
	}
	return out
}

func loadNotificationTemplate(tenantID uint, eventType, lang string) NotificationTemplate {
	var tpl NotificationTemplate
	if db != nil {
		if err := db.Where("tenant_id = ? AND event_type = ? AND language = ?", tenantID, eventType, lang).First(&tpl).Error; err == nil {
			return tpl
		}
		if lang != "en" {
			if err := db.Where("tenant_id = ? AND event_type = ? AND language = ?", tenantID, eventType, "en").First(&tpl).Error; err == nil {
				return tpl
			}
		}
	}
	for _, spec := range defaultNotificationTemplates {
		if spec.EventType == eventType && spec.Language == lang {
			return NotificationTemplate{TenantID: tenantID, EventType: eventType, Language: lang, Body: spec.Body, Enabled: true}
		}
	}
	for _, spec := range defaultNotificationTemplates {
		if spec.EventType == eventType && spec.Language == "en" {
			return NotificationTemplate{TenantID: tenantID, EventType: eventType, Language: "en", Body: spec.Body, Enabled: true}
		}
	}
	return NotificationTemplate{TenantID: tenantID, EventType: eventType, Language: "en", Enabled: true}
}

func isWithinChatwootSessionWindow(tenant Tenant, ap *Appointment, nowUTC time.Time) bool {
	if db == nil || ap == nil || ap.ChatwootConversationID == nil || *ap.ChatwootConversationID <= 0 {
		return false
	}
	if !hasChatwootDeliveryCredentials(tenant) {
		return false
	}
	var sess ChatSession
	if err := db.Where("tenant_id = ? AND chatwoot_conversation_id = ?", tenant.ID, *ap.ChatwootConversationID).
		Order("updated_at DESC").First(&sess).Error; err != nil {
		return false
	}
	lastIn := sess.LastInboundAt
	if lastIn == nil {
		return false
	}
	return nowUTC.Sub(lastIn.UTC()) <= 24*time.Hour
}

func hasChatwootDeliveryCredentials(tenant Tenant) bool {
	baseURL := strings.TrimRight(tenant.ChatwootBaseURL, "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(getEnv("CHATWOOT_BASE_URL", ""), "/")
	}
	apiToken := strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootAPIToken))
	if apiToken == "" {
		apiToken = strings.TrimSpace(os.Getenv("CHATWOOT_API_TOKEN"))
	}
	accountID := tenant.ChatwootAccountID
	return tenant.ChatwootEnabled && baseURL != "" && apiToken != "" && accountID > 0
}

func selectNotificationChannel(tenant Tenant, ap *Appointment, eventType, lang string, nowUTC time.Time) string {
	if isWithinChatwootSessionWindow(tenant, ap, nowUTC) {
		return NotifChannelWhatsAppSession
	}
	if strings.TrimSpace(ap.PatientPhone) != "" && whatsAppTemplateSender != nil && whatsAppTemplateSender.CanSendTemplate(tenant, eventType, lang) {
		return NotifChannelWhatsAppTemplate
	}
	if strings.TrimSpace(ap.PatientPhone) != "" && smsProvider != nil && smsProvider.IsConfigured(tenant) {
		return NotifChannelSMS
	}
	return NotifChannelNone
}

func isNotificationUrgent(ap *Appointment, eventType string, forceUrgent bool, nowUTC time.Time) bool {
	if forceUrgent || eventType == EventDoctorUnavailable || eventType == EventAppointmentReminder3h {
		return true
	}
	if ap == nil || !isValidDate(ap.Date) || !isValidTime(ap.Time) {
		return false
	}
	loc := getAppLocation()
	apptStart, err := time.ParseInLocation("2006-01-02 15:04", ap.Date+" "+ap.Time, loc)
	if err != nil {
		return false
	}
	diff := apptStart.Sub(nowUTC.In(loc))
	return diff > 0 && diff <= 24*time.Hour
}

// computeQuietHoursSchedule returns next_attempt_at (07:00 Africa/Nairobi) when non-urgent during 21:00-07:00 EAT.
func computeQuietHoursSchedule(nowUTC time.Time, urgent bool) *time.Time {
	if urgent {
		tCopy := nowUTC
		return &tCopy
	}
	loc := getAppLocation()
	eat := nowUTC.In(loc)
	hour := eat.Hour()
	if hour >= 21 {
		nextMorning := time.Date(eat.Year(), eat.Month(), eat.Day()+1, 7, 0, 0, 0, loc).UTC()
		return &nextMorning
	}
	if hour < 7 {
		nextMorning := time.Date(eat.Year(), eat.Month(), eat.Day(), 7, 0, 0, 0, loc).UTC()
		return &nextMorning
	}
	tCopy := nowUTC
	return &tCopy
}

func buildNotificationIdempotencyKey(ap *Appointment, eventType string, params NotificationParams) string {
	if strings.TrimSpace(params.IdempotencyKey) != "" {
		return strings.TrimSpace(params.IdempotencyKey)
	}
	ver := ap.Version
	if ver < 1 {
		ver = 1
	}
	key := fmt.Sprintf("appt:%d:v%d:%s", ap.ID, ver, eventType)
	if params.BatchID != nil && *params.BatchID > 0 {
		key = fmt.Sprintf("%s:batch:%d", key, *params.BatchID)
	}
	return key
}

// notifyAppointmentEvent is the single non-blocking entry point to enqueue an appointment notification.
func notifyAppointmentEvent(tenant Tenant, ap *Appointment, eventType string, params NotificationParams) *Notification {
	if db == nil || ap == nil || ap.ID == 0 || tenant.ID == 0 {
		return nil
	}
	nowUTC := notifWorkerNowFunc()
	idemKey := buildNotificationIdempotencyKey(ap, eventType, params)

	var existing Notification
	if err := db.Where("idempotency_key = ?", idemKey).First(&existing).Error; err == nil {
		return &existing
	}

	lang := resolvePatientNotificationLanguage(tenant.ID, ap, params.OverrideLang)
	masked := maskPhoneLast3(ap.PatientPhone)
	urgent := isNotificationUrgent(ap, eventType, params.ForceUrgent, nowUTC)

	var vars []string
	if strings.TrimSpace(params.CustomBody) == "" {
		tpl := loadNotificationTemplate(tenant.ID, eventType, lang)
		if !tpl.Enabled {
			n := Notification{
				TenantID:       tenant.ID,
				AppointmentID:  ap.ID,
				BatchID:        params.BatchID,
				EventType:      eventType,
				Channel:        NotifChannelNone,
				ToMasked:       masked,
				Status:         NotifStatusSkipped,
				Language:       lang,
				Urgent:         urgent,
				IdempotencyKey: idemKey,
			}
			_ = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&n).Error
			return &n
		}
		vars = buildTemplateVars(tenant, ap, eventType, params, nowUTC)
	}
	varsBytes, _ := json.Marshal(vars)

	var status string
	var channel string
	var nextAt *time.Time

	if strings.TrimSpace(ap.PatientPhone) != "" && isPhoneOptedOut(tenant.ID, ap.PatientPhone) {
		channel = NotifChannelNone
		status = NotifStatusOptedOut
	} else {
		channel = selectNotificationChannel(tenant, ap, eventType, lang, nowUTC)
		if channel == NotifChannelNone {
			status = NotifStatusUnreachable
		} else {
			status = NotifStatusQueued
			nextAt = computeQuietHoursSchedule(nowUTC, urgent)
		}
	}

	n := Notification{
		TenantID:         tenant.ID,
		AppointmentID:    ap.ID,
		BatchID:          params.BatchID,
		EventType:        eventType,
		Channel:          channel,
		ToMasked:         masked,
		Status:           status,
		Language:         lang,
		Urgent:           urgent,
		NextAttemptAt:    nextAt,
		RenderedVarsJSON: string(varsBytes),
		CustomBody:       params.CustomBody,
		IdempotencyKey:   idemKey,
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&n).Error; err != nil {
		return nil
	}
	if n.ID == 0 {
		_ = db.Where("idempotency_key = ?", idemKey).First(&n).Error
	}
	log.Printf("[NOTIFY ENQUEUE] tenant_id=%d notif_id=%d appt_id=%d event=%s channel=%s status=%s to=%s",
		tenant.ID, n.ID, ap.ID, eventType, n.Channel, n.Status, n.ToMasked)
	return &n
}

func isTenantNotificationBillingSuspended(tenantID uint) bool {
	return IsTenantDashboardReadOnly(tenantID)
}

func throttleTenantNotification(tenantID uint, nowUTC time.Time) {
	rate := notifRatePerSec
	if raw := strings.TrimSpace(os.Getenv("NOTIFICATION_RATE_PER_SEC")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			rate = v
		}
	}
	if rate <= 0 {
		return
	}
	minInterval := time.Second / time.Duration(rate)

	notifRateMu.Lock()
	last := notifTenantLastAt[tenantID]
	var wait time.Duration
	if !last.IsZero() && nowUTC.Sub(last) < minInterval {
		wait = minInterval - nowUTC.Sub(last)
	}
	notifTenantLastAt[tenantID] = nowUTC.Add(wait)
	notifRateMu.Unlock()

	if wait > 0 && wait <= 250*time.Millisecond {
		time.Sleep(wait)
	}
}

func startNotificationWorker() {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			processNotificationQueue(notifWorkerNowFunc())
			<-ticker.C
		}
	}()
}

// processNotificationQueue dispatches due queued notifications with DB-row claim, per-tenant throttling,
// billing-suspension skipping, exponential backoff (max 3 attempts), and immediate permanent failure handling.
var notifLastIdleJobRunAt time.Time

func processNotificationQueue(nowUTC time.Time) {
	if db == nil {
		return
	}
	started := time.Now().UTC()
	notifWorkerLockMu.Lock()
	defer notifWorkerLockMu.Unlock()

	var due []Notification
	if err := db.Where("status = ? AND (next_attempt_at IS NULL OR next_attempt_at <= ?)", NotifStatusQueued, nowUTC).
		Order("urgent DESC, id ASC").Limit(200).Find(&due).Error; err != nil {
		RecordJobRun("notification_worker", started, time.Now().UTC(), "error", "QUEUE_QUERY_FAILED", 0)
		return
	}
	processed := 0
	defer func() {
		if processed > 0 || len(due) > 0 || notifLastIdleJobRunAt.IsZero() || time.Since(notifLastIdleJobRunAt) >= 5*time.Minute {
			notifLastIdleJobRunAt = time.Now().UTC()
			RecordJobRun("notification_worker", started, notifLastIdleJobRunAt, "ok", "", processed)
		}
	}()

	for _, item := range due {
		// Check billing suspension: mark queued items skipped_billing and never retry them.
		if isTenantNotificationBillingSuspended(item.TenantID) {
			_ = db.Model(&Notification{}).Where("id = ? AND status = ?", item.ID, NotifStatusQueued).Updates(map[string]interface{}{
				"status":          NotifStatusSkippedBilling,
				"next_attempt_at": nil,
				"error_code":      "BILLING_SUSPENDED",
			}).Error
			continue
		}

		// Atomic DB claim so multiple worker instances never double-send the same row.
		claim := db.Model(&Notification{}).
			Where("id = ? AND status = ?", item.ID, NotifStatusQueued).
			Updates(map[string]interface{}{
				"status":   NotifStatusSending,
				"attempts": gorm.Expr("attempts + 1"),
			})
		if claim.Error != nil || claim.RowsAffected != 1 {
			continue
		}

		var claimed Notification
		if err := db.First(&claimed, item.ID).Error; err != nil {
			continue
		}

		var tenant Tenant
		if err := db.First(&tenant, claimed.TenantID).Error; err != nil {
			_ = db.Model(&Notification{}).Where("id = ?", claimed.ID).Updates(map[string]interface{}{
				"status":     NotifStatusFailed,
				"error_code": "TENANT_NOT_FOUND",
			}).Error
			continue
		}
		var ap Appointment
		if err := db.First(&ap, claimed.AppointmentID).Error; err != nil {
			_ = db.Model(&Notification{}).Where("id = ?", claimed.ID).Updates(map[string]interface{}{
				"status":     NotifStatusFailed,
				"error_code": "APPOINTMENT_NOT_FOUND",
			}).Error
			continue
		}

		if strings.TrimSpace(ap.PatientPhone) != "" && isPhoneOptedOut(tenant.ID, ap.PatientPhone) {
			_ = db.Model(&Notification{}).Where("id = ?", claimed.ID).Updates(map[string]interface{}{
				"status":          NotifStatusOptedOut,
				"next_attempt_at": nil,
			}).Error
			continue
		}

		throttleTenantNotification(tenant.ID, nowUTC)

		providerRef, sendErr := dispatchSingleNotification(tenant, &ap, &claimed)
		if sendErr == nil {
			sentAt := nowUTC
			_ = db.Model(&Notification{}).Where("id = ?", claimed.ID).Updates(map[string]interface{}{
				"status":          NotifStatusSent,
				"provider_ref":    providerRef,
				"error_code":      "",
				"next_attempt_at": nil,
				"sent_at":         &sentAt,
			}).Error
			log.Printf("[NOTIFY SENT] tenant_id=%d notif_id=%d appt_id=%d channel=%s to=%s",
				tenant.ID, claimed.ID, ap.ID, claimed.Channel, claimed.ToMasked)
			tid := tenant.ID
			dStr := nairobiDateStr(sentAt)
			IncrementMetricDaily(dStr, &tid, "notifications_sent", nil, 1)
			IncrementMetricDaily(dStr, nil, "notifications_sent", nil, 1)
			if strings.Contains(claimed.EventType, "reminder") {
				IncrementMetricDaily(dStr, &tid, "funnel_reminder_sent", nil, 1)
				IncrementMetricDaily(dStr, nil, "funnel_reminder_sent", nil, 1)
			}
			processed++
			continue
		}

		if errCode, permanent := isPermanentNotificationError(sendErr); permanent || claimed.Attempts >= 3 {
			if errCode == "" {
				errCode = "MAX_RETRIES_EXCEEDED"
			}
			_ = db.Model(&Notification{}).Where("id = ?", claimed.ID).Updates(map[string]interface{}{
				"status":          NotifStatusFailed,
				"error_code":      errCode,
				"next_attempt_at": nil,
			}).Error
			log.Printf("[NOTIFY FAILED] tenant_id=%d notif_id=%d appt_id=%d code=%s attempts=%d",
				tenant.ID, claimed.ID, ap.ID, errCode, claimed.Attempts)
			tid := tenant.ID
			dStr := nairobiDateStr(nowUTC)
			IncrementMetricDaily(dStr, &tid, "notifications_failed", nil, 1)
			IncrementMetricDaily(dStr, nil, "notifications_failed", nil, 1)
			processed++
			continue
		}

		backoff := time.Minute * time.Duration(1<<(claimed.Attempts-1)) // 1m, 2m
		retryAt := nowUTC.Add(backoff)
		_ = db.Model(&Notification{}).Where("id = ?", claimed.ID).Updates(map[string]interface{}{
			"status":          NotifStatusQueued,
			"error_code":      "TRANSIENT_ERROR",
			"next_attempt_at": &retryAt,
		}).Error
	}
}

func dispatchSingleNotification(tenant Tenant, ap *Appointment, n *Notification) (string, error) {
	bodyText := strings.TrimSpace(n.CustomBody)
	var vars []string
	if strings.TrimSpace(n.RenderedVarsJSON) != "" {
		_ = json.Unmarshal([]byte(n.RenderedVarsJSON), &vars)
	}
	var tpl NotificationTemplate
	if bodyText == "" {
		tpl = loadNotificationTemplate(tenant.ID, n.EventType, n.Language)
		bodyText = renderNotificationTemplateBody(tpl.Body, vars)
	}

	switch n.Channel {
	case NotifChannelWhatsAppSession:
		if err := SendAppointmentNotificationWhatsApp(tenant, ap, bodyText); err != nil {
			if strings.Contains(err.Error(), "missing chatwoot credentials") {
				return "", &permanentNotificationError{code: "MISSING_CHATWOOT_CREDENTIALS", msg: err.Error()}
			}
			if strings.Contains(err.Error(), "chatwoot API error 400") || strings.Contains(err.Error(), "chatwoot API error 401") || strings.Contains(err.Error(), "chatwoot API error 404") {
				return "", &permanentNotificationError{code: "CHATWOOT_PERMANENT_ERROR", msg: err.Error()}
			}
			return "", err
		}
		return fmt.Sprintf("cw:%d", ap.ID), nil

	case NotifChannelWhatsAppTemplate:
		if whatsAppTemplateSender == nil {
			return "", &permanentNotificationError{code: "WA_TEMPLATE_NOT_CONFIGURED", msg: "template sender unavailable"}
		}
		return whatsAppTemplateSender.SendTemplate(tenant, ap, tpl, vars)

	case NotifChannelSMS:
		if smsProvider == nil {
			return "", &permanentNotificationError{code: "SMS_NOT_CONFIGURED", msg: "SMS provider unavailable"}
		}
		return smsProvider.SendSMS(tenant, ap.PatientPhone, bodyText)

	default:
		return "", &permanentNotificationError{code: "UNREACHABLE_CHANNEL", msg: "no reachable channel"}
	}
}

// validateTemplateBodyPlaceholders enforces exact variable count and safe positional syntax.
func validateTemplateBodyPlaceholders(eventType, body string) error {
	clean := strings.TrimSpace(body)
	if clean == "" {
		return errors.New("template body cannot be empty")
	}
	expected := expectedTemplateParamCount(eventType)
	if expected <= 0 {
		return errors.New("unknown template event_type")
	}
	matches := templateVarPattern.FindAllStringSubmatch(clean, -1)
	seen := make(map[int]bool)
	for _, m := range matches {
		idx, err := strconv.Atoi(m[1])
		if err != nil || idx < 1 || idx > expected {
			return fmt.Errorf("template variable {{%s}} out of valid range {{1}}..{{%d}}", m[1], expected)
		}
		seen[idx] = true
	}
	if len(seen) != expected {
		missing := make([]string, 0)
		for i := 1; i <= expected; i++ {
			if !seen[i] {
				missing = append(missing, fmt.Sprintf("{{%d}}", i))
			}
		}
		return fmt.Errorf("template body must include all required placeholders: missing %s", strings.Join(missing, ", "))
	}
	return nil
}

// --- HTTP Handlers for Part 2 ---

type notificationListItem struct {
	Notification
	PatientName  string `json:"patient_name,omitempty"`
	ContactPhone string `json:"contact_phone,omitempty"`
	OptedOut     bool   `json:"opted_out"`
}

func listNotificationsHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	q := db.Where("tenant_id = ?", tenantID)

	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if ev := strings.TrimSpace(c.Query("event_type")); ev != "" {
		q = q.Where("event_type = ?", ev)
	}
	if apptID := c.QueryInt("appointment_id", 0); apptID > 0 {
		q = q.Where("appointment_id = ?", apptID)
	}
	if strings.EqualFold(strings.TrimSpace(c.Query("unreachable")), "true") {
		q = q.Where("status = ?", NotifStatusUnreachable)
	}

	limit := c.QueryInt("limit", 100)
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	offset := c.QueryInt("offset", 0)
	if offset < 0 {
		offset = 0
	}

	var items []Notification
	if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load notifications")
	}

	apptIDs := make([]uint, 0, len(items))
	for _, it := range items {
		apptIDs = append(apptIDs, it.AppointmentID)
	}
	apMap := make(map[uint]Appointment)
	if len(apptIDs) > 0 {
		var appts []Appointment
		_ = db.Where("tenant_id = ? AND id IN ?", tenantID, apptIDs).Find(&appts).Error
		for _, ap := range appts {
			apMap[ap.ID] = ap
		}
	}

	out := make([]notificationListItem, 0, len(items))
	for _, it := range items {
		row := notificationListItem{
			Notification: it,
			OptedOut:     it.Status == NotifStatusOptedOut,
		}
		if ap, ok := apMap[it.AppointmentID]; ok {
			row.PatientName = ap.PatientName
			if it.Status == NotifStatusUnreachable {
				row.ContactPhone = ap.PatientPhone
			}
			if !row.OptedOut && strings.TrimSpace(ap.PatientPhone) != "" {
				row.OptedOut = isPhoneOptedOut(tenantID, ap.PatientPhone)
			}
		}
		out = append(out, row)
	}
	return c.JSON(out)
}

func listAppointmentNotificationsHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	id := c.Params("id")

	var ap Appointment
	if err := db.Where("id = ? AND tenant_id = ?", id, tenantID).First(&ap).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "appointment not found")
	}
	if !canAccessScopedAppointment(c, tenantID, &ap) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction")
	}

	var items []Notification
	if err := db.Where("tenant_id = ? AND appointment_id = ?", tenantID, ap.ID).Order("id DESC").Find(&items).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load notifications")
	}
	return c.JSON(fiber.Map{
		"notifications": items,
		"opted_out":     isPhoneOptedOut(tenantID, ap.PatientPhone),
	})
}

func listNotificationTemplatesHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	_ = seedDefaultNotificationTemplatesTx(db, tenantID)

	var tpls []NotificationTemplate
	if err := db.Where("tenant_id = ?", tenantID).Find(&tpls).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load templates")
	}
	sort.Slice(tpls, func(i, j int) bool {
		if tpls[i].EventType == tpls[j].EventType {
			return tpls[i].Language < tpls[j].Language
		}
		return tpls[i].EventType < tpls[j].EventType
	})
	return c.JSON(tpls)
}

func updateNotificationTemplateHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	tplID := c.Params("id")

	var tpl NotificationTemplate
	if err := db.Where("id = ? AND tenant_id = ?", tplID, tenantID).First(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "template not found")
	}

	var req struct {
		Body              *string `json:"body"`
		Enabled           *bool   `json:"enabled"`
		NeedsNativeReview *bool   `json:"needs_native_review"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid body")
	}
	if req.Body != nil {
		cleanBody := stripControlChars(*req.Body)
		if err := validateTemplateBodyPlaceholders(tpl.EventType, cleanBody); err != nil {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, err.Error())
		}
		if cleanBody != tpl.Body {
			tpl.Body = cleanBody
			if tpl.Language == "sw" {
				tpl.NeedsNativeReview = true
			}
			// Editing an approved or previously submitted template creates a new version v<n+1>.
			if normalizeMetaStatus(tpl.WhatsAppStatus) == "APPROVED" || tpl.WhatsAppTemplateID != "" {
				if tpl.TemplateVersion < 1 {
					tpl.TemplateVersion = 1
				}
				tpl.TemplateVersion++
				tpl.WhatsAppTemplateName = nextTemplateVersionName(&tpl)
				tpl.WhatsAppTemplateID = ""
				tpl.WhatsAppStatus = TemplateWAStatusDraft
				tpl.WhatsAppCategory = "UTILITY"
				tpl.CategoryMismatch = false
				tpl.CategoryAccepted = false
				tpl.RejectionReason = ""
			}
		}
	}
	if req.Enabled != nil {
		tpl.Enabled = *req.Enabled
	}
	reviewedNow := false
	if req.NeedsNativeReview != nil {
		if tpl.NeedsNativeReview && !*req.NeedsNativeReview {
			now := time.Now().UTC()
			uid := userID
			tpl.ReviewedByUserID = &uid
			tpl.ReviewedAt = &now
			reviewedNow = true
		}
		tpl.NeedsNativeReview = *req.NeedsNativeReview
	}
	tpl.UpdatedAt = time.Now().UTC()
	if err := db.Save(&tpl).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save template")
	}
	if reviewedNow {
		recordAuditLog(userID, role, tenantID, "review_swahili_template", "notification_template", tpl.ID, c.IP())
	} else {
		recordAuditLog(userID, role, tenantID, "update", "notification_template", tpl.ID, c.IP())
	}
	return c.JSON(tpl)
}
