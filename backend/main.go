package main

import (
	"bufio"
	"context"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

// loadEnvFile loads environment variables from .env file if it exists
func loadEnvFile() {
	file, err := os.Open(".env")
	if err != nil {
		return // .env file doesn't exist, skip
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			if len(value) > 0 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
				value = value[1 : len(value)-1]
			}
			if key != "" {
				os.Setenv(key, value)
			}
		}
	}
}

func normalizeExactCORSOrigin(raw string) string {
	clean := strings.ToLower(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if clean == "" || strings.Contains(clean, "*") {
		return ""
	}
	u, err := url.Parse(clean)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Host)
}

func isListedBookaWildcard(entry string) bool {
	clean := strings.ToLower(strings.TrimRight(strings.TrimSpace(entry), "/"))
	return clean == "*.booka.co.ke" || clean == "https://*.booka.co.ke"
}

func matchesBookaSubdomainOrigin(normalizedOrigin string) bool {
	if !strings.HasPrefix(normalizedOrigin, "https://") {
		return false
	}
	u, err := url.Parse(normalizedOrigin)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if strings.ToLower(u.Host) != host {
		return false
	}
	if !strings.HasSuffix(host, ".booka.co.ke") {
		return false
	}
	sub := strings.TrimSuffix(host, ".booka.co.ke")
	if sub == "" || strings.HasPrefix(sub, ".") || strings.HasSuffix(sub, ".") || strings.Contains(sub, "..") {
		return false
	}
	for i := 0; i < len(sub); i++ {
		c := sub[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '.'
		if !isValid {
			return false
		}
	}
	return true
}

func appendUniqueCORSOrigin(dst []string, seen map[string]struct{}, candidate string) []string {
	if candidate == "" {
		return dst
	}
	if _, ok := seen[candidate]; ok {
		return dst
	}
	seen[candidate] = struct{}{}
	return append(dst, candidate)
}

// resolveConfiguredCORSOrigins parses CORS_ALLOWED_ORIGINS as an explicit allowlist of exact origins
// (allowing *.booka.co.ke only when explicitly listed, and never allowing wildcard Vercel origins).
func resolveConfiguredCORSOrigins(appEnv string) []string {
	var origins []string
	seen := make(map[string]struct{})

	rawCORS := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if rawCORS != "" {
		for _, item := range strings.Split(rawCORS, ",") {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			if isListedBookaWildcard(trimmed) {
				origins = appendUniqueCORSOrigin(origins, seen, "*.booka.co.ke")
				continue
			}
			if exact := normalizeExactCORSOrigin(trimmed); exact != "" {
				origins = appendUniqueCORSOrigin(origins, seen, exact)
			}
		}
		return origins
	}

	// Fallback when CORS_ALLOWED_ORIGINS is unset: exact FRONTEND_URL / legacy ALLOWED_ORIGINS (no wildcards),
	// plus localhost defaults in development only.
	for _, envName := range []string{"FRONTEND_URL", "ALLOWED_ORIGINS"} {
		for _, item := range strings.Split(os.Getenv(envName), ",") {
			if exact := normalizeExactCORSOrigin(item); exact != "" {
				origins = appendUniqueCORSOrigin(origins, seen, exact)
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(appEnv), "development") {
		origins = appendUniqueCORSOrigin(origins, seen, "http://localhost:3000")
		origins = appendUniqueCORSOrigin(origins, seen, "http://127.0.0.1:3000")
	}
	return origins
}

// isAllowedCORSOrigin checks whether an incoming request Origin matches the explicit CORS allowlist.
func isAllowedCORSOrigin(origin string, configuredOrigins []string) bool {
	norm := normalizeExactCORSOrigin(origin)
	if norm == "" {
		return false
	}

	for _, allowed := range configuredOrigins {
		if isListedBookaWildcard(allowed) {
			if matchesBookaSubdomainOrigin(norm) {
				return true
			}
			continue
		}
		if exact := normalizeExactCORSOrigin(allowed); exact != "" && norm == exact {
			return true
		}
	}

	return false
}

func newCORSMiddleware(configuredOrigins []string) fiber.Handler {
	return cors.New(cors.Config{
		AllowOriginsFunc: func(origin string) bool {
			return isAllowedCORSOrigin(origin, configuredOrigins)
		},
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization, X-Requested-With",
		AllowMethods:     "GET,POST,PUT,PATCH,DELETE,OPTIONS,HEAD",
		AllowCredentials: true,
	})
}

func main() {
	loadEnvFile()

	// CLI subcommands
	if len(os.Args) > 1 && os.Args[1] == "create-platform-admin" {
		dbPath := getEnv("SQLITE_PATH", "appointments.db")
		_ = initDatabase(dbPath, "cli")
		runCreatePlatformAdminCLI(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "rotate-secrets" {
		dbPath := getEnv("SQLITE_PATH", "appointments.db")
		rawAppEnv := getEnv("APP_ENV", "production")
		_ = initDatabase(dbPath, rawAppEnv)
		runRotateSecretsCLI()
		return
	}

	rawAppEnv := os.Getenv("APP_ENV")
	appEnv, envErr := normalizeAndValidateAppEnv(rawAppEnv)
	if envErr != nil {
		log.Fatalf("[FATAL CONFIG] %v", envErr)
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if err := validateConfig(rawAppEnv, jwtSecret); err != nil {
		log.Fatalf("[FATAL CONFIG] %v", err)
	}

	port := getEnv("PORT", "8080")
	dbPath := getEnv("SQLITE_PATH", "appointments.db")
	defaultTenantID := initDatabase(dbPath, appEnv)
	if err := validateSecretsStartup(appEnv); err != nil {
		log.Fatalf("[FATAL CONFIG] %v", err)
	}

	if strings.EqualFold(appEnv, "development") {
		// Seed default tenant admin only in development
		defaultAdminEmail := getEnv("DEFAULT_ADMIN_EMAIL", "admin@example.com")
		defaultAdminPass := getEnv("DEFAULT_ADMIN_PASSWORD", "admin123")
		_ = ensureDefaultAdmin(defaultTenantID, defaultAdminEmail, defaultAdminPass)
	}

	// Bootstrap platform admin if zero exist and credentials provided
	bootstrapPlatformAdmin(appEnv)

	fiberConfig := fiber.Config{
		ErrorHandler: customErrorHandler,
	}
	if strings.EqualFold(getEnv("TRUST_PROXY", "false"), "true") {
		fiberConfig.ProxyHeader = "X-Forwarded-For"
		log.Println("[config] TRUST_PROXY=true: enabled X-Forwarded-For proxy header tracking")
	}

	app := fiber.New(fiberConfig)

	// Rate limiters to prevent brute-force attacks and LLM quota exhaustion
	authLimiter := limiter.New(limiter.Config{
		Max:        10,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many requests. Please wait a minute.")
		},
	})

	platformLoginLimiter := limiter.New(limiter.Config{
		Max:        5,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many login attempts. Please wait a minute.")
		},
	})

	chatLimiter := limiter.New(limiter.Config{
		Max:        30,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Chat rate limit reached. Please wait a moment before sending more messages.")
		},
	})

	publicConfigLimiter := limiter.New(limiter.Config{
		Max:        60,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many requests. Please wait a minute.")
		},
	})

	passwordResetLimiter := limiter.New(limiter.Config{
		Max:        5,
		Expiration: 15 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many password reset requests. Please wait 15 minutes.")
		},
	})

	darajaWebhookLimiter := limiter.New(limiter.Config{
		Max:        120,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many webhook requests.")
		},
	})

	chatwootWebhookLimiter := limiter.New(limiter.Config{
		Max:        120,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many webhook requests.")
		},
	})

	clerkSyncLimiter := newClerkSyncRateLimiter()

	// CORS Configuration: explicit allowlist from CORS_ALLOWED_ORIGINS (*.booka.co.ke only if listed; no wildcard Vercel origins)
	configuredOrigins := resolveConfiguredCORSOrigins(appEnv)
	log.Printf("[config] CORS allowed origins (%s): %v", appEnv, configuredOrigins)

	app.Use(newCORSMiddleware(configuredOrigins))
	app.Use(RequestTelemetryMiddleware())

	// Health check (also verifies database connectivity)
	app.Get("/health", func(c *fiber.Ctx) error {
		dbStatus := "ok"
		if db == nil {
			dbStatus = "uninitialized"
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "degraded", "db": dbStatus, "time": time.Now()})
		}
		sqlDB, err := db.DB()
		if err != nil || sqlDB.Ping() != nil {
			dbStatus = "error"
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "degraded", "db": dbStatus, "time": time.Now()})
		}
		return c.JSON(fiber.Map{"status": "ok", "db": dbStatus, "time": time.Now()})
	})

	// Optional Prometheus metrics endpoint (off unless METRICS_TOKEN is set)
	app.Get("/internal/metrics", internalPrometheusMetricsHandler)

	// Global auth endpoints (rate limited)
	app.Post("/auth/login", authLimiter, globalLoginHandler)
	app.Post("/login", authLimiter, globalLoginHandler)
	app.Post("/auth/register", authLimiter, companyRegisterHandler)
	app.Post("/auth/platform/login", platformLoginLimiter, platformLoginHandler)
	app.Post("/platform/login", platformLoginLimiter, platformLoginHandler)
	app.Post("/auth/change-password", jwtMiddleware, changePasswordHandler)
	app.Post("/auth/forgot-password", passwordResetLimiter, forgotPasswordHandler)
	app.Post("/auth/reset-password", passwordResetLimiter, resetPasswordHandler)
	app.Post("/auth/clerk/sync", clerkSyncLimiter, clerkSyncHandler)
	app.Get("/auth/google-calendar/callback", googleCalendarOAuthCallbackHandler)

	// Webhooks
	app.Post("/webhooks/chatwoot", chatwootWebhookLimiter, chatwootWebhookHandler)
	app.Get("/webhooks/meta/whatsapp", metaTemplateStatusWebhookHandler)
	app.Post("/webhooks/meta/whatsapp", metaTemplateStatusWebhookHandler)
	app.Post("/webhooks/payments/express/:token", darajaWebhookLimiter, darajaSTKCallbackHandler)
	app.Post("/webhooks/payments/ratiba/:token", darajaWebhookLimiter, darajaRatibaCallbackHandler)
	app.Post("/webhooks/payments/c2b/validation/:token", darajaWebhookLimiter, darajaC2BValidationHandler)
	app.Post("/webhooks/payments/c2b/confirmation/:token", darajaWebhookLimiter, darajaC2BConfirmationHandler)
	// Legacy /webhooks/mpesa/* aliases kept for backwards compatibility
	app.Post("/webhooks/mpesa/stk/:token", darajaWebhookLimiter, darajaSTKCallbackHandler)
	app.Post("/webhooks/mpesa/ratiba/:token", darajaWebhookLimiter, darajaRatibaCallbackHandler)
	app.Post("/webhooks/mpesa/c2b/validation/:token", darajaWebhookLimiter, darajaC2BValidationHandler)
	app.Post("/webhooks/mpesa/c2b/confirmation/:token", darajaWebhookLimiter, darajaC2BConfirmationHandler)
	app.Post("/webhooks/paystack", darajaWebhookLimiter, paystackWebhookHandler)

	// Platform admin endpoints (strictly read-only views + single billing adjust route)
	registerPlatformRoutes(app)

	// Tenant-scoped API under /t/:tenant/...
	tenant := app.Group("/t/:tenant")
	tenant.Get("/public-config", publicConfigLimiter, getTenantPublicConfigHandler)
	tenant.Post("/chat", chatLimiter, chatHandler)
	tenant.Post("/login", authLimiter, loginHandler)
	tenant.Post("/change-password", jwtMiddleware, changePasswordHandler)
	tenant.Get("/me", jwtMiddleware, tenantUserMiddleware, getTenantMeHandler)
	tenant.Patch("/me/onboarding", jwtMiddleware, tenantUserMiddleware, updateMyOnboardingHandler)
	tenant.Get("/me/google-calendar/status", jwtMiddleware, tenantUserMiddleware, getMyGoogleCalendarStatusHandler)
	tenant.Get("/me/google-calendar/connect", jwtMiddleware, tenantUserMiddleware, startGoogleCalendarOAuthHandler)
	tenant.Post("/me/google-calendar/disconnect", jwtMiddleware, tenantUserMiddleware, disconnectMyGoogleCalendarHandler)
	tenant.Get("/doctors", listDoctors)
	tenant.Get("/branches", listBranchesHandler)
	tenant.Get("/reasons", listReasons)
	tenant.Get("/availability", getAvailability)
	tenant.Post("/webhooks/chatwoot", chatwootWebhookLimiter, chatwootWebhookHandler)
	tenant.Post("/webhooks/chatwoot/:token", chatwootWebhookLimiter, chatwootWebhookHandler)
	tenant.Post("/auth/clerk/sync", clerkSyncLimiter, clerkSyncHandler)

	// Admin and staff endpoints with granular permissions
	admin := tenant.Group("/admin", jwtMiddleware, tenantUserMiddleware, requireBillingActiveWrite)
	admin.Get("/me", getTenantMeHandler)
	admin.Get("/appointments", requirePermission(PermAppointmentsView), listAppointments)
	admin.Get("/appointments/export", requirePermission(PermAppointmentsView), exportAppointmentsCSVHandler)
	admin.Post("/appointments", requirePermission(PermAppointmentsCreate), createAppointment)
	admin.Post("/appointments/confirm", requirePermission(PermAppointmentsConfirm), bulkConfirmAppointmentsHandler)
	admin.Post("/appointments/:id/confirm", requirePermission(PermAppointmentsConfirm), confirmAppointmentHandler)
	admin.Post("/appointments/:id/decline", requirePermission(PermAppointmentsConfirm), declineAppointmentHandler)
	admin.Get("/appointments/:id/notifications", requirePermission(PermAppointmentsView), listAppointmentNotificationsHandler)
	admin.Put("/appointments/:id", updateAppointment)
	admin.Delete("/appointments/:id", requirePermission(PermAppointmentsDelete), deleteAppointment)
	admin.Get("/notifications", requirePermission(PermNotificationsSend), listNotificationsHandler)
	admin.Post("/doctor-unavailability/preview", requirePermission(PermNotificationsSend), previewDoctorUnavailabilityHandler)
	admin.Post("/bulk-notice/preview", requirePermission(PermNotificationsSend), previewBulkNoticeHandler)
	admin.Get("/notification-batches", requirePermission(PermNotificationsSend), listNotificationBatchesHandler)
	admin.Get("/notification-batches/:id", requirePermission(PermNotificationsSend), getNotificationBatchHandler)
	admin.Post("/notification-batches/:id/confirm", requirePermission(PermNotificationsSend), confirmNotificationBatchHandler)
	admin.Post("/notification-batches/:id/cancel", requirePermission(PermNotificationsSend), cancelNotificationBatchHandler)
	admin.Post("/whatsapp/test", requirePermission(PermSettingsManage), testWhatsAppCloudConnectionHandler)
	admin.Get("/notification-templates", requirePermission(PermSettingsManage), listNotificationTemplatesHandler)
	admin.Post("/notification-templates/refresh", requirePermission(PermSettingsManage), refreshAllTenantWhatsAppTemplatesHandler)
	admin.Patch("/notification-templates/:id", requirePermission(PermSettingsManage), updateNotificationTemplateHandler)
	admin.Post("/notification-templates/:id/review", requirePermission(PermSettingsManage), reviewSwahiliTemplateHandler)
	admin.Post("/notification-templates/:id/accept-category", requirePermission(PermSettingsManage), acceptTemplateCategoryMismatchHandler)
	admin.Post("/notification-templates/:id/submit", requirePermission(PermSettingsManage), submitWhatsAppTemplateHandler)
	admin.Post("/notification-templates/:id/refresh", requirePermission(PermSettingsManage), refreshSingleWhatsAppTemplateHandler)
	admin.Get("/patients", requirePermission(PermPatientsView), listPatientsHandler)
	admin.Get("/patients/:id", requirePermission(PermPatientsView), getPatientHandler)
	admin.Post("/patients", requirePermission(PermPatientsManage), createPatientHandler)
	admin.Patch("/patients/:id", requirePermission(PermPatientsManage), patchPatientHandler)
	admin.Get("/patients/:id/records", requirePermission(PermRecordsView), listPatientRecordsHandler)
	admin.Get("/patients/:id/allergies", requirePermission(PermRecordsView), listPatientAllergiesHandler)
	admin.Post("/patients/:id/allergies", requirePermission(PermRecordsWrite), createPatientAllergyHandler)
	admin.Patch("/patients/:id/allergies/:allergyId", requirePermission(PermRecordsWrite), patchPatientAllergyHandler)
	admin.Delete("/patients/:id/allergies/:allergyId", requirePermission(PermRecordsWrite), deletePatientAllergyHandler)
	admin.Get("/patients/:id/prescriptions", requirePermission(PermRecordsView), listPatientPrescriptionsHandler)
	admin.Post("/patients/:id/prescriptions", requirePermission(PermPrescriptionsWrite), createPatientPrescriptionHandler)
	admin.Patch("/patients/:id/prescriptions/:rxId", requirePermission(PermPrescriptionsWrite), patchPatientPrescriptionHandler)
	admin.Get("/visits", requirePermission(PermRecordsView), listVisitsHandler)
	admin.Post("/visits", requirePermission(PermRecordsWrite), createVisitHandler)
	admin.Patch("/visits/:id", requirePermission(PermRecordsWrite), patchVisitHandler)
	admin.Get("/patient-flow", requirePermission(PermFlowView), listPatientFlowHandler)
	admin.Post("/patient-flow", requirePermission(PermFlowManage), createPatientFlowHandler)
	admin.Patch("/patient-flow/:id/move", requirePermission(PermFlowManage), movePatientFlowHandler)
	admin.Get("/patient-flow/:id/events", requirePermission(PermFlowView), listPatientFlowEventsHandler)
	admin.Get("/doctors", requirePermission(PermDoctorsView), listDoctors)
	admin.Post("/doctors", requirePermission(PermDoctorsManage), createDoctor)
	admin.Patch("/doctors/:id", requirePermission(PermDoctorsManage), patchDoctor)
	admin.Get("/doctors/:id/calendar", requirePermission(PermAppointmentsView), getDoctorCalendarHandler)
	admin.Post("/calendar-conflicts/:conflictId/dismiss", requirePermission(PermAppointmentsEdit), dismissCalendarConflictHandler)
	admin.Get("/doctors/:id/time-off", requirePermission(PermDoctorsView), listDoctorTimeOffHandler)
	admin.Post("/doctors/:id/time-off", requirePermission(PermDoctorsManage), createDoctorTimeOffHandler)
	admin.Delete("/doctors/:id/time-off/:offId", requirePermission(PermDoctorsManage), deleteDoctorTimeOffHandler)
	admin.Get("/branches", requirePermission(PermSettingsManage), listBranchesHandler)
	admin.Post("/branches", requirePermission(PermSettingsManage), createBranchHandler)
	admin.Patch("/branches/:id", requirePermission(PermSettingsManage), patchBranchHandler)
	admin.Delete("/branches/:id", requirePermission(PermSettingsManage), deleteBranchHandler)
	admin.Get("/reasons", listReasons)
	admin.Post("/reasons", requirePermission(PermReasonsManage), createReason)
	admin.Patch("/reasons/:id", requirePermission(PermReasonsManage), patchReason)
	admin.Delete("/reasons/:id", requirePermission(PermReasonsManage), deleteReason)
	admin.Get("/settings", requirePermission(PermSettingsManage), getTenantSettingsHandler)
	admin.Patch("/settings", requirePermission(PermSettingsManage), updateTenantSettingsHandler)
	admin.Get("/onboarding", getClinicOnboardingHandler)
	admin.Patch("/onboarding", requirePermission(PermSettingsManage), updateClinicOnboardingHandler)
	admin.Post("/integrations/chatwoot/test", requirePermission(PermSettingsManage), testChatwootConnectionHandler)
	admin.Post("/integrations/chatwoot/webhook-secret/regenerate", requirePermission(PermSettingsManage), regenerateChatwootWebhookSecretHandler)
	admin.Get("/integrations/chatwoot/sessions", requirePermission(PermSettingsManage), listChatwootSessionsHandler)
	admin.Get("/integrations/chatwoot/sessions/:sessionID/messages", requirePermission(PermSettingsManage), listChatwootSessionMessagesHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/reply", requirePermission(PermSettingsManage), replyChatwootSessionHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/read", requirePermission(PermSettingsManage), markChatwootSessionReadHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/resume-ai", requirePermission(PermSettingsManage), resumeChatwootAISessionHandler)
	admin.Post("/integrations/chatwoot/sessions/:sessionID/handover", requirePermission(PermSettingsManage), handoverChatwootSessionHandler)
	admin.Get("/integrations/google-calendar/connect", requirePermission(PermSettingsManage), startGoogleCalendarOAuthHandler)
	admin.Post("/integrations/google-calendar/disconnect", requirePermission(PermSettingsManage), disconnectAdminGoogleCalendarHandler)
	admin.Get("/integrations/google-calendar/summary", requirePermission(PermSettingsManage), getGoogleCalendarSummaryHandler)
	admin.Get("/analytics/summary", requirePermission(PermAppointmentsView), getTenantAnalyticsSummaryHandler)

	// Billing & booking credits endpoints
	billing := admin.Group("/billing")
	billing.Get("/", requirePermission(PermBillingView), getTenantBillingHandler)
	billing.Get("/catalog", requirePermission(PermBillingView), getBillingCatalogHandler)
	billing.Get("/payments", requirePermission(PermBillingView), listTenantPaymentsHandler)
	billing.Get("/payments/:id", requirePermission(PermBillingView), getTenantPaymentStatusHandler)
	billing.Get("/invoices", requirePermission(PermBillingView), listTenantInvoicesHandler)
	billing.Post("/alerts/:id/dismiss", requirePermission(PermBillingView), dismissBillingAlertHandler)
	billing.Post("/checkout/mpesa", requirePermission(PermBillingManage), initiateMpesaCheckoutHandler)
	billing.Post("/checkout/paystack", requirePermission(PermBillingManage), initiatePaystackCheckoutHandler)
	billing.Get("/paystack/verify", requirePermission(PermBillingView), verifyPaystackTransactionHandler)
	billing.Post("/subscriptions/cancel", requirePermission(PermBillingManage), cancelTenantSubscriptionHandler)
	billing.Post("/renew-now", requirePermission(PermBillingManage), renewNowHandler)
	billing.Post("/interval", requirePermission(PermBillingManage), switchBillingIntervalHandler)
	billing.Post("/price-notice/dismiss", requirePermission(PermBillingView), dismissPriceChangeNoticeHandler)
	billing.Get("/subscriptions/manage-link", requirePermission(PermBillingManage), getPaystackManageLinkHandler)
	billing.Post("/ratiba", requirePermission(PermBillingManage), initiateDarajaRatibaHandler)
	billing.Post("/c2b/register", requirePermission(PermBillingManage), registerDarajaC2BHandler)

	// Start background reminder, pending-expiry, notification dispatch, template status sync & daily billing schedulers
	startAppointmentReminderWorker()
	startPendingExpiryWorker()
	startNotificationWorker()
	startWhatsAppTemplateSyncWorker()
	startCalendarConflictWorker()
	startDailyBillingWorker()
	startTelemetryFlushWorker()
	startMetricsRollupWorker()

	// Tenant admin user management endpoints (tenant_admin role strictly required)
	admin.Get("/permissions", tenantAdminMiddleware, listPermissionsHandler)
	admin.Get("/users", tenantAdminMiddleware, listTenantUsersHandler)
	admin.Post("/users", tenantAdminMiddleware, createTenantUserHandler)
	admin.Patch("/users/:id/permissions", tenantAdminMiddleware, updateUserPermissionsHandler)
	admin.Patch("/users/:id/visibility", tenantAdminMiddleware, updateUserVisibilityHandler)
	admin.Patch("/users/:id/status", tenantAdminMiddleware, updateUserStatusHandler)
	admin.Post("/users/:id/reset-password", tenantAdminMiddleware, resetUserPasswordHandler)
	admin.Post("/notices/clinical-access/dismiss", tenantAdminMiddleware, dismissClinicalAccessNoticeHandler)
	admin.Get("/audit", tenantAdminMiddleware, listTenantAuditLogs)

	// Graceful shutdown handling
	go func() {
		log.Printf("[startup] Listening on :%s", port)
		if err := app.Listen(":" + port); err != nil {
			log.Fatalf("[fatal] server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("[shutdown] Gracefully shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := app.ShutdownWithContext(ctx); err != nil {
		log.Printf("[error] Shutdown failed: %v", err)
	}
	log.Println("[shutdown] Server stopped.")
}

// registerPlatformRoutes mounts the platform admin group (GET-only except pricebook, single billing adjust, and /platform/crm/*).
func registerPlatformRoutes(app *fiber.App) {
	platform := app.Group("/platform", jwtMiddleware, platformAdminMiddleware)
	platform.Get("/tenants", listPlatformTenants)
	platform.Get("/companies", listPlatformTenants)
	platform.Get("/users", listPlatformUsers)
	platform.Get("/doctors", listPlatformDoctors)
	platform.Get("/appointments", listPlatformAppointments)
	platform.Get("/audit", listPlatformAuditLogs)
	platform.Get("/billing/tenants", listPlatformBillingTenantsHandler)
	platform.Get("/billing/plans", listPlatformBillingPlansHandler)
	platform.Get("/billing/payments", listPlatformBillingPaymentsHandler)
	platform.Get("/billing/unallocated", listPlatformUnallocatedPaymentsHandler)
	platform.Get("/billing/metrics", getPlatformBillingMetricsHandler)
	platform.Get("/billing/metrics/export", exportPlatformBillingMetricsCSVHandler)
	platform.Post("/billing/tenants/:id/adjust", platformBillingAdjustHandler)
	platform.Get("/pricebook", getPlatformPriceBookHandler)
	platform.Post("/pricebook", createPlatformPriceBookHandler)
	platform.Get("/security/chatwoot-unsigned", listPlatformChatwootUnsignedHandler)

	// Script 6 PR3 Platform Metrics (strictly GET-only)
	platform.Get("/metrics/overview", getPlatformMetricsOverviewHandler)
	platform.Get("/metrics/revenue", getPlatformMetricsRevenueHandler)
	platform.Get("/metrics/usage", getPlatformMetricsUsageHandler)
	platform.Get("/metrics/health", getPlatformMetricsHealthHandler)
	platform.Get("/metrics/signups", getPlatformMetricsSignupsHandler)
	platform.Get("/metrics/alerts", getPlatformMetricsAlertsHandler)

	// Script 6 PR3 Platform CRM (writes strictly limited to CRM tables)
	crm := platform.Group("/crm")
	crm.Get("/accounts", listPlatformCRMAccountsHandler)
	crm.Get("/accounts/:id", getPlatformCRMAccountHandler)
	crm.Patch("/accounts/:id", patchPlatformCRMAccountHandler)
	crm.Get("/pipeline", getPlatformCRMPipelineHandler)
	crm.Get("/tasks", listPlatformCRMTasksHandler)
	crm.Post("/tasks", createPlatformCRMTaskHandler)
	crm.Patch("/tasks/:id", patchPlatformCRMTaskHandler)
	crm.Post("/leads", createPlatformCRMLeadHandler)
	crm.Post("/contacts", createPlatformCRMContactHandler)
	crm.Patch("/contacts/:id", patchPlatformCRMContactHandler)
	crm.Post("/notes", createPlatformCRMNoteHandler)
	crm.Post("/activities", createPlatformCRMActivityHandler)
	crm.Get("/filters", listPlatformCRMSavedFiltersHandler)
	crm.Post("/filters", createPlatformCRMSavedFilterHandler)
	crm.Delete("/filters/:id", deletePlatformCRMSavedFilterHandler)
}

// getEnv returns env variable or fallback
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
