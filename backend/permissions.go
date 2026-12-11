package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Permission constants
const (
	PermAppointmentsView    = "appointments.view"
	PermAppointmentsCreate  = "appointments.create"
	PermAppointmentsEdit    = "appointments.edit"
	PermAppointmentsConfirm = "appointments.confirm"
	PermAppointmentsCancel  = "appointments.cancel"
	PermAppointmentsDelete  = "appointments.delete"
	PermDoctorsView         = "doctors.view"
	PermDoctorsManage       = "doctors.manage"
	PermReasonsManage       = "reasons.manage"
	PermSettingsManage      = "settings.manage"
	PermBillingView         = "billing.view"
	PermBillingManage       = "billing.manage"
	PermNotificationsSend   = "notifications.send"

	// Clinical permissions (4.3)
	PermPatientsView       = "patients.view"
	PermPatientsManage     = "patients.manage"
	PermRecordsView        = "records.view"
	PermRecordsWrite       = "records.write"
	PermPrescriptionsWrite = "prescriptions.write"
	PermFlowView           = "flow.view"
	PermFlowManage         = "flow.manage"
)

var ClinicalPermissions = []string{
	PermPatientsView,
	PermPatientsManage,
	PermRecordsView,
	PermRecordsWrite,
	PermPrescriptionsWrite,
	PermFlowView,
	PermFlowManage,
}

var AllPermissions = []string{
	PermAppointmentsView,
	PermAppointmentsCreate,
	PermAppointmentsEdit,
	PermAppointmentsConfirm,
	PermAppointmentsCancel,
	PermAppointmentsDelete,
	PermDoctorsView,
	PermDoctorsManage,
	PermReasonsManage,
	PermSettingsManage,
	PermBillingView,
	PermBillingManage,
	PermNotificationsSend,
	PermPatientsView,
	PermPatientsManage,
	PermRecordsView,
	PermRecordsWrite,
	PermPrescriptionsWrite,
	PermFlowView,
	PermFlowManage,
}

var ValidPermissionsMap = map[string]bool{
	PermAppointmentsView:    true,
	PermAppointmentsCreate:  true,
	PermAppointmentsEdit:    true,
	PermAppointmentsConfirm: true,
	PermAppointmentsCancel:  true,
	PermAppointmentsDelete:  true,
	PermDoctorsView:         true,
	PermDoctorsManage:       true,
	PermReasonsManage:       true,
	PermSettingsManage:      true,
	PermBillingView:         true,
	PermBillingManage:       true,
	PermNotificationsSend:   true,
	PermPatientsView:        true,
	PermPatientsManage:      true,
	PermRecordsView:         true,
	PermRecordsWrite:        true,
	PermPrescriptionsWrite:  true,
	PermFlowView:            true,
	PermFlowManage:          true,
}

var PermissionPresets = map[string][]string{
	"viewer": {
		PermAppointmentsView,
		PermDoctorsView,
	},
	"receptionist": {
		PermAppointmentsView,
		PermAppointmentsCreate,
		PermAppointmentsEdit,
		PermAppointmentsConfirm,
		PermAppointmentsCancel,
		PermDoctorsView,
		PermPatientsView,
		PermPatientsManage,
		PermFlowView,
		PermFlowManage,
	},
	"clinician": {
		PermPatientsView,
		PermRecordsView,
		PermRecordsWrite,
		PermPrescriptionsWrite,
		PermFlowView,
	},
	"doctor": {
		PermAppointmentsView,
		PermAppointmentsCreate,
		PermAppointmentsEdit,
		PermDoctorsView,
		PermPatientsView,
		PermRecordsView,
		PermRecordsWrite,
		PermPrescriptionsWrite,
		PermFlowView,
	},
	"manager": {
		PermAppointmentsView,
		PermAppointmentsCreate,
		PermAppointmentsEdit,
		PermAppointmentsConfirm,
		PermAppointmentsCancel,
		PermAppointmentsDelete,
		PermDoctorsView,
		PermDoctorsManage,
		PermReasonsManage,
		PermSettingsManage,
		PermPatientsView,
		PermPatientsManage,
		PermFlowView,
		PermFlowManage,
		PermRecordsView,
	},
}

type ClinicalAccessLostUser struct {
	ID       uint   `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"full_name,omitempty"`
}

func hashInviteToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func generateInviteToken() (raw string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, hashInviteToken(raw), nil
}

type UserPermission struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	UserID     uint      `gorm:"uniqueIndex:idx_user_perm;not null" json:"user_id"`
	Permission string    `gorm:"uniqueIndex:idx_user_perm;size:100;not null" json:"permission"`
	CreatedAt  time.Time `json:"created_at"`
}

type UserWithPermissions struct {
	ID                      uint      `json:"id"`
	Email                   string    `json:"email"`
	FullName                string    `json:"full_name,omitempty"`
	JobTitle                string    `json:"job_title,omitempty"`
	Specialty               string    `json:"specialty,omitempty"`
	Phone                   string    `json:"phone,omitempty"`
	DoctorID                *uint     `json:"doctor_id,omitempty"`
	UserOnboardingCompleted bool      `json:"user_onboarding_completed"`
	CalendarScope           string    `json:"calendar_scope"`
	CanSyncOwnCalendar      bool      `json:"can_sync_own_calendar"`
	GoogleCalendarID        string    `json:"google_calendar_id,omitempty"`
	GoogleConnectedEmail    string    `json:"google_connected_email,omitempty"`
	GoogleCalendarConnected bool      `json:"google_calendar_connected"`
	Role                    string    `json:"role"`
	Status                  string    `json:"status"`
	MustChangePassword      bool      `json:"must_change_password"`
	TokenVersion            int       `json:"token_version"`
	TenantID                uint      `json:"tenant_id"`
	Permissions             []string  `json:"permissions"`
	CreatedAt               time.Time `json:"created_at"`
}

// getUserPermissions returns the permissions slice for a user
func getUserPermissions(userID uint) ([]string, error) {
	var perms []UserPermission
	if err := db.Where("user_id = ?", userID).Find(&perms).Error; err != nil {
		return nil, err
	}
	result := make([]string, len(perms))
	for i, p := range perms {
		result[i] = p.Permission
	}
	return result, nil
}

// resolveEffectivePermissions returns AllPermissions for tenant_admin or explicit DB permissions for staff
func resolveEffectivePermissions(user User) []string {
	if user.Role == RoleTenantAdmin {
		return append([]string(nil), AllPermissions...)
	}
	perms, err := getUserPermissions(user.ID)
	if err != nil || perms == nil {
		return []string{}
	}
	return perms
}

// assignUserPermissions idempotently grants valid permissions to a user inside the provided DB/tx
func assignUserPermissions(tx *gorm.DB, userID uint, perms []string) error {
	if tx == nil || userID == 0 || len(perms) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(perms))
	for _, raw := range perms {
		p := strings.TrimSpace(raw)
		if p == "" || !ValidPermissionsMap[p] || seen[p] {
			continue
		}
		seen[p] = true
		var cnt int64
		if err := tx.Model(&UserPermission{}).Where("user_id = ? AND permission = ?", userID, p).Count(&cnt).Error; err != nil {
			return err
		}
		if cnt == 0 {
			if err := tx.Create(&UserPermission{
				UserID:     userID,
				Permission: p,
			}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// hasPermission checks if the authenticated user has a specific permission
func hasPermission(c *fiber.Ctx, perm string) bool {
	role, _ := c.Locals("role").(string)
	if role == RoleTenantAdmin {
		return true // tenant_admin implicitly has all permissions within tenant
	}

	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return false
	}

	var count int64
	db.Model(&UserPermission{}).Where("user_id = ? AND permission = ?", userID, perm).Count(&count)
	return count > 0
}

// requirePermission ensures the caller has the required permission for the current tenant route
func requirePermission(perm string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if err := validateTenantUser(c); err != nil {
			return err
		}

		role, _ := c.Locals("role").(string)
		// tenant_admin implicitly has all permissions within their tenant
		if role == RoleTenantAdmin {
			return c.Next()
		}

		if !hasPermission(c, perm) {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, fmt.Sprintf("permission denied: missing '%s'", perm))
		}

		return c.Next()
	}
}

// listPermissionsHandler returns catalogue of all permissions, groups, and presets
func listPermissionsHandler(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"permissions": AllPermissions,
		"presets":     PermissionPresets,
		"groups": fiber.Map{
			"scheduling": []string{
				PermAppointmentsView,
				PermAppointmentsCreate,
				PermAppointmentsEdit,
				PermAppointmentsCancel,
				PermAppointmentsDelete,
				PermDoctorsView,
				PermDoctorsManage,
				PermReasonsManage,
				PermSettingsManage,
				PermBillingView,
				PermBillingManage,
			},
			"clinical": ClinicalPermissions,
		},
	})
}

// listTenantUsersHandler returns all users belonging to this tenant with their permissions
func listTenantUsersHandler(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(uint)

	var users []User
	if err := db.Where("tenant_id = ? AND role <> ?", tenantID, RolePlatformAdmin).Order("created_at DESC").Find(&users).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to query users")
	}

	result := make([]UserWithPermissions, len(users))
	for i, u := range users {
		var perms []string
		if u.Role == RoleTenantAdmin {
			perms = AllPermissions
		} else {
			perms, _ = getUserPermissions(u.ID)
		}

		scope := u.CalendarScope
		if scope == "" {
			scope = "all"
		}
		result[i] = UserWithPermissions{
			ID:                      u.ID,
			Email:                   u.Email,
			FullName:                u.FullName,
			JobTitle:                u.JobTitle,
			Specialty:               u.Specialty,
			Phone:                   u.Phone,
			DoctorID:                u.DoctorID,
			UserOnboardingCompleted: u.UserOnboardingCompleted,
			CalendarScope:           scope,
			CanSyncOwnCalendar:      u.CanSyncOwnCalendar,
			GoogleCalendarID:        u.GoogleCalendarID,
			GoogleConnectedEmail:    u.GoogleConnectedEmail,
			GoogleCalendarConnected: strings.TrimSpace(u.GoogleCalendarToken) != "",
			Role:                    u.Role,
			Status:                  u.Status,
			MustChangePassword:      u.MustChangePassword,
			TokenVersion:            u.TokenVersion,
			TenantID:                u.TenantID,
			Permissions:             perms,
			CreatedAt:               u.CreatedAt,
		}
	}

	return c.JSON(result)
}

type createTenantUserReq struct {
	Email              string   `json:"email"`
	Name               string   `json:"name,omitempty"`
	JobTitle           string   `json:"job_title,omitempty"`
	Specialty          string   `json:"specialty,omitempty"`
	Phone              string   `json:"phone,omitempty"`
	DoctorID           *uint    `json:"doctor_id,omitempty"`
	CalendarScope      string   `json:"calendar_scope,omitempty"`
	CanSyncOwnCalendar *bool    `json:"can_sync_own_calendar,omitempty"`
	Password           string   `json:"password,omitempty"`
	Preset             string   `json:"preset,omitempty"`
	Permissions        []string `json:"permissions,omitempty"`
}

func generateTempPassword() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "TempPass!" + hex.EncodeToString(b)
}

// createTenantUserHandler creates a new staff user with permissions and temporary password
func createTenantUserHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	tenantID := c.Locals("tenant_id").(uint)

	var req createTenantUserReq
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}

	cleanEmail := strings.ToLower(strings.TrimSpace(req.Email))
	if cleanEmail == "" {
		return fiber.NewError(fiber.StatusBadRequest, "email is required")
	}
	if _, err := mail.ParseAddress(cleanEmail); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid email address")
	}

	tempPassword := strings.TrimSpace(req.Password)
	if tempPassword == "" {
		tempPassword = generateTempPassword()
	} else {
		if err := validatePasswordPolicy(tempPassword); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, err.Error())
		}
	}

	// Resolve permissions
	var permsToAssign []string
	presetKey := strings.ToLower(strings.TrimSpace(req.Preset))
	if presetKey != "" {
		presetPerms, ok := PermissionPresets[presetKey]
		if !ok {
			return fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("invalid preset '%s'", req.Preset))
		}
		permsToAssign = presetPerms
	} else if len(req.Permissions) > 0 {
		permsToAssign = req.Permissions
	} else {
		permsToAssign = PermissionPresets["viewer"]
	}

	// Validate permissions: unknown permissions return 400 VALIDATION_ERROR instead of being dropped
	cleanPerms := make([]string, 0, len(permsToAssign))
	seen := make(map[string]bool)
	for _, p := range permsToAssign {
		p = strings.TrimSpace(p)
		if !ValidPermissionsMap[p] {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("unknown permission '%s'", p))
		}
		if !seen[p] {
			cleanPerms = append(cleanPerms, p)
			seen[p] = true
		}
	}

	hashed, err := hashPassword(tempPassword)
	if err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to hash password")
	}

	var linkedDocID *uint
	if req.DoctorID != nil && *req.DoctorID > 0 {
		var doc Doctor
		if err := db.Where("id = ? AND tenant_id = ?", *req.DoctorID, tenantID).First(&doc).Error; err != nil {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "linked doctor not found in this clinic")
		}
		linkedDocID = &doc.ID
	}

	calScope := strings.ToLower(strings.TrimSpace(req.CalendarScope))
	if calScope != "own" {
		calScope = "all"
	}
	canSyncOwn := true
	if req.CanSyncOwnCalendar != nil {
		canSyncOwn = *req.CanSyncOwnCalendar
	}

	inviteToken, inviteHash, invErr := generateInviteToken()
	if invErr != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to generate invite token")
	}
	inviteExp := time.Now().UTC().Add(7 * 24 * time.Hour)

	newUser := User{
		Email:                   cleanEmail,
		FullName:                strings.TrimSpace(req.Name),
		JobTitle:                strings.TrimSpace(req.JobTitle),
		Specialty:               strings.TrimSpace(req.Specialty),
		Phone:                   strings.TrimSpace(req.Phone),
		DoctorID:                linkedDocID,
		UserOnboardingCompleted: false,
		CalendarScope:           calScope,
		CanSyncOwnCalendar:      canSyncOwn,
		Password:                hashed,
		Role:                    RoleStaff,
		Status:                  "active",
		MustChangePassword:      true,
		TokenVersion:            1,
		TenantID:                tenantID,
		InviteTokenHash:         inviteHash,
		InviteTokenExpiresAt:    &inviteExp,
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&newUser).Error; err != nil {
			return err
		}
		if !canSyncOwn {
			_ = tx.Model(&newUser).Update("can_sync_own_calendar", false).Error
		}
		return assignUserPermissions(tx, newUser.ID, cleanPerms)
	})

	if err != nil {
		return fiber.NewError(fiber.StatusConflict, "user already exists or database error")
	}

	defer recordAuditLog(actorID, actorRole, tenantID, "create", "user", newUser.ID, c.IP())

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"id":                        newUser.ID,
		"email":                     newUser.Email,
		"full_name":                 newUser.FullName,
		"job_title":                 newUser.JobTitle,
		"specialty":                 newUser.Specialty,
		"phone":                     newUser.Phone,
		"doctor_id":                 newUser.DoctorID,
		"user_onboarding_completed": newUser.UserOnboardingCompleted,
		"calendar_scope":            newUser.CalendarScope,
		"can_sync_own_calendar":     canSyncOwn,
		"google_calendar_connected": false,
		"role":                      newUser.Role,
		"status":                    newUser.Status,
		"must_change_password":      newUser.MustChangePassword,
		"temporary_password":        tempPassword,
		"invite_token":              inviteToken,
		"permissions":               cleanPerms,
	})
}

type updatePermissionsReq struct {
	Preset      string   `json:"preset,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// updateUserPermissionsHandler replaces user's permissions and bumps token_version
func updateUserPermissionsHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	tenantID := c.Locals("tenant_id").(uint)

	idStr := c.Params("id")
	targetID, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil || targetID == 0 {
		return fiber.NewError(fiber.StatusBadRequest, "invalid user id")
	}

	var targetUser User
	if err := db.Where("id = ? AND tenant_id = ?", targetID, tenantID).First(&targetUser).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "user not found in tenant")
	}

	if targetUser.Role == RolePlatformAdmin {
		return fiber.NewError(fiber.StatusForbidden, "cannot modify platform admin")
	}

	if targetUser.Role == RoleTenantAdmin {
		return fiber.NewError(fiber.StatusBadRequest, "tenant admin has full access; cannot set permissions")
	}

	var req updatePermissionsReq
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}

	var permsToAssign []string
	presetKey := strings.ToLower(strings.TrimSpace(req.Preset))
	if presetKey != "" {
		presetPerms, ok := PermissionPresets[presetKey]
		if !ok {
			return fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("invalid preset '%s'", req.Preset))
		}
		permsToAssign = presetPerms
	} else if req.Permissions != nil {
		permsToAssign = req.Permissions
	} else {
		return fiber.NewError(fiber.StatusBadRequest, "preset or permissions array required")
	}

	cleanPerms := make([]string, 0, len(permsToAssign))
	seen := make(map[string]bool)
	for _, p := range permsToAssign {
		p = strings.TrimSpace(p)
		if !ValidPermissionsMap[p] {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("unknown permission '%s'", p))
		}
		if !seen[p] {
			cleanPerms = append(cleanPerms, p)
			seen[p] = true
		}
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", targetUser.ID).Delete(&UserPermission{}).Error; err != nil {
			return err
		}
		for _, p := range cleanPerms {
			up := UserPermission{
				UserID:     targetUser.ID,
				Permission: p,
			}
			if err := tx.Create(&up).Error; err != nil {
				return err
			}
		}
		targetUser.TokenVersion++
		return tx.Model(&targetUser).Update("token_version", targetUser.TokenVersion).Error
	})

	if err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to update permissions")
	}

	defer recordAuditLog(actorID, actorRole, tenantID, "update_permissions", "user", targetUser.ID, c.IP())

	return c.JSON(fiber.Map{
		"message":       "permissions updated successfully",
		"id":            targetUser.ID,
		"token_version": targetUser.TokenVersion,
		"permissions":   cleanPerms,
	})
}

type updateStatusReq struct {
	Status string `json:"status"`
}

// updateUserStatusHandler enables or disables a tenant user, bumping token_version
func updateUserStatusHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	tenantID := c.Locals("tenant_id").(uint)

	idStr := c.Params("id")
	targetID, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil || targetID == 0 {
		return fiber.NewError(fiber.StatusBadRequest, "invalid user id")
	}

	var req updateStatusReq
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}

	newStatus := strings.ToLower(strings.TrimSpace(req.Status))
	if newStatus != "active" && newStatus != "disabled" {
		return fiber.NewError(fiber.StatusBadRequest, "status must be 'active' or 'disabled'")
	}

	var targetUser User
	if err := db.Where("id = ? AND tenant_id = ?", targetID, tenantID).First(&targetUser).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "user not found in tenant")
	}

	if targetUser.Role == RolePlatformAdmin {
		return fiber.NewError(fiber.StatusForbidden, "cannot modify platform admin")
	}

	// Cannot disable yourself
	if targetUser.ID == actorID && newStatus == "disabled" {
		return fiber.NewError(fiber.StatusBadRequest, "cannot disable your own account")
	}

	// Cannot disable the last active tenant_admin
	if targetUser.Role == RoleTenantAdmin && newStatus == "disabled" {
		var activeAdminCount int64
		db.Model(&User{}).Where("tenant_id = ? AND role = ? AND status = ?", tenantID, RoleTenantAdmin, "active").Count(&activeAdminCount)
		if activeAdminCount <= 1 {
			return fiber.NewError(fiber.StatusBadRequest, "cannot disable the last active tenant admin")
		}
	}

	targetUser.Status = newStatus
	targetUser.TokenVersion++
	if err := db.Save(&targetUser).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to update user status")
	}

	defer recordAuditLog(actorID, actorRole, tenantID, "update_status", "user", targetUser.ID, c.IP())

	return c.JSON(fiber.Map{
		"message":       "user status updated successfully",
		"id":            targetUser.ID,
		"status":        targetUser.Status,
		"token_version": targetUser.TokenVersion,
	})
}

type resetPasswordReq struct {
	Password string `json:"password,omitempty"`
}

// resetUserPasswordHandler resets user password, setting must_change_password and bumping token_version
func resetUserPasswordHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	tenantID := c.Locals("tenant_id").(uint)

	idStr := c.Params("id")
	targetID, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil || targetID == 0 {
		return fiber.NewError(fiber.StatusBadRequest, "invalid user id")
	}

	var targetUser User
	if err := db.Where("id = ? AND tenant_id = ?", targetID, tenantID).First(&targetUser).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "user not found in tenant")
	}

	if targetUser.Role == RolePlatformAdmin {
		return fiber.NewError(fiber.StatusForbidden, "cannot modify platform admin")
	}

	var req resetPasswordReq
	_ = c.BodyParser(&req)

	tempPassword := strings.TrimSpace(req.Password)
	if tempPassword == "" {
		tempPassword = generateTempPassword()
	} else {
		if err := validatePasswordPolicy(tempPassword); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, err.Error())
		}
	}

	hashed, err := hashPassword(tempPassword)
	if err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to hash password")
	}

	targetUser.Password = hashed
	targetUser.MustChangePassword = true
	targetUser.TokenVersion++
	if err := db.Save(&targetUser).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to reset password")
	}

	defer recordAuditLog(actorID, actorRole, tenantID, "reset_password", "user", targetUser.ID, c.IP())

	return c.JSON(fiber.Map{
		"message":            "password reset successfully",
		"id":                 targetUser.ID,
		"temporary_password": tempPassword,
		"token_version":      targetUser.TokenVersion,
	})
}

// getTenantMeHandler returns current user's role, permissions, and must_change_password
func getTenantMeHandler(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(uint)

	var user User
	if err := db.First(&user, userID).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "user not found")
	}

	var perms []string
	if user.Role == RoleTenantAdmin {
		perms = AllPermissions
	} else {
		perms, _ = getUserPermissions(user.ID)
	}

	calScope := user.CalendarScope
	if calScope == "" {
		calScope = "all"
	}

	var lostClinicalUsers []ClinicalAccessLostUser
	if user.Role == RoleTenantAdmin && user.TenantID > 0 {
		var tenant Tenant
		if err := db.First(&tenant, user.TenantID).Error; err == nil && !tenant.ClinicalMigrationDismissed && strings.TrimSpace(tenant.ClinicalMigrationNotice) != "" {
			_ = json.Unmarshal([]byte(tenant.ClinicalMigrationNotice), &lostClinicalUsers)
		}
	}

	resp := fiber.Map{
		"id":                        user.ID,
		"email":                     user.Email,
		"full_name":                 user.FullName,
		"job_title":                 user.JobTitle,
		"specialty":                 user.Specialty,
		"phone":                     user.Phone,
		"doctor_id":                 user.DoctorID,
		"user_onboarding_completed": user.UserOnboardingCompleted,
		"calendar_scope":            calScope,
		"can_sync_own_calendar":     user.CanSyncOwnCalendar,
		"google_calendar_id":        user.GoogleCalendarID,
		"google_connected_email":    user.GoogleConnectedEmail,
		"google_calendar_connected": strings.TrimSpace(user.GoogleCalendarToken) != "",
		"role":                      user.Role,
		"status":                    user.Status,
		"must_change_password":      user.MustChangePassword,
		"permissions":               perms,
	}
	if len(lostClinicalUsers) > 0 {
		resp["clinical_migration_lost_users"] = lostClinicalUsers
	}
	return c.JSON(resp)
}

func dismissClinicalAccessNoticeHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	if err := db.Model(&Tenant{}).Where("id = ?", tenantID).Update("clinical_migration_dismissed", true).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to dismiss notice")
	}
	return c.JSON(fiber.Map{"dismissed": true})
}

// updateMyOnboardingHandler saves the logged-in user's personal profile, optional linked doctor schedule, and personal onboarding state
func updateMyOnboardingHandler(c *fiber.Ctx) error {
	userID, _ := c.Locals("user_id").(uint)
	tenantID, _ := c.Locals("tenant_id").(uint)
	if userID == 0 || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "missing user session")
	}

	var user User
	if err := db.Where("id = ? AND tenant_id = ?", userID, tenantID).First(&user).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "user not found")
	}

	var req struct {
		FullName                *string `json:"full_name"`
		JobTitle                *string `json:"job_title"`
		Specialty               *string `json:"specialty"`
		Phone                   *string `json:"phone"`
		DoctorID                *uint   `json:"doctor_id"`
		UserOnboardingCompleted *bool   `json:"user_onboarding_completed"`
		WorkDays                *string `json:"work_days"`
		WorkStart               *string `json:"work_start"`
		WorkEnd                 *string `json:"work_end"`
		SlotMinutes             *int    `json:"slot_minutes"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid onboarding payload")
	}

	if req.FullName != nil {
		cleanName := strings.TrimSpace(*req.FullName)
		if len(cleanName) > 255 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "full_name must be at most 255 characters")
		}
		user.FullName = cleanName
	}
	if req.JobTitle != nil {
		user.JobTitle = strings.TrimSpace(*req.JobTitle)
	}
	if req.Specialty != nil {
		user.Specialty = strings.TrimSpace(*req.Specialty)
	}
	if req.Phone != nil {
		user.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.DoctorID != nil {
		if *req.DoctorID == 0 {
			user.DoctorID = nil
		} else {
			var doc Doctor
			if err := db.Where("id = ? AND tenant_id = ?", *req.DoctorID, tenantID).First(&doc).Error; err != nil {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "selected doctor profile not found in clinic")
			}
			user.DoctorID = &doc.ID
			if user.FullName == "" {
				user.FullName = doc.Name
			}
			if user.Specialty == "" && doc.Specialty != "" {
				user.Specialty = doc.Specialty
			}
		}
	}
	if req.UserOnboardingCompleted != nil {
		user.UserOnboardingCompleted = *req.UserOnboardingCompleted
	}

	if err := db.Save(&user).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save user onboarding")
	}

	// If this user is linked to a Doctor profile in this clinic, allow updating their own clinical schedule fields
	if user.DoctorID != nil && *user.DoctorID > 0 {
		docUpdates := map[string]interface{}{}
		if req.Specialty != nil && strings.TrimSpace(*req.Specialty) != "" {
			docUpdates["specialty"] = strings.TrimSpace(*req.Specialty)
		}
		if req.WorkDays != nil && strings.TrimSpace(*req.WorkDays) != "" {
			docUpdates["work_days"] = strings.TrimSpace(*req.WorkDays)
		}
		if req.WorkStart != nil && strings.TrimSpace(*req.WorkStart) != "" {
			docUpdates["work_start"] = strings.TrimSpace(*req.WorkStart)
		}
		if req.WorkEnd != nil && strings.TrimSpace(*req.WorkEnd) != "" {
			docUpdates["work_end"] = strings.TrimSpace(*req.WorkEnd)
		}
		if req.SlotMinutes != nil && *req.SlotMinutes >= 10 && *req.SlotMinutes <= 120 {
			docUpdates["slot_minutes"] = *req.SlotMinutes
		}
		if len(docUpdates) > 0 {
			_ = db.Model(&Doctor{}).Where("id = ? AND tenant_id = ?", *user.DoctorID, tenantID).Updates(docUpdates).Error
		}
	}

	recordAuditLog(user.ID, user.Role, tenantID, "update", "user_onboarding", user.ID, c.IP())

	var perms []string
	if user.Role == RoleTenantAdmin {
		perms = AllPermissions
	} else {
		perms, _ = getUserPermissions(user.ID)
	}

	calScope := user.CalendarScope
	if calScope == "" {
		calScope = "all"
	}

	var lostClinicalUsers []ClinicalAccessLostUser
	if user.Role == RoleTenantAdmin && user.TenantID > 0 {
		var tenant Tenant
		if err := db.First(&tenant, user.TenantID).Error; err == nil && !tenant.ClinicalMigrationDismissed && strings.TrimSpace(tenant.ClinicalMigrationNotice) != "" {
			_ = json.Unmarshal([]byte(tenant.ClinicalMigrationNotice), &lostClinicalUsers)
		}
	}

	resp := fiber.Map{
		"id":                        user.ID,
		"email":                     user.Email,
		"full_name":                 user.FullName,
		"job_title":                 user.JobTitle,
		"specialty":                 user.Specialty,
		"phone":                     user.Phone,
		"doctor_id":                 user.DoctorID,
		"user_onboarding_completed": user.UserOnboardingCompleted,
		"calendar_scope":            calScope,
		"can_sync_own_calendar":     user.CanSyncOwnCalendar,
		"google_calendar_id":        user.GoogleCalendarID,
		"google_connected_email":    user.GoogleConnectedEmail,
		"google_calendar_connected": strings.TrimSpace(user.GoogleCalendarToken) != "",
		"role":                      user.Role,
		"status":                    user.Status,
		"must_change_password":      user.MustChangePassword,
		"permissions":               perms,
	}
	if len(lostClinicalUsers) > 0 {
		resp["clinical_migration_lost_users"] = lostClinicalUsers
	}
	return c.JSON(resp)
}

// updateUserVisibilityHandler allows tenant admin to configure who can see which calendars/schedules and whether a user can sync their own calendar
func updateUserVisibilityHandler(c *fiber.Ctx) error {
	actorID, actorRole := getActorInfo(c)
	tenantID := c.Locals("tenant_id").(uint)

	targetID, err := strconv.Atoi(c.Params("id"))
	if err != nil || targetID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid user id")
	}

	var targetUser User
	if err := db.Where("id = ? AND tenant_id = ?", targetID, tenantID).First(&targetUser).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "user not found in this clinic")
	}

	var req struct {
		CalendarScope      *string `json:"calendar_scope"`
		CanSyncOwnCalendar *bool   `json:"can_sync_own_calendar"`
		DoctorID           *uint   `json:"doctor_id"`
		JobTitle           *string `json:"job_title"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid visibility payload")
	}

	updates := map[string]interface{}{}
	if req.CalendarScope != nil {
		scope := strings.ToLower(strings.TrimSpace(*req.CalendarScope))
		if scope != "all" && scope != "own" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "calendar_scope must be 'all' or 'own'")
		}
		if targetUser.Role == RoleTenantAdmin && scope == "own" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "clinic administrator always has clinic-wide visibility")
		}
		updates["calendar_scope"] = scope
		targetUser.CalendarScope = scope
	}
	if req.CanSyncOwnCalendar != nil {
		updates["can_sync_own_calendar"] = *req.CanSyncOwnCalendar
		targetUser.CanSyncOwnCalendar = *req.CanSyncOwnCalendar
	}
	if req.JobTitle != nil {
		jt := strings.TrimSpace(*req.JobTitle)
		updates["job_title"] = jt
		targetUser.JobTitle = jt
	}
	if req.DoctorID != nil {
		if *req.DoctorID == 0 {
			updates["doctor_id"] = nil
			targetUser.DoctorID = nil
		} else {
			var doc Doctor
			if err := db.Where("id = ? AND tenant_id = ?", *req.DoctorID, tenantID).First(&doc).Error; err != nil {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "doctor not found in clinic")
			}
			updates["doctor_id"] = doc.ID
			targetUser.DoctorID = &doc.ID
		}
	}

	if len(updates) > 0 {
		if err := db.Model(&targetUser).Updates(updates).Error; err != nil {
			return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update user visibility settings")
		}
		defer recordAuditLog(actorID, actorRole, tenantID, "update_visibility", "user", targetUser.ID, c.IP())
	}

	var perms []string
	if targetUser.Role == RoleTenantAdmin {
		perms = AllPermissions
	} else {
		perms, _ = getUserPermissions(targetUser.ID)
	}
	calScope := targetUser.CalendarScope
	if calScope == "" {
		calScope = "all"
	}

	return c.JSON(UserWithPermissions{
		ID:                      targetUser.ID,
		Email:                   targetUser.Email,
		FullName:                targetUser.FullName,
		JobTitle:                targetUser.JobTitle,
		Specialty:               targetUser.Specialty,
		Phone:                   targetUser.Phone,
		DoctorID:                targetUser.DoctorID,
		UserOnboardingCompleted: targetUser.UserOnboardingCompleted,
		CalendarScope:           calScope,
		CanSyncOwnCalendar:      targetUser.CanSyncOwnCalendar,
		GoogleCalendarID:        targetUser.GoogleCalendarID,
		GoogleConnectedEmail:    targetUser.GoogleConnectedEmail,
		GoogleCalendarConnected: strings.TrimSpace(targetUser.GoogleCalendarToken) != "",
		Role:                    targetUser.Role,
		Status:                  targetUser.Status,
		MustChangePassword:      targetUser.MustChangePassword,
		TokenVersion:            targetUser.TokenVersion,
		TenantID:                targetUser.TenantID,
		Permissions:             perms,
		CreatedAt:               targetUser.CreatedAt,
	})
}

