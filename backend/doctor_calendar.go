package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type GoogleBusyBlock struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type googleBusyCacheEntry struct {
	Blocks    []GoogleBusyBlock
	ErrMsg    string
	ExpiresAt time.Time
}

var (
	googleBusyCacheMu sync.RWMutex
	googleBusyCache   = make(map[string]googleBusyCacheEntry)
	googleBusyCacheTTL = 60 * time.Second
)

func resetGoogleBusyCache() {
	googleBusyCacheMu.Lock()
	googleBusyCache = make(map[string]googleBusyCacheEntry)
	googleBusyCacheMu.Unlock()
}

type DoctorCalendarConflictDTO struct {
	ID            uint      `json:"id"`
	AppointmentID uint      `json:"appointment_id"`
	DoctorID      uint      `json:"doctor_id"`
	PatientName   string    `json:"patient_name"`
	Date          string    `json:"date"`
	Time          string    `json:"time"`
	ApptStatus    string    `json:"appointment_status"`
	Start         string    `json:"start"`
	End           string    `json:"end"`
	Status        string    `json:"status"`
	DetectedAt    time.Time `json:"detected_at"`
}

func resolveDoctorGoogleTargets(tenant Tenant, doc Doctor) []calendarSyncTarget {
	cid, csec := resolveGoogleOAuthAppCreds(tenant)
	var targets []calendarSyncTarget
	addTarget := func(kind, calID, tok string) {
		if strings.TrimSpace(tok) == "" {
			return
		}
		if strings.TrimSpace(calID) == "" {
			calID = "primary"
		}
		for _, ex := range targets {
			if ex.CalendarID == calID && ex.RefreshToken == tok {
				return
			}
		}
		targets = append(targets, calendarSyncTarget{
			Kind:         kind,
			CalendarID:   calID,
			ClientID:     cid,
			ClientSecret: csec,
			RefreshToken: tok,
		})
	}

	// Doctor's direct or linked user's calendar
	if calID, tok, ok := findDoctorCalendarCredentials(tenant, &Appointment{
		TenantID: tenant.ID,
		DoctorID: &doc.ID,
		Doctor:   doc.Name,
	}, doc.Name); ok {
		addTarget("doctor", calID, tok)
	}

	// Clinic calendar when enabled
	if tenant.GoogleCalendarEnabled {
		clinicCal := strings.TrimSpace(tenant.GoogleCalendarID)
		if clinicCal == "" {
			clinicCal = getEnv("GOOGLE_CALENDAR_ID", "primary")
		}
		clinicTok := strings.TrimSpace(decryptSecretOrPlaintext(tenant.GoogleCalendarToken))
		if clinicTok == "" {
			clinicTok = strings.TrimSpace(os.Getenv("GOOGLE_CALENDAR_REFRESH_TOKEN"))
		}
		addTarget("clinic", clinicCal, clinicTok)
	}

	return targets
}

func queryFreeBusyIntervalsForTarget(tgt calendarSyncTarget, timeMin, timeMax string) ([]GoogleBusyBlock, error) {
	accessToken, err := getGoogleAccessToken(tgt.ClientID, tgt.ClientSecret, tgt.RefreshToken)
	if err != nil {
		return nil, err
	}

	fbReq := GoogleFreeBusyRequest{
		TimeMin: timeMin,
		TimeMax: timeMax,
		Items:   []GoogleFreeBusyRequestItem{{ID: tgt.CalendarID}},
	}
	reqBody, _ := json.Marshal(fbReq)

	req, err := http.NewRequest("POST", strings.TrimRight(googleCalendarAPIBase, "/")+"/freeBusy", bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("google freeBusy HTTP %d", resp.StatusCode)
	}

	var fbResp GoogleFreeBusyResponse
	if err := json.NewDecoder(resp.Body).Decode(&fbResp); err != nil {
		return nil, err
	}

	var blocks []GoogleBusyBlock
	if calData, exists := fbResp.Calendars[tgt.CalendarID]; exists {
		for _, b := range calData.Busy {
			if strings.TrimSpace(b.Start) != "" && strings.TrimSpace(b.End) != "" {
				blocks = append(blocks, GoogleBusyBlock{Start: b.Start, End: b.End})
			}
		}
	}
	return blocks, nil
}

func queryDoctorGoogleBusyIntervalsCached(tenant Tenant, doc Doctor, fromDate, toDate string, loc *time.Location) ([]GoogleBusyBlock, string) {
	targets := resolveDoctorGoogleTargets(tenant, doc)
	if len(targets) == 0 {
		return []GoogleBusyBlock{}, ""
	}

	cacheKey := fmt.Sprintf("%d:%d:%s:%s", tenant.ID, doc.ID, fromDate, toDate)
	now := time.Now().UTC()
	googleBusyCacheMu.RLock()
	cached, hit := googleBusyCache[cacheKey]
	googleBusyCacheMu.RUnlock()
	if hit && now.Before(cached.ExpiresAt) {
		return cached.Blocks, cached.ErrMsg
	}

	startDay, err1 := time.ParseInLocation("2006-01-02", fromDate, loc)
	endDay, err2 := time.ParseInLocation("2006-01-02", toDate, loc)
	if err1 != nil || err2 != nil {
		return []GoogleBusyBlock{}, "invalid calendar date range"
	}
	timeMin := startDay.Format(time.RFC3339)
	timeMax := endDay.Add(24 * time.Hour).Format(time.RFC3339)

	seen := make(map[string]bool)
	blocks := make([]GoogleBusyBlock, 0)
	var firstErr error

	for _, tgt := range targets {
		res, err := queryFreeBusyIntervalsForTarget(tgt, timeMin, timeMax)
		if err != nil {
			log.Printf("[GCAL BUSY] Failed querying FreeBusy for tenant=%d doctor=%d kind=%s: %v", tenant.ID, doc.ID, tgt.Kind, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, b := range res {
			k := b.Start + "|" + b.End
			if !seen[k] {
				seen[k] = true
				blocks = append(blocks, b)
			}
		}
	}

	sort.Slice(blocks, func(i, j int) bool {
		return blocks[i].Start < blocks[j].Start
	})

	errMsg := ""
	if firstErr != nil {
		errMsg = "Google Calendar busy times could not be loaded right now; local clinic bookings and time off are shown."
	}

	// Only cache successful responses for 60s so temporary errors can recover cleanly on retry,
	// or cache briefly? Wait: caching valid results for 60s reduces FreeBusy API calls.
	if firstErr == nil {
		googleBusyCacheMu.Lock()
		googleBusyCache[cacheKey] = googleBusyCacheEntry{
			Blocks:    blocks,
			ErrMsg:    errMsg,
			ExpiresAt: now.Add(googleBusyCacheTTL),
		}
		googleBusyCacheMu.Unlock()
	}

	return blocks, errMsg
}

type googleEventsListItem struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Transparency string `json:"transparency"`
	Start        struct {
		DateTime string `json:"dateTime"`
		Date     string `json:"date"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime"`
		Date     string `json:"date"`
	} `json:"end"`
	ExtendedProperties *GoogleCalendarExtendedProperties `json:"extendedProperties,omitempty"`
}

func parseGoogleEventInterval(ev googleEventsListItem, loc *time.Location) (time.Time, time.Time, bool) {
	if ev.Start.DateTime != "" && ev.End.DateTime != "" {
		s, err1 := time.Parse(time.RFC3339, ev.Start.DateTime)
		e, err2 := time.Parse(time.RFC3339, ev.End.DateTime)
		if err1 == nil && err2 == nil && e.After(s) {
			return s, e, true
		}
	}
	if ev.Start.Date != "" && ev.End.Date != "" {
		s, err1 := time.ParseInLocation("2006-01-02", ev.Start.Date, loc)
		e, err2 := time.ParseInLocation("2006-01-02", ev.End.Date, loc)
		if err1 == nil && err2 == nil && e.After(s) {
			return s, e, true
		}
	}
	return time.Time{}, time.Time{}, false
}

func fetchExternalGoogleBusyEventsForTarget(tgt calendarSyncTarget, timeMin, timeMax string, loc *time.Location, knownBookaEventIDs map[string]bool) ([]struct {
	Start time.Time
	End   time.Time
}, error) {
	accessToken, err := getGoogleAccessToken(tgt.ClientID, tgt.ClientSecret, tgt.RefreshToken)
	if err != nil {
		return nil, err
	}

	q := url.Values{}
	q.Set("timeMin", timeMin)
	q.Set("timeMax", timeMax)
	q.Set("singleEvents", "true")
	q.Set("maxResults", "250")
	apiURL := fmt.Sprintf("%s/calendars/%s/events?%s",
		strings.TrimRight(googleCalendarAPIBase, "/"), url.PathEscape(tgt.CalendarID), q.Encode())

	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := gcalendarHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("google events list HTTP %d", resp.StatusCode)
	}

	var listResp struct {
		Items []googleEventsListItem `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err != nil {
		return nil, err
	}

	var out []struct {
		Start time.Time
		End   time.Time
	}
	for _, ev := range listResp.Items {
		if strings.EqualFold(ev.Status, "cancelled") || strings.EqualFold(ev.Transparency, "transparent") {
			continue
		}
		// Never treat Booka-created events as external conflicts.
		if ev.ExtendedProperties != nil && strings.TrimSpace(ev.ExtendedProperties.Private["booka_appointment_id"]) != "" {
			continue
		}
		if ev.ID != "" && knownBookaEventIDs[ev.ID] {
			continue
		}
		s, e, ok := parseGoogleEventInterval(ev, loc)
		if !ok {
			continue
		}
		out = append(out, struct {
			Start time.Time
			End   time.Time
		}{Start: s, End: e})
	}
	return out, nil
}

// detectDoctorCalendarConflicts inspects Google Events.list excluding Booka's own events and records overlaps as open CalendarConflict rows.
func detectDoctorCalendarConflicts(tenant Tenant, doc Doctor, fromDate, toDate string, loc *time.Location) error {
	targets := resolveDoctorGoogleTargets(tenant, doc)
	if len(targets) == 0 || db == nil {
		return nil
	}

	startDay, err1 := time.ParseInLocation("2006-01-02", fromDate, loc)
	endDay, err2 := time.ParseInLocation("2006-01-02", toDate, loc)
	if err1 != nil || err2 != nil {
		return fmt.Errorf("invalid date window")
	}
	timeMin := startDay.Format(time.RFC3339)
	timeMax := endDay.Add(24 * time.Hour).Format(time.RFC3339)

	var appts []Appointment
	if err := db.Where("tenant_id = ? AND (doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?))) AND date >= ? AND date <= ? AND status IN ?",
		tenant.ID, doc.ID, doc.Name, fromDate, toDate, []string{StatusPending, StatusConfirmed}).
		Find(&appts).Error; err != nil {
		return err
	}
	if len(appts) == 0 {
		return nil
	}

	knownBookaIDs := make(map[string]bool)
	for _, ap := range appts {
		if ap.GoogleEventID != "" {
			knownBookaIDs[ap.GoogleEventID] = true
		}
		if ap.ClinicGoogleEventID != "" {
			knownBookaIDs[ap.ClinicGoogleEventID] = true
		}
		if ap.DoctorGoogleEventID != "" {
			knownBookaIDs[ap.DoctorGoogleEventID] = true
		}
	}

	slotDur := 30 * time.Minute
	if doc.SlotMinutes > 0 {
		slotDur = time.Duration(doc.SlotMinutes) * time.Minute
	}

	var firstErr error
	now := time.Now().UTC()

	for _, tgt := range targets {
		extEvents, err := fetchExternalGoogleBusyEventsForTarget(tgt, timeMin, timeMax, loc, knownBookaIDs)
		if err != nil {
			log.Printf("[GCAL CONFLICT] Events.list error tenant=%d doctor=%d kind=%s: %v", tenant.ID, doc.ID, tgt.Kind, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		for _, ev := range extEvents {
			evStartStr := ev.Start.In(loc).Format(time.RFC3339)
			evEndStr := ev.End.In(loc).Format(time.RFC3339)
			for _, ap := range appts {
				apStart, err := time.ParseInLocation("2006-01-02T15:04:05", fmt.Sprintf("%sT%s:00", ap.Date, ap.Time), loc)
				if err != nil {
					continue
				}
				apEnd := apStart.Add(slotDur)
				if ev.Start.Before(apEnd) && ev.End.After(apStart) {
					var existingCount int64
					db.Model(&CalendarConflict{}).
						Where("tenant_id = ? AND appointment_id = ? AND start = ? AND end = ?", tenant.ID, ap.ID, evStartStr, evEndStr).
						Count(&existingCount)
					if existingCount == 0 {
						conflict := CalendarConflict{
							TenantID:      tenant.ID,
							AppointmentID: ap.ID,
							DoctorID:      doc.ID,
							Start:         evStartStr,
							End:           evEndStr,
							Status:        "open",
							DetectedAt:    now,
						}
						_ = db.Create(&conflict).Error
					}
				}
			}
		}
	}
	return firstErr
}

func runNightlyCalendarConflictScan() {
	if db == nil {
		return
	}
	started := time.Now().UTC()
	var tenants []Tenant
	if err := db.Find(&tenants).Error; err != nil {
		RecordJobRun("calendar_conflict_scan", started, time.Now().UTC(), "error", "TENANTS_QUERY_ERROR", 0)
		return
	}
	loc := getAppLocation()
	fromDate := nowInAppLocation().Format("2006-01-02")
	toDate := nowInAppLocation().AddDate(0, 0, 13).Format("2006-01-02")

	scanned := 0
	for _, t := range tenants {
		var docs []Doctor
		if err := db.Where("tenant_id = ? AND active = ?", t.ID, true).Find(&docs).Error; err != nil {
			continue
		}
		for _, doc := range docs {
			if len(resolveDoctorGoogleTargets(t, doc)) == 0 {
				continue
			}
			_ = detectDoctorCalendarConflicts(t, doc, fromDate, toDate, loc)
			scanned++
		}
	}
	RecordJobRun("calendar_conflict_scan", started, time.Now().UTC(), "ok", "", scanned)
}

func acquireNightlyConflictScanLock() bool {
	if db == nil {
		return false
	}
	nowUTC := time.Now().UTC()
	dayStr := nowInAppLocation().Format("2006-01-02")
	hostname, _ := os.Hostname()
	acquired := false
	_ = db.Transaction(func(tx *gorm.DB) error {
		var lock JobLock
		err := tx.Where("name = ?", "nightly_calendar_conflict_scan").First(&lock).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			lock = JobLock{
				Name:        "nightly_calendar_conflict_scan",
				LastRunDate: dayStr,
				LockedUntil: nowUTC.Add(5 * time.Minute),
				LockedBy:    hostname,
			}
			if cErr := tx.Create(&lock).Error; cErr == nil {
				acquired = true
			}
			return nil
		}
		if err != nil || lock.LastRunDate == dayStr || lock.LockedUntil.After(nowUTC) {
			return nil
		}
		res := tx.Model(&JobLock{}).
			Where("name = ? AND (last_run_date <> ? OR last_run_date IS NULL) AND locked_until <= ?",
				"nightly_calendar_conflict_scan", dayStr, nowUTC).
			Updates(map[string]interface{}{
				"last_run_date": dayStr,
				"locked_until":  nowUTC.Add(5 * time.Minute),
				"locked_by":     hostname,
			})
		if res.Error == nil && res.RowsAffected == 1 {
			acquired = true
		}
		return nil
	})
	return acquired
}

func startCalendarConflictWorker() {
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			if acquireNightlyConflictScanLock() {
				runNightlyCalendarConflictScan()
			}
			<-ticker.C
		}
	}()
}

// getDoctorCalendarHandler handles GET /t/:tenant/admin/doctors/:id/calendar?from=&to=
func getDoctorCalendarHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	docIDParam, err := strconv.Atoi(c.Params("id"))
	if err != nil || docIDParam <= 0 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "invalid doctor id")
	}

	var tenant Tenant
	if err := db.First(&tenant, tenantID).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "clinic not found")
	}

	var doc Doctor
	if err := db.Where("id = ? AND tenant_id = ?", docIDParam, tenantID).First(&doc).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "doctor not found")
	}

	restricted, scopedDocID, matchNames := resolveUserAppointmentScope(c, tenantID)
	if restricted {
		allowed := scopedDocID > 0 && scopedDocID == doc.ID
		if !allowed {
			docNameLower := strings.ToLower(strings.TrimSpace(doc.Name))
			for _, nm := range matchNames {
				if nm == docNameLower {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: you can only view your own doctor calendar")
		}
	}

	loc := getAppLocation()
	today := nowInAppLocation()
	fromStr := strings.TrimSpace(c.Query("from"))
	toStr := strings.TrimSpace(c.Query("to"))
	if fromStr == "" {
		fromStr = today.Format("2006-01-02")
	}
	if toStr == "" {
		toStr = today.AddDate(0, 0, 6).Format("2006-01-02")
	}

	fromDay, err1 := time.ParseInLocation("2006-01-02", fromStr, loc)
	toDay, err2 := time.ParseInLocation("2006-01-02", toStr, loc)
	if err1 != nil || err2 != nil {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "from and to must be YYYY-MM-DD dates")
	}
	if toDay.Before(fromDay) {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "to date cannot be before from date")
	}
	daysSpan := int(toDay.Sub(fromDay) / (24 * time.Hour))
	if daysSpan > 14 {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "calendar range cannot exceed 14 days")
	}

	var appts []Appointment
	_ = db.Where("tenant_id = ? AND (doctor_id = ? OR LOWER(TRIM(doctor)) = LOWER(TRIM(?))) AND date >= ? AND date <= ? AND status <> ?",
		tenantID, doc.ID, doc.Name, fromStr, toStr, StatusCancelled).
		Order("date ASC, time ASC").Find(&appts).Error

	var timeOffs []DoctorTimeOff
	_ = db.Where("tenant_id = ? AND doctor_id = ? AND date >= ? AND date <= ?",
		tenantID, doc.ID, fromStr, toStr).
		Order("date ASC").Find(&timeOffs).Error

	googleBusy, googleBusyErr := queryDoctorGoogleBusyIntervalsCached(tenant, doc, fromStr, toStr, loc)
	if conflictErr := detectDoctorCalendarConflicts(tenant, doc, fromStr, toStr, loc); conflictErr != nil && googleBusyErr == "" {
		googleBusyErr = "Google Calendar conflict check encountered an error; local schedule is shown."
	}

	var rawConflicts []CalendarConflict
	_ = db.Where("tenant_id = ? AND doctor_id = ? AND status = ?", tenantID, doc.ID, "open").
		Order("start ASC").Find(&rawConflicts).Error

	apptMap := make(map[uint]Appointment)
	var apptIDs []uint
	for _, ap := range appts {
		apptMap[ap.ID] = ap
	}
	for _, cf := range rawConflicts {
		if _, ok := apptMap[cf.AppointmentID]; !ok {
			apptIDs = append(apptIDs, cf.AppointmentID)
		}
	}
	if len(apptIDs) > 0 {
		var extra []Appointment
		_ = db.Where("tenant_id = ? AND id IN ?", tenantID, apptIDs).Find(&extra).Error
		for _, ap := range extra {
			apptMap[ap.ID] = ap
		}
	}

	conflicts := make([]DoctorCalendarConflictDTO, 0, len(rawConflicts))
	for _, cf := range rawConflicts {
		ap, ok := apptMap[cf.AppointmentID]
		if !ok || ap.Status == StatusCancelled {
			continue
		}
		if ap.Date < fromStr || ap.Date > toStr {
			continue
		}
		conflicts = append(conflicts, DoctorCalendarConflictDTO{
			ID:            cf.ID,
			AppointmentID: cf.AppointmentID,
			DoctorID:      cf.DoctorID,
			PatientName:   ap.PatientName,
			Date:          ap.Date,
			Time:          ap.Time,
			ApptStatus:    ap.Status,
			Start:         cf.Start,
			End:           cf.End,
			Status:        cf.Status,
			DetectedAt:    cf.DetectedAt,
		})
	}

	return c.JSON(fiber.Map{
		"doctor":            doc,
		"from":              fromStr,
		"to":                toStr,
		"appointments":      appts,
		"time_off":          timeOffs,
		"google_busy":       googleBusy,
		"google_busy_error": googleBusyErr,
		"conflicts":         conflicts,
	})
}

func dismissCalendarConflictHandler(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(uint)
	userID, _ := c.Locals("user_id").(uint)
	role, _ := c.Locals("role").(string)
	conflictID := c.Params("conflictId")

	var cf CalendarConflict
	if err := db.Where("id = ? AND tenant_id = ?", conflictID, tenantID).First(&cf).Error; err != nil {
		return sendError(c, fiber.StatusNotFound, ErrCodeNotFound, "calendar conflict not found")
	}

	var ap Appointment
	if err := db.Where("id = ? AND tenant_id = ?", cf.AppointmentID, tenantID).First(&ap).Error; err == nil {
		if !canAccessScopedAppointment(c, tenantID, &ap) {
			return sendError(c, fiber.StatusForbidden, ErrCodePermissionDenied, "calendar scope restriction: cannot dismiss conflicts outside your schedule")
		}
	}

	now := time.Now().UTC()
	uid := userID
	cf.Status = "dismissed"
	cf.DismissedByUserID = &uid
	cf.DismissedAt = &now
	if err := db.Save(&cf).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to dismiss conflict")
	}
	recordAuditLog(userID, role, tenantID, "dismiss_calendar_conflict", "calendar_conflict", cf.ID, c.IP())
	return c.JSON(cf)
}
