package main

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

func listPatientFlowHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var all []PatientFlow
	if err := db.Where("tenant_id = ?", tenantID).
		Order("CASE priority WHEN 'emergency' THEN 1 WHEN 'urgent' THEN 2 ELSE 3 END, entered_stage_at ASC").
		Limit(200).
		Find(&all).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load patient flow queue")
	}

	counts := map[string]int{
		FlowStageTriage:     0,
		FlowStageDoctor:     0,
		FlowStageLab:        0,
		FlowStagePharmacy:   0,
		FlowStageDischarged: 0,
	}
	stageFilter := strings.ToLower(strings.TrimSpace(c.Query("stage")))
	includeDischarged := strings.TrimSpace(c.Query("include_discharged")) == "1"

	restricted, _, matchNames := resolveUserAppointmentScope(c, tenantID)
	nameSet := make(map[string]bool, len(matchNames))
	for _, nm := range matchNames {
		nameSet[nm] = true
	}

	items := make([]PatientFlow, 0, len(all))
	for _, row := range all {
		if restricted && len(nameSet) > 0 && !nameSet[strings.ToLower(strings.TrimSpace(row.Doctor))] {
			continue
		}
		counts[row.Stage]++
		if stageFilter != "" && row.Stage != stageFilter {
			continue
		}
		if stageFilter == "" && !includeDischarged && row.Stage == FlowStageDischarged {
			// Keep recent 10 discharged items in column, filter older unless explicitly requested
			if counts[FlowStageDischarged] > 10 {
				continue
			}
		}
		items = append(items, row)
	}

	return c.JSON(fiber.Map{
		"items":  items,
		"counts": counts,
	})
}

func createPatientFlowHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req struct {
		PatientID      *uint  `json:"patient_id"`
		AppointmentID  *uint  `json:"appointment_id"`
		PatientName    string `json:"patient_name"`
		PatientPhone   string `json:"patient_phone"`
		Doctor         string `json:"doctor"`
		Stage          string `json:"stage"`
		Priority       string `json:"priority"`
		TriageVitals   string `json:"triage_vitals"`
		ChiefComplaint string `json:"chief_complaint"`
		LabOrders      string `json:"lab_orders"`
		PharmacyNotes  string `json:"pharmacy_notes"`
		Notes          string `json:"notes"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid patient flow payload")
	}

	name := strings.TrimSpace(req.PatientName)
	if name == "" && req.AppointmentID != nil {
		var ap Appointment
		if err := db.Where("id = ? AND tenant_id = ?", *req.AppointmentID, tenantID).First(&ap).Error; err == nil {
			name = ap.PatientName
			if strings.TrimSpace(req.PatientPhone) == "" {
				req.PatientPhone = ap.PatientPhone
			}
			if strings.TrimSpace(req.Doctor) == "" {
				req.Doctor = ap.Doctor
			}
			if strings.TrimSpace(req.ChiefComplaint) == "" {
				req.ChiefComplaint = ap.Reason
			}
		}
	}
	if name == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "patient_name is required")
	}

	stage := strings.ToLower(strings.TrimSpace(req.Stage))
	if stage == "" {
		stage = FlowStageTriage
	}
	if !isValidFlowStage(stage) {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid flow stage")
	}

	priority := strings.ToLower(strings.TrimSpace(req.Priority))
	if priority != "urgent" && priority != "emergency" {
		priority = "routine"
	}

	now := time.Now()
	flow := PatientFlow{
		TenantID:       tenantID,
		PatientID:      req.PatientID,
		AppointmentID:  req.AppointmentID,
		PatientName:    name,
		PatientPhone:   strings.TrimSpace(req.PatientPhone),
		Doctor:         strings.TrimSpace(req.Doctor),
		Stage:          stage,
		Priority:       priority,
		TriageVitals:   strings.TrimSpace(req.TriageVitals),
		ChiefComplaint: strings.TrimSpace(req.ChiefComplaint),
		LabOrders:      strings.TrimSpace(req.LabOrders),
		PharmacyNotes:  strings.TrimSpace(req.PharmacyNotes),
		Notes:          strings.TrimSpace(req.Notes),
		EnteredStageAt: now,
	}
	if err := db.Create(&flow).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create patient flow entry")
	}

	actor, _ := c.Locals("email").(string)
	_ = db.Create(&PatientFlowEvent{
		TenantID:  tenantID,
		FlowID:    flow.ID,
		FromStage: "",
		ToStage:   stage,
		MovedBy:   choose(actor, "reception"),
		Note:      choose(flow.ChiefComplaint, "Checked in to "+stage),
		MovedAt:   now,
	}).Error

	if req.AppointmentID != nil {
		_ = db.Model(&Appointment{}).
			Where("id = ? AND tenant_id = ? AND status IN ?", *req.AppointmentID, tenantID, []string{StatusPending, StatusConfirmed}).
			Update("status", StatusCheckedIn).Error
	}

	return c.Status(fiber.StatusCreated).JSON(flow)
}

func movePatientFlowHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	flowID, err := c.ParamsInt("id")
	if err != nil || flowID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid flow id")
	}

	var flow PatientFlow
	if err := db.Where("id = ? AND tenant_id = ?", flowID, tenantID).First(&flow).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "patient flow card not found")
	}
	if restricted, _, matchNames := resolveUserAppointmentScope(c, tenantID); restricted {
		allowed := false
		for _, nm := range matchNames {
			if strings.EqualFold(strings.TrimSpace(flow.Doctor), nm) {
				allowed = true
				break
			}
		}
		if !allowed {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient flow item is not assigned to your linked doctor")
		}
	}

	var req struct {
		ToStage       string  `json:"to_stage"`
		Doctor        *string `json:"doctor"`
		Priority      *string `json:"priority"`
		TriageVitals  *string `json:"triage_vitals"`
		LabOrders     *string `json:"lab_orders"`
		PharmacyNotes *string `json:"pharmacy_notes"`
		Notes         *string `json:"notes"`
		HandoffNote   string  `json:"handoff_note"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid payload")
	}

	prevStage := flow.Stage
	nextStage := strings.ToLower(strings.TrimSpace(req.ToStage))
	if nextStage == "" {
		nextStage = prevStage
	}
	if !isValidFlowStage(nextStage) {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid target stage")
	}

	if req.Doctor != nil {
		flow.Doctor = strings.TrimSpace(*req.Doctor)
	}
	if req.Priority != nil {
		p := strings.ToLower(strings.TrimSpace(*req.Priority))
		if p == "routine" || p == "urgent" || p == "emergency" {
			flow.Priority = p
		}
	}
	if req.TriageVitals != nil {
		flow.TriageVitals = strings.TrimSpace(*req.TriageVitals)
	}
	if req.LabOrders != nil {
		flow.LabOrders = strings.TrimSpace(*req.LabOrders)
	}
	if req.PharmacyNotes != nil {
		flow.PharmacyNotes = strings.TrimSpace(*req.PharmacyNotes)
	}
	if req.Notes != nil {
		flow.Notes = strings.TrimSpace(*req.Notes)
	}

	now := time.Now()
	if nextStage != prevStage {
		flow.Stage = nextStage
		flow.EnteredStageAt = now
	}

	if err := db.Save(&flow).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to move patient stage")
	}

	if nextStage != prevStage || strings.TrimSpace(req.HandoffNote) != "" {
		actor, _ := c.Locals("email").(string)
		_ = db.Create(&PatientFlowEvent{
			TenantID:  tenantID,
			FlowID:    flow.ID,
			FromStage: prevStage,
			ToStage:   nextStage,
			MovedBy:   choose(actor, "staff"),
			Note:      strings.TrimSpace(req.HandoffNote),
			MovedAt:   now,
		}).Error
	}

	if flow.AppointmentID != nil {
		switch nextStage {
		case FlowStageDoctor:
			_ = db.Model(&Appointment{}).Where("id = ? AND tenant_id = ?", *flow.AppointmentID, tenantID).Update("status", StatusInProgress).Error
		case FlowStageDischarged:
			_ = db.Model(&Appointment{}).Where("id = ? AND tenant_id = ?", *flow.AppointmentID, tenantID).Update("status", StatusCompleted).Error
		}
	}

	return c.JSON(flow)
}

func listPatientFlowEventsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	flowID, err := c.ParamsInt("id")
	if err != nil || flowID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid flow id")
	}
	var flow PatientFlow
	if err := db.Where("id = ? AND tenant_id = ?", flowID, tenantID).First(&flow).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "patient flow card not found")
	}
	if restricted, _, matchNames := resolveUserAppointmentScope(c, tenantID); restricted {
		allowed := false
		for _, nm := range matchNames {
			if strings.EqualFold(strings.TrimSpace(flow.Doctor), nm) {
				allowed = true
				break
			}
		}
		if !allowed {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient flow item is not assigned to your linked doctor")
		}
	}
	var events []PatientFlowEvent
	if err := db.Where("flow_id = ? AND tenant_id = ?", flowID, tenantID).Order("moved_at ASC, id ASC").Find(&events).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load flow events")
	}
	return c.JSON(events)
}
