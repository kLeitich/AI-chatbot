package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func TestGoogleCalendarEventSerialization(t *testing.T) {
	loc := getAppLocation()
	startTime, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-01 14:00", loc)
	if err != nil {
		t.Fatalf("Failed to parse start time: %v", err)
	}
	endTime := startTime.Add(30 * time.Minute)

	event := GoogleCalendarEvent{
		Summary:     "Medical Appointment: Jane Doe with Dr. Kim",
		Description: "Patient Jane Doe booked for General Consultation",
		Start: GoogleCalendarEventTime{
			DateTime: startTime.Format(time.RFC3339),
			TimeZone: loc.String(),
		},
		End: GoogleCalendarEventTime{
			DateTime: endTime.Format(time.RFC3339),
			TimeZone: loc.String(),
		},
	}

	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("Failed to marshal Google Calendar event: %v", err)
	}

	var parsed GoogleCalendarEvent
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal Google Calendar event: %v", err)
	}

	if parsed.Summary != event.Summary {
		t.Errorf("Expected summary %q, got %q", event.Summary, parsed.Summary)
	}
	if parsed.Start.DateTime != startTime.Format(time.RFC3339) {
		t.Errorf("Expected start dateTime %q, got %q", startTime.Format(time.RFC3339), parsed.Start.DateTime)
	}
}

func TestGoogleFreeBusyResponseParsing(t *testing.T) {
	rawJSON := `{
		"calendars": {
			"primary": {
				"busy": [
					{
						"start": "2026-12-01T09:00:00+03:00",
						"end": "2026-12-01T09:30:00+03:00"
					},
					{
						"start": "2026-12-01T14:30:00+03:00",
						"end": "2026-12-01T15:00:00+03:00"
					}
				]
			}
		}
	}`

	var resp GoogleFreeBusyResponse
	if err := json.Unmarshal([]byte(rawJSON), &resp); err != nil {
		t.Fatalf("Failed to parse freeBusy response: %v", err)
	}

	cal, exists := resp.Calendars["primary"]
	if !exists {
		t.Fatalf("Expected primary calendar in freeBusy response")
	}

	if len(cal.Busy) != 2 {
		t.Fatalf("Expected 2 busy slots, got %d", len(cal.Busy))
	}

	t1, _ := time.Parse(time.RFC3339, cal.Busy[0].Start)
	t2, _ := time.Parse(time.RFC3339, cal.Busy[1].Start)

	loc := getAppLocation()
	slot1 := t1.In(loc).Format("15:04")
	slot2 := t2.In(loc).Format("15:04")

	if slot1 != "09:00" || slot2 != "14:30" {
		t.Errorf("Expected busy slots 09:00 and 14:30, got %s and %s", slot1, slot2)
	}
}

func TestDualCalendarSyncAndIndividualOAuthSSO(t *testing.T) {
	_ = validateConfig("development", "")
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "gcal_dual_test.db")
	tenantID := initDatabase(dbPath, "development")

	var postedTokens []string
	var deletedEvents []string

	mockGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/token":
			_ = r.ParseForm()
			if r.FormValue("grant_type") == "authorization_code" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "access-oauth-initial",
					"refresh_token": "refresh-doc-individual",
					"expires_in":    3600,
				})
				return
			}
			rt := r.FormValue("refresh_token")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "acc-" + rt,
				"expires_in":   3600,
			})
		case r.URL.Path == "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"email": "dr.sarah.personal@gmail.com",
			})
		case strings.HasSuffix(r.URL.Path, "/events") && r.Method == http.MethodPost:
			auth := r.Header.Get("Authorization")
			postedTokens = append(postedTokens, auth)
			evID := fmt.Sprintf("ev-%d", len(postedTokens))
			_ = json.NewEncoder(w).Encode(map[string]any{"id": evID})
		case strings.Contains(r.URL.Path, "/events/") && r.Method == http.MethodDelete:
			parts := strings.Split(r.URL.Path, "/events/")
			deletedEvents = append(deletedEvents, r.Header.Get("Authorization")+":"+parts[len(parts)-1])
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/freeBusy") && r.Method == http.MethodPost:
			auth := r.Header.Get("Authorization")
			if strings.Contains(auth, "refresh-doc-individual") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"calendars": map[string]any{
						"primary": map[string]any{
							"busy": []map[string]string{
								{"start": "2026-12-15T10:00:00+03:00", "end": "2026-12-15T10:30:00+03:00"},
							},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"calendars": map[string]any{
					"clinic-master@group.calendar.google.com": map[string]any{
						"busy": []map[string]string{
							{"start": "2026-12-15T14:00:00+03:00", "end": "2026-12-15T14:30:00+03:00"},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGoogle.Close()

	prevTokURL, prevInfoURL, prevCalBase := googleOAuthTokenEndpoint, googleUserInfoEndpoint, googleCalendarAPIBase
	googleOAuthTokenEndpoint = mockGoogle.URL + "/token"
	googleUserInfoEndpoint = mockGoogle.URL + "/userinfo"
	googleCalendarAPIBase = mockGoogle.URL
	defer func() {
		googleOAuthTokenEndpoint = prevTokURL
		googleUserInfoEndpoint = prevInfoURL
		googleCalendarAPIBase = prevCalBase
	}()

	// Configure clinic tenant with OAuth client + clinic calendar
	db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]any{
		"google_client_id":        "test-client-id.apps.googleusercontent.com",
		"google_client_secret":    "test-client-secret",
		"google_calendar_enabled": true,
		"google_calendar_id":      "clinic-master@group.calendar.google.com",
		"google_calendar_token":   "refresh-clinic-master",
		"google_connected_email":  "clinic@westlands.com",
	})

	doc := Doctor{
		TenantID:    tenantID,
		Name:        "Dr. Sarah Jenkins",
		Specialty:   "Cardiology",
		WorkDays:    "Mon,Tue,Wed,Thu,Fri",
		WorkStart:   "08:00",
		WorkEnd:     "17:00",
		SlotMinutes: 30,
		Active:      true,
	}
	if err := db.Create(&doc).Error; err != nil {
		t.Fatalf("create doctor: %v", err)
	}

	docUser := User{
		Email:              "dr.sarah@clinic.test",
		FullName:           "Dr. Sarah Jenkins",
		JobTitle:           "Doctor",
		DoctorID:           &doc.ID,
		Role:               RoleStaff,
		Status:             "active",
		TokenVersion:       1,
		TenantID:           tenantID,
		CalendarScope:      "own",
		CanSyncOwnCalendar: true,
	}
	if err := db.Create(&docUser).Error; err != nil {
		t.Fatalf("create doc user: %v", err)
	}
	docTok, _ := createTenantJWTToken(docUser.ID, docUser.Email, tenantID, RoleStaff, 1)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	app.Get("/auth/google-calendar/callback", googleCalendarOAuthCallbackHandler)
	tGroup := app.Group("/t/:tenant", jwtMiddleware, tenantUserMiddleware)
	tGroup.Get("/me/google-calendar/connect", startGoogleCalendarOAuthHandler)
	tGroup.Get("/me/google-calendar/status", getMyGoogleCalendarStatusHandler)

	// 1. Individual doctor starts Google Calendar SSO
	reqStart := httptest.NewRequest(http.MethodGet, "/t/"+defaultTenantSlug+"/me/google-calendar/connect?mode=individual", nil)
	reqStart.Header.Set("Authorization", "Bearer "+docTok)
	respStart, err := app.Test(reqStart, 5000)
	if err != nil || respStart.StatusCode != http.StatusOK {
		t.Fatalf("start OAuth failed: err=%v status=%d", err, respStart.StatusCode)
	}
	var startBody struct {
		AuthURL string `json:"auth_url"`
	}
	_ = json.NewDecoder(respStart.Body).Decode(&startBody)
	parsedAuth, err := url.Parse(startBody.AuthURL)
	if err != nil {
		t.Fatalf("invalid auth_url: %v", err)
	}
	stateParam := parsedAuth.Query().Get("state")
	if stateParam == "" {
		t.Fatalf("expected non-empty state in auth_url")
	}

	// 2. Callback saves refresh token & connected email to both User and linked Doctor
	reqCB := httptest.NewRequest(http.MethodGet, "/auth/google-calendar/callback?format=json&code=sample-code&state="+url.QueryEscape(stateParam), nil)
	respCB, err := app.Test(reqCB, 5000)
	if err != nil || respCB.StatusCode != http.StatusOK {
		t.Fatalf("callback failed: err=%v status=%d", err, respCB.StatusCode)
	}

	var refreshedUser User
	db.First(&refreshedUser, docUser.ID)
	if !isEncryptedSecret(refreshedUser.GoogleCalendarToken) || decryptSecretOrPlaintext(refreshedUser.GoogleCalendarToken) != "refresh-doc-individual" || refreshedUser.GoogleConnectedEmail != "dr.sarah.personal@gmail.com" {
		t.Fatalf("expected encrypted user OAuth credentials saved, got token=%q email=%q", refreshedUser.GoogleCalendarToken, refreshedUser.GoogleConnectedEmail)
	}

	var refreshedDoc Doctor
	db.First(&refreshedDoc, doc.ID)
	if !isEncryptedSecret(refreshedDoc.GoogleCalendarToken) || decryptSecretOrPlaintext(refreshedDoc.GoogleCalendarToken) != "refresh-doc-individual" || refreshedDoc.GoogleConnectedEmail != "dr.sarah.personal@gmail.com" {
		t.Fatalf("expected encrypted doctor OAuth credentials saved, got token=%q email=%q", refreshedDoc.GoogleCalendarToken, refreshedDoc.GoogleConnectedEmail)
	}

	// 3. Sync appointment -> creates event on BOTH individual doctor calendar AND clinic calendar
	var tenant Tenant
	db.First(&tenant, tenantID)
	ap := Appointment{
		TenantID:    tenantID,
		PatientName: "John Patient",
		Doctor:      doc.Name,
		DoctorID:    &doc.ID,
		Date:        "2026-12-15",
		Time:        "11:00",
		Reason:      "Follow-up",
		Status:      StatusConfirmed,
	}
	db.Create(&ap)

	if err := syncAppointmentToGoogleCalendar(tenant, &ap); err != nil {
		t.Fatalf("dual calendar sync error: %v", err)
	}
	if len(postedTokens) != 2 {
		t.Fatalf("expected 2 calendar event posts (doctor + clinic), got %d (%v)", len(postedTokens), postedTokens)
	}
	if ap.DoctorGoogleEventID == "" || ap.ClinicGoogleEventID == "" {
		t.Fatalf("expected both DoctorGoogleEventID and ClinicGoogleEventID populated, got doc=%q clinic=%q", ap.DoctorGoogleEventID, ap.ClinicGoogleEventID)
	}

	// 4. Busy slots merge from BOTH calendars
	busy, err := fetchGoogleCalendarBusySlots(tenantID, doc.Name, "2026-12-15")
	if err != nil {
		t.Fatalf("freeBusy failed: %v", err)
	}
	joinedBusy := strings.Join(busy, ",")
	if !strings.Contains(joinedBusy, "10:00") || !strings.Contains(joinedBusy, "14:00") {
		t.Fatalf("expected busy slots from both doctor (10:00) and clinic (14:00), got %v", busy)
	}

	// 5. Deleting/cancelling deletes from BOTH calendars
	_ = deleteAppointmentGoogleCalendarEvents(tenant, &ap)
	if len(deletedEvents) != 2 {
		t.Fatalf("expected 2 event deletions (clinic + doctor), got %d (%v)", len(deletedEvents), deletedEvents)
	}
}

func TestGoogleCalendarCallbackURLResolution(t *testing.T) {
	app := fiber.New()
	app.Get("/cb-check", func(c *fiber.Ctx) error {
		return c.SendString(resolveGoogleCalendarCallbackURL(c))
	})

	// 1. Comma-separated forwarded headers + production upgrades http->https cleanly
	t.Setenv("APP_ENV", "production")
	t.Setenv("PUBLIC_API_URL", "")
	t.Setenv("GOOGLE_OAUTH_REDIRECT_URI", "")
	req := httptest.NewRequest(http.MethodGet, "/cb-check", nil)
	req.Host = "internal.local"
	req.Header.Set("X-Forwarded-Proto", "http, http")
	req.Header.Set("X-Forwarded-Host", "api.booka.co.ke, proxy.internal")
	resp, _ := app.Test(req)
	got, _ := io.ReadAll(resp.Body)
	if string(got) != "https://api.booka.co.ke/auth/google-calendar/callback" {
		t.Fatalf("expected https://api.booka.co.ke/auth/google-calendar/callback, got %q", string(got))
	}

	// 2. PUBLIC_API_URL strips trailing slash
	t.Setenv("PUBLIC_API_URL", "https://ai-chatbot-1vkx.onrender.com/")
	resp2, _ := app.Test(httptest.NewRequest(http.MethodGet, "/cb-check", nil))
	got2, _ := io.ReadAll(resp2.Body)
	if string(got2) != "https://ai-chatbot-1vkx.onrender.com/auth/google-calendar/callback" {
		t.Fatalf("expected trimmed PUBLIC_API_URL callback, got %q", string(got2))
	}

	// 3. Explicit GOOGLE_OAUTH_REDIRECT_URI wins
	t.Setenv("GOOGLE_OAUTH_REDIRECT_URI", "https://custom.booka.co.ke/auth/google-calendar/callback")
	resp3, _ := app.Test(httptest.NewRequest(http.MethodGet, "/cb-check", nil))
	got3, _ := io.ReadAll(resp3.Body)
	if string(got3) != "https://custom.booka.co.ke/auth/google-calendar/callback" {
		t.Fatalf("expected explicit GOOGLE_OAUTH_REDIRECT_URI, got %q", string(got3))
	}
}
