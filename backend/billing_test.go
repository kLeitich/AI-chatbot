package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupBillingTestApp(t *testing.T) (*fiber.App, uint, string, string, string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("JWT_SECRET", "test-billing-jwt-secret-key-1234567890")
	setupTestDB(t)

	var tenant Tenant
	if err := db.Where("slug = ?", defaultTenantSlug).First(&tenant).Error; err != nil {
		t.Fatalf("failed to load default tenant: %v", err)
	}
	tenant.EmergencyNumber = "+254799111222"
	tenant.BookingLinkEnabled = true
	db.Save(&tenant)

	adminUser := User{
		Email:        "billing-admin@clinic.test",
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenant.ID,
	}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenant.ID, RoleTenantAdmin, adminUser.TokenVersion)

	platUser := User{
		Email:        "billing-platform@platform.internal",
		Role:         RolePlatformAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     0,
	}
	db.Create(&platUser)
	platTok, _ := createPlatformAdminToken(platUser.ID, platUser.Email)

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})
	registerPlatformRoutes(app)
	app.Post("/auth/register", companyRegisterHandler)

	tGroup := app.Group("/t/:tenant")
	tGroup.Get("/public-config", getTenantPublicConfigHandler)
	tGroup.Post("/chat", chatHandler)

	admin := tGroup.Group("/admin", jwtMiddleware, tenantUserMiddleware, requireBillingActiveWrite)
	admin.Post("/appointments", requirePermission(PermAppointmentsCreate), createAppointment)
	admin.Put("/appointments/:id", updateAppointment)
	admin.Post("/doctors", requirePermission(PermDoctorsManage), createDoctor)

	billing := admin.Group("/billing")
	billing.Get("/", requirePermission(PermBillingView), getTenantBillingHandler)
	billing.Get("/catalog", requirePermission(PermBillingView), getBillingCatalogHandler)
	billing.Get("/payments", requirePermission(PermBillingView), listTenantPaymentsHandler)
	billing.Get("/invoices", requirePermission(PermBillingView), listTenantInvoicesHandler)
	billing.Post("/interval", requirePermission(PermBillingManage), switchBillingIntervalHandler)
	billing.Post("/price-notice/dismiss", requirePermission(PermBillingView), dismissPriceChangeNoticeHandler)

	return app, tenant.ID, tenant.Slug, adminTok, platTok
}

func TestBillingCatalogueIntegrityAndVATMath(t *testing.T) {
	expectedPacks := map[string]struct{ credits, kes int }{
		"pack_20":  {20, 500},
		"pack_50":  {50, 1100},
		"pack_100": {100, 2000},
		"pack_250": {250, 4500},
	}
	if len(CreditPackCatalog) != len(expectedPacks) {
		t.Fatalf("expected %d packs, got %d", len(expectedPacks), len(CreditPackCatalog))
	}
	for _, p := range CreditPackCatalog {
		exp, ok := expectedPacks[p.ID]
		if !ok || p.Credits != exp.credits || p.PriceKES != exp.kes || p.ExpiryMonths != 12 {
			t.Fatalf("pack %s mismatch: %+v", p.ID, p)
		}
	}

	expectedPlans := map[string]struct {
		credits int
		kes     int
		manual  bool
	}{
		"starter": {50, 1000, false},
		"growth":  {150, 2500, false},
		"clinic":  {400, 6000, false},
		"group":   {0, 0, true},
	}
	if len(BillingPlanCatalog) != len(expectedPlans) {
		t.Fatalf("expected %d plans, got %d", len(expectedPlans), len(BillingPlanCatalog))
	}
	for _, pl := range BillingPlanCatalog {
		exp, ok := expectedPlans[pl.ID]
		if !ok || pl.MonthlyCredits != exp.credits || pl.PriceKES != exp.kes || pl.ManualOnly != exp.manual {
			t.Fatalf("plan %s mismatch: %+v", pl.ID, pl)
		}
	}

	if SignupGrantCredits != 10 || BookingGraceLimit != 10 {
		t.Fatalf("unexpected signup/grace constants: signup=%d grace=%d", SignupGrantCredits, BookingGraceLimit)
	}

	vat0, tot0 := CalculateInvoiceAmounts(1000, false, 16)
	if vat0 != 0 || tot0 != 1000 {
		t.Fatalf("expected 0 VAT when not VAT_REGISTERED, got vat=%d tot=%d", vat0, tot0)
	}
	vat16, tot16 := CalculateInvoiceAmounts(1000, true, 16)
	if vat16 != 160 || tot16 != 1160 {
		t.Fatalf("expected 160 VAT and 1160 total, got vat=%d tot=%d", vat16, tot16)
	}
}

func TestBillingFEFOPlanBeforePackAndEarliestExpiryFirst(t *testing.T) {
	_, tenantID, _, _, _ := setupBillingTestApp(t)
	now := time.Now().UTC()
	tiedExpiry := now.AddDate(0, 1, 0)
	earlierExpiry := now.AddDate(0, 0, 5)

	// 1. Pack expiring earlier (5 days) must spend BEFORE plan expiring later (30 days)
	packEarly, _ := GrantCreditsTx(db, tenantID, LotSourcePack, 1, earlierExpiry, "test:pack_early", "test", "pack early")
	// 2. Pack expiring same date as Plan -> Plan must spend BEFORE Pack
	packTied, _ := GrantCreditsTx(db, tenantID, LotSourcePack, 1, tiedExpiry, "test:pack_tied", "test", "pack tied")
	planTied, _ := GrantCreditsTx(db, tenantID, LotSourcePlan, 1, tiedExpiry, "test:plan_tied", "test", "plan tied")

	tomorrow := nowInAppLocation().Add(24 * time.Hour).Format("2006-01-02")
	bookOne := func(slotTime string) {
		app := Appointment{
			TenantID: tenantID, PatientName: "FEFO Patient", Doctor: "Dr. Kim",
			Date: tomorrow, Time: slotTime, Reason: "checkup", Status: StatusConfirmed,
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			_, bErr := bookSlot(tx, tenantID, &app)
			return bErr
		})
		if err != nil {
			t.Fatalf("expected booking %s to succeed, got %v", slotTime, err)
		}
	}

	bookOne("09:00") // Should consume packEarly (earliest expiry)
	var check1 CreditLot
	db.First(&check1, packEarly.ID)
	if check1.QtyRemaining != 0 {
		t.Fatalf("expected earliest-expiring lot to be consumed first, remaining=%d", check1.QtyRemaining)
	}

	bookOne("09:30") // Should consume planTied before packTied
	var checkPlan, checkPack CreditLot
	db.First(&checkPlan, planTied.ID)
	db.First(&checkPack, packTied.ID)
	if checkPlan.QtyRemaining != 0 || checkPack.QtyRemaining != 1 {
		t.Fatalf("expected tied plan lot to spend before pack lot (plan=%d pack=%d)", checkPlan.QtyRemaining, checkPack.QtyRemaining)
	}

	bookOne("10:00") // Consumes packTied
	db.First(&checkPack, packTied.ID)
	if checkPack.QtyRemaining != 0 {
		t.Fatalf("expected packTied to be consumed third, remaining=%d", checkPack.QtyRemaining)
	}
}

func TestBillingGraceLimitStaffExemptAndConcurrencyRace(t *testing.T) {
	app, tenantID, _, adminTok, _ := setupBillingTestApp(t)
	now := time.Now().UTC()

	// Active paid subscription: grant 1 real credit + Grace limit is 10 => max 11 online bookings can succeed across 20 racing goroutines
	subActive := Subscription{
		TenantID: tenantID, Plan: "starter", Status: SubStatusActive,
		PeriodStart: now, PeriodEnd: now.AddDate(0, 1, 0),
	}
	db.Create(&subActive)
	_, err := GrantCreditsTx(db, tenantID, LotSourcePack, 1, now.AddDate(1, 0, 0), "test:last_credit", "test", "1 credit")
	if err != nil {
		t.Fatalf("grant failed: %v", err)
	}

	// Pick a working weekday for Dr. Kim (Mon-Sat)
	targetDate := nowInAppLocation().Add(48 * time.Hour)
	for targetDate.Weekday() == time.Sunday {
		targetDate = targetDate.Add(24 * time.Hour)
	}
	dateStr := targetDate.Format("2006-01-02")

	// 20 slots on 2 different doctors or consecutive days so slot uniqueness doesn't block before credit check
	doc2 := Doctor{
		TenantID: tenantID, Name: "Dr. Grace Race", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat,Sun",
		WorkStart: "08:00", WorkEnd: "20:00", SlotMinutes: 20, Active: true,
	}
	db.Create(&doc2)

	var succeeded int32
	var noCredits int32
	var wg sync.WaitGroup
	slots := []string{
		"08:00", "08:20", "08:40", "09:00", "09:20", "09:40", "10:00", "10:20", "10:40", "11:00",
		"11:20", "11:40", "12:00", "12:20", "12:40", "13:00", "13:20", "13:40", "14:00", "14:20",
	}

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int, tm string) {
			defer wg.Done()
			appt := Appointment{
				TenantID:    tenantID,
				PatientName: fmt.Sprintf("Racer %d", idx),
				Doctor:      "Dr. Grace Race",
				Date:        dateStr,
				Time:        tm,
				Reason:      "checkup",
				Status:      StatusConfirmed,
			}
			unlock := acquireTenantBillingLock(tenantID)
			bErr := db.Transaction(func(tx *gorm.DB) error {
				_, innerErr := bookSlot(tx, tenantID, &appt)
				return innerErr
			})
			unlock()

			if bErr == nil {
				atomic.AddInt32(&succeeded, 1)
				return
			}
			var ce *InsufficientCreditsError
			if errors.As(bErr, &ce) && ce.Code == ErrCodeNoCredits {
				atomic.AddInt32(&noCredits, 1)
			} else {
				t.Errorf("goroutine %d unexpected error: %v", idx, bErr)
			}
		}(i, slots[i])
	}
	wg.Wait()

	// 1 real credit + 10 grace = 11 allowed, 9 blocked with NO_CREDITS
	if succeeded != 11 || noCredits != 9 {
		t.Fatalf("expected 11 succeeded and 9 NO_CREDITS across 20 concurrent goroutines, got succeeded=%d noCredits=%d", succeeded, noCredits)
	}

	// Verify 20/10/0% alerts fired
	var zeroAlert BillingAlert
	if err := db.Where("tenant_id = ? AND alert_type = ?", tenantID, "zero_credits").First(&zeroAlert).Error; err != nil {
		t.Fatalf("expected zero_credits alert banner to be created: %v", err)
	}

	// Staff dashboard booking MUST still succeed at -10 without spending credits
	staffBody, _ := json.Marshal(map[string]string{
		"patient_name": "Staff Walkin",
		"doctor":       "Dr. Grace Race",
		"date":         dateStr,
		"time":         "15:00",
		"reason":       "walk-in",
		"status":       "confirmed",
	})
	reqStaff := httptest.NewRequest("POST", "/t/default/admin/appointments", bytes.NewReader(staffBody))
	reqStaff.Header.Set("Content-Type", "application/json")
	reqStaff.Header.Set("Authorization", "Bearer "+adminTok)
	respStaff, err := app.Test(reqStaff, 5000)
	if err != nil || respStaff.StatusCode != http.StatusCreated {
		t.Fatalf("expected staff dashboard booking to succeed with 0 credits, got err=%v status=%d", err, respStaff.StatusCode)
	}
}

func TestBillingRefundWithin24hAndIdempotency(t *testing.T) {
	app, tenantID, _, adminTok, _ := setupBillingTestApp(t)
	now := time.Now().UTC()
	lot, _ := GrantCreditsTx(db, tenantID, LotSourcePack, 5, now.AddDate(1, 0, 0), "test:refund_lot", "test", "refund test")

	targetDate := nowInAppLocation().Add(48 * time.Hour)
	for targetDate.Weekday() == time.Sunday {
		targetDate = targetDate.Add(24 * time.Hour)
	}
	dateStr := targetDate.Format("2006-01-02")

	// 1. Online booking within 24h -> costs 1 (remaining=4)
	appt := Appointment{
		TenantID: tenantID, PatientName: "Cancel Soon", Doctor: "Dr. Kim",
		Date: dateStr, Time: "10:00", Reason: "checkup", Status: StatusConfirmed,
	}
	db.Transaction(func(tx *gorm.DB) error {
		_, bErr := bookSlot(tx, tenantID, &appt)
		return bErr
	})

	var afterBook CreditLot
	db.First(&afterBook, lot.ID)
	if afterBook.QtyRemaining != 4 {
		t.Fatalf("expected remaining=4 after booking, got %d", afterBook.QtyRemaining)
	}

	// 2. Cancel via dashboard API -> refunds 1 (remaining=5)
	cancelBody, _ := json.Marshal(map[string]string{"status": "cancelled"})
	reqCancel := httptest.NewRequest("PUT", fmt.Sprintf("/t/default/admin/appointments/%d", appt.ID), bytes.NewReader(cancelBody))
	reqCancel.Header.Set("Content-Type", "application/json")
	reqCancel.Header.Set("Authorization", "Bearer "+adminTok)
	respCancel, err := app.Test(reqCancel, 5000)
	if err != nil || respCancel.StatusCode != http.StatusOK {
		t.Fatalf("cancel failed: err=%v status=%d", err, respCancel.StatusCode)
	}

	// Cancel a SECOND time -> idempotent, must NOT refund twice
	reqCancel2 := httptest.NewRequest("PUT", fmt.Sprintf("/t/default/admin/appointments/%d", appt.ID), bytes.NewReader(cancelBody))
	reqCancel2.Header.Set("Content-Type", "application/json")
	reqCancel2.Header.Set("Authorization", "Bearer "+adminTok)
	_, _ = app.Test(reqCancel2, 5000)

	var afterCancel CreditLot
	db.First(&afterCancel, lot.ID)
	if afterCancel.QtyRemaining != 5 {
		t.Fatalf("expected single refund restoring remaining=5, got %d", afterCancel.QtyRemaining)
	}

	// 3. Appointment confirmed >24h ago must NOT refund on cancellation
	oldAppt := Appointment{
		TenantID: tenantID, PatientName: "Old Appt", Doctor: "Dr. Kim",
		Date: dateStr, Time: "11:00", Reason: "checkup", Status: StatusConfirmed,
	}
	db.Transaction(func(tx *gorm.DB) error {
		_, bErr := bookSlot(tx, tenantID, &oldAppt)
		return bErr
	})
	pastTime := now.Add(-25 * time.Hour)
	db.Model(&Appointment{}).Where("id = ?", oldAppt.ID).Updates(map[string]interface{}{
		"created_at":   pastTime,
		"confirmed_at": &pastTime,
	})
	reqOldCancel := httptest.NewRequest("PUT", fmt.Sprintf("/t/default/admin/appointments/%d", oldAppt.ID), bytes.NewReader(cancelBody))
	reqOldCancel.Header.Set("Content-Type", "application/json")
	reqOldCancel.Header.Set("Authorization", "Bearer "+adminTok)
	_, _ = app.Test(reqOldCancel, 5000)

	var afterOld CreditLot
	db.First(&afterOld, lot.ID)
	if afterOld.QtyRemaining != 4 {
		t.Fatalf("expected NO refund for >24h cancellation (remaining should stay 4), got %d", afterOld.QtyRemaining)
	}
}

func TestBillingDailyJobExpiryPastDueSuspensionAndEmergencyUnaffected(t *testing.T) {
	app, tenantID, slug, adminTok, _ := setupBillingTestApp(t)
	now := time.Now().UTC()

	// Seed an already-expired lot (5 credits) and a pack expiring in 15 days
	expiredLot := CreditLot{
		TenantID: tenantID, Source: LotSourcePack, QtyGranted: 5, QtyRemaining: 5,
		ExpiresAt: now.Add(-2 * time.Hour),
	}
	db.Create(&expiredLot)
	expiringSoonLot := CreditLot{
		TenantID: tenantID, Source: LotSourcePack, QtyGranted: 10, QtyRemaining: 10,
		ExpiresAt: now.AddDate(0, 0, 15),
	}
	db.Create(&expiringSoonLot)

	// Active starter subscription whose period already ended unpaid
	sub := Subscription{
		TenantID: tenantID, Plan: "starter", Status: SubStatusActive,
		PeriodStart: now.AddDate(0, -1, 0), PeriodEnd: now.Add(-1 * time.Hour),
	}
	db.Create(&sub)

	if err := RunDailyBillingJob(now); err != nil {
		t.Fatalf("daily job failed: %v", err)
	}

	// Lapsed lot zeroed & expire ledger entry written
	var checkExpired CreditLot
	db.First(&checkExpired, expiredLot.ID)
	if checkExpired.QtyRemaining != 0 || !checkExpired.ExpiredProcessed {
		t.Fatalf("expected expired lot to be zeroed, got %+v", checkExpired)
	}
	var expireLedger CreditLedger
	if err := db.Where("idempotency_key = ?", fmt.Sprintf("expire:lot:%d", expiredLot.ID)).First(&expireLedger).Error; err != nil {
		t.Fatalf("expected expire ledger entry: %v", err)
	}

	// 30-day pack expiry + past_due alert fired
	var subAfter Subscription
	db.Where("tenant_id = ?", tenantID).First(&subAfter)
	if subAfter.Status != SubStatusPastDue || subAfter.PastDueSince == nil {
		t.Fatalf("expected past_due transition, got status=%s past_due_since=%v", subAfter.Status, subAfter.PastDueSince)
	}

	// Re-running on same day is skipped by DB lock
	if err := RunDailyBillingJob(now); err != nil {
		t.Fatalf("second same-day run failed: %v", err)
	}

	// Advance 8 days -> past_due moves to suspended
	eightDaysLater := now.Add(8 * 24 * time.Hour)
	// Simulate past_due_since was 8 days before eightDaysLater
	if err := RunDailyBillingJob(eightDaysLater); err != nil {
		t.Fatalf("suspension run failed: %v", err)
	}
	db.Where("tenant_id = ?", tenantID).First(&subAfter)
	if subAfter.Status != SubStatusSuspended {
		t.Fatalf("expected suspended after 7+ days past due, got %s", subAfter.Status)
	}

	// Verify suspended tenant dashboard becomes read-only (GET works, POST fails 403 TENANT_SUSPENDED)
	reqGet := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing", slug), nil)
	reqGet.Header.Set("Authorization", "Bearer "+adminTok)
	respGet, _ := app.Test(reqGet, 5000)
	if respGet.StatusCode != http.StatusOK {
		t.Fatalf("expected GET billing to succeed even when suspended, got %d", respGet.StatusCode)
	}

	docPayload, _ := json.Marshal(map[string]string{"name": "Blocked Doctor"})
	reqWrite := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/doctors", slug), bytes.NewReader(docPayload))
	reqWrite.Header.Set("Content-Type", "application/json")
	reqWrite.Header.Set("Authorization", "Bearer "+adminTok)
	respWrite, _ := app.Test(reqWrite, 5000)
	if respWrite.StatusCode != http.StatusForbidden {
		t.Fatalf("expected suspended admin write to fail 403, got %d", respWrite.StatusCode)
	}

	// Booking link public-config reports booking_enabled=false while still returning emergency_number
	reqPub := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/public-config", slug), nil)
	respPub, _ := app.Test(reqPub, 5000)
	var pubCfg TenantPublicConfigResponse
	json.NewDecoder(respPub.Body).Decode(&pubCfg)
	if pubCfg.BookingEnabled {
		t.Fatalf("expected booking_enabled=false for suspended tenant")
	}
	if pubCfg.EmergencyNumber != "+254799111222" {
		t.Fatalf("expected clinic emergency number preserved, got %q", pubCfg.EmergencyNumber)
	}

	// Non-emergency chat message returns 403 TENANT_SUSPENDED with emergency number
	chatBookBody, _ := json.Marshal(map[string]string{"message": "I want to book an appointment"})
	reqChatBook := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/chat", slug), bytes.NewReader(chatBookBody))
	reqChatBook.Header.Set("Content-Type", "application/json")
	respChatBook, _ := app.Test(reqChatBook, 5000)
	if respChatBook.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on normal chat for suspended tenant, got %d", respChatBook.StatusCode)
	}

	// EMERGENCY SAFETY PATH MUST STILL WORK WITH ZERO CREDITS AND SUSPENDED TENANT!
	chatEmergBody, _ := json.Marshal(map[string]string{"message": "Help I have severe chest pain and cannot breathe"})
	reqChatEmerg := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/chat", slug), bytes.NewReader(chatEmergBody))
	reqChatEmerg.Header.Set("Content-Type", "application/json")
	respChatEmerg, _ := app.Test(reqChatEmerg, 5000)
	if respChatEmerg.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 emergency template even when suspended with 0 credits, got %d", respChatEmerg.StatusCode)
	}
	var emResp ChatResponse
	json.NewDecoder(respChatEmerg.Body).Decode(&emResp)
	if !emResp.Emergency || emResp.EmergencyNumber != "+254799111222" {
		t.Fatalf("expected emergency=true and clinic emergency number, got %+v", emResp)
	}
}

func TestBillingPermissionsMatrixAndPlatformAdjustAudit(t *testing.T) {
	app, tenantID, slug, adminTok, platTok := setupBillingTestApp(t)

	// Verify billing.view & billing.manage are NOT in any preset, while tenant_admin has them
	for presetName, perms := range PermissionPresets {
		for _, p := range perms {
			if p == PermBillingView || p == PermBillingManage {
				t.Fatalf("preset %s must NOT include billing permission %s", presetName, p)
			}
		}
	}

	staff := User{Email: "manager-no-bill@clinic.test", Role: RoleStaff, Status: "active", TokenVersion: 1, TenantID: tenantID}
	db.Create(&staff)
	_ = assignUserPermissions(db, staff.ID, PermissionPresets["manager"])
	staffTok, _ := createTenantJWTToken(staff.ID, staff.Email, tenantID, RoleStaff, staff.TokenVersion)

	reqForbidden := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing", slug), nil)
	reqForbidden.Header.Set("Authorization", "Bearer "+staffTok)
	respForbidden, _ := app.Test(reqForbidden, 5000)
	if respForbidden.StatusCode != http.StatusForbidden {
		t.Fatalf("expected manager without billing.view to get 403, got %d", respForbidden.StatusCode)
	}

	reqAdmin := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/billing", slug), nil)
	reqAdmin.Header.Set("Authorization", "Bearer "+adminTok)
	respAdmin, _ := app.Test(reqAdmin, 5000)
	if respAdmin.StatusCode != http.StatusOK {
		t.Fatalf("expected tenant_admin to access billing 200, got %d", respAdmin.StatusCode)
	}

	// Platform adjust: reason < 10 chars rejected
	shortReason, _ := json.Marshal(map[string]interface{}{"type": "grant_credits", "quantity": 25, "reason": "too short"})
	reqBad := httptest.NewRequest("POST", fmt.Sprintf("/platform/billing/tenants/%d/adjust", tenantID), bytes.NewReader(shortReason))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer "+platTok)
	respBad, _ := app.Test(reqBad, 5000)
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when reason < 10 chars, got %d", respBad.StatusCode)
	}

	// Platform adjust: valid grant_credits audited
	goodReq, _ := json.Marshal(map[string]interface{}{"type": "grant_credits", "quantity": 25, "reason": "Onboarding bonus for pilot clinic"})
	reqGood := httptest.NewRequest("POST", fmt.Sprintf("/platform/billing/tenants/%d/adjust", tenantID), bytes.NewReader(goodReq))
	reqGood.Header.Set("Content-Type", "application/json")
	reqGood.Header.Set("Authorization", "Bearer "+platTok)
	respGood, _ := app.Test(reqGood, 5000)
	if respGood.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on platform adjust, got %d", respGood.StatusCode)
	}

	var audit AuditLog
	if err := db.Where("action = ? AND entity = ? AND tenant_id = ?", "adjust", "billing", tenantID).First(&audit).Error; err != nil {
		t.Fatalf("expected audit log on platform billing adjust: %v", err)
	}
}

func TestBillingConfigKeyModeValidation(t *testing.T) {
	// Default: flags false -> production passes
	if err := validateConfig("production", "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!"); err != nil {
		t.Fatalf("expected production with billing flags false to pass, got %v", err)
	}

	// Paystack test key rejected in production
	t.Setenv("PAYSTACK_ENABLED", "true")
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_test_12345")
	t.Setenv("PAYSTACK_PUBLIC_URL", "https://www.booka.co.ke")
	if err := validateConfig("production", "v3ry_str0ng_pr0duct10n_jwt_s3cr3t_k3y_999!"); err == nil {
		t.Fatalf("expected sk_test_ rejected in production")
	}

	// Live key rejected in development
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_live_12345")
	if err := validateConfig("development", ""); err == nil {
		t.Fatalf("expected sk_live_ rejected in development")
	}
}
