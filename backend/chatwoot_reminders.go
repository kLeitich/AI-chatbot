package main

import (
	"fmt"
	"log"
	"time"
)

// startAppointmentReminderWorker runs periodically in the background to dispatch upcoming WhatsApp appointment reminders
func startAppointmentReminderWorker() {
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()

		for {
			processPendingAppointmentReminders()
			<-ticker.C
		}
	}()
}

// processPendingAppointmentReminders checks upcoming appointments and dispatches 24h and 3h WhatsApp reminders
func processPendingAppointmentReminders() {
	if db == nil {
		return
	}

	loc := getAppLocation()
	now := time.Now().In(loc)

	var appts []Appointment
	if err := db.Where("status IN (?, ?) AND chatwoot_conversation_id IS NOT NULL AND (reminder_24h_sent = ? OR reminder_3h_sent = ?)",
		StatusPending, StatusConfirmed, false, false).Find(&appts).Error; err != nil {
		return
	}

	for _, ap := range appts {
		appTime, err := time.ParseInLocation("2006-01-02 15:04", ap.Date+" "+ap.Time, loc)
		if err != nil {
			continue
		}

		diff := appTime.Sub(now)
		if diff <= 0 {
			continue // Already in the past
		}

		var tenant Tenant
		if err := db.First(&tenant, ap.TenantID).Error; err != nil || !tenant.ChatwootEnabled {
			continue
		}
		if isTenantNotificationBillingSuspended(tenant.ID) {
			continue
		}

		// 3-hour reminder window (between 0 and 3.5 hours before)
		if !ap.Reminder3hSent && diff <= 3*time.Hour+30*time.Minute {
			msg := fmt.Sprintf("⏰ Reminder from %s: Your appointment with %s is in about %d minutes/hours today at %s (%s). Please arrive 10 minutes early.",
				tenant.Name, ap.Doctor, int(diff.Hours()), ap.Time, ap.Date)
			n := notifyAppointmentEvent(tenant, &ap, EventAppointmentReminder3h, NotificationParams{
				CustomBody:     msg,
				IdempotencyKey: fmt.Sprintf("appt:%d:reminder_3h", ap.ID),
				ForceUrgent:    true,
			})
			if n != nil && n.Status != NotifStatusOptedOut && n.Status != NotifStatusSkippedBilling {
				db.Model(&Appointment{}).Where("id = ?", ap.ID).Updates(map[string]interface{}{
					"reminder_3h_sent":  true,
					"reminder_24h_sent": true,
				})
				log.Printf("[REMINDER] Enqueued 3h reminder via notification service appointment_id=%d notif_id=%d", ap.ID, n.ID)
			}
			continue
		}

		// 24-hour reminder window (between 20 and 24.5 hours before)
		if !ap.Reminder24hSent && diff <= 24*time.Hour+30*time.Minute && diff > 20*time.Hour {
			msg := fmt.Sprintf("📅 Appointment Reminder from %s: You have an upcoming visit with %s tomorrow on %s at %s. Reply here if you need to reschedule or cancel.",
				tenant.Name, ap.Doctor, ap.Date, ap.Time)
			n := notifyAppointmentEvent(tenant, &ap, EventAppointmentReminder24h, NotificationParams{
				CustomBody:     msg,
				IdempotencyKey: fmt.Sprintf("appt:%d:reminder_24h", ap.ID),
			})
			if n != nil && n.Status != NotifStatusOptedOut && n.Status != NotifStatusSkippedBilling {
				db.Model(&Appointment{}).Where("id = ?", ap.ID).Update("reminder_24h_sent", true)
				log.Printf("[REMINDER] Enqueued 24h reminder via notification service appointment_id=%d notif_id=%d", ap.ID, n.ID)
			}
		}
	}
}
