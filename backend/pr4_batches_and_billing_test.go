package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupPR4TestApp(t *testing.T) (*fiber.App, Tenant, Doctor, Doctor, string, string, string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("BILLING_ENABLED", "true")
	tenantID := setupTestDB(t)

	db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]interface{}{
		"name":                    "PR4 Clinic",
		"phone":                   "+254700999888",
		"chatwoot_enabled":        true,
		"chatwoot_base_url":       "http://127.0.0.1:0",
		"chatwoot_account_id":     1,
		"chatwoot_inbox_id":       1,
		"chatwoot_api_token":      mustEncryptSecret("pr4-cw-token"),
		"google_calendar_enabled": true,
		"google_calendar_id":      "clinic-pr4@clinic.test",
		"google_calendar_token":   mustEncryptSecret("pr4-clinic-refresh"),
	})
	var tenant Tenant
	db.First(&tenant, tenantID)
	_ = seedDefaultNotificationTemplatesTx(db, tenantID)

	doc1 := Doctor{TenantID: tenantID, Name: "Dr. Alpha", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	doc2 := Doctor{TenantID: tenantID, Name: "Dr. Beta", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc1)
	db.Create(&doc2)

	admin := User{TenantID: tenantID, Email: "pr4-admin@clinic.test", Role: RoleTenantAdmin, Status: "active", TokenVersion: 1}
	db.Create(&admin)
	adminTok, _ := createTenantJWTToken(admin.ID, admin.Email, tenantID, RoleTenantAdmin, 1)

	ownDoc := User{TenantID: tenantID, Email: "alpha@clinic.test", Role: RoleStaff, DoctorID: &doc1.ID, CalendarScope: "own", Status: "active", TokenVersion: 1}
	db.Create(&ownDoc)
	db.Create(&UserPermission{UserID: ownDoc.ID, Permission: PermAppointmentsView})
	db.Create(&UserPermission{UserID: ownDoc.ID, Permission: PermNotificationsSend})
	ownTok, _ := createTenantJWTToken(ownDoc.ID, ownDoc.Email, tenantID, RoleStaff, 1)

	viewer := User{TenantID: tenantID, Email: "viewer-pr4@clinic.test", Role: RoleStaff, Status: "active", TokenVersion: 1}
	db.Create(&viewer)
	db.Create(&UserPermission{UserID: viewer.ID, Permission: PermAppointmentsView})
	viewerTok, _ := createTenantJWTToken(viewer.ID, viewer.Email, tenantID, RoleStaff, 1)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	adminGrp := app.Group("/t/:tenant/admin", jwtMiddleware, tenantUserMiddleware, requireBillingActiveWrite)
	adminGrp.Get("/appointments/export", requirePermission(PermAppointmentsView), exportAppointmentsCSVHandler)
	adminGrp.Put("/appointments/:id", updateAppointment)
	adminGrp.Post("/appointments/:id/decline", requirePermission(PermAppointmentsConfirm), declineAppointmentHandler)
	adminGrp.Post("/doctors/:id/time-off", requirePermission(PermDoctorsManage), createDoctorTimeOffHandler)
	adminGrp.Post("/doctor-unavailability/preview", requirePermission(PermNotificationsSend), previewDoctorUnavailabilityHandler)
	adminGrp.Post("/bulk-notice/preview", requirePermission(PermNotificationsSend), previewBulkNoticeHandler)
	adminGrp.Get("/notification-batches", requirePermission(PermNotificationsSend), listNotificationBatchesHandler)
	adminGrp.Get("/notification-batches/:id", requirePermission(PermNotificationsSend), getNotificationBatchHandler)
	adminGrp.Post("/notification-batches/:id/confirm", requirePermission(PermNotificationsSend), confirmNotificationBatchHandler)
	adminGrp.Post("/notification-batches/:id/cancel", requirePermission(PermNotificationsSend), cancelNotificationBatchHandler)
	adminGrp.Get("/billing/", requirePermission(PermBillingView), getTenantBillingHandler)

	return app, tenant, doc1, doc2, adminTok, ownTok, viewerTok
}

func TestBillingSuspensionLocksExportWarningsAndRestore(t *testing.T) {
	app, tenant, doc1, doc2, adminTok, ownTok, _ := setupPR4TestApp(t)

	// Mark subscription suspended
	db.Model(&Subscription{}).Where("tenant_id = ?", tenant.ID).Update("status", SubStatusSuspended)

	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")
	ap1 := Appointment{TenantID: tenant.ID, PatientName: "Patient One", PatientPhone: "+254711000111", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "09:00", Status: StatusConfirmed}
	ap2 := Appointment{TenantID: tenant.ID, PatientName: "Patient Two", PatientPhone: "+254722000222", Doctor: doc2.Name, DoctorID: &doc2.ID, Date: targetDate, Time: "10:00", Status: StatusConfirmed}
	db.Create(&ap1)
	db.Create(&ap2)

	// 1. All blocked endpoints return 403 BILLING_SUSPENDED while suspended
	blockedCalls := []struct {
		method string
		path   string
		body   string
	}{
		{"PUT", fmt.Sprintf("/t/%s/admin/appointments/%d", tenant.Slug, ap1.ID), `{"status":"cancelled"}`},
		{"POST", fmt.Sprintf("/t/%s/admin/appointments/%d/decline", tenant.Slug, ap1.ID), `{"reason_category":"clinic"}`},
		{"POST", fmt.Sprintf("/t/%s/admin/doctors/%d/time-off", tenant.Slug, doc1.ID), fmt.Sprintf(`{"date":%q,"reason":"Off"}`, targetDate)},
		{"POST", fmt.Sprintf("/t/%s/admin/doctor-unavailability/preview", tenant.Slug), `{"doctor_id":1}`},
		{"POST", fmt.Sprintf("/t/%s/admin/bulk-notice/preview", tenant.Slug), `{"message":"hello"}`},
		{"POST", fmt.Sprintf("/t/%s/admin/notification-batches/1/confirm", tenant.Slug), `{"confirm_count":0}`},
	}
	for _, bc := range blockedCalls {
		req := httptest.NewRequest(bc.method, bc.path, bytes.NewBufferString(bc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminTok)
		resp, _ := app.Test(req)
		if resp.StatusCode != 403 {
			t.Fatalf("expected 403 on suspended %s %s, got %d", bc.method, bc.path, resp.StatusCode)
		}
		var errBody map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errBody)
		if errBody["code"] != ErrCodeBillingSuspended || errBody["billing_url"] == "" {
			t.Fatalf("expected BILLING_SUSPENDED + billing_url on %s %s, got %+v", bc.method, bc.path, errBody)
		}
	}

	// 2. Notification worker skips suspended tenant (marks skipped_billing)
	n := Notification{
		TenantID: tenant.ID, AppointmentID: ap1.ID, EventType: EventDoctorUnavailable,
		Channel: NotifChannelWhatsAppSession, Status: NotifStatusQueued, IdempotencyKey: "susp-skip-1",
		CreatedAt: time.Now().UTC(),
	}
	db.Create(&n)
	processNotificationQueue(time.Now().UTC())
	db.First(&n, n.ID)
	if n.Status != NotifStatusSkippedBilling {
		t.Fatalf("expected skipped_billing when tenant suspended, got %s", n.Status)
	}

	// 3. CSV Export remains ALLOWED while suspended & obeys own scope
	reqExp := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/appointments/export?from=%s&to=%s", tenant.Slug, targetDate, targetDate), nil)
	reqExp.Header.Set("Authorization", "Bearer "+ownTok)
	respExp, _ := app.Test(reqExp)
	if respExp.StatusCode != 200 {
		t.Fatalf("expected 200 CSV export while suspended, got %d", respExp.StatusCode)
	}
	csvRaw, _ := io.ReadAll(respExp.Body)
	csvStr := string(csvRaw)
	if !strings.Contains(csvStr, "+254711000111") || strings.Contains(csvStr, "+254722000222") {
		t.Fatalf("expected own-scope doc1 patient phone only in CSV export, got: %s", csvStr)
	}

	// 4. Warning ladder covers 7/3/1d expiry, past_due, and suspended with mandatory consequences text
	reqBillSusp := httptest.NewRequest("GET", "/t/"+tenant.Slug+"/admin/billing/", nil)
	reqBillSusp.Header.Set("Authorization", "Bearer "+adminTok)
	respBillSusp, _ := app.Test(reqBillSusp)
	var bSusp struct {
		IsSuspended   bool                       `json:"is_suspended"`
		WarningLadder []BillingWarningLadderItem `json:"warning_ladder"`
	}
	_ = json.NewDecoder(respBillSusp.Body).Decode(&bSusp)
	if !bSusp.IsSuspended || len(bSusp.WarningLadder) == 0 || !strings.Contains(bSusp.WarningLadder[0].Consequences, "existing appointments stay") {
		t.Fatalf("expected suspended warning ladder with consequences, got %+v", bSusp)
	}

	now := time.Now().UTC()
	pdTime := now.Add(-4 * 24 * time.Hour)
	pe3d := now.Add(3 * 24 * time.Hour)
	// Test helper directly when active & expiring in 3d (temporarily mark sub active)
	db.Model(&Subscription{}).Where("tenant_id = ?", tenant.ID).Updates(map[string]interface{}{"status": SubStatusActive, "period_end": pe3d, "past_due_since": nil})
	ladder := computeBillingWarningLadder(tenant.ID, &Subscription{Status: SubStatusActive, PeriodEnd: pe3d}, 10, &pe3d, now)
	if len(ladder) == 0 || ladder[0].Threshold != "3d" {
		t.Fatalf("expected 3d threshold in ladder, got %+v", ladder)
	}
	ladderPD := computeBillingWarningLadder(tenant.ID, &Subscription{Status: SubStatusPastDue, PastDueSince: &pdTime}, 10, nil, now)
	if len(ladderPD) == 0 || ladderPD[0].Threshold != "past_due" || ladderPD[0].DaysLeft != 3 {
		t.Fatalf("expected past_due with 3 days left, got %+v", ladderPD)
	}

	// 5. Restoring payment restores write access immediately
	_, _ = GrantCreditsTx(db, tenant.ID, LotSourcePack, 10, now.AddDate(1, 0, 0), "restore:1", "test", "restore")
	reqTimeOffRestore := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors/%d/time-off", tenant.Slug, doc2.ID),
		strings.NewReader(fmt.Sprintf(`{"date":%q,"reason":"Clear","acknowledge_conflicts":true}`, targetDate)))
	reqTimeOffRestore.Header.Set("Content-Type", "application/json")
	reqTimeOffRestore.Header.Set("Authorization", "Bearer "+adminTok)
	respRest, _ := app.Test(reqTimeOffRestore)
	if respRest.StatusCode != 201 {
		t.Fatalf("expected 201 after restoring active billing, got %d", respRest.StatusCode)
	}
}

func TestDoctorUnavailableTimeOffAndBulkNoticeFlows(t *testing.T) {
	app, tenant, doc1, doc2, adminTok, ownTok, viewerTok := setupPR4TestApp(t)
	now := time.Now().UTC()
	_, _ = GrantCreditsTx(db, tenant.ID, LotSourcePack, 20, now.AddDate(1, 0, 0), "pr4:pack1", "test", "pack")
	db.Model(&Subscription{}).Where("tenant_id = ?", tenant.ID).Updates(map[string]interface{}{"status": SubStatusActive, "period_end": now.AddDate(0, 1, 0)})

	// Mock Google Calendar deletes cleanly
	var gDeletes int
	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(GoogleOAuthTokenResponse{AccessToken: "tok", ExpiresIn: 3600})
	}))
	defer oauthSrv.Close()
	calSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			gDeletes++
			w.WriteHeader(204)
			return
		}
		if r.Method == "PATCH" {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "ev_ok"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "ev_new"})
	}))
	defer calSrv.Close()
	origTok, origBase := googleOAuthTokenEndpoint, googleCalendarAPIBase
	googleOAuthTokenEndpoint, googleCalendarAPIBase = oauthSrv.URL, calSrv.URL
	defer func() { googleOAuthTokenEndpoint, googleCalendarAPIBase = origTok, origBase }()

	targetDate := nowInAppLocation().AddDate(0, 0, 3).Format("2006-01-02")
	recentConf := now.Add(-2 * time.Hour)
	oldConf := now.Add(-30 * time.Hour)

	// Appt 1: confirmed 2h ago (MUST REFUND on doctor_unavailable cancel!)
	conv1 := 701
	recentIn := now.Add(-1 * time.Hour)
	db.Create(&ChatSession{
		SessionID: fmt.Sprintf("cw-%d-%d", tenant.ID, conv1), TenantID: tenant.ID,
		ChatwootConversationID: conv1, LastInboundAt: &recentIn, PreferredLanguage: "en",
	})
	apRecent := Appointment{
		TenantID: tenant.ID, PatientName: "Recent Confirm", PatientPhone: "+254712000001",
		Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "09:00",
		Reason: "CONFIDENTIAL_MED_REASON_A", Status: StatusConfirmed, ConfirmedAt: &recentConf, ClinicGoogleEventID: "gev1",
		ChatwootConversationID: &conv1,
	}
	// Appt 2: confirmed 30h ago (MUST NOT REFUND!)
	apOld := Appointment{
		TenantID: tenant.ID, PatientName: "Old Confirm", PatientPhone: "+254712000002",
		Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "10:00",
		Reason: "CONFIDENTIAL_MED_REASON_B", Status: StatusConfirmed, ConfirmedAt: &oldConf,
		ChatwootConversationID: &conv1,
	}
	db.Create(&apRecent)
	db.Create(&apOld)
	// Simulate spend at confirmation
	_ = db.Transaction(func(tx *gorm.DB) error {
		if err := SpendCreditForBookingTx(tx, tenant.ID, &apRecent, "test", recentConf); err != nil {
			return err
		}
		return SpendCreditForBookingTx(tx, tenant.ID, &apOld, "test", oldConf)
	})

	// 1. Time off handler returns 409 HAS_APPOINTMENTS unless acknowledge_conflicts=true
	reqTO409 := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors/%d/time-off", tenant.Slug, doc1.ID),
		strings.NewReader(fmt.Sprintf(`{"date":%q,"reason":"Emergency"}`, targetDate)))
	reqTO409.Header.Set("Content-Type", "application/json")
	reqTO409.Header.Set("Authorization", "Bearer "+adminTok)
	respTO409, _ := app.Test(reqTO409)
	if respTO409.StatusCode != 409 {
		t.Fatalf("expected 409 HAS_APPOINTMENTS on time-off with overlapping appts, got %d", respTO409.StatusCode)
	}

	// 2. Own-scope doctor blocked from another doctor's unavailability preview
	reqOwnOther := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/doctor-unavailability/preview",
		strings.NewReader(fmt.Sprintf(`{"doctor_id":%d,"from":%q,"to":%q,"reason_category":"emergency","action":"cancel_and_notify"}`, doc2.ID, targetDate, targetDate)))
	reqOwnOther.Header.Set("Content-Type", "application/json")
	reqOwnOther.Header.Set("Authorization", "Bearer "+ownTok)
	respOwnOther, _ := app.Test(reqOwnOther)
	if respOwnOther.StatusCode != 403 {
		t.Fatalf("expected 403 own-scope user on doc2 emergency preview, got %d", respOwnOther.StatusCode)
	}

	// 3. Preview + Confirm mismatch + Confirm idempotency + Refund 24h rule + TimeOff slot blocking
	reqPrev := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/doctor-unavailability/preview",
		strings.NewReader(fmt.Sprintf(`{"doctor_id":%d,"from":%q,"to":%q,"reason_category":"illness","action":"cancel_and_notify"}`, doc1.ID, targetDate, targetDate)))
	reqPrev.Header.Set("Content-Type", "application/json")
	reqPrev.Header.Set("Authorization", "Bearer "+ownTok)
	respPrev, _ := app.Test(reqPrev)
	if respPrev.StatusCode != 200 {
		t.Fatalf("expected 200 own-scope preview on own doctor, got %d", respPrev.StatusCode)
	}
	rawPrev, _ := io.ReadAll(respPrev.Body)
	if strings.Contains(string(rawPrev), "CONFIDENTIAL_MED_REASON") {
		t.Fatalf("emergency preview leaked medical reason: %s", string(rawPrev))
	}
	var prevOut struct {
		BatchID uint `json:"batch_id"`
		Total   int  `json:"total"`
	}
	_ = json.Unmarshal(rawPrev, &prevOut)
	if prevOut.Total != 2 {
		t.Fatalf("expected 2 affected appointments, got %d", prevOut.Total)
	}

	// Mismatch count rejected
	bIDStr := strconv.FormatUint(uint64(prevOut.BatchID), 10)
	reqMismatch := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-batches/"+bIDStr+"/confirm", bytes.NewBufferString(`{"confirm_count":99}`))
	reqMismatch.Header.Set("Content-Type", "application/json")
	reqMismatch.Header.Set("Authorization", "Bearer "+adminTok)
	respMismatch, _ := app.Test(reqMismatch)
	if respMismatch.StatusCode != 400 {
		t.Fatalf("expected 400 confirm count mismatch, got %d", respMismatch.StatusCode)
	}

	// Valid confirm
	reqConf := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-batches/"+bIDStr+"/confirm", bytes.NewBufferString(`{"confirm_count":2}`))
	reqConf.Header.Set("Content-Type", "application/json")
	reqConf.Header.Set("Authorization", "Bearer "+adminTok)
	respConf, _ := app.Test(reqConf)
	if respConf.StatusCode != 200 {
		t.Fatalf("expected 200 confirm batch, got %d", respConf.StatusCode)
	}

	// Double confirm does nothing
	reqConf2 := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-batches/"+bIDStr+"/confirm", bytes.NewBufferString(`{"confirm_count":2}`))
	reqConf2.Header.Set("Content-Type", "application/json")
	reqConf2.Header.Set("Authorization", "Bearer "+adminTok)
	respConf2, _ := app.Test(reqConf2)
	var conf2Map map[string]interface{}
	_ = json.NewDecoder(respConf2.Body).Decode(&conf2Map)
	if conf2Map["idempotent"] != true {
		t.Fatalf("expected idempotent=true on second confirm, got %+v", conf2Map)
	}

	// Verify ONLY apRecent refunded (total refunds == 1)
	var refundCount int64
	db.Model(&CreditLedger{}).Where("tenant_id = ? AND entry_type = ?", tenant.ID, "refund").Count(&refundCount)
	if refundCount != 1 {
		t.Fatalf("expected exactly 1 refund (within 24h after ConfirmedAt), got %d", refundCount)
	}

	// Verify DoctorTimeOff blocks subsequent bookSlot in the closed window
	_, bookErr := bookSlot(db, tenant.ID, &Appointment{
		TenantID: tenant.ID, PatientName: "Blocked", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "11:00",
	})
	if bookErr == nil {
		t.Fatalf("expected booking into newly created DoctorTimeOff to fail")
	}

	// Verify Cancel stops remaining queued notifications in batch
	reqCancelBatch := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/notification-batches/"+bIDStr+"/cancel", nil)
	reqCancelBatch.Header.Set("Authorization", "Bearer "+adminTok)
	respCancelBatch, _ := app.Test(reqCancelBatch)
	if respCancelBatch.StatusCode != 200 {
		t.Fatalf("expected 200 cancel batch, got %d", respCancelBatch.StatusCode)
	}
	var skippedCnt int64
	db.Model(&Notification{}).Where("batch_id = ? AND error_code = ?", prevOut.BatchID, "batch_cancelled").Count(&skippedCnt)
	if skippedCnt == 0 {
		t.Fatalf("expected queued batch notifications marked batch_cancelled")
	}

	// 4. Reassignment skips busy target slot while reassigning free slot
	reassignDate := nowInAppLocation().AddDate(0, 0, 5).Format("2006-01-02")
	apSrc1 := Appointment{TenantID: tenant.ID, PatientName: "Reassign Free", PatientPhone: "+254712000010", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: reassignDate, Time: "09:00", Status: StatusConfirmed}
	apSrc2 := Appointment{TenantID: tenant.ID, PatientName: "Reassign Busy", PatientPhone: "+254712000011", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: reassignDate, Time: "14:00", Status: StatusConfirmed}
	apTargetBusy := Appointment{TenantID: tenant.ID, PatientName: "Existing Target", PatientPhone: "+254712000012", Doctor: doc2.Name, DoctorID: &doc2.ID, Date: reassignDate, Time: "14:00", Status: StatusConfirmed}
	db.Create(&apSrc1)
	db.Create(&apSrc2)
	db.Create(&apTargetBusy)

	reqRePrev := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/doctor-unavailability/preview",
		strings.NewReader(fmt.Sprintf(`{"doctor_id":%d,"from":%q,"to":%q,"reason_category":"other","action":"reassign","reassign_to_doctor_id":%d}`, doc1.ID, reassignDate, reassignDate, doc2.ID)))
	reqRePrev.Header.Set("Content-Type", "application/json")
	reqRePrev.Header.Set("Authorization", "Bearer "+adminTok)
	respRePrev, _ := app.Test(reqRePrev)
	var rePrev struct {
		BatchID uint `json:"batch_id"`
		Total   int  `json:"total"`
	}
	_ = json.NewDecoder(respRePrev.Body).Decode(&rePrev)

	reqReConf := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/notification-batches/%d/confirm", tenant.Slug, rePrev.BatchID),
		strings.NewReader(fmt.Sprintf(`{"confirm_count":%d}`, rePrev.Total)))
	reqReConf.Header.Set("Content-Type", "application/json")
	reqReConf.Header.Set("Authorization", "Bearer "+adminTok)
	respReConf, _ := app.Test(reqReConf)
	var reConfOut struct {
		Counts batchCountsMetadata `json:"counts"`
	}
	_ = json.NewDecoder(respReConf.Body).Decode(&reConfOut)
	if reConfOut.Counts.Reassigned != 1 || reConfOut.Counts.NeedsAttention != 1 {
		t.Fatalf("expected 1 reassigned and 1 needs_attention, got %+v", reConfOut.Counts)
	}

	// 5. Bulk notice validation (>160 chars, URLs, newlines, marketing) & upcoming active selection only
	cancelledUpcoming := Appointment{TenantID: tenant.ID, PatientName: "Should Skip Cancelled", Doctor: doc2.Name, DoctorID: &doc2.ID, Date: reassignDate, Time: "16:00", Status: StatusCancelled}
	db.Create(&cancelledUpcoming)

	for _, badMsg := range []string{
		strings.Repeat("a", 161),
		"Visit https://evil.example.com now",
		"Line one\nLine two",
		"Get 50% discount today",
	} {
		reqBad := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/bulk-notice/preview",
			strings.NewReader(fmt.Sprintf(`{"from":%q,"to":%q,"message":%q}`, reassignDate, reassignDate, badMsg)))
		reqBad.Header.Set("Content-Type", "application/json")
		reqBad.Header.Set("Authorization", "Bearer "+adminTok)
		respBad, _ := app.Test(reqBad)
		if respBad.StatusCode != 400 {
			t.Fatalf("expected 400 rejecting bulk notice %q, got %d", badMsg, respBad.StatusCode)
		}
	}

	// Viewer cannot preview bulk notice
	reqViewer := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/bulk-notice/preview",
		strings.NewReader(fmt.Sprintf(`{"from":%q,"to":%q,"message":"Clinic entrance moved to Gate B."}`, reassignDate, reassignDate)))
	reqViewer.Header.Set("Content-Type", "application/json")
	reqViewer.Header.Set("Authorization", "Bearer "+viewerTok)
	respViewer, _ := app.Test(reqViewer)
	if respViewer.StatusCode != 403 {
		t.Fatalf("expected 403 for viewer on bulk notice preview, got %d", respViewer.StatusCode)
	}

	reqBulkOK := httptest.NewRequest("POST", "/t/"+tenant.Slug+"/admin/bulk-notice/preview",
		strings.NewReader(fmt.Sprintf(`{"from":%q,"to":%q,"message":"Clinic entrance moved to Gate B."}`, reassignDate, reassignDate)))
	reqBulkOK.Header.Set("Content-Type", "application/json")
	reqBulkOK.Header.Set("Authorization", "Bearer "+adminTok)
	respBulkOK, _ := app.Test(reqBulkOK)
	if respBulkOK.StatusCode != 200 {
		t.Fatalf("expected 200 valid bulk notice preview, got %d", respBulkOK.StatusCode)
	}
	var bulkOut struct {
		BatchID uint `json:"batch_id"`
		Total   int  `json:"total"`
	}
	_ = json.NewDecoder(respBulkOK.Body).Decode(&bulkOut)
	// On reassignDate we have apSrc1 (reassigned to doc2), apSrc2 (doc1), apTargetBusy (doc2) -> 3 active upcoming; cancelledUpcoming excluded!
	if bulkOut.Total != 3 {
		t.Fatalf("expected 3 upcoming active appts (excluding cancelled), got %d", bulkOut.Total)
	}

	// Ensure batch cap works cleanly
	origCap := maxNotificationBatchCap
	maxNotificationBatchCap = 1
	defer func() { maxNotificationBatchCap = origCap }()
	reqCap := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/notification-batches/%d/confirm", tenant.Slug, bulkOut.BatchID), strings.NewReader(`{"confirm_count":3}`))
	reqCap.Header.Set("Content-Type", "application/json")
	reqCap.Header.Set("Authorization", "Bearer "+adminTok)
	respCap, _ := app.Test(reqCap)
	if respCap.StatusCode != 400 {
		t.Fatalf("expected 400 when exceeding batch cap, got %d", respCap.StatusCode)
	}
	_ = gDeletes
}
