package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const (
	BatchKindDoctorUnavailable = "doctor_unavailable"
	BatchKindBulkNotice        = "bulk_notice"
)

var (
	maxNotificationBatchCap = 500

	doctorBatchLocksMu sync.Mutex
	doctorBatchLocks   = make(map[uint]*sync.Mutex)

	bulkNoticeURLRegex = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9-]+\.(com|net|org|co\.ke|ke|io|app|health)/?)`)
)

func acquireDoctorBatchLock(doctorID uint) func() {
	doctorBatchLocksMu.Lock()
	m, ok := doctorBatchLocks[doctorID]
	if !ok {
		m = &sync.Mutex{}
		doctorBatchLocks[doctorID] = m
	}
	doctorBatchLocksMu.Unlock()
	m.Lock()
	return m.Unlock
}

type batchFilterConfig struct {
	DoctorID           uint   `json:"doctor_id,omitempty"`
	From               string `json:"from"`
	To                 string `json:"to"`
	ReassignToDoctorID uint   `json:"reassign_to_doctor_id,omitempty"`
	StatusFilter       string `json:"status_filter,omitempty"`
	Message            string `json:"message,omitempty"`
	PreviewedTotal     int    `json:"previewed_total"`
}

type batchCountsMetadata struct {
	Total             int    `json:"total"`
	Reachable         int    `json:"reachable"`
	Unreachable       int    `json:"unreachable"`
	Processed         int    `json:"processed"`
	Cancelled         int    `json:"cancelled"`
	Reassigned        int    `json:"reassigned"`
	NeedsAttention    int    `json:"needs_attention"`
	NeedsAttentionIDs []uint `json:"needs_attention_ids,omitempty"`
}

type batchAppointmentPreviewItem struct {
	AppointmentID uint   `json:"appointment_id"`
	PatientName   string `json:"patient_name"`
	PatientPhone  string `json:"patient_phone,omitempty"`
	ToMasked      string `json:"to_masked"`
	Date          string `json:"date"`
	Time          string `json:"time"`
	Channel       string `json:"channel"`
	Reachable     bool   `json:"reachable"`
	OptedOut      bool   `json:"opted_out"`
	Language      string `json:"language"`
	Message       string `json:"rendered_message"`
}

func csvSafeValue(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	first := trimmed[0]
	if first == '=' || first == '@' || first == '\t' || first == '\r' {
		return "'" + trimmed
	}
	// Preserve clean E.164 phones like +2547... for manual calling while still blocking formula strings like +cmd(...) or -1+1
	if first == '+' || first == '-' {
		allDigits := true
		for _, r := range trimmed[1:] {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			return "'" + trimmed
		}
	}
	return trimmed
}

// exportAppointmentsCSVHandler exports affected/upcoming appointments as CSV (remains available when billing-suspended per Part 6.2).
func exportAppointmentsCSVHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	fromStr := strings.TrimSpace(c.Query("from"))
	toStr := strings.TrimSpace(c.Query("to"))
	docIDParam := strings.TrimSpace(c.Query("doctor_id"))

	restricted, scopedDocID, matchNames := resolveUserAppointmentScope(c, tenantID)

	q := db.Where("tenant_id = ?", tenantID)
	if docIDParam != "" {
		parsedID, err := strconv.Atoi(docIDParam)
		if err != nil || parsedID <= 0 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid doctor_id")
		}
		if restricted && scopedDocID > 0 && uint(parsedID) != scopedDocID {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: cannot export another doctor's appointments")
		}
		q = q.Where("doctor_id = ?", parsedID)
	} else if restricted {
		if scopedDocID > 0 && len(matchNames) > 0 {
			q = q.Where("(doctor_id = ? OR LOWER(TRIM(doctor)) IN ?)", scopedDocID, matchNames)
		} else if scopedDocID > 0 {
			q = q.Where("doctor_id = ?", scopedDocID)
		} else if len(matchNames) > 0 {
			q = q.Where("LOWER(TRIM(doctor)) IN ?", matchNames)
		}
	}

	if fromStr != "" {
		if !isValidDate(fromStr) {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid from date")
		}
		q = q.Where("date >= ?", fromStr)
	}
	if toStr != "" {
		if !isValidDate(toStr) {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid to date")
		}
		q = q.Where("date <= ?", toStr)
	}

	var appts []Appointment
	if err := q.Order("date ASC, time ASC").Find(&appts).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load appointments for export")
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"id", "patient_name", "patient_phone", "doctor", "date", "time", "status", "confirmed_at"})
	for _, ap := range appts {
		confStr := ""
		if ap.ConfirmedAt != nil {
			confStr = ap.ConfirmedAt.UTC().Format(time.RFC3339)
		}
		_ = w.Write([]string{
			strconv.FormatUint(uint64(ap.ID), 10),
			csvSafeValue(ap.PatientName),
			csvSafeValue(ap.PatientPhone),
			csvSafeValue(ap.Doctor),
			ap.Date,
			ap.Time,
			ap.Status,
			confStr,
		})
	}
	w.Flush()

	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="appointments-export.csv"`)
	return c.SendString(buf.String())
}

func canManageDoctorEmergency(c *fiber.Ctx, tenantID, doctorID uint) bool {
	if !hasPermission(c, PermNotificationsSend) {
		return false
	}
	if hasPermission(c, PermDoctorsManage) {
		return true
	}
	restricted, scopedDocID, matchNames := resolveUserAppointmentScope(c, tenantID)
	if !restricted {
		return false
	}
	if scopedDocID > 0 && scopedDocID == doctorID {
		return true
	}
	var doc Doctor
	if db.Where("id = ? AND tenant_id = ?", doctorID, tenantID).First(&doc).Error == nil {
		docLow := strings.ToLower(strings.TrimSpace(doc.Name))
		for _, nm := range matchNames {
			if nm == docLow {
				return true
			}
		}
	}
	return false
}

func buildPreviewItemsForAppointments(tenant Tenant, appts []Appointment, eventType, noticeText string, nowUTC time.Time) ([]batchAppointmentPreviewItem, int, int) {
	items := make([]batchAppointmentPreviewItem, 0, len(appts))
	reachable := 0
	unreachable := 0
	for i := range appts {
		ap := appts[i]
		lang := resolvePatientNotificationLanguage(tenant.ID, &ap, "")
		optedOut := isPhoneOptedOut(tenant.ID, ap.PatientPhone)
		ch := NotifChannelNone
		if !optedOut {
			ch = selectNotificationChannel(tenant, &ap, eventType, lang, nowUTC)
		}
		isReach := !optedOut && ch != NotifChannelNone
		if isReach {
			reachable++
		} else {
			unreachable++
		}
		tpl := loadNotificationTemplate(tenant.ID, eventType, lang)
		vars := buildTemplateVars(tenant, &ap, eventType, NotificationParams{NoticeText: noticeText}, nowUTC)
		rendered := renderNotificationTemplateBody(tpl.Body, vars)

		items = append(items, batchAppointmentPreviewItem{
			AppointmentID: ap.ID,
			PatientName:   ap.PatientName,
			PatientPhone:  ap.PatientPhone,
			ToMasked:      maskPhoneLast3(ap.PatientPhone),
			Date:          ap.Date,
			Time:          ap.Time,
			Channel:       ch,
			Reachable:     isReach,
			OptedOut:      optedOut,
			Language:      lang,
			Message:       rendered,
		})
	}
	return items, reachable, unreachable
}

// previewDoctorUnavailabilityHandler handles POST /t/:tenant/admin/doctor-unavailability/preview (Part 7.1).
func previewDoctorUnavailabilityHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)

	var req struct {
		DoctorID           uint   `json:"doctor_id"`
		From               string `json:"from"`
		To                 string `json:"to"`
		ReasonCategory     string `json:"reason_category"`
		Action             string `json:"action"`
		ReassignToDoctorID uint   `json:"reassign_to_doctor_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if req.DoctorID == 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "doctor_id is required")
	}
	if !canManageDoctorEmergency(c, tenantID, req.DoctorID) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "permission denied: requires notifications.send and doctors.manage (or own-scope doctor)")
	}

	req.From = strings.TrimSpace(req.From)
	req.To = strings.TrimSpace(req.To)
	if !isValidDate(req.From) || !isValidDate(req.To) || req.To < req.From {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "valid from and to YYYY-MM-DD dates are required")
	}

	reasonCat := strings.ToLower(strings.TrimSpace(req.ReasonCategory))
	if reasonCat != "emergency" && reasonCat != "illness" && reasonCat != "other" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reason_category must be emergency, illness, or other")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "cancel_and_notify" && action != "reassign" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "action must be cancel_and_notify or reassign")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}
	var doc Doctor
	if err := db.Where("id = ? AND tenant_id = ?", req.DoctorID, tenantID).First(&doc).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "doctor not found")
	}

	if action == "reassign" {
		if req.ReassignToDoctorID == 0 || req.ReassignToDoctorID == doc.ID {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "a valid different reassign_to_doctor_id is required")
		}
		var targetDoc Doctor
		if err := db.Where("id = ? AND tenant_id = ? AND active = ?", req.ReassignToDoctorID, tenantID, true).First(&targetDoc).Error; err != nil {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "replacement doctor must be active")
		}
	}

	var appts []Appointment
	_ = db.Where("tenant_id = ? AND (doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?))) AND date >= ? AND date <= ? AND status IN ?",
		tenantID, doc.ID, doc.Name, req.From, req.To, []string{StatusPending, StatusConfirmed}).
		Order("date ASC, time ASC").Find(&appts).Error

	evt := EventDoctorUnavailable
	if action == "reassign" {
		evt = EventDoctorChanged
	}
	nowUTC := time.Now().UTC()
	items, reachable, unreachable := buildPreviewItemsForAppointments(tenant, appts, evt, "", nowUTC)

	filtersRaw, _ := json.Marshal(batchFilterConfig{
		DoctorID:           doc.ID,
		From:               req.From,
		To:                 req.To,
		ReassignToDoctorID: req.ReassignToDoctorID,
		PreviewedTotal:     len(items),
	})
	countsRaw, _ := json.Marshal(batchCountsMetadata{
		Total:       len(items),
		Reachable:   reachable,
		Unreachable: unreachable,
	})

	batch := NotificationBatch{
		TenantID:       tenantID,
		Kind:           BatchKindDoctorUnavailable,
		CreatedBy:      userID,
		FiltersJSON:    string(filtersRaw),
		ReasonCategory: reasonCat,
		Action:         action,
		CountsJSON:     string(countsRaw),
		Status:         "draft",
		CreatedAt:      nowUTC,
	}
	if err := db.Create(&batch).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save unavailability preview batch")
	}

	sampleMsg := ""
	if len(items) > 0 {
		sampleMsg = items[0].Message
	}
	return c.JSON(fiber.Map{
		"batch_id":              batch.ID,
		"doctor_id":             doc.ID,
		"doctor_name":           doc.Name,
		"from":                  req.From,
		"to":                    req.To,
		"reason_category":       reasonCat,
		"action":                action,
		"reassign_to_doctor_id": req.ReassignToDoctorID,
		"total":                 len(items),
		"reachable":             reachable,
		"unreachable":           unreachable,
		"sample_message":        sampleMsg,
		"appointments":          items,
	})
}

func validateBulkNoticeText(raw string) (string, error) {
	if strings.ContainsAny(raw, "\n\r\x00\x07\x08\x1b") {
		return "", fmt.Errorf("bulk notice cannot contain newlines or control characters")
	}
	for _, r := range raw {
		if r < 32 {
			return "", fmt.Errorf("bulk notice contains disallowed control characters")
		}
	}
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", fmt.Errorf("message is required")
	}
	if utf8.RuneCountInString(clean) > 160 {
		return "", fmt.Errorf("message must be 160 characters or fewer")
	}
	if bulkNoticeURLRegex.MatchString(clean) {
		return "", fmt.Errorf("URLs are not allowed in bulk notices")
	}
	if m := marketingWordsRegex.FindString(clean); m != "" {
		return "", fmt.Errorf("marketing terms (%q) are not allowed in clinic bulk notices", m)
	}
	return clean, nil
}

// previewBulkNoticeHandler handles POST /t/:tenant/admin/bulk-notice/preview (Part 8.1).
func previewBulkNoticeHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)

	var req struct {
		DoctorID     uint   `json:"doctor_id"`
		From         string `json:"from"`
		To           string `json:"to"`
		StatusFilter string `json:"status_filter"`
		Message      string `json:"message"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	cleanMsg, valErr := validateBulkNoticeText(req.Message)
	if valErr != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, valErr.Error())
	}

	req.From = strings.TrimSpace(req.From)
	req.To = strings.TrimSpace(req.To)
	if !isValidDate(req.From) || !isValidDate(req.To) || req.To < req.From {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "valid from and to YYYY-MM-DD dates are required")
	}

	restricted, scopedDocID, matchNames := resolveUserAppointmentScope(c, tenantID)
	if req.DoctorID > 0 && restricted && scopedDocID > 0 && req.DoctorID != scopedDocID {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: cannot target another doctor's patients")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	today := nowInAppLocation().Format("2006-01-02")
	effectiveFrom := req.From
	if effectiveFrom < today {
		effectiveFrom = today
	}

	statuses := []string{StatusPending, StatusConfirmed}
	sf := strings.ToLower(strings.TrimSpace(req.StatusFilter))
	if sf == StatusPending || sf == StatusConfirmed {
		statuses = []string{sf}
	}

	q := db.Where("tenant_id = ? AND date >= ? AND date <= ? AND status IN ?",
		tenantID, effectiveFrom, req.To, statuses)
	if req.DoctorID > 0 {
		var doc Doctor
		if err := db.Where("id = ? AND tenant_id = ?", req.DoctorID, tenantID).First(&doc).Error; err == nil {
			q = q.Where("(doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?)))", doc.ID, doc.Name)
		} else {
			q = q.Where("doctor_id = ?", req.DoctorID)
		}
	} else if restricted {
		if scopedDocID > 0 && len(matchNames) > 0 {
			q = q.Where("(doctor_id = ? OR LOWER(TRIM(doctor)) IN ?)", scopedDocID, matchNames)
		} else if scopedDocID > 0 {
			q = q.Where("doctor_id = ?", scopedDocID)
		} else if len(matchNames) > 0 {
			q = q.Where("LOWER(TRIM(doctor)) IN ?", matchNames)
		}
	}

	var appts []Appointment
	_ = q.Order("date ASC, time ASC").Find(&appts).Error

	nowUTC := time.Now().UTC()
	items, reachable, unreachable := buildPreviewItemsForAppointments(tenant, appts, EventBulkNotice, cleanMsg, nowUTC)

	filtersRaw, _ := json.Marshal(batchFilterConfig{
		DoctorID:       req.DoctorID,
		From:           effectiveFrom,
		To:             req.To,
		StatusFilter:   sf,
		Message:        cleanMsg,
		PreviewedTotal: len(items),
	})
	countsRaw, _ := json.Marshal(batchCountsMetadata{
		Total:       len(items),
		Reachable:   reachable,
		Unreachable: unreachable,
	})

	batch := NotificationBatch{
		TenantID:    tenantID,
		Kind:        BatchKindBulkNotice,
		CreatedBy:   userID,
		FiltersJSON: string(filtersRaw),
		Action:      "notify_upcoming",
		CountsJSON:  string(countsRaw),
		Status:      "draft",
		CreatedAt:   nowUTC,
	}
	if err := db.Create(&batch).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create bulk notice preview batch")
	}

	sampleMsg := ""
	if len(items) > 0 {
		sampleMsg = items[0].Message
	}
	return c.JSON(fiber.Map{
		"batch_id":          batch.ID,
		"from":              effectiveFrom,
		"to":                req.To,
		"total":             len(items),
		"reachable":         reachable,
		"unreachable":       unreachable,
		"sanitized_message": cleanMsg,
		"sample_message":    sampleMsg,
		"appointments":      items,
	})
}

func enumerateDatesInclusive(fromStr, toStr string) []string {
	loc := getAppLocation()
	s, err1 := time.ParseInLocation("2006-01-02", fromStr, loc)
	e, err2 := time.ParseInLocation("2006-01-02", toStr, loc)
	if err1 != nil || err2 != nil || e.Before(s) {
		return nil
	}
	var days []string
	for cur := s; !cur.After(e) && len(days) < 60; cur = cur.AddDate(0, 0, 1) {
		days = append(days, cur.Format("2006-01-02"))
	}
	return days
}

// confirmNotificationBatchHandler handles POST /t/:tenant/admin/notification-batches/:id/confirm (Parts 7.2 & 8).
func confirmNotificationBatchHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	batchID := c.Params("id")

	var req struct {
		ConfirmCount int `json:"confirm_count"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "confirm_count is required")
	}

	var batch NotificationBatch
	if err := db.Where("id = ? AND tenant_id = ?", batchID, tenantID).First(&batch).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "notification batch not found")
	}

	var filters batchFilterConfig
	_ = json.Unmarshal([]byte(batch.FiltersJSON), &filters)
	var counts batchCountsMetadata
	_ = json.Unmarshal([]byte(batch.CountsJSON), &counts)

	if batch.Kind == BatchKindDoctorUnavailable && !canManageDoctorEmergency(c, tenantID, filters.DoctorID) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "permission denied for this doctor unavailability batch")
	}

	// Idempotent double-confirm returns existing state without repeating actions
	if batch.Status == "confirmed" || batch.Status == "sending" || batch.Status == "done" {
		return c.JSON(fiber.Map{
			"batch":      batch,
			"counts":     counts,
			"idempotent": true,
		})
	}
	if batch.Status == "cancelled" {
		return sendError(c, fiber.StatusConflict, ErrCodeValidationError, "batch has already been cancelled")
	}

	if req.ConfirmCount != filters.PreviewedTotal {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("confirm_count (%d) does not match previewed total (%d)", req.ConfirmCount, filters.PreviewedTotal))
	}
	if filters.PreviewedTotal > maxNotificationBatchCap {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("batch exceeds maximum cap of %d recipients", maxNotificationBatchCap))
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	if batch.Kind == BatchKindDoctorUnavailable && filters.DoctorID > 0 {
		unlockDoc := acquireDoctorBatchLock(filters.DoctorID)
		defer unlockDoc()
	}

	actorStr := fmt.Sprintf("staff:%d", userID)
	nowUTC := time.Now().UTC()

	type gcalSyncOp struct {
		prevApp Appointment
		nextApp Appointment
		deleted bool
	}
	type notifyOp struct {
		app   Appointment
		event string
		text  string
	}
	var gcalOps []gcalSyncOp
	var notifyOps []notifyOp

	txErr := db.Transaction(func(tx *gorm.DB) error {
		// Re-load inside tx for strict idempotency under concurrency
		var cur NotificationBatch
		if err := tx.Where("id = ? AND tenant_id = ?", batch.ID, tenantID).First(&cur).Error; err != nil {
			return err
		}
		if cur.Status != "draft" {
			batch = cur
			return nil
		}

		if batch.Kind == BatchKindDoctorUnavailable {
			var srcDoc Doctor
			if err := tx.Where("id = ? AND tenant_id = ?", filters.DoctorID, tenantID).First(&srcDoc).Error; err != nil {
				return err
			}

			// Create DoctorTimeOff rows atomically so nobody can book into the window
			for _, dStr := range enumerateDatesInclusive(filters.From, filters.To) {
				var existingOff int64
				tx.Model(&DoctorTimeOff{}).Where("tenant_id = ? AND doctor_id = ? AND date = ?", tenantID, srcDoc.ID, dStr).Count(&existingOff)
				if existingOff == 0 {
					_ = tx.Create(&DoctorTimeOff{
						TenantID: tenantID,
						DoctorID: srcDoc.ID,
						Date:     dStr,
						Reason:   "Doctor unavailable (" + batch.ReasonCategory + ")",
					}).Error
				}
			}

			var targetDoc Doctor
			if batch.Action == "reassign" && filters.ReassignToDoctorID > 0 {
				if err := tx.Where("id = ? AND tenant_id = ? AND active = ?", filters.ReassignToDoctorID, tenantID, true).First(&targetDoc).Error; err != nil {
					return fmt.Errorf("replacement doctor is not active")
				}
			}

			var appts []Appointment
			_ = tx.Where("tenant_id = ? AND (doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?))) AND date >= ? AND date <= ? AND status IN ?",
				tenantID, srcDoc.ID, srcDoc.Name, filters.From, filters.To, []string{StatusPending, StatusConfirmed}).
				Order("date ASC, time ASC").Find(&appts).Error

			counts.Processed = len(appts)
			for i := range appts {
				ap := appts[i]
				prevCopy := ap

				if batch.Action == "cancel_and_notify" {
					ap.Status = StatusCancelled
					ap.CancelReason = CancelReasonDoctorUnavailable
					ap.CancelledBy = actorStr
					ap.Version++
					if err := tx.Save(&ap).Error; err != nil {
						return err
					}
					if err := RefundCreditForCancellationTx(tx, &ap, actorStr, nowUTC); err != nil {
						return err
					}
					counts.Cancelled++
					gcalOps = append(gcalOps, gcalSyncOp{prevApp: prevCopy, nextApp: ap, deleted: true})
					notifyOps = append(notifyOps, notifyOp{app: ap, event: EventDoctorUnavailable})
				} else if batch.Action == "reassign" {
					// Check replacement doctor has no time off and no active overlapping slot
					var offCount int64
					tx.Model(&DoctorTimeOff{}).Where("tenant_id = ? AND doctor_id = ? AND date = ?", tenantID, targetDoc.ID, ap.Date).Count(&offCount)
					var slotConflict int64
					tx.Model(&Appointment{}).Where("tenant_id = ? AND id <> ? AND (doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?))) AND date = ? AND time = ? AND status IN ?",
						tenantID, ap.ID, targetDoc.ID, targetDoc.Name, ap.Date, ap.Time, []string{StatusPending, StatusConfirmed}).
						Count(&slotConflict)
					if offCount > 0 || slotConflict > 0 {
						counts.NeedsAttention++
						counts.NeedsAttentionIDs = append(counts.NeedsAttentionIDs, ap.ID)
						continue
					}
					ap.DoctorID = &targetDoc.ID
					ap.Doctor = targetDoc.Name
					ap.Version++
					if err := tx.Save(&ap).Error; err != nil {
						return err
					}
					counts.Reassigned++
					gcalOps = append(gcalOps, gcalSyncOp{prevApp: prevCopy, nextApp: ap, deleted: false})
					notifyOps = append(notifyOps, notifyOp{app: ap, event: EventDoctorChanged})
				}
			}
		} else {
			// BatchKindBulkNotice
			statuses := []string{StatusPending, StatusConfirmed}
			if filters.StatusFilter == StatusPending || filters.StatusFilter == StatusConfirmed {
				statuses = []string{filters.StatusFilter}
			}
			q := tx.Where("tenant_id = ? AND date >= ? AND date <= ? AND status IN ?",
				tenantID, filters.From, filters.To, statuses)
			if filters.DoctorID > 0 {
				var doc Doctor
				if tx.Where("id = ? AND tenant_id = ?", filters.DoctorID, tenantID).First(&doc).Error == nil {
					q = q.Where("(doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?)))", doc.ID, doc.Name)
				} else {
					q = q.Where("doctor_id = ?", filters.DoctorID)
				}
			}
			var appts []Appointment
			_ = q.Order("date ASC, time ASC").Find(&appts).Error
			counts.Processed = len(appts)
			for i := range appts {
				notifyOps = append(notifyOps, notifyOp{app: appts[i], event: EventBulkNotice, text: filters.Message})
			}
		}

		updatedCountsRaw, _ := json.Marshal(counts)
		batch.CountsJSON = string(updatedCountsRaw)
		batch.ConfirmedAt = &nowUTC
		if len(notifyOps) == 0 {
			batch.Status = "done"
		} else {
			batch.Status = "sending"
		}
		return tx.Save(&batch).Error
	})
	if txErr != nil {
		return sendError(c, http.StatusInternalServerError, ErrCodeServerError, txErr.Error())
	}

	// Perform Google Calendar cleanups/resyncs & enqueue notifications outside transaction.
	for _, op := range gcalOps {
		prev := op.prevApp
		next := op.nextApp
		if op.deleted {
			_ = deleteAppointmentGoogleCalendarEvents(tenant, &next)
		} else {
			_ = syncUpdatedAppointmentToGoogleCalendar(tenant, &prev, &next)
		}
	}

	bID := batch.ID
	for _, nop := range notifyOps {
		apCopy := nop.app
		notifyAppointmentEvent(tenant, &apCopy, nop.event, NotificationParams{
			BatchID:     &bID,
			NoticeText:  nop.text,
			ForceUrgent: nop.event == EventDoctorUnavailable,
		})
	}

	recordAuditLog(userID, role, tenantID, "confirm_notification_batch", "notification_batch", batch.ID, c.IP())
	return c.JSON(fiber.Map{
		"batch":  batch,
		"counts": counts,
	})
}

func summarizeBatchProgress(batchID uint) map[string]int {
	res := map[string]int{
		"total":           0,
		"queued":          0,
		"sending":         0,
		"sent":            0,
		"delivered":       0,
		"failed":          0,
		"unreachable":     0,
		"opted_out":       0,
		"skipped":         0,
		"skipped_billing": 0,
	}
	var rows []Notification
	_ = db.Where("batch_id = ?", batchID).Find(&rows).Error
	res["total"] = len(rows)
	for _, r := range rows {
		res[r.Status]++
	}
	return res
}

func listNotificationBatchesHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	var batches []NotificationBatch
	_ = db.Where("tenant_id = ?", tenantID).Order("created_at DESC, id DESC").Limit(100).Find(&batches).Error

	out := make([]fiber.Map, 0, len(batches))
	for _, b := range batches {
		var counts batchCountsMetadata
		_ = json.Unmarshal([]byte(b.CountsJSON), &counts)
		var filters batchFilterConfig
		_ = json.Unmarshal([]byte(b.FiltersJSON), &filters)
		prog := summarizeBatchProgress(b.ID)
		out = append(out, fiber.Map{
			"id":              b.ID,
			"kind":            b.Kind,
			"reason_category": b.ReasonCategory,
			"action":          b.Action,
			"status":          b.Status,
			"filters":         filters,
			"counts":          counts,
			"progress":        prog,
			"created_at":      b.CreatedAt,
			"confirmed_at":    b.ConfirmedAt,
		})
	}
	return c.JSON(out)
}

func getNotificationBatchHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	batchID := c.Params("id")
	var batch NotificationBatch
	if err := db.Where("id = ? AND tenant_id = ?", batchID, tenantID).First(&batch).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "batch not found")
	}

	var counts batchCountsMetadata
	_ = json.Unmarshal([]byte(batch.CountsJSON), &counts)
	var filters batchFilterConfig
	_ = json.Unmarshal([]byte(batch.FiltersJSON), &filters)
	prog := summarizeBatchProgress(batch.ID)

	// Auto-advance batch status to "done" if no queued/sending items remain
	if batch.Status == "sending" && prog["queued"] == 0 && prog["sending"] == 0 {
		batch.Status = "done"
		_ = db.Model(&batch).Update("status", "done").Error
	}

	var notifs []Notification
	_ = db.Where("tenant_id = ? AND batch_id = ?", tenantID, batch.ID).Order("id ASC").Find(&notifs).Error

	var apptIDs []uint
	for _, n := range notifs {
		apptIDs = append(apptIDs, n.AppointmentID)
	}
	apptIDs = append(apptIDs, counts.NeedsAttentionIDs...)
	apptMap := make(map[uint]Appointment)
	if len(apptIDs) > 0 {
		var appts []Appointment
		_ = db.Where("tenant_id = ? AND id IN ?", tenantID, apptIDs).Find(&appts).Error
		for _, a := range appts {
			apptMap[a.ID] = a
		}
	}

	items := make([]fiber.Map, 0, len(notifs)+len(counts.NeedsAttentionIDs))
	for _, n := range notifs {
		ap := apptMap[n.AppointmentID]
		contactPhone := ""
		if n.Status == NotifStatusUnreachable {
			contactPhone = ap.PatientPhone
		}
		items = append(items, fiber.Map{
			"id":             n.ID,
			"appointment_id": n.AppointmentID,
			"patient_name":   ap.PatientName,
			"date":           ap.Date,
			"time":           ap.Time,
			"channel":        n.Channel,
			"status":         n.Status,
			"to_masked":      n.ToMasked,
			"contact_phone":  contactPhone,
			"error_code":     n.ErrorCode,
			"sent_at":        n.SentAt,
		})
	}
	for _, naID := range counts.NeedsAttentionIDs {
		ap := apptMap[naID]
		items = append(items, fiber.Map{
			"appointment_id": naID,
			"patient_name":   ap.PatientName,
			"date":           ap.Date,
			"time":           ap.Time,
			"channel":        "none",
			"status":         "needs_attention",
			"to_masked":      maskPhoneLast3(ap.PatientPhone),
			"contact_phone":  ap.PatientPhone,
		})
	}

	return c.JSON(fiber.Map{
		"batch":    batch,
		"filters":  filters,
		"counts":   counts,
		"progress": prog,
		"items":    items,
	})
}

func cancelNotificationBatchHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	batchID := c.Params("id")

	var batch NotificationBatch
	if err := db.Where("id = ? AND tenant_id = ?", batchID, tenantID).First(&batch).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "batch not found")
	}

	_ = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&batch).Update("status", "cancelled").Error; err != nil {
			return err
		}
		return tx.Model(&Notification{}).
			Where("tenant_id = ? AND batch_id = ? AND status = ?", tenantID, batch.ID, NotifStatusQueued).
			Updates(map[string]interface{}{
				"status":     NotifStatusSkipped,
				"error_code": "batch_cancelled",
			}).Error
	})
	batch.Status = "cancelled"
	recordAuditLog(userID, role, tenantID, "cancel_notification_batch", "notification_batch", batch.ID, c.IP())
	return c.JSON(batch)
}
