"use client"

import { useEffect, useMemo, useState } from 'react'
import {
  ArrowRightLeft,
  CalendarDays,
  CheckCircle2,
  ClipboardList,
  ShieldCheck,
  Stethoscope,
  UserCheck,
  Users,
} from 'lucide-react'
import api from '../lib/api'
import { clinicApi } from '../services/clinicApi'
import { usePermissions } from '../context/PermissionContext'
import {
  SPECIALTY_OPTIONS,
  WEEKDAYS,
  parseWorkDaysSet,
  toggleWorkDayInString,
} from '../lib/doctorOptions'

const JOB_TITLES = [
  'Doctor',
  'Clinical Officer',
  'Nurse / Triage',
  'Receptionist',
  'Lab / Pharmacy',
  'Clinic Manager',
  'Clinic Administrator',
  'Staff',
]

const STEPS = [
  { id: 1, title: 'Your Profile', subtitle: 'Name, role & schedule link' },
  { id: 2, title: 'Your Workspace', subtitle: 'Clinical tools for your role' },
  { id: 3, title: 'Ready Checklist', subtitle: 'Confirm & get started' },
]

export default function UserOnboarding({
  tenant = 'default',
  userProfile = null,
  doctors = [],
  clinicName = '',
  onCompleted = null,
  onSkip = null,
}) {
  const { can } = usePermissions()
  const [step, setStep] = useState(1)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [calStatus, setCalStatus] = useState(null)
  const [calBusy, setCalBusy] = useState(false)

  useEffect(() => {
    let active = true
    clinicApi
      .getMyGoogleCalendarStatus(tenant)
      .then((res) => {
        if (active && res && typeof res === 'object') setCalStatus(res)
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [tenant])

  const handleConnectMyGoogleCal = async () => {
    setError('')
    setCalBusy(true)
    try {
      const returnTo = typeof window !== 'undefined' ? window.location.pathname : `/t/${tenant}/admin/dashboard`
      const res = await clinicApi.startMyGoogleCalendarConnect(tenant, returnTo)
      if (res?.auth_url && typeof window !== 'undefined') {
        window.location.href = res.auth_url
      }
    } catch (err) {
      setError(err?.response?.data?.message || 'Unable to start Google Calendar SSO')
    } finally {
      setCalBusy(false)
    }
  }

  const handleDisconnectMyGoogleCal = async () => {
    setError('')
    setCalBusy(true)
    try {
      await clinicApi.disconnectMyGoogleCalendar(tenant)
      setCalStatus((prev) => (prev ? { ...prev, connected: false, connected_email: '' } : prev))
      setSuccess('Disconnected your personal Google Calendar.')
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to disconnect Google Calendar')
    } finally {
      setCalBusy(false)
    }
  }

  const inferredTitle = useMemo(() => {
    if (userProfile?.job_title) return userProfile.job_title
    if (userProfile?.doctor_id) return 'Doctor'
    if (userProfile?.role === 'tenant_admin') return 'Clinic Administrator'
    return 'Doctor'
  }, [userProfile])

  const [form, setForm] = useState({
    full_name: userProfile?.full_name || '',
    job_title: inferredTitle,
    specialty: userProfile?.specialty || '',
    phone: userProfile?.phone || '',
    doctor_id: userProfile?.doctor_id ? String(userProfile.doctor_id) : '',
    work_days: 'Mon,Tue,Wed,Thu,Fri',
    work_start: '09:00',
    work_end: '17:00',
    slot_minutes: 30,
  })

  useEffect(() => {
    if (!userProfile) return
    setForm((prev) => ({
      ...prev,
      full_name: userProfile.full_name || prev.full_name,
      job_title: userProfile.job_title || (userProfile.doctor_id ? 'Doctor' : prev.job_title),
      specialty: userProfile.specialty || prev.specialty,
      phone: userProfile.phone || prev.phone,
      doctor_id: userProfile.doctor_id ? String(userProfile.doctor_id) : prev.doctor_id,
    }))
  }, [userProfile])

  const linkedDoctor = useMemo(
    () => doctors.find((d) => String(d.id) === String(form.doctor_id)) || null,
    [doctors, form.doctor_id]
  )

  useEffect(() => {
    if (!linkedDoctor) return
    setForm((prev) => ({
      ...prev,
      full_name: prev.full_name || linkedDoctor.name || '',
      specialty: prev.specialty || linkedDoctor.specialty || '',
      work_days: linkedDoctor.work_days || prev.work_days,
      work_start: linkedDoctor.work_start || prev.work_start,
      work_end: linkedDoctor.work_end || prev.work_end,
      slot_minutes: linkedDoctor.slot_minutes || prev.slot_minutes,
    }))
  }, [linkedDoctor])

  const selectedWorkDays = parseWorkDaysSet(form.work_days)

  const handleSaveStep1 = async (e) => {
    e.preventDefault()
    setError('')
    setSuccess('')
    if (!form.full_name.trim() || form.full_name.trim().length < 2) {
      setError('Please enter your full name (at least 2 characters).')
      return
    }
    setSaving(true)
    try {
      const payload = {
        full_name: form.full_name.trim(),
        job_title: form.job_title,
        specialty: form.specialty.trim(),
        phone: form.phone.trim(),
        doctor_id: form.doctor_id ? Number(form.doctor_id) : 0,
      }
      if (form.doctor_id) {
        payload.work_days = form.work_days
        payload.work_start = form.work_start
        payload.work_end = form.work_end
        payload.slot_minutes = Number(form.slot_minutes) || 30
      }
      await api.patch(`/t/${tenant}/me/onboarding`, payload)
      setSuccess('Your profile details have been saved.')
      setStep(2)
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to save your personal profile')
    } finally {
      setSaving(false)
    }
  }

  const handleCompleteUserOnboarding = async () => {
    setError('')
    setSuccess('')
    setSaving(true)
    try {
      const payload = {
        full_name: form.full_name.trim() || userProfile?.email || 'Team Member',
        job_title: form.job_title,
        specialty: form.specialty.trim(),
        phone: form.phone.trim(),
        doctor_id: form.doctor_id ? Number(form.doctor_id) : 0,
        user_onboarding_completed: true,
      }
      if (form.doctor_id) {
        payload.work_days = form.work_days
        payload.work_start = form.work_start
        payload.work_end = form.work_end
        payload.slot_minutes = Number(form.slot_minutes) || 30
      }
      const res = await api.patch(`/t/${tenant}/me/onboarding`, payload)
      onCompleted?.(res?.data || { ...userProfile, ...payload })
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to complete onboarding')
    } finally {
      setSaving(false)
    }
  }

  const workspaceCapabilities = useMemo(() => {
    const items = []
    if (can('appointments.view') || userProfile?.role === 'tenant_admin') {
      items.push({
        icon: ArrowRightLeft,
        title: 'Hospital Patient Flow',
        desc: 'Receive patients from Triage, review vitals, route to Lab or Pharmacy, and discharge visits cleanly.',
      })
      items.push({
        icon: CalendarDays,
        title: 'Appointments & Schedules',
        desc: 'View today’s consultations in Table, List, or Calendar mode and update visit statuses.',
      })
      items.push({
        icon: ClipboardList,
        title: 'Visits & Patient 360',
        desc: 'Review longitudinal visit history, allergies, prescriptions, and clinical notes per patient.',
      })
    }
    if (can('doctors.view') || userProfile?.role === 'tenant_admin') {
      items.push({
        icon: Stethoscope,
        title: 'Doctors & Availability',
        desc: 'Inspect shift hours, time-off dates, and upcoming consultation queues across the clinic.',
      })
    }
    if (can('settings.manage') || userProfile?.role === 'tenant_admin') {
      items.push({
        icon: Users,
        title: 'Clinic Setup & Team Access',
        desc: 'Manage clinic profile branding, WhatsApp integration, and staff permissions.',
      })
    }
    if (items.length === 0) {
      items.push({
        icon: UserCheck,
        title: 'Workspace Member Access',
        desc: 'Ask your clinic administrator if you need additional clinical or scheduling permissions.',
      })
    }
    return items
  }, [can, userProfile?.role])

  return (
    <div
      className="bg-white border border-[#E6E7EB] rounded-2xl shadow-card overflow-hidden"
      data-testid="user-onboarding"
    >
      {/* Header */}
      <div className="bg-[#142157] px-6 py-5 text-white flex flex-wrap items-center justify-between gap-3">
        <div>
          <span className="inline-block text-[11px] font-bold uppercase tracking-wider bg-[#D6FF3D] text-[#171923] px-2.5 py-0.5 rounded-full mb-1.5">
            Personal Onboarding
          </span>
          <h2 className="text-xl font-bold">
            Welcome to {clinicName || tenant}
            {form.full_name ? `, ${form.full_name}` : ''}
          </h2>
          <p className="text-xs text-blue-200 mt-0.5">
            Set up your personal profile, clinical role, and schedule preferences in 3 quick steps.
          </p>
        </div>
        {onSkip && (
          <button
            type="button"
            onClick={onSkip}
            className="px-3 py-1.5 text-xs font-semibold bg-white/15 hover:bg-white/25 text-white rounded-xl border border-white/20 transition"
          >
            Skip for now
          </button>
        )}
      </div>

      {/* Stepper */}
      <div className="grid grid-cols-1 sm:grid-cols-3 border-b border-[#E6E7EB] bg-[#F5F5F0]/70">
        {STEPS.map((s) => {
          const isCurrent = step === s.id
          const isDone = step > s.id
          return (
            <button
              key={s.id}
              type="button"
              onClick={() => setStep(s.id)}
              className={`text-left px-4 py-3 border-b-2 transition flex items-center gap-2.5 ${
                isCurrent
                  ? 'border-[#304BFF] bg-white text-[#304BFF]'
                  : isDone
                    ? 'border-emerald-500 text-[#171923] hover:bg-white/60'
                    : 'border-transparent text-[#707582] hover:bg-white/60'
              }`}
            >
              <span
                className={`w-6 h-6 rounded-full text-xs font-bold flex items-center justify-center shrink-0 ${
                  isCurrent
                    ? 'bg-[#304BFF] text-white'
                    : isDone
                      ? 'bg-emerald-600 text-white'
                      : 'bg-[#E6E7EB] text-[#707582]'
                }`}
              >
                {isDone ? '✓' : s.id}
              </span>
              <div className="min-w-0">
                <div className="text-xs font-bold truncate">{s.title}</div>
                <div className="text-[11px] text-[#707582] truncate">{s.subtitle}</div>
              </div>
            </button>
          )
        })}
      </div>

      <div className="p-6 space-y-5">
        {error && (
          <div className="p-3 rounded-xl bg-rose-50 border border-rose-200 text-rose-700 text-xs font-medium">
            {error}
          </div>
        )}
        {success && (
          <div className="p-3 rounded-xl bg-emerald-50 border border-emerald-200 text-emerald-700 text-xs font-medium">
            {success}
          </div>
        )}

        {/* STEP 1: PERSONAL PROFILE & LINKED DOCTOR SCHEDULE */}
        {step === 1 && (
          <form onSubmit={handleSaveStep1} className="space-y-4">
            <div>
              <h3 className="text-base font-bold text-[#171923]">1. Personal Profile &amp; Clinical Role</h3>
              <p className="text-xs text-[#707582]">
                Let your team know who you are and optionally link your account to your clinic doctor schedule.
              </p>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label htmlFor="user-onboard-name" className="block text-xs font-semibold text-[#171923] mb-1">
                  Full Name *
                </label>
                <input
                  id="user-onboard-name"
                  type="text"
                  required
                  value={form.full_name}
                  onChange={(e) => setForm({ ...form, full_name: e.target.value })}
                  placeholder="e.g. Dr. Sarah Jenkins"
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>

              <div>
                <label htmlFor="user-onboard-title" className="block text-xs font-semibold text-[#171923] mb-1">
                  Role / Job Title
                </label>
                <select
                  id="user-onboard-title"
                  value={form.job_title}
                  onChange={(e) => setForm({ ...form, job_title: e.target.value })}
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                >
                  {JOB_TITLES.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label htmlFor="user-onboard-specialty" className="block text-xs font-semibold text-[#171923] mb-1">
                  Clinical Specialty / Department
                </label>
                <input
                  id="user-onboard-specialty"
                  list="user-specialty-list"
                  type="text"
                  value={form.specialty}
                  onChange={(e) => setForm({ ...form, specialty: e.target.value })}
                  placeholder="e.g. General Practice, Cardiology, Triage"
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm focus:border-[#304BFF] focus:outline-none"
                />
                <datalist id="user-specialty-list">
                  {SPECIALTY_OPTIONS.map((spec) => (
                    <option key={spec} value={spec} />
                  ))}
                </datalist>
              </div>

              <div>
                <label htmlFor="user-onboard-phone" className="block text-xs font-semibold text-[#171923] mb-1">
                  Direct / Work Phone
                </label>
                <input
                  id="user-onboard-phone"
                  type="text"
                  value={form.phone}
                  onChange={(e) => setForm({ ...form, phone: e.target.value })}
                  placeholder="e.g. +254 712 345 678"
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>

            {doctors.length > 0 && (
              <div className="rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0]/70 p-4 space-y-3">
                <div>
                  <label htmlFor="user-onboard-doctor-link" className="block text-xs font-bold text-[#171923] mb-1">
                    Link to Doctor Profile (For Doctors &amp; Clinicians)
                  </label>
                  <select
                    id="user-onboard-doctor-link"
                    value={form.doctor_id}
                    onChange={(e) => setForm({ ...form, doctor_id: e.target.value })}
                    className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                  >
                    <option value="">Not a doctor / do not link</option>
                    {doctors.map((d) => (
                      <option key={d.id} value={d.id}>
                        {d.name} {d.specialty ? `(${d.specialty})` : ''}
                      </option>
                    ))}
                  </select>
                </div>

                {form.doctor_id && (
                  <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-1">
                    <div>
                      <span className="block text-xs font-semibold text-[#171923] mb-1">My Shift Days</span>
                      <div className="flex flex-wrap gap-1">
                        {WEEKDAYS.map((day) => {
                          const active = selectedWorkDays.has(day)
                          return (
                            <button
                              key={day}
                              type="button"
                              onClick={() =>
                                setForm((prev) => ({
                                  ...prev,
                                  work_days: toggleWorkDayInString(prev.work_days, day),
                                }))
                              }
                              className={`px-2 py-1 rounded-lg text-[11px] font-semibold border transition ${
                                active
                                  ? 'bg-[#304BFF] text-white border-[#304BFF]'
                                  : 'bg-white text-[#707582] border-[#E6E7EB] hover:bg-[#F5F5F0]'
                              }`}
                            >
                              {day}
                            </button>
                          )
                        })}
                      </div>
                    </div>
                    <div>
                      <label htmlFor="user-work-start" className="block text-xs font-semibold text-[#171923] mb-1">
                        Shift Start
                      </label>
                      <input
                        id="user-work-start"
                        type="time"
                        value={form.work_start}
                        onChange={(e) => setForm({ ...form, work_start: e.target.value })}
                        className="w-full border border-[#E6E7EB] rounded-xl p-2 text-sm bg-white"
                      />
                    </div>
                    <div>
                      <label htmlFor="user-work-end" className="block text-xs font-semibold text-[#171923] mb-1">
                        Shift End
                      </label>
                      <input
                        id="user-work-end"
                        type="time"
                        value={form.work_end}
                        onChange={(e) => setForm({ ...form, work_end: e.target.value })}
                        className="w-full border border-[#E6E7EB] rounded-xl p-2 text-sm bg-white"
                      />
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* Individual Google Calendar SSO Sync */}
            <div
              className="rounded-2xl border border-[#BECBFF] bg-[#EEF1FF]/70 p-4 flex flex-wrap items-center justify-between gap-3"
              data-testid="my-google-calendar-card"
            >
              <div>
                <div className="text-xs font-bold text-[#171923]">
                  My Google Calendar (Individual SSO Sync)
                </div>
                <div className="text-[11px] text-[#707582] mt-0.5">
                  {calStatus?.can_sync_own_calendar === false
                    ? 'Personal Google Calendar syncing has been disabled for your account by your clinic administrator.'
                    : calStatus?.connected
                      ? `Synced with ${calStatus.connected_email || calStatus.calendar_id} • Bookings sync to both your personal calendar and the clinic calendar.`
                      : 'Connect your personal Google account via SSO so your assigned appointments sync to both your personal calendar and the clinic calendar.'}
                </div>
              </div>
              {calStatus?.can_sync_own_calendar !== false && (
                <div className="flex items-center gap-2">
                  {calStatus?.connected && (
                    <button
                      type="button"
                      disabled={calBusy}
                      onClick={handleDisconnectMyGoogleCal}
                      className="px-3 py-2 rounded-xl border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] text-xs font-semibold text-[#171923]"
                    >
                      Disconnect
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={calBusy}
                    onClick={handleConnectMyGoogleCal}
                    className="px-3.5 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold shadow-sm transition disabled:opacity-60"
                  >
                    {calStatus?.connected ? 'Reconnect Google Calendar' : 'Connect My Google Calendar'}
                  </button>
                </div>
              )}
            </div>

            <div className="flex justify-end pt-2">
              <button
                type="submit"
                disabled={saving}
                className="px-5 py-2.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-sm font-semibold shadow-sm transition disabled:opacity-60"
              >
                {saving ? 'Saving...' : 'Save & Continue'}
              </button>
            </div>
          </form>
        )}

        {/* STEP 2: YOUR WORKSPACE TOOLS */}
        {step === 2 && (
          <div className="space-y-4">
            <div>
              <h3 className="text-base font-bold text-[#171923]">2. Your Role Workspace Tools</h3>
              <p className="text-xs text-[#707582]">
                Here are the modules active for your account ({form.job_title}) inside {clinicName || tenant}.
              </p>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
              {workspaceCapabilities.map((item) => {
                const Icon = item.icon
                return (
                  <div
                    key={item.title}
                    className="rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0]/50 p-4 flex items-start gap-3"
                  >
                    <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-[#EEF1FF] text-[#304BFF]">
                      <Icon className="h-4 w-4" />
                    </div>
                    <div>
                      <div className="text-xs font-bold text-[#171923]">{item.title}</div>
                      <p className="text-[11px] text-[#707582] mt-0.5 leading-relaxed">{item.desc}</p>
                    </div>
                  </div>
                )
              })}
            </div>

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStep(1)}
                className="px-4 py-2 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                Back
              </button>
              <button
                type="button"
                onClick={() => setStep(3)}
                className="px-5 py-2.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-sm font-semibold shadow-sm"
              >
                Continue to Checklist
              </button>
            </div>
          </div>
        )}

        {/* STEP 3: READY CHECKLIST */}
        {step === 3 && (
          <div className="space-y-4">
            <div>
              <h3 className="text-base font-bold text-[#171923]">3. Ready to Start Your Shift</h3>
              <p className="text-xs text-[#707582]">
                Review your personal profile settings before entering your clinic workspace.
              </p>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3 flex items-center justify-between">
                <span className="text-[#707582]">Full Name</span>
                <span className="font-bold text-[#171923]">{form.full_name || userProfile?.email}</span>
              </div>
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3 flex items-center justify-between">
                <span className="text-[#707582]">Role / Title</span>
                <span className="font-bold text-[#304BFF]">{form.job_title}</span>
              </div>
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3 flex items-center justify-between">
                <span className="text-[#707582]">Linked Doctor Schedule</span>
                <span className="font-bold text-[#171923]">
                  {linkedDoctor ? `${linkedDoctor.name} (${form.work_start}-${form.work_end})` : 'None linked'}
                </span>
              </div>
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3 flex items-center justify-between">
                <span className="text-[#707582]">Google Calendar Sync</span>
                <span className={`font-bold ${calStatus?.connected ? 'text-emerald-700' : 'text-[#707582]'}`}>
                  {calStatus?.connected
                    ? `Synced (${calStatus.connected_email || 'Google'})`
                    : calStatus?.can_sync_own_calendar === false
                      ? 'Restricted by Admin'
                      : 'Optional (Connect via SSO above)'}
                </span>
              </div>
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3 flex items-center justify-between">
                <span className="text-[#707582]">Visibility Scope</span>
                <span className="font-bold text-[#304BFF]">
                  {(calStatus?.calendar_scope || userProfile?.calendar_scope) === 'own'
                    ? 'Own Schedule Only'
                    : 'Clinic-Wide Schedule'}
                </span>
              </div>
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3 flex items-center justify-between">
                <span className="text-[#707582]">Account Security</span>
                <span className="inline-flex items-center gap-1 font-bold text-emerald-700">
                  <ShieldCheck className="h-3.5 w-3.5" />
                  Verified Session
                </span>
              </div>
            </div>

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStep(2)}
                className="px-4 py-2 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                Back
              </button>
              <button
                type="button"
                disabled={saving}
                onClick={handleCompleteUserOnboarding}
                className="inline-flex items-center gap-1.5 px-5 py-2.5 rounded-xl bg-emerald-600 hover:bg-emerald-700 text-white text-sm font-semibold shadow-sm disabled:opacity-60"
              >
                <CheckCircle2 className="h-4 w-4" />
                {saving ? 'Completing...' : 'Complete Personal Onboarding'}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
