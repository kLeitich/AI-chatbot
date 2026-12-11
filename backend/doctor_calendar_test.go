package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func setupGoogleCalendarAndScheduleTestApp(t *testing.T) (*fiber.App, Tenant, Doctor, Doctor, string, string, string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	_ = validateConfig("development", "")
	resetGoogleBusyCache()
	tenantID := setupTestDB(t)

	db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]interface{}{
		"name":                    "Schedule Clinic",
		"google_calendar_enabled": true,
		"google_calendar_id":      "clinic-cal@group.calendar.google.com",
		"google_calendar_token":   mustEncryptSecret("clinic-refresh-token"),
		"google_client_id":        "cid-test",
		"google_client_secret":    mustEncryptSecret("csec-test"),
	})
	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		t.Fatalf("load tenant: %v", err)
	}

	doc1 := Doctor{
		TenantID:            tenantID,
		Name:                "Dr. Alice",
		WorkDays:            "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart:           "08:00",
		WorkEnd:             "18:00",
		SlotMinutes:         30,
		Active:              true,
		GoogleCalendarID:    "alice@clinic.test",
		GoogleCalendarToken: mustEncryptSecret("alice-refresh-token"),
	}
	doc2 := Doctor{
		TenantID:            tenantID,
		Name:                "Dr. Bob",
		WorkDays:            "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart:           "08:00",
		WorkEnd:             "18:00",
		SlotMinutes:         30,
		Active:              true,
		GoogleCalendarID:    "bob@clinic.test",
		GoogleCalendarToken: mustEncryptSecret("bob-refresh-token"),
	}
	db.Create(&doc1)
	db.Create(&doc2)

	admin := User{TenantID: tenantID, Email: "sched-admin@clinic.test", Role: RoleTenantAdmin, Status: "active", TokenVersion: 1}
	db.Create(&admin)
	adminTok, _ := createTenantJWTToken(admin.ID, admin.Email, tenantID, RoleTenantAdmin, 1)

	ownDoc := User{
		TenantID:      tenantID,
		Email:         "alice-user@clinic.test",
		Role:          RoleStaff,
		DoctorID:      &doc1.ID,
		CalendarScope: "own",
		Status:        "active",
		TokenVersion:  1,
	}
	db.Create(&ownDoc)
	db.Create(&UserPermission{UserID: ownDoc.ID, Permission: PermAppointmentsView})
	db.Create(&UserPermission{UserID: ownDoc.ID, Permission: PermAppointmentsEdit})
	ownTok, _ := createTenantJWTToken(ownDoc.ID, ownDoc.Email, tenantID, RoleStaff, 1)

	viewer := User{TenantID: tenantID, Email: "sched-viewer@clinic.test", Role: RoleStaff, Status: "active", TokenVersion: 1}
	db.Create(&viewer)
	db.Create(&UserPermission{UserID: viewer.ID, Permission: PermAppointmentsView})
	viewerTok, _ := createTenantJWTToken(viewer.ID, viewer.Email, tenantID, RoleStaff, 1)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	grp := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware)
	grp.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	grp.Get("/settings", requirePermission(PermSettingsManage), getTenantSettingsHandler)
	grp.Get("/doctors/:id/calendar", requirePermission(PermAppointmentsView), getDoctorCalendarHandler)
	grp.Post("/calendar-conflicts/:conflictId/dismiss", requirePermission(PermAppointmentsEdit), dismissCalendarConflictHandler)

	return app, tenant, doc1, doc2, adminTok, ownTok, viewerTok
}

func TestGoogleCalendarPatchSyncDetailLevelsAndTokenFailure(t *testing.T) {
	app, tenant, doc1, doc2, adminTok, _, _ := setupGoogleCalendarAndScheduleTestApp(t)

	var (
		mu          sync.Mutex
		posts       []GoogleCalendarEvent
		patches     []struct{ path string; ev GoogleCalendarEvent }
		deletes     []string
		failToken   bool
		eventSeq    = 0
	)

	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if failToken {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(GoogleOAuthTokenResponse{AccessToken: "mock-access-tok", ExpiresIn: 3600})
	}))
	defer oauthSrv.Close()

	calSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/events") {
			var ev GoogleCalendarEvent
			_ = json.Unmarshal(raw, &ev)
			posts = append(posts, ev)
			eventSeq++
			ev.ID = fmt.Sprintf("gcal_ev_%d", eventSeq)
			_ = json.NewEncoder(w).Encode(ev)
			return
		}
		if r.Method == "PATCH" && strings.Contains(r.URL.Path, "/events/") {
			var ev GoogleCalendarEvent
			_ = json.Unmarshal(raw, &ev)
			patches = append(patches, struct {
				path string
				ev   GoogleCalendarEvent
			}{path: r.URL.Path, ev: ev})
			ev.ID = "patched"
			_ = json.NewEncoder(w).Encode(ev)
			return
		}
		if r.Method == "DELETE" && strings.Contains(r.URL.Path, "/events/") {
			deletes = append(deletes, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer calSrv.Close()

	origTokEP, origCalBase := googleOAuthTokenEndpoint, googleCalendarAPIBase
	googleOAuthTokenEndpoint = oauthSrv.URL
	googleCalendarAPIBase = calSrv.URL
	defer func() {
		googleOAuthTokenEndpoint = origTokEP
		googleCalendarAPIBase = origCalBase
	}()

	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")
	ap := Appointment{
		TenantID:     tenant.ID,
		PatientName:  "Amina Hassan",
		PatientPhone: "+254712345678",
		PatientEmail: "amina@example.com",
		Doctor:       doc1.Name,
		DoctorID:     &doc1.ID,
		Date:         targetDate,
		Time:         "09:00",
		Reason:       "CONFIDENTIAL DIAGNOSIS",
		Status:       StatusConfirmed,
	}
	db.Create(&ap)

	// 1. Default detail level is minimal: no patient name/phone/reason, includes dashboard link & extendedProperties
	if err := syncAppointmentToGoogleCalendar(tenant, &ap); err != nil {
		t.Fatalf("initial sync failed: %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("expected 2 initial POSTs (doctor + clinic), got %d", len(posts))
	}
	ev0 := posts[0]
	if ev0.Summary != fmt.Sprintf("Appointment #%d", ap.ID) {
		t.Fatalf("expected minimal summary Appointment #%d, got %q", ap.ID, ev0.Summary)
	}
	if strings.Contains(ev0.Description, "Amina") || strings.Contains(ev0.Description, "0712") || strings.Contains(ev0.Description, "CONFIDENTIAL") || len(ev0.Attendees) > 0 {
		t.Fatalf("minimal event leaked patient info: %+v", ev0)
	}
	if ev0.ExtendedProperties == nil || ev0.ExtendedProperties.Private["booka_appointment_id"] != strconv.FormatUint(uint64(ap.ID), 10) {
		t.Fatalf("expected extendedProperties.private.booka_appointment_id=%d, got %+v", ap.ID, ev0.ExtendedProperties)
	}

	// 2. Reschedule updates existing event IDs via PATCH (zero new POSTs!)
	prevAp := ap
	ap.Time = "10:00"
	db.Save(&ap)
	if err := syncUpdatedAppointmentToGoogleCalendar(tenant, &prevAp, &ap); err != nil {
		t.Fatalf("reschedule sync failed: %v", err)
	}
	if len(posts) != 2 || len(patches) != 2 {
		t.Fatalf("expected PATCH without creating duplicates on reschedule; posts=%d patches=%d", len(posts), len(patches))
	}

	// 3. Initials detail level
	reqInit := httptest.NewRequest("PATCH", "/t/"+tenant.Slug+"/admin/settings", bytes.NewBufferString(`{"gcal_event_detail":"initials"}`))
	reqInit.Header.Set("Content-Type", "application/json")
	reqInit.Header.Set("Authorization", "Bearer "+adminTok)
	respInit, _ := app.Test(reqInit)
	if respInit.StatusCode != 200 {
		t.Fatalf("expected 200 switching to initials, got %d", respInit.StatusCode)
	}
	db.First(&tenant, tenant.ID)
	evInit, _ := buildGoogleCalendarEventPayload(tenant, &ap)
	if !strings.Contains(evInit.Summary, "A.H.") || !strings.Contains(evInit.Summary, doc1.Name) || strings.Contains(evInit.Description, "CONFIDENTIAL") || strings.Contains(evInit.Description, "+254") {
		t.Fatalf("unexpected initials event: %+v", evInit)
	}

	// 4. Full detail level requires acknowledgement checkbox & logs audit entry
	reqFullBlocked := httptest.NewRequest("PATCH", "/t/"+tenant.Slug+"/admin/settings", bytes.NewBufferString(`{"gcal_event_detail":"full"}`))
	reqFullBlocked.Header.Set("Content-Type", "application/json")
	reqFullBlocked.Header.Set("Authorization", "Bearer "+adminTok)
	respFullBlocked, _ := app.Test(reqFullBlocked)
	if respFullBlocked.StatusCode != 400 {
		t.Fatalf("expected 400 switching to full without ack checkbox, got %d", respFullBlocked.StatusCode)
	}

	reqFullOK := httptest.NewRequest("PATCH", "/t/"+tenant.Slug+"/admin/settings", bytes.NewBufferString(`{"gcal_event_detail":"full","gcal_full_detail_acknowledged":true}`))
	reqFullOK.Header.Set("Content-Type", "application/json")
	reqFullOK.Header.Set("Authorization", "Bearer "+adminTok)
	respFullOK, _ := app.Test(reqFullOK)
	if respFullOK.StatusCode != 200 {
		t.Fatalf("expected 200 switching to full with ack, got %d", respFullOK.StatusCode)
	}
	var auditFull int64
	db.Model(&AuditLog{}).Where("tenant_id = ? AND action = ?", tenant.ID, "gcal_event_detail_full").Count(&auditFull)
	if auditFull != 1 {
		t.Fatalf("expected audit log gcal_event_detail_full, got %d", auditFull)
	}
	db.First(&tenant, tenant.ID)
	evFull, _ := buildGoogleCalendarEventPayload(tenant, &ap)
	if !strings.Contains(evFull.Summary, "Amina Hassan") || !strings.Contains(evFull.Description, "CONFIDENTIAL") {
		t.Fatalf("expected full event details, got %+v", evFull)
	}

	// 5. Doctor change deletes old doctor event, creates new doctor event, and patches clinic event
	prevDocAp := ap
	prevDocEvID := prevDocAp.DoctorGoogleEventID
	ap.DoctorID = &doc2.ID
	ap.Doctor = doc2.Name
	db.Save(&ap)
	if err := syncUpdatedAppointmentToGoogleCalendar(tenant, &prevDocAp, &ap); err != nil {
		t.Fatalf("doctor change sync err: %v", err)
	}
	if len(deletes) != 1 || !strings.Contains(deletes[0], prevDocEvID) {
		t.Fatalf("expected old doctor event %s deleted, got deletes=%v", prevDocEvID, deletes)
	}
	if len(posts) != 3 { // 1 new POST for doc2, while clinic event patched!
		t.Fatalf("expected 1 new POST for new doctor + patch for clinic (total posts=3), got %d", len(posts))
	}

	// 6. Cancellation deletes BOTH calendars
	deletesBefore := len(deletes)
	_ = deleteAppointmentGoogleCalendarEvents(tenant, &ap)
	if len(deletes) != deletesBefore+2 {
		t.Fatalf("expected 2 DELETEs on cancel, got %d", len(deletes)-deletesBefore)
	}

	// 7. Token failure logs cleanly and never leaks token
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	mu.Lock()
	failToken = true
	mu.Unlock()
	errTok := syncAppointmentToGoogleCalendar(tenant, &Appointment{
		ID: 999, TenantID: tenant.ID, PatientName: "FailSafe", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "15:00",
	})
	if errTok == nil {
		t.Fatalf("expected error returned on token failure")
	}
	if !strings.Contains(logBuf.String(), "[GCAL ERROR]") || strings.Contains(logBuf.String(), "clinic-refresh-token") {
		t.Fatalf("expected [GCAL ERROR] log without secret token, got: %s", logBuf.String())
	}
}

func TestDoctorCalendarViewScopeCacheAndConflictDetection(t *testing.T) {
	app, tenant, doc1, doc2, adminTok, ownTok, viewerTok := setupGoogleCalendarAndScheduleTestApp(t)

	targetDate := nowInAppLocation().AddDate(0, 0, 1).Format("2006-01-02")
	loc := getAppLocation()

	// Create one confirmed appointment (9:00-9:30) matching BookaSyncedEventID,
	// and another at 11:00-11:30 that overlaps an external Google Calendar event.
	apSelf := Appointment{
		TenantID: tenant.ID, PatientName: "Self Patient", Doctor: doc1.Name, DoctorID: &doc1.ID,
		Date: targetDate, Time: "09:00", Status: StatusConfirmed, ClinicGoogleEventID: "booka_ev_9",
	}
	apConflict := Appointment{
		TenantID: tenant.ID, PatientName: "Conflict Patient", Doctor: doc1.Name, DoctorID: &doc1.ID,
		Date: targetDate, Time: "11:00", Status: StatusConfirmed,
	}
	db.Create(&apSelf)
	db.Create(&apConflict)
	db.Create(&DoctorTimeOff{TenantID: tenant.ID, DoctorID: doc1.ID, Date: targetDate, Reason: "Lunch"})

	var (
		mu             sync.Mutex
		freeBusyCalls  int
		simulateError  bool
	)

	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(GoogleOAuthTokenResponse{AccessToken: "sched-tok", ExpiresIn: 3600})
	}))
	defer oauthSrv.Close()

	calSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if simulateError {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/freeBusy") {
			freeBusyCalls++
			s1, _ := time.ParseInLocation("2006-01-02T15:04:05", targetDate+"T11:00:00", loc)
			e1 := s1.Add(45 * time.Minute)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"calendars": map[string]interface{}{
					doc1.GoogleCalendarID: map[string]interface{}{
						"busy": []map[string]string{{"start": s1.Format(time.RFC3339), "end": e1.Format(time.RFC3339)}},
					},
					tenant.GoogleCalendarID: map[string]interface{}{
						"busy": []map[string]string{},
					},
				},
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/events") {
			// Return TWO Google events:
			// 1) Booka's own stamped event at 09:00 -> MUST BE IGNORED
			// 2) External personal event at 10:45-11:45 (with sensitive external summary!) -> MUST DETECT CONFLICT without storing title!
			sOwn, _ := time.ParseInLocation("2006-01-02T15:04:05", targetDate+"T09:00:00", loc)
			eOwn := sOwn.Add(30 * time.Minute)
			sExt, _ := time.ParseInLocation("2006-01-02T15:04:05", targetDate+"T10:45:00", loc)
			eExt := sExt.Add(60 * time.Minute)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"items": []map[string]interface{}{
					{
						"id":      "booka_ev_9",
						"summary": "Appointment #" + strconv.FormatUint(uint64(apSelf.ID), 10),
						"status":  "confirmed",
						"start":   map[string]string{"dateTime": sOwn.Format(time.RFC3339)},
						"end":     map[string]string{"dateTime": eOwn.Format(time.RFC3339)},
						"extendedProperties": map[string]interface{}{
							"private": map[string]string{"booka_appointment_id": strconv.FormatUint(uint64(apSelf.ID), 10)},
						},
					},
					{
						"id":      "ext_ev_private_99",
						"summary": "SECRET EXTERNAL MEETING TITLE",
						"status":  "confirmed",
						"start":   map[string]string{"dateTime": sExt.Format(time.RFC3339)},
						"end":     map[string]string{"dateTime": eExt.Format(time.RFC3339)},
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer calSrv.Close()

	origTokEP, origCalBase := googleOAuthTokenEndpoint, googleCalendarAPIBase
	googleOAuthTokenEndpoint = oauthSrv.URL
	googleCalendarAPIBase = calSrv.URL
	defer func() {
		googleOAuthTokenEndpoint = origTokEP
		googleCalendarAPIBase = origCalBase
	}()

	doc1IDStr := strconv.FormatUint(uint64(doc1.ID), 10)
	doc2IDStr := strconv.FormatUint(uint64(doc2.ID), 10)

	// 1. Scope enforcement: own-scope user allowed on doc1, 403 on doc2
	reqOwnOther := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/doctors/%s/calendar?from=%s&to=%s", tenant.Slug, doc2IDStr, targetDate, targetDate), nil)
	reqOwnOther.Header.Set("Authorization", "Bearer "+ownTok)
	respOwnOther, _ := app.Test(reqOwnOther)
	if respOwnOther.StatusCode != 403 {
		t.Fatalf("expected 403 for own-scope user viewing doc2 calendar, got %d", respOwnOther.StatusCode)
	}

	// 2. Range > 14 days rejected
	tooFar := nowInAppLocation().AddDate(0, 0, 20).Format("2006-01-02")
	reqRange := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/doctors/%s/calendar?from=%s&to=%s", tenant.Slug, doc1IDStr, targetDate, tooFar), nil)
	reqRange.Header.Set("Authorization", "Bearer "+adminTok)
	respRange, _ := app.Test(reqRange)
	if respRange.StatusCode != 400 {
		t.Fatalf("expected 400 for >14 day calendar range, got %d", respRange.StatusCode)
	}

	// 3. Valid fetch returns appointments, time_off, google_busy (cached 60s), and open external conflict without Booka self-conflict or event title
	urlOK := fmt.Sprintf("/t/%s/admin/doctors/%s/calendar?from=%s&to=%s", tenant.Slug, doc1IDStr, targetDate, targetDate)
	reqCal := httptest.NewRequest("GET", urlOK, nil)
	reqCal.Header.Set("Authorization", "Bearer "+ownTok)
	respCal, _ := app.Test(reqCal)
	if respCal.StatusCode != 200 {
		t.Fatalf("expected 200 doctor calendar, got %d", respCal.StatusCode)
	}
	rawBody, _ := io.ReadAll(respCal.Body)
	if strings.Contains(string(rawBody), "SECRET EXTERNAL MEETING TITLE") {
		t.Fatalf("calendar endpoint leaked external Google event title: %s", string(rawBody))
	}
	var calOut struct {
		Appointments    []Appointment               `json:"appointments"`
		TimeOff         []DoctorTimeOff             `json:"time_off"`
		GoogleBusy      []GoogleBusyBlock           `json:"google_busy"`
		GoogleBusyError string                      `json:"google_busy_error"`
		Conflicts       []DoctorCalendarConflictDTO `json:"conflicts"`
	}
	_ = json.Unmarshal(rawBody, &calOut)
	if len(calOut.Appointments) != 2 || len(calOut.TimeOff) != 1 || len(calOut.GoogleBusy) != 1 || calOut.GoogleBusyError != "" {
		t.Fatalf("unexpected calendar payload: appts=%d timeOff=%d busy=%d err=%q", len(calOut.Appointments), len(calOut.TimeOff), len(calOut.GoogleBusy), calOut.GoogleBusyError)
	}
	if len(calOut.Conflicts) != 1 || calOut.Conflicts[0].AppointmentID != apConflict.ID {
		t.Fatalf("expected exactly 1 conflict on apConflict (%d), got %+v", apConflict.ID, calOut.Conflicts)
	}

	// Verify 60s cache prevents duplicate FreeBusy HTTP calls
	fbCallsAfterFirst := freeBusyCalls
	reqCal2 := httptest.NewRequest("GET", urlOK, nil)
	reqCal2.Header.Set("Authorization", "Bearer "+adminTok)
	respCal2, _ := app.Test(reqCal2)
	if respCal2.StatusCode != 200 || freeBusyCalls != fbCallsAfterFirst {
		t.Fatalf("expected cached FreeBusy without extra calls; calls before=%d after=%d", fbCallsAfterFirst, freeBusyCalls)
	}

	// 4. Permission check on dismiss & dismiss persists across reloads
	conflictIDStr := strconv.FormatUint(uint64(calOut.Conflicts[0].ID), 10)
	reqDismissViewer := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/calendar-conflicts/"+conflictIDStr+"/dismiss", nil)
	reqDismissViewer.Header.Set("Authorization", "Bearer "+viewerTok)
	respDismissViewer, _ := app.Test(reqDismissViewer)
	if respDismissViewer.StatusCode != 403 {
		t.Fatalf("expected 403 for viewer dismissing conflict, got %d", respDismissViewer.StatusCode)
	}

	reqDismiss := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/calendar-conflicts/"+conflictIDStr+"/dismiss", nil)
	reqDismiss.Header.Set("Authorization", "Bearer "+ownTok)
	respDismiss, _ := app.Test(reqDismiss)
	if respDismiss.StatusCode != 200 {
		t.Fatalf("expected 200 dismissing conflict, got %d", respDismiss.StatusCode)
	}

	// Reload calendar -> dismissed conflict must not reappear!
	reqCal3 := httptest.NewRequest("GET", urlOK, nil)
	reqCal3.Header.Set("Authorization", "Bearer "+adminTok)
	respCal3, _ := app.Test(reqCal3)
	var calOut3 struct {
		Conflicts []DoctorCalendarConflictDTO `json:"conflicts"`
	}
	_ = json.NewDecoder(respCal3.Body).Decode(&calOut3)
	if len(calOut3.Conflicts) != 0 {
		t.Fatalf("expected 0 open conflicts after dismiss, got %+v", calOut3.Conflicts)
	}

	// 5. Google error returns google_busy_error gracefully without failing appointments/time_off
	resetGoogleBusyCache()
	mu.Lock()
	simulateError = true
	mu.Unlock()

	reqErrCal := httptest.NewRequest("GET", urlOK, nil)
	reqErrCal.Header.Set("Authorization", "Bearer "+adminTok)
	respErrCal, _ := app.Test(reqErrCal)
	if respErrCal.StatusCode != 200 {
		t.Fatalf("expected 200 even when Google errors, got %d", respErrCal.StatusCode)
	}
	var errOut struct {
		Appointments    []Appointment   `json:"appointments"`
		TimeOff         []DoctorTimeOff `json:"time_off"`
		GoogleBusyError string          `json:"google_busy_error"`
	}
	_ = json.NewDecoder(respErrCal.Body).Decode(&errOut)
	if len(errOut.Appointments) != 2 || len(errOut.TimeOff) != 1 || errOut.GoogleBusyError == "" {
		t.Fatalf("expected graceful google_busy_error with appointments intact, got %+v", errOut)
	}
}
