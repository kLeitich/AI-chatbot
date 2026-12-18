package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var db *gorm.DB

const defaultTenantSlug = "default"

// backupDatabaseFile creates a timestamped copy of the database before migrations
func backupDatabaseFile(dbPath string) {
	if _, err := os.Stat(dbPath); err == nil {
		backupPath := fmt.Sprintf("%s.bak.%d", dbPath, time.Now().Unix())
		data, err := os.ReadFile(dbPath)
		if err == nil {
			if err := os.WriteFile(backupPath, data, 0644); err == nil {
				log.Printf("[database] Created backup of %s at %s", dbPath, backupPath)
			}
		}
	}
}

// backfillDoctorIDs assigns doctor_id to legacy appointment rows matching doctor names
func backfillDoctorIDs() {
	var apps []Appointment
	if err := db.Where("doctor_id IS NULL OR doctor_id = 0").Find(&apps).Error; err != nil {
		log.Printf("[migration] Error querying appointments for doctor_id backfill: %v", err)
		return
	}

	for _, ap := range apps {
		docName := strings.TrimSpace(ap.Doctor)
		if docName == "" {
			log.Printf("[MIGRATION WARNING] Appointment ID %d has empty doctor field; cannot backfill doctor_id", ap.ID)
			continue
		}

		var matches []Doctor
		db.Where("tenant_id = ? AND LOWER(TRIM(name)) = LOWER(TRIM(?))", ap.TenantID, docName).Find(&matches)

		if len(matches) == 0 {
			// Strip prefix e.g. "Dr. "
			stripped := docName
			prefixes := []string{"Dr. ", "Dr.", "Dr ", "Doctor ", "doctor "}
			for _, p := range prefixes {
				if strings.HasPrefix(strings.ToLower(stripped), strings.ToLower(p)) {
					stripped = strings.TrimSpace(stripped[len(p):])
					break
				}
			}
			db.Where("tenant_id = ? AND (LOWER(TRIM(name)) = LOWER(TRIM(?)) OR LOWER(name) LIKE LOWER(?))",
				ap.TenantID, stripped, "%"+stripped+"%").Find(&matches)
		}

		if len(matches) == 1 {
			docID := matches[0].ID
			db.Model(&Appointment{}).Where("id = ?", ap.ID).Update("doctor_id", docID)
		} else if len(matches) == 0 {
			log.Printf("[MIGRATION WARNING] Appointment ID %d (Tenant %d) has unmatchable doctor '%s'. Cannot backfill doctor_id.", ap.ID, ap.TenantID, ap.Doctor)
		} else {
			log.Printf("[MIGRATION WARNING] Appointment ID %d (Tenant %d) has ambiguous doctor '%s' matching %d records. Leaving doctor_id unset.", ap.ID, ap.TenantID, ap.Doctor, len(matches))
		}
	}
}

// checkDuplicatesAndCreateActiveSlotIndex checks existing rows for conflicts and establishes the unique active slot index
func checkDuplicatesAndCreateActiveSlotIndex() {
	type dupResult struct {
		TenantID uint
		DoctorID uint
		Date     string
		Time     string
		Cnt      int
	}
	var dups []dupResult
	db.Raw(`
		SELECT tenant_id, doctor_id, date, time, COUNT(*) as cnt 
		FROM appointments 
		WHERE status <> 'cancelled' AND doctor_id IS NOT NULL AND doctor_id > 0
		GROUP BY tenant_id, doctor_id, date, time 
		HAVING COUNT(*) > 1
	`).Scan(&dups)

	if len(dups) > 0 {
		for _, d := range dups {
			log.Printf("[MIGRATION WARNING] Duplicate active appointment slot found: tenant=%d doctor=%d date=%s time=%s (count=%d). Please resolve manually.",
				d.TenantID, d.DoctorID, d.Date, d.Time, d.Cnt)
		}
	}

	// Create partial unique index
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_appointments_active_slot ON appointments(tenant_id, doctor_id, date, time) WHERE status <> 'cancelled'`).Error; err != nil {
		log.Printf("[migration] Error creating active slot unique index: %v", err)
	}
}

// migrateUsersToPermissions migrates legacy non-admin users to role 'staff' and seeds the 'viewer' preset
func migrateUsersToPermissions() {
	var legacyUsers []User
	if err := db.Where("role NOT IN (?, ?)", RolePlatformAdmin, RoleTenantAdmin).Find(&legacyUsers).Error; err != nil {
		log.Printf("[migration] Error checking users for permission migration: %v", err)
		return
	}

	if len(legacyUsers) == 0 {
		return
	}

	fmt.Printf("[MIGRATION] Migrating %d legacy users to role '%s' with 'viewer' permissions:\n", len(legacyUsers), RoleStaff)
	viewerPerms := PermissionPresets["viewer"]

	for _, u := range legacyUsers {
		fmt.Printf(" - Migrating user ID %d (%s, tenant %d) from role '%s' -> '%s'\n", u.ID, u.Email, u.TenantID, u.Role, RoleStaff)
		db.Model(&User{}).Where("id = ?", u.ID).Update("role", RoleStaff)

		for _, perm := range viewerPerms {
			var cnt int64
			db.Model(&UserPermission{}).Where("user_id = ? AND permission = ?", u.ID, perm).Count(&cnt)
			if cnt == 0 {
				_ = db.Create(&UserPermission{
					UserID:     u.ID,
					Permission: perm,
				}).Error
			}
		}
	}
}

// initDatabase connects to PostgreSQL (if DATABASE_URL is set) or SQLite (for local dev/tests), runs migrations, and conditionally seeds data
func initDatabase(dbPath string, appEnv string) uint {
	if strings.EqualFold(strings.TrimSpace(appEnv), "development") {
		setSecretsAppEnv("development")
	} else if strings.EqualFold(strings.TrimSpace(appEnv), "production") || strings.EqualFold(strings.TrimSpace(appEnv), "staging") {
		setSecretsAppEnv(appEnv)
	}
	dbLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  false,
		},
	)

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		databaseURL = strings.TrimSpace(os.Getenv("POSTGRES_URL"))
	}

	var err error
	if databaseURL != "" {
		log.Printf("[database] Connecting to PostgreSQL database...")
		db, err = gorm.Open(postgres.Open(databaseURL), &gorm.Config{
			Logger: dbLogger,
		})
		if err != nil {
			log.Fatalf("failed to connect to PostgreSQL database: %v", err)
		}
		log.Printf("[database] Successfully connected to PostgreSQL!")
	} else {
		// SQLite fallback
		backupDatabaseFile(dbPath)
		dsn := dbPath
		if !strings.Contains(dsn, "?") {
			dsn += "?_journal_mode=WAL&_busy_timeout=5000"
		} else {
			dsn += "&_journal_mode=WAL&_busy_timeout=5000"
		}
		db, err = gorm.Open(sqlite.Open(dsn), &gorm.Config{
			Logger: dbLogger,
		})
		if err != nil {
			log.Fatalf("failed to connect to SQLite database: %v", err)
		}
	}

	var preExistingTenantCount int64
	if db.Migrator().HasTable(&Tenant{}) {
		_ = db.Table("tenants").Count(&preExistingTenantCount).Error
	}

	if err := db.AutoMigrate(&Tenant{}, &Branch{}, &Patient{}, &User{}, &Doctor{}, &ReasonOption{}, &Appointment{}, &ChatSession{}, &ChatMessage{}, &ChatwootProcessedMessage{}, &ChatwootUnsignedWebhookEvent{}, &ConsentRecord{}, &AppMetadata{}, &AuditLog{}, &UserPermission{}, &PasswordResetToken{}, &Subscription{}, &PriceBookVersion{}, &CreditLot{}, &CreditLedger{}, &Payment{}, &Invoice{}, &BillingEvent{}, &BillingAlert{}, &BillingMetricEvent{}, &JobLock{}, &UnallocatedPayment{}, &ProviderPlan{}, &PatientAllergy{}, &PatientPrescription{}, &VisitRecord{}, &DoctorTimeOff{}, &PatientFlow{}, &PatientFlowEvent{}, &RebookWaiverUse{}, &NotificationTemplate{}, &NotificationBatch{}, &Notification{}, &NotificationOptOut{}, &CalendarConflict{}, &MetricDaily{}, &LLMUsageDaily{}, &RequestStatDaily{}, &JobRun{}, &WebhookStatDaily{}, &GoogleTokenFailure{}, &ClientAccount{}, &CRMContact{}, &CRMNote{}, &CRMTask{}, &CRMActivity{}, &PlatformSavedFilter{}); err != nil {
		log.Fatalf("failed to migrate database: %v", err)
	}

	_ = seedDefaultPriceBookVersionTx(db)

	migrateAppointmentReminderColumns()
	migrateUsersToPermissions()
	backfillTenantSettings()
	migrateChatwootWebhookSecurity(preExistingTenantCount > 0)
	migrateClinicalPermissions(preExistingTenantCount > 0)
	_ = backfillAppointmentConfirmationFields()
	_ = migrateEncryptPlaintextSecrets()

	defaultTenantID := ensureDefaultTenant()
	backfillTenantIDs(defaultTenantID)
	seedSampleData(defaultTenantID)
	backfillDoctorIDs()
	checkDuplicatesAndCreateActiveSlotIndex()
	BackfillCRMAccounts()
	_, _ = BackfillMetricsDaily90Days(time.Now().UTC(), 90)
	return defaultTenantID
}

// ensureDefaultTenant creates (or loads) the default tenant used for local dev.
func ensureDefaultTenant() uint {
	var t Tenant
	if err := db.Where("slug = ?", defaultTenantSlug).First(&t).Error; err == nil {
		return t.ID
	}

	t = Tenant{
		Slug:                           defaultTenantSlug,
		Name:                           "Default Clinic",
		BookingLinkEnabled:             true,
		AllowedEmbedOrigins:            "[]",
		ChatwootWebhookEnforcementMode: "enforce",
	}
	if err := db.Create(&t).Error; err != nil {
		log.Fatalf("failed to create default tenant: %v", err)
	}
	return t.ID
}

// backfillTenantIDs assigns the default tenant to any existing users/appointments
// that don't yet have a tenant_id (from pre-multitenant deployments).
func backfillTenantIDs(defaultTenantID uint) {
	// Users
	if err := db.Model(&User{}).
		Where("tenant_id IS NULL OR tenant_id = 0").
		Update("tenant_id", defaultTenantID).Error; err != nil {
		log.Printf("failed to backfill user tenant IDs: %v", err)
	}

	// Appointments
	if err := db.Model(&Appointment{}).
		Where("tenant_id IS NULL OR tenant_id = 0").
		Update("tenant_id", defaultTenantID).Error; err != nil {
		log.Printf("failed to backfill appointment tenant IDs: %v", err)
	}
}

func seedSampleData(defaultTenantID uint) {
	// Seed admin-managed doctor and reason options for initial tenant first
	doctorCount := int64(0)
	db.Model(&Doctor{}).Where("tenant_id = ?", defaultTenantID).Count(&doctorCount)
	if doctorCount == 0 {
		doctors := []Doctor{
			{TenantID: defaultTenantID, Name: "Dr. Kim", Specialty: "Primary Care", Bio: "Experienced general practitioner for family care.", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat", WorkStart: "09:00", WorkEnd: "17:00", SlotMinutes: 30},
			{TenantID: defaultTenantID, Name: "Dr. Mercy", Specialty: "Pediatrics", Bio: "Child health and wellness specialist.", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat", WorkStart: "09:00", WorkEnd: "17:00", SlotMinutes: 30},
			{TenantID: defaultTenantID, Name: "Dr. Lee", Specialty: "Cardiology", Bio: "Heart and vascular care with 10+ years of experience.", WorkDays: "Mon,Tue,Wed,Thu,Fri,Sat", WorkStart: "09:00", WorkEnd: "17:00", SlotMinutes: 30},
		}
		for _, d := range doctors {
			_ = db.Create(&d).Error
		}
	}

	var count int64
	db.Model(&Appointment{}).Where("tenant_id = ?", defaultTenantID).Count(&count)
	if count > 0 {
		return
	}

	var kim, mercy, lee Doctor
	_ = db.Where("tenant_id = ? AND name = ?", defaultTenantID, "Dr. Kim").First(&kim).Error
	_ = db.Where("tenant_id = ? AND name = ?", defaultTenantID, "Dr. Mercy").First(&mercy).Error
	_ = db.Where("tenant_id = ? AND name = ?", defaultTenantID, "Dr. Lee").First(&lee).Error

	now := time.Now()
	samples := []Appointment{
		{TenantID: defaultTenantID, DoctorID: &kim.ID, PatientName: "John Doe", Doctor: "Dr. Kim", Date: now.Format("2006-01-02"), Time: "10:00", Reason: "checkup", Status: StatusConfirmed},
		{TenantID: defaultTenantID, DoctorID: &mercy.ID, PatientName: "Jane Smith", Doctor: "Dr. Mercy", Date: now.AddDate(0, 0, 1).Format("2006-01-02"), Time: "11:00", Reason: "consultation", Status: StatusPending},
		{TenantID: defaultTenantID, DoctorID: &lee.ID, PatientName: "Alex Johnson", Doctor: "Dr. Lee", Date: now.AddDate(0, 0, 2).Format("2006-01-02"), Time: "15:30", Reason: "follow-up", Status: StatusPending},
	}
	for _, ap := range samples {
		_ = db.Create(&ap).Error
	}

	reasonCount := int64(0)
	db.Model(&ReasonOption{}).Where("tenant_id = ?", defaultTenantID).Count(&reasonCount)
	if reasonCount == 0 {
		reasons := []ReasonOption{
			{TenantID: defaultTenantID, Label: "checkup"},
			{TenantID: defaultTenantID, Label: "consultation"},
			{TenantID: defaultTenantID, Label: "follow-up"},
		}
		for _, r := range reasons {
			_ = db.Create(&r).Error
		}
	}
}

func backfillTenantSettings() {
	if db == nil {
		return
	}
	_ = db.Model(&Tenant{}).Where("allowed_embed_origins = '' OR allowed_embed_origins IS NULL").Update("allowed_embed_origins", "[]").Error
	_ = db.Model(&Tenant{}).Where("booking_link_enabled IS NULL").Update("booking_link_enabled", true).Error
	_ = db.Model(&Tenant{}).Where("onboarding_step IS NULL OR onboarding_step < 1").Update("onboarding_step", 1).Error
	_ = db.Model(&Tenant{}).Where("onboarding_completed IS NULL").Update("onboarding_completed", false).Error
	_ = db.Model(&Tenant{}).Where("booking_confirmation_mode = '' OR booking_confirmation_mode IS NULL").Update("booking_confirmation_mode", "auto").Error
	_ = db.Model(&Tenant{}).Where("pending_expiry_hours IS NULL").Update("pending_expiry_hours", 24).Error
	_ = db.Model(&Tenant{}).Where("rebook_credit_waiver_days IS NULL").Update("rebook_credit_waiver_days", 0).Error

	var tenants []Tenant
	if err := db.Find(&tenants).Error; err == nil {
		for _, t := range tenants {
			_ = seedDefaultNotificationTemplatesTx(db, t.ID)
		}
	}
}

// migrateAppointmentReminderColumns ensures reminder_24h_sent and reminder_3h_sent columns exist
// and copies flags from GORM's default reminder24h_sent/reminder3h_sent column names if present.
func migrateAppointmentReminderColumns() {
	if db == nil {
		return
	}
	if !db.Migrator().HasColumn(&Appointment{}, "reminder_24h_sent") {
		if err := db.Migrator().AddColumn(&Appointment{}, "Reminder24hSent"); err != nil {
			log.Printf("[migration] Failed to add reminder_24h_sent column: %v", err)
		}
	}
	if !db.Migrator().HasColumn(&Appointment{}, "reminder_3h_sent") {
		if err := db.Migrator().AddColumn(&Appointment{}, "Reminder3hSent"); err != nil {
			log.Printf("[migration] Failed to add reminder_3h_sent column: %v", err)
		}
	}
	if db.Migrator().HasColumn(&Appointment{}, "reminder24h_sent") {
		_ = db.Exec("UPDATE appointments SET reminder_24h_sent = true WHERE reminder24h_sent = true AND (reminder_24h_sent IS NULL OR reminder_24h_sent = false)").Error
	}
	if db.Migrator().HasColumn(&Appointment{}, "reminder3h_sent") {
		_ = db.Exec("UPDATE appointments SET reminder_3h_sent = true WHERE reminder3h_sent = true AND (reminder_3h_sent IS NULL OR reminder_3h_sent = false)").Error
	}
	_ = db.Model(&Appointment{}).Where("reminder_24h_sent IS NULL").Update("reminder_24h_sent", false).Error
	_ = db.Model(&Appointment{}).Where("reminder_3h_sent IS NULL").Update("reminder_3h_sent", false).Error
}

const appMetaClinicalPermsKey = "migration_clinical_perms_v1"

func migrateClinicalPermissions(hasPreExistingTenants bool) {
	if db == nil {
		return
	}
	var existing AppMetadata
	if err := db.Where("key = ?", appMetaClinicalPermsKey).First(&existing).Error; err == nil {
		return
	}
	if !hasPreExistingTenants {
		_ = db.Create(&AppMetadata{Key: appMetaClinicalPermsKey, Value: "done"}).Error
		return
	}
	runLeastPrivilegeClinicalMigration()
}

func runLeastPrivilegeClinicalMigration() {
	if db == nil {
		return
	}
	var tenants []Tenant
	if err := db.Order("id ASC").Find(&tenants).Error; err != nil {
		return
	}

	for _, t := range tenants {
		var users []User
		if err := db.Where("tenant_id = ? AND role NOT IN (?, ?)", t.ID, RolePlatformAdmin, RoleTenantAdmin).
			Order("id ASC").Find(&users).Error; err != nil {
			continue
		}

		var patientsViewCnt, flowViewCnt, patientsManageCnt, clinicianCnt int
		lostUsers := make([]ClinicalAccessLostUser, 0)

		for _, u := range users {
			perms, _ := getUserPermissions(u.ID)
			had := make(map[string]bool, len(perms))
			for _, p := range perms {
				had[p] = true
			}

			toGrant := make([]string, 0, 6)
			if had[PermAppointmentsView] {
				if !had[PermPatientsView] {
					patientsViewCnt++
				}
				if !had[PermFlowView] {
					flowViewCnt++
				}
				toGrant = append(toGrant, PermPatientsView, PermFlowView)
			}
			if had[PermAppointmentsEdit] {
				if !had[PermPatientsManage] {
					patientsManageCnt++
				}
				toGrant = append(toGrant, PermPatientsManage)
			}

			isDoctorLinked := u.DoctorID != nil && *u.DoctorID > 0
			if isDoctorLinked {
				toGrant = append(toGrant, PermissionPresets["clinician"]...)
				clinicianCnt++
			} else if had[PermAppointmentsView] && !had[PermRecordsView] && !had[PermRecordsWrite] && !had[PermPrescriptionsWrite] {
				lostUsers = append(lostUsers, ClinicalAccessLostUser{
					ID:       u.ID,
					Email:    u.Email,
					FullName: u.FullName,
				})
			}

			if len(toGrant) > 0 {
				_ = assignUserPermissions(db, u.ID, toGrant)
			}
		}

		log.Printf("[MIGRATION 4.3] tenant=%d (%s): patients.view=%d flow.view=%d patients.manage=%d clinician_preset=%d lost_clinical_access=%d",
			t.ID, t.Slug, patientsViewCnt, flowViewCnt, patientsManageCnt, clinicianCnt, len(lostUsers))

		if len(lostUsers) > 0 {
			rawJSON, _ := json.Marshal(lostUsers)
			_ = db.Model(&Tenant{}).Where("id = ?", t.ID).Updates(map[string]interface{}{
				"clinical_migration_notice":    string(rawJSON),
				"clinical_migration_dismissed": false,
			}).Error
		}
	}

	_ = db.Save(&AppMetadata{Key: appMetaClinicalPermsKey, Value: "done"}).Error
}
