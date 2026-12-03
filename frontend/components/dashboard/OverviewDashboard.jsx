"use client"

import { useMemo, useState } from 'react'
import {
  ArrowRight,
  Bot,
  Calendar as CalendarIcon,
  CheckCircle2,
  Clock,
  MessageSquareText,
  Sparkles,
  Stethoscope,
  TrendingUp,
  UserCheck,
  Users,
} from 'lucide-react'
import AppointmentStatusBadge from '../appointments/AppointmentStatusBadge'
import { APPOINTMENT_STATUSES } from '../../mock-data/clinicalData'

function formatLocalDate(dateObj) {
  const y = dateObj.getFullYear()
  const m = String(dateObj.getMonth() + 1).padStart(2, '0')
  const d = String(dateObj.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export default function OverviewDashboard({
  appointments = [],
  doctors = [],
  patients = [],
  sessions = [],
  onNavigate,
  onSelectAppointment,
  onSelectPatient,
  onNewAppointment,
  canCreateAppointment = false,
}) {
  const todayISO = useMemo(() => formatLocalDate(new Date()), [])
  const [selectedDayISO, setSelectedDayISO] = useState(todayISO)

  const metrics = useMemo(() => {
    const todayAppts = appointments.filter((a) => a.date === todayISO && a.status !== 'cancelled')
    const checkedIn = appointments.filter(
      (a) => a.status === 'checked_in' || a.status === 'in_progress'
    ).length
    const pendingConfirm = appointments.filter((a) => a.status === 'pending').length
    const aiConvCount = sessions.length
    const aiHandoverCount = sessions.filter((s) => s.human_handover).length

    return {
      todayCount: todayAppts.length,
      totalActive: appointments.filter((a) => a.status !== 'cancelled').length,
      checkedIn,
      pendingConfirm,
      aiConvCount,
      aiHandoverCount,
    }
  }, [appointments, sessions, todayISO])

  const dayCalendarDays = useMemo(() => {
    const now = new Date()
    const year = now.getFullYear()
    const month = now.getMonth()
    const first = new Date(year, month, 1)
    const startOffset = first.getDay()
    const totalDays = new Date(year, month + 1, 0).getDate()
    const cells = []
    for (let i = 0; i < startOffset; i++) cells.push(null)
    for (let d = 1; d <= totalDays; d++) {
      const dt = new Date(year, month, d)
      cells.push({
        day: d,
        iso: formatLocalDate(dt),
      })
    }
    return {
      monthLabel: now.toLocaleDateString(undefined, { month: 'long', year: 'numeric' }),
      cells,
    }
  }, [])

  const dayCountMap = useMemo(() => {
    const map = {}
    appointments.forEach((a) => {
      if (!a.date) return
      map[a.date] = (map[a.date] || 0) + 1
    })
    return map
  }, [appointments])

  const selectedDayAppointments = useMemo(() => {
    return appointments
      .filter((a) => a.date === selectedDayISO)
      .sort((a, b) => (a.time || '').localeCompare(b.time || ''))
      .slice(0, 6)
  }, [appointments, selectedDayISO])

  const upcomingAppointments = useMemo(() => {
    const todayList = appointments.filter((a) => a.date === todayISO)
    const source = todayList.length > 0 ? todayList : appointments.slice(0, 6)
    return [...source]
      .sort((a, b) => `${a.date} ${a.time}`.localeCompare(`${b.date} ${b.time}`))
      .slice(0, 6)
  }, [appointments, todayISO])

  const statusDistribution = useMemo(() => {
    const total = Math.max(appointments.length, 1)
    return APPOINTMENT_STATUSES.map((s) => {
      const count = appointments.filter((a) => (a.status || 'pending') === s.key).length
      return {
        ...s,
        count,
        pct: Math.round((count / total) * 100),
      }
    })
  }, [appointments])

  return (
    <div className="space-y-6" data-testid="operational-dashboard">
      {/* Top Hero Welcome Strip */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 rounded-2xl border border-[#E6E7EB] bg-white p-5 sm:p-6 shadow-card">
        <div>
          <div className="inline-flex items-center gap-1.5 rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[11px] font-bold text-[#171923] mb-2">
            <Sparkles className="h-3 w-3" />
            AI Receptionist Online
          </div>
          <h2 className="text-xl sm:text-2xl font-bold tracking-tight text-[#171923]">
            Clinic Operations Overview
          </h2>
          <p className="text-sm text-[#707582] mt-0.5">
            Real-time queue, checked-in patients, doctor schedules, and WhatsApp AI concierge activity.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            onClick={() => onNavigate?.('appointments')}
            className="inline-flex items-center gap-1.5 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-3.5 py-2 text-xs font-semibold text-[#171923] hover:bg-[#E6E7EB]/60 transition-colors"
          >
            View All Bookings
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
          {canCreateAppointment && (
            <button
              type="button"
              onClick={onNewAppointment}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm transition-colors"
            >
              Schedule Appointment
            </button>
          )}
        </div>
      </div>

      {/* 4 Summary KPI Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EEF1FF] text-[#304BFF]">
              <CalendarIcon className="h-5 w-5" />
            </div>
            <span className="inline-flex items-center gap-1 rounded-full bg-[#EEF1FF] px-2 py-0.5 text-[11px] font-semibold text-[#304BFF]">
              <TrendingUp className="h-3 w-3" />
              {metrics.totalActive} total active
            </span>
          </div>
          <div className="mt-4 text-3xl font-bold tracking-tight text-[#171923] tabular-nums">
            {metrics.todayCount}
          </div>
          <div className="mt-1 text-xs font-medium text-[#707582]">Today&apos;s Appointments</div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-cyan-50 text-cyan-700">
              <UserCheck className="h-5 w-5" />
            </div>
            <span className="rounded-full bg-cyan-50 px-2 py-0.5 text-[11px] font-semibold text-cyan-700">
              Live Queue
            </span>
          </div>
          <div className="mt-4 text-3xl font-bold tracking-tight text-[#171923] tabular-nums">
            {metrics.checkedIn}
          </div>
          <div className="mt-1 text-xs font-medium text-[#707582]">Patients Checked In</div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-amber-50 text-amber-700">
              <Clock className="h-5 w-5" />
            </div>
            <button
              type="button"
              onClick={() => onNavigate?.('appointments')}
              className="text-[11px] font-semibold text-[#304BFF] hover:underline"
            >
              Review queue
            </button>
          </div>
          <div className="mt-4 text-3xl font-bold tracking-tight text-[#171923] tabular-nums">
            {metrics.pendingConfirm}
          </div>
          <div className="mt-1 text-xs font-medium text-[#707582]">Pending Confirmations</div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#D6FF3D] text-[#171923]">
              <Bot className="h-5 w-5" />
            </div>
            <span className="rounded-full bg-[#D6FF3D] px-2 py-0.5 text-[11px] font-bold text-[#171923]">
              {metrics.aiHandoverCount > 0 ? `${metrics.aiHandoverCount} Handover` : 'AI Automated'}
            </span>
          </div>
          <div className="mt-4 text-3xl font-bold tracking-tight text-[#171923] tabular-nums">
            {metrics.aiConvCount}
          </div>
          <div className="mt-1 text-xs font-medium text-[#707582]">AI Conversations</div>
        </div>
      </div>

      {/* Main Row: Mini Calendar + Today's Upcoming Appointments */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-6">
        {/* 1. Mini Appointment Calendar */}
        <section className="xl:col-span-5 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between mb-4">
            <div>
              <h3 className="text-sm font-bold text-[#171923]">Appointment Calendar</h3>
              <p className="text-xs text-[#707582]">{dayCalendarDays.monthLabel}</p>
            </div>
            <button
              type="button"
              onClick={() => setSelectedDayISO(todayISO)}
              className="rounded-lg bg-[#EEF1FF] px-2.5 py-1 text-xs font-semibold text-[#304BFF] hover:bg-[#DCE3FF]"
            >
              Today
            </button>
          </div>

          <div className="grid grid-cols-7 gap-1 text-center text-[11px] font-semibold text-[#707582] mb-2">
            {['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'].map((w) => (
              <div key={w}>{w}</div>
            ))}
          </div>
          <div className="grid grid-cols-7 gap-1">
            {dayCalendarDays.cells.map((cell, idx) => {
              if (!cell) return <div key={`empty-${idx}`} className="h-9" />
              const isSelected = cell.iso === selectedDayISO
              const isToday = cell.iso === todayISO
              const count = dayCountMap[cell.iso] || 0
              return (
                <button
                  key={cell.iso}
                  type="button"
                  onClick={() => setSelectedDayISO(cell.iso)}
                  className={`relative h-9 rounded-xl text-xs font-semibold transition-all flex flex-col items-center justify-center ${
                    isSelected
                      ? 'bg-[#304BFF] text-white shadow-sm'
                      : isToday
                        ? 'bg-[#EEF1FF] text-[#304BFF]'
                        : 'text-[#171923] hover:bg-[#F5F5F0]'
                  }`}
                >
                  <span>{cell.day}</span>
                  {count > 0 && (
                    <span
                      className={`h-1 w-1 rounded-full mt-0.5 ${
                        isSelected ? 'bg-[#D6FF3D]' : 'bg-[#304BFF]'
                      }`}
                    />
                  )}
                </button>
              )
            })}
          </div>

          <div className="mt-4 pt-4 border-t border-[#E6E7EB]">
            <div className="flex items-center justify-between text-xs mb-2">
              <span className="font-semibold text-[#171923]">
                Schedule for {selectedDayISO}
              </span>
              <span className="text-[#707582]">{selectedDayAppointments.length} bookings</span>
            </div>
            {selectedDayAppointments.length === 0 ? (
              <p className="text-xs text-[#707582] py-2">No appointments booked on this date.</p>
            ) : (
              <div className="space-y-1.5">
                {selectedDayAppointments.slice(0, 3).map((ap) => (
                  <button
                    key={ap.id}
                    type="button"
                    onClick={() => onSelectAppointment?.(ap)}
                    className="w-full flex items-center justify-between rounded-xl bg-[#F5F5F0] px-3 py-2 text-left hover:bg-[#EEF1FF] transition-colors"
                  >
                    <div className="min-w-0">
                      <div className="truncate text-xs font-semibold text-[#171923]">
                        {ap.time} • {ap.patient_name}
                      </div>
                      <div className="truncate text-[11px] text-[#707582]">{ap.doctor}</div>
                    </div>
                    <AppointmentStatusBadge status={ap.status} size="xs" />
                  </button>
                ))}
              </div>
            )}
          </div>
        </section>

        {/* 2. Today's Upcoming Appointments */}
        <section className="xl:col-span-7 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col">
          <div className="flex items-center justify-between mb-4">
            <div>
              <h3 className="text-sm font-bold text-[#171923]">Today&apos;s Upcoming Appointments</h3>
              <p className="text-xs text-[#707582]">Click any booking to check in, reschedule, or inspect</p>
            </div>
            <button
              type="button"
              onClick={() => onNavigate?.('appointments')}
              className="text-xs font-semibold text-[#304BFF] hover:underline"
            >
              Open Full Schedule →
            </button>
          </div>

          {upcomingAppointments.length === 0 ? (
            <div className="flex-1 flex flex-col items-center justify-center rounded-xl border border-dashed border-[#E6E7EB] bg-[#F5F5F0]/50 p-8 text-center">
              <CalendarIcon className="h-8 w-8 text-[#707582] mb-2" />
              <div className="text-sm font-semibold text-[#171923]">No upcoming appointments today</div>
              <p className="text-xs text-[#707582] mt-1">
                New bookings from the portal or WhatsApp AI concierge will appear here immediately.
              </p>
            </div>
          ) : (
            <div className="divide-y divide-[#E6E7EB]">
              {upcomingAppointments.map((appt) => (
                <button
                  key={appt.id}
                  type="button"
                  onClick={() => onSelectAppointment?.(appt)}
                  className="w-full py-3 px-2 -mx-2 rounded-xl flex flex-col sm:flex-row sm:items-center justify-between gap-2 text-left hover:bg-[#F5F5F0] transition-colors"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-[#EEF1FF] text-xs font-bold text-[#304BFF] tabular-nums">
                      {appt.time || '09:00'}
                    </div>
                    <div className="min-w-0">
                      <div className="truncate text-sm font-semibold text-[#171923]">
                        {appt.patient_name || 'Patient'}
                      </div>
                      <div className="truncate text-xs text-[#707582]">
                        {appt.doctor || 'Assigned Doctor'} • {appt.reason || 'Consultation'}
                      </div>
                    </div>
                  </div>
                  <div className="flex items-center gap-2 sm:shrink-0">
                    <span className="text-[11px] font-medium text-[#707582]">{appt.date}</span>
                    <AppointmentStatusBadge status={appt.status} size="xs" />
                  </div>
                </button>
              ))}
            </div>
          )}
        </section>
      </div>

      {/* Bottom 2x2 Operational Sections */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* 3. Doctor Availability */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between mb-4">
            <div className="flex items-center gap-2">
              <Stethoscope className="h-4 w-4 text-[#304BFF]" />
              <h3 className="text-sm font-bold text-[#171923]">Doctor Availability</h3>
            </div>
            <button
              type="button"
              onClick={() => onNavigate?.('doctors')}
              className="text-xs font-semibold text-[#304BFF] hover:underline"
            >
              Manage Roster
            </button>
          </div>
          {doctors.length === 0 ? (
            <p className="text-xs text-[#707582] py-4">No active doctors configured yet.</p>
          ) : (
            <div className="space-y-2.5">
              {doctors.slice(0, 4).map((doc) => (
                <div
                  key={doc.id}
                  className="flex items-center justify-between rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 px-3.5 py-2.5"
                >
                  <div className="min-w-0">
                    <div className="truncate text-sm font-semibold text-[#171923]">{doc.name}</div>
                    <div className="truncate text-xs text-[#707582]">
                      {doc.specialty || 'General Medicine'} • {doc.work_start || '09:00'}–{doc.work_end || '17:00'}
                    </div>
                  </div>
                  <span
                    className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                      doc.active !== false
                        ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                        : 'bg-slate-100 text-[#707582] border border-[#E6E7EB]'
                    }`}
                  >
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        doc.active !== false ? 'bg-emerald-500' : 'bg-[#707582]'
                      }`}
                    />
                    {doc.active !== false ? 'Available' : 'Off Duty'}
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* 4. Recently Registered Patients */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between mb-4">
            <div className="flex items-center gap-2">
              <Users className="h-4 w-4 text-[#304BFF]" />
              <h3 className="text-sm font-bold text-[#171923]">Recently Registered Patients</h3>
            </div>
            <button
              type="button"
              onClick={() => onNavigate?.('patients')}
              className="text-xs font-semibold text-[#304BFF] hover:underline"
            >
              Patient Directory
            </button>
          </div>
          {patients.length === 0 ? (
            <p className="text-xs text-[#707582] py-4">No registered patients yet.</p>
          ) : (
            <div className="space-y-2.5">
              {patients.slice(0, 4).map((p) => (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => onSelectPatient?.(p)}
                  className="w-full flex items-center justify-between rounded-xl border border-[#E6E7EB] px-3.5 py-2.5 text-left hover:bg-[#F5F5F0] transition-colors"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#304BFF] text-xs font-bold text-white">
                      {(p.name || 'PT').slice(0, 2).toUpperCase()}
                    </div>
                    <div className="min-w-0">
                      <div className="truncate text-sm font-semibold text-[#171923]">{p.name}</div>
                      <div className="truncate text-xs text-[#707582]">{p.phone || p.email || 'On file'}</div>
                    </div>
                  </div>
                  <span className="text-xs font-medium text-[#304BFF] shrink-0">Profile →</span>
                </button>
              ))}
            </div>
          )}
        </section>

        {/* 5. Recent AI Booking Activity */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between mb-4">
            <div className="flex items-center gap-2">
              <MessageSquareText className="h-4 w-4 text-[#304BFF]" />
              <h3 className="text-sm font-bold text-[#171923]">Recent AI Booking Activity</h3>
            </div>
            <button
              type="button"
              onClick={() => onNavigate?.('conversations')}
              className="text-xs font-semibold text-[#304BFF] hover:underline"
            >
              Open Inbox
            </button>
          </div>
          <div className="space-y-2.5">
            {sessions.slice(0, 4).map((sess) => (
              <div
                key={sess.session_id}
                className="flex items-start justify-between gap-3 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-xs font-bold text-[#171923]">
                      {sess.patient_name || sess.patient_phone || 'WhatsApp Patient'}
                    </span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${
                        sess.human_handover
                          ? 'bg-amber-100 text-amber-800'
                          : 'bg-[#D6FF3D] text-[#171923]'
                      }`}
                    >
                      {sess.human_handover ? 'Needs Human' : 'AI Active'}
                    </span>
                  </div>
                  <p className="truncate text-xs text-[#707582] mt-1">
                    {sess.current_intent || sess.last_user_message || 'Appointment inquiry via WhatsApp'}
                  </p>
                </div>
                {sess.selected_time && (
                  <span className="shrink-0 rounded-lg bg-white px-2 py-1 text-[11px] font-semibold text-[#304BFF] border border-[#E6E7EB]">
                    {sess.selected_date} {sess.selected_time}
                  </span>
                )}
              </div>
            ))}
          </div>
        </section>

        {/* 6. Appointment Status Distribution */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
          <div className="flex items-center justify-between mb-4">
            <div className="flex items-center gap-2">
              <CheckCircle2 className="h-4 w-4 text-[#304BFF]" />
              <h3 className="text-sm font-bold text-[#171923]">Appointment Status Distribution</h3>
            </div>
            <span className="text-xs font-medium text-[#707582]">{appointments.length} total</span>
          </div>

          <div className="space-y-2.5">
            {statusDistribution.map((item) => (
              <div key={item.key} className="space-y-1">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium text-[#171923]">{item.label}</span>
                  <span className="font-semibold text-[#707582] tabular-nums">
                    {item.count} ({item.pct}%)
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-[#F5F5F0]">
                  <div
                    className="h-full rounded-full transition-all duration-300"
                    style={{
                      width: `${item.pct}%`,
                      backgroundColor: item.chartColor,
                    }}
                  />
                </div>
              </div>
            ))}
          </div>
        </section>
      </div>
    </div>
  )
}
