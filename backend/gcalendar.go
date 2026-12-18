package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

var (
	gcalendarHTTPClient      = &http.Client{Timeout: 10 * time.Second}
	googleOAuthTokenEndpoint = "https://oauth2.googleapis.com/token"
	googleUserInfoEndpoint   = "https://www.googleapis.com/oauth2/v2/userinfo"
	googleCalendarAPIBase    = "https://www.googleapis.com/calendar/v3"
)

// GoogleOAuthTokenResponse represents token response from Google OAuth endpoint
type GoogleOAuthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

// GoogleCalendarExtendedProperties carries private Booka identifiers so synced events are never misclassified as conflicts.
type GoogleCalendarExtendedProperties struct {
	Private map[string]string `json:"private,omitempty"`
}

// GoogleCalendarEvent represents a Google Calendar event payload
type GoogleCalendarEvent struct {
	ID                 string                            `json:"id,omitempty"`
	Summary            string                            `json:"summary"`
	Description        string                            `json:"description,omitempty"`
	Start              GoogleCalendarEventTime           `json:"start"`
	End                GoogleCalendarEventTime           `json:"end"`
	Attendees          []GoogleCalendarAttendee          `json:"attendees,omitempty"`
	ExtendedProperties *GoogleCalendarExtendedProperties `json:"extendedProperties,omitempty"`
}

type GoogleCalendarEventTime struct {
	DateTime string `json:"dateTime"` // RFC3339 format, e.g. "2026-11-25T10:00:00+03:00"
	TimeZone string `json:"timeZone,omitempty"`
}

type GoogleCalendarAttendee struct {
	Email       string `json:"email"`
	DisplayName string `json:"displayName,omitempty"`
}

type GoogleFreeBusyRequest struct {
	TimeMin string                      `json:"timeMin"`
	TimeMax string                      `json:"timeMax"`
	Items   []GoogleFreeBusyRequestItem `json:"items"`
}

type GoogleFreeBusyRequestItem struct {
	ID string `json:"id"`
}

type GoogleFreeBusyResponse struct {
	Calendars map[string]struct {
		Busy []struct {
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"busy"`
	} `json:"calendars"`
}

type calendarSyncTarget struct {
	TenantID     uint
	DoctorID     *uint
	UserID       *uint
	Kind         string // "clinic" | "doctor"
	CalendarID   string
	ClientID     string
	ClientSecret string
	RefreshToken string
}

type calendarOAuthState struct {
	TenantID   uint   `json:"tid"`
	TenantSlug string `json:"tslug"`
	UserID     uint   `json:"uid"`
	DoctorID   uint   `json:"did,omitempty"`
	Mode       string `json:"mode"` // "individual" | "clinic" | "doctor"
	ReturnURL  string `json:"ret,omitempty"`
	BackendCB  string `json:"cb"`
	Exp        int64  `json:"exp"`
}

func resolveGoogleOAuthAppCreds(tenant Tenant) (string, string) {
	cid := strings.TrimSpace(tenant.GoogleClientID)
	if cid == "" {
		cid = strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	}
	csec := strings.TrimSpace(decryptSecretOrPlaintext(tenant.GoogleClientSecret))
	if csec == "" {
		csec = strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))
	}
	return cid, csec
}

func getGoogleAccessTokenForTarget(tgt calendarSyncTarget) (string, error) {
	tok, err := getGoogleAccessToken(tgt.ClientID, tgt.ClientSecret, tgt.RefreshToken)
	if err != nil && tgt.TenantID > 0 {
		RecordGoogleTokenFailure(tgt.TenantID, tgt.DoctorID, tgt.UserID, err.Error())
	}
	return tok, err
}

// getGoogleAccessToken exchanges a refresh token for a fresh short-lived access token
func getGoogleAccessToken(clientID, clientSecret, refreshToken string) (string, error) {
	if refreshToken == "" {
		refreshToken = os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN")
	}
	if clientID == "" {
		clientID = os.Getenv("GOOGLE_CLIENT_ID")
	}
	if clientSecret == "" {
		clientSecret = os.Getenv("GOOGLE_CLIENT_SECRET")
	}

	if refreshToken == "" {
		return "", fmt.Errorf("google calendar refresh token not configured")
	}

	data := url.Values{}
	data.Set("client_id", clientID)
	data.Set("client_secret", clientSecret)
	data.Set("refresh_token", refreshToken)
	data.Set("grant_type", "refresh_token")

	req, err := http.NewRequest("POST", googleOAuthTokenEndpoint, strings.NewReader(data.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to contact Google OAuth: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("google oauth token error %d: %s", resp.StatusCode, string(body))
	}

	var tokResp GoogleOAuthTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokResp); err != nil {
		return "", err
	}

	return tokResp.AccessToken, nil
}

// resolveUserAppointmentScope checks whether the current user is restricted to viewing/editing only their own doctor schedule
func resolveUserAppointmentScope(c *fiber.Ctx, tenantID uint) (restricted bool, doctorID uint, matchNames []string) {
	role, _ := c.Locals("role").(string)
	if role == RoleTenantAdmin || role == RolePlatformAdmin || role == "" {
		return false, 0, nil
	}
	uid, _ := c.Locals("user_id").(uint)
	if uid == 0 {
		return false, 0, nil
	}
	var u User
	if err := db.Where("id = ? AND tenant_id = ?", uid, tenantID).First(&u).Error; err != nil {
		return false, 0, nil
	}
	if strings.ToLower(strings.TrimSpace(u.CalendarScope)) != "own" {
		return false, 0, nil
	}

	seen := map[string]bool{}
	addName := func(raw string) {
		n := strings.ToLower(strings.TrimSpace(raw))
		if n != "" && !seen[n] {
			seen[n] = true
			matchNames = append(matchNames, n)
		}
	}

	var docID uint
	if u.DoctorID != nil && *u.DoctorID > 0 {
		docID = *u.DoctorID
		var doc Doctor
		if err := db.Where("id = ? AND tenant_id = ?", docID, tenantID).First(&doc).Error; err == nil {
			addName(doc.Name)
		}
	}
	addName(u.FullName)
	return true, docID, matchNames
}

func canAccessScopedAppointment(c *fiber.Ctx, tenantID uint, ap *Appointment) bool {
	if ap == nil {
		return false
	}
	restricted, docID, matchNames := resolveUserAppointmentScope(c, tenantID)
	if !restricted {
		return true
	}
	if docID > 0 && ap.DoctorID != nil && *ap.DoctorID == docID {
		return true
	}
	apDoc := strings.ToLower(strings.TrimSpace(ap.Doctor))
	for _, nm := range matchNames {
		if nm == apDoc {
			return true
		}
	}
	return false
}

func findDoctorCalendarCredentials(tenant Tenant, app *Appointment, doctorName string) (calID string, refreshToken string, found bool) {
	var doc Doctor
	var docLoaded bool
	if app != nil && app.DoctorID != nil && *app.DoctorID > 0 {
		if err := db.Where("id = ? AND tenant_id = ?", *app.DoctorID, tenant.ID).First(&doc).Error; err == nil {
			docLoaded = true
		}
	}
	if !docLoaded && strings.TrimSpace(doctorName) != "" {
		if err := db.Where("tenant_id = ? AND LOWER(TRIM(name)) = LOWER(TRIM(?))", tenant.ID, doctorName).First(&doc).Error; err == nil {
			docLoaded = true
		}
	}
	if !docLoaded {
		return "", "", false
	}

	calID = strings.TrimSpace(doc.GoogleCalendarID)
	refreshToken = strings.TrimSpace(decryptSecretOrPlaintext(doc.GoogleCalendarToken))

	// Also check if a user linked to this doctor holds an individual Google Calendar SSO token
	if refreshToken == "" {
		var linkedUser User
		if err := db.Where("tenant_id = ? AND doctor_id = ? AND can_sync_own_calendar = ? AND google_calendar_token <> ''",
			tenant.ID, doc.ID, true).First(&linkedUser).Error; err == nil {
			refreshToken = strings.TrimSpace(decryptSecretOrPlaintext(linkedUser.GoogleCalendarToken))
			if calID == "" {
				calID = strings.TrimSpace(linkedUser.GoogleCalendarID)
			}
		}
	}

	if refreshToken != "" {
		if calID == "" {
			calID = "primary"
		}
		return calID, refreshToken, true
	}

	// Legacy shared Google Workspace flow: doctor has explicit Calendar ID using clinic OAuth token
	if calID != "" && tenant.GoogleCalendarEnabled {
		clinicTok := strings.TrimSpace(decryptSecretOrPlaintext(tenant.GoogleCalendarToken))
		if clinicTok == "" {
			clinicTok = strings.TrimSpace(os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN"))
		}
		if clinicTok != "" {
			return calID, clinicTok, true
		}
	}

	return "", "", false
}

func resolveCalendarSyncTargets(tenant Tenant, app *Appointment) []calendarSyncTarget {
	cid, csec := resolveGoogleOAuthAppCreds(tenant)
	var targets []calendarSyncTarget

	docName := ""
	if app != nil {
		docName = app.Doctor
	}

	// 1. Individual Doctor Calendar target (if connected via individual SSO or doctor CalendarID)
	if docCalID, docTok, ok := findDoctorCalendarCredentials(tenant, app, docName); ok {
		var docIDPtr *uint
		if app != nil && app.DoctorID != nil && *app.DoctorID > 0 {
			cp := *app.DoctorID
			docIDPtr = &cp
		}
		targets = append(targets, calendarSyncTarget{
			TenantID:     tenant.ID,
			DoctorID:     docIDPtr,
			Kind:         "doctor",
			CalendarID:   docCalID,
			ClientID:     cid,
			ClientSecret: csec,
			RefreshToken: docTok,
		})
	}

	// 2. Clinic Master Calendar target (when clinic-wide Google Calendar sync is enabled)
	if tenant.GoogleCalendarEnabled {
		clinicCalID := strings.TrimSpace(tenant.GoogleCalendarID)
		if clinicCalID == "" {
			clinicCalID = getEnv("GOOGLE_CALENDAR_ID", "primary")
		}
		clinicTok := strings.TrimSpace(decryptSecretOrPlaintext(tenant.GoogleCalendarToken))
		if clinicTok == "" {
			clinicTok = strings.TrimSpace(os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN"))
		}
		if clinicTok != "" {
			isDuplicate := false
			for _, existing := range targets {
				if existing.CalendarID == clinicCalID && existing.RefreshToken == clinicTok {
					isDuplicate = true
					break
				}
			}
			if !isDuplicate {
				targets = append(targets, calendarSyncTarget{
					TenantID:     tenant.ID,
					Kind:         "clinic",
					CalendarID:   clinicCalID,
					ClientID:     cid,
					ClientSecret: csec,
					RefreshToken: clinicTok,
				})
			}
		}
	}

	return targets
}

func shouldSyncGoogleCalendar(tenant Tenant, app *Appointment) bool {
	if tenant.GoogleCalendarEnabled {
		return true
	}
	if app == nil {
		return false
	}
	_, _, ok := findDoctorCalendarCredentials(tenant, app, app.Doctor)
	return ok
}

// resolveCalendarID returns the primary target calendar ID for an appointment
func resolveCalendarID(tenant Tenant, app *Appointment) string {
	if app != nil && app.DoctorID != nil && *app.DoctorID > 0 {
		var doc Doctor
		if err := db.First(&doc, *app.DoctorID).Error; err == nil && doc.GoogleCalendarID != "" {
			return doc.GoogleCalendarID
		}
	}
	if tenant.GoogleCalendarID != "" {
		return tenant.GoogleCalendarID
	}
	if envCal := os.Getenv("GOOGLE_CALENDAR_ID"); envCal != "" {
		return envCal
	}
	return "primary"
}

func postGoogleCalendarEvent(target calendarSyncTarget, event GoogleCalendarEvent) (string, error) {
	accessToken, err := getGoogleAccessTokenForTarget(target)
	if err != nil {
		return "", err
	}

	apiURL := fmt.Sprintf("%s/calendars/%s/events", strings.TrimRight(googleCalendarAPIBase, "/"), url.PathEscape(target.CalendarID))
	payloadBytes, _ := json.Marshal(event)

	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("google calendar error %d: %s", resp.StatusCode, string(body))
	}

	var createdEvent GoogleCalendarEvent
	if err := json.NewDecoder(resp.Body).Decode(&createdEvent); err == nil {
		return createdEvent.ID, nil
	}
	return "", nil
}

const (
	GcalEventDetailMinimal  = "minimal"
	GcalEventDetailInitials = "initials"
	GcalEventDetailFull     = "full"
)

func resolveTenantGcalEventDetail(tenant Tenant) string {
	switch strings.ToLower(strings.TrimSpace(tenant.GcalEventDetail)) {
	case GcalEventDetailInitials:
		return GcalEventDetailInitials
	case GcalEventDetailFull:
		return GcalEventDetailFull
	default:
		return GcalEventDetailMinimal
	}
}

func formatPatientInitials(fullName string) string {
	parts := strings.Fields(strings.TrimSpace(fullName))
	if len(parts) == 0 {
		return "P."
	}
	var out []string
	for _, p := range parts {
		for _, r := range p {
			out = append(out, strings.ToUpper(string(r))+".")
			break
		}
	}
	return strings.Join(out, "")
}

func buildAppointmentDashboardURL(tenant Tenant, apptID uint) string {
	base := strings.TrimRight(getEnv("FRONTEND_URL", "https://www.booka.co.ke"), "/")
	slug := strings.TrimSpace(tenant.Slug)
	if slug == "" {
		slug = "default"
	}
	return fmt.Sprintf("%s/t/%s/admin/dashboard?appointment=%d", base, url.PathEscape(slug), apptID)
}

func buildGoogleCalendarEventPayload(tenant Tenant, app *Appointment) (GoogleCalendarEvent, error) {
	loc := nowInAppLocation().Location()
	slotDuration := 30 * time.Minute
	if app.DoctorID != nil && *app.DoctorID > 0 {
		var doc Doctor
		if err := db.First(&doc, *app.DoctorID).Error; err == nil && doc.SlotMinutes > 0 {
			slotDuration = time.Duration(doc.SlotMinutes) * time.Minute
		}
	}

	startStr := fmt.Sprintf("%sT%s:00", app.Date, app.Time)
	startTime, err := time.ParseInLocation("2006-01-02T15:04:05", startStr, loc)
	if err != nil {
		return GoogleCalendarEvent{}, err
	}
	endTime := startTime.Add(slotDuration)

	detail := resolveTenantGcalEventDetail(tenant)
	dashURL := buildAppointmentDashboardURL(tenant, app.ID)

	var summary, description string
	var attendees []GoogleCalendarAttendee

	switch detail {
	case GcalEventDetailInitials:
		summary = fmt.Sprintf("Appt #%d - %s (%s)", app.ID, formatPatientInitials(app.PatientName), app.Doctor)
		description = fmt.Sprintf("Doctor: %s\nDashboard: %s", app.Doctor, dashURL)
	case GcalEventDetailFull:
		summary = fmt.Sprintf("Medical Appointment: %s with %s", app.PatientName, app.Doctor)
		description = fmt.Sprintf("Booka Healthcare Booking #%d\nClinic: %s\nDoctor: %s\nPatient: %s\nReason: %s\nPhone: %s",
			app.ID, tenant.Name, app.Doctor, app.PatientName, app.Reason, app.PatientPhone)
		if app.PatientEmail != "" {
			attendees = append(attendees, GoogleCalendarAttendee{
				Email:       app.PatientEmail,
				DisplayName: app.PatientName,
			})
		}
	default: // minimal
		summary = fmt.Sprintf("Appointment #%d", app.ID)
		description = fmt.Sprintf("View appointment in Booka: %s", dashURL)
	}

	return GoogleCalendarEvent{
		Summary:     summary,
		Description: description,
		Start: GoogleCalendarEventTime{
			DateTime: startTime.Format(time.RFC3339),
			TimeZone: loc.String(),
		},
		End: GoogleCalendarEventTime{
			DateTime: endTime.Format(time.RFC3339),
			TimeZone: loc.String(),
		},
		Attendees: attendees,
		ExtendedProperties: &GoogleCalendarExtendedProperties{
			Private: map[string]string{
				"booka_appointment_id": strconv.FormatUint(uint64(app.ID), 10),
			},
		},
	}, nil
}

func patchGoogleCalendarEvent(target calendarSyncTarget, eventID string, event GoogleCalendarEvent) (int, error) {
	accessToken, err := getGoogleAccessTokenForTarget(target)
	if err != nil {
		return 0, err
	}
	apiURL := fmt.Sprintf("%s/calendars/%s/events/%s",
		strings.TrimRight(googleCalendarAPIBase, "/"), url.PathEscape(target.CalendarID), url.PathEscape(eventID))
	payloadBytes, _ := json.Marshal(event)

	req, err := http.NewRequest("PATCH", apiURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("google calendar patch error %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// syncAppointmentToGoogleCalendar creates or patches events in both the doctor's Google Calendar and the clinic calendar when configured
func syncAppointmentToGoogleCalendar(tenant Tenant, app *Appointment) error {
	if app == nil {
		return nil
	}
	event, err := buildGoogleCalendarEventPayload(tenant, app)
	if err != nil {
		log.Printf("[GCAL] Failed to parse appointment #%d time: %v", app.ID, err)
		return err
	}

	targets := resolveCalendarSyncTargets(tenant, app)
	if len(targets) == 0 {
		log.Printf("[GCAL NOTICE] No active Google Calendar tokens configured for appointment #%d", app.ID)
		return nil
	}

	updates := map[string]interface{}{}
	var lastErr error
	for _, tgt := range targets {
		existingID := ""
		if tgt.Kind == "clinic" {
			existingID = strings.TrimSpace(app.ClinicGoogleEventID)
			if existingID == "" && strings.TrimSpace(app.DoctorGoogleEventID) == "" {
				existingID = strings.TrimSpace(app.GoogleEventID)
			}
		} else {
			existingID = strings.TrimSpace(app.DoctorGoogleEventID)
		}

		if existingID != "" {
			statusCode, patchErr := patchGoogleCalendarEvent(tgt, existingID, event)
			if patchErr == nil {
				log.Printf("[GCAL] Patched %s calendar '%s' event '%s' for appointment #%d", tgt.Kind, tgt.CalendarID, existingID, app.ID)
				continue
			}
			// Only recreate if the upstream Google event was deleted/missing; otherwise log and keep existing ID.
			if statusCode != http.StatusNotFound && statusCode != http.StatusGone {
				log.Printf("[GCAL ERROR] Failed patching %s calendar '%s' for appt #%d: %v", tgt.Kind, tgt.CalendarID, app.ID, patchErr)
				lastErr = patchErr
				continue
			}
		}

		evID, postErr := postGoogleCalendarEvent(tgt, event)
		if postErr != nil {
			log.Printf("[GCAL ERROR] Failed syncing %s calendar '%s' for appt #%d: %v", tgt.Kind, tgt.CalendarID, app.ID, postErr)
			lastErr = postErr
			continue
		}
		if evID != "" {
			if tgt.Kind == "clinic" {
				app.ClinicGoogleEventID = evID
				updates["clinic_google_event_id"] = evID
			} else {
				app.DoctorGoogleEventID = evID
				updates["doctor_google_event_id"] = evID
			}
			if app.GoogleEventID == "" || tgt.Kind == "clinic" {
				app.GoogleEventID = evID
				updates["google_event_id"] = evID
			}
			log.Printf("[GCAL] Synced appointment #%d to %s calendar '%s', event '%s'", app.ID, tgt.Kind, tgt.CalendarID, evID)
		}
	}

	if len(updates) > 0 && app.ID > 0 {
		db.Model(app).Updates(updates)
	}
	return lastErr
}

// syncUpdatedAppointmentToGoogleCalendar handles reschedule and doctor changes without leaving duplicate events.
func syncUpdatedAppointmentToGoogleCalendar(tenant Tenant, prevApp, nextApp *Appointment) error {
	if nextApp == nil {
		return nil
	}
	if prevApp != nil && strings.TrimSpace(prevApp.DoctorGoogleEventID) != "" {
		prevDocID := uint(0)
		if prevApp.DoctorID != nil {
			prevDocID = *prevApp.DoctorID
		}
		nextDocID := uint(0)
		if nextApp.DoctorID != nil {
			nextDocID = *nextApp.DoctorID
		}
		docChanged := prevDocID != nextDocID || !strings.EqualFold(strings.TrimSpace(prevApp.Doctor), strings.TrimSpace(nextApp.Doctor))
		if docChanged {
			oldCalID, oldTok, ok := findDoctorCalendarCredentials(tenant, prevApp, prevApp.Doctor)
			newCalID, _, _ := findDoctorCalendarCredentials(tenant, nextApp, nextApp.Doctor)
			if ok && (oldCalID != newCalID || newCalID == "") {
				cid, csec := resolveGoogleOAuthAppCreds(tenant)
				_ = deleteGoogleCalendarEventWithToken(cid, csec, oldTok, prevApp.DoctorGoogleEventID, oldCalID)
				nextApp.DoctorGoogleEventID = ""
				if nextApp.ID > 0 {
					_ = db.Model(nextApp).Update("doctor_google_event_id", "").Error
				}
			}
		}
	}
	return syncAppointmentToGoogleCalendar(tenant, nextApp)
}

// deleteGoogleCalendarEvent removes a single appointment event from Google Calendar
func deleteGoogleCalendarEvent(tenant Tenant, googleEventID string, calID string) error {
	if googleEventID == "" {
		return nil
	}
	if calID == "" {
		calID = tenant.GoogleCalendarID
	}
	if calID == "" {
		calID = "primary"
	}

	cid, csec := resolveGoogleOAuthAppCreds(tenant)
	return deleteGoogleCalendarEventWithToken(cid, csec, decryptSecretOrPlaintext(tenant.GoogleCalendarToken), googleEventID, calID)
}

func deleteGoogleCalendarEventWithToken(clientID, clientSecret, refreshToken, googleEventID, calID string) error {
	if googleEventID == "" {
		return nil
	}
	if calID == "" {
		calID = "primary"
	}

	accessToken, err := getGoogleAccessToken(clientID, clientSecret, refreshToken)
	if err != nil {
		log.Printf("[GCAL ERROR] Failed getting access token to delete event '%s': %v", googleEventID, err)
		return err
	}

	apiURL := fmt.Sprintf("%s/calendars/%s/events/%s",
		strings.TrimRight(googleCalendarAPIBase, "/"), url.PathEscape(calID), url.PathEscape(googleEventID))

	req, err := http.NewRequest("DELETE", apiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	log.Printf("[GCAL] Deleted Google Calendar event '%s' from calendar '%s'", googleEventID, calID)
	return nil
}

// deleteAppointmentGoogleCalendarEvents removes synced events from both the individual doctor calendar and clinic calendar
func deleteAppointmentGoogleCalendarEvents(tenant Tenant, app *Appointment) error {
	if app == nil {
		return nil
	}
	cid, csec := resolveGoogleOAuthAppCreds(tenant)

	clinicEv := strings.TrimSpace(app.ClinicGoogleEventID)
	if clinicEv == "" && app.DoctorGoogleEventID == "" {
		clinicEv = strings.TrimSpace(app.GoogleEventID)
	}
	if clinicEv != "" && (decryptSecretOrPlaintext(tenant.GoogleCalendarToken) != "" || os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN") != "") {
		clinicCal := strings.TrimSpace(tenant.GoogleCalendarID)
		if clinicCal == "" {
			clinicCal = "primary"
		}
		_ = deleteGoogleCalendarEventWithToken(cid, csec, decryptSecretOrPlaintext(tenant.GoogleCalendarToken), clinicEv, clinicCal)
	}

	docEv := strings.TrimSpace(app.DoctorGoogleEventID)
	if docEv != "" {
		if docCalID, docTok, ok := findDoctorCalendarCredentials(tenant, app, app.Doctor); ok {
			_ = deleteGoogleCalendarEventWithToken(cid, csec, docTok, docEv, docCalID)
		}
	}
	return nil
}

func queryFreeBusyForTarget(tgt calendarSyncTarget, timeMin, timeMax string, loc *time.Location) []string {
	accessToken, err := getGoogleAccessTokenForTarget(tgt)
	if err != nil {
		return nil
	}

	fbReq := GoogleFreeBusyRequest{
		TimeMin: timeMin,
		TimeMax: timeMax,
		Items:   []GoogleFreeBusyRequestItem{{ID: tgt.CalendarID}},
	}
	reqBody, _ := json.Marshal(fbReq)

	req, err := http.NewRequest("POST", strings.TrimRight(googleCalendarAPIBase, "/")+"/freeBusy", bytes.NewReader(reqBody))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var fbResp GoogleFreeBusyResponse
	if err := json.NewDecoder(resp.Body).Decode(&fbResp); err != nil {
		return nil
	}

	var busySlots []string
	if calData, exists := fbResp.Calendars[tgt.CalendarID]; exists {
		for _, b := range calData.Busy {
			if bStart, sErr := time.Parse(time.RFC3339, b.Start); sErr == nil {
				busySlots = append(busySlots, bStart.In(loc).Format("15:04"))
			}
		}
	}
	return busySlots
}

// fetchGoogleCalendarBusySlots queries Google Calendar FreeBusy API across the doctor's individual calendar and clinic calendar
func fetchGoogleCalendarBusySlots(tenantID uint, doctorName, dateStr string) ([]string, error) {
	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return nil, nil
	}

	loc := nowInAppLocation().Location()
	dayStart, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		return nil, err
	}
	dayEnd := dayStart.Add(24 * time.Hour)

	targets := resolveCalendarSyncTargets(tenant, &Appointment{
		TenantID: tenant.ID,
		Doctor:   doctorName,
	})
	if len(targets) == 0 {
		return nil, nil
	}

	seen := map[string]bool{}
	var busySlots []string
	timeMin := dayStart.Format(time.RFC3339)
	timeMax := dayEnd.Format(time.RFC3339)

	for _, tgt := range targets {
		for _, slot := range queryFreeBusyForTarget(tgt, timeMin, timeMax, loc) {
			if !seen[slot] {
				seen[slot] = true
				busySlots = append(busySlots, slot)
			}
		}
	}
	return busySlots, nil
}

func signCalendarOAuthState(st calendarOAuthState) (string, error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, getJWTSecret())
	_, _ = mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig, nil
}

func verifyCalendarOAuthState(token string) (*calendarOAuthState, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return nil, errors.New("malformed oauth state")
	}
	mac := hmac.New(sha256.New, getJWTSecret())
	_, _ = mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(expectedSig, gotSig) {
		return nil, errors.New("invalid oauth state signature")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, err
	}
	var st calendarOAuthState
	if err := json.Unmarshal(decoded, &st); err != nil {
		return nil, err
	}
	if time.Now().Unix() > st.Exp {
		return nil, errors.New("oauth state expired")
	}
	return &st, nil
}

func sanitizeCalendarReturnURL(raw, tenantSlug string) string {
	fallback := fmt.Sprintf("/t/%s/admin/dashboard", tenantSlug)
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return fallback
	}
	if strings.HasPrefix(clean, "/") && !strings.HasPrefix(clean, "//") {
		return clean
	}
	parsed, err := url.Parse(clean)
	if err != nil || parsed.Host == "" {
		return fallback
	}
	origin := strings.ToLower(parsed.Scheme + "://" + parsed.Host)
	if isAllowedCORSOrigin(origin, resolveConfiguredCORSOrigins(os.Getenv("APP_ENV"))) {
		return clean
	}
	allowedOrigins := strings.Split(getEnv("CORS_ORIGINS", "http://localhost:3000,http://127.0.0.1:3000"), ",")
	for _, ao := range allowedOrigins {
		if strings.ToLower(strings.TrimSpace(ao)) == origin {
			return clean
		}
	}
	return fallback
}

func firstHeaderValue(raw string) string {
	first := strings.Split(strings.TrimSpace(raw), ",")[0]
	return strings.TrimSpace(first)
}

func resolveGoogleCalendarCallbackURL(c *fiber.Ctx) string {
	if explicit := strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_REDIRECT_URI")); explicit != "" {
		return explicit
	}
	if pub := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_API_URL")), "/"); pub != "" {
		return pub + "/auth/google-calendar/callback"
	}
	if c == nil {
		return "http://localhost:8080/auth/google-calendar/callback"
	}
	scheme := strings.ToLower(strings.TrimSpace(c.Protocol()))
	if xfProto := strings.ToLower(firstHeaderValue(c.Get("X-Forwarded-Proto"))); xfProto != "" {
		scheme = xfProto
	}
	host := strings.TrimSpace(c.Hostname())
	if xfHost := firstHeaderValue(c.Get("X-Forwarded-Host")); xfHost != "" {
		host = xfHost
	}
	isLocal := strings.HasPrefix(strings.ToLower(host), "localhost") || strings.HasPrefix(host, "127.0.0.1")
	if !isLocal && !isDevelopmentEnv() && scheme != "https" {
		scheme = "https"
	}
	if scheme == "" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/auth/google-calendar/callback", scheme, host)
}

func startGoogleCalendarOAuthHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	tenantSlug := strings.TrimSpace(c.Params("tenant"))

	var tenant Tenant
	if err := db.Where("id = ? AND slug = ?", tenantID, tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	var user User
	if err := db.Where("id = ? AND tenant_id = ?", userID, tenantID).First(&user).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "user not found")
	}

	mode := strings.ToLower(strings.TrimSpace(c.Query("mode", "individual")))
	if mode != "clinic" && mode != "doctor" {
		mode = "individual"
	}

	if mode == "individual" && user.Role != RoleTenantAdmin && !user.CanSyncOwnCalendar {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "clinic admin has restricted personal Google Calendar linking for your account")
	}
	if (mode == "clinic" || mode == "doctor") && !hasPermission(c, PermSettingsManage) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "permission denied: settings.manage required for clinic or doctor calendar setup")
	}

	var docID uint
	if mode == "doctor" {
		if parsedID, err := strconv.Atoi(c.Query("doctor_id")); err == nil && parsedID > 0 {
			var doc Doctor
			if err := db.Where("id = ? AND tenant_id = ?", parsedID, tenantID).First(&doc).Error; err != nil {
				return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "doctor not found")
			}
			docID = doc.ID
		} else {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "doctor_id is required when mode=doctor")
		}
	} else if mode == "individual" && user.DoctorID != nil {
		docID = *user.DoctorID
	}

	cid, _ := resolveGoogleOAuthAppCreds(tenant)
	if cid == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "Google OAuth Client ID is not configured. Add Google Client ID in Integrations or GOOGLE_CLIENT_ID on the server.")
	}

	callbackURL := resolveGoogleCalendarCallbackURL(c)

	returnURL := sanitizeCalendarReturnURL(c.Query("return_to"), tenant.Slug)
	stateStr, err := signCalendarOAuthState(calendarOAuthState{
		TenantID:   tenant.ID,
		TenantSlug: tenant.Slug,
		UserID:     user.ID,
		DoctorID:   docID,
		Mode:       mode,
		ReturnURL:  returnURL,
		BackendCB:  callbackURL,
		Exp:        time.Now().Add(10 * time.Minute).Unix(),
	})
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create oauth state")
	}

	q := url.Values{}
	q.Set("client_id", cid)
	q.Set("redirect_uri", callbackURL)
	q.Set("response_type", "code")
	q.Set("scope", "https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/calendar.readonly https://www.googleapis.com/auth/userinfo.email")
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", stateStr)

	authURL := "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode()
	return c.JSON(fiber.Map{
		"auth_url":         authURL,
		"redirect_uri":     callbackURL,
		"mode":             mode,
		"oauth_configured": true,
	})
}

func googleCalendarOAuthCallbackHandler(c *fiber.Ctx) error {
	code := strings.TrimSpace(c.Query("code"))
	stateTok := strings.TrimSpace(c.Query("state"))
	oauthErr := strings.TrimSpace(c.Query("error"))

	st, err := verifyCalendarOAuthState(stateTok)
	if err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("invalid Google OAuth callback state: %v", err))
	}

	var tenant Tenant
	if err := db.First(&tenant, st.TenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	appendStatusParam := func(base, key, val string) string {
		sep := "?"
		if strings.Contains(base, "?") {
			sep = "&"
		}
		return fmt.Sprintf("%s%s%s=%s&mode=%s", base, sep, url.QueryEscape(key), url.QueryEscape(val), url.QueryEscape(st.Mode))
	}

	if oauthErr != "" || code == "" {
		if c.Query("format") == "json" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, choose(oauthErr, "missing authorization code"))
		}
		return c.Redirect(appendStatusParam(st.ReturnURL, "gcal_error", choose(oauthErr, "cancelled")), fiber.StatusFound)
	}

	cid, csec := resolveGoogleOAuthAppCreds(tenant)
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", cid)
	form.Set("client_secret", csec)
	form.Set("redirect_uri", st.BackendCB)
	form.Set("grant_type", "authorization_code")

	tokReq, _ := http.NewRequest("POST", googleOAuthTokenEndpoint, strings.NewReader(form.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokResp, err := gcalendarHTTPClient.Do(tokReq)
	if err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeServerError, "failed to exchange Google OAuth code")
	}
	defer tokResp.Body.Close()

	if tokResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(tokResp.Body)
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("google token exchange failed: %s", string(body)))
	}

	var tok GoogleOAuthTokenResponse
	if err := json.NewDecoder(tokResp.Body).Decode(&tok); err != nil {
		return sendError(c, fiber.StatusBadGateway, ErrCodeServerError, "invalid google token response")
	}

	connectedEmail := ""
	if tok.AccessToken != "" {
		uReq, _ := http.NewRequest("GET", googleUserInfoEndpoint, nil)
		uReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		if uResp, uErr := gcalendarHTTPClient.Do(uReq); uErr == nil {
			defer uResp.Body.Close()
			if uResp.StatusCode == http.StatusOK {
				var info struct {
					Email string `json:"email"`
				}
				if json.NewDecoder(uResp.Body).Decode(&info) == nil {
					connectedEmail = strings.TrimSpace(info.Email)
				}
			}
		}
	}

	refreshToSave := strings.TrimSpace(tok.RefreshToken)
	encryptedRefresh := ""
	if refreshToSave != "" {
		enc, encErr := encryptSecretStrict(refreshToSave)
		if encErr != nil {
			return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encrypt calendar credential")
		}
		encryptedRefresh = enc
	}
	switch st.Mode {
	case "clinic":
		updates := map[string]interface{}{
			"google_calendar_enabled":    true,
			"google_ever_connected":      true,
			"google_last_token_error_at": nil,
		}
		if encryptedRefresh != "" {
			updates["google_calendar_token"] = encryptedRefresh
		}
		if connectedEmail != "" {
			updates["google_connected_email"] = connectedEmail
		}
		if strings.TrimSpace(tenant.GoogleCalendarID) == "" {
			updates["google_calendar_id"] = "primary"
		}
		_ = db.Model(&tenant).Updates(updates).Error

	case "doctor":
		if st.DoctorID > 0 {
			updates := map[string]interface{}{}
			if encryptedRefresh != "" {
				updates["google_calendar_token"] = encryptedRefresh
			}
			if connectedEmail != "" {
				updates["google_connected_email"] = connectedEmail
				updates["google_calendar_id"] = connectedEmail
			} else {
				updates["google_calendar_id"] = "primary"
			}
			if len(updates) > 0 {
				_ = db.Model(&Doctor{}).Where("id = ? AND tenant_id = ?", st.DoctorID, tenant.ID).Updates(updates).Error
			}
		}

	default: // "individual"
		var user User
		if err := db.Where("id = ? AND tenant_id = ?", st.UserID, tenant.ID).First(&user).Error; err == nil {
			uUpdates := map[string]interface{}{}
			if encryptedRefresh != "" {
				uUpdates["google_calendar_token"] = encryptedRefresh
			}
			if connectedEmail != "" {
				uUpdates["google_connected_email"] = connectedEmail
			}
			if strings.TrimSpace(user.GoogleCalendarID) == "" {
				uUpdates["google_calendar_id"] = "primary"
			}
			if len(uUpdates) > 0 {
				_ = db.Model(&user).Updates(uUpdates).Error
			}

			targetDocID := st.DoctorID
			if targetDocID == 0 && user.DoctorID != nil {
				targetDocID = *user.DoctorID
			}
			if targetDocID > 0 {
				dUpdates := map[string]interface{}{}
				if encryptedRefresh != "" {
					dUpdates["google_calendar_token"] = encryptedRefresh
				}
				if connectedEmail != "" {
					dUpdates["google_connected_email"] = connectedEmail
				}
				dUpdates["google_calendar_id"] = "primary"
				_ = db.Model(&Doctor{}).Where("id = ? AND tenant_id = ?", targetDocID, tenant.ID).Updates(dUpdates).Error
			}
		}
	}

	recordAuditLog(st.UserID, "user", tenant.ID, "google_calendar_connect", st.Mode, st.UserID, c.IP())
	RecordSystemCRMActivity(tenant.ID, "system_google_connected", fmt.Sprintf("Google Calendar connected (%s mode)", st.Mode), &st.UserID)

	if c.Query("format") == "json" {
		return c.JSON(fiber.Map{
			"connected":       true,
			"mode":            st.Mode,
			"connected_email": connectedEmail,
		})
	}
	return c.Redirect(appendStatusParam(st.ReturnURL, "gcal", "connected"), fiber.StatusFound)
}

func getMyGoogleCalendarStatusHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}
	var user User
	if err := db.Where("id = ? AND tenant_id = ?", userID, tenantID).First(&user).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "user not found")
	}

	cid, _ := resolveGoogleOAuthAppCreds(tenant)
	scope := user.CalendarScope
	if scope == "" {
		scope = "all"
	}

	return c.JSON(fiber.Map{
		"connected":                 strings.TrimSpace(user.GoogleCalendarToken) != "",
		"connected_email":           user.GoogleConnectedEmail,
		"calendar_id":               choose(user.GoogleCalendarID, "primary"),
		"can_sync_own_calendar":     user.CanSyncOwnCalendar,
		"calendar_scope":            scope,
		"doctor_id":                 user.DoctorID,
		"clinic_calendar_connected": tenant.GoogleCalendarEnabled && (strings.TrimSpace(tenant.GoogleCalendarToken) != "" || strings.TrimSpace(os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN")) != ""),
		"clinic_calendar_email":     tenant.GoogleConnectedEmail,
		"clinic_calendar_id":        choose(tenant.GoogleCalendarID, "primary"),
		"google_oauth_configured":   cid != "",
	})
}

func disconnectMyGoogleCalendarHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)

	var user User
	if err := db.Where("id = ? AND tenant_id = ?", userID, tenantID).First(&user).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "user not found")
	}

	_ = db.Model(&user).Updates(map[string]interface{}{
		"google_calendar_token":  "",
		"google_connected_email": "",
	}).Error

	if user.DoctorID != nil && *user.DoctorID > 0 {
		_ = db.Model(&Doctor{}).Where("id = ? AND tenant_id = ?", *user.DoctorID, tenantID).Updates(map[string]interface{}{
			"google_calendar_token":  "",
			"google_connected_email": "",
		}).Error
	}

	recordAuditLog(userID, user.Role, tenantID, "google_calendar_disconnect", "individual", userID, c.IP())
	return c.JSON(fiber.Map{"connected": false})
}

func disconnectAdminGoogleCalendarHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	actorID, actorRole := getActorInfo(c)

	var req struct {
		DoctorID uint `json:"doctor_id"`
	}
	_ = c.BodyParser(&req)

	if req.DoctorID > 0 {
		_ = db.Model(&Doctor{}).Where("id = ? AND tenant_id = ?", req.DoctorID, tenantID).Updates(map[string]interface{}{
			"google_calendar_token":  "",
			"google_connected_email": "",
		}).Error
		recordAuditLog(actorID, actorRole, tenantID, "google_calendar_disconnect", "doctor", req.DoctorID, c.IP())
		return c.JSON(fiber.Map{"connected": false, "doctor_id": req.DoctorID})
	}

	_ = db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]interface{}{
		"google_calendar_token":   "",
		"google_connected_email":  "",
		"google_calendar_enabled": false,
	}).Error
	recordAuditLog(actorID, actorRole, tenantID, "google_calendar_disconnect", "clinic", tenantID, c.IP())
	return c.JSON(fiber.Map{"connected": false, "mode": "clinic"})
}

func getGoogleCalendarSummaryHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	var doctors []Doctor
	_ = db.Where("tenant_id = ?", tenantID).Order("name ASC").Find(&doctors).Error

	var users []User
	_ = db.Where("tenant_id = ? AND role <> ?", tenantID, RolePlatformAdmin).Order("email ASC").Find(&users).Error

	docSummaries := make([]fiber.Map, 0, len(doctors))
	for _, d := range doctors {
		connected := strings.TrimSpace(d.GoogleCalendarToken) != ""
		connectedEmail := d.GoogleConnectedEmail
		if !connected {
			for _, u := range users {
				if u.DoctorID != nil && *u.DoctorID == d.ID && strings.TrimSpace(u.GoogleCalendarToken) != "" {
					connected = true
					connectedEmail = u.GoogleConnectedEmail
					break
				}
			}
		}
		docSummaries = append(docSummaries, fiber.Map{
			"doctor_id":       d.ID,
			"name":            d.Name,
			"specialty":       d.Specialty,
			"calendar_id":     choose(d.GoogleCalendarID, "primary"),
			"connected":       connected,
			"connected_email": connectedEmail,
		})
	}

	userSummaries := make([]fiber.Map, 0, len(users))
	for _, u := range users {
		scope := u.CalendarScope
		if scope == "" {
			scope = "all"
		}
		userSummaries = append(userSummaries, fiber.Map{
			"user_id":               u.ID,
			"email":                 u.Email,
			"full_name":             u.FullName,
			"job_title":             u.JobTitle,
			"doctor_id":             u.DoctorID,
			"calendar_scope":        scope,
			"can_sync_own_calendar": u.CanSyncOwnCalendar,
			"connected":             strings.TrimSpace(u.GoogleCalendarToken) != "",
			"connected_email":       u.GoogleConnectedEmail,
		})
	}

	cid, _ := resolveGoogleOAuthAppCreds(tenant)
	return c.JSON(fiber.Map{
		"oauth_configured": cid != "",
		"redirect_uri":     resolveGoogleCalendarCallbackURL(c),
		"clinic": fiber.Map{
			"enabled":         tenant.GoogleCalendarEnabled,
			"calendar_id":     choose(tenant.GoogleCalendarID, "primary"),
			"connected":       strings.TrimSpace(tenant.GoogleCalendarToken) != "" || strings.TrimSpace(os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN")) != "",
			"connected_email": tenant.GoogleConnectedEmail,
		},
		"doctors": docSummaries,
		"users":   userSummaries,
	})
}
