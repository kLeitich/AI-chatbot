package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Confirmation mode & cancel reason constants.
const (
	BookingConfirmationAuto   = "auto"
	BookingConfirmationManual = "manual"

	ConfirmMethodAuto  = "auto"
	ConfirmMethodStaff = "staff"

	CancelReasonDoctorUnavailable = "doctor_unavailable"
	CancelReasonClinic            = "clinic"
	CancelReasonPatient           = "patient"
	CancelReasonOther             = "other"

	DefaultPendingExpiryHours = 24
)

type rebookWaiverClaims struct {
	TenantID      uint   `json:"t"`
	BatchID       uint   `json:"b"`
	AppointmentID uint   `json:"a"`
	ExpiresAt     int64  `json:"exp"`
	JTI           string `json:"jti"`
}

func resolveTenantBookingConfirmationMode(tenant Tenant) string {
	if strings.EqualFold(strings.TrimSpace(tenant.BookingConfirmationMode), BookingConfirmationManual) {
		return BookingConfirmationManual
	}
	return BookingConfirmationAuto
}

func resolveTenantPendingExpiryHours(tenant Tenant) int {
	if tenant.PendingExpiryHours == nil {
		return DefaultPendingExpiryHours
	}
	if *tenant.PendingExpiryHours <= 0 {
		return 0
	}
	return *tenant.PendingExpiryHours
}

func isValidCancelReason(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case CancelReasonDoctorUnavailable, CancelReasonClinic, CancelReasonPatient, CancelReasonOther:
		return true
	default:
		return false
	}
}

func normalizeCancelReason(reason, fallback string) string {
	clean := strings.ToLower(strings.TrimSpace(reason))
	if isValidCancelReason(clean) {
		return clean
	}
	return fallback
}

func shouldChargeBookingCredit(app *Appointment) bool {
	if app == nil {
		return false
	}
	return !app.StaffBooking && !IsStaffDashboardSource(app.Source)
}

// applyConfirmationPolicyOnCreateTx applies unified auto|manual booking confirmation rules on new appointments.
func applyConfirmationPolicyOnCreateTx(tenant Tenant, app *Appointment, staffActorID *uint, nowUTC time.Time) {
	if app == nil {
		return
	}
	if app.Version < 1 {
		app.Version = 1
	}
	if resolveTenantBookingConfirmationMode(tenant) == BookingConfirmationAuto {
		tCopy := nowUTC
		app.Status = StatusConfirmed
		app.ConfirmedAt = &tCopy
		if staffActorID != nil && *staffActorID > 0 {
			idCopy := *staffActorID
			app.ConfirmedByUserID = &idCopy
			app.ConfirmationMethod = ConfirmMethodStaff
		} else {
			app.ConfirmedByUserID = nil
			app.ConfirmationMethod = ConfirmMethodAuto
		}
		return
	}

	// Manual mode: all channels start pending until confirmed by staff.
	app.Status = StatusPending
	app.ConfirmedAt = nil
	app.ConfirmedByUserID = nil
	app.ConfirmationMethod = ""
}

func getRebookWaiverHMACSecret() []byte {
	if raw := strings.TrimSpace(os.Getenv("REBOOK_WAIVER_SECRET")); raw != "" {
		return []byte(raw)
	}
	return getJWTSecret()
}

// signRebookWaiverToken signs a single-use HMAC token for doctor_unavailable rebooking waivers.
func signRebookWaiverToken(tenant Tenant, batchID, origApptID uint, nowUTC time.Time) (string, error) {
	if tenant.RebookCreditWaiverDays <= 0 || tenant.ID == 0 || origApptID == 0 {
		return "", nil
	}
	rnd := make([]byte, 12)
	if _, err := rand.Read(rnd); err != nil {
		return "", err
	}
	claims := rebookWaiverClaims{
		TenantID:      tenant.ID,
		BatchID:       batchID,
		AppointmentID: origApptID,
		ExpiresAt:     nowUTC.AddDate(0, 0, tenant.RebookCreditWaiverDays).Unix(),
		JTI:           hex.EncodeToString(rnd),
	}
	rawJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(rawJSON)
	mac := hmac.New(sha256.New, getRebookWaiverHMACSecret())
	mac.Write([]byte("rw1." + payloadB64))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "rw1." + payloadB64 + "." + sigB64, nil
}

func parseAndValidateRebookWaiverToken(token string, tenantID uint, nowUTC time.Time) (*rebookWaiverClaims, string, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[0] != "rw1" {
		return nil, "", errors.New("invalid waiver token format")
	}
	mac := hmac.New(sha256.New, getRebookWaiverHMACSecret())
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(expectedSig, gotSig) {
		return nil, "", errors.New("invalid waiver token signature")
	}
	rawJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, "", errors.New("invalid waiver token payload")
	}
	var claims rebookWaiverClaims
	if err := json.Unmarshal(rawJSON, &claims); err != nil {
		return nil, "", errors.New("malformed waiver token claims")
	}
	if claims.TenantID != tenantID || claims.AppointmentID == 0 || claims.JTI == "" {
		return nil, "", errors.New("waiver token tenant or appointment mismatch")
	}
	if nowUTC.Unix() > claims.ExpiresAt {
		return nil, "", errors.New("waiver token expired")
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return &claims, hex.EncodeToString(sum[:]), nil
}

func verifyAndConsumeRebookWaiverTx(tx *gorm.DB, tenant Tenant, token string, newAppt *Appointment, nowUTC time.Time) (bool, error) {
	if tenant.RebookCreditWaiverDays <= 0 || strings.TrimSpace(token) == "" || newAppt == nil || newAppt.ID == 0 {
		return false, nil
	}
	claims, tokHash, err := parseAndValidateRebookWaiverToken(token, tenant.ID, nowUTC)
	if err != nil {
		return false, err
	}
	use := RebookWaiverUse{
		TenantID:              tenant.ID,
		TokenHash:             tokHash,
		BatchID:               claims.BatchID,
		OriginalAppointmentID: claims.AppointmentID,
		NewAppointmentID:      newAppt.ID,
		UsedAt:                nowUTC,
	}
	if err := tx.Create(&use).Error; err != nil {
		return false, errors.New("waiver token has already been used")
	}
	idemKey := fmt.Sprintf("waiver:appointment:%d", newAppt.ID)
	apptID := newAppt.ID
	note := fmt.Sprintf("Rebook credit waiver applied (batch #%d, original appointment #%d)", claims.BatchID, claims.AppointmentID)
	if err := tx.Create(&CreditLedger{
		TenantID:       tenant.ID,
		EntryType:      LedgerTypeAdjust,
		Qty:            0,
		AppointmentID:  &apptID,
		IdempotencyKey: idemKey,
		Actor:          "system:rebook_waiver",
		Note:           note,
	}).Error; err != nil {
		return false, err
	}
	_ = tx.Model(&Appointment{}).Where("id = ?", newAppt.ID).Update("pending_waiver_token", "").Error
	newAppt.PendingWaiverToken = ""
	return true, nil
}

func chargeOrWaiveConfirmationTx(tx *gorm.DB, tenant Tenant, app *Appointment, actor string, nowUTC time.Time) error {
	rawToken := strings.TrimSpace(app.WaiverToken)
	if rawToken == "" {
		rawToken = strings.TrimSpace(app.PendingWaiverToken)
	}
	if rawToken != "" && tenant.RebookCreditWaiverDays > 0 {
		applied, wErr := verifyAndConsumeRebookWaiverTx(tx, tenant, rawToken, app, nowUTC)
		if wErr != nil {
			return NewAppError(fiber.StatusBadRequest, ErrCodeValidationError, wErr.Error())
		}
		if applied {
			return nil
		}
	}
	return SpendCreditForBookingTx(tx, tenant.ID, app, actor, nowUTC)
}

// confirmAppointmentTx transitions a pending appointment to confirmed, spends 1 credit if applicable, and increments Version.
func confirmAppointmentTx(tx *gorm.DB, tenant Tenant, ap *Appointment, actorUserID *uint, method string, actorLabel string, nowUTC time.Time) (bool, error) {
	if ap == nil {
		return false, errors.New("appointment required")
	}
	if ap.Status == StatusCancelled {
		return false, NewAppError(fiber.StatusConflict, ErrCodeValidationError, "cannot confirm a cancelled appointment")
	}
	if ap.Status == StatusConfirmed && ap.ConfirmedAt != nil {
		return false, nil
	}

	tCopy := nowUTC
	ap.Status = StatusConfirmed
	ap.ConfirmedAt = &tCopy
	if actorUserID != nil && *actorUserID > 0 {
		idCopy := *actorUserID
		ap.ConfirmedByUserID = &idCopy
	}
	if method == "" {
		method = ConfirmMethodStaff
	}
	ap.ConfirmationMethod = method
	if ap.Version < 1 {
		ap.Version = 1
	} else {
		ap.Version++
	}

	if err := tx.Save(ap).Error; err != nil {
		return false, err
	}

	if isBillingEnabled() && shouldChargeBookingCredit(ap) {
		if err := chargeOrWaiveConfirmationTx(tx, tenant, ap, actorLabel, nowUTC); err != nil {
			return false, err
		}
	}

	return true, nil
}

// backfillAppointmentConfirmationFields sets ConfirmedAt = CreatedAt and method = auto on legacy confirmed appointments.
func backfillAppointmentConfirmationFields() int64 {
	if db == nil {
		return 0
	}
	_ = db.Model(&Appointment{}).Where("version IS NULL OR version < 1").Update("version", 1).Error

	var legacyConfirmed []Appointment
	if err := db.Where("status = ? AND confirmed_at IS NULL", StatusConfirmed).Find(&legacyConfirmed).Error; err != nil {
		log.Printf("[migration] Error scanning confirmed appointments for backfill: %v", err)
		return 0
	}
	var count int64
	for _, ap := range legacyConfirmed {
		ts := ap.CreatedAt.UTC()
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		res := db.Model(&Appointment{}).Where("id = ? AND confirmed_at IS NULL", ap.ID).Updates(map[string]interface{}{
			"confirmed_at":        ts,
			"confirmation_method": ConfirmMethodAuto,
		})
		if res.Error == nil {
			count += res.RowsAffected
		}
	}
	if count > 0 {
		log.Printf("[MIGRATION] Backfilled confirmed_at on %d existing confirmed appointments", count)
	}
	return count
}

func confirmAppointmentHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	id := c.Params("id")

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	var ap Appointment
	var changed bool
	unlockBilling := acquireTenantBillingLock(tenantID)
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND tenant_id = ?", id, tenantID).First(&ap).Error; err != nil {
			return NewAppError(fiber.StatusNotFound, ErrCodeNotFound, "appointment not found")
		}
		if !canAccessScopedAppointment(c, tenantID, &ap) {
			return NewAppError(fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: you can only confirm appointments assigned to your schedule")
		}
		var cErr error
		actor := fmt.Sprintf("staff:%d", userID)
		changed, cErr = confirmAppointmentTx(tx, tenant, &ap, &userID, ConfirmMethodStaff, actor, time.Now().UTC())
		return cErr
	})
	unlockBilling()

	if err != nil {
		var creditErr *InsufficientCreditsError
		if errors.As(err, &creditErr) {
			status := fiber.StatusPaymentRequired
			msg := "Unable to confirm appointment: clinic has exceeded its credit limit. Please purchase credits or subscribe to a plan."
			if creditErr.Code == ErrCodeTenantSuspended {
				status = fiber.StatusForbidden
				msg = "Clinic account is suspended. Renew your plan to confirm appointments."
			}
			return c.Status(status).JSON(fiber.Map{"code": creditErr.Code, "message": msg})
		}
		return err
	}

	if changed {
		recordAuditLog(userID, role, tenantID, "confirm", "appointment", ap.ID, c.IP())
		if shouldSyncGoogleCalendar(tenant, &ap) {
			go func(t Tenant, app Appointment) {
				_ = syncAppointmentToGoogleCalendar(t, &app)
			}(tenant, ap)
		}
		notifyAppointmentEvent(tenant, &ap, EventAppointmentConfirmed, NotificationParams{})
	}

	return c.JSON(ap)
}

func bulkConfirmAppointmentsHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)

	var body struct {
		IDs []uint `json:"ids"`
	}
	if err := c.BodyParser(&body); err != nil || len(body.IDs) == 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "ids list is required")
	}
	if len(body.IDs) > 200 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "at most 200 appointments can be confirmed per request")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	confirmed := make([]Appointment, 0)
	failed := make([]fiber.Map, 0)
	seen := make(map[uint]bool)

	for _, apptID := range body.IDs {
		if apptID == 0 || seen[apptID] {
			continue
		}
		seen[apptID] = true

		var ap Appointment
		var changed bool
		unlockBilling := acquireTenantBillingLock(tenantID)
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("id = ? AND tenant_id = ?", apptID, tenantID).First(&ap).Error; err != nil {
				return NewAppError(fiber.StatusNotFound, ErrCodeNotFound, "appointment not found")
			}
			if !canAccessScopedAppointment(c, tenantID, &ap) {
				return NewAppError(fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction")
			}
			var cErr error
			changed, cErr = confirmAppointmentTx(tx, tenant, &ap, &userID, ConfirmMethodStaff, fmt.Sprintf("staff:%d", userID), time.Now().UTC())
			return cErr
		})
		unlockBilling()

		if err != nil {
			code := ErrCodeServerError
			msg := err.Error()
			var creditErr *InsufficientCreditsError
			var appErr *AppError
			if errors.As(err, &creditErr) {
				code = creditErr.Code
				msg = "Credit grace limit exceeded; top up credits to confirm"
			} else if errors.As(err, &appErr) {
				code = appErr.Code
				msg = appErr.Message
			}
			failed = append(failed, fiber.Map{"id": apptID, "code": code, "message": msg})
			continue
		}

		confirmed = append(confirmed, ap)
		if changed {
			if shouldSyncGoogleCalendar(tenant, &ap) {
				go func(t Tenant, app Appointment) {
					_ = syncAppointmentToGoogleCalendar(t, &app)
				}(tenant, ap)
			}
			notifyAppointmentEvent(tenant, &ap, EventAppointmentConfirmed, NotificationParams{})
		}
	}

	recordAuditLog(userID, role, tenantID, "bulk_confirm", "appointment", uint(len(confirmed)), c.IP())
	return c.JSON(fiber.Map{
		"confirmed":       confirmed,
		"confirmed_count": len(confirmed),
		"failed":          failed,
		"failed_count":    len(failed),
	})
}

func declineAppointmentHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	id := c.Params("id")

	var body struct {
		ReasonCategory string `json:"reason_category"`
	}
	if len(c.Body()) > 0 {
		if err := c.BodyParser(&body); err != nil {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
		}
	}
	if strings.TrimSpace(body.ReasonCategory) != "" && !isValidCancelReason(body.ReasonCategory) {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reason_category must be doctor_unavailable, clinic, patient, or other")
	}
	reasonCat := normalizeCancelReason(body.ReasonCategory, CancelReasonClinic)

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	var ap Appointment
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND tenant_id = ?", id, tenantID).First(&ap).Error; err != nil {
			return NewAppError(fiber.StatusNotFound, ErrCodeNotFound, "appointment not found")
		}
		if !canAccessScopedAppointment(c, tenantID, &ap) {
			return NewAppError(fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: you can only decline appointments assigned to your schedule")
		}
		if ap.Status != StatusPending {
			return NewAppError(fiber.StatusConflict, ErrCodeValidationError, "only pending appointments can be declined")
		}
		ap.Status = StatusCancelled
		ap.CancelReason = reasonCat
		ap.CancelledBy = fmt.Sprintf("staff:%d", userID)
		ap.PendingWaiverToken = ""
		if ap.Version < 1 {
			ap.Version = 1
		} else {
			ap.Version++
		}
		return tx.Save(&ap).Error
	})
	if err != nil {
		return err
	}

	recordAuditLog(userID, role, tenantID, "decline", "appointment", ap.ID, c.IP())
	if ap.GoogleEventID != "" || ap.ClinicGoogleEventID != "" || ap.DoctorGoogleEventID != "" {
		go func(t Tenant, app Appointment) {
			_ = deleteAppointmentGoogleCalendarEvents(t, &app)
		}(tenant, ap)
	}
	notifyAppointmentEvent(tenant, &ap, EventBookingUnconfirmed, NotificationParams{})

	return c.JSON(ap)
}

// startPendingExpiryWorker periodically cancels expired unconfirmed appointments.
func startPendingExpiryWorker() {
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			processExpiredPendingAppointments(time.Now().UTC())
			<-ticker.C
		}
	}()
}

// processExpiredPendingAppointments cancels pending requests older than tenant.PendingExpiryHours
// with CancelReason=clinic, frees their slot, and enqueues booking_unconfirmed notifications.
func processExpiredPendingAppointments(nowUTC time.Time) {
	if db == nil {
		return
	}
	started := time.Now().UTC()
	expiredItems := 0
	var tenants []Tenant
	if err := db.Find(&tenants).Error; err != nil {
		RecordJobRun("pending_expiry", started, time.Now().UTC(), "error", "TENANTS_QUERY_ERROR", 0)
		return
	}
	for _, t := range tenants {
		expiryHours := resolveTenantPendingExpiryHours(t)
		if expiryHours <= 0 {
			continue // 0 = never expire
		}
		cutoff := nowUTC.Add(-time.Duration(expiryHours) * time.Hour)
		var pending []Appointment
		if err := db.Where("tenant_id = ? AND status = ? AND created_at <= ?", t.ID, StatusPending, cutoff).
			Find(&pending).Error; err != nil {
			continue
		}
		for _, ap := range pending {
			var cancelledAp Appointment
			err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Where("id = ? AND status = ?", ap.ID, StatusPending).First(&cancelledAp).Error; err != nil {
					return err
				}
				cancelledAp.Status = StatusCancelled
				cancelledAp.CancelReason = CancelReasonClinic
				cancelledAp.CancelledBy = "system:pending_expiry"
				cancelledAp.PendingWaiverToken = ""
				if cancelledAp.Version < 1 {
					cancelledAp.Version = 1
				} else {
					cancelledAp.Version++
				}
				return tx.Save(&cancelledAp).Error
			})
			if err != nil {
				continue
			}
			recordAuditLog(0, "system", t.ID, "expire_pending", "appointment", cancelledAp.ID, "worker")
			if cancelledAp.GoogleEventID != "" || cancelledAp.ClinicGoogleEventID != "" || cancelledAp.DoctorGoogleEventID != "" {
				go func(ten Tenant, app Appointment) {
					_ = deleteAppointmentGoogleCalendarEvents(ten, &app)
				}(t, cancelledAp)
			}
			notifyAppointmentEvent(t, &cancelledAp, EventBookingUnconfirmed, NotificationParams{})
			expiredItems++
		}
	}
	RecordJobRun("pending_expiry", started, time.Now().UTC(), "ok", "", expiredItems)
}
