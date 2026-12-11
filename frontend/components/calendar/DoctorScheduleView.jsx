"use client"
import { useCallback, useEffect, useMemo, useState } from 'react'
import { clinicApi } from '../../services/clinicApi'

function formatYMD(dateObj) {
  const y = dateObj.getFullYear()
  const m = String(dateObj.getMonth() + 1).padStart(2, '0')
  const d = String(dateObj.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

function addDaysYMD(ymd, deltaDays) {
  const parts = String(ymd || '').split('-').map(Number)
  if (parts.length !== 3 || parts.some(Number.isNaN)) return ymd
  const dt = new Date(Date.UTC(parts[0], parts[1] - 1, parts[2] + deltaDays))
  return dt.toISOString().slice(0, 10)
}

function formatClockFromISO(isoStr) {
  try {
    const d = new Date(isoStr)
    if (Number.isNaN(d.getTime())) return String(isoStr || '')
    return new Intl.DateTimeFormat('en-GB', {
      timeZone: 'Africa/Nairobi',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    }).format(d)
  } catch {
    return String(isoStr || '')
  }
}

function getDateFromISOInNairobi(isoStr) {
  try {
    const d = new Date(isoStr)
    if (Number.isNaN(d.getTime())) return String(isoStr || '').slice(0, 10)
    return new Intl.DateTimeFormat('en-CA', {
      timeZone: 'Africa/Nairobi',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).format(d)
  } catch {
    return String(isoStr || '').slice(0, 10)
  }
}

const APPT_STATUS_STYLES = {
  confirmed: 'bg-emerald-50 border-emerald-300 text-emerald-950 hover:bg-emerald-100',
  pending: 'bg-amber-50 border-amber-300 text-amber-950 hover:bg-amber-100',
  completed: 'bg-blue-50 border-blue-300 text-blue-950 hover:bg-blue-100',
  no_show: 'bg-slate-100 border-slate-300 text-slate-800 hover:bg-slate-200',
}

export default function DoctorScheduleView({
  tenant = 'default',
  doctors = [],
  userProfile = null,
  canEdit = false,
  canCancel = false,
  onSelectAppointment,
  onRescheduleAppointment,
  onCancelAppointment,
  todayInNairobi = '',
}) {
  const isOwnScope = String(userProfile?.calendar_scope || 'all').toLowerCase() === 'own'
  const ownDoctorId = userProfile?.doctor_id ? Number(userProfile.doctor_id) : 0

  const selectableDoctors = useMemo(() => {
    const active = (Array.isArray(doctors) ? doctors : []).filter((d) => d.active !== false)
    if (isOwnScope && ownDoctorId > 0) {
      const own = active.filter((d) => Number(d.id) === ownDoctorId)
      return own.length > 0 ? own : active
    }
    return active
  }, [doctors, isOwnScope, ownDoctorId])

  const [selectedDoctorId, setSelectedDoctorId] = useState(() => {
    if (isOwnScope && ownDoctorId > 0) return String(ownDoctorId)
    return selectableDoctors[0]?.id ? String(selectableDoctors[0].id) : ''
  })

  useEffect(() => {
    if (isOwnScope && ownDoctorId > 0) {
      setSelectedDoctorId(String(ownDoctorId))
    } else if (!selectedDoctorId && selectableDoctors[0]?.id) {
      setSelectedDoctorId(String(selectableDoctors[0].id))
    }
  }, [isOwnScope, ownDoctorId, selectedDoctorId, selectableDoctors])

  const initialAnchor = todayInNairobi || formatYMD(new Date())
  const [anchorDate, setAnchorDate] = useState(initialAnchor)
  const [mode, setMode] = useState('week') // 'day' | 'week'
  const [calendarData, setCalendarData] = useState(null)
  const [loading, setLoading] = useState(false)
  const [errorMsg, setErrorMsg] = useState('')
  const [dismissingId, setDismissingId] = useState(null)

  const rangeFrom = anchorDate
  const rangeTo = useMemo(() => {
    return mode === 'day' ? anchorDate : addDaysYMD(anchorDate, 6)
  }, [anchorDate, mode])

  const visibleDays = useMemo(() => {
    const count = mode === 'day' ? 1 : 7
    return Array.from({ length: count }, (_, idx) => addDaysYMD(anchorDate, idx))
  }, [anchorDate, mode])

  const loadSchedule = useCallback(async () => {
    if (!selectedDoctorId) {
      setCalendarData(null)
      return
    }
    setLoading(true)
    setErrorMsg('')
    try {
      const data = await clinicApi.getDoctorCalendar(tenant, selectedDoctorId, {
        from: rangeFrom,
        to: rangeTo,
      })
      setCalendarData(data)
    } catch (err) {
      setErrorMsg(err?.response?.data?.message || 'Failed to load doctor schedule')
      setCalendarData(null)
    } finally {
      setLoading(false)
    }
  }, [tenant, selectedDoctorId, rangeFrom, rangeTo])

  useEffect(() => {
    loadSchedule()
  }, [loadSchedule])

  const handleDismissConflict = async (conflictId) => {
    setDismissingId(conflictId)
    try {
      await clinicApi.dismissCalendarConflict(tenant, conflictId)
      await loadSchedule()
    } catch (err) {
      setErrorMsg(err?.response?.data?.message || 'Failed to dismiss conflict')
    } finally {
      setDismissingId(null)
    }
  }

  const openConflicts = useMemo(
    () => (Array.isArray(calendarData?.conflicts) ? calendarData.conflicts : []),
    [calendarData?.conflicts]
  )
  const conflictApptIDs = useMemo(() => {
    const s = new Set()
    for (const cf of openConflicts) {
      if (cf.appointment_id) s.add(Number(cf.appointment_id))
    }
    return s
  }, [openConflicts])

  const appointments = useMemo(
    () => (Array.isArray(calendarData?.appointments) ? calendarData.appointments : []),
    [calendarData?.appointments]
  )
  const timeOffs = Array.isArray(calendarData?.time_off) ? calendarData.time_off : []
  const googleBusy = Array.isArray(calendarData?.google_busy) ? calendarData.google_busy : []

  const apptsById = useMemo(() => {
    const m = new Map()
    for (const ap of appointments) {
      m.set(Number(ap.id), ap)
    }
    return m
  }, [appointments])

  return (
    <div className="space-y-4">
      {/* Header & Controls */}
      <div className="bg-white border border-[#E6E7EB] rounded-2xl p-5 shadow-card flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h2 className="text-lg font-bold text-[#171923]">
              {isOwnScope ? 'My calendar' : 'Doctor schedule'}
            </h2>
            {isOwnScope && (
              <span className="rounded-full bg-[#EEF1FF] text-[#304BFF] px-2.5 py-0.5 text-[10px] font-bold">
                Own Scope
              </span>
            )}
          </div>
          <p className="text-xs text-[#707582]">
            Synced Booka bookings, clinic time off, private Google Busy blocks, and external conflict alerts.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <label className="sr-only" htmlFor="schedule-doctor-picker">
            Select Doctor
          </label>
          <select
            id="schedule-doctor-picker"
            aria-label="Select Doctor"
            disabled={isOwnScope && selectableDoctors.length <= 1}
            value={selectedDoctorId}
            onChange={(e) => setSelectedDoctorId(e.target.value)}
            className="border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs font-semibold bg-white disabled:bg-[#F5F5F0]"
          >
            {selectableDoctors.length === 0 ? (
              <option value="">No active doctors</option>
            ) : (
              selectableDoctors.map((doc) => (
                <option key={doc.id} value={String(doc.id)}>
                  {doc.name}
                </option>
              ))
            )}
          </select>

          <div className="inline-flex rounded-xl border border-[#E6E7EB] overflow-hidden">
            <button
              type="button"
              onClick={() => setMode('day')}
              aria-pressed={mode === 'day'}
              className={`px-3 py-1.5 text-xs font-semibold transition focus:outline-none focus:ring-2 focus:ring-inset focus:ring-[#304BFF] ${
                mode === 'day' ? 'bg-[#304BFF] text-white' : 'bg-white text-[#171923] hover:bg-[#F5F5F0]'
              }`}
            >
              Day
            </button>
            <button
              type="button"
              onClick={() => setMode('week')}
              aria-pressed={mode === 'week'}
              className={`px-3 py-1.5 text-xs font-semibold transition focus:outline-none focus:ring-2 focus:ring-inset focus:ring-[#304BFF] ${
                mode === 'week' ? 'bg-[#304BFF] text-white' : 'bg-white text-[#171923] hover:bg-[#F5F5F0]'
              }`}
            >
              Week
            </button>
          </div>

          <div className="inline-flex items-center gap-1">
            <button
              type="button"
              onClick={() => setAnchorDate(addDaysYMD(anchorDate, mode === 'day' ? -1 : -7))}
              aria-label="Previous period"
              className="px-2.5 py-1.5 rounded-xl border border-[#E6E7EB] text-xs font-semibold bg-white hover:bg-[#F5F5F0] focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
            >
              ← Prev
            </button>
            <button
              type="button"
              onClick={() => setAnchorDate(todayInNairobi || formatYMD(new Date()))}
              className="px-2.5 py-1.5 rounded-xl border border-[#E6E7EB] text-xs font-semibold bg-white hover:bg-[#F5F5F0] focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
            >
              Today
            </button>
            <button
              type="button"
              onClick={() => setAnchorDate(addDaysYMD(anchorDate, mode === 'day' ? 1 : 7))}
              aria-label="Next period"
              className="px-2.5 py-1.5 rounded-xl border border-[#E6E7EB] text-xs font-semibold bg-white hover:bg-[#F5F5F0] focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
            >
              Next →
            </button>
          </div>
        </div>
      </div>

      {/* Google Busy Error / General Error */}
      {calendarData?.google_busy_error && (
        <div role="alert" className="rounded-2xl border border-amber-300 bg-amber-50 px-4 py-3 text-xs text-amber-950 font-medium">
          <strong>Google Calendar Unavailable:</strong> {calendarData.google_busy_error}
        </div>
      )}
      {errorMsg && (
        <div role="alert" className="rounded-2xl border border-rose-300 bg-rose-50 px-4 py-3 text-xs text-rose-900 font-medium">
          {errorMsg}
        </div>
      )}

      {/* Needs Attention Conflict List */}
      {openConflicts.length > 0 && (
        <div className="bg-rose-50/70 border border-rose-200 rounded-2xl p-4 space-y-2.5">
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-bold uppercase tracking-wide text-rose-900">
              Needs Attention ({openConflicts.length} External Calendar Conflict{openConflicts.length > 1 ? 's' : ''})
            </h3>
            <span className="text-[11px] text-rose-800">
              External Google events overlap these Booka bookings (never auto-cancelled).
            </span>
          </div>
          <div className="space-y-2">
            {openConflicts.map((cf) => {
              const matchedAp = apptsById.get(Number(cf.appointment_id))
              return (
                <div
                  key={cf.id}
                  className="bg-white border border-rose-200 rounded-xl p-3 flex flex-wrap items-center justify-between gap-2 text-xs"
                >
                  <div>
                    <span className="font-bold text-[#171923]">
                      {cf.patient_name || `Appointment #${cf.appointment_id}`}
                    </span>{' '}
                    <span className="text-[#707582]">
                      on {cf.date} at {cf.time} (Google busy: {formatClockFromISO(cf.start)}–{formatClockFromISO(cf.end)})
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {canEdit && matchedAp && onRescheduleAppointment && (
                      <button
                        type="button"
                        onClick={() => onRescheduleAppointment(matchedAp)}
                        className="px-2.5 py-1 rounded-lg bg-[#304BFF] hover:bg-[#243CE0] text-white font-semibold focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
                      >
                        Reschedule
                      </button>
                    )}
                    {canCancel && matchedAp && onCancelAppointment && (
                      <button
                        type="button"
                        onClick={() => onCancelAppointment(matchedAp)}
                        className="px-2.5 py-1 rounded-lg bg-rose-600 hover:bg-rose-700 text-white font-semibold focus:outline-none focus:ring-2 focus:ring-rose-500"
                      >
                        Cancel
                      </button>
                    )}
                    {canEdit && (
                      <button
                        type="button"
                        disabled={dismissingId === cf.id}
                        onClick={() => handleDismissConflict(cf.id)}
                        className="px-2.5 py-1 rounded-lg border border-[#E6E7EB] text-[#171923] hover:bg-[#F5F5F0] font-semibold disabled:opacity-50 focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
                      >
                        {dismissingId === cf.id ? 'Dismissing...' : 'Dismiss'}
                      </button>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}

      {/* Legend */}
      <div className="flex flex-wrap items-center gap-4 px-2 text-[11px] text-[#707582]">
        <span className="inline-flex items-center gap-1.5">
          <span className="w-3 h-3 rounded bg-emerald-200 border border-emerald-400" /> Confirmed
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="w-3 h-3 rounded bg-amber-200 border border-amber-400" /> Pending
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span
            className="w-3 h-3 rounded border border-slate-400"
            style={{
              backgroundImage:
                'repeating-linear-gradient(45deg, #e2e8f0, #e2e8f0 3px, #ffffff 3px, #ffffff 6px)',
            }}
          />{' '}
          Time Off
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="w-3 h-3 rounded bg-slate-300 border border-slate-400" /> Busy (Google)
        </span>
      </div>

      {/* Day / Week Grid */}
      {loading ? (
        <div className="bg-white border border-[#E6E7EB] rounded-2xl p-8 text-center text-xs text-[#707582]">
          Loading schedule...
        </div>
      ) : (
        <div className={`grid gap-3 ${mode === 'day' ? 'grid-cols-1' : 'grid-cols-1 md:grid-cols-2 lg:grid-cols-7'}`}>
          {visibleDays.map((dayStr) => {
            const dayAppts = appointments.filter((a) => a.date === dayStr)
            const dayOffs = timeOffs.filter((o) => o.date === dayStr)
            const dayBusy = googleBusy.filter((b) => getDateFromISOInNairobi(b.start) === dayStr)
            const hasNothing = dayAppts.length === 0 && dayOffs.length === 0 && dayBusy.length === 0

            return (
              <div
                key={dayStr}
                className="bg-white border border-[#E6E7EB] rounded-2xl p-3 shadow-card space-y-2 min-h-[180px]"
              >
                <div className="border-b border-[#E6E7EB] pb-1.5 flex items-center justify-between">
                  <span className="text-xs font-bold text-[#171923]">{dayStr}</span>
                  {dayStr === todayInNairobi && (
                    <span className="rounded bg-[#EEF1FF] text-[#304BFF] px-1.5 py-0.5 text-[10px] font-bold">
                      Today
                    </span>
                  )}
                </div>

                {hasNothing ? (
                  <p className="text-[11px] text-[#707582] py-4 text-center">No scheduled items</p>
                ) : (
                  <div className="space-y-1.5">
                    {dayAppts.map((ap) => {
                      const hasConflict = conflictApptIDs.has(Number(ap.id))
                      const styleCls = APPT_STATUS_STYLES[ap.status] || APPT_STATUS_STYLES.confirmed
                      return (
                        <button
                          key={`appt-${ap.id}`}
                          type="button"
                          onClick={() => onSelectAppointment && onSelectAppointment(ap)}
                          aria-label={`${ap.time} ${ap.patient_name || 'Patient'} (${ap.status})${hasConflict ? ' Needs attention' : ''}`}
                          className={`w-full text-left rounded-xl border p-2 text-xs transition focus:outline-none focus:ring-2 focus:ring-[#304BFF] ${styleCls}`}
                        >
                          <div className="flex items-center justify-between gap-1 font-bold">
                            <span>{ap.time}</span>
                            {hasConflict && (
                              <span className="rounded-full bg-rose-600 text-white px-1.5 py-0.5 text-[9px] uppercase">
                                Conflict
                              </span>
                            )}
                          </div>
                          <div className="truncate font-semibold">{ap.patient_name}</div>
                          <div className="text-[10px] uppercase tracking-wide opacity-75">{ap.status}</div>
                        </button>
                      )
                    })}

                    {dayOffs.map((off) => (
                      <button
                        key={`off-${off.id}`}
                        type="button"
                        aria-label={`Time off ${off.start_time || 'All day'}${off.end_time ? ` to ${off.end_time}` : ''}`}
                        style={{
                          backgroundImage:
                            'repeating-linear-gradient(45deg, #f1f5f9, #f1f5f9 6px, #e2e8f0 6px, #e2e8f0 12px)',
                        }}
                        className="w-full text-left rounded-xl border border-slate-300 p-2 text-[11px] text-slate-800 font-semibold focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
                      >
                        <div>
                          Time Off · {off.start_time || '00:00'}–{off.end_time || '23:59'}
                        </div>
                        {off.reason && <div className="text-[10px] font-normal truncate">{off.reason}</div>}
                      </button>
                    ))}

                    {dayBusy.map((b, idx) => (
                      <button
                        key={`gbusy-${dayStr}-${idx}`}
                        type="button"
                        aria-label={`Busy (Google) ${formatClockFromISO(b.start)} to ${formatClockFromISO(b.end)}`}
                        className="w-full text-left rounded-xl border border-slate-300 bg-slate-200/80 p-2 text-[11px] font-semibold text-slate-700 focus:outline-none focus:ring-2 focus:ring-[#304BFF]"
                      >
                        Busy (Google) · {formatClockFromISO(b.start)}–{formatClockFromISO(b.end)}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
