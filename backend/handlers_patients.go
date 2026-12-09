package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// PatientDirectoryItem combines stored Patient fields with appointment aggregates for the UI directory.
type PatientDirectoryItem struct {
	ID                uint      `json:"id"`
	TenantID          uint      `json:"tenant_id"`
	Name              string    `json:"name"`
	Phone             string    `json:"phone"`
	Email             string    `json:"email,omitempty"`
	Gender            string    `json:"gender,omitempty"`
	DOB               string    `json:"dob,omitempty"`
	BloodType         string    `json:"blood_type,omitempty"`
	Insurance         string    `json:"insurance,omitempty"`
	ChatwootContactID *int      `json:"chatwoot_contact_id,omitempty"`
	AppointmentCount  int       `json:"appointment_count"`
	LastVisit         string    `json:"last_visit,omitempty"`
	UpcomingVisit     string    `json:"upcoming_visit,omitempty"`
	LastDoctor        string    `json:"last_doctor,omitempty"`
	Source            string    `json:"source"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func listPatientsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var stored []Patient
	if err := db.Where("tenant_id = ?", tenantID).Order("updated_at DESC").Find(&stored).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load patients")
	}

	var appts []Appointment
	if err := db.Where("tenant_id = ?", tenantID).Order("date DESC, time DESC").Find(&appts).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load patient appointments")
	}

	restricted, docID, matchNames := resolveUserAppointmentScope(c, tenantID)
	nameSet := make(map[string]bool, len(matchNames))
	for _, nm := range matchNames {
		nameSet[strings.ToLower(strings.TrimSpace(nm))] = true
	}

	patientVisible := func(p Patient) bool {
		if !restricted {
			return true
		}
		return isPatientVisibleToDoctorScope(tenantID, doctorScopeFilter{doctorID: docID, matchNames: matchNames}, p)
	}

	today := time.Now().Format("2006-01-02")
	byKey := make(map[string]*PatientDirectoryItem, len(stored))
	ordered := make([]*PatientDirectoryItem, 0, len(stored)+8)

	for _, p := range stored {
		if !patientVisible(p) {
			continue
		}
		item := &PatientDirectoryItem{
			ID:                p.ID,
			TenantID:          p.TenantID,
			Name:              p.Name,
			Phone:             p.Phone,
			Email:             p.Email,
			Gender:            p.Gender,
			DOB:               p.DOB,
			BloodType:         p.BloodType,
			Insurance:         p.Insurance,
			ChatwootContactID: p.ChatwootContactID,
			Source:            "directory",
			CreatedAt:         p.CreatedAt,
			UpdatedAt:         p.UpdatedAt,
		}
		key := patientMergeKey(p.Phone, p.Name)
		byKey[key] = item
		ordered = append(ordered, item)
	}

	syntheticID := uint(900000)
	for _, a := range appts {
		if restricted && !appointmentMatchesDoctorScope(a, docID, nameSet) {
			continue
		}
		key := patientMergeKey(a.PatientPhone, a.PatientName)
		item, exists := byKey[key]
		if !exists {
			syntheticID++
			item = &PatientDirectoryItem{
				ID:        syntheticID,
				TenantID:  tenantID,
				Name:      choose(strings.TrimSpace(a.PatientName), "Walk-in Patient"),
				Phone:     strings.TrimSpace(a.PatientPhone),
				Email:     strings.TrimSpace(a.PatientEmail),
				Source:    "appointments",
				CreatedAt: a.CreatedAt,
				UpdatedAt: a.UpdatedAt,
			}
			byKey[key] = item
			ordered = append(ordered, item)
		}
		if item.Email == "" && strings.TrimSpace(a.PatientEmail) != "" {
			item.Email = strings.TrimSpace(a.PatientEmail)
		}
		item.AppointmentCount++
		if item.LastDoctor == "" && strings.TrimSpace(a.Doctor) != "" {
			item.LastDoctor = strings.TrimSpace(a.Doctor)
		}
		if a.Date != "" && a.Date <= today && a.Status != StatusCancelled && a.Date > item.LastVisit {
			item.LastVisit = a.Date
		}
		if a.Date != "" && a.Date >= today && a.Status != StatusCancelled && a.Status != StatusCompleted {
			if item.UpcomingVisit == "" || a.Date < item.UpcomingVisit {
				item.UpcomingVisit = a.Date
			}
		}
	}

	search := strings.ToLower(strings.TrimSpace(c.Query("search")))
	if search != "" {
		filtered := make([]*PatientDirectoryItem, 0, len(ordered))
		for _, item := range ordered {
			if strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Phone), search) ||
				strings.Contains(strings.ToLower(item.Email), search) ||
				strings.Contains(fmt.Sprintf("p-%d", item.ID), search) ||
				strings.Contains(fmt.Sprintf("bk-%d", 1040+(item.ID%8900)), search) {
				filtered = append(filtered, item)
			}
		}
		ordered = filtered
	}

	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].UpdatedAt.After(ordered[j].UpdatedAt)
	})

	return c.JSON(ordered)
}

// getPatientHandler returns patient demographics only (no clinical records, allergies, or prescriptions).
func getPatientHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	patientID, err := c.ParamsInt("id")
	if err != nil || patientID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid patient id")
	}
	var p Patient
	if err := db.Where("id = ? AND tenant_id = ?", patientID, tenantID).First(&p).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "patient not found")
	}
	if !canAccessPatientForUserScope(c, tenantID, p) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient is not assigned to your linked doctor schedule")
	}
	return c.JSON(PatientDirectoryItem{
		ID:                p.ID,
		TenantID:          p.TenantID,
		Name:              p.Name,
		Phone:             p.Phone,
		Email:             p.Email,
		Gender:            p.Gender,
		DOB:               p.DOB,
		BloodType:         p.BloodType,
		Insurance:         p.Insurance,
		ChatwootContactID: p.ChatwootContactID,
		Source:            "directory",
		CreatedAt:         p.CreatedAt,
		UpdatedAt:         p.UpdatedAt,
	})
}

func createPatientHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	var req struct {
		Name      string `json:"name"`
		Phone     string `json:"phone"`
		Email     string `json:"email"`
		Gender    string `json:"gender"`
		DOB       string `json:"dob"`
		BloodType string `json:"blood_type"`
		Insurance string `json:"insurance"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	name := strings.TrimSpace(req.Name)
	phone := strings.TrimSpace(req.Phone)
	if name == "" || phone == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "patient name and phone are required")
	}

	patient := Patient{
		TenantID:  tenantID,
		Name:      name,
		Phone:     phone,
		Email:     strings.TrimSpace(req.Email),
		Gender:    strings.TrimSpace(req.Gender),
		DOB:       strings.TrimSpace(req.DOB),
		BloodType: strings.TrimSpace(req.BloodType),
		Insurance: strings.TrimSpace(req.Insurance),
	}
	if err := db.Create(&patient).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create patient")
	}
	return c.Status(fiber.StatusCreated).JSON(patient)
}

func patchPatientHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	patientID, err := c.ParamsInt("id")
	if err != nil || patientID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid patient id")
	}
	var patient Patient
	if err := db.Where("id = ? AND tenant_id = ?", patientID, tenantID).First(&patient).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "patient not found")
	}
	if !canAccessPatientForUserScope(c, tenantID, patient) {
		return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient is not assigned to your linked doctor schedule")
	}

	var req struct {
		Name      *string `json:"name"`
		Phone     *string `json:"phone"`
		Email     *string `json:"email"`
		Gender    *string `json:"gender"`
		DOB       *string `json:"dob"`
		BloodType *string `json:"blood_type"`
		Insurance *string `json:"insurance"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		patient.Name = strings.TrimSpace(*req.Name)
	}
	if req.Phone != nil && strings.TrimSpace(*req.Phone) != "" {
		patient.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.Email != nil {
		patient.Email = strings.TrimSpace(*req.Email)
	}
	if req.Gender != nil {
		patient.Gender = strings.TrimSpace(*req.Gender)
	}
	if req.DOB != nil {
		patient.DOB = strings.TrimSpace(*req.DOB)
	}
	if req.BloodType != nil {
		patient.BloodType = strings.TrimSpace(*req.BloodType)
	}
	if req.Insurance != nil {
		patient.Insurance = strings.TrimSpace(*req.Insurance)
	}
	if err := db.Save(&patient).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update patient")
	}
	return c.JSON(patient)
}

func patientMergeKey(phone, name string) string {
	normPhone := strings.TrimSpace(phone)
	if normPhone != "" {
		return "phone:" + normPhone
	}
	return "name:" + strings.ToLower(strings.TrimSpace(name))
}
