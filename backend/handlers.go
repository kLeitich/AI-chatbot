package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

var sourceRegex = regexp.MustCompile(`^[a-z0-9_-]{1,30}$`)

func sanitizeSource(raw string) *string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	res := b.String()
	if len(res) > 30 {
		res = res[:30]
	}
	if len(res) == 0 {
		return nil
	}
	return &res
}

func chatHandler(c *fiber.Ctx) error {
	var req ChatRequest
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}

	// Resolve tenant from URL for conversation + appointment scoping
	tenantSlug := c.Params("tenant")
	if strings.TrimSpace(tenantSlug) == "" {
		return fiber.NewError(fiber.StatusBadRequest, "missing tenant")
	}

	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	messageText := strings.TrimSpace(req.Message)
	if messageText == "" {
		return fiber.NewError(fiber.StatusBadRequest, "message cannot be empty")
	}
	if len(messageText) > 1000 {
		messageText = messageText[:1000]
	}

	// Validate session ID or generate a cryptographically secure 128-bit ID
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" || !isValidSessionID(sessionID) {
		var err error
		sessionID, err = generateSessionID()
		if err != nil {
			log.Printf("[Session Error] Failed to generate secure session ID: %v", err)
			return fiber.NewError(fiber.StatusInternalServerError, "failed to generate secure session ID")
		}
	}

	convKey := fmt.Sprintf("%s:%s", tenantSlug, sessionID)

	// Emergency safety path runs FIRST and must NEVER depend on billing state or booking status
	if isEmergency, category := DetectEmergency(messageText); isEmergency {
		LogEmergencyDetected(tenantSlug, sessionID, category)
		setConversation(convKey, ConversationState{})
		emergencyNum := tenant.EmergencyNumber
		if strings.TrimSpace(emergencyNum) == "" {
			emergencyNum = "999"
		}
		return c.JSON(ChatResponse{
			Reply:             EmergencyResponse(tenant, category),
			SessionID:         sessionID,
			Emergency:         true,
			EmergencyCategory: string(category),
			EmergencyNumber:   emergencyNum,
		})
	}

	if !tenant.BookingLinkEnabled {
		return sendError(c, fiber.StatusForbidden, ErrCodeBookingDisabled, "Online booking is currently disabled for this clinic.")
	}

	emergencyNum := strings.TrimSpace(tenant.EmergencyNumber)
	if emergencyNum == "" {
		emergencyNum = "999"
	}
	if allowed, creditCode, _ := CanTenantBookOnline(tenant.ID, time.Now().UTC()); !allowed {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"code":             creditCode,
			"message":          fmt.Sprintf("Online booking is unavailable, please call the clinic (%s).", emergencyNum),
			"emergency_number": emergencyNum,
		})
	}

	// Serialise handling per convKey so read-modify-write cannot race
	unlockSession := acquireSessionLock(convKey)
	defer unlockSession()

	// Get conversation history
	conv := getConversation(convKey)

	// Require explicit consent before the first web scheduling turn (emergency safety bypasses above).
	if conv.ConsentRecordID == nil {
		var existingCR ConsentRecord
		if err := db.Where("tenant_id = ? AND subject_hash = ? AND channel = ?", tenant.ID, hashConsentValue(sessionID), "web").
			Order("id DESC").First(&existingCR).Error; err == nil {
			conv.ConsentRecordID = &existingCR.ID
		} else {
			if !req.ConsentAccepted {
				return sendError(c, fiber.StatusBadRequest, ErrCodeConsentRequired, "Please agree to the scheduling and privacy notice before sending your first message.")
			}
			cr, crErr := recordWebConsent(tenant, sessionID, req.PolicyVersion, c.IP())
			if crErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to record consent")
			}
			conv.ConsentRecordID = &cr.ID
			setConversation(convKey, conv)
		}
	}

	// Seed draft context deterministically on first message only
	if conv.LastUserMessage == "" {
		tid := tenant.ID
		dStr := nairobiDateStr(telemetryNowFunc())
		IncrementMetricDaily(dStr, &tid, "funnel_chat_started", nil, 1)
		IncrementMetricDaily(dStr, nil, "funnel_chat_started", nil, 1)
		if req.Context != nil {
			if req.Context.DoctorID != nil {
				var doc Doctor
				if err := db.Where("id = ? AND tenant_id = ? AND active = ?", *req.Context.DoctorID, tenant.ID, true).First(&doc).Error; err == nil {
					conv.Draft.Doctor = doc.Name
				}
			}
			if req.Context.ReasonID != nil {
				var r ReasonOption
				if err := db.Where("id = ? AND tenant_id = ? AND active = ?", *req.Context.ReasonID, tenant.ID, true).First(&r).Error; err == nil {
					conv.Draft.Reason = r.Label
				}
			}
			if req.Context.Source != nil {
				conv.Draft.Source = sanitizeSource(*req.Context.Source)
			}
		}
	}
	if wt := strings.TrimSpace(req.WaiverToken); wt != "" && conv.Draft.WaiverToken == "" {
		conv.Draft.WaiverToken = wt
	}

	lowerMessage := strings.ToLower(messageText)
	tenantDoctors := tenantDoctorNames(tenant.ID)

	// respond helper saves LastUserMessage, LastAIMessage, Expecting, AwaitingConfirmation,
	// persists state via setConversation, and returns a JSON ChatResponse with SessionID.
	respond := func(replyMsg string, expecting string, awaitingConfirm bool, finalApp *Appointment) error {
		conv.LastUserMessage = messageText
		conv.LastAIMessage = replyMsg
		conv.Expecting = expecting
		conv.AwaitingConfirmation = awaitingConfirm
		setConversation(convKey, conv)

		if finalApp != nil {
			return c.JSON(ChatResponse{
				Message:     replyMsg,
				Appointment: finalApp,
				SessionID:   sessionID,
			})
		}
		return c.JSON(ChatResponse{
			Reply:     replyMsg,
			SessionID: sessionID,
		})
	}

	if conv.AwaitingConfirmation {
		if isAffirmative(lowerMessage) {
			finalReason := conv.Draft.Reason
			if strings.TrimSpace(finalReason) == "" {
				finalReason = "general consultation"
			}
			finalTime := normalizeTime(conv.Draft.Time)
			finalApp := Appointment{
				TenantID:        tenant.ID,
				PatientName:     conv.Draft.PatientName,
				Doctor:          conv.Draft.Doctor,
				Date:            conv.Draft.Date,
				Time:            finalTime,
				Reason:          finalReason,
				Status:          StatusPending,
				Source:          conv.Draft.Source,
				ConsentRecordID: conv.ConsentRecordID,
				WaiverToken:     conv.Draft.WaiverToken,
			}

			// Validate at confirm time:
			// Re-check date is not in the past, time is on grid, and slot is still free
			slots, err := availableTimeSlots(tenant.ID, conv.Draft.Date, conv.Draft.Doctor)
			slotAvailable := false
			if err == nil {
				for _, s := range slots {
					if s == finalTime {
						slotAvailable = true
						break
					}
				}
			}

			if !slotAvailable {
				altMsg := ""
				if len(slots) > 0 {
					altMsg = fmt.Sprintf(" Available times on %s with %s are: %s.", conv.Draft.Date, conv.Draft.Doctor, strings.Join(slots, ", "))
				} else {
					altMsg = fmt.Sprintf(" %s has no available slots on %s.", conv.Draft.Doctor, conv.Draft.Date)
				}
				reply := fmt.Sprintf("Sorry, that slot is no longer available.%s What time would you prefer instead?", altMsg)
				conv.Draft.Time = ""
				return respond(reply, "time", false, nil)
			}

			var alts []string
			unlockBilling := acquireTenantBillingLock(tenant.ID)
			bErr := db.Transaction(func(tx *gorm.DB) error {
				var err error
				alts, err = bookSlot(tx, tenant.ID, &finalApp)
				return err
			})
			unlockBilling()
			if bErr != nil {
				var creditErr *InsufficientCreditsError
				if errors.As(bErr, &creditErr) {
					return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
						"code":             creditErr.Code,
						"message":          fmt.Sprintf("Online booking is unavailable, please call the clinic (%s).", emergencyNum),
						"emergency_number": emergencyNum,
					})
				}
				altMsg := ""
				if len(alts) > 0 {
					altMsg = fmt.Sprintf(" Available times on %s with %s are: %s.", finalApp.Date, finalApp.Doctor, strings.Join(alts, ", "))
				}
				reply := fmt.Sprintf("Sorry, that slot is no longer available.%s What time would you prefer instead?", altMsg)
				conv.Draft.Time = ""
				return respond(reply, "time", false, nil)
			}

			reply := fmt.Sprintf("Great! Your appointment with %s on %s at %s for %s is confirmed, %s.",
				finalApp.Doctor, finalApp.Date, finalApp.Time, finalApp.Reason, finalApp.PatientName)
			if finalApp.Status == StatusPending {
				reply = fmt.Sprintf("Thank you, %s. Your appointment request with %s on %s at %s for %s has been submitted and is awaiting clinic confirmation.",
					finalApp.PatientName, finalApp.Doctor, finalApp.Date, finalApp.Time, finalApp.Reason)
			}
			// Clear conversation state on successful booking
			conv = ConversationState{}
			setConversation(convKey, conv)

			if finalApp.Status == StatusConfirmed && shouldSyncGoogleCalendar(tenant, &finalApp) {
				go func() {
					_ = syncAppointmentToGoogleCalendar(tenant, &finalApp)
				}()
			}
			if finalApp.Status == StatusConfirmed {
				notifyAppointmentEvent(tenant, &finalApp, EventAppointmentConfirmed, NotificationParams{})
				tid := tenant.ID
				dStr := nairobiDateStr(telemetryNowFunc())
				IncrementMetricDaily(dStr, &tid, "funnel_booking_confirmed", nil, 1)
				IncrementMetricDaily(dStr, nil, "funnel_booking_confirmed", nil, 1)
			}

			return c.JSON(ChatResponse{Message: reply, Appointment: &finalApp, SessionID: sessionID})
		}

		if isNegative(lowerMessage) && len(strings.Fields(lowerMessage)) <= 3 {
			reply := "No problem. What would you like to change?"
			return respond(reply, "", false, nil)
		}

		// If user provides more details instead of yes/no, clear confirmation flag and continue
		conv.AwaitingConfirmation = false
	}

	// 1. applyExpectedAnswer runs FIRST: if handled, return immediately
	if conv.Expecting != "" {
		if handled, expectedReply := applyExpectedAnswer(&conv, messageText, tenantDoctors); handled {
			// Check if all required fields are now present
			if conv.Draft.PatientName != "" && conv.Draft.Doctor != "" &&
				isValidDate(conv.Draft.Date) && isValidTime(conv.Draft.Time) {
				if conv.Draft.Reason == "" {
					reasonQ := fmt.Sprintf("Perfect! I have all the details. What is the reason for your appointment with %s on %s at %s?",
						conv.Draft.Doctor, conv.Draft.Date, conv.Draft.Time)
					return respond(reasonQ, "reason", false, nil)
				}
				confirmQ := fmt.Sprintf("I have your appointment with %s on %s at %s for %s. Does that look right? Please reply with yes to confirm or no to change.",
					conv.Draft.Doctor, conv.Draft.Date, conv.Draft.Time, conv.Draft.Reason)
				return respond(confirmQ, "", true, nil)
			}
			return respond(expectedReply, conv.Expecting, false, nil)
		}
	}

	// 2. LLM path only runs if applyExpectedAnswer didn't handle the message
	ap, _, err := AskForAppointmentFromMessageForTenant(tenant.ID, "", messageText, conv)
	if err != nil {
		log.Printf("[Chat Info] LLM fallback notice: %v", err)
	}

	// Any extracted doctor is validated against tenantDoctorNames; unknown doctors are dropped with the "couldn't find" reply
	if ap.Doctor != "" {
		if matchedDoc, ok := matchDoctor(ap.Doctor, tenantDoctors); ok {
			conv.Draft.Doctor = matchedDoc
		} else {
			docList := strings.Join(tenantDoctors, ", ")
			reply := fmt.Sprintf("I couldn't find a doctor called %s. Our doctors are: %s.", ap.Doctor, docList)
			return respond(reply, "doctor", false, nil)
		}
	}

	// Draft merge fills fields from the extracted appointment (valid dates/times only)
	if ap.PatientName != "" && isValidPatientNameCandidate(ap.PatientName) {
		conv.Draft.PatientName = formatPatientName(ap.PatientName)
	}
	if ap.Date != "" && isValidDate(ap.Date) {
		conv.Draft.Date = ap.Date
	}
	if ap.Time != "" {
		normalizedTime := normalizeTime(ap.Time)
		if isValidTime(normalizedTime) {
			conv.Draft.Time = normalizedTime
		}
	}
	if ap.Reason != "" {
		conv.Draft.Reason = strings.TrimSpace(ap.Reason)
	}

	// If the user provided doctor and date but not time, suggest available slots
	if conv.Draft.Doctor != "" && conv.Draft.Date != "" && conv.Draft.Time == "" {
		slots, err := availableTimeSlots(tenant.ID, conv.Draft.Date, conv.Draft.Doctor)
		if err == nil && len(slots) > 0 {
			tid := tenant.ID
			dStr := nairobiDateStr(telemetryNowFunc())
			IncrementMetricDaily(dStr, &tid, "funnel_slot_offered", nil, 1)
			IncrementMetricDaily(dStr, nil, "funnel_slot_offered", nil, 1)
			reply := fmt.Sprintf("I found these available times with %s on %s: %s. Which one works best for you?",
				conv.Draft.Doctor, conv.Draft.Date, strings.Join(slots, ", "))
			return respond(reply, "time", false, nil)
		}
	}

	// When a patient states a time directly in chat, validate it against availability before moving to confirmation
	if conv.Draft.Doctor != "" && isValidDate(conv.Draft.Date) && isValidTime(conv.Draft.Time) {
		slots, err := availableTimeSlots(tenant.ID, conv.Draft.Date, conv.Draft.Doctor)
		slotAvailable := false
		if err == nil {
			for _, s := range slots {
				if s == conv.Draft.Time {
					slotAvailable = true
					break
				}
			}
		}
		if !slotAvailable {
			altMsg := ""
			if err != nil {
				altMsg = fmt.Sprintf(" (%v)", err)
			} else if len(slots) > 0 {
				altMsg = fmt.Sprintf(" Available times on %s with %s are: %s.", conv.Draft.Date, conv.Draft.Doctor, strings.Join(slots, ", "))
			} else {
				altMsg = fmt.Sprintf(" %s has no available slots on %s.", conv.Draft.Doctor, conv.Draft.Date)
			}
			reply := fmt.Sprintf("The time %s is not available.%s Which time works best for you?", conv.Draft.Time, altMsg)
			conv.Draft.Time = ""
			return respond(reply, "time", false, nil)
		}
	}

	// Check if we now have all required fields
	updatedHasAll := conv.Draft.Doctor != "" &&
		conv.Draft.PatientName != "" &&
		isValidDate(conv.Draft.Date) &&
		isValidTime(conv.Draft.Time)

	if updatedHasAll {
		if strings.TrimSpace(conv.Draft.Reason) == "" {
			reasonReply := fmt.Sprintf("Perfect! I have all the details. What is the reason for your appointment with %s on %s at %s?",
				conv.Draft.Doctor, conv.Draft.Date, conv.Draft.Time)
			return respond(reasonReply, "reason", false, nil)
		}

		confirmationReply := fmt.Sprintf("I have your appointment with %s on %s at %s for %s. Does that look right? Please reply with yes to confirm or no to change.",
			conv.Draft.Doctor, conv.Draft.Date, conv.Draft.Time, conv.Draft.Reason)
		return respond(confirmationReply, "", true, nil)
	}

	// Slot questions come from nextSlotQuestion (Go), not the LLM
	nextSlot, nextQ := nextSlotQuestion(conv.Draft, tenantDoctors)
	return respond(nextQ, nextSlot, false, nil)
}

func listAppointments(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return fiber.NewError(fiber.StatusUnauthorized, "tenant not found in token")
	}

	query := db.Where("tenant_id = ?", tenantID)
	if restricted, docID, matchNames := resolveUserAppointmentScope(c, tenantID); restricted {
		if docID > 0 && len(matchNames) > 0 {
			query = query.Where("doctor_id = ? OR LOWER(TRIM(doctor)) IN ?", docID, matchNames)
		} else if docID > 0 {
			query = query.Where("doctor_id = ?", docID)
		} else if len(matchNames) > 0 {
			query = query.Where("LOWER(TRIM(doctor)) IN ?", matchNames)
		} else {
			return c.JSON([]Appointment{})
		}
	}

	var apps []Appointment
	if err := query.Order("created_at DESC").Find(&apps).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to list appointments")
	}
	return c.JSON(apps)
}

func createAppointment(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return fiber.NewError(fiber.StatusUnauthorized, "tenant not found in token")
	}

	var in Appointment
	if err := c.BodyParser(&in); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	in.PatientName = strings.TrimSpace(in.PatientName)
	in.Doctor = strings.TrimSpace(in.Doctor)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Status == "" {
		in.Status = StatusPending
	}
	if !isValidStatus(in.Status) {
		return fiber.NewError(fiber.StatusBadRequest, "invalid appointment status")
	}
	in.TenantID = tenantID
	in.StaffBooking = true
	if userID, uOk := c.Locals("user_id").(uint); uOk && userID > 0 {
		uid := userID
		in.ConfirmedByUserID = &uid
	}
	if in.Source == nil || strings.TrimSpace(*in.Source) == "" {
		dashSrc := "dashboard"
		in.Source = &dashSrc
	}
	if in.PatientName == "" || in.Doctor == "" || !isValidDate(in.Date) || !isValidTime(in.Time) {
		return fiber.NewError(fiber.StatusBadRequest, "patient, doctor, valid date and time required")
	}

	var alts []string
	err := db.Transaction(func(tx *gorm.DB) error {
		var bErr error
		alts, bErr = bookSlot(tx, tenantID, &in)
		return bErr
	})
	if err != nil {
		if len(alts) > 3 {
			alts = alts[:3]
		}
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"message":      err.Error(),
			"code":         ErrCodeSlotTaken,
			"alternatives": alts,
		})
	}
	if in.TenantID > 0 {
		var tenant Tenant
		if err := db.First(&tenant, in.TenantID).Error; err == nil {
			if in.Status == StatusConfirmed && shouldSyncGoogleCalendar(tenant, &in) {
				go func() {
					_ = syncAppointmentToGoogleCalendar(tenant, &in)
				}()
			}
			if in.Status == StatusConfirmed {
				notifyAppointmentEvent(tenant, &in, EventAppointmentConfirmed, NotificationParams{})
			}
		}
	}

	return c.Status(fiber.StatusCreated).JSON(in)
}

func updateAppointment(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return fiber.NewError(fiber.StatusUnauthorized, "tenant not found in token")
	}

	id := c.Params("id")
	var ap Appointment
	if err := db.Where("id = ? AND tenant_id = ?", id, tenantID).First(&ap).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "not found")
	}
	if !canAccessScopedAppointment(c, tenantID, &ap) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: you can only manage appointments assigned to your schedule")
	}
	var in Appointment
	if err := c.BodyParser(&in); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}

	isCancelOnly := in.Status == StatusCancelled && in.Date == "" && in.Time == "" && in.Doctor == "" && in.PatientName == "" && in.Reason == ""
	if isCancelOnly {
		if !hasPermission(c, PermAppointmentsCancel) && !hasPermission(c, PermAppointmentsEdit) {
			return fiber.NewError(fiber.StatusForbidden, "permission denied: missing 'appointments.cancel'")
		}
	} else {
		if !hasPermission(c, PermAppointmentsEdit) {
			return fiber.NewError(fiber.StatusForbidden, "permission denied: missing 'appointments.edit'")
		}
	}

	prevAp := ap
	prevStatus := ap.Status
	prevDate := ap.Date
	prevTime := ap.Time
	prevDoctor := ap.Doctor
	actorUserID, _ := c.Locals("user_id").(uint)

	var tenant Tenant
	_ = db.First(&tenant, tenantID).Error

	if in.Status != "" {
		if !isValidStatus(in.Status) {
			return fiber.NewError(fiber.StatusBadRequest, "invalid appointment status")
		}
		ap.Status = in.Status
	}

	slotChanged := false
	doctorChanged := false
	if in.Date != "" && in.Date != ap.Date {
		if !isValidDate(in.Date) {
			return fiber.NewError(fiber.StatusBadRequest, "invalid date")
		}
		ap.Date = in.Date
		slotChanged = true
	}
	if in.Time != "" && in.Time != ap.Time {
		if !isValidTime(in.Time) {
			return fiber.NewError(fiber.StatusBadRequest, "invalid time")
		}
		ap.Time = in.Time
		slotChanged = true
	}
	if in.Doctor != "" && in.Doctor != ap.Doctor {
		ap.Doctor = in.Doctor
		slotChanged = true
		doctorChanged = true
	}

	ap.PatientName = choose(in.PatientName, ap.PatientName)
	ap.Reason = choose(in.Reason, ap.Reason)
	if prevStatus != ap.Status || slotChanged {
		if ap.Version < 1 {
			ap.Version = 1
		} else {
			ap.Version++
		}
	}
	if prevStatus != StatusCancelled && ap.Status == StatusCancelled {
		ap.CancelReason = normalizeCancelReason(in.CancelReason, CancelReasonClinic)
		if ap.CancelledBy == "" && actorUserID > 0 {
			ap.CancelledBy = fmt.Sprintf("staff:%d", actorUserID)
		}
	}
	newlyConfirmed := prevStatus == StatusPending && ap.Status == StatusConfirmed
	if newlyConfirmed {
		nowUTC := time.Now().UTC()
		tCopy := nowUTC
		ap.ConfirmedAt = &tCopy
		if actorUserID > 0 {
			idCopy := actorUserID
			ap.ConfirmedByUserID = &idCopy
		}
		ap.ConfirmationMethod = ConfirmMethodStaff
	}

	if slotChanged {
		var alts []string
		unlockBilling := acquireTenantBillingLock(tenantID)
		err := db.Transaction(func(tx *gorm.DB) error {
			var bErr error
			alts, bErr = bookSlot(tx, tenantID, &ap)
			if bErr != nil {
				return bErr
			}
			if newlyConfirmed && isBillingEnabled() && shouldChargeBookingCredit(&ap) {
				if err := chargeOrWaiveConfirmationTx(tx, tenant, &ap, fmt.Sprintf("staff:%d", actorUserID), time.Now().UTC()); err != nil {
					return err
				}
			}
			if prevStatus != StatusCancelled && ap.Status == StatusCancelled {
				actor, _ := c.Locals("email").(string)
				if actor == "" {
					actor = "staff:dashboard"
				}
				return RefundCreditForCancellationTx(tx, &ap, actor, time.Now().UTC())
			}
			return nil
		})
		unlockBilling()
		if err != nil {
			var creditErr *InsufficientCreditsError
			if errors.As(err, &creditErr) {
				status := fiber.StatusPaymentRequired
				if creditErr.Code == ErrCodeTenantSuspended {
					status = fiber.StatusForbidden
				}
				return c.Status(status).JSON(fiber.Map{"code": creditErr.Code, "message": "Unable to confirm appointment: insufficient booking credits."})
			}
			if len(alts) > 3 {
				alts = alts[:3]
			}
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"message":      err.Error(),
				"code":         ErrCodeSlotTaken,
				"alternatives": alts,
			})
		}
	} else {
		unlockBilling := acquireTenantBillingLock(tenantID)
		saveErr := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Save(&ap).Error; err != nil {
				return err
			}
			if newlyConfirmed && isBillingEnabled() && shouldChargeBookingCredit(&ap) {
				if err := chargeOrWaiveConfirmationTx(tx, tenant, &ap, fmt.Sprintf("staff:%d", actorUserID), time.Now().UTC()); err != nil {
					return err
				}
			}
			if prevStatus != StatusCancelled && ap.Status == StatusCancelled {
				actor, _ := c.Locals("email").(string)
				if actor == "" {
					actor = "staff:dashboard"
				}
				return RefundCreditForCancellationTx(tx, &ap, actor, time.Now().UTC())
			}
			return nil
		})
		unlockBilling()
		if saveErr != nil {
			var creditErr *InsufficientCreditsError
			if errors.As(saveErr, &creditErr) {
				status := fiber.StatusPaymentRequired
				if creditErr.Code == ErrCodeTenantSuspended {
					status = fiber.StatusForbidden
				}
				return c.Status(status).JSON(fiber.Map{"code": creditErr.Code, "message": "Unable to confirm appointment: insufficient booking credits."})
			}
			return fiber.NewError(fiber.StatusInternalServerError, "failed to update")
		}
	}

	if err := db.First(&tenant, tenantID).Error; err == nil {
		if ap.Status == StatusCancelled && (ap.GoogleEventID != "" || ap.ClinicGoogleEventID != "" || ap.DoctorGoogleEventID != "") {
			go func(t Tenant, app Appointment) {
				_ = deleteAppointmentGoogleCalendarEvents(t, &app)
			}(tenant, ap)
		} else if (slotChanged || newlyConfirmed) && shouldSyncGoogleCalendar(tenant, &ap) {
			go func(t Tenant, oldApp, newApp Appointment) {
				_ = syncUpdatedAppointmentToGoogleCalendar(t, &oldApp, &newApp)
			}(tenant, prevAp, ap)
		}

		// Route all appointment change notifications strictly through the Part 2 notification service.
		if prevStatus != StatusCancelled && ap.Status == StatusCancelled {
			if ap.CancelReason == CancelReasonPatient {
				var existingCancelNotif int64
				db.Model(&Notification{}).Where("tenant_id = ? AND appointment_id = ? AND event_type IN ?",
					tenant.ID, ap.ID, []string{EventAppointmentCancelledClinic, EventDoctorUnavailable, EventBookingUnconfirmed}).Count(&existingCancelNotif)
				if existingCancelNotif == 0 {
					notifyAppointmentEvent(tenant, &ap, EventAppointmentCancelledClinic, NotificationParams{})
				}
			} else {
				notifyAppointmentEvent(tenant, &ap, EventAppointmentCancelledClinic, NotificationParams{})
			}
		} else if newlyConfirmed {
			notifyAppointmentEvent(tenant, &ap, EventAppointmentConfirmed, NotificationParams{})
		} else if doctorChanged && prevDoctor != ap.Doctor && prevDate == ap.Date && prevTime == ap.Time {
			notifyAppointmentEvent(tenant, &ap, EventDoctorChanged, NotificationParams{})
		} else if slotChanged {
			notifyAppointmentEvent(tenant, &ap, EventAppointmentRescheduled, NotificationParams{})
		}
	}

	return c.JSON(ap)
}

func deleteAppointment(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return fiber.NewError(fiber.StatusUnauthorized, "tenant not found in token")
	}

	id := c.Params("id")
	var ap Appointment
	if err := db.Where("id = ? AND tenant_id = ?", id, tenantID).First(&ap).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "appointment not found")
	}
	if !canAccessScopedAppointment(c, tenantID, &ap) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: you can only delete appointments assigned to your schedule")
	}

	if ap.GoogleEventID != "" || ap.ClinicGoogleEventID != "" || ap.DoctorGoogleEventID != "" {
		var tenant Tenant
		if tErr := db.First(&tenant, tenantID).Error; tErr == nil {
			go func(t Tenant, app Appointment) {
				_ = deleteAppointmentGoogleCalendarEvents(t, &app)
			}(tenant, ap)
		}
	}

	if err := db.Delete(&ap).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to delete")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

type createDoctorRequest struct {
	Name               string  `json:"name"`
	Specialty          string  `json:"specialty"`
	Bio                string  `json:"bio"`
	WorkDays           string  `json:"work_days"`
	WorkStart          string  `json:"work_start"`
	WorkEnd            string  `json:"work_end"`
	SlotMinutes        int     `json:"slot_minutes"`
	ConsultationFee    float64 `json:"consultation_fee"`
	BranchID           *uint   `json:"branch_id"`
	BranchName         string  `json:"branch_name"`
	GoogleCalendarID   string  `json:"google_calendar_id"`
	ConfirmExtraDoctor bool    `json:"confirm_extra_doctor"`
	ExtraPaymentID     uint    `json:"extra_payment_id"`
}

type createReasonRequest struct {
	Label string `json:"label"`
}

func listDoctors(c *fiber.Ctx) error {
	tenantSlug := c.Params("tenant")
	if tenantSlug == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing tenant")
	}

	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	query := db.Where("tenant_id = ?", tenant.ID)
	// Public routes only show active doctors; admin routes show all
	if !strings.Contains(c.Path(), "/admin/") {
		query = query.Where("active = ?", true)
	}

	var doctors []Doctor
	if err := query.Order("name ASC").Find(&doctors).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list doctors")
	}
	for i := range doctors {
		doctors[i].GoogleCalendarSynced = strings.TrimSpace(doctors[i].GoogleCalendarToken) != ""
	}
	c.Set("Cache-Control", "no-store, no-cache, must-revalidate")
	return c.JSON(doctors)
}

type patchDoctorRequest struct {
	Name               *string  `json:"name"`
	Specialty          *string  `json:"specialty"`
	Bio                *string  `json:"bio"`
	WorkDays           *string  `json:"work_days"`
	WorkStart          *string  `json:"work_start"`
	WorkEnd            *string  `json:"work_end"`
	SlotMinutes        *int     `json:"slot_minutes"`
	Active             *bool    `json:"active"`
	ConsultationFee    *float64 `json:"consultation_fee"`
	BranchID           *uint    `json:"branch_id"`
	BranchName         *string  `json:"branch_name"`
	GoogleCalendarID   *string  `json:"google_calendar_id"`
	ConfirmExtraDoctor bool     `json:"confirm_extra_doctor"`
	ExtraPaymentID     uint     `json:"extra_payment_id"`
}

type patchReasonRequest struct {
	Name   *string `json:"name"`
	Label  *string `json:"label"`
	Active *bool   `json:"active"`
}

func parseHHMMToMinutes(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil {
		return 0, false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func patchDoctor(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	docID, err := c.ParamsInt("id")
	if err != nil || docID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid doctor id")
	}

	var doc Doctor
	if err := db.Where("id = ? AND tenant_id = ?", docID, tenantID).First(&doc).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "doctor not found")
	}

	var req patchDoctorRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "name cannot be empty")
		}
		doc.Name = name
	}
	if req.Specialty != nil {
		doc.Specialty = strings.TrimSpace(*req.Specialty)
	}
	if req.Bio != nil {
		doc.Bio = strings.TrimSpace(*req.Bio)
	}
	if req.WorkDays != nil {
		wd := strings.TrimSpace(*req.WorkDays)
		if wd == "" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "work_days cannot be empty")
		}
		doc.WorkDays = wd
	}

	newStart := doc.WorkStart
	newEnd := doc.WorkEnd
	if req.WorkStart != nil {
		newStart = strings.TrimSpace(*req.WorkStart)
	}
	if req.WorkEnd != nil {
		newEnd = strings.TrimSpace(*req.WorkEnd)
	}

	startMins, okStart := parseHHMMToMinutes(newStart)
	endMins, okEnd := parseHHMMToMinutes(newEnd)
	if !okStart || !okEnd {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid working hours format (HH:MM required)")
	}
	if startMins >= endMins {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "work_start must be earlier than work_end")
	}
	doc.WorkStart = newStart
	doc.WorkEnd = newEnd

	if req.SlotMinutes != nil {
		if *req.SlotMinutes < 10 || *req.SlotMinutes > 120 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "slot_minutes must be between 10 and 120")
		}
		doc.SlotMinutes = *req.SlotMinutes
	}

	prevActive := doc.Active
	if req.Active != nil {
		doc.Active = *req.Active
	}

	if !prevActive && doc.Active {
		chk, cErr := CheckExtraDoctorAdditionTx(db, tenantID, req.ConfirmExtraDoctor, req.ExtraPaymentID, billingNow())
		if cErr != nil {
			return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to verify plan doctor limit")
		}
		if !chk.Allowed {
			status := fiber.StatusConflict
			if chk.Code == ErrCodeUpgradeRequired {
				status = fiber.StatusForbidden
			}
			return c.Status(status).JSON(fiber.Map{
				"code":         chk.Code,
				"message":      chk.Message,
				"extra_doctor": chk,
			})
		}
	}

	if req.ConsultationFee != nil && *req.ConsultationFee >= 0 {
		doc.ConsultationFee = *req.ConsultationFee
	}
	if req.BranchID != nil {
		doc.BranchID = req.BranchID
		var branch Branch
		if err := db.Where("id = ? AND tenant_id = ?", *req.BranchID, tenantID).First(&branch).Error; err == nil {
			doc.BranchName = branch.Name
		}
	}
	if req.BranchName != nil {
		doc.BranchName = strings.TrimSpace(*req.BranchName)
	}

	if req.GoogleCalendarID != nil {
		doc.GoogleCalendarID = strings.TrimSpace(*req.GoogleCalendarID)
	}

	if err := db.Save(&doc).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update doctor")
	}

	if doc.Active {
		_, _ = MaybeActivateTenantTrialTx(db, tenantID, billingNow(), false)
	}

	return c.JSON(doc)
}

func createDoctor(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req createDoctorRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if strings.TrimSpace(req.Name) == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "doctor name is required")
	}

	workDays := strings.TrimSpace(req.WorkDays)
	if workDays == "" {
		workDays = "Mon,Tue,Wed,Thu,Fri,Sat"
	}
	workStart := strings.TrimSpace(req.WorkStart)
	if workStart == "" {
		workStart = "09:00"
	}
	workEnd := strings.TrimSpace(req.WorkEnd)
	if workEnd == "" {
		workEnd = "17:00"
	}
	slotMins := req.SlotMinutes
	if slotMins <= 0 {
		slotMins = 30
	}

	startMins, okStart := parseHHMMToMinutes(workStart)
	endMins, okEnd := parseHHMMToMinutes(workEnd)
	if !okStart || !okEnd {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid working hours format (HH:MM required)")
	}
	if startMins >= endMins {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "work_start must be earlier than work_end")
	}
	if slotMins < 10 || slotMins > 120 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "slot_minutes must be between 10 and 120")
	}

	branchName := strings.TrimSpace(req.BranchName)
	if req.BranchID != nil && branchName == "" {
		var branch Branch
		if err := db.Where("id = ? AND tenant_id = ?", *req.BranchID, tenantID).First(&branch).Error; err == nil {
			branchName = branch.Name
		}
	}

	doctor := Doctor{
		TenantID:         tenantID,
		Name:             strings.TrimSpace(req.Name),
		Specialty:        strings.TrimSpace(req.Specialty),
		Bio:              strings.TrimSpace(req.Bio),
		WorkDays:         workDays,
		WorkStart:        workStart,
		WorkEnd:          workEnd,
		SlotMinutes:      slotMins,
		Active:           true,
		ConsultationFee:  req.ConsultationFee,
		BranchID:         req.BranchID,
		BranchName:       branchName,
		GoogleCalendarID: strings.TrimSpace(req.GoogleCalendarID),
	}

	chk, cErr := CheckExtraDoctorAdditionTx(db, tenantID, req.ConfirmExtraDoctor, req.ExtraPaymentID, billingNow())
	if cErr != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to verify plan doctor limit")
	}
	if !chk.Allowed {
		status := fiber.StatusConflict
		if chk.Code == ErrCodeUpgradeRequired {
			status = fiber.StatusForbidden
		}
		return c.Status(status).JSON(fiber.Map{
			"code":         chk.Code,
			"message":      chk.Message,
			"extra_doctor": chk,
		})
	}

	if err := db.Create(&doctor).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create doctor")
	}
	_, _ = MaybeActivateTenantTrialTx(db, tenantID, billingNow(), false)
	RecordSystemCRMActivity(tenantID, "system_doctor_added", fmt.Sprintf("Added doctor profile (%s)", doctor.Name), nil)
	EvaluateCRMStageAndTasksForTenant(db, tenantID, billingNow())
	return c.Status(fiber.StatusCreated).JSON(doctor)
}

func listReasons(c *fiber.Ctx) error {
	tenantSlug := c.Params("tenant")
	if tenantSlug == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing tenant")
	}

	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	query := db.Where("tenant_id = ?", tenant.ID)
	// Public routes only show active reasons; admin routes show all
	if !strings.Contains(c.Path(), "/admin/") {
		query = query.Where("active = ?", true)
	}

	var reasons []ReasonOption
	if err := query.Order("label ASC").Find(&reasons).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list reasons")
	}
	return c.JSON(reasons)
}

func patchReason(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	reasonID, err := c.ParamsInt("id")
	if err != nil || reasonID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid reason id")
	}

	var reason ReasonOption
	if err := db.Where("id = ? AND tenant_id = ?", reasonID, tenantID).First(&reason).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "reason not found")
	}

	var req patchReasonRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	if req.Label != nil {
		lbl := strings.TrimSpace(*req.Label)
		if lbl == "" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "label cannot be empty")
		}
		reason.Label = lbl
	} else if req.Name != nil {
		lbl := strings.TrimSpace(*req.Name)
		if lbl == "" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "name cannot be empty")
		}
		reason.Label = lbl
	}

	if req.Active != nil {
		reason.Active = *req.Active
	}

	if err := db.Save(&reason).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update reason")
	}

	return c.JSON(reason)
}

func createReason(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req createReasonRequest
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	cleanLabel := strings.TrimSpace(req.Label)
	if cleanLabel == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "reason label is required")
	}

	var existing ReasonOption
	if err := db.Where("tenant_id = ? AND LOWER(TRIM(label)) = LOWER(TRIM(?))", tenantID, cleanLabel).First(&existing).Error; err == nil {
		if !existing.Active {
			existing.Active = true
			if saveErr := db.Save(&existing).Error; saveErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to reactivate reason")
			}
			return c.Status(fiber.StatusOK).JSON(existing)
		}
		return sendError(c, fiber.StatusConflict, ErrCodeValidationError, "reason already exists")
	}

	reason := ReasonOption{
		TenantID: tenantID,
		Label:    cleanLabel,
		Active:   true,
	}

	if err := db.Create(&reason).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create reason")
	}
	return c.Status(fiber.StatusCreated).JSON(reason)
}

func deleteReason(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	reasonID, err := c.ParamsInt("id")
	if err != nil || reasonID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid reason id")
	}

	var reason ReasonOption
	if err := db.Where("id = ? AND tenant_id = ?", reasonID, tenantID).First(&reason).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "reason not found")
	}

	if err := db.Where("id = ? AND tenant_id = ?", reasonID, tenantID).Delete(&ReasonOption{}).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to delete reason")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

type availabilityResponse struct {
	Date          string   `json:"date"`
	Doctor        string   `json:"doctor,omitempty"`
	AvailableTimes []string `json:"available_times"`
}

func getAvailability(c *fiber.Ctx) error {
	tenantSlug := c.Params("tenant")
	if tenantSlug == "" {
		return fiber.NewError(fiber.StatusBadRequest, "missing tenant")
	}

	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	date := strings.TrimSpace(c.Query("date"))
	doctorName := strings.TrimSpace(c.Query("doctor"))
	if date == "" || !isValidDate(date) {
		return fiber.NewError(fiber.StatusBadRequest, "valid date is required (YYYY-MM-DD)")
	}
	if doctorName == "" {
		return fiber.NewError(fiber.StatusBadRequest, "doctor parameter is required to check availability")
	}

	slots, err := availableTimeSlots(tenant.ID, date, doctorName)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	return c.JSON(availabilityResponse{
		Date:           date,
		Doctor:         doctorName,
		AvailableTimes: slots,
	})
}

func listCompanies(c *fiber.Ctx) error {
	var companies []Tenant
	if err := db.Order("created_at DESC").Find(&companies).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to list companies")
	}
	return c.JSON(companies)
}

func listUsers(c *fiber.Ctx) error {
	var users []User
	if err := db.Order("created_at DESC").Find(&users).Error; err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to list users")
	}
	return c.JSON(users)
}

func choose(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return b
}

type TenantSettingsRequest struct {
	Name                *string   `json:"name"`
	EmergencyNumber     *string   `json:"emergency_number"`
	EmergencyMessage    *string   `json:"emergency_message"`
	BookingLinkEnabled  *bool     `json:"booking_link_enabled"`
	AllowedEmbedOrigins *[]string `json:"allowed_embed_origins"`
	PrivacyURL          *string   `json:"privacy_url"`
	OnboardingCompleted *bool     `json:"onboarding_completed"`
	OnboardingStep      *int      `json:"onboarding_step"`

	// Chatwoot & WhatsApp
	ChatwootEnabled   *bool   `json:"chatwoot_enabled"`
	ChatwootBaseURL   *string `json:"chatwoot_base_url"`
	ChatwootAPIToken  *string `json:"chatwoot_api_token"`
	ChatwootAccountID *int    `json:"chatwoot_account_id"`
	ChatwootInboxID   *int    `json:"chatwoot_inbox_id"`

	// Google Calendar
	GoogleCalendarEnabled      *bool   `json:"google_calendar_enabled"`
	GoogleCalendarID           *string `json:"google_calendar_id"`
	GoogleCalendarToken        *string `json:"google_calendar_token"`
	GoogleClientID             *string `json:"google_client_id"`
	GoogleClientSecret         *string `json:"google_client_secret"`
	GcalEventDetail            *string `json:"gcal_event_detail"`
	GcalFullDetailAcknowledged *bool   `json:"gcal_full_detail_acknowledged"`

	// Clerk SSO
	ClerkEnabled        *bool   `json:"clerk_enabled"`
	ClerkPublishableKey *string `json:"clerk_publishable_key"`
	ClerkSecretKey      *string `json:"clerk_secret_key"`

	// Consent preferences
	WhatsAppConsentMode  *string `json:"whatsapp_consent_mode"`
	ConsentPolicyVersion *string `json:"consent_policy_version"`

	// Booking confirmation & rebook waiver settings
	BookingConfirmationMode *string `json:"booking_confirmation_mode"`
	PendingExpiryHours      *int    `json:"pending_expiry_hours"`
	RebookCreditWaiverDays  *int    `json:"rebook_credit_waiver_days"`

	// WhatsApp Cloud API connection (Script 5 Part 3)
	WhatsAppWABAID        *string `json:"whatsapp_waba_id"`
	WhatsAppPhoneNumberID *string `json:"whatsapp_phone_number_id"`
	WhatsAppAccessToken   *string `json:"whatsapp_access_token"`

	// Provider Profile & Omnichannel AI Preferences
	ProviderType          *string  `json:"provider_type"`
	Description           *string  `json:"description"`
	LogoURL               *string  `json:"logo_url"`
	Address               *string  `json:"address"`
	Phone                 *string  `json:"phone"`
	WhatsAppNumber        *string  `json:"whatsapp_number"`
	BusinessHours         *string  `json:"business_hours"`
	CancellationPolicy    *string  `json:"cancellation_policy"`
	ReschedulingPolicy    *string  `json:"rescheduling_policy"`
	Timezone              *string  `json:"timezone"`
	AIReceptionistEnabled       *bool    `json:"ai_receptionist_enabled"`
	MarketplaceEnabled          *bool    `json:"marketplace_enabled"`
	HandoffKeywords             *string  `json:"handoff_keywords"`
	BaselineNoShowPercent       *float64 `json:"baseline_no_show_percent"`
	ClinicType                  *string  `json:"clinic_type"`
	County                      *string  `json:"county"`
	BranchCount                 *int     `json:"branch_count"`
	ExpectedMonthlyBookingsBand *string  `json:"expected_monthly_bookings_band"`
}

type TenantSettingsResponse struct {
	Name                string   `json:"name,omitempty"`
	Slug                string   `json:"slug,omitempty"`
	EmergencyNumber     string   `json:"emergency_number"`
	EmergencyMessage    string   `json:"emergency_message"`
	BookingLinkEnabled  bool     `json:"booking_link_enabled"`
	AllowedEmbedOrigins []string `json:"allowed_embed_origins"`
	PrivacyURL          string   `json:"privacy_url,omitempty"`
	OnboardingCompleted bool     `json:"onboarding_completed"`
	OnboardingStep      int      `json:"onboarding_step"`

	// Chatwoot & WhatsApp
	ChatwootEnabled                bool       `json:"chatwoot_enabled"`
	ChatwootBaseURL                string     `json:"chatwoot_base_url,omitempty"`
	ChatwootAPITokenConfigured     bool       `json:"chatwoot_api_token_configured"`
	ChatwootAPITokenMasked         string     `json:"chatwoot_api_token_masked,omitempty"`
	ChatwootAccountID              int        `json:"chatwoot_account_id,omitempty"`
	ChatwootInboxID                int        `json:"chatwoot_inbox_id,omitempty"`
	ChatwootWebhookConfigured      bool       `json:"chatwoot_webhook_configured"`
	ChatwootWebhookSecretMasked    string     `json:"chatwoot_webhook_secret_masked,omitempty"`
	ChatwootWebhookTokenMasked     string     `json:"chatwoot_webhook_token_masked,omitempty"`
	ChatwootWebhookPrevExpiresAt   *time.Time `json:"chatwoot_webhook_prev_expires_at,omitempty"`
	ChatwootWebhookEnforcement     string     `json:"chatwoot_webhook_enforcement"`
	ChatwootWebhookNotSecured      bool       `json:"chatwoot_webhook_not_secured"`
	ChatwootUnsignedLast24h        int64      `json:"chatwoot_unsigned_last_24h"`
	ChatwootLastUnsignedAt         *time.Time `json:"chatwoot_last_unsigned_at,omitempty"`
	RevealedChatwootWebhookSecret  string     `json:"revealed_chatwoot_webhook_secret,omitempty"`
	RevealedChatwootWebhookToken   string     `json:"revealed_chatwoot_webhook_token,omitempty"`

	// Google Calendar
	GoogleCalendarEnabled        bool   `json:"google_calendar_enabled"`
	GoogleCalendarID             string `json:"google_calendar_id,omitempty"`
	GoogleConnectedEmail         string `json:"google_connected_email,omitempty"`
	GoogleCalendarTokenMasked    string `json:"google_calendar_token_masked,omitempty"`
	GoogleClientID               string `json:"google_client_id,omitempty"`
	GoogleClientSecretMasked     string `json:"google_client_secret_masked,omitempty"`
	GoogleClientSecretConfigured bool   `json:"google_client_secret_configured"`
	GcalEventDetail              string `json:"gcal_event_detail"`

	// Clerk SSO
	ClerkEnabled             bool   `json:"clerk_enabled"`
	ClerkPublishableKey      string `json:"clerk_publishable_key,omitempty"`
	ClerkSecretKeyMasked     string `json:"clerk_secret_key_masked,omitempty"`
	ClerkSecretKeyConfigured bool   `json:"clerk_secret_key_configured"`

	// Provider Profile & Omnichannel AI Preferences
	ProviderType          string `json:"provider_type,omitempty"`
	Description           string `json:"description,omitempty"`
	LogoURL               string `json:"logo_url,omitempty"`
	Address               string `json:"address,omitempty"`
	Phone                 string `json:"phone,omitempty"`
	WhatsAppNumber        string `json:"whatsapp_number,omitempty"`
	BusinessHours         string `json:"business_hours,omitempty"`
	CancellationPolicy    string `json:"cancellation_policy,omitempty"`
	ReschedulingPolicy    string `json:"rescheduling_policy,omitempty"`
	Timezone              string `json:"timezone,omitempty"`
	AIReceptionistEnabled bool   `json:"ai_receptionist_enabled"`
	MarketplaceEnabled    bool   `json:"marketplace_enabled"`
	HandoffKeywords       string `json:"handoff_keywords,omitempty"`
	WhatsAppConsentMode     string `json:"whatsapp_consent_mode"`
	ConsentPolicyVersion    string `json:"consent_policy_version"`
	BookingConfirmationMode       string `json:"booking_confirmation_mode"`
	PendingExpiryHours            int    `json:"pending_expiry_hours"`
	RebookCreditWaiverDays        int    `json:"rebook_credit_waiver_days"`
	WhatsAppWABAID                string `json:"whatsapp_waba_id,omitempty"`
	WhatsAppPhoneNumberID         string `json:"whatsapp_phone_number_id,omitempty"`
	WhatsAppAccessTokenMasked     string   `json:"whatsapp_access_token_masked,omitempty"`
	WhatsAppAccessTokenConfigured bool     `json:"whatsapp_access_token_configured"`
	BaselineNoShowPercent         *float64 `json:"baseline_no_show_percent,omitempty"`
}

type TenantPublicConfigResponse struct {
	Name                 string   `json:"name"`
	Slug                 string   `json:"slug"`
	BookingEnabled       bool     `json:"booking_enabled"`
	EmergencyNumber      string   `json:"emergency_number"`
	PrivacyURL           string   `json:"privacy_url"`
	ConsentPolicyVersion string   `json:"consent_policy_version"`
	LogoURL              string   `json:"logo_url,omitempty"`
	AllowedEmbedOrigins  []string `json:"allowed_embed_origins"`
	ChatwootEnabled      bool     `json:"chatwoot_enabled"`
	ChatwootBaseURL      string   `json:"chatwoot_base_url,omitempty"`
	ChatwootInboxID      int      `json:"chatwoot_inbox_id,omitempty"`
	ClerkEnabled         bool     `json:"clerk_enabled"`
	ClerkPublishableKey  string   `json:"clerk_publishable_key,omitempty"`
}

var emergencyNumberRegex = regexp.MustCompile(`^[0-9+ ]{0,20}$`)

func stripControlChars(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 || r == '\n' || r == '\r' || r == '\t' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isValidDomainLabel(label string) bool {
	if len(label) == 0 || len(label) > 63 {
		return false
	}
	for i, r := range label {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		if r == '-' && i > 0 && i < len(label)-1 {
			continue
		}
		return false
	}
	return true
}

func validateOrigin(raw string, isDev bool) (string, error) {
	orig := strings.ToLower(strings.TrimSpace(raw))
	if orig == "" {
		return "", errors.New("origin cannot be empty")
	}

	// Must not have trailing slash, query, or path
	if strings.HasSuffix(orig, "/") || strings.Contains(orig, "?") || strings.Contains(orig, "#") {
		return "", errors.New("origin must not contain paths, queries, fragments or trailing slashes")
	}

	// In development only: http://localhost[:port]
	if strings.HasPrefix(orig, "http://localhost") {
		if !isDev {
			return "", errors.New("http://localhost is only allowed in development environment")
		}
		rest := strings.TrimPrefix(orig, "http://localhost")
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return "", errors.New("invalid localhost origin")
			}
			portStr := rest[1:]
			port, err := strconv.Atoi(portStr)
			if err != nil || port <= 0 || port > 65535 {
				return "", errors.New("invalid port number on localhost")
			}
		}
		return orig, nil
	}

	if !strings.HasPrefix(orig, "https://") {
		return "", errors.New("origin must use https://")
	}

	hostPart := strings.TrimPrefix(orig, "https://")
	if hostPart == "" {
		return "", errors.New("missing host in origin")
	}

	if strings.Contains(hostPart, "/") {
		return "", errors.New("origin must not contain a path")
	}

	host := hostPart
	portStr := ""
	if idx := strings.LastIndex(hostPart, ":"); idx != -1 {
		host = hostPart[:idx]
		portStr = hostPart[idx+1:]
		if portStr == "" {
			return "", errors.New("invalid port specification")
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			return "", errors.New("invalid port number")
		}
	}

	if strings.Contains(host, "*") {
		if !strings.HasPrefix(host, "*.") {
			return "", errors.New("wildcard '*' is only allowed as the leading label, e.g. https://*.example.com")
		}
		if strings.Count(host, "*") > 1 {
			return "", errors.New("multiple wildcards are not allowed")
		}
		remainingDomain := host[2:]
		if remainingDomain == "" || strings.Contains(remainingDomain, "*") || strings.HasPrefix(remainingDomain, ".") || strings.HasSuffix(remainingDomain, ".") {
			return "", errors.New("invalid wildcard host pattern")
		}
		labels := strings.Split(remainingDomain, ".")
		for _, label := range labels {
			if !isValidDomainLabel(label) {
				return "", fmt.Errorf("invalid domain label '%s'", label)
			}
		}
	} else {
		labels := strings.Split(host, ".")
		for _, label := range labels {
			if !isValidDomainLabel(label) {
				return "", fmt.Errorf("invalid domain label '%s'", label)
			}
		}
	}

	if portStr != "" {
		return fmt.Sprintf("https://%s:%s", host, portStr), nil
	}
	return fmt.Sprintf("https://%s", host), nil
}

func validateLogoURL(raw string, isDev bool) error {
	if raw == "" {
		return nil
	}
	if len(raw) > 200000 {
		return errors.New("logo_url exceeds maximum size of 200KB")
	}
	lower := strings.ToLower(raw)
	for _, prefix := range []string{
		"data:image/png;base64,",
		"data:image/jpeg;base64,",
		"data:image/jpg;base64,",
		"data:image/webp;base64,",
		"data:image/gif;base64,",
	} {
		if strings.HasPrefix(lower, prefix) {
			if len(raw) == len(prefix) {
				return errors.New("logo_url image data cannot be empty")
			}
			return nil
		}
	}
	if len(raw) > 1000 {
		return errors.New("logo_url URL must be at most 1000 characters")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return errors.New("logo_url must be a valid https URL or uploaded image")
	}
	if parsed.Scheme == "https" || (isDev && parsed.Scheme == "http") {
		return nil
	}
	return errors.New("logo_url must use https or a supported image upload")
}

func buildTenantSettingsResponse(tenant Tenant) TenantSettingsResponse {
	step := tenant.OnboardingStep
	if step < 1 {
		step = 1
	}
	now := chatwootNowFunc().UTC()
	unsigned24h := countTenantUnsignedLast24h(tenant.ID, now)
	var prevExp *time.Time
	if tenant.ChatwootWebhookPrevExpiresAt != nil && now.Before(*tenant.ChatwootWebhookPrevExpiresAt) {
		tCopy := *tenant.ChatwootWebhookPrevExpiresAt
		prevExp = &tCopy
	}
	return TenantSettingsResponse{
		Name:                tenant.Name,
		Slug:                tenant.Slug,
		EmergencyNumber:     tenant.EmergencyNumber,
		EmergencyMessage:    tenant.EmergencyMessage,
		BookingLinkEnabled:  tenant.BookingLinkEnabled,
		AllowedEmbedOrigins: tenant.GetAllowedEmbedOrigins(),
		PrivacyURL:          tenant.PrivacyURL,
		OnboardingCompleted: tenant.OnboardingCompleted,
		OnboardingStep:      step,

		ChatwootEnabled:              tenant.ChatwootEnabled,
		ChatwootBaseURL:              tenant.ChatwootBaseURL,
		ChatwootAPITokenConfigured:   strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootAPIToken)) != "",
		ChatwootAPITokenMasked:       maskSecretLast4(tenant.ChatwootAPIToken),
		ChatwootAccountID:            tenant.ChatwootAccountID,
		ChatwootInboxID:              tenant.ChatwootInboxID,
		ChatwootWebhookConfigured:    strings.TrimSpace(decryptSecretOrPlaintext(tenant.ChatwootWebhookSecret)) != "",
		ChatwootWebhookSecretMasked:  maskSecretLast4(tenant.ChatwootWebhookSecret),
		ChatwootWebhookTokenMasked:   maskSecretLast4(tenant.ChatwootWebhookToken),
		ChatwootWebhookPrevExpiresAt: prevExp,
		ChatwootWebhookEnforcement:   resolveChatwootEnforcementMode(tenant),
		ChatwootWebhookNotSecured:    isTenantChatwootWebhookNotSecured(tenant, unsigned24h),
		ChatwootUnsignedLast24h:      unsigned24h,
		ChatwootLastUnsignedAt:       tenant.ChatwootLastUnsignedAt,

		GoogleCalendarEnabled:        tenant.GoogleCalendarEnabled,
		GoogleCalendarID:             tenant.GoogleCalendarID,
		GoogleConnectedEmail:         tenant.GoogleConnectedEmail,
		GoogleCalendarTokenMasked:    maskSecretLast4(tenant.GoogleCalendarToken),
		GoogleClientID:               tenant.GoogleClientID,
		GoogleClientSecretMasked:     maskSecretLast4(tenant.GoogleClientSecret),
		GoogleClientSecretConfigured: strings.TrimSpace(decryptSecretOrPlaintext(tenant.GoogleClientSecret)) != "",
		GcalEventDetail:              resolveTenantGcalEventDetail(tenant),

		ClerkEnabled:             tenant.ClerkEnabled,
		ClerkPublishableKey:      tenant.ClerkPublishableKey,
		ClerkSecretKeyMasked:     maskSecretLast4(tenant.ClerkSecretKey),
		ClerkSecretKeyConfigured: strings.TrimSpace(decryptSecretOrPlaintext(tenant.ClerkSecretKey)) != "",

		ProviderType:          tenant.ProviderType,
		Description:           tenant.Description,
		LogoURL:               tenant.LogoURL,
		Address:               tenant.Address,
		Phone:                 tenant.Phone,
		WhatsAppNumber:        tenant.WhatsAppNumber,
		BusinessHours:         tenant.BusinessHours,
		CancellationPolicy:    tenant.CancellationPolicy,
		ReschedulingPolicy:    tenant.ReschedulingPolicy,
		Timezone:              tenant.Timezone,
		AIReceptionistEnabled: tenant.AIReceptionistEnabled,
		MarketplaceEnabled:    tenant.MarketplaceEnabled,
		HandoffKeywords:       tenant.HandoffKeywords,
		WhatsAppConsentMode:     resolveTenantWhatsAppConsentMode(tenant),
		ConsentPolicyVersion:    resolveTenantConsentPolicyVersion(tenant),
		BookingConfirmationMode:       resolveTenantBookingConfirmationMode(tenant),
		PendingExpiryHours:            resolveTenantPendingExpiryHours(tenant),
		RebookCreditWaiverDays:        tenant.RebookCreditWaiverDays,
		WhatsAppWABAID:                tenant.WhatsAppWABAID,
		WhatsAppPhoneNumberID:         tenant.WhatsAppPhoneNumberID,
		WhatsAppAccessTokenMasked:     maskSecretLast4(tenant.WhatsAppAccessToken),
		WhatsAppAccessTokenConfigured: strings.TrimSpace(decryptSecretOrPlaintext(tenant.WhatsAppAccessToken)) != "",
		BaselineNoShowPercent:         tenant.BaselineNoShowPercent,
	}
}

func getTenantSettingsHandler(c *fiber.Ctx) error {
	tenantSlug := c.Params("tenant")
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	return c.JSON(buildTenantSettingsResponse(tenant))
}

func updateTenantSettingsHandler(c *fiber.Ctx) error {
	tenantSlug := c.Params("tenant")
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	// Reject unknown JSON fields with 400 VALIDATION_ERROR
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()

	var req TenantSettingsRequest
	if err := dec.Decode(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("invalid settings request: %v", err))
	}

	if req.Name != nil {
		cleanName := stripControlChars(strings.TrimSpace(*req.Name))
		if len(cleanName) < 2 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "clinic name must be at least 2 characters")
		}
		tenant.Name = cleanName
	}

	if req.OnboardingStep != nil {
		if *req.OnboardingStep < 1 || *req.OnboardingStep > 6 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "onboarding_step must be between 1 and 6")
		}
		tenant.OnboardingStep = *req.OnboardingStep
	}

	if req.OnboardingCompleted != nil {
		tenant.OnboardingCompleted = *req.OnboardingCompleted
		if *req.OnboardingCompleted && tenant.OnboardingStep < 4 {
			tenant.OnboardingStep = 6
		}
	}

	if req.EmergencyNumber != nil {
		cleanNum := strings.TrimSpace(*req.EmergencyNumber)
		if len(cleanNum) > 20 || !emergencyNumberRegex.MatchString(cleanNum) {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "emergency_number may only contain digits, '+', and spaces, max 20 characters")
		}
		tenant.EmergencyNumber = cleanNum
	}

	if req.EmergencyMessage != nil {
		cleanMsg := stripControlChars(*req.EmergencyMessage)
		if len(cleanMsg) > 500 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "emergency_message must be at most 500 characters")
		}
		tenant.EmergencyMessage = cleanMsg
	}

	if req.BookingLinkEnabled != nil {
		tenant.BookingLinkEnabled = *req.BookingLinkEnabled
	}

	if req.PrivacyURL != nil {
		pURL := strings.TrimSpace(*req.PrivacyURL)
		if pURL != "" {
			if len(pURL) > 300 {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "privacy_url must be at most 300 characters")
			}
			parsed, err := url.Parse(pURL)
			if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "privacy_url must be a valid https URL")
			}
		}
		tenant.PrivacyURL = pURL
	}

	if req.AllowedEmbedOrigins != nil {
		isDev := isDevelopmentEnv()
		seen := make(map[string]bool)
		deduped := make([]string, 0, len(*req.AllowedEmbedOrigins))

		for _, raw := range *req.AllowedEmbedOrigins {
			norm, err := validateOrigin(raw, isDev)
			if err != nil {
				return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, fmt.Sprintf("invalid allowed_embed_origin: %v", err))
			}
			if !seen[norm] {
				seen[norm] = true
				deduped = append(deduped, norm)
			}
		}

		if len(deduped) > 10 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "allowed_embed_origins exceeds maximum limit of 10")
		}

		tenant.SetAllowedEmbedOrigins(deduped)
	}

	// Chatwoot & WhatsApp settings
	if req.ChatwootEnabled != nil {
		tenant.ChatwootEnabled = *req.ChatwootEnabled
	}
	if req.ChatwootBaseURL != nil {
		tenant.ChatwootBaseURL = strings.TrimSpace(*req.ChatwootBaseURL)
	}
	if req.ChatwootAPIToken != nil {
		trimmedTok := strings.TrimSpace(*req.ChatwootAPIToken)
		if trimmedTok != "" && !strings.HasPrefix(trimmedTok, "••••") {
			enc, encErr := encryptSecretStrict(trimmedTok)
			if encErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encrypt integration credential")
			}
			tenant.ChatwootAPIToken = enc
			RecordSystemCRMActivity(tenant.ID, "system_whatsapp_connected", "WhatsApp/Chatwoot API credentials configured", nil)
		}
	}
	if req.ChatwootAccountID != nil {
		tenant.ChatwootAccountID = *req.ChatwootAccountID
	}
	if req.ChatwootInboxID != nil {
		tenant.ChatwootInboxID = *req.ChatwootInboxID
	}

	var revealedSec, revealedTok string
	whatsappSetupRequested := tenant.ChatwootEnabled ||
		strings.TrimSpace(tenant.ChatwootAPIToken) != "" ||
		tenant.ChatwootAccountID > 0 ||
		tenant.ChatwootInboxID > 0
	if whatsappSetupRequested && (strings.TrimSpace(tenant.ChatwootWebhookSecret) == "" || strings.TrimSpace(tenant.ChatwootWebhookToken) == "") {
		sec, tok, _, sErr := ensureTenantChatwootSecrets(&tenant, false)
		if sErr != nil {
			return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to generate webhook secret")
		}
		revealedSec = sec
		revealedTok = tok
	}

	// Google Calendar settings
	if req.GoogleCalendarEnabled != nil {
		tenant.GoogleCalendarEnabled = *req.GoogleCalendarEnabled
		if *req.GoogleCalendarEnabled && strings.TrimSpace(decryptSecretOrPlaintext(tenant.GoogleCalendarToken)) != "" {
			tenant.GoogleEverConnected = true
		}
	}
	if req.GoogleCalendarID != nil {
		tenant.GoogleCalendarID = strings.TrimSpace(*req.GoogleCalendarID)
	}
	if req.GoogleCalendarToken != nil {
		trimmedTok := strings.TrimSpace(*req.GoogleCalendarToken)
		if trimmedTok != "" && !strings.HasPrefix(trimmedTok, "••••") {
			enc, encErr := encryptSecretStrict(trimmedTok)
			if encErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encrypt integration credential")
			}
			tenant.GoogleCalendarToken = enc
			tenant.GoogleEverConnected = true
			tenant.GoogleLastTokenErrorAt = nil
		}
	}
	if req.GoogleClientID != nil {
		tenant.GoogleClientID = strings.TrimSpace(*req.GoogleClientID)
	}
	if req.GoogleClientSecret != nil {
		trimmedSec := strings.TrimSpace(*req.GoogleClientSecret)
		if trimmedSec != "" && !strings.HasPrefix(trimmedSec, "••••") {
			enc, encErr := encryptSecretStrict(trimmedSec)
			if encErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encrypt integration credential")
			}
			tenant.GoogleClientSecret = enc
		}
	}

	// Clerk SSO settings
	if req.ClerkEnabled != nil {
		tenant.ClerkEnabled = *req.ClerkEnabled
	}
	if req.ClerkPublishableKey != nil {
		tenant.ClerkPublishableKey = strings.TrimSpace(*req.ClerkPublishableKey)
	}
	if req.ClerkSecretKey != nil {
		trimmedKey := strings.TrimSpace(*req.ClerkSecretKey)
		if trimmedKey != "" && !strings.HasPrefix(trimmedKey, "••••") {
			enc, encErr := encryptSecretStrict(trimmedKey)
			if encErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encrypt integration credential")
			}
			tenant.ClerkSecretKey = enc
		}
	}

	// Provider Profile & Omnichannel AI settings
	if req.ProviderType != nil {
		tenant.ProviderType = strings.TrimSpace(*req.ProviderType)
	}
	if req.Description != nil {
		tenant.Description = stripControlChars(*req.Description)
	}
	if req.LogoURL != nil {
		logoVal := strings.TrimSpace(*req.LogoURL)
		if err := validateLogoURL(logoVal, isDevelopmentEnv()); err != nil {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, err.Error())
		}
		tenant.LogoURL = logoVal
	}
	if req.Address != nil {
		tenant.Address = strings.TrimSpace(*req.Address)
	}
	if req.Phone != nil {
		tenant.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.WhatsAppNumber != nil {
		tenant.WhatsAppNumber = strings.TrimSpace(*req.WhatsAppNumber)
	}
	if req.BusinessHours != nil {
		tenant.BusinessHours = strings.TrimSpace(*req.BusinessHours)
	}
	if req.CancellationPolicy != nil {
		tenant.CancellationPolicy = stripControlChars(*req.CancellationPolicy)
	}
	if req.ReschedulingPolicy != nil {
		tenant.ReschedulingPolicy = stripControlChars(*req.ReschedulingPolicy)
	}
	if req.Timezone != nil {
		tenant.Timezone = strings.TrimSpace(*req.Timezone)
	}
	if req.AIReceptionistEnabled != nil {
		tenant.AIReceptionistEnabled = *req.AIReceptionistEnabled
	}
	if req.MarketplaceEnabled != nil {
		tenant.MarketplaceEnabled = *req.MarketplaceEnabled
	}
	if req.HandoffKeywords != nil {
		tenant.HandoffKeywords = strings.TrimSpace(*req.HandoffKeywords)
	}
	if req.BaselineNoShowPercent != nil {
		if *req.BaselineNoShowPercent < 0 || *req.BaselineNoShowPercent > 100 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "baseline_no_show_percent must be between 0 and 100")
		}
		v := *req.BaselineNoShowPercent
		tenant.BaselineNoShowPercent = &v
	}
	if req.ClinicType != nil {
		tenant.ClinicType = sanitizeClinicType(*req.ClinicType)
	}
	if req.County != nil {
		tenant.County = stripCRMControlChars(*req.County, false)
	}
	if req.BranchCount != nil && *req.BranchCount > 0 && *req.BranchCount <= 500 {
		tenant.BranchCount = *req.BranchCount
	}
	if req.ExpectedMonthlyBookingsBand != nil {
		tenant.ExpectedMonthlyBookingsBand = stripCRMControlChars(*req.ExpectedMonthlyBookingsBand, false)
	}
	if req.WhatsAppConsentMode != nil {
		mode := strings.ToLower(strings.TrimSpace(*req.WhatsAppConsentMode))
		if mode != "" && mode != "notice" && mode != "explicit" {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "whatsapp_consent_mode must be 'notice' or 'explicit'")
		}
		if mode != "" {
			tenant.WhatsAppConsentMode = mode
		}
	}
	if req.ConsentPolicyVersion != nil {
		if pv := strings.TrimSpace(*req.ConsentPolicyVersion); pv != "" {
			tenant.ConsentPolicyVersion = pv
		}
	}
	if req.BookingConfirmationMode != nil {
		mode := strings.ToLower(strings.TrimSpace(*req.BookingConfirmationMode))
		if mode != "" && mode != BookingConfirmationAuto && mode != BookingConfirmationManual {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "booking_confirmation_mode must be 'auto' or 'manual'")
		}
		if mode != "" {
			tenant.BookingConfirmationMode = mode
		}
	}
	if req.PendingExpiryHours != nil {
		if *req.PendingExpiryHours < 0 || *req.PendingExpiryHours > 720 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "pending_expiry_hours must be between 0 and 720")
		}
		hrs := *req.PendingExpiryHours
		tenant.PendingExpiryHours = &hrs
	}
	if req.RebookCreditWaiverDays != nil {
		if *req.RebookCreditWaiverDays < 0 || *req.RebookCreditWaiverDays > 365 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "rebook_credit_waiver_days must be between 0 and 365")
		}
		tenant.RebookCreditWaiverDays = *req.RebookCreditWaiverDays
	}
	if req.WhatsAppWABAID != nil {
		tenant.WhatsAppWABAID = strings.TrimSpace(*req.WhatsAppWABAID)
	}
	if req.WhatsAppPhoneNumberID != nil {
		tenant.WhatsAppPhoneNumberID = strings.TrimSpace(*req.WhatsAppPhoneNumberID)
	}
	if req.WhatsAppAccessToken != nil {
		trimmedTok := strings.TrimSpace(*req.WhatsAppAccessToken)
		if trimmedTok != "" && !strings.HasPrefix(trimmedTok, "••••") {
			enc, encErr := encryptSecretStrict(trimmedTok)
			if encErr != nil {
				return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to encrypt integration credential")
			}
			tenant.WhatsAppAccessToken = enc
		}
	}

	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)

	if req.GcalEventDetail != nil {
		mode := strings.ToLower(strings.TrimSpace(*req.GcalEventDetail))
		if mode != "" && mode != GcalEventDetailMinimal && mode != GcalEventDetailInitials && mode != GcalEventDetailFull {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "gcal_event_detail must be 'minimal', 'initials', or 'full'")
		}
		if mode != "" {
			prevMode := resolveTenantGcalEventDetail(tenant)
			if mode == GcalEventDetailFull && prevMode != GcalEventDetailFull {
				if req.GcalFullDetailAcknowledged == nil || !*req.GcalFullDetailAcknowledged {
					return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "Switching Google Calendar detail level to 'full' requires explicit privacy acknowledgement")
				}
				recordAuditLog(userID, role, tenant.ID, "gcal_event_detail_full", "settings", tenant.ID, c.IP())
			}
			tenant.GcalEventDetail = mode
		}
	}

	if err := db.Save(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update settings")
	}
	if tenant.BookingLinkEnabled {
		_, _ = MaybeActivateTenantTrialTx(db, tenant.ID, billingNow(), false)
	}

	recordAuditLog(userID, role, tenant.ID, "update", "settings", tenant.ID, c.IP())

	resp := buildTenantSettingsResponse(tenant)
	resp.RevealedChatwootWebhookSecret = revealedSec
	resp.RevealedChatwootWebhookToken = revealedTok
	return c.JSON(resp)
}

func regenerateChatwootWebhookSecretHandler(c *fiber.Ctx) error {
	tenantSlug := c.Params("tenant")
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	sec, tok, _, err := ensureTenantChatwootSecrets(&tenant, true)
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to rotate webhook secret")
	}
	if err := db.Save(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save rotated webhook secret")
	}

	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	recordAuditLog(userID, role, tenant.ID, "rotate_webhook_secret", "chatwoot_webhook", tenant.ID, c.IP())

	resp := buildTenantSettingsResponse(tenant)
	resp.RevealedChatwootWebhookSecret = sec
	resp.RevealedChatwootWebhookToken = tok
	return c.JSON(resp)
}

// Branch management handlers for multi-location providers
func listBranchesHandler(c *fiber.Ctx) error {
	tenantSlug := strings.TrimSpace(c.Params("tenant"))
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}
	query := db.Where("tenant_id = ?", tenant.ID)
	if !strings.Contains(c.Path(), "/admin/") {
		query = query.Where("active = ?", true)
	}
	var branches []Branch
	if err := query.Order("name ASC").Find(&branches).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list branches")
	}
	return c.JSON(branches)
}

func createBranchHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	var req struct {
		Name    string `json:"name"`
		Address string `json:"address"`
		Phone   string `json:"phone"`
	}
	if err := c.BodyParser(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "branch name is required")
	}
	branch := Branch{
		TenantID: tenantID,
		Name:     strings.TrimSpace(req.Name),
		Address:  strings.TrimSpace(req.Address),
		Phone:    strings.TrimSpace(req.Phone),
		Active:   true,
	}
	if err := db.Create(&branch).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create branch")
	}
	return c.Status(fiber.StatusCreated).JSON(branch)
}

func patchBranchHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	branchID, err := c.ParamsInt("id")
	if err != nil || branchID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid branch id")
	}
	var branch Branch
	if err := db.Where("id = ? AND tenant_id = ?", branchID, tenantID).First(&branch).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "branch not found")
	}
	var req struct {
		Name    *string `json:"name"`
		Address *string `json:"address"`
		Phone   *string `json:"phone"`
		Active  *bool   `json:"active"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		branch.Name = strings.TrimSpace(*req.Name)
	}
	if req.Address != nil {
		branch.Address = strings.TrimSpace(*req.Address)
	}
	if req.Phone != nil {
		branch.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.Active != nil {
		branch.Active = *req.Active
	}
	if err := db.Save(&branch).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update branch")
	}
	return c.JSON(branch)
}

func deleteBranchHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	branchID, err := c.ParamsInt("id")
	if err != nil || branchID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid branch id")
	}
	if err := db.Where("id = ? AND tenant_id = ?", branchID, tenantID).Delete(&Branch{}).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to delete branch")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func getTenantPublicConfigHandler(c *fiber.Ctx) error {
	tenantSlug := strings.TrimSpace(c.Params("tenant"))
	if tenantSlug == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing tenant")
	}

	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	emergNum := tenant.EmergencyNumber
	if strings.TrimSpace(emergNum) == "" {
		emergNum = "999"
	}

	bookingEnabled := tenant.BookingLinkEnabled
	if bookingEnabled {
		if allowed, _, _ := CanTenantBookOnline(tenant.ID, time.Now().UTC()); !allowed {
			bookingEnabled = false
		}
	}

	return c.JSON(TenantPublicConfigResponse{
		Name:                 tenant.Name,
		Slug:                 tenant.Slug,
		BookingEnabled:       bookingEnabled,
		EmergencyNumber:      emergNum,
		PrivacyURL:           tenant.PrivacyURL,
		ConsentPolicyVersion: resolveTenantConsentPolicyVersion(tenant),
		LogoURL:              tenant.LogoURL,
		AllowedEmbedOrigins: tenant.GetAllowedEmbedOrigins(),
		ChatwootEnabled:     tenant.ChatwootEnabled,
		ChatwootBaseURL:     tenant.ChatwootBaseURL,
		ChatwootInboxID:     tenant.ChatwootInboxID,
		ClerkEnabled:        tenant.ClerkEnabled,
		ClerkPublishableKey: tenant.ClerkPublishableKey,
	})
}

func buildOnboardingStatusPayload(tenant Tenant) fiber.Map {
	var doctorCount int64
	db.Model(&Doctor{}).Where("tenant_id = ? AND active = ?", tenant.ID, true).Count(&doctorCount)

	var reasonCount int64
	db.Model(&ReasonOption{}).Where("tenant_id = ? AND active = ?", tenant.ID, true).Count(&reasonCount)

	profileReady := strings.TrimSpace(tenant.Name) != "" &&
		(strings.TrimSpace(tenant.Phone) != "" ||
			strings.TrimSpace(tenant.Address) != "" ||
			strings.TrimSpace(tenant.BusinessHours) != "")
	emergencyReady := strings.TrimSpace(tenant.EmergencyNumber) != "" ||
		strings.TrimSpace(tenant.EmergencyMessage) != ""
	whatsappReady := tenant.ChatwootEnabled && strings.TrimSpace(tenant.ChatwootAPIToken) != "" && tenant.ChatwootInboxID > 0

	now := time.Now().UTC()
	lotRem, _, _, sub, _ := ComputeTenantBalanceTx(db, tenant.ID, now)
	trialEnded := isFreeTrialExpired(sub, lotRem, now)
	trialDaysRemaining := 0
	if !trialEnded && sub.TrialEndsAt != nil && sub.TrialEndsAt.After(now) {
		trialDaysRemaining = int(sub.TrialEndsAt.Sub(now).Hours()/24) + 1
	}
	subReady := sub.Status == SubStatusActive || (sub.Status == SubStatusTrialing && !trialEnded)

	step := tenant.OnboardingStep
	if step < 1 {
		step = 1
	}

	return fiber.Map{
		"tenant_slug":          tenant.Slug,
		"tenant_name":          tenant.Name,
		"onboarding_completed": tenant.OnboardingCompleted,
		"onboarding_step":      step,
		"doctor_count":         doctorCount,
		"reason_count":         reasonCount,
		"whatsapp_connected":   whatsappReady,
		"subscription_plan":    sub.Plan,
		"subscription_status":  sub.Status,
		"trial_ends_at":            sub.TrialEndsAt,
		"trial_days_remaining":     trialDaysRemaining,
		"baseline_no_show_percent": tenant.BaselineNoShowPercent,
		"checklist": fiber.Map{
			"clinic_profile":       profileReady,
			"has_doctor":           doctorCount > 0,
			"has_reasons":          reasonCount > 0,
			"emergency_configured": emergencyReady,
			"whatsapp_connected":   whatsappReady,
			"subscription_active":  subReady,
		},
		"settings": buildTenantSettingsResponse(tenant),
	}
}

func getClinicOnboardingHandler(c *fiber.Ctx) error {
	tenantSlug := strings.TrimSpace(c.Params("tenant"))
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	c.Set("Cache-Control", "no-store, no-cache, must-revalidate")
	return c.JSON(buildOnboardingStatusPayload(tenant))
}

func updateClinicOnboardingHandler(c *fiber.Ctx) error {
	tenantSlug := strings.TrimSpace(c.Params("tenant"))
	var tenant Tenant
	if err := db.Where("slug = ?", tenantSlug).First(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "tenant not found")
	}

	var req struct {
		OnboardingCompleted         *bool   `json:"onboarding_completed"`
		OnboardingStep              *int    `json:"onboarding_step"`
		ClinicType                  *string `json:"clinic_type"`
		County                      *string `json:"county"`
		BranchCount                 *int    `json:"branch_count"`
		ExpectedMonthlyBookingsBand *string `json:"expected_monthly_bookings_band"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}

	stepMap := make(map[string]string)
	if strings.TrimSpace(tenant.OnboardingStepTimestampsJSON) != "" {
		_ = json.Unmarshal([]byte(tenant.OnboardingStepTimestampsJSON), &stepMap)
	}
	nowTS := time.Now().UTC().Format(time.RFC3339)

	if req.OnboardingStep != nil {
		if *req.OnboardingStep < 1 || *req.OnboardingStep > 6 {
			return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "onboarding_step must be between 1 and 6")
		}
		tenant.OnboardingStep = *req.OnboardingStep
		if *req.OnboardingStep > tenant.HighestOnboardingStep {
			tenant.HighestOnboardingStep = *req.OnboardingStep
		}
		key := strconv.Itoa(*req.OnboardingStep)
		if _, exists := stepMap[key]; !exists {
			stepMap[key] = nowTS
		}
	}
	if req.OnboardingCompleted != nil {
		tenant.OnboardingCompleted = *req.OnboardingCompleted
		if *req.OnboardingCompleted && tenant.OnboardingStep < 4 {
			tenant.OnboardingStep = 6
		}
		if *req.OnboardingCompleted && tenant.HighestOnboardingStep < 6 {
			tenant.HighestOnboardingStep = 6
		}
		if *req.OnboardingCompleted {
			if _, exists := stepMap["6"]; !exists {
				stepMap["6"] = nowTS
			}
		}
	}
	if req.ClinicType != nil {
		tenant.ClinicType = sanitizeClinicType(*req.ClinicType)
	}
	if req.County != nil {
		tenant.County = stripCRMControlChars(*req.County, false)
	}
	if req.BranchCount != nil && *req.BranchCount > 0 && *req.BranchCount <= 500 {
		tenant.BranchCount = *req.BranchCount
	}
	if req.ExpectedMonthlyBookingsBand != nil {
		tenant.ExpectedMonthlyBookingsBand = stripCRMControlChars(*req.ExpectedMonthlyBookingsBand, false)
	}
	if b, mErr := json.Marshal(stepMap); mErr == nil {
		tenant.OnboardingStepTimestampsJSON = string(b)
	}

	if err := db.Save(&tenant).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update onboarding state")
	}
	if tenant.BookingLinkEnabled {
		_, _ = MaybeActivateTenantTrialTx(db, tenant.ID, billingNow(), false)
	}

	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	recordAuditLog(userID, role, tenant.ID, "update", "onboarding", tenant.ID, c.IP())
	RecordSystemCRMActivity(tenant.ID, "system_onboarding_step", fmt.Sprintf("Onboarding progressed to step %d (completed=%v)", tenant.OnboardingStep, tenant.OnboardingCompleted), &userID)
	EvaluateCRMStageAndTasksForTenant(db, tenant.ID, billingNow())

	c.Set("Cache-Control", "no-store, no-cache, must-revalidate")
	return c.JSON(buildOnboardingStatusPayload(tenant))
}
