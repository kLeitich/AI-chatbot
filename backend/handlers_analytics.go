package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

type DoctorWorkloadStat struct {
	DoctorID   uint   `json:"doctor_id"`
	Name       string `json:"name"`
	Specialty  string `json:"specialty"`
	TotalCount int    `json:"count"`
	DoneCount  int    `json:"done"`
}

type BookingSourceStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Pct   int    `json:"pct"`
	Color string `json:"color"`
}

func getTenantAnalyticsSummaryHandler(c *fiber.Ctx) error {
	tenantID, ok := c.Locals("tenant_id").(uint)
	if !ok || tenantID == 0 {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, "tenant not found in token")
	}

	rangeParam := strings.ToLower(strings.TrimSpace(c.Query("range")))
	days := 30
	switch rangeParam {
	case "7d":
		days = 7
		rangeParam = "7d"
	case "90d":
		days = 90
		rangeParam = "90d"
	default:
		days = 30
		rangeParam = "30d"
	}

	now := time.Now()
	startDate := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")

	var allAppts []Appointment
	if err := db.Where("tenant_id = ?", tenantID).Find(&allAppts).Error; err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to aggregate appointments")
	}

	var doctors []Doctor
	_ = db.Where("tenant_id = ? AND active = ?", tenantID, true).Find(&doctors).Error

	var patientCount int64
	_ = db.Model(&Patient{}).Where("tenant_id = ?", tenantID).Count(&patientCount).Error

	var sessionCount int64
	_ = db.Model(&ChatSession{}).Where("tenant_id = ?", tenantID).Count(&sessionCount).Error

	rangeAppts := make([]Appointment, 0, len(allAppts))
	for _, a := range allAppts {
		if a.Date >= startDate {
			rangeAppts = append(rangeAppts, a)
		}
	}

	total := len(rangeAppts)
	var completed, confirmed, checkedIn, inProgress, cancelled, noShow, pending int
	var whatsappCount, portalCount, deskCount int

	for _, a := range rangeAppts {
		switch a.Status {
		case StatusCompleted:
			completed++
		case StatusConfirmed:
			confirmed++
		case StatusCheckedIn:
			checkedIn++
		case StatusInProgress:
			inProgress++
		case StatusCancelled:
			cancelled++
		case StatusNoShow:
			noShow++
		default:
			pending++
		}

		src := ""
		if a.Source != nil {
			src = strings.ToLower(strings.TrimSpace(*a.Source))
		}
		switch {
		case strings.Contains(src, "whatsapp") || strings.Contains(src, "chat") || strings.Contains(src, "ai"):
			whatsappCount++
		case strings.Contains(src, "web") || strings.Contains(src, "portal") || strings.Contains(src, "widget") || strings.Contains(src, "embed"):
			portalCount++
		default:
			deskCount++
		}
	}

	completionRate := 0
	if total > 0 {
		completionRate = int(math.Round(float64(completed+confirmed+checkedIn+inProgress) / float64(total) * 100))
	}

	aiConversionRate := 0
	if sessionCount > 0 {
		aiConversionRate = int(math.Min(100, math.Round(float64(whatsappCount)/float64(sessionCount)*100)))
	}

	// Build 6 or 7 clean chart buckets across the horizon
	bucketCount := 6
	if days == 7 {
		bucketCount = 7
	}
	bucketSpan := int(math.Max(1, math.Ceil(float64(days)/float64(bucketCount))))
	labels := make([]string, bucketCount)
	totalSeries := make([]int, bucketCount)
	completedSeries := make([]int, bucketCount)

	for i := 0; i < bucketCount; i++ {
		bStart := now.AddDate(0, 0, -(days-1)+i*bucketSpan)
		bEnd := bStart.AddDate(0, 0, bucketSpan-1)
		if bEnd.After(now) {
			bEnd = now
		}
		if days == 7 {
			labels[i] = bStart.Format("Mon")
		} else {
			labels[i] = fmt.Sprintf("%s", bStart.Format("Jan 02"))
		}
		startISO := bStart.Format("2006-01-02")
		endISO := bEnd.Format("2006-01-02")
		for _, a := range rangeAppts {
			if a.Date >= startISO && a.Date <= endISO {
				totalSeries[i]++
				if a.Status == StatusCompleted || a.Status == StatusConfirmed {
					completedSeries[i]++
				}
			}
		}
	}

	sourceStats := make([]BookingSourceStat, 0, 3)
	if total > 0 {
		waPct := int(math.Round(float64(whatsappCount) / float64(total) * 100))
		webPct := int(math.Round(float64(portalCount) / float64(total) * 100))
		deskPct := 100 - waPct - webPct
		if deskPct < 0 {
			deskPct = 0
		}
		sourceStats = append(sourceStats,
			BookingSourceStat{Name: "WhatsApp AI", Count: whatsappCount, Pct: waPct, Color: "#304BFF"},
			BookingSourceStat{Name: "Web Portal / Widget", Count: portalCount, Pct: webPct, Color: "#D6FF3D"},
			BookingSourceStat{Name: "Walk-in / Desk", Count: deskCount, Pct: deskPct, Color: "#171923"},
		)
	}

	docStats := make([]DoctorWorkloadStat, 0, len(doctors))
	for _, doc := range doctors {
		var dTotal, dDone int
		for _, a := range rangeAppts {
			if strings.EqualFold(strings.TrimSpace(a.Doctor), strings.TrimSpace(doc.Name)) ||
				(a.DoctorID != nil && *a.DoctorID == doc.ID) {
				dTotal++
				if a.Status == StatusCompleted || a.Status == StatusConfirmed {
					dDone++
				}
			}
		}
		docStats = append(docStats, DoctorWorkloadStat{
			DoctorID:   doc.ID,
			Name:       doc.Name,
			Specialty:  doc.Specialty,
			TotalCount: dTotal,
			DoneCount:  dDone,
		})
	}

	return c.JSON(fiber.Map{
		"range":              rangeParam,
		"total":              total,
		"completed":          completed,
		"confirmed":          confirmed,
		"checked_in":         checkedIn,
		"in_progress":        inProgress,
		"pending":            pending,
		"cancelled":          cancelled,
		"no_show":            noShow,
		"completion_rate":    completionRate,
		"ai_conversion_rate": aiConversionRate,
		"patient_count":      patientCount,
		"session_count":      sessionCount,
		"labels":             labels,
		"total_series":       totalSeries,
		"completed_series":   completedSeries,
		"booking_sources":    sourceStats,
		"doctor_workload":    docStats,
	})
}
