package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupPart1TestApp(t *testing.T) (*fiber.App, uint, string, string, User) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("BILLING_ENABLED", "true")
	tenantID := setupTestDB(t)

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		t.Fatalf("failed loading tenant: %v", err)
	}
	tenant.EmergencyNumber = "+254799000111"
	tenant.BookingLinkEnabled = true
	db.Save(&tenant)

	admin := User{
		Email:        "part1admin@clinic.test",
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenantID,
	}
	db.Create(&admin)
	adminTok, _ := createTenantJWTToken(admin.ID, admin.Email, tenantID, RoleTenantAdmin, 1)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	tGrp := app.Group("/t/:tenant")
	tGrp.Post("/chat", chatHandler)
	adminGrp := tGrp.Group("/admin", jwtMiddleware, tenantUserMiddleware, requireBillingActiveWrite)
	adminGrp.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	adminGrp.Post("/appointments", requirePermission(PermAppointmentsCreate), createAppointment)
	adminGrp.Put("/appointments/:id", updateAppointment)
	adminGrp.Post("/appointments/confirm", requirePermission(PermAppointmentsConfirm), bulkConfirmAppointmentsHandler)
	adminGrp.Post("/appointments/:id/confirm", requirePermission(PermAppointmentsConfirm), confirmAppointmentHandler)
	adminGrp.Post("/appointments/:id/decline", requirePermission(PermAppointmentsConfirm), declineAppointmentHandler)

	return app, tenantID, tenant.Slug, adminTok, admin
}

func TestAutoVsManualConfirmationAndUnifiedChannels(t *testing.T) {
	app, tenantID, slug, adminTok, _ := setupPart1TestApp(t)
	_, _ = GrantCreditsTx(db, tenantID, LotSourcePack, 20, time.Now().AddDate(1, 0, 0), "test:p1_pack", "test", "pack")
	doc := Doctor{TenantID: tenantID, Name: "Dr. Unified", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc)
	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")

	// 1. Default auto mode: staff dashboard booking is created CONFIRMED immediately
	staffBody, _ := json.Marshal(map[string]string{
		"patient_name": "Auto Staff Patient",
		"doctor":       doc.Name,
		"date":         targetDate,
		"time":         "09:00",
		"reason":       "checkup",
	})
	req1 := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments", slug), bytes.NewReader(staffBody))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Authorization", "Bearer "+adminTok)
	resp1, _ := app.Test(req1, 5000)
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on auto staff booking, got %d", resp1.StatusCode)
	}
	var apAuto Appointment
	_ = json.NewDecoder(resp1.Body).Decode(&apAuto)
	if apAuto.Status != StatusConfirmed || apAuto.ConfirmedAt == nil {
		t.Fatalf("expected confirmed with confirmed_at in auto mode, got status=%s confirmed_at=%v", apAuto.Status, apAuto.ConfirmedAt)
	}

	// 2. Switch tenant to manual confirmation mode -> audited
	setBody, _ := json.Marshal(map[string]interface{}{
		"booking_confirmation_mode": "manual",
		"pending_expiry_hours":      12,
	})
	reqSet := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", slug), bytes.NewReader(setBody))
	reqSet.Header.Set("Content-Type", "application/json")
	reqSet.Header.Set("Authorization", "Bearer "+adminTok)
	respSet, _ := app.Test(reqSet, 5000)
	if respSet.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 updating settings to manual mode, got %d", respSet.StatusCode)
	}

	// In manual mode: web chat booking starts PENDING and spends 0 credits
	var creditsBefore int
	_, _, creditsBefore, _, _ = ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	sessID, _ := generateSessionID()
	for idx, msg := range []string{"hi", "Manual Web Patient", doc.Name, targetDate, "09:30", "checkup", "yes"} {
		payload := ChatRequest{Message: msg, SessionID: sessID}
		if idx == 0 {
			payload.ConsentAccepted = true
		}
		b, _ := json.Marshal(payload)
		cReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/chat", slug), bytes.NewReader(b))
		cReq.Header.Set("Content-Type", "application/json")
		cResp, _ := app.Test(cReq, 5000)
		if cResp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on web chat step %q, got %d", msg, cResp.StatusCode)
		}
	}
	var apManualWeb Appointment
	if err := db.Where("tenant_id = ? AND patient_name = ?", tenantID, "Manual Web Patient").First(&apManualWeb).Error; err != nil {
		t.Fatalf("expected web appointment created in manual mode: %v", err)
	}
	if apManualWeb.Status != StatusPending || apManualWeb.ConfirmedAt != nil {
		t.Fatalf("expected pending with nil confirmed_at in manual mode, got status=%s confirmed_at=%v", apManualWeb.Status, apManualWeb.ConfirmedAt)
	}
	var creditsAfterPending int
	_, _, creditsAfterPending, _, _ = ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if creditsAfterPending != creditsBefore {
		t.Fatalf("expected 0 credits spent for pending booking in manual mode: before=%d after=%d", creditsBefore, creditsAfterPending)
	}

	// In manual mode: WhatsApp fallback booking ALSO starts PENDING
	var tenant Tenant
	db.First(&tenant, tenantID)
	waSess := ChatSession{
		SessionID: fmt.Sprintf("cw-%d-1001", tenantID), TenantID: tenantID,
		ChatwootConversationID: 1001, PatientName: "WA Manual Patient", PatientPhone: "+254711000222",
	}
	db.Create(&waSess)
	for _, msg := range []string{"book", doc.Name, targetDate, "10:00", "checkup", "yes"} {
		processChatwootFallback(tenant, &waSess, msg)
	}
	var apManualWA Appointment
	if err := db.Where("tenant_id = ? AND patient_name = ?", tenantID, "WA Manual Patient").First(&apManualWA).Error; err != nil {
		t.Fatalf("expected WhatsApp appointment created in manual mode: %v", err)
	}
	if apManualWA.Status != StatusPending {
		t.Fatalf("expected WhatsApp booking in manual mode to start pending, got %s", apManualWA.Status)
	}
}

func TestConfirmPermissionMatrixOwnScopeAndCreditsSpentOnce(t *testing.T) {
	app, tenantID, slug, adminTok, _ := setupPart1TestApp(t)
	now := time.Now().UTC()
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Delete(&Subscription{})
	db.Create(&Subscription{TenantID: tenantID, Plan: "starter", Status: SubStatusActive, PeriodStart: now, PeriodEnd: now.AddDate(0, 1, 0)})
	_, _ = GrantCreditsTx(db, tenantID, LotSourcePack, 2, now.AddDate(1, 0, 0), "test:confirm_pack", "test", "pack")
	db.Model(&Tenant{}).Where("id = ?", tenantID).Update("booking_confirmation_mode", BookingConfirmationManual)

	doc1 := Doctor{TenantID: tenantID, Name: "Dr. Own One", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	doc2 := Doctor{TenantID: tenantID, Name: "Dr. Own Two", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc1)
	db.Create(&doc2)
	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")

	// Pending web appointments (should spend 1 credit when confirmed)
	srcWeb := "web"
	ap1 := Appointment{TenantID: tenantID, PatientName: "P One", PatientPhone: "+254711111111", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "09:00", Status: StatusPending, Source: &srcWeb}
	ap2 := Appointment{TenantID: tenantID, PatientName: "P Two", PatientPhone: "+254722222222", Doctor: doc2.Name, DoctorID: &doc2.ID, Date: targetDate, Time: "09:30", Status: StatusPending, Source: &srcWeb}
	ap3 := Appointment{TenantID: tenantID, PatientName: "P Three", PatientPhone: "+254733333333", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "10:00", Status: StatusPending, Source: &srcWeb}
	db.Create(&ap1)
	db.Create(&ap2)
	db.Create(&ap3)

	// Viewer cannot confirm (403)
	viewer := User{Email: "viewer@c.test", Role: RoleStaff, Status: "active", TokenVersion: 1, TenantID: tenantID}
	db.Create(&viewer)
	_ = assignUserPermissions(db, viewer.ID, PermissionPresets["viewer"])
	viewerTok, _ := createTenantJWTToken(viewer.ID, viewer.Email, tenantID, RoleStaff, 1)

	vReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/%d/confirm", slug, ap1.ID), nil)
	vReq.Header.Set("Authorization", "Bearer "+viewerTok)
	vResp, _ := app.Test(vReq, 5000)
	if vResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer without appointments.confirm, got %d", vResp.StatusCode)
	}

	// Own-scope staff with appointments.confirm linked to doc1 can confirm ap1, NOT ap2
	ownStaff := User{Email: "owndoc@c.test", Role: RoleStaff, Status: "active", TokenVersion: 1, TenantID: tenantID, DoctorID: &doc1.ID, CalendarScope: "own"}
	db.Create(&ownStaff)
	_ = assignUserPermissions(db, ownStaff.ID, PermissionPresets["receptionist"])
	ownTok, _ := createTenantJWTToken(ownStaff.ID, ownStaff.Email, tenantID, RoleStaff, 1)

	oReqForbidden := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/%d/confirm", slug, ap2.ID), nil)
	oReqForbidden.Header.Set("Authorization", "Bearer "+ownTok)
	oRespForbidden, _ := app.Test(oReqForbidden, 5000)
	if oRespForbidden.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 confirming other doctor's appointment with own scope, got %d", oRespForbidden.StatusCode)
	}

	oReqOK := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/%d/confirm", slug, ap1.ID), nil)
	oReqOK.Header.Set("Authorization", "Bearer "+ownTok)
	oRespOK, _ := app.Test(oReqOK, 5000)
	if oRespOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 confirming own doctor appointment, got %d", oRespOK.StatusCode)
	}

	// Double-confirm MUST be idempotent and never spend twice
	oReqDup := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/%d/confirm", slug, ap1.ID), nil)
	oReqDup.Header.Set("Authorization", "Bearer "+ownTok)
	oRespDup, _ := app.Test(oReqDup, 5000)
	if oRespDup.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on duplicate confirm, got %d", oRespDup.StatusCode)
	}
	_, _, balAfterOne, _, _ := ComputeTenantBalanceTx(db, tenantID, time.Now().UTC())
	if balAfterOne != 1 {
		t.Fatalf("expected balance=1 (1 credit spent once after confirming ap1 twice), got %d", balAfterOne)
	}

	// Bulk confirm via admin confirms ap2 & ap3
	bulkBody, _ := json.Marshal(map[string]interface{}{"ids": []uint{ap2.ID, ap3.ID}})
	bReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/confirm", slug), bytes.NewReader(bulkBody))
	bReq.Header.Set("Content-Type", "application/json")
	bReq.Header.Set("Authorization", "Bearer "+adminTok)
	bResp, _ := app.Test(bReq, 5000)
	if bResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on bulk confirm, got %d", bResp.StatusCode)
	}
	var bulkOut map[string]interface{}
	_ = json.NewDecoder(bResp.Body).Decode(&bulkOut)
	if int(bulkOut["confirmed_count"].(float64)) != 2 {
		t.Fatalf("expected confirmed_count=2, got %+v", bulkOut)
	}

	// Exceed grace limit -> NO_CREDITS returned with clear message on manual confirm
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Update("grace_debt", BookingGraceLimit)
	db.Model(&CreditLot{}).Where("tenant_id = ?", tenantID).Update("qty_remaining", 0)
	apNoCred := Appointment{TenantID: tenantID, PatientName: "No Cred", PatientPhone: "+254744444444", Doctor: doc1.Name, DoctorID: &doc1.ID, Date: targetDate, Time: "11:00", Status: StatusPending, Source: &srcWeb}
	db.Create(&apNoCred)

	ncReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/%d/confirm", slug, apNoCred.ID), nil)
	ncReq.Header.Set("Authorization", "Bearer "+adminTok)
	ncResp, _ := app.Test(ncReq, 5000)
	if ncResp.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("expected 402 NO_CREDITS on confirm beyond grace limit, got %d", ncResp.StatusCode)
	}
	var ncOut map[string]interface{}
	_ = json.NewDecoder(ncResp.Body).Decode(&ncOut)
	if ncOut["code"] != ErrCodeNoCredits {
		t.Fatalf("expected code NO_CREDITS, got %+v", ncOut)
	}
}

func TestRefundConfirmedAtBoundaryDeclinePendingExpiryAndRebookWaiver(t *testing.T) {
	app, tenantID, slug, adminTok, _ := setupPart1TestApp(t)
	now := time.Now().UTC()
	db.Model(&Subscription{}).Where("tenant_id = ?", tenantID).Delete(&Subscription{})
	db.Create(&Subscription{TenantID: tenantID, Plan: "starter", Status: SubStatusActive, PeriodStart: now, PeriodEnd: now.AddDate(0, 1, 0)})
	lot, _ := GrantCreditsTx(db, tenantID, LotSourcePack, 5, now.AddDate(1, 0, 0), "test:boundary_pack", "test", "pack")
	db.Model(&Tenant{}).Where("id = ?", tenantID).Updates(map[string]interface{}{
		"booking_confirmation_mode": BookingConfirmationManual,
		"pending_expiry_hours":      6,
		"rebook_credit_waiver_days": 14,
	})

	doc := Doctor{TenantID: tenantID, Name: "Dr. Boundary", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun", WorkStart: "08:00", WorkEnd: "18:00", SlotMinutes: 30, Active: true}
	db.Create(&doc)
	targetDate := nowInAppLocation().AddDate(0, 0, 2).Format("2006-01-02")
	srcWeb := "web"

	// Case A: Created 72h ago, Confirmed 23h59m ago -> cancel (even doctor_unavailable) MUST refund once!
	confirmedWithin24h := now.Add(-23*time.Hour - 59*time.Minute)
	apIn := Appointment{TenantID: tenantID, PatientName: "In Window", Doctor: doc.Name, DoctorID: &doc.ID, Date: targetDate, Time: "09:00", Status: StatusConfirmed, ConfirmedAt: &confirmedWithin24h, ConfirmationMethod: ConfirmMethodStaff, Source: &srcWeb}
	db.Create(&apIn)
	db.Model(&apIn).Update("created_at", now.Add(-72*time.Hour))
	_ = SpendCreditForBookingTx(db, tenantID, &apIn, "staff:1", confirmedWithin24h)

	// Case B: Confirmed 24h01m ago -> cancel MUST NOT refund!
	confirmedOutside24h := now.Add(-24*time.Hour - 1*time.Minute)
	apOut := Appointment{TenantID: tenantID, PatientName: "Out Window", Doctor: doc.Name, DoctorID: &doc.ID, Date: targetDate, Time: "09:30", Status: StatusConfirmed, ConfirmedAt: &confirmedOutside24h, ConfirmationMethod: ConfirmMethodStaff, Source: &srcWeb}
	db.Create(&apOut)
	_ = SpendCreditForBookingTx(db, tenantID, &apOut, "staff:1", confirmedOutside24h)

	var afterSpends CreditLot
	db.First(&afterSpends, lot.ID)
	if afterSpends.QtyRemaining != 3 {
		t.Fatalf("expected 3 remaining after 2 spends, got %d", afterSpends.QtyRemaining)
	}

	db.Transaction(func(tx *gorm.DB) error {
		apIn.Status = StatusCancelled
		apIn.CancelReason = CancelReasonDoctorUnavailable
		_ = tx.Save(&apIn).Error
		return RefundCreditForCancellationTx(tx, &apIn, "system:doctor_unavailable", now)
	})
	db.Transaction(func(tx *gorm.DB) error {
		apOut.Status = StatusCancelled
		apOut.CancelReason = CancelReasonClinic
		_ = tx.Save(&apOut).Error
		return RefundCreditForCancellationTx(tx, &apOut, "staff:1", now)
	})

	var afterRefunds CreditLot
	db.First(&afterRefunds, lot.ID)
	if afterRefunds.QtyRemaining != 4 {
		t.Fatalf("expected exactly 1 refund (23h59m refunded, 24h01m NOT refunded => remaining=4), got %d", afterRefunds.QtyRemaining)
	}

	// Decline pending appointment costs nothing & creates booking_unconfirmed notification
	apDecline := Appointment{TenantID: tenantID, PatientName: "Decline P", PatientPhone: "+254755111222", Doctor: doc.Name, DoctorID: &doc.ID, Date: targetDate, Time: "10:00", Status: StatusPending, Source: &srcWeb}
	db.Create(&apDecline)
	dReq := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments/%d/decline", slug, apDecline.ID), strings.NewReader(`{"reason_category":"clinic"}`))
	dReq.Header.Set("Content-Type", "application/json")
	dReq.Header.Set("Authorization", "Bearer "+adminTok)
	dResp, _ := app.Test(dReq, 5000)
	if dResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on decline, got %d", dResp.StatusCode)
	}

	// Pending expiry job cancels stale pending bookings, frees slot, and enqueues booking_unconfirmed
	apExpire := Appointment{TenantID: tenantID, PatientName: "Expire P", PatientPhone: "+254755111333", Doctor: doc.Name, DoctorID: &doc.ID, Date: targetDate, Time: "10:30", Status: StatusPending, Source: &srcWeb}
	db.Create(&apExpire)
	db.Model(&apExpire).Update("created_at", now.Add(-8*time.Hour))
	processExpiredPendingAppointments(now)

	var expiredCheck Appointment
	db.First(&expiredCheck, apExpire.ID)
	if expiredCheck.Status != StatusCancelled || expiredCheck.CancelReason != CancelReasonClinic {
		t.Fatalf("expected pending expiry to cancel slot with reason=clinic, got %+v", expiredCheck)
	}
	var unconfNotif Notification
	if err := db.Where("appointment_id = ? AND event_type = ?", apExpire.ID, EventBookingUnconfirmed).First(&unconfNotif).Error; err != nil {
		t.Fatalf("expected booking_unconfirmed notification after expiry: %v", err)
	}

	// Rebook credit waiver token: single-use & expiry
	var tenant Tenant
	db.First(&tenant, tenantID)
	tok, err := signRebookWaiverToken(tenant, 77, apIn.ID, now)
	if err != nil || tok == "" {
		t.Fatalf("failed signing waiver token: %v", err)
	}
	db.Model(&Tenant{}).Where("id = ?", tenantID).Update("booking_confirmation_mode", BookingConfirmationAuto)

	rebook1 := Appointment{TenantID: tenantID, PatientName: "Waiver User", Doctor: doc.Name, Date: targetDate, Time: "11:00", Reason: "checkup", Source: &srcWeb, WaiverToken: tok}
	err = db.Transaction(func(tx *gorm.DB) error {
		_, bErr := bookSlot(tx, tenantID, &rebook1)
		return bErr
	})
	if err != nil {
		t.Fatalf("expected waiver rebook 1 to succeed: %v", err)
	}
	var afterWaiver CreditLot
	db.First(&afterWaiver, lot.ID)
	if afterWaiver.QtyRemaining != 4 {
		t.Fatalf("expected waiver booking to spend 0 credits (remaining=4), got %d", afterWaiver.QtyRemaining)
	}
	var waiverLedger CreditLedger
	if err := db.Where("tenant_id = ? AND entry_type = ? AND appointment_id = ?", tenantID, LedgerTypeAdjust, rebook1.ID).First(&waiverLedger).Error; err != nil {
		t.Fatalf("expected adjust ledger entry for waiver: %v", err)
	}

	// Reusing the same waiver token must fail (single-use)
	rebookReuse := Appointment{TenantID: tenantID, PatientName: "Waiver Replay", Doctor: doc.Name, Date: targetDate, Time: "11:30", Reason: "checkup", Source: &srcWeb, WaiverToken: tok}
	errReuse := db.Transaction(func(tx *gorm.DB) error {
		_, bErr := bookSlot(tx, tenantID, &rebookReuse)
		return bErr
	})
	if errReuse == nil {
		t.Fatalf("expected single-use waiver token replay to fail")
	}

	// Expired waiver token must fail
	expiredTok, _ := signRebookWaiverToken(tenant, 77, apIn.ID, now.AddDate(0, 0, -20))
	rebookExpired := Appointment{TenantID: tenantID, PatientName: "Waiver Expired", Doctor: doc.Name, Date: targetDate, Time: "12:00", Reason: "checkup", Source: &srcWeb, WaiverToken: expiredTok}
	errExp := db.Transaction(func(tx *gorm.DB) error {
		_, bErr := bookSlot(tx, tenantID, &rebookExpired)
		return bErr
	})
	if errExp == nil {
		t.Fatalf("expected expired waiver token to fail")
	}

	// BackfillConfirmedAt helper check
	legacyAp := Appointment{TenantID: tenantID, PatientName: "Legacy Confirmed", Doctor: doc.Name, Date: targetDate, Time: "13:00", Status: StatusConfirmed, Source: &srcWeb}
	db.Create(&legacyAp)
	db.Model(&Appointment{}).Where("id = ?", legacyAp.ID).Updates(map[string]interface{}{"confirmed_at": nil, "confirmation_method": ""})
	if cnt := backfillAppointmentConfirmationFields(); cnt < 1 {
		t.Fatalf("expected backfill count >= 1, got %d", cnt)
	}
	db.First(&legacyAp, legacyAp.ID)
	if legacyAp.ConfirmedAt == nil || legacyAp.ConfirmationMethod != ConfirmMethodAuto {
		t.Fatalf("expected backfilled confirmed_at & auto method, got %+v", legacyAp)
	}
}
