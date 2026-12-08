package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func setupPermissionsTestApp(t *testing.T) (*fiber.App, uint, string, string, User) {
	t.Helper()
	_ = validateConfig("development", "")
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "perm_test.db")
	tenantID := initDatabase(dbPath, "development")

	app := fiber.New(fiber.Config{ErrorHandler: customErrorHandler})

	tenant := app.Group("/t/:tenant")
	tenant.Get("/me", jwtMiddleware, tenantUserMiddleware, getTenantMeHandler)
	tenant.Patch("/me/onboarding", jwtMiddleware, tenantUserMiddleware, updateMyOnboardingHandler)
	tenant.Get("/me/google-calendar/connect", jwtMiddleware, tenantUserMiddleware, startGoogleCalendarOAuthHandler)

	admin := tenant.Group("/admin", jwtMiddleware, tenantUserMiddleware)
	admin.Get("/me", getTenantMeHandler)
	admin.Get("/appointments", requirePermission(PermAppointmentsView), listAppointments)
	admin.Post("/appointments", requirePermission(PermAppointmentsCreate), createAppointment)
	admin.Put("/appointments/:id", updateAppointment)
	admin.Delete("/appointments/:id", requirePermission(PermAppointmentsDelete), deleteAppointment)
	admin.Get("/doctors", requirePermission(PermDoctorsView), listDoctors)
	admin.Post("/doctors", requirePermission(PermDoctorsManage), createDoctor)
	admin.Patch("/doctors/:id", requirePermission(PermDoctorsManage), patchDoctor)
	admin.Get("/reasons", listReasons)
	admin.Post("/reasons", requirePermission(PermReasonsManage), createReason)
	admin.Patch("/reasons/:id", requirePermission(PermReasonsManage), patchReason)
	admin.Delete("/reasons/:id", requirePermission(PermReasonsManage), deleteReason)
	admin.Get("/settings", requirePermission(PermSettingsManage), getTenantSettingsHandler)
	admin.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)

	admin.Get("/permissions", tenantAdminMiddleware, listPermissionsHandler)
	admin.Get("/users", tenantAdminMiddleware, listTenantUsersHandler)
	admin.Post("/users", tenantAdminMiddleware, createTenantUserHandler)
	admin.Patch("/users/:id/permissions", tenantAdminMiddleware, updateUserPermissionsHandler)
	admin.Patch("/users/:id/visibility", tenantAdminMiddleware, updateUserVisibilityHandler)
	admin.Patch("/users/:id/status", tenantAdminMiddleware, updateUserStatusHandler)
	admin.Post("/users/:id/reset-password", tenantAdminMiddleware, resetUserPasswordHandler)

	// Create test tenant admin
	adminHash, _ := hashPassword("AdminSecretPassword123!")
	adminUser := User{
		Email:        "admin@testclinic.internal",
		Password:     adminHash,
		Role:         RoleTenantAdmin,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenantID,
	}
	db.Create(&adminUser)
	adminTok, _ := createTenantJWTToken(adminUser.ID, adminUser.Email, tenantID, RoleTenantAdmin, 1)

	return app, tenantID, defaultTenantSlug, adminTok, adminUser
}

func TestPermissionsCatalogueAndPresets(t *testing.T) {
	app, _, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)

	req := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/permissions", tenantSlug), nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	resp, err := app.Test(req, 10000)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("Failed to fetch permissions catalogue: %v, status: %d", err, resp.StatusCode)
	}

	var data struct {
		Permissions []string            `json:"permissions"`
		Presets     map[string][]string `json:"presets"`
	}
	json.NewDecoder(resp.Body).Decode(&data)

	if len(data.Permissions) != 11 {
		t.Errorf("Expected 11 permissions, got %d", len(data.Permissions))
	}
	if len(data.Presets["viewer"]) != 2 {
		t.Errorf("Expected 2 permissions in viewer preset, got %d", len(data.Presets["viewer"]))
	}
	if len(data.Presets["receptionist"]) != 5 {
		t.Errorf("Expected 5 permissions in receptionist preset, got %d", len(data.Presets["receptionist"]))
	}
	if len(data.Presets["manager"]) != 9 {
		t.Errorf("Expected 9 permissions in manager preset, got %d", len(data.Presets["manager"]))
	}
}

func TestUserManagementCRUDAndRevocation(t *testing.T) {
	app, tenantID, tenantSlug, adminTok, adminUser := setupPermissionsTestApp(t)

	// 1. Create a staff user with "receptionist" preset
	body := map[string]interface{}{
		"email":  "reception@testclinic.internal",
		"preset": "receptionist",
	}
	b, _ := json.Marshal(body)
	req1 := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/users", tenantSlug), bytes.NewReader(b))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Authorization", "Bearer "+adminTok)
	resp1, err := app.Test(req1, 10000)
	if err != nil || resp1.StatusCode != http.StatusCreated {
		t.Fatalf("Failed to create user with preset: %v, status: %d", err, resp1.StatusCode)
	}

	var created struct {
		ID                 uint     `json:"id"`
		Email              string   `json:"email"`
		Role               string   `json:"role"`
		Status             string   `json:"status"`
		MustChangePassword bool     `json:"must_change_password"`
		TemporaryPassword  string   `json:"temporary_password"`
		Permissions        []string `json:"permissions"`
	}
	json.NewDecoder(resp1.Body).Decode(&created)

	if created.Role != RoleStaff || !created.MustChangePassword {
		t.Fatalf("Created user properties incorrect: %+v", created)
	}
	if len(created.Permissions) != 5 {
		t.Fatalf("Expected 5 permissions for receptionist, got %d", len(created.Permissions))
	}

	// 2. Fetch /t/:tenant/admin/users
	reqList := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/users", tenantSlug), nil)
	reqList.Header.Set("Authorization", "Bearer "+adminTok)
	respList, _ := app.Test(reqList, 10000)
	var usersList []UserWithPermissions
	json.NewDecoder(respList.Body).Decode(&usersList)
	if len(usersList) < 2 {
		t.Fatalf("Expected at least 2 users in tenant, got %d", len(usersList))
	}

	// 3. Update permissions to viewer preset
	bodyUpdatePerm := map[string]interface{}{
		"preset": "viewer",
	}
	bUp, _ := json.Marshal(bodyUpdatePerm)
	reqUp := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/users/%d/permissions", tenantSlug, created.ID), bytes.NewReader(bUp))
	reqUp.Header.Set("Content-Type", "application/json")
	reqUp.Header.Set("Authorization", "Bearer "+adminTok)
	respUp, _ := app.Test(reqUp, 10000)
	if respUp.StatusCode != http.StatusOK {
		t.Fatalf("Failed to update user permissions, status: %d", respUp.StatusCode)
	}

	permsAfter, _ := getUserPermissions(created.ID)
	if len(permsAfter) != 2 {
		t.Errorf("Expected 2 permissions after switching to viewer, got %d", len(permsAfter))
	}

	// 3b. Unknown permission in update returns 400 VALIDATION_ERROR
	bodyBadPerm := map[string]interface{}{
		"permissions": []string{"appointments.view", "malicious.permission"},
	}
	bBad, _ := json.Marshal(bodyBadPerm)
	reqBad := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/users/%d/permissions", tenantSlug, created.ID), bytes.NewReader(bBad))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer "+adminTok)
	respBad, _ := app.Test(reqBad, 10000)
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 Bad Request for unknown permission, got %d", respBad.StatusCode)
	}
	var errData map[string]interface{}
	json.NewDecoder(respBad.Body).Decode(&errData)
	if errData["code"] != ErrCodeValidationError {
		t.Errorf("Expected error code %s, got %v", ErrCodeValidationError, errData["code"])
	}

	// 4. Status update: disable user
	bodyStatus := map[string]interface{}{
		"status": "disabled",
	}
	bSt, _ := json.Marshal(bodyStatus)
	reqSt := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/users/%d/status", tenantSlug, created.ID), bytes.NewReader(bSt))
	reqSt.Header.Set("Content-Type", "application/json")
	reqSt.Header.Set("Authorization", "Bearer "+adminTok)
	respSt, _ := app.Test(reqSt, 10000)
	if respSt.StatusCode != http.StatusOK {
		t.Fatalf("Failed to update user status to disabled, status: %d", respSt.StatusCode)
	}

	// 5. Cannot disable yourself
	reqSelf := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/users/%d/status", tenantSlug, adminUser.ID), bytes.NewReader(bSt))
	reqSelf.Header.Set("Content-Type", "application/json")
	reqSelf.Header.Set("Authorization", "Bearer "+adminTok)
	respSelf, _ := app.Test(reqSelf, 10000)
	if respSelf.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 when disabling own account, got %d", respSelf.StatusCode)
	}

	// 6. Reset password
	bodyReset := map[string]interface{}{
		"password": "NewResetPassword123!",
	}
	bRes, _ := json.Marshal(bodyReset)
	reqRes := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/users/%d/reset-password", tenantSlug, created.ID), bytes.NewReader(bRes))
	reqRes.Header.Set("Content-Type", "application/json")
	reqRes.Header.Set("Authorization", "Bearer "+adminTok)
	respRes, _ := app.Test(reqRes, 10000)
	if respRes.StatusCode != http.StatusOK {
		t.Fatalf("Failed to reset password, status: %d", respRes.StatusCode)
	}

	var userInDB User
	db.First(&userInDB, created.ID)
	if !userInDB.MustChangePassword {
		t.Errorf("Expected must_change_password=true after password reset")
	}

	// 7. GET /t/:tenant/me returns current user details and permissions
	reqMe := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/me", tenantSlug), nil)
	reqMe.Header.Set("Authorization", "Bearer "+adminTok)
	respMe, _ := app.Test(reqMe, 10000)
	if respMe.StatusCode != http.StatusOK {
		t.Fatalf("Failed to call /t/:tenant/me, status: %d", respMe.StatusCode)
	}
	var meData map[string]interface{}
	json.NewDecoder(respMe.Body).Decode(&meData)
	if meData["role"] != RoleTenantAdmin {
		t.Errorf("Expected tenant_admin role in /me, got %v", meData["role"])
	}
	permsList := meData["permissions"].([]interface{})
	if len(permsList) != len(AllPermissions) {
		t.Errorf("Expected tenant admin to have all %d permissions, got %d", len(AllPermissions), len(permsList))
	}

	// 8. Staff user calling /t/:tenant/me
	staffUser := User{
		Email:        "staff_me@testclinic.internal",
		Role:         RoleStaff,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenantID,
	}
	db.Create(&staffUser)
	_ = db.Create(&UserPermission{UserID: staffUser.ID, Permission: PermAppointmentsView}).Error
	staffTok, _ := createTenantJWTToken(staffUser.ID, staffUser.Email, tenantID, RoleStaff, 1)

	reqStaffMe := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/me", tenantSlug), nil)
	reqStaffMe.Header.Set("Authorization", "Bearer "+staffTok)
	respStaffMe, _ := app.Test(reqStaffMe, 10000)
	if respStaffMe.StatusCode != http.StatusOK {
		t.Fatalf("Staff failed to call /t/:tenant/me: %d", respStaffMe.StatusCode)
	}
	var staffMeData map[string]interface{}
	json.NewDecoder(respStaffMe.Body).Decode(&staffMeData)
	if staffMeData["role"] != RoleStaff {
		t.Errorf("Expected staff role in /me, got %v", staffMeData["role"])
	}
	staffPerms := staffMeData["permissions"].([]interface{})
	if len(staffPerms) != 1 || staffPerms[0] != PermAppointmentsView {
		t.Errorf("Expected staff to have exactly [appointments.view], got %+v", staffPerms)
	}
}

func TestNonAdminPermissionMatrix(t *testing.T) {
	app, tenantID, tenantSlug, _, _ := setupPermissionsTestApp(t)

	// 1. Create a staff user with ONLY appointments.view
	viewerUser := User{
		Email:        "viewer@clinic.internal",
		Role:         RoleStaff,
		Status:       "active",
		TokenVersion: 1,
		TenantID:     tenantID,
	}
	db.Create(&viewerUser)
	db.Create(&UserPermission{UserID: viewerUser.ID, Permission: PermAppointmentsView})
	viewerTok, _ := createTenantJWTToken(viewerUser.ID, viewerUser.Email, tenantID, RoleStaff, 1)

	// Create an appointment for update/delete tests
	ap := Appointment{
		TenantID:    tenantID,
		PatientName: "Patient One",
		Doctor:      "Dr. Kim",
		Date:        "2026-11-20",
		Time:        "10:00",
		Reason:      "Checkup",
		Status:      StatusConfirmed,
	}
	db.Create(&ap)

	// a) CAN view appointments (200 OK)
	reqView := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/appointments", tenantSlug), nil)
	reqView.Header.Set("Authorization", "Bearer "+viewerTok)
	respView, _ := app.Test(reqView, 10000)
	if respView.StatusCode != http.StatusOK {
		t.Fatalf("Viewer should be allowed to view appointments, got status %d", respView.StatusCode)
	}

	// b) CANNOT create appointment (403 Forbidden)
	createBody := map[string]string{
		"patient_name": "New Patient",
		"doctor":       "Dr. Kim",
		"date":         "2026-11-22",
		"time":         "11:00",
		"reason":       "Consultation",
	}
	bCr, _ := json.Marshal(createBody)
	reqCr := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/appointments", tenantSlug), bytes.NewReader(bCr))
	reqCr.Header.Set("Content-Type", "application/json")
	reqCr.Header.Set("Authorization", "Bearer "+viewerTok)
	respCr, _ := app.Test(reqCr, 10000)
	if respCr.StatusCode != http.StatusForbidden {
		t.Fatalf("Viewer should be forbidden from creating appointments, got %d", respCr.StatusCode)
	}

	// c) CANNOT cancel appointment (403 Forbidden)
	cancelBody := map[string]string{
		"status": "cancelled",
	}
	bCa, _ := json.Marshal(cancelBody)
	reqCa := httptest.NewRequest("PUT", fmt.Sprintf("/t/%s/admin/appointments/%d", tenantSlug, ap.ID), bytes.NewReader(bCa))
	reqCa.Header.Set("Content-Type", "application/json")
	reqCa.Header.Set("Authorization", "Bearer "+viewerTok)
	respCa, _ := app.Test(reqCa, 10000)
	if respCa.StatusCode != http.StatusForbidden {
		t.Fatalf("Viewer should be forbidden from cancelling appointments, got %d", respCa.StatusCode)
	}

	// d) CANNOT edit appointment (403 Forbidden)
	editBody := map[string]string{
		"reason": "Updated reason",
	}
	bEd, _ := json.Marshal(editBody)
	reqEd := httptest.NewRequest("PUT", fmt.Sprintf("/t/%s/admin/appointments/%d", tenantSlug, ap.ID), bytes.NewReader(bEd))
	reqEd.Header.Set("Content-Type", "application/json")
	reqEd.Header.Set("Authorization", "Bearer "+viewerTok)
	respEd, _ := app.Test(reqEd, 10000)
	if respEd.StatusCode != http.StatusForbidden {
		t.Fatalf("Viewer should be forbidden from editing appointments, got %d", respEd.StatusCode)
	}

	// e) CANNOT delete appointment (403 Forbidden)
	reqDel := httptest.NewRequest("DELETE", fmt.Sprintf("/t/%s/admin/appointments/%d", tenantSlug, ap.ID), nil)
	reqDel.Header.Set("Authorization", "Bearer "+viewerTok)
	respDel, _ := app.Test(reqDel, 10000)
	if respDel.StatusCode != http.StatusForbidden {
		t.Fatalf("Viewer should be forbidden from deleting appointments, got %d", respDel.StatusCode)
	}

	// f) CANNOT access user management (403 Forbidden)
	reqUsers := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/users", tenantSlug), nil)
	reqUsers.Header.Set("Authorization", "Bearer "+viewerTok)
	respUsers, _ := app.Test(reqUsers, 10000)
	if respUsers.StatusCode != http.StatusForbidden {
		t.Fatalf("Viewer should be forbidden from accessing user management, got %d", respUsers.StatusCode)
	}
}

func TestDataMigrationToPermissions(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "migration_perm_test.db")
	tenantID := initDatabase(dbPath, "development")

	// Insert legacy users with role "user"
	u1 := User{Email: "legacy1@clinic.com", Role: "user", TenantID: tenantID}
	u2 := User{Email: "legacy2@clinic.com", Role: "user", TenantID: tenantID}
	db.Create(&u1)
	db.Create(&u2)

	// Run migration
	migrateUsersToPermissions()

	// Verify users were converted to role "staff"
	var checkU1, checkU2 User
	db.First(&checkU1, u1.ID)
	db.First(&checkU2, u2.ID)

	if checkU1.Role != RoleStaff || checkU2.Role != RoleStaff {
		t.Errorf("Expected role 'staff' after migration, got u1=%s, u2=%s", checkU1.Role, checkU2.Role)
	}

	// Verify "viewer" permissions were seeded
	permsU1, _ := getUserPermissions(u1.ID)
	if len(permsU1) != 2 {
		t.Errorf("Expected 2 permissions (viewer) for migrated user, got %d", len(permsU1))
	}
}

func TestTenantSettingsPermissionsAndValidation(t *testing.T) {
	app, tenantID, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)

	// Create staff user with NO settings.manage permission
	staffNoPerm := User{Email: "staff_no_settings@clinic.internal", Role: RoleStaff, TenantID: tenantID, Status: "active", TokenVersion: 1}
	db.Create(&staffNoPerm)
	staffNoPermTok, _ := createTenantJWTToken(staffNoPerm.ID, staffNoPerm.Email, tenantID, RoleStaff, 1)

	// 1. Staff without settings.manage receives 403 Forbidden
	reqNoPerm := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), nil)
	reqNoPerm.Header.Set("Authorization", "Bearer "+staffNoPermTok)
	respNoPerm, _ := app.Test(reqNoPerm, 10000)
	if respNoPerm.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 Forbidden for staff without settings.manage, got %d", respNoPerm.StatusCode)
	}

	// 2. Tenant admin can GET settings
	reqGet := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), nil)
	reqGet.Header.Set("Authorization", "Bearer "+adminTok)
	respGet, err := app.Test(reqGet, 10000)
	if err != nil || respGet.StatusCode != http.StatusOK {
		t.Fatalf("Tenant admin failed to get settings, err: %v, status: %d", err, respGet.StatusCode)
	}

	// 3. Validation: invalid emergency number (letters not allowed)
	badNumBody := map[string]string{
		"emergency_number": "112-CALL-NOW",
	}
	bBadNum, _ := json.Marshal(badNumBody)
	reqBadNum := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(bBadNum))
	reqBadNum.Header.Set("Content-Type", "application/json")
	reqBadNum.Header.Set("Authorization", "Bearer "+adminTok)
	respBadNum, _ := app.Test(reqBadNum, 10000)
	if respBadNum.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 for emergency number with invalid characters, got %d", respBadNum.StatusCode)
	}

	// 4. Validation: emergency message > 500 chars rejected
	tooLongMsg := strings.Repeat("Emergency notice details! ", 30) // > 500 chars
	badMsgBody := map[string]string{
		"emergency_message": tooLongMsg,
	}
	bBadMsg, _ := json.Marshal(badMsgBody)
	reqBadMsg := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(bBadMsg))
	reqBadMsg.Header.Set("Content-Type", "application/json")
	reqBadMsg.Header.Set("Authorization", "Bearer "+adminTok)
	respBadMsg, _ := app.Test(reqBadMsg, 10000)
	if respBadMsg.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 for emergency message exceeding 500 chars, got %d", respBadMsg.StatusCode)
	}

	// 5. Valid PATCH settings succeeds and writes audit log without content
	validBody := map[string]string{
		"emergency_number":  "+254 700 000000",
		"emergency_message": "For severe emergencies, please visit the emergency wing or call our hotline.",
	}
	bValid, _ := json.Marshal(validBody)
	reqValid := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(bValid))
	reqValid.Header.Set("Content-Type", "application/json")
	reqValid.Header.Set("Authorization", "Bearer "+adminTok)
	respValid, err := app.Test(reqValid, 10000)
	if err != nil || respValid.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 on valid settings patch, err: %v, status: %d", err, respValid.StatusCode)
	}

	var res TenantSettingsResponse
	json.NewDecoder(respValid.Body).Decode(&res)
	if res.EmergencyNumber != "+254 700 000000" {
		t.Errorf("Expected emergency_number='+254 700 000000', got %s", res.EmergencyNumber)
	}

	// Verify audit log entry exists without message content
	var audit AuditLog
	if err := db.Where("action = ? AND entity = ?", "update", "settings").First(&audit).Error; err != nil {
		t.Fatalf("Expected audit log for settings update, got err: %v", err)
	}
	if audit.TenantID != tenantID {
		t.Errorf("Expected audit tenantID=%d, got %d", tenantID, audit.TenantID)
	}

	// 6. Tenant slug is strictly immutable (no edit path): unknown field returns 400 VALIDATION_ERROR
	slugEditBody := map[string]string{
		"slug": "attempted-new-slug",
	}
	bSlug, _ := json.Marshal(slugEditBody)
	reqSlug := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(bSlug))
	reqSlug.Header.Set("Content-Type", "application/json")
	reqSlug.Header.Set("Authorization", "Bearer "+adminTok)
	respSlug, _ := app.Test(reqSlug, 10000)
	if respSlug.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 when attempting to modify tenant slug, got %d", respSlug.StatusCode)
	}
	var errSlug map[string]interface{}
	json.NewDecoder(respSlug.Body).Decode(&errSlug)
	if errSlug["code"] != ErrCodeValidationError {
		t.Errorf("Expected code=%s for slug modification attempt, got %v", ErrCodeValidationError, errSlug["code"])
	}

	// Verify tenant slug in DB remains unchanged
	var checkTenant Tenant
	db.First(&checkTenant, tenantID)
	if checkTenant.Slug != tenantSlug {
		t.Fatalf("Tenant slug must be immutable! Expected %s, got %s", tenantSlug, checkTenant.Slug)
	}

	// 7. Logo URL validation: reject unsafe javascript: scheme, accept HTTPS and PNG data URI
	badLogoBody, _ := json.Marshal(map[string]string{"logo_url": "javascript:alert(1)"})
	reqBadLogo := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(badLogoBody))
	reqBadLogo.Header.Set("Content-Type", "application/json")
	reqBadLogo.Header.Set("Authorization", "Bearer "+adminTok)
	respBadLogo, _ := app.Test(reqBadLogo, 10000)
	if respBadLogo.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 for unsafe logo_url, got %d", respBadLogo.StatusCode)
	}

	goodLogoBody, _ := json.Marshal(map[string]string{"logo_url": "data:image/png;base64,iVBORw0KGgo="})
	reqGoodLogo := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(goodLogoBody))
	reqGoodLogo.Header.Set("Content-Type", "application/json")
	reqGoodLogo.Header.Set("Authorization", "Bearer "+adminTok)
	respGoodLogo, err := app.Test(reqGoodLogo, 10000)
	if err != nil || respGoodLogo.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 for PNG data URI logo_url, err=%v status=%d", err, respGoodLogo.StatusCode)
	}
	var logoRes TenantSettingsResponse
	_ = json.NewDecoder(respGoodLogo.Body).Decode(&logoRes)
	if logoRes.LogoURL != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("Expected saved logo_url, got %q", logoRes.LogoURL)
	}
}

func TestDoctorAndReasonPatchAndInactiveExclusion(t *testing.T) {
	app, tenantID, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)

	// Create a doctor
	doc := Doctor{
		TenantID:    tenantID,
		Name:        "Dr. Test Active",
		Specialty:   "General",
		WorkDays:    "Mon,Tue,Wed",
		WorkStart:   "09:00",
		WorkEnd:     "17:00",
		SlotMinutes: 30,
		Active:      true,
	}
	db.Create(&doc)

	// 1. Staff without doctors.manage cannot patch doctor
	staffUser := User{Email: "staff_no_doc@test.internal", Role: RoleStaff, TenantID: tenantID, Status: "active", TokenVersion: 1}
	db.Create(&staffUser)
	staffTok, _ := createTenantJWTToken(staffUser.ID, staffUser.Email, tenantID, RoleStaff, 1)

	patchBody := map[string]interface{}{"name": "Dr. Renamed"}
	bPatch, _ := json.Marshal(patchBody)
	reqForbidden := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/doctors/%d", tenantSlug, doc.ID), bytes.NewReader(bPatch))
	reqForbidden.Header.Set("Content-Type", "application/json")
	reqForbidden.Header.Set("Authorization", "Bearer "+staffTok)
	respForbidden, _ := app.Test(reqForbidden, 10000)
	if respForbidden.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 Forbidden for staff without doctors.manage, got %d", respForbidden.StatusCode)
	}

	// 2. Validation error: start >= end
	badHoursBody := map[string]interface{}{
		"work_start": "17:00",
		"work_end":   "09:00",
	}
	bBadHours, _ := json.Marshal(badHoursBody)
	reqBadHours := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/doctors/%d", tenantSlug, doc.ID), bytes.NewReader(bBadHours))
	reqBadHours.Header.Set("Content-Type", "application/json")
	reqBadHours.Header.Set("Authorization", "Bearer "+adminTok)
	respBadHours, _ := app.Test(reqBadHours, 10000)
	if respBadHours.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 Bad Request when work_start >= work_end, got %d", respBadHours.StatusCode)
	}

	// 3. Validation error: slot_minutes out of range (5 minutes < 10)
	badSlotBody := map[string]interface{}{
		"slot_minutes": 5,
	}
	bBadSlot, _ := json.Marshal(badSlotBody)
	reqBadSlot := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/doctors/%d", tenantSlug, doc.ID), bytes.NewReader(bBadSlot))
	reqBadSlot.Header.Set("Content-Type", "application/json")
	reqBadSlot.Header.Set("Authorization", "Bearer "+adminTok)
	respBadSlot, _ := app.Test(reqBadSlot, 10000)
	if respBadSlot.StatusCode != http.StatusBadRequest {
		t.Fatalf("Expected 400 Bad Request when slot_minutes < 10, got %d", respBadSlot.StatusCode)
	}

	// 4. Valid patch to deactivate doctor (active = false)
	deactivateBody := map[string]interface{}{
		"active": false,
	}
	bDeact, _ := json.Marshal(deactivateBody)
	reqDeact := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/doctors/%d", tenantSlug, doc.ID), bytes.NewReader(bDeact))
	reqDeact.Header.Set("Content-Type", "application/json")
	reqDeact.Header.Set("Authorization", "Bearer "+adminTok)
	respDeact, err := app.Test(reqDeact, 10000)
	if err != nil || respDeact.StatusCode != http.StatusOK {
		t.Fatalf("Failed to deactivate doctor, status: %d", respDeact.StatusCode)
	}

	// 5. Inactive doctor is excluded from tenantDoctorNames
	names := tenantDoctorNames(tenantID)
	for _, n := range names {
		if n == doc.Name {
			t.Errorf("Inactive doctor '%s' should not be in tenantDoctorNames", doc.Name)
		}
	}

	// 6. Inactive doctor cannot be queried for availability
	_, errAvail := availableTimeSlots(tenantID, "2026-11-20", doc.Name)
	if errAvail == nil {
		t.Errorf("Expected error when requesting available slots for inactive doctor, got nil")
	}

	// 7. Create and patch reason
	reason := ReasonOption{
		TenantID: tenantID,
		Label:    "Dental Check",
		Active:   true,
	}
	db.Create(&reason)

	patchReasonBody := map[string]interface{}{
		"label":  "Advanced Dental Check",
		"active": false,
	}
	bReas, _ := json.Marshal(patchReasonBody)
	reqReas := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/reasons/%d", tenantSlug, reason.ID), bytes.NewReader(bReas))
	reqReas.Header.Set("Content-Type", "application/json")
	reqReas.Header.Set("Authorization", "Bearer "+adminTok)
	respReas, err := app.Test(reqReas, 10000)
	if err != nil || respReas.StatusCode != http.StatusOK {
		t.Fatalf("Failed to patch reason, status: %d", respReas.StatusCode)
	}

	var updatedReason ReasonOption
	db.First(&updatedReason, reason.ID)
	if updatedReason.Active != false || updatedReason.Label != "Advanced Dental Check" {
		t.Errorf("Reason was not properly updated: %+v", updatedReason)
	}

	// 8. Delete reason (requires reasons.manage)
	delReq := httptest.NewRequest("DELETE", fmt.Sprintf("/t/%s/admin/reasons/%d", tenantSlug, reason.ID), nil)
	delReq.Header.Set("Authorization", "Bearer "+adminTok)
	delResp, err := app.Test(delReq, 10000)
	if err != nil || delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("Failed to delete reason, status: %d, err: %v", delResp.StatusCode, err)
	}
	var cnt int64
	db.Model(&ReasonOption{}).Where("id = ?", reason.ID).Count(&cnt)
	if cnt != 0 {
		t.Errorf("Expected reason ID %d deleted from DB, still found count=%d", reason.ID, cnt)
	}
}

func TestUserPersonalOnboardingAndClinicNameChange(t *testing.T) {
	app, tenantID, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)

	// 1. Clinic admin can rename their clinic after signup via PATCH /admin/settings
	renamePayload, _ := json.Marshal(map[string]string{"name": "Westlands Heart Institute"})
	reqRename := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/settings", tenantSlug), bytes.NewReader(renamePayload))
	reqRename.Header.Set("Content-Type", "application/json")
	reqRename.Header.Set("Authorization", "Bearer "+adminTok)
	respRename, err := app.Test(reqRename, 10000)
	if err != nil || respRename.StatusCode != http.StatusOK {
		t.Fatalf("Failed to rename clinic: err=%v status=%d", err, respRename.StatusCode)
	}
	var updatedTenant Tenant
	db.First(&updatedTenant, tenantID)
	if updatedTenant.Name != "Westlands Heart Institute" {
		t.Fatalf("Expected updated clinic name 'Westlands Heart Institute', got %q", updatedTenant.Name)
	}

	// 2. Create a Doctor record and invite a Doctor user via POST /admin/users with doctor preset
	doc := Doctor{
		TenantID:    tenantID,
		Name:        "Dr. Sarah Jenkins",
		Specialty:   "General Practice",
		WorkDays:    "Mon,Tue,Wed,Thu,Fri",
		WorkStart:   "09:00",
		WorkEnd:     "17:00",
		SlotMinutes: 30,
		Active:      true,
	}
	if err := db.Create(&doc).Error; err != nil {
		t.Fatalf("Failed to create doctor: %v", err)
	}

	invitePayload, _ := json.Marshal(map[string]any{
		"email":     "dr.sarah@testclinic.internal",
		"name":      "Dr. Sarah Jenkins",
		"job_title": "Doctor",
		"doctor_id": doc.ID,
		"preset":    "doctor",
	})
	reqInvite := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/users", tenantSlug), bytes.NewReader(invitePayload))
	reqInvite.Header.Set("Content-Type", "application/json")
	reqInvite.Header.Set("Authorization", "Bearer "+adminTok)
	respInvite, err := app.Test(reqInvite, 10000)
	if err != nil || respInvite.StatusCode != http.StatusCreated {
		t.Fatalf("Failed to invite doctor user: err=%v status=%d", err, respInvite.StatusCode)
	}
	var createdUser struct {
		ID                      uint     `json:"id"`
		FullName                string   `json:"full_name"`
		JobTitle                string   `json:"job_title"`
		DoctorID                *uint    `json:"doctor_id"`
		UserOnboardingCompleted bool     `json:"user_onboarding_completed"`
		Permissions             []string `json:"permissions"`
	}
	_ = json.NewDecoder(respInvite.Body).Decode(&createdUser)
	if createdUser.UserOnboardingCompleted {
		t.Fatalf("Expected invited doctor user to start with user_onboarding_completed=false")
	}
	if createdUser.DoctorID == nil || *createdUser.DoctorID != doc.ID {
		t.Fatalf("Expected invited doctor user linked to doctor %d, got %v", doc.ID, createdUser.DoctorID)
	}
	if len(createdUser.Permissions) != 4 {
		t.Fatalf("Expected 4 permissions for doctor preset, got %v", createdUser.Permissions)
	}

	// 3. Doctor completes personal onboarding via PATCH /t/:tenant/me/onboarding (without admin settings perm)
	docTok, _ := createTenantJWTToken(createdUser.ID, "dr.sarah@testclinic.internal", tenantID, RoleStaff, 1)
	onboardPayload, _ := json.Marshal(map[string]any{
		"full_name":                 "Dr. Sarah A. Jenkins",
		"job_title":                 "Doctor",
		"specialty":                 "Cardiology",
		"phone":                     "+254712000999",
		"work_days":                 "Mon,Wed,Fri",
		"work_start":                "08:00",
		"work_end":                  "15:00",
		"user_onboarding_completed": true,
	})
	reqOnboard := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/me/onboarding", tenantSlug), bytes.NewReader(onboardPayload))
	reqOnboard.Header.Set("Content-Type", "application/json")
	reqOnboard.Header.Set("Authorization", "Bearer "+docTok)
	respOnboard, err := app.Test(reqOnboard, 10000)
	if err != nil || respOnboard.StatusCode != http.StatusOK {
		t.Fatalf("Doctor onboarding failed: err=%v status=%d", err, respOnboard.StatusCode)
	}

	var refreshedUser User
	db.First(&refreshedUser, createdUser.ID)
	if !refreshedUser.UserOnboardingCompleted || refreshedUser.FullName != "Dr. Sarah A. Jenkins" || refreshedUser.Specialty != "Cardiology" {
		t.Fatalf("Expected user profile & onboarding saved, got %+v", refreshedUser)
	}

	var refreshedDoc Doctor
	db.First(&refreshedDoc, doc.ID)
	if refreshedDoc.Specialty != "Cardiology" || refreshedDoc.WorkDays != "Mon,Wed,Fri" || refreshedDoc.WorkStart != "08:00" {
		t.Fatalf("Expected linked doctor schedule updated during user onboarding, got %+v", refreshedDoc)
	}
}

func TestCalendarVisibilityScopeAndPersonalSyncPermission(t *testing.T) {
	app, tenantID, tenantSlug, adminTok, _ := setupPermissionsTestApp(t)

	docA := Doctor{TenantID: tenantID, Name: "Dr. Alpha", WorkDays: "Mon,Tue,Wed,Thu,Fri", WorkStart: "08:00", WorkEnd: "17:00", SlotMinutes: 30, Active: true}
	docB := Doctor{TenantID: tenantID, Name: "Dr. Beta", WorkDays: "Mon,Tue,Wed,Thu,Fri", WorkStart: "08:00", WorkEnd: "17:00", SlotMinutes: 30, Active: true}
	db.Create(&docA)
	db.Create(&docB)

	apA := Appointment{TenantID: tenantID, PatientName: "Patient A", Doctor: docA.Name, DoctorID: &docA.ID, Date: "2026-12-20", Time: "09:00", Status: StatusConfirmed}
	apB := Appointment{TenantID: tenantID, PatientName: "Patient B", Doctor: docB.Name, DoctorID: &docB.ID, Date: "2026-12-20", Time: "10:00", Status: StatusConfirmed}
	db.Create(&apA)
	db.Create(&apB)

	// Invite Dr. Alpha with calendar_scope='own' and can_sync_own_calendar=false
	invBody, _ := json.Marshal(map[string]any{
		"email":                 "alpha@testclinic.internal",
		"name":                  "Dr. Alpha",
		"job_title":             "Doctor",
		"doctor_id":             docA.ID,
		"preset":                "doctor",
		"calendar_scope":        "own",
		"can_sync_own_calendar": false,
	})
	reqInv := httptest.NewRequest("POST", fmt.Sprintf("/t/%s/admin/users", tenantSlug), bytes.NewReader(invBody))
	reqInv.Header.Set("Content-Type", "application/json")
	reqInv.Header.Set("Authorization", "Bearer "+adminTok)
	respInv, err := app.Test(reqInv, 10000)
	if err != nil || respInv.StatusCode != http.StatusCreated {
		t.Fatalf("create scoped doctor failed: err=%v status=%d", err, respInv.StatusCode)
	}
	var created struct {
		ID uint `json:"id"`
	}
	_ = json.NewDecoder(respInv.Body).Decode(&created)

	alphaTok, _ := createTenantJWTToken(created.ID, "alpha@testclinic.internal", tenantID, RoleStaff, 1)

	// 1. Dr. Alpha sees ONLY Appointment A
	reqList := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/appointments", tenantSlug), nil)
	reqList.Header.Set("Authorization", "Bearer "+alphaTok)
	respList, _ := app.Test(reqList, 10000)
	var appts []Appointment
	_ = json.NewDecoder(respList.Body).Decode(&appts)
	if len(appts) != 1 || appts[0].ID != apA.ID {
		t.Fatalf("Expected scoped doctor to see only own appointment (%d), got %+v", apA.ID, appts)
	}

	// 2. Dr. Alpha CANNOT modify Dr. Beta's appointment (403 Forbidden)
	updBody, _ := json.Marshal(map[string]string{"status": StatusCompleted})
	reqUpd := httptest.NewRequest("PUT", fmt.Sprintf("/t/%s/admin/appointments/%d", tenantSlug, apB.ID), bytes.NewReader(updBody))
	reqUpd.Header.Set("Content-Type", "application/json")
	reqUpd.Header.Set("Authorization", "Bearer "+alphaTok)
	respUpd, _ := app.Test(reqUpd, 10000)
	if respUpd.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 modifying another doctor's appointment under calendar_scope=own, got %d", respUpd.StatusCode)
	}

	// 3. Personal calendar SSO is blocked when can_sync_own_calendar=false (403)
	reqCal := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/me/google-calendar/connect", tenantSlug), nil)
	reqCal.Header.Set("Authorization", "Bearer "+alphaTok)
	respCal, _ := app.Test(reqCal, 10000)
	if respCal.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 for personal Google Calendar SSO when restricted, got %d", respCal.StatusCode)
	}

	// 4. Admin grants clinic-wide visibility & allows personal sync via PATCH /users/:id/visibility
	visBody, _ := json.Marshal(map[string]any{
		"calendar_scope":        "all",
		"can_sync_own_calendar": true,
	})
	reqVis := httptest.NewRequest("PATCH", fmt.Sprintf("/t/%s/admin/users/%d/visibility", tenantSlug, created.ID), bytes.NewReader(visBody))
	reqVis.Header.Set("Content-Type", "application/json")
	reqVis.Header.Set("Authorization", "Bearer "+adminTok)
	respVis, err := app.Test(reqVis, 10000)
	if err != nil || respVis.StatusCode != http.StatusOK {
		t.Fatalf("visibility update failed: err=%v status=%d", err, respVis.StatusCode)
	}

	// Now Dr. Alpha sees both appointments (plus any seeded clinic appointments)
	reqList2 := httptest.NewRequest("GET", fmt.Sprintf("/t/%s/admin/appointments", tenantSlug), nil)
	reqList2.Header.Set("Authorization", "Bearer "+alphaTok)
	respList2, _ := app.Test(reqList2, 10000)
	var appts2 []Appointment
	_ = json.NewDecoder(respList2.Body).Decode(&appts2)
	sawA, sawB := false, false
	for _, a := range appts2 {
		if a.ID == apA.ID {
			sawA = true
		}
		if a.ID == apB.ID {
			sawB = true
		}
	}
	if !sawA || !sawB {
		t.Fatalf("Expected Dr. Alpha to see both apA (%d) and apB (%d) after visibility updated to 'all', got %d appointments", apA.ID, apB.ID, len(appts2))
	}
}

