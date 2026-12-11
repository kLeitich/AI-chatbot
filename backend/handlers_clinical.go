package main

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

type doctorScopeFilter struct {
	doctorID   uint
	matchNames []string
}

func appointmentMatchesDoctorScope(ap Appointment, doctorID uint, nameSet map[string]bool) bool {
	if doctorID > 0 && ap.DoctorID != nil && *ap.DoctorID == doctorID {
		return true
	}
	return len(nameSet) > 0 && nameSet[strings.ToLower(strings.TrimSpace(ap.Doctor))]
}

func isPatientVisibleToDoctorScope(tenantID uint, scope doctorScopeFilter, p Patient) bool {
	if db == nil {
		return false
	}
	if scope.doctorID == 0 && len(scope.matchNames) == 0 {
		return false
	}

	var appts []Appointment
	q := db.Where("tenant_id = ?", tenantID)
	switch {
	case scope.doctorID > 0 && len(scope.matchNames) > 0:
		q = q.Where("doctor_id = ? OR LOWER(TRIM(doctor)) IN ?", scope.doctorID, scope.matchNames)
	case scope.doctorID > 0:
		q = q.Where("doctor_id = ?", scope.doctorID)
	default:
		q = q.Where("LOWER(TRIM(doctor)) IN ?", scope.matchNames)
	}
	if err := q.Find(&appts).Error; err != nil {
		return false
	}

	pPhone := strings.TrimSpace(p.Phone)
	pName := strings.ToLower(strings.TrimSpace(p.Name))
	for _, ap := range appts {
		if ap.PatientID != nil && *ap.PatientID == p.ID {
			return true
		}
		if pPhone != "" && strings.TrimSpace(ap.PatientPhone) == pPhone {
			return true
		}
		if pName != "" && strings.ToLower(strings.TrimSpace(ap.PatientName)) == pName {
			return true
		}
	}
	return false
}

func canAccessPatientForUserScope(c *fiber.Ctx, tenantID uint, p Patient) bool {
	restricted, docID, matchNames := resolveUserAppointmentScope(c, tenantID)
	if !restricted {
		return true
	}
	return isPatientVisibleToDoctorScope(tenantID, doctorScopeFilter{doctorID: docID, matchNames: matchNames}, p)
}

func loadTenantPatient(c *fiber.Ctx, tenantID uint) (Patient, bool, error) {
	patientID, err := c.ParamsInt("id")
	if err != nil || patientID <= 0 {
		return Patient{}, false, sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid patient id")
	}
	var p Patient
	if err := db.Where("id = ? AND tenant_id = ?", patientID, tenantID).First(&p).Error; err != nil {
		return Patient{}, false, sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "patient not found")
	}
	if !canAccessPatientForUserScope(c, tenantID, p) {
		return Patient{}, false, sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient is not assigned to your linked doctor schedule")
	}
	return p, true, nil
}

// --- Patient Allergies ---

func listPatientAllergiesHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	var rows []PatientAllergy
	if err := db.Where("tenant_id = ? AND patient_id = ?", tenantID, p.ID).Order("created_at DESC").Find(&rows).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list allergies")
	}
	actorID, actorRole := getActorInfo(c)
	recordAuditLog(actorID, actorRole, tenantID, "read", "patient_allergies", p.ID, c.IP())
	return c.JSON(rows)
}

func createPatientAllergyHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	var req struct {
		Allergen     string `json:"allergen"`
		Reaction     string `json:"reaction"`
		Severity     string `json:"severity"`
		Verified     bool   `json:"verified"`
		DocumentedBy string `json:"documented_by"`
		RecordedAt   string `json:"recorded_at"`
	}
	if err := c.BodyParser(&req); err != nil || strings.TrimSpace(req.Allergen) == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "allergen is required")
	}
	actor, _ := c.Locals("email").(string)
	row := PatientAllergy{
		TenantID:     tenantID,
		PatientID:    p.ID,
		Allergen:     strings.TrimSpace(req.Allergen),
		Reaction:     choose(strings.TrimSpace(req.Reaction), "Observed clinical sensitivity"),
		Severity:     choose(strings.TrimSpace(req.Severity), "Moderate"),
		Verified:     req.Verified,
		DocumentedBy: choose(strings.TrimSpace(req.DocumentedBy), choose(actor, "Attending Clinician")),
		RecordedAt:   choose(strings.TrimSpace(req.RecordedAt), time.Now().Format("2006-01-02")),
	}
	if err := db.Create(&row).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to record allergy")
	}
	return c.Status(fiber.StatusCreated).JSON(row)
}

func patchPatientAllergyHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	allergyID, err := c.ParamsInt("allergyId")
	if err != nil || allergyID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid allergy id")
	}
	var row PatientAllergy
	if err := db.Where("id = ? AND patient_id = ? AND tenant_id = ?", allergyID, p.ID, tenantID).First(&row).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "allergy not found")
	}
	var req struct {
		Allergen *string `json:"allergen"`
		Reaction *string `json:"reaction"`
		Severity *string `json:"severity"`
		Verified *bool   `json:"verified"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if req.Allergen != nil && strings.TrimSpace(*req.Allergen) != "" {
		row.Allergen = strings.TrimSpace(*req.Allergen)
	}
	if req.Reaction != nil {
		row.Reaction = strings.TrimSpace(*req.Reaction)
	}
	if req.Severity != nil && strings.TrimSpace(*req.Severity) != "" {
		row.Severity = strings.TrimSpace(*req.Severity)
	}
	if req.Verified != nil {
		row.Verified = *req.Verified
	}
	if err := db.Save(&row).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update allergy")
	}
	return c.JSON(row)
}

func deletePatientAllergyHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	allergyID, err := c.ParamsInt("allergyId")
	if err != nil || allergyID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid allergy id")
	}
	res := db.Where("id = ? AND patient_id = ? AND tenant_id = ?", allergyID, p.ID, tenantID).Delete(&PatientAllergy{})
	if res.Error != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to delete allergy")
	}
	if res.RowsAffected == 0 {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "allergy not found")
	}
	return c.JSON(fiber.Map{"deleted": true})
}

// --- Patient Prescriptions ---

func listPatientPrescriptionsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	var rows []PatientPrescription
	if err := db.Where("tenant_id = ? AND patient_id = ?", tenantID, p.ID).Order("created_at DESC").Find(&rows).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to list prescriptions")
	}
	actorID, actorRole := getActorInfo(c)
	recordAuditLog(actorID, actorRole, tenantID, "read", "patient_prescriptions", p.ID, c.IP())
	return c.JSON(rows)
}

func createPatientPrescriptionHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	var req struct {
		Medication  string `json:"medication"`
		Dosage      string `json:"dosage"`
		Prescriber  string `json:"prescriber"`
		IssuedAt    string `json:"issued_at"`
		RefillsLeft int    `json:"refills_left"`
		Status      string `json:"status"`
	}
	if err := c.BodyParser(&req); err != nil || strings.TrimSpace(req.Medication) == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "medication is required")
	}
	row := PatientPrescription{
		TenantID:    tenantID,
		PatientID:   p.ID,
		Medication:  strings.TrimSpace(req.Medication),
		Dosage:      choose(strings.TrimSpace(req.Dosage), "As directed"),
		Prescriber:  choose(strings.TrimSpace(req.Prescriber), "Clinic Physician"),
		IssuedAt:    choose(strings.TrimSpace(req.IssuedAt), time.Now().Format("2006-01-02")),
		RefillsLeft: req.RefillsLeft,
		Status:      choose(strings.TrimSpace(req.Status), "Active"),
	}
	if err := db.Create(&row).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to create prescription")
	}
	return c.Status(fiber.StatusCreated).JSON(row)
}

func patchPatientPrescriptionHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}
	rxID, err := c.ParamsInt("rxId")
	if err != nil || rxID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid prescription id")
	}
	var row PatientPrescription
	if err := db.Where("id = ? AND patient_id = ? AND tenant_id = ?", rxID, p.ID, tenantID).First(&row).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "prescription not found")
	}
	var req struct {
		Status      *string `json:"status"`
		RefillsLeft *int    `json:"refills_left"`
		Dosage      *string `json:"dosage"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid request body")
	}
	if req.Status != nil && strings.TrimSpace(*req.Status) != "" {
		row.Status = strings.TrimSpace(*req.Status)
	}
	if req.RefillsLeft != nil {
		row.RefillsLeft = *req.RefillsLeft
	}
	if req.Dosage != nil && strings.TrimSpace(*req.Dosage) != "" {
		row.Dosage = strings.TrimSpace(*req.Dosage)
	}
	if err := db.Save(&row).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update prescription")
	}
	return c.JSON(row)
}

// --- Combined Patient 360 Records ---

func listPatientRecordsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	p, okFound, respErr := loadTenantPatient(c, tenantID)
	if !okFound {
		return respErr
	}

	var allergies []PatientAllergy
	var prescriptions []PatientPrescription
	var visits []VisitRecord

	_ = db.Where("tenant_id = ? AND patient_id = ?", tenantID, p.ID).Order("created_at DESC").Find(&allergies).Error
	_ = db.Where("tenant_id = ? AND patient_id = ?", tenantID, p.ID).Order("created_at DESC").Find(&prescriptions).Error
	_ = db.Where("tenant_id = ? AND (patient_id = ? OR LOWER(patient_name) = ?)", tenantID, p.ID, strings.ToLower(p.Name)).
		Order("date DESC, time DESC, created_at DESC").Find(&visits).Error

	actorID, actorRole := getActorInfo(c)
	recordAuditLog(actorID, actorRole, tenantID, "read", "patient_records", p.ID, c.IP())

	return c.JSON(fiber.Map{
		"patient":       p,
		"allergies":     allergies,
		"prescriptions": prescriptions,
		"visits":        visits,
	})
}

// --- Clinical Visits / Vitals / Checklists ---

func listVisitsHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	restricted, _, matchNames := resolveUserAppointmentScope(c, tenantID)
	nameSet := make(map[string]bool, len(matchNames))
	for _, nm := range matchNames {
		nameSet[strings.ToLower(strings.TrimSpace(nm))] = true
	}

	query := db.Where("tenant_id = ?", tenantID)
	var auditPatientID uint
	if pid := strings.TrimSpace(c.Query("patient_id")); pid != "" {
		var p Patient
		if err := db.Where("id = ? AND tenant_id = ?", pid, tenantID).First(&p).Error; err == nil {
			if !canAccessPatientForUserScope(c, tenantID, p) {
				return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient is not assigned to your linked doctor schedule")
			}
			auditPatientID = p.ID
		} else if restricted {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient not accessible in own calendar scope")
		}
		query = query.Where("patient_id = ?", pid)
	}
	if aid := strings.TrimSpace(c.Query("appointment_id")); aid != "" {
		query = query.Where("appointment_id = ?", aid)
	}
	var visits []VisitRecord
	if err := query.Order("date DESC, time DESC, created_at DESC").Limit(100).Find(&visits).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load visit records")
	}
	if restricted {
		filtered := make([]VisitRecord, 0, len(visits))
		for _, v := range visits {
			if v.PatientID != nil && *v.PatientID > 0 {
				var pt Patient
				if err := db.Where("id = ? AND tenant_id = ?", *v.PatientID, tenantID).First(&pt).Error; err == nil && canAccessPatientForUserScope(c, tenantID, pt) {
					filtered = append(filtered, v)
					continue
				}
			}
			if len(nameSet) > 0 && nameSet[strings.ToLower(strings.TrimSpace(v.Doctor))] {
				filtered = append(filtered, v)
			}
		}
		visits = filtered
	}
	actorID, actorRole := getActorInfo(c)
	recordAuditLog(actorID, actorRole, tenantID, "read", "visit_records", auditPatientID, c.IP())
	return c.JSON(visits)
}

func createVisitHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	var req struct {
		PatientID      *uint  `json:"patient_id"`
		PatientName    string `json:"patient_name"`
		AppointmentID  *uint  `json:"appointment_id"`
		Doctor         string `json:"doctor"`
		BranchName     string `json:"branch_name"`
		Date           string `json:"date"`
		Time           string `json:"time"`
		Diagnosis      string `json:"diagnosis"`
		BloodPressure  string `json:"bp"`
		HeartRate      string `json:"hr"`
		Temperature    string `json:"temp"`
		SpO2           string `json:"spo2"`
		FastingGlucose string `json:"fast_glucose"`
		ClinicalNote   string `json:"clinical_note"`
		ChecklistJSON  string `json:"checklist_json"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid visit payload")
	}
	if strings.TrimSpace(req.PatientName) == "" && req.PatientID == nil && req.AppointmentID == nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "patient or appointment reference required")
	}
	if req.PatientID != nil && *req.PatientID > 0 {
		var pt Patient
		if err := db.Where("id = ? AND tenant_id = ?", *req.PatientID, tenantID).First(&pt).Error; err != nil {
			return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "patient not found")
		}
		if !canAccessPatientForUserScope(c, tenantID, pt) {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: patient is not assigned to your linked doctor schedule")
		}
	} else if restricted, _, matchNames := resolveUserAppointmentScope(c, tenantID); restricted {
		allowed := false
		for _, nm := range matchNames {
			if strings.EqualFold(strings.TrimSpace(req.Doctor), nm) {
				allowed = true
				break
			}
		}
		if !allowed {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: visit doctor is outside your own schedule scope")
		}
	}

	visit := VisitRecord{
		TenantID:       tenantID,
		PatientID:      req.PatientID,
		PatientName:    strings.TrimSpace(req.PatientName),
		AppointmentID:  req.AppointmentID,
		Doctor:         choose(strings.TrimSpace(req.Doctor), "Clinic Physician"),
		BranchName:     strings.TrimSpace(req.BranchName),
		Date:           choose(strings.TrimSpace(req.Date), time.Now().Format("2006-01-02")),
		Time:           choose(strings.TrimSpace(req.Time), time.Now().Format("15:04")),
		Diagnosis:      strings.TrimSpace(req.Diagnosis),
		BloodPressure:  strings.TrimSpace(req.BloodPressure),
		HeartRate:      strings.TrimSpace(req.HeartRate),
		Temperature:    strings.TrimSpace(req.Temperature),
		SpO2:           strings.TrimSpace(req.SpO2),
		FastingGlucose: strings.TrimSpace(req.FastingGlucose),
		ClinicalNote:   strings.TrimSpace(req.ClinicalNote),
		ChecklistJSON:  req.ChecklistJSON,
	}
	if err := db.Create(&visit).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to save clinical visit")
	}
	return c.Status(fiber.StatusCreated).JSON(visit)
}

func patchVisitHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	visitID, err := c.ParamsInt("id")
	if err != nil || visitID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid visit id")
	}
	var visit VisitRecord
	if err := db.Where("id = ? AND tenant_id = ?", visitID, tenantID).First(&visit).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "visit record not found")
	}
	if restricted, _, matchNames := resolveUserAppointmentScope(c, tenantID); restricted {
		allowed := false
		if visit.PatientID != nil && *visit.PatientID > 0 {
			var pt Patient
			if err := db.Where("id = ? AND tenant_id = ?", *visit.PatientID, tenantID).First(&pt).Error; err == nil {
				allowed = canAccessPatientForUserScope(c, tenantID, pt)
			}
		}
		if !allowed {
			for _, nm := range matchNames {
				if strings.EqualFold(strings.TrimSpace(visit.Doctor), nm) {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "access denied: visit record is outside your own schedule scope")
		}
	}

	var req struct {
		Diagnosis      *string `json:"diagnosis"`
		BloodPressure  *string `json:"bp"`
		HeartRate      *string `json:"hr"`
		Temperature    *string `json:"temp"`
		SpO2           *string `json:"spo2"`
		FastingGlucose *string `json:"fast_glucose"`
		ClinicalNote   *string `json:"clinical_note"`
		ChecklistJSON  *string `json:"checklist_json"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid payload")
	}
	if req.Diagnosis != nil {
		visit.Diagnosis = strings.TrimSpace(*req.Diagnosis)
	}
	if req.BloodPressure != nil {
		visit.BloodPressure = strings.TrimSpace(*req.BloodPressure)
	}
	if req.HeartRate != nil {
		visit.HeartRate = strings.TrimSpace(*req.HeartRate)
	}
	if req.Temperature != nil {
		visit.Temperature = strings.TrimSpace(*req.Temperature)
	}
	if req.SpO2 != nil {
		visit.SpO2 = strings.TrimSpace(*req.SpO2)
	}
	if req.FastingGlucose != nil {
		visit.FastingGlucose = strings.TrimSpace(*req.FastingGlucose)
	}
	if req.ClinicalNote != nil {
		visit.ClinicalNote = strings.TrimSpace(*req.ClinicalNote)
	}
	if req.ChecklistJSON != nil {
		visit.ChecklistJSON = *req.ChecklistJSON
	}
	if err := db.Save(&visit).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to update visit record")
	}
	return c.JSON(visit)
}

// --- Doctor Time-Off / Blocked Dates ---

func listDoctorTimeOffHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	doctorID, err := c.ParamsInt("id")
	if err != nil || doctorID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid doctor id")
	}
	var doc Doctor
	if err := db.Where("id = ? AND tenant_id = ?", doctorID, tenantID).First(&doc).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "doctor not found")
	}
	var rows []DoctorTimeOff
	if err := db.Where("tenant_id = ? AND doctor_id = ?", tenantID, doc.ID).Order("date ASC").Find(&rows).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to load doctor time off")
	}
	return c.JSON(rows)
}

func createDoctorTimeOffHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	doctorID, err := c.ParamsInt("id")
	if err != nil || doctorID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid doctor id")
	}
	var doc Doctor
	if err := db.Where("id = ? AND tenant_id = ?", doctorID, tenantID).First(&doc).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "doctor not found")
	}
	var req struct {
		Date                 string `json:"date"`
		Reason               string `json:"reason"`
		AcknowledgeConflicts bool   `json:"acknowledge_conflicts"`
	}
	if err := c.BodyParser(&req); err != nil || !isValidDate(strings.TrimSpace(req.Date)) {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "valid YYYY-MM-DD date is required")
	}
	dateStr := strings.TrimSpace(req.Date)
	if !req.AcknowledgeConflicts {
		var activeCount int64
		db.Model(&Appointment{}).
			Where("tenant_id = ? AND (doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?))) AND date = ? AND status IN ?",
				tenantID, doc.ID, doc.Name, dateStr, []string{StatusPending, StatusConfirmed}).
			Count(&activeCount)
		if activeCount > 0 {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"code":           ErrCodeHasAppointments,
				"affected_count": activeCount,
				"doctor_id":      doc.ID,
				"date":           dateStr,
				"message":        "Active appointments conflict with time off on " + dateStr,
			})
		}
	}
	row := DoctorTimeOff{
		TenantID: tenantID,
		DoctorID: doc.ID,
		Date:     dateStr,
		Reason:   strings.TrimSpace(req.Reason),
	}
	if err := db.Create(&row).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to add time off")
	}
	return c.Status(fiber.StatusCreated).JSON(row)
}

func deleteDoctorTimeOffHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}
	doctorID, err := c.ParamsInt("id")
	if err != nil || doctorID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid doctor id")
	}
	offID, err := c.ParamsInt("offId")
	if err != nil || offID <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid time-off id")
	}
	res := db.Where("id = ? AND doctor_id = ? AND tenant_id = ?", offID, doctorID, tenantID).Delete(&DoctorTimeOff{})
	if res.Error != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to remove time off")
	}
	if res.RowsAffected == 0 {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "time off not found")
	}
	return c.JSON(fiber.Map{"deleted": true})
}
