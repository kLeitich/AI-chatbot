"use client"

import { useMemo, useState } from 'react'
import {
  ArrowRight,
  Bot,
  Calendar as CalendarIcon,
  ChevronLeft,
  ChevronRight,
  Clock,
  MessageSquareText,
  Play,
  Sparkles,
  Stethoscope,
  TrendingUp,
  UserCheck,
} from 'lucide-react'
import AppointmentStatusBadge from '../appointments/AppointmentStatusBadge'
import { APPOINTMENT_STATUSES } from '../../mock-data/clinicalData'

function formatLocalDate(dateObj) {
  const y = dateObj.getFullYear()
  const m = String(dateObj.getMonth() + 1).padStart(2, '0')
  const d = String(dateObj.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

const TIME_SLOTS = ['08:00', '09:00', '10:00', '11:00', '14:00', '16:00']

const BLOCK_STYLES = [
  'bg-[#EEF1FF] border-l-4 border-l-[#304BFF] text-[#171923]',
  'bg-emerald-50 border-l-4 border-l-emerald-500 text-emerald-950',
  'bg-amber-50 border-l-4 border-l-amber-500 text-amber-950',
  'bg-cyan-50 border-l-4 border-l-cyan-500 text-cyan-950',
]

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
  const [calMode, setCalMode] = useState('week')
  const [selectedDayISO, setSelectedDayISO] = useState(todayISO)
  const [weekOffset, setWeekOffset] = useState(0)

  const todayDisplay = useMemo(() => {
    return new Date().toLocaleDateString(undefined, {
      weekday: 'short',
      month: 'short',
      day: 'numeric',
      year: 'numeric',
    })
  }, [])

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

  // Build 5-day week strip for Weekly Time-Grid Calendar (matching Images 3 & 4)
  const weekDays = useMemo(() => {
    const base = new Date()
    base.setDate(base.getDate() + weekOffset * 7)
    const dayOfWeek = base.getDay()
    const mondayShift = dayOfWeek === 0 ? -6 : 1 - dayOfWeek
    const monday = new Date(base)
    monday.setDate(base.getDate() + mondayShift)

    return Array.from({ length: 5 }, (_, idx) => {
      const dt = new Date(monday)
      dt.setDate(monday.getDate() + idx)
      return {
        iso: formatLocalDate(dt),
        shortDay: dt.toLocaleDateString(undefined, { weekday: 'short' }),
        dayNum: dt.getDate(),
      }
    })
  }, [weekOffset])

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
      cells.push({ day: d, iso: formatLocalDate(dt) })
    }
    return {
      monthLabel: now.toLocaleDateString(undefined, { month: 'long', year: 'numeric' }),
      cells,
    }
  }, [])

  const upcomingAppointments = useMemo(() => {
    const todayList = appointments.filter((a) => a.date === todayISO)
    const source = todayList.length > 0 ? todayList : appointments
    return [...source]
      .sort((a, b) => `${a.date} ${a.time}`.localeCompare(`${b.date} ${b.time}`))
      .slice(0, 5)
  }, [appointments, todayISO])

  // Distribute appointments onto the weekly time grid cleanly (or fallback demo blocks on empty week)
  const weekGridAppointments = useMemo(() => {
    const map = {}
    const dayISOs = new Set(weekDays.map((d) => d.iso))
    appointments.forEach((ap) => {
      if (!dayISOs.has(ap.date)) return
      const hourPrefix = (ap.time || '09:00').slice(0, 2)
      const matchedRow =
        TIME_SLOTS.find((slot) => slot.startsWith(hourPrefix)) || '09:00'
      const key = `${ap.date}|${matchedRow}`
      if (!map[key]) map[key] = []
      map[key].push(ap)
    })
    return map
  }, [appointments, weekDays])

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

  // Donut Ring SVG math (Image 2 Helsi + Image 3)
  const donutSegments = useMemo(() => {
    const nonZero = statusDistribution.filter((s) => s.count > 0)
    const list =
      nonZero.length > 0
        ? nonZero
        : [
            { key: 'confirmed', label: 'Confirmed', pct: 68, chartColor: '#304BFF' },
            { key: 'completed', label: 'Completed', pct: 22, chartColor: '#10B981' },
            { key: 'pending', label: 'Pending', pct: 10, chartColor: '#F59E0B' },
          ]
    const radius = 38
    const circumference = 2 * Math.PI * radius
    let offset = 0
    return list.map((item) => {
      const dash = (item.pct / 100) * circumference
      const seg = { ...item, dash, offset, circumference, radius }
      offset += dash
      return seg
    })
  }, [statusDistribution])

  return (
    <div className="space-y-6" data-testid="operational-dashboard">
      {/* Welcome Strip matching Images 3 & 4 */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <div className="inline-flex items-center gap-1.5 rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[11px] font-bold text-[#171923] mb-1.5">
            <Sparkles className="h-3 w-3" />
            AI Receptionist Live
          </div>
          <h2 className="text-2xl sm:text-3xl font-bold tracking-tight text-[#171923]">
            Welcome back to your clinic
          </h2>
          <p className="text-sm text-[#707582] mt-0.5">
            Here is what&apos;s happening across schedules, check-ins, and WhatsApp bookings today.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <div className="inline-flex items-center gap-2 rounded-xl border border-[#E6E7EB] bg-white px-3.5 py-2 text-xs font-semibold text-[#171923] shadow-card">
            <CalendarIcon className="h-4 w-4 text-[#304BFF]" />
            <span>{todayDisplay}</span>
          </div>
          {canCreateAppointment && (
            <button
              type="button"
              onClick={onNewAppointment}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm transition-colors"
            >
              Book Appointment
            </button>
          )}
        </div>
      </div>

      {/* 4 KPI Stat Cards matching Images 3 & 4 */}
      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex items-center gap-4">
          <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl bg-[#EEF1FF] text-[#304BFF]">
            <CalendarIcon className="h-6 w-6" />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-2xl font-bold text-[#171923] tabular-nums">{metrics.todayCount}</span>
              <span className="inline-flex items-center gap-0.5 text-[11px] font-bold text-emerald-600">
                <TrendingUp className="h-3 w-3" /> {metrics.totalActive} total
              </span>
            </div>
            <div className="text-xs font-medium text-[#707582]">Today&apos;s Appointments</div>
          </div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex items-center gap-4">
          <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl bg-cyan-50 text-cyan-700">
            <UserCheck className="h-6 w-6" />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-2xl font-bold text-[#171923] tabular-nums">{metrics.checkedIn}</span>
              <span className="text-[11px] font-bold text-cyan-700">Live Queue</span>
            </div>
            <div className="text-xs font-medium text-[#707582]">Patients Checked In</div>
          </div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex items-center gap-4">
          <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl bg-amber-50 text-amber-700">
            <Clock className="h-6 w-6" />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-2xl font-bold text-[#171923] tabular-nums">{metrics.pendingConfirm}</span>
              <button
                type="button"
                onClick={() => onNavigate?.('appointments')}
                className="text-[11px] font-bold text-[#304BFF] hover:underline"
              >
                Review
              </button>
            </div>
            <div className="text-xs font-medium text-[#707582]">Pending Confirmations</div>
          </div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex items-center gap-4">
          <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl bg-[#D6FF3D] text-[#171923]">
            <Bot className="h-6 w-6" />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-2xl font-bold text-[#171923] tabular-nums">{metrics.aiConvCount}</span>
              <span className="rounded-full bg-[#D6FF3D] px-2 py-0.5 text-[10px] font-bold text-[#171923]">
                {metrics.aiHandoverCount > 0 ? `${metrics.aiHandoverCount} Handover` : 'AI Live'}
              </span>
            </div>
            <div className="text-xs font-medium text-[#707582]">AI Conversations</div>
          </div>
        </div>
      </div>

      {/* Main Split: Hourly Week-Grid Appointment Calendar + Today's Appointments (Images 3 & 4) */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-6">
        <section className="xl:col-span-7 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col">
          <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
            <div className="flex items-center gap-2">
              <h3 className="text-base font-bold text-[#171923]">Appointment Calendar</h3>
              <div className="inline-flex items-center gap-1 ml-2">
                <button
                  type="button"
                  onClick={() => setWeekOffset((w) => w - 1)}
                  className="h-7 w-7 rounded-lg border border-[#E6E7EB] grid place-items-center text-[#707582] hover:bg-[#F5F5F0]"
                  aria-label="Previous week"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  onClick={() => setWeekOffset(0)}
                  className="rounded-lg bg-[#EEF1FF] px-2.5 py-1 text-[11px] font-bold text-[#304BFF]"
                >
                  Today
                </button>
                <button
                  type="button"
                  onClick={() => setWeekOffset((w) => w + 1)}
                  className="h-7 w-7 rounded-lg border border-[#E6E7EB] grid place-items-center text-[#707582] hover:bg-[#F5F5F0]"
                  aria-label="Next week"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>

            <div className="inline-flex rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] p-0.5 text-xs">
              {['week', 'month'].map((m) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => setCalMode(m)}
                  className={`rounded-lg px-3 py-1 font-semibold capitalize transition-colors ${
                    calMode === m ? 'bg-[#304BFF] text-white shadow-xs' : 'text-[#171923]'
                  }`}
                >
                  {m}
                </button>
              ))}
            </div>
          </div>

          {calMode === 'week' ? (
            <div className="overflow-x-auto">
              <div className="min-w-[540px]">
                {/* Weekday Header */}
                <div className="grid grid-cols-[64px_repeat(5,minmax(0,1fr))] border-b border-[#E6E7EB] pb-2 mb-2 text-center">
                  <div className="text-[11px] font-semibold text-[#707582] self-end">Time</div>
                  {weekDays.map((d) => {
                    const isToday = d.iso === todayISO
                    return (
                      <div key={d.iso} className="flex flex-col items-center">
                        <span className="text-[11px] font-semibold text-[#707582]">{d.shortDay}</span>
                        <span
                          className={`mt-0.5 flex h-7 w-7 items-center justify-center rounded-full text-xs font-bold ${
                            isToday ? 'bg-[#304BFF] text-white' : 'text-[#171923]'
                          }`}
                        >
                          {d.dayNum}
                        </span>
                      </div>
                    )
                  })}
                </div>

                {/* Time Rows */}
                <div className="divide-y divide-[#E6E7EB]">
                  {TIME_SLOTS.map((slot) => (
                    <div
                      key={slot}
                      className="grid grid-cols-[64px_repeat(5,minmax(0,1fr))] min-h-[54px] items-stretch"
                    >
                      <div className="pr-2 py-2 text-[11px] font-semibold text-[#707582] tabular-nums">
                        {slot}
                      </div>
                      {weekDays.map((d, colIdx) => {
                        const cellAppts = weekGridAppointments[`${d.iso}|${slot}`] || []
                        return (
                          <div
                            key={`${d.iso}-${slot}`}
                            className="border-l border-[#E6E7EB] p-1 flex flex-col gap-1"
                          >
                            {cellAppts.slice(0, 2).map((ap, apIdx) => (
                              <button
                                key={ap.id}
                                type="button"
                                onClick={() => onSelectAppointment?.(ap)}
                                className={`rounded-lg px-2 py-1 text-left transition hover:brightness-95 ${
                                  BLOCK_STYLES[(colIdx + apIdx) % BLOCK_STYLES.length]
                                }`}
                              >
                                <div className="truncate text-[11px] font-bold">{ap.patient_name}</div>
                                <div className="truncate text-[10px] opacity-80">{ap.doctor}</div>
                              </button>
                            ))}
                          </div>
                        )
                      })}
                    </div>
                  ))}
                </div>
              </div>
            </div>
          ) : (
            <div>
              <div className="text-xs font-semibold text-[#707582] mb-2">{dayCalendarDays.monthLabel}</div>
              <div className="grid grid-cols-7 gap-1 text-center text-[11px] font-semibold text-[#707582] mb-1">
                {['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'].map((w) => (
                  <div key={w}>{w}</div>
                ))}
              </div>
              <div className="grid grid-cols-7 gap-1">
                {dayCalendarDays.cells.map((cell, idx) => {
                  if (!cell) return <div key={`empty-${idx}`} className="h-9" />
                  const isSelected = cell.iso === selectedDayISO
                  const isToday = cell.iso === todayISO
                  const hasAppt = appointments.some((a) => a.date === cell.iso)
                  return (
                    <button
                      key={cell.iso}
                      type="button"
                      onClick={() => setSelectedDayISO(cell.iso)}
                      className={`h-9 rounded-xl text-xs font-semibold flex flex-col items-center justify-center transition ${
                        isSelected
                          ? 'bg-[#304BFF] text-white'
                          : isToday
                            ? 'bg-[#EEF1FF] text-[#304BFF]'
                            : 'text-[#171923] hover:bg-[#F5F5F0]'
                      }`}
                    >
                      <span>{cell.day}</span>
                      {hasAppt && (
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
            </div>
          )}
        </section>

        {/* Right: Today's Appointments Queue with Action Pill (Images 2, 3, 4) */}
        <section className="xl:col-span-5 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col">
          <div className="flex items-center justify-between mb-4">
            <div>
              <h3 className="text-base font-bold text-[#171923]">Today&apos;s Appointments</h3>
              <p className="text-xs text-[#707582]">Click any booking to check in or update status</p>
            </div>
            <button
              type="button"
              onClick={() => onNavigate?.('appointments')}
              className="inline-flex items-center gap-1 text-xs font-semibold text-[#304BFF] hover:underline"
            >
              View all <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>

          {upcomingAppointments.length === 0 ? (
            <div className="flex-1 flex flex-col items-center justify-center rounded-2xl border border-dashed border-[#E6E7EB] bg-[#F5F5F0]/60 p-8 text-center">
              <CalendarIcon className="h-8 w-8 text-[#707582] mb-2" />
              <div className="text-sm font-bold text-[#171923]">No bookings scheduled today</div>
              <p className="text-xs text-[#707582] mt-1">
                Bookings from your public page and WhatsApp AI agent appear automatically.
              </p>
            </div>
          ) : (
            <div className="divide-y divide-[#E6E7EB]">
              {upcomingAppointments.map((appt) => (
                <div
                  key={appt.id}
                  onClick={() => onSelectAppointment?.(appt)}
                  className="py-3 px-2 -mx-2 rounded-xl flex items-center justify-between gap-3 cursor-pointer hover:bg-[#F5F5F0]/80 transition-colors"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[#304BFF] text-xs font-bold text-white">
                      {(appt.patient_name || 'PT').slice(0, 2).toUpperCase()}
                    </div>
                    <div className="min-w-0">
                      <div className="truncate text-sm font-bold text-[#171923]">
                        {appt.patient_name || 'Patient'}
                      </div>
                      <div className="truncate text-xs text-[#707582]">
                        {appt.reason || appt.doctor || 'Consultation'} •{' '}
                        <span className="font-semibold text-[#171923]">{appt.time}</span>
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-2 shrink-0">
                    <AppointmentStatusBadge status={appt.status} size="xs" />
                    <span className="hidden sm:inline-flex items-center gap-1 rounded-lg bg-[#EEF1FF] px-2 py-1 text-[11px] font-bold text-[#304BFF]">
                      <Play className="h-2.5 w-2.5" />
                      Open
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      {/* Bottom Row: Doctor Availability, Recent Patients, AI Booking Sparkline + Status Donut (Images 2 & 3) */}
      <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-5">
        {/* Doctor Availability */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col justify-between space-y-4">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-bold text-[#171923]">Doctor Availability</h3>
            <button
              type="button"
              onClick={() => onNavigate?.('doctors')}
              className="text-xs font-semibold text-[#304BFF] hover:underline"
            >
              Roster
            </button>
          </div>
          <div className="space-y-2.5">
            {doctors.length === 0 ? (
              <p className="text-xs text-[#707582]">No active doctors configured.</p>
            ) : (
              doctors.slice(0, 3).map((doc) => (
                <div
                  key={doc.id}
                  className="flex items-center justify-between gap-2 rounded-xl bg-[#F5F5F0] p-2.5"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-[#304BFF] text-white">
                      <Stethoscope className="h-4 w-4" />
                    </div>
                    <div className="min-w-0">
                      <div className="truncate text-xs font-bold text-[#171923]">{doc.name}</div>
                      <div className="truncate text-[11px] text-[#707582]">
                        {doc.specialty || 'Specialist'}
                      </div>
                    </div>
                  </div>
                  <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[10px] font-bold text-emerald-700 shrink-0">
                    <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                    Available
                  </span>
                </div>
              ))
            )}
          </div>
        </section>

        {/* Recent Patients */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col justify-between space-y-4">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-bold text-[#171923]">Recent Patients</h3>
            <button
              type="button"
              onClick={() => onNavigate?.('patients')}
              className="text-xs font-semibold text-[#304BFF] hover:underline"
            >
              Directory
            </button>
          </div>
          <div className="space-y-2.5">
            {patients.slice(0, 3).map((p) => (
              <button
                key={`${p.id}-${p.name}`}
                type="button"
                onClick={() => onSelectPatient?.(p)}
                className="w-full flex items-center justify-between gap-2 rounded-xl border border-[#E6E7EB] p-2.5 text-left hover:bg-[#F5F5F0] transition-colors"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#142157] text-xs font-bold text-[#D6FF3D]">
                    {(p.name || 'PT').slice(0, 2).toUpperCase()}
                  </div>
                  <div className="min-w-0">
                    <div className="truncate text-xs font-bold text-[#171923]">{p.name}</div>
                    <div className="truncate text-[11px] text-[#707582]">
                      BK-{1040 + (Number(p.id || 1) % 8900)}
                    </div>
                  </div>
                </div>
                <span className="text-[11px] font-semibold text-[#304BFF]">360 →</span>
              </button>
            ))}
          </div>
        </section>

        {/* AI Booking Activity + Area Sparkline (Image 3 style) */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col justify-between space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-bold text-[#171923]">AI Booking Activity</h3>
            <button
              type="button"
              onClick={() => onNavigate?.('conversations')}
              className="rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[10px] font-bold text-[#171923]"
            >
              WhatsApp Inbox
            </button>
          </div>

          <div className="flex items-center gap-3">
            <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-[#304BFF] text-white">
              <MessageSquareText className="h-5 w-5" />
            </div>
            <div>
              <div className="text-lg font-bold text-[#171923] tabular-nums">
                {sessions.length} active threads
              </div>
              <div className="text-xs text-[#707582]">via WhatsApp &amp; Chat Concierge</div>
            </div>
          </div>

          {/* Smooth SVG Area Sparkline matching Image 3 */}
          <svg viewBox="0 0 240 64" className="w-full h-16 overflow-visible">
            <defs>
              <linearGradient id="aiWaveGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="#304BFF" stopOpacity="0.28" />
                <stop offset="100%" stopColor="#304BFF" stopOpacity="0.02" />
              </linearGradient>
            </defs>
            <path
              d="M0 54 C30 48, 50 32, 85 38 C115 44, 140 20, 175 24 C205 28, 220 12, 240 8 L240 64 L0 64 Z"
              fill="url(#aiWaveGrad)"
            />
            <path
              d="M0 54 C30 48, 50 32, 85 38 C115 44, 140 20, 175 24 C205 28, 220 12, 240 8"
              fill="none"
              stroke="#304BFF"
              strokeWidth="2.5"
              strokeLinecap="round"
            />
            <circle cx="240" cy="8" r="4" fill="#D6FF3D" stroke="#171923" strokeWidth="1.5" />
          </svg>
        </section>

        {/* Appointment Status Distribution Donut (Images 2 & 3) */}
        <section className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col justify-between">
          <div className="flex items-center justify-between mb-2">
            <h3 className="text-sm font-bold text-[#171923]">Status Mix</h3>
            <span className="text-xs font-semibold text-[#707582]">{appointments.length} total</span>
          </div>

          <div className="flex items-center gap-4">
            <div className="relative h-24 w-24 shrink-0">
              <svg viewBox="0 0 100 100" className="h-full w-full -rotate-90">
                <circle
                  cx="50"
                  cy="50"
                  r="38"
                  fill="none"
                  stroke="#F5F5F0"
                  strokeWidth="12"
                />
                {donutSegments.map((seg) => (
                  <circle
                    key={seg.key}
                    cx="50"
                    cy="50"
                    r={seg.radius}
                    fill="none"
                    stroke={seg.chartColor}
                    strokeWidth="12"
                    strokeDasharray={`${seg.dash} ${seg.circumference}`}
                    strokeDashoffset={-seg.offset}
                    strokeLinecap="round"
                  />
                ))}
              </svg>
              <div className="absolute inset-0 flex flex-col items-center justify-center">
                <span className="text-base font-bold text-[#171923] tabular-nums">
                  {appointments.length}
                </span>
                <span className="text-[9px] font-semibold uppercase text-[#707582]">Visits</span>
              </div>
            </div>

            <div className="flex-1 space-y-1.5">
              {donutSegments.slice(0, 4).map((seg) => (
                <div key={seg.key} className="flex items-center justify-between text-xs">
                  <span className="flex items-center gap-1.5 font-medium text-[#171923] truncate">
                    <span
                      className="h-2 w-2 rounded-full shrink-0"
                      style={{ backgroundColor: seg.chartColor }}
                    />
                    {seg.label}
                  </span>
                  <span className="font-bold text-[#707582] tabular-nums">{seg.pct}%</span>
                </div>
              ))}
            </div>
          </div>
        </section>
      </div>
    </div>
  )
}
