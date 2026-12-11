package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

type mockTemplateSender struct {
	canSend bool
	failErr error
	calls   int32
	lastTxt string
}

func (m *mockTemplateSender) CanSendTemplate(_ Tenant, _, _ string) bool {
	return m.canSend
}

func (m *mockTemplateSender) SendTemplate(_ Tenant, ap *Appointment, tpl NotificationTemplate, vars []string) (string, error) {
	atomic.AddInt32(&m.calls, 1)
	if m.failErr != nil {
		return "", m.failErr
	}
	m.lastTxt = renderNotificationTemplateBody(tpl.Body, vars)
	return fmt.Sprintf("wamid.%d", ap.ID), nil
}

type mockSMSProvider struct {
	configured bool
	failErr    error
	calls      int32
}

func (m *mockSMSProvider) IsConfigured(_ Tenant) bool {
	return m.configured
}

func (m *mockSMSProvider) SendSMS(_ Tenant, _ string, _ string) (string, error) {
	atomic.AddInt32(&m.calls, 1)
	if m.failErr != nil {
		return "", m.failErr
	}
	return "sms-ref-1", nil
}

func TestNotificationIdempotencyPrivacyAndNoDirectSends(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	tenantID := setupTestDB(t)

	var logBuf bytes.Buffer
	origLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origLog)

	var directChatwootCalls int32
	cwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&directChatwootCalls, 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":9001}`))
	}))
	defer cwSrv.Close()

	db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]interface{}{
		"name":               "Kilimani Clinic",
		"phone":              "+254700111222",
		"chatwoot_enabled":   true,
		"chatwoot_base_url":  cwSrv.URL,
		"chatwoot_api_token": mustEncryptSecret("cw_tok_mock"),
		"chatwoot_account_id": 10,
		"chatwoot_inbox_id":  20,
	})
	var tenant Tenant
	db.First(&tenant, tenantID)

	convID := 505
	nowUTC := time.Now().UTC()
	recentIn := nowUTC.Add(-2 * time.Hour)
	db.Create(&ChatSession{
		SessionID: fmt.Sprintf("cw-%d-%d", tenantID, convID), TenantID: tenantID,
		ChatwootConversationID: convID, LastInboundAt: &recentIn, PreferredLanguage: "en",
	})

	doc := Doctor{TenantID: tenantID, Name: "Dr. Notif", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc)
	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")

	// Medical reason must NEVER appear in rendered message or logs
	ap := Appointment{
		TenantID: tenantID, PatientName: "Secret Patient Name", PatientPhone: "+254712345890",
		Doctor: doc.Name, DoctorID: &doc.ID, Date: targetDate, Time: "11:00",
		Reason: "HIV screening & confidential dermatology", Status: StatusConfirmed, Version: 1,
		ChatwootConversationID: &convID,
	}
	db.Create(&ap)

	// Force daytime EAT for immediate dispatch in worker
	loc := getAppLocation()
	noonEAT := time.Date(2026, 12, 10, 12, 0, 0, 0, loc).UTC()
	notifWorkerNowFunc = func() time.Time { return noonEAT }
	defer func() { notifWorkerNowFunc = func() time.Time { return time.Now().UTC() } }()

	// Update via updateAppointment -> MUST enqueue Notification rather than calling Chatwoot directly synchronously
	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	admin := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware)
	admin.Put("/appointments/:id", updateAppointment)
	admin.Get("/notifications", requirePermission(PermNotificationsSend), listNotificationsHandler)
	admin.Get("/appointments/:id/notifications", requirePermission(PermAppointmentsView), listAppointmentNotificationsHandler)
	admin.Get("/notification-templates", requirePermission(PermSettingsManage), listNotificationTemplatesHandler)
	admin.Patch("/notification-templates/:id", requirePermission(PermSettingsManage), updateNotificationTemplateHandler)

	adminUser := User{Email: "nadmin@c.test", Role: RoleTenantAdmin, Status: "active", TokenVersion: 1, TenantID: tenantID}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenantID, RoleTenantAdmin, 1)

	updBody := `{"time":"11:30"}`
	uReq := httptest.NewRequest("PUT", fmt.Sprintf("/t/%s/admin/appointments/%d", tenant.Slug, ap.ID), strings.NewReader(updBody))
	uReq.Header.Set("Content-Type", "application/json")
	uReq.Header.Set("Authorization", "Bearer "+adminTok)
	uResp, _ := app.Test(uReq, 5000)
	if uResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 rescheduling via updateAppointment, got %d", uResp.StatusCode)
	}

	// Old direct-send goroutine path is gone: 0 HTTP calls until worker runs!
	if atomic.LoadInt32(&directChatwootCalls) != 0 {
		t.Fatalf("expected 0 direct Chatwoot HTTP calls before notification worker, got %d", directChatwootCalls)
	}

	// Double-trigger same event version -> idempotent (single row!)
	db.First(&ap, ap.ID)
	notifyAppointmentEvent(tenant, &ap, EventAppointmentRescheduled, NotificationParams{})
	notifyAppointmentEvent(tenant, &ap, EventAppointmentRescheduled, NotificationParams{})
	var cnt int64
	db.Model(&Notification{}).Where("appointment_id = ? AND event_type = ?", ap.ID, EventAppointmentRescheduled).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("expected exactly 1 idempotent notification row, got %d", cnt)
	}

	// Verify rendered message has ZERO medical reason
	var notifRow Notification
	db.Where("appointment_id = ? AND event_type = ?", ap.ID, EventAppointmentRescheduled).First(&notifRow)
	var vars []string
	_ = json.Unmarshal([]byte(notifRow.RenderedVarsJSON), &vars)
	tpl := loadNotificationTemplate(tenantID, EventAppointmentRescheduled, "en")
	rendered := renderNotificationTemplateBody(tpl.Body, vars)
	if strings.Contains(strings.ToLower(rendered), "hiv") || strings.Contains(strings.ToLower(rendered), "confidential") {
		t.Fatalf("rendered message leaked medical reason: %q", rendered)
	}

	// Run worker -> dispatches once
	processNotificationQueue(noonEAT)
	if atomic.LoadInt32(&directChatwootCalls) != 1 {
		t.Fatalf("expected 1 Chatwoot dispatch after worker, got %d", directChatwootCalls)
	}

	// Logs must NEVER contain patient name, full phone, or message body
	logs := logBuf.String()
	for _, forbidden := range []string{"Secret Patient Name", "+254712345890", "254712345890", "HIV screening", "moved to"} {
		if strings.Contains(logs, forbidden) {
			t.Fatalf("sensitive data %q leaked into logs: %s", forbidden, logs)
		}
	}
	if !strings.Contains(logs, "890") {
		t.Fatalf("expected masked last-3 digits in log, got %s", logs)
	}

	// Permission matrix: viewer/receptionist without notifications.send denied /admin/notifications
	rec := User{Email: "nrec@c.test", Role: RoleStaff, Status: "active", TokenVersion: 1, TenantID: tenantID}
	db.Create(&rec)
	_ = assignUserPermissions(db, rec.ID, PermissionPresets["receptionist"])
	recTok, _ := createTenantJWTToken(rec.ID, rec.Email, tenantID, RoleStaff, 1)

	nForbReq := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/notifications", tenant.Slug), nil)
	nForbReq.Header.Set("Authorization", "Bearer "+recTok)
	nForbResp, _ := app.Test(nForbReq, 5000)
	if nForbResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on GET /admin/notifications without notifications.send, got %d", nForbResp.StatusCode)
	}

	// Reminders worker also logs via Notification service cleanly without duplicates
	db.Model(&Appointment{}).Where("id = ?", ap.ID).Updates(map[string]interface{}{
		"date": nowInAppLocation().Add(22 * time.Hour).Format("2006-01-02"),
		"time": nowInAppLocation().Add(22 * time.Hour).Format("15:04"),
	})
	processPendingAppointmentReminders()
	processPendingAppointmentReminders()
	var remCnt int64
	db.Model(&Notification{}).Where("appointment_id = ? AND event_type = ?", ap.ID, EventAppointmentReminder24h).Count(&remCnt)
	if remCnt != 1 {
		t.Fatalf("expected 1 idempotent 24h reminder notification row, got %d", remCnt)
	}
}

func TestChannelMatrixOptOutQuietHoursRetriesAndSuspendedBilling(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("BILLING_ENABLED", "true")
	tenantID := setupTestDB(t)

	var tenant Tenant
	db.First(&tenant, tenantID)
	targetDate := nowInAppLocation().AddDate(0, 0, 4).Format("2006-01-02")

	// Daytime EAT for enqueueing
	loc := getAppLocation()
	dayEAT := time.Date(2026, 12, 10, 14, 0, 0, 0, loc).UTC()
	quietEAT := time.Date(2026, 12, 10, 22, 30, 0, 0, loc).UTC()
	notifWorkerNowFunc = func() time.Time { return dayEAT }
	defer func() {
		notifWorkerNowFunc = func() time.Time { return time.Now().UTC() }
		whatsAppTemplateSender = &metaAndChatwootTemplateSender{}
		smsProvider = &noopSMSProvider{}
	}()

	// 1. Channel fallback matrix: whatsapp_template -> sms -> unreachable
	tplSender := &mockTemplateSender{canSend: true}
	whatsAppTemplateSender = tplSender
	apTpl := Appointment{TenantID: tenantID, PatientName: "Tpl P", PatientPhone: "+254700000111", Doctor: "Dr. A", Date: targetDate, Time: "10:00", Status: StatusConfirmed, Version: 1}
	db.Create(&apTpl)
	nTpl := notifyAppointmentEvent(tenant, &apTpl, EventAppointmentConfirmed, NotificationParams{})
	if nTpl.Channel != NotifChannelWhatsAppTemplate || nTpl.Status != NotifStatusQueued {
		t.Fatalf("expected whatsapp_template queued, got channel=%s status=%s", nTpl.Channel, nTpl.Status)
	}

	tplSender.canSend = false
	smsMock := &mockSMSProvider{configured: true}
	smsProvider = smsMock
	apSMS := Appointment{TenantID: tenantID, PatientName: "SMS P", PatientPhone: "+254700000222", Doctor: "Dr. A", Date: targetDate, Time: "10:30", Status: StatusConfirmed, Version: 1}
	db.Create(&apSMS)
	nSMS := notifyAppointmentEvent(tenant, &apSMS, EventAppointmentConfirmed, NotificationParams{})
	if nSMS.Channel != NotifChannelSMS || nSMS.Status != NotifStatusQueued {
		t.Fatalf("expected sms queued fallback, got channel=%s status=%s", nSMS.Channel, nSMS.Status)
	}

	smsMock.configured = false
	apNone := Appointment{TenantID: tenantID, PatientName: "None P", Doctor: "Dr. A", Date: targetDate, Time: "11:00", Status: StatusConfirmed, Version: 1}
	db.Create(&apNone)
	nNone := notifyAppointmentEvent(tenant, &apNone, EventAppointmentConfirmed, NotificationParams{})
	if nNone.Status != NotifStatusUnreachable || nNone.Channel != NotifChannelNone {
		t.Fatalf("expected unreachable when no channel exists, got channel=%s status=%s", nNone.Channel, nNone.Status)
	}

	// 2. Opt-out via STOP / ACHA
	if !handleInboundNotificationOptOut(tenantID, "+254700000333", "acha") {
		t.Fatalf("expected ACHA to trigger opt-out")
	}
	tplSender.canSend = true
	apOpt := Appointment{TenantID: tenantID, PatientName: "OptOut P", PatientPhone: "0700000333", Doctor: "Dr. A", Date: targetDate, Time: "11:30", Status: StatusConfirmed, Version: 1}
	db.Create(&apOpt)
	nOpt := notifyAppointmentEvent(tenant, &apOpt, EventAppointmentConfirmed, NotificationParams{})
	if nOpt.Status != NotifStatusOptedOut {
		t.Fatalf("expected opted_out status, got %s", nOpt.Status)
	}

	// 3. Quiet hours (22:30 EAT): non-urgent queued until 07:00 EAT; doctor_unavailable runs immediately
	notifWorkerNowFunc = func() time.Time { return quietEAT }
	apQuiet := Appointment{TenantID: tenantID, PatientName: "Quiet P", PatientPhone: "+254700000444", Doctor: "Dr. A", Date: targetDate, Time: "12:00", Status: StatusConfirmed, Version: 1}
	db.Create(&apQuiet)
	nQuiet := notifyAppointmentEvent(tenant, &apQuiet, EventAppointmentConfirmed, NotificationParams{})
	if nQuiet.NextAttemptAt == nil || nQuiet.NextAttemptAt.In(loc).Hour() != 7 {
		t.Fatalf("expected non-urgent quiet-hours notification scheduled at 07:00 EAT, got %v", nQuiet.NextAttemptAt)
	}
	nUrgent := notifyAppointmentEvent(tenant, &apQuiet, EventDoctorUnavailable, NotificationParams{})
	if !nUrgent.Urgent || (nUrgent.NextAttemptAt != nil && nUrgent.NextAttemptAt.After(quietEAT)) {
		t.Fatalf("expected doctor_unavailable to send immediately during quiet hours, got urgent=%v next=%v", nUrgent.Urgent, nUrgent.NextAttemptAt)
	}

	// 4. Retries + backoff vs permanent failure
	notifWorkerNowFunc = func() time.Time { return dayEAT }
	tplSender.failErr = errors.New("temporary 503")
	// Clear prior queued items to isolate retry test
	db.Where("1 = 1").Delete(&Notification{})
	db.Create(&Subscription{TenantID: tenantID, Plan: "starter", Status: SubStatusActive, PeriodStart: dayEAT, PeriodEnd: dayEAT.AddDate(0, 1, 0)})
	_, _ = GrantCreditsTx(db, tenantID, LotSourcePack, 10, dayEAT.AddDate(1, 0, 0), "test:notif_active", "test", "pack")

	nRetry := notifyAppointmentEvent(tenant, &apTpl, EventAppointmentConfirmed, NotificationParams{IdempotencyKey: "retry-case"})
	processNotificationQueue(dayEAT)
	db.First(nRetry, nRetry.ID)
	if nRetry.Status != NotifStatusQueued || nRetry.Attempts != 1 || nRetry.NextAttemptAt == nil {
		t.Fatalf("expected attempt 1 transient backoff queued, got %+v", nRetry)
	}
	processNotificationQueue(dayEAT.Add(2 * time.Minute))
	processNotificationQueue(dayEAT.Add(10 * time.Minute))
	db.First(nRetry, nRetry.ID)
	if nRetry.Status != NotifStatusFailed || nRetry.Attempts != 3 {
		t.Fatalf("expected failed after 3 attempts, got status=%s attempts=%d", nRetry.Status, nRetry.Attempts)
	}

	// Permanent failure fails on attempt 1 immediately
	tplSender.failErr = &permanentNotificationError{code: "INVALID_TEMPLATE", msg: "bad template"}
	nPerm := notifyAppointmentEvent(tenant, &apTpl, EventAppointmentConfirmed, NotificationParams{IdempotencyKey: "perm-case"})
	processNotificationQueue(dayEAT)
	db.First(nPerm, nPerm.ID)
	if nPerm.Status != NotifStatusFailed || nPerm.Attempts != 1 || nPerm.ErrorCode != "INVALID_TEMPLATE" {
		t.Fatalf("expected immediate permanent fail on attempt 1, got %+v", nPerm)
	}

	// 5. Suspended tenant skips queued items as skipped_billing and never sends them
	tplSender.failErr = nil
	atomic.StoreInt32(&tplSender.calls, 0)
	nSusp := notifyAppointmentEvent(tenant, &apTpl, EventAppointmentConfirmed, NotificationParams{IdempotencyKey: "susp-case"})
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Update("status", SubStatusSuspended)
	processNotificationQueue(dayEAT)
	db.First(nSusp, nSusp.ID)
	if nSusp.Status != NotifStatusSkippedBilling || atomic.LoadInt32(&tplSender.calls) != 0 {
		t.Fatalf("expected skipped_billing with 0 provider calls, got status=%s calls=%d", nSusp.Status, tplSender.calls)
	}

	// Verify thread-safe single send under concurrent workers
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Update("status", SubStatusActive)
	nConc := notifyAppointmentEvent(tenant, &apTpl, EventAppointmentConfirmed, NotificationParams{IdempotencyKey: "conc-case"})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			processNotificationQueue(dayEAT)
		}()
	}
	wg.Wait()
	db.First(nConc, nConc.ID)
	if nConc.Status != NotifStatusSent || atomic.LoadInt32(&tplSender.calls) != 1 {
		t.Fatalf("expected exactly 1 sent across concurrent workers, got status=%s calls=%d", nConc.Status, tplSender.calls)
	}
}
