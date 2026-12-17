"use client"
import React, { useEffect, useState, useCallback } from 'react'
import api from '../lib/api'
import { usePermissions } from '../context/PermissionContext'
import ClinicLogo from './common/ClinicLogo'
import { compressLogoFile, notifyClinicBrandingUpdated } from '../lib/useClinicFavicon'
import {
  SPECIALTY_OPTIONS,
  SUGGESTED_VISIT_REASONS,
  WEEKDAYS,
  PROVIDER_TYPES,
  TIMEZONE_OPTIONS,
  INITIAL_DOCTOR_FORM,
  parseWorkDaysSet,
  toggleWorkDayInString,
} from '../lib/doctorOptions'

const QUICK_REASONS = SUGGESTED_VISIT_REASONS

const DEFAULT_ONBOARDING_PLANS = [
  { id: 'starter', name: 'Starter', monthly_credits: 50, price_kes: 1000, manual_only: false },
  { id: 'growth', name: 'Growth', monthly_credits: 150, price_kes: 2500, manual_only: false },
  { id: 'clinic', name: 'Clinic', monthly_credits: 400, price_kes: 6000, manual_only: false },
  { id: 'group', name: 'Group', monthly_credits: 0, price_kes: 0, manual_only: true },
]

const STEPS = [
  { id: 1, title: 'Clinic Profile', subtitle: 'Details & hours' },
  { id: 2, title: 'Doctors', subtitle: 'Practitioners & shifts' },
  { id: 3, title: 'Visit Reasons & Safety', subtitle: 'Booking types & emergency' },
  { id: 4, title: 'WhatsApp Setup', subtitle: 'Omnichannel reception' },
  { id: 5, title: 'Subscription & Trial', subtitle: '14-day free trial & plans' },
  { id: 6, title: 'Launch Booking', subtitle: 'Review & go live' },
]

export default function ClinicOnboarding({
  tenant = 'default',
  initialData = null,
  onCompleted = null,
  onSkip = null,
  onDoctorsChanged = null,
}) {
  const { can, user } = usePermissions()
  const isTenantAdmin = user?.role === 'tenant_admin'
  const canManageSettings = isTenantAdmin || can('settings.manage')
  const canManageDoctors = isTenantAdmin || can('doctors.manage')
  const canManageReasons = isTenantAdmin || can('reasons.manage')

  const [step, setStep] = useState(initialData?.onboarding_step || 1)
  const [loading, setLoading] = useState(!initialData)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [copiedLink, setCopiedLink] = useState(false)

  const [profile, setProfile] = useState({
    name: initialData?.settings?.name || initialData?.tenant_name || '',
    provider_type: initialData?.settings?.provider_type || 'clinic',
    phone: initialData?.settings?.phone || '',
    whatsapp_number: initialData?.settings?.whatsapp_number || '',
    address: initialData?.settings?.address || '',
    business_hours: initialData?.settings?.business_hours || 'Mon-Fri 08:00 - 17:00',
    timezone: initialData?.settings?.timezone || 'Africa/Nairobi',
    description: initialData?.settings?.description || '',
    logo_url: initialData?.settings?.logo_url || '',
    emergency_number: initialData?.settings?.emergency_number || '',
    emergency_message: initialData?.settings?.emergency_message || '',
    booking_link_enabled: initialData?.settings?.booking_link_enabled ?? true,
    ai_receptionist_enabled: initialData?.settings?.ai_receptionist_enabled ?? true,
    privacy_url: initialData?.settings?.privacy_url || '',
    chatwoot_enabled: Boolean(initialData?.settings?.chatwoot_enabled),
    chatwoot_base_url: initialData?.settings?.chatwoot_base_url || 'https://app.chatwoot.com',
    chatwoot_api_token: initialData?.settings?.chatwoot_api_token || '',
    chatwoot_account_id: initialData?.settings?.chatwoot_account_id ? String(initialData.settings.chatwoot_account_id) : '',
    chatwoot_inbox_id: initialData?.settings?.chatwoot_inbox_id ? String(initialData.settings.chatwoot_inbox_id) : '',
    chatwoot_webhook_secret: initialData?.settings?.chatwoot_webhook_secret || '',
    baseline_no_show_percent: initialData?.settings?.baseline_no_show_percent ?? '',
  })

  const [doctors, setDoctors] = useState([])
  const [doctorForm, setDoctorForm] = useState(INITIAL_DOCTOR_FORM)
  const [customSpecialtyMode, setCustomSpecialtyMode] = useState(false)
  const [doctorBusy, setDoctorBusy] = useState(false)

  const [reasons, setReasons] = useState([])
  const [newReason, setNewReason] = useState('')
  const [reasonBusy, setReasonBusy] = useState(false)

  const [whatsappTestResult, setWhatsappTestResult] = useState(null)
  const [testingWhatsapp, setTestingWhatsapp] = useState(false)

  const [billingInfo, setBillingInfo] = useState(null)
  const [billingCatalog, setBillingCatalog] = useState(null)
  const [subscribingPlan, setSubscribingPlan] = useState('')
  const [subscribePhone, setSubscribePhone] = useState('')
  const [selectedMpesaPlan, setSelectedMpesaPlan] = useState(null)

  const loadOnboardingResources = useCallback(async () => {
    setError('')
    try {
      const [onboardRes, docRes, reasonRes, billRes, catRes] = await Promise.all([
        api.get(`/t/${tenant}/admin/onboarding`).catch(() => ({ data: null })),
        api.get(`/t/${tenant}/admin/doctors`).catch(() => ({ data: [] })),
        api.get(`/t/${tenant}/admin/reasons`).catch(() => ({ data: [] })),
        api.get(`/t/${tenant}/admin/billing`).catch(() => ({ data: null })),
        api.get(`/t/${tenant}/admin/billing/catalog`).catch(() => ({ data: null })),
      ])

      const ob = onboardRes?.data
      if (ob && typeof ob === 'object' && !Array.isArray(ob)) {
        const s = ob.settings || {}
        setProfile({
          name: s.name || ob.tenant_name || '',
          provider_type: s.provider_type || 'clinic',
          phone: s.phone || '',
          whatsapp_number: s.whatsapp_number || '',
          address: s.address || '',
          business_hours: s.business_hours || 'Mon-Fri 08:00 - 17:00',
          timezone: s.timezone || 'Africa/Nairobi',
          description: s.description || '',
          logo_url: s.logo_url || '',
          baseline_no_show_percent: s.baseline_no_show_percent ?? '',
          emergency_number: s.emergency_number || '',
          emergency_message: s.emergency_message || '',
          booking_link_enabled: s.booking_link_enabled ?? true,
          ai_receptionist_enabled: s.ai_receptionist_enabled ?? true,
          privacy_url: s.privacy_url || '',
          chatwoot_enabled: Boolean(s.chatwoot_enabled),
          chatwoot_base_url: s.chatwoot_base_url || 'https://app.chatwoot.com',
          chatwoot_api_token: s.chatwoot_api_token || '',
          chatwoot_account_id: s.chatwoot_account_id ? String(s.chatwoot_account_id) : '',
          chatwoot_inbox_id: s.chatwoot_inbox_id ? String(s.chatwoot_inbox_id) : '',
          chatwoot_webhook_secret: s.chatwoot_webhook_secret || '',
        })
        if (ob.onboarding_step && ob.onboarding_step >= 1 && ob.onboarding_step <= 6) {
          setStep(ob.onboarding_step)
        }
      }

      setDoctors(Array.isArray(docRes?.data) ? docRes.data : [])
      setReasons(Array.isArray(reasonRes?.data) ? reasonRes.data : [])
      if (billRes?.data && !Array.isArray(billRes.data) && typeof billRes.data === 'object') {
        setBillingInfo(billRes.data)
      }
      if (catRes?.data && !Array.isArray(catRes.data) && typeof catRes.data === 'object') {
        setBillingCatalog(catRes.data)
      }
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to load onboarding data')
    } finally {
      setLoading(false)
    }
  }, [tenant])

  useEffect(() => {
    loadOnboardingResources()
  }, [loadOnboardingResources])

  const selectedWorkDays = parseWorkDaysSet(doctorForm.work_days)

  const handleSaveStep1 = async (e) => {
    e.preventDefault()
    setError('')
    setSuccess('')

    if (!profile.name.trim() || profile.name.trim().length < 2) {
      setError('Clinic name must be at least 2 characters.')
      return
    }

    setSaving(true)
    try {
      if (canManageSettings) {
        await api.patch(`/t/${tenant}/admin/settings`, {
          name: profile.name.trim(),
          provider_type: profile.provider_type,
          phone: profile.phone.trim(),
          whatsapp_number: profile.whatsapp_number.trim(),
          address: profile.address.trim(),
          business_hours: profile.business_hours.trim(),
          timezone: profile.timezone,
          description: profile.description.trim(),
          logo_url: (profile.logo_url || '').trim(),
          ...(profile.baseline_no_show_percent !== '' && profile.baseline_no_show_percent !== null && profile.baseline_no_show_percent !== undefined
            ? { baseline_no_show_percent: Number(profile.baseline_no_show_percent) }
            : {}),
          onboarding_step: 2,
        })
        notifyClinicBrandingUpdated({
          name: profile.name.trim(),
          logo_url: (profile.logo_url || '').trim(),
        })
      }
      setStep(2)
      setSuccess('Clinic profile saved.')
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to save clinic profile')
    } finally {
      setSaving(false)
    }
  }

  const handleAddDoctor = async (e) => {
    e.preventDefault()
    if (!canManageDoctors) return
    setError('')
    setSuccess('')

    if (!doctorForm.name.trim()) {
      setError('Doctor name is required.')
      return
    }

    setDoctorBusy(true)
    try {
      const payload = {
        ...doctorForm,
        slot_minutes: Number(doctorForm.slot_minutes) || 30,
        consultation_fee: Number(doctorForm.consultation_fee) || 0,
        branch_id: doctorForm.branch_id ? Number(doctorForm.branch_id) : null,
      }
      const createRes = await api.post(`/t/${tenant}/admin/doctors`, payload)
      const created = createRes?.data
      const docRes = await api.get(`/t/${tenant}/admin/doctors`).catch(() => ({ data: null }))
      const refreshed = Array.isArray(docRes?.data)
        ? docRes.data
        : created && created.name
          ? [...doctors, created]
          : doctors

      setDoctors(refreshed)
      setDoctorForm(INITIAL_DOCTOR_FORM)
      setCustomSpecialtyMode(false)
      setSuccess(`Added ${created?.name || doctorForm.name} to your clinic!`)
      onDoctorsChanged?.(refreshed)
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to add doctor')
    } finally {
      setDoctorBusy(false)
    }
  }

  const handleStep2Continue = async () => {
    setError('')
    setSuccess('')
    setSaving(true)
    try {
      if (canManageSettings) {
        await api.patch(`/t/${tenant}/admin/onboarding`, { onboarding_step: 3 }).catch(() => {})
      }
      setStep(3)
    } finally {
      setSaving(false)
    }
  }

  const addReasonLabel = async (label) => {
    const clean = label.trim()
    if (!clean || !canManageReasons) return
    setError('')
    setSuccess('')
    setReasonBusy(true)
    try {
      await api.post(`/t/${tenant}/admin/reasons`, { label: clean })
      const reasonRes = await api.get(`/t/${tenant}/admin/reasons`).catch(() => ({ data: null }))
      if (Array.isArray(reasonRes?.data)) {
        setReasons(reasonRes.data)
      } else {
        setReasons((prev) => [...prev, { id: Date.now(), label: clean, active: true }])
      }
      setNewReason('')
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to add visit reason')
    } finally {
      setReasonBusy(false)
    }
  }

  const toggleOnboardingReason = async (r) => {
    if (!canManageReasons || !r?.id) return
    setError('')
    setReasonBusy(true)
    try {
      await api.patch(`/t/${tenant}/admin/reasons/${r.id}`, { active: r.active === false })
      const reasonRes = await api.get(`/t/${tenant}/admin/reasons`).catch(() => ({ data: null }))
      if (Array.isArray(reasonRes?.data)) setReasons(reasonRes.data)
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to update visit reason')
    } finally {
      setReasonBusy(false)
    }
  }

  const deleteOnboardingReason = async (r) => {
    if (!canManageReasons || !r?.id) return
    setError('')
    setReasonBusy(true)
    try {
      await api.delete(`/t/${tenant}/admin/reasons/${r.id}`)
      setReasons((prev) => prev.filter((item) => item.id !== r.id))
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to delete visit reason')
    } finally {
      setReasonBusy(false)
    }
  }

  const handleSaveStep3 = async (e) => {
    e.preventDefault()
    setError('')
    setSuccess('')
    setSaving(true)
    try {
      if (canManageSettings) {
        await api.patch(`/t/${tenant}/admin/settings`, {
          emergency_number: profile.emergency_number.trim(),
          emergency_message: profile.emergency_message.trim(),
          onboarding_step: 4,
        })
      }
      setStep(4)
      setSuccess('Safety & visit settings saved.')
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to save emergency settings')
    } finally {
      setSaving(false)
    }
  }

  const handleSaveStep4WhatsApp = async (e) => {
    e.preventDefault()
    setError('')
    setSuccess('')
    setSaving(true)
    try {
      if (canManageSettings) {
        await api.patch(`/t/${tenant}/admin/settings`, {
          whatsapp_number: profile.whatsapp_number.trim(),
          ai_receptionist_enabled: profile.ai_receptionist_enabled,
          chatwoot_enabled: profile.chatwoot_enabled,
          chatwoot_base_url: profile.chatwoot_base_url.trim(),
          chatwoot_api_token: profile.chatwoot_api_token.trim(),
          chatwoot_account_id: profile.chatwoot_account_id ? parseInt(profile.chatwoot_account_id, 10) : 0,
          chatwoot_inbox_id: profile.chatwoot_inbox_id ? parseInt(profile.chatwoot_inbox_id, 10) : 0,
          chatwoot_webhook_secret: profile.chatwoot_webhook_secret.trim(),
          onboarding_step: 5,
        })
      }
      setStep(5)
      setSuccess('WhatsApp integration settings saved.')
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to save WhatsApp integration settings')
    } finally {
      setSaving(false)
    }
  }

  const handleTestWhatsapp = async () => {
    setWhatsappTestResult(null)
    setTestingWhatsapp(true)
    try {
      const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/test`, {
        base_url: profile.chatwoot_base_url.trim(),
        api_token: profile.chatwoot_api_token.trim(),
        account_id: profile.chatwoot_account_id ? parseInt(profile.chatwoot_account_id, 10) : 0,
      })
      setWhatsappTestResult({ ok: true, message: res.data?.message || 'WhatsApp / Chatwoot connection succeeded!' })
    } catch (err) {
      setWhatsappTestResult({
        ok: false,
        message: err?.response?.data?.message || 'Connection test failed; verify Base URL, API Token, and Account ID.',
      })
    } finally {
      setTestingWhatsapp(false)
    }
  }

  const handleContinueSubscriptionStep = async () => {
    setError('')
    setSuccess('')
    setSaving(true)
    try {
      if (canManageSettings) {
        await api.patch(`/t/${tenant}/admin/onboarding`, { onboarding_step: 6 }).catch(() => {})
      }
      setStep(6)
    } finally {
      setSaving(false)
    }
  }

  const handleStartPlanCheckout = async (plan, channel) => {
    setError('')
    setSuccess('')
    setSubscribingPlan(`${plan.id}:${channel}`)
    try {
      if (channel === 'card') {
        const res = await api.post(`/t/${tenant}/admin/billing/checkout/paystack`, {
          kind: 'plan',
          item: plan.id,
          channel: 'card',
        })
        const url = res?.data?.authorization_url
        if (url && typeof window !== 'undefined' && window.open) {
          window.open(url, '_blank', 'noopener,noreferrer')
        }
        setSuccess(
          url
            ? `Paystack checkout ready for ${plan.name} Plan. Complete payment in the opened window or proceed with your 14-day trial.`
            : `Checkout initiated for ${plan.name} Plan.`
        )
      } else {
        setSelectedMpesaPlan(plan)
      }
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to initiate subscription checkout')
    } finally {
      setSubscribingPlan('')
    }
  }

  const handleSendMpesaPlanStk = async (e) => {
    e.preventDefault()
    if (!selectedMpesaPlan || !subscribePhone.trim()) return
    setError('')
    setSuccess('')
    setSubscribingPlan(`${selectedMpesaPlan.id}:mpesa_submit`)
    try {
      const res = await api.post(`/t/${tenant}/admin/billing/checkout/mpesa`, {
        kind: 'plan',
        item: selectedMpesaPlan.id,
        phone: subscribePhone.trim(),
      })
      setSuccess(
        `M-Pesa prompt sent to ${res?.data?.masked_phone || 'your phone'} for ${selectedMpesaPlan.name} Plan. Enter your M-Pesa PIN to activate.`
      )
      setSelectedMpesaPlan(null)
      setSubscribePhone('')
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to send M-Pesa prompt')
    } finally {
      setSubscribingPlan('')
    }
  }

  const handleCompleteOnboarding = async () => {
    setError('')
    setSuccess('')
    setSaving(true)
    try {
      if (canManageSettings) {
        await api.patch(`/t/${tenant}/admin/settings`, {
          booking_link_enabled: profile.booking_link_enabled,
          ai_receptionist_enabled: profile.ai_receptionist_enabled,
          privacy_url: profile.privacy_url.trim(),
          onboarding_completed: true,
          onboarding_step: 6,
        })
      }
      onDoctorsChanged?.(doctors)
      onCompleted?.()
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to complete clinic onboarding')
    } finally {
      setSaving(false)
    }
  }

  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  const bookingUrl = `${origin}/book/${tenant}`

  const handleCopyBookingLink = async () => {
    try {
      await navigator.clipboard.writeText(bookingUrl)
      setCopiedLink(true)
      setTimeout(() => setCopiedLink(false), 2000)
    } catch {
      // ignore clipboard errors in unsupported test environments
    }
  }

  if (loading) {
    return (
      <div className="bg-white border rounded-2xl p-8 text-center text-sm text-slate-500 shadow-sm">
        Loading clinic onboarding setup...
      </div>
    )
  }

  const activeDoctorsCount = doctors.filter((d) => d.active !== false).length
  const activeReasonsCount = reasons.filter((r) => r.active !== false).length

  return (
    <div className="bg-white border border-slate-200 rounded-2xl shadow-sm overflow-hidden">
      {/* Header */}
      <div className="bg-gradient-to-r from-blue-600 to-indigo-600 px-6 py-5 text-white flex flex-wrap items-center justify-between gap-3">
        <div>
          <span className="inline-block text-[11px] font-semibold uppercase tracking-wider bg-white/20 px-2.5 py-0.5 rounded-full mb-1">
            Clinic Onboarding Setup
          </span>
          <h2 className="text-xl font-bold">
            Set up {profile.name || tenant} for Patient Bookings
          </h2>
          <p className="text-xs text-blue-100 mt-0.5">
            Complete these 6 quick steps so your doctors, WhatsApp booking, subscription trial, and patient portal are ready.
          </p>
        </div>
        {onSkip && (
          <button
            type="button"
            onClick={onSkip}
            className="px-3 py-1.5 text-xs font-medium bg-white/15 hover:bg-white/25 text-white rounded-lg border border-white/25 transition"
          >
            Skip for now
          </button>
        )}
      </div>

      {/* Stepper */}
      <div className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-6 border-b bg-slate-50">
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
                  ? 'border-blue-600 bg-white text-blue-700'
                  : isDone
                    ? 'border-emerald-500 text-slate-700 hover:bg-white/60'
                    : 'border-transparent text-slate-500 hover:bg-white/60'
              }`}
            >
              <span
                className={`w-6 h-6 rounded-full text-xs font-bold flex items-center justify-center shrink-0 ${
                  isCurrent
                    ? 'bg-blue-600 text-white'
                    : isDone
                      ? 'bg-emerald-600 text-white'
                      : 'bg-slate-200 text-slate-600'
                }`}
              >
                {isDone ? '✓' : s.id}
              </span>
              <div className="min-w-0">
                <div className="text-xs font-semibold truncate">{s.title}</div>
                <div className="text-[11px] text-slate-400 truncate">{s.subtitle}</div>
              </div>
            </button>
          )
        })}
      </div>

      <div className="p-6 space-y-5">
        {error && (
          <div className="p-3 rounded-lg bg-red-50 border border-red-200 text-red-700 text-xs font-medium">
            {error}
          </div>
        )}
        {success && (
          <div className="p-3 rounded-lg bg-emerald-50 border border-emerald-200 text-emerald-700 text-xs font-medium">
            {success}
          </div>
        )}

        {/* STEP 1: CLINIC PROFILE */}
        {step === 1 && (
          <form onSubmit={handleSaveStep1} className="space-y-4">
            <div>
              <h3 className="text-base font-bold text-slate-900">1. Clinic Profile & Operating Hours</h3>
              <p className="text-xs text-slate-500">
                Patients and the AI receptionist use these details when answering clinic questions.
              </p>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label htmlFor="onboard-clinic-name" className="block text-xs font-medium text-slate-700 mb-1">
                  Clinic Name *
                </label>
                <input
                  id="onboard-clinic-name"
                  type="text"
                  required
                  className="w-full border rounded-lg p-2.5 text-sm"
                  value={profile.name}
                  onChange={(e) => setProfile({ ...profile, name: e.target.value })}
                  placeholder="e.g. Horizon Family Clinic"
                />
              </div>

              <div>
                <label htmlFor="onboard-provider-type" className="block text-xs font-medium text-slate-700 mb-1">
                  Facility Type
                </label>
                <select
                  id="onboard-provider-type"
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  value={profile.provider_type}
                  onChange={(e) => setProfile({ ...profile, provider_type: e.target.value })}
                >
                  {PROVIDER_TYPES.map((pt) => (
                    <option key={pt.value} value={pt.value}>
                      {pt.label}
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label htmlFor="onboard-phone" className="block text-xs font-medium text-slate-700 mb-1">
                  Clinic Phone Number
                </label>
                <input
                  id="onboard-phone"
                  type="text"
                  className="w-full border rounded-lg p-2.5 text-sm"
                  value={profile.phone}
                  onChange={(e) => setProfile({ ...profile, phone: e.target.value })}
                  placeholder="e.g. +254 712 345 678"
                />
              </div>

              <div>
                <label htmlFor="onboard-whatsapp" className="block text-xs font-medium text-slate-700 mb-1">
                  WhatsApp Number (Optional)
                </label>
                <input
                  id="onboard-whatsapp"
                  type="text"
                  className="w-full border rounded-lg p-2.5 text-sm"
                  value={profile.whatsapp_number}
                  onChange={(e) => setProfile({ ...profile, whatsapp_number: e.target.value })}
                  placeholder="e.g. +254 712 345 678"
                />
              </div>

              <div>
                <label htmlFor="onboard-address" className="block text-xs font-medium text-slate-700 mb-1">
                  Location / Address
                </label>
                <input
                  id="onboard-address"
                  type="text"
                  className="w-full border rounded-lg p-2.5 text-sm"
                  value={profile.address}
                  onChange={(e) => setProfile({ ...profile, address: e.target.value })}
                  placeholder="e.g. 2nd Floor, Medical Plaza, Nairobi"
                />
              </div>

              <div>
                <label htmlFor="onboard-timezone" className="block text-xs font-medium text-slate-700 mb-1">
                  Timezone
                </label>
                <select
                  id="onboard-timezone"
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  value={profile.timezone}
                  onChange={(e) => setProfile({ ...profile, timezone: e.target.value })}
                >
                  {TIMEZONE_OPTIONS.map((tz) => (
                    <option key={tz} value={tz}>
                      {tz}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-3.5 flex flex-col sm:flex-row sm:items-center gap-3">
              <ClinicLogo
                logoUrl={profile.logo_url}
                clinicName={profile.name || tenant}
                className="h-14 w-14 rounded-2xl"
                iconClassName="h-6 w-6"
              />
              <div className="flex-1 space-y-2">
                <div className="flex flex-wrap items-center gap-2">
                  <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-xl bg-[#EEF1FF] px-3 py-1.5 text-xs font-semibold text-[#304BFF] hover:bg-[#DCE3FF] transition">
                    <span>Upload Clinic Logo</span>
                    <input
                      type="file"
                      accept="image/png,image/jpeg,image/webp,image/gif"
                      onChange={async (e) => {
                        const file = e.target.files?.[0]
                        e.target.value = ''
                        if (!file) return
                        try {
                          const dataUrl = await compressLogoFile(file)
                          setProfile((prev) => ({ ...prev, logo_url: dataUrl }))
                        } catch (err) {
                          setError(err?.message || 'Unable to process image file')
                        }
                      }}
                      className="hidden"
                    />
                  </label>
                  {profile.logo_url && (
                    <button
                      type="button"
                      onClick={() => setProfile((prev) => ({ ...prev, logo_url: '' }))}
                      className="rounded-xl border border-[#E6E7EB] bg-white px-2.5 py-1.5 text-xs font-medium text-[#707582] hover:bg-[#F5F5F0]"
                    >
                      Remove
                    </button>
                  )}
                </div>
                <input
                  id="onboard-logo-url"
                  type="text"
                  className="w-full border rounded-lg px-2.5 py-1.5 text-xs bg-white"
                  value={profile.logo_url || ''}
                  onChange={(e) => setProfile({ ...prev, logo_url: e.target.value })}
                  placeholder="Or paste HTTPS logo URL (https://...)"
                />
              </div>
            </div>

            <div>
              <label htmlFor="onboard-hours" className="block text-xs font-medium text-slate-700 mb-1">
                Operating Hours
              </label>
              <input
                id="onboard-hours"
                type="text"
                className="w-full border rounded-lg p-2.5 text-sm"
                value={profile.business_hours}
                onChange={(e) => setProfile({ ...profile, business_hours: e.target.value })}
                placeholder="e.g. Mon-Fri 8:00 AM - 6:00 PM, Sat 9:00 AM - 1:00 PM"
              />
            </div>

            <div>
              <label htmlFor="onboard-baseline-noshow" className="block text-xs font-medium text-slate-700 mb-1">
                Baseline No-Show Rate % (Optional)
              </label>
              <input
                id="onboard-baseline-noshow"
                type="number"
                min={0}
                max={100}
                step="0.1"
                className="w-full border rounded-lg p-2.5 text-sm"
                value={profile.baseline_no_show_percent}
                onChange={(e) => setProfile({ ...profile, baseline_no_show_percent: e.target.value })}
                placeholder="e.g. 15 (estimated no-show % before Booka)"
              />
            </div>

            <div>
              <label htmlFor="onboard-description" className="block text-xs font-medium text-slate-700 mb-1">
                Short Clinic Description (Optional)
              </label>
              <textarea
                id="onboard-description"
                rows={2}
                className="w-full border rounded-lg p-2.5 text-sm"
                value={profile.description}
                onChange={(e) => setProfile({ ...profile, description: e.target.value })}
                placeholder="e.g. Full-service family medicine, pediatrics, and preventative care clinic."
              />
            </div>

            <div className="flex justify-end pt-2">
              <button
                type="submit"
                disabled={saving}
                className="px-5 py-2.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold shadow-sm transition disabled:opacity-60"
              >
                {saving ? 'Saving...' : 'Save & Continue'}
              </button>
            </div>
          </form>
        )}

        {/* STEP 2: DOCTORS & SCHEDULES */}
        {step === 2 && (
          <div className="space-y-5">
            <div>
              <h3 className="text-base font-bold text-slate-900">2. Add Your Doctors & Consultation Schedules</h3>
              <p className="text-xs text-slate-500">
                Doctors added here immediately appear in patient booking and appointment creation dropdowns.
              </p>
            </div>

            {doctors.length > 0 && (
              <div className="bg-slate-50 border rounded-xl p-3 space-y-2">
                <div className="text-xs font-semibold text-slate-700">
                  Configured Doctors ({activeDoctorsCount} active)
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
                  {doctors.map((doc) => (
                    <div key={doc.id || doc.name} className="bg-white border rounded-lg p-2.5 flex items-center justify-between text-xs">
                      <div>
                        <div className="font-semibold text-slate-900">{doc.name}</div>
                        <div className="text-slate-500">
                          {doc.specialty || 'General'} · {doc.work_days} ({doc.work_start}-{doc.work_end})
                        </div>
                      </div>
                      <span className="px-2 py-0.5 rounded bg-emerald-100 text-emerald-800 font-bold text-[10px]">
                        ACTIVE
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {canManageDoctors && (
              <form onSubmit={handleAddDoctor} className="bg-slate-50 border rounded-xl p-4 space-y-3">
                <div className="text-xs font-bold uppercase tracking-wider text-slate-600">
                  Add a Doctor
                </div>
                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div>
                    <label className="block text-xs font-medium text-slate-700 mb-1">Doctor Name *</label>
                    <input
                      type="text"
                      required
                      placeholder="e.g. Dr. Paul Oboth"
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={doctorForm.name}
                      onChange={(e) => setDoctorForm({ ...doctorForm, name: e.target.value })}
                    />
                  </div>
                  <div>
                    <label htmlFor="onboard-doctor-specialty" className="block text-xs font-medium text-slate-700 mb-1">
                      Specialty
                    </label>
                    <select
                      id="onboard-doctor-specialty"
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={customSpecialtyMode ? '__other__' : doctorForm.specialty}
                      onChange={(e) => {
                        const val = e.target.value
                        if (val === '__other__') {
                          setCustomSpecialtyMode(true)
                          setDoctorForm({
                            ...doctorForm,
                            specialty: SPECIALTY_OPTIONS.includes(doctorForm.specialty) ? '' : doctorForm.specialty,
                          })
                        } else {
                          setCustomSpecialtyMode(false)
                          setDoctorForm({ ...doctorForm, specialty: val })
                        }
                      }}
                    >
                      <option value="">Select specialty...</option>
                      {SPECIALTY_OPTIONS.map((spec) => (
                        <option key={spec} value={spec}>
                          {spec}
                        </option>
                      ))}
                      <option value="__other__">Other (Custom)...</option>
                    </select>
                    {customSpecialtyMode && (
                      <input
                        type="text"
                        placeholder="Enter custom specialty"
                        className="mt-2 w-full border rounded-lg p-2 text-sm bg-white"
                        value={doctorForm.specialty}
                        onChange={(e) => setDoctorForm({ ...doctorForm, specialty: e.target.value })}
                      />
                    )}
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-700 mb-1">Slot Length (Minutes)</label>
                    <input
                      type="number"
                      min={10}
                      max={120}
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={doctorForm.slot_minutes}
                      onChange={(e) => setDoctorForm({ ...doctorForm, slot_minutes: Number(e.target.value) })}
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div>
                    <span className="block text-xs font-medium text-slate-700 mb-1">Work Days</span>
                    <div className="flex flex-wrap gap-1.5" role="group" aria-label="Onboarding Work Days">
                      {WEEKDAYS.map((day) => {
                        const active = selectedWorkDays.has(day)
                        return (
                          <button
                            key={day}
                            type="button"
                            aria-pressed={active}
                            onClick={() =>
                              setDoctorForm({
                                ...doctorForm,
                                work_days: toggleWorkDayInString(doctorForm.work_days, day),
                              })
                            }
                            className={`px-2 py-1 rounded-md text-xs font-medium border transition ${
                              active
                                ? 'bg-blue-600 text-white border-blue-600'
                                : 'bg-white text-slate-600 border-slate-200 hover:bg-slate-100'
                            }`}
                          >
                            {day}
                          </button>
                        )
                      })}
                    </div>
                  </div>
                  <div>
                    <label htmlFor="onboard-work-start" className="block text-xs font-medium text-slate-700 mb-1">
                      Shift Start Time
                    </label>
                    <input
                      id="onboard-work-start"
                      type="time"
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={doctorForm.work_start}
                      onChange={(e) => setDoctorForm({ ...doctorForm, work_start: e.target.value })}
                    />
                  </div>
                  <div>
                    <label htmlFor="onboard-work-end" className="block text-xs font-medium text-slate-700 mb-1">
                      Shift End Time
                    </label>
                    <input
                      id="onboard-work-end"
                      type="time"
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={doctorForm.work_end}
                      onChange={(e) => setDoctorForm({ ...doctorForm, work_end: e.target.value })}
                    />
                  </div>
                </div>

                <div className="flex justify-end">
                  <button
                    type="submit"
                    disabled={doctorBusy}
                    className="px-4 py-2 rounded-lg bg-slate-900 hover:bg-slate-800 text-white text-xs font-semibold transition disabled:opacity-60"
                  >
                    {doctorBusy ? 'Adding...' : 'Add Doctor'}
                  </button>
                </div>
              </form>
            )}

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStep(1)}
                className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                Back
              </button>
              <button
                type="button"
                onClick={handleStep2Continue}
                disabled={saving}
                className="px-5 py-2.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold shadow-sm"
              >
                Continue to Visit Reasons
              </button>
            </div>
          </div>
        )}

        {/* STEP 3: VISIT REASONS & EMERGENCY */}
        {step === 3 && (
          <form onSubmit={handleSaveStep3} className="space-y-5">
            <div>
              <h3 className="text-base font-bold text-slate-900">3. Visit Reasons & Emergency Guidance</h3>
              <p className="text-xs text-slate-500">
                Choose the reasons patients book appointments for and set urgent emergency triage contacts.
              </p>
            </div>

            {canManageReasons && (
              <div className="bg-slate-50 border rounded-xl p-4 space-y-3">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-slate-700">
                    Visit Reasons ({activeReasonsCount} active)
                  </span>
                </div>

                <div className="flex flex-wrap gap-1.5">
                  {QUICK_REASONS.map((preset) => {
                    const existing = reasons.find(
                      (r) => String(r.label || '').toLowerCase() === preset.toLowerCase()
                    )
                    const exists = Boolean(existing && existing.active !== false)
                    return (
                      <button
                        key={preset}
                        type="button"
                        disabled={exists || reasonBusy}
                        onClick={() => addReasonLabel(preset)}
                        className={`px-2.5 py-1 rounded-full text-xs border transition ${
                          exists
                            ? 'bg-emerald-50 border-emerald-200 text-emerald-700'
                            : 'bg-white border-slate-200 text-slate-700 hover:bg-blue-50 hover:border-blue-300'
                        }`}
                      >
                        {exists ? `✓ ${preset}` : `+ ${preset}`}
                      </button>
                    )
                  })}
                </div>

                <div className="flex gap-2">
                  <input
                    type="text"
                    placeholder="Add custom visit reason (e.g. Antenatal Care)"
                    className="flex-1 border rounded-lg p-2 text-sm bg-white"
                    value={newReason}
                    onChange={(e) => setNewReason(e.target.value)}
                  />
                  <button
                    type="button"
                    disabled={reasonBusy || !newReason.trim()}
                    onClick={() => addReasonLabel(newReason)}
                    className="px-4 py-2 rounded-lg bg-slate-900 text-white text-xs font-semibold disabled:opacity-50"
                  >
                    Add Reason
                  </button>
                </div>

                {reasons.length > 0 && (
                  <div className="space-y-1.5 pt-2 border-t">
                    <div className="text-[11px] font-semibold text-slate-600">Configured Reasons</div>
                    <div className="space-y-1.5">
                      {reasons.map((r) => (
                        <div
                          key={r.id || r.label}
                          className={`bg-white border rounded-lg px-3 py-2 flex items-center justify-between gap-2 text-xs ${
                            r.active === false ? 'opacity-65 bg-slate-50' : ''
                          }`}
                        >
                          <div className="flex items-center gap-2">
                            <span className="font-medium text-slate-900">{r.label}</span>
                            <span
                              className={`px-1.5 py-0.5 rounded text-[10px] font-bold ${
                                r.active !== false
                                  ? 'bg-emerald-100 text-emerald-800'
                                  : 'bg-slate-200 text-slate-700'
                              }`}
                            >
                              {r.active !== false ? 'Active' : 'Inactive'}
                            </span>
                          </div>
                          {r.id && (
                            <div className="flex items-center gap-1.5">
                              <button
                                type="button"
                                disabled={reasonBusy}
                                onClick={() => toggleOnboardingReason(r)}
                                className="px-2 py-0.5 rounded border text-[11px] font-medium text-slate-700 hover:bg-slate-50"
                              >
                                {r.active !== false ? 'Deactivate' : 'Activate'}
                              </button>
                              <button
                                type="button"
                                disabled={reasonBusy}
                                onClick={() => deleteOnboardingReason(r)}
                                className="px-2 py-0.5 rounded border border-red-200 text-[11px] font-medium text-red-700 hover:bg-red-50"
                              >
                                Delete
                              </button>
                            </div>
                          )}
                        </div>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label htmlFor="onboard-emerg-num" className="block text-xs font-medium text-slate-700 mb-1">
                  Emergency Phone Number
                </label>
                <input
                  id="onboard-emerg-num"
                  type="text"
                  maxLength={20}
                  className="w-full border rounded-lg p-2.5 text-sm"
                  value={profile.emergency_number}
                  onChange={(e) => setProfile({ ...profile, emergency_number: e.target.value })}
                  placeholder="e.g. +254 700 000 000 or 999"
                />
              </div>

              <div>
                <label htmlFor="onboard-emerg-msg" className="block text-xs font-medium text-slate-700 mb-1">
                  Emergency Instructions
                </label>
                <input
                  id="onboard-emerg-msg"
                  type="text"
                  maxLength={500}
                  className="w-full border rounded-lg p-2.5 text-sm"
                  value={profile.emergency_message}
                  onChange={(e) => setProfile({ ...profile, emergency_message: e.target.value })}
                  placeholder="For severe symptoms, call our emergency line immediately."
                />
              </div>
            </div>

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStep(2)}
                className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                Back
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-5 py-2.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold shadow-sm"
              >
                {saving ? 'Saving...' : 'Save & Continue'}
              </button>
            </div>
          </form>
        )}

        {/* STEP 4: WHATSAPP INTEGRATION */}
        {step === 4 && (
          <form onSubmit={handleSaveStep4WhatsApp} className="space-y-4">
            <div>
              <h3 className="text-base font-bold text-slate-900">4. WhatsApp & Omnichannel Integration</h3>
              <p className="text-xs text-slate-500">
                Connect your clinic WhatsApp Business inbox (via Chatwoot) so patients can book appointments directly over WhatsApp, or skip if using web chat only.
              </p>
            </div>

            <div className="bg-slate-50 border rounded-xl p-4 space-y-3">
              <label className="flex items-center gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={profile.chatwoot_enabled}
                  onChange={(e) => setProfile({ ...profile, chatwoot_enabled: e.target.checked })}
                  className="rounded border-slate-300"
                />
                <span className="text-xs font-semibold text-slate-800">
                  Enable WhatsApp / Chatwoot Receptionist Integration
                </span>
              </label>

              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="onboard-wa-number" className="block text-xs font-medium text-slate-700 mb-1">
                    WhatsApp Business Number
                  </label>
                  <input
                    id="onboard-wa-number"
                    type="text"
                    placeholder="e.g. +254712345678"
                    className="w-full border rounded-lg p-2 text-sm bg-white"
                    value={profile.whatsapp_number}
                    onChange={(e) => setProfile({ ...profile, whatsapp_number: e.target.value })}
                  />
                </div>
                <div>
                  <label htmlFor="onboard-cw-url" className="block text-xs font-medium text-slate-700 mb-1">
                    Chatwoot Base URL
                  </label>
                  <input
                    id="onboard-cw-url"
                    type="url"
                    placeholder="https://app.chatwoot.com"
                    className="w-full border rounded-lg p-2 text-sm bg-white"
                    value={profile.chatwoot_base_url}
                    onChange={(e) => setProfile({ ...profile, chatwoot_base_url: e.target.value })}
                  />
                </div>
                <div>
                  <label htmlFor="onboard-cw-token" className="block text-xs font-medium text-slate-700 mb-1">
                    Chatwoot API Access Token
                  </label>
                  <input
                    id="onboard-cw-token"
                    type="password"
                    placeholder="API token"
                    className="w-full border rounded-lg p-2 text-sm bg-white"
                    value={profile.chatwoot_api_token}
                    onChange={(e) => setProfile({ ...profile, chatwoot_api_token: e.target.value })}
                  />
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label htmlFor="onboard-cw-acc" className="block text-xs font-medium text-slate-700 mb-1">
                      Account ID
                    </label>
                    <input
                      id="onboard-cw-acc"
                      type="number"
                      placeholder="1"
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={profile.chatwoot_account_id}
                      onChange={(e) => setProfile({ ...profile, chatwoot_account_id: e.target.value })}
                    />
                  </div>
                  <div>
                    <label htmlFor="onboard-cw-inbox" className="block text-xs font-medium text-slate-700 mb-1">
                      Inbox ID
                    </label>
                    <input
                      id="onboard-cw-inbox"
                      type="number"
                      placeholder="2"
                      className="w-full border rounded-lg p-2 text-sm bg-white"
                      value={profile.chatwoot_inbox_id}
                      onChange={(e) => setProfile({ ...profile, chatwoot_inbox_id: e.target.value })}
                    />
                  </div>
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                <span className="text-[11px] text-slate-500">
                  Webhook URL: <code className="bg-white px-1.5 py-0.5 border rounded font-mono">/t/{tenant}/webhooks/chatwoot</code>
                </span>
                <button
                  type="button"
                  disabled={testingWhatsapp}
                  onClick={handleTestWhatsapp}
                  className="px-3 py-1.5 rounded-lg border border-slate-300 bg-white hover:bg-slate-50 text-xs font-semibold text-slate-700 disabled:opacity-50"
                >
                  {testingWhatsapp ? 'Testing...' : 'Test WhatsApp Connection'}
                </button>
              </div>

              {whatsappTestResult && (
                <div
                  className={`p-2.5 rounded-lg text-xs border ${
                    whatsappTestResult.ok
                      ? 'bg-emerald-50 border-emerald-200 text-emerald-800'
                      : 'bg-amber-50 border-amber-200 text-amber-900'
                  }`}
                >
                  {whatsappTestResult.message}
                </div>
              )}
            </div>

            <div className="flex flex-wrap justify-between gap-2 pt-2">
              <button
                type="button"
                onClick={() => setStep(3)}
                className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                Back
              </button>
              <div className="flex gap-2">
                <button
                  type="button"
                  onClick={() => setStep(5)}
                  className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  Skip WhatsApp for now
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="px-5 py-2.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold shadow-sm"
                >
                  {saving ? 'Saving...' : 'Save & Continue'}
                </button>
              </div>
            </div>
          </form>
        )}

        {/* STEP 5: SUBSCRIPTION & 14-DAY FREE TRIAL */}
        {step === 5 && (
          <div className="space-y-5">
            <div>
              <h3 className="text-base font-bold text-slate-900">5. Subscription Plan & 14-Day Free Trial</h3>
              <p className="text-xs text-slate-500">
                Every new clinic starts with 10 free trial booking credits or a 14-day free trial (whichever ends first). The trial clock starts once your booking link and first doctor schedule are ready.
              </p>
            </div>

            <div className="p-4 rounded-xl border border-blue-200 bg-blue-50 flex flex-wrap items-center justify-between gap-3 text-xs">
              <div>
                <div className="font-bold text-blue-950 uppercase tracking-wide text-[11px]">
                  Current Status: {billingInfo?.status || 'trialing'}
                </div>
                <div className="text-blue-900 mt-0.5">
                  {billingInfo?.status === 'active' && billingInfo?.plan && billingInfo.plan !== 'free'
                    ? `Active Plan: ${billingInfo.plan} (${billingInfo.balance ?? 0} credits remaining)`
                    : billingInfo?.trial_started === false
                      ? `14-Day Free Trial Ready (${billingInfo?.balance ?? 10} credits available · clock starts at launch)`
                      : `14-Day Free Trial Active (${billingInfo?.trial_days_remaining ?? 14} day(s) remaining · ${billingInfo?.balance ?? 10} credits available)`}
                </div>
              </div>
              <span className="px-2.5 py-1 rounded-full bg-white border border-blue-200 text-blue-800 font-bold text-[11px]">
                14-Day Trial Included
              </span>
            </div>

            {selectedMpesaPlan && (
              <form onSubmit={handleSendMpesaPlanStk} className="bg-emerald-50 border border-emerald-200 rounded-xl p-4 space-y-3">
                <div className="text-xs font-bold text-emerald-900">
                  M-Pesa STK Push for {selectedMpesaPlan.name} Plan (KES {selectedMpesaPlan.price_kes}/mo)
                </div>
                <div className="flex flex-wrap gap-2">
                  <input
                    type="tel"
                    required
                    placeholder="e.g. 0712345678"
                    className="flex-1 min-w-[180px] border rounded-lg p-2 text-sm bg-white"
                    value={subscribePhone}
                    onChange={(e) => setSubscribePhone(e.target.value)}
                  />
                  <button
                    type="submit"
                    disabled={Boolean(subscribingPlan)}
                    className="px-4 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold"
                  >
                    Send Prompt
                  </button>
                  <button
                    type="button"
                    onClick={() => setSelectedMpesaPlan(null)}
                    className="px-3 py-2 rounded-lg border bg-white text-xs text-slate-600"
                  >
                    Cancel
                  </button>
                </div>
              </form>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              {(Array.isArray(billingCatalog?.plans) ? billingCatalog.plans : DEFAULT_ONBOARDING_PLANS).map((pl) => {
                const mpesaReady = Boolean(billingCatalog?.daraja_enabled)
                const cardReady = Boolean(billingCatalog?.paystack_enabled || billingCatalog?.payment_options?.card)
                return (
                  <div key={pl.id} className="border rounded-xl p-4 bg-white space-y-2 flex flex-col justify-between">
                    <div>
                      <div className="flex items-center justify-between">
                        <span className="font-bold text-sm text-slate-900">{pl.name}</span>
                        <span className="text-xs font-bold text-slate-900">
                          {pl.manual_only ? 'Custom' : `KES ${pl.price_kes}/mo`}
                        </span>
                      </div>
                      <div className="text-xs text-slate-500 mt-0.5">
                        {pl.manual_only ? 'Multi-branch / custom volume' : `${pl.monthly_credits} booking credits / month`}
                      </div>
                    </div>
                    <div className="flex flex-wrap gap-2 pt-2 border-t">
                      {pl.manual_only ? (
                        <span className="text-[11px] text-slate-500">Contact platform team for custom Group onboarding</span>
                      ) : (
                        <>
                          {mpesaReady && (
                            <button
                              type="button"
                              disabled={Boolean(subscribingPlan)}
                              onClick={() => handleStartPlanCheckout(pl, 'mpesa')}
                              className="px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold"
                            >
                              Subscribe (M-Pesa)
                            </button>
                          )}
                          {cardReady && (
                            <button
                              type="button"
                              disabled={Boolean(subscribingPlan)}
                              onClick={() => handleStartPlanCheckout(pl, 'card')}
                              className="px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold"
                            >
                              Subscribe by card
                            </button>
                          )}
                          {!mpesaReady && !cardReady && (
                            <span className="text-[11px] text-slate-500">
                              Available from Billing tab once payment gateways are active
                            </span>
                          )}
                        </>
                      )}
                    </div>
                  </div>
                )
              })}
            </div>

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStep(4)}
                className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                Back
              </button>
              <button
                type="button"
                onClick={handleContinueSubscriptionStep}
                disabled={saving}
                className="px-5 py-2.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold shadow-sm"
              >
                {billingInfo?.status === 'active' && billingInfo?.plan && billingInfo.plan !== 'free'
                  ? 'Continue to Launch'
                  : 'Continue with 14-Day Free Trial'}
              </button>
            </div>
          </div>
        )}

        {/* STEP 6: BOOKING LINK & LAUNCH */}
        {step === 6 && (
          <div className="space-y-5">
            <div>
              <h3 className="text-base font-bold text-slate-900">6. Review & Launch Clinic Booking</h3>
              <p className="text-xs text-slate-500">
                Verify your clinic checklist and share your live booking page with patients.
              </p>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
              <div className="p-3 rounded-xl border bg-slate-50 flex items-center justify-between">
                <span className="font-medium text-slate-700">Clinic Profile</span>
                <span className="font-bold text-emerald-700">{profile.name ? 'Ready' : 'Needs Name'}</span>
              </div>
              <div className="p-3 rounded-xl border bg-slate-50 flex items-center justify-between">
                <span className="font-medium text-slate-700">Active Doctors</span>
                <span className={`font-bold ${activeDoctorsCount > 0 ? 'text-emerald-700' : 'text-amber-700'}`}>
                  {activeDoctorsCount} configured
                </span>
              </div>
              <div className="p-3 rounded-xl border bg-slate-50 flex items-center justify-between">
                <span className="font-medium text-slate-700">Visit Reasons</span>
                <span className={`font-bold ${activeReasonsCount > 0 ? 'text-emerald-700' : 'text-amber-700'}`}>
                  {activeReasonsCount} configured
                </span>
              </div>
              <div className="p-3 rounded-xl border bg-slate-50 flex items-center justify-between">
                <span className="font-medium text-slate-700">Emergency Contact</span>
                <span className="font-bold text-emerald-700">
                  {profile.emergency_number || '999 (Default)'}
                </span>
              </div>
              <div className="p-3 rounded-xl border bg-slate-50 flex items-center justify-between">
                <span className="font-medium text-slate-700">WhatsApp Integration</span>
                <span className={`font-bold ${profile.chatwoot_enabled ? 'text-emerald-700' : 'text-slate-600'}`}>
                  {profile.chatwoot_enabled ? 'Enabled' : 'Web Chat Only (Optional)'}
                </span>
              </div>
              <div className="p-3 rounded-xl border bg-slate-50 flex items-center justify-between">
                <span className="font-medium text-slate-700">Subscription</span>
                <span className="font-bold text-blue-700 capitalize">
                  {billingInfo?.plan && billingInfo.plan !== 'free'
                    ? `${billingInfo.plan} (${billingInfo.status})`
                    : billingInfo?.trial_started === false
                      ? '14-Day Free Trial (starts on launch)'
                      : `14-Day Free Trial (${billingInfo?.trial_days_remaining ?? 14}d left)`}
                </span>
              </div>
            </div>

            <div className="p-4 rounded-xl border border-blue-200 bg-blue-50 space-y-2">
              <div className="text-xs font-bold text-blue-900">Public Patient Booking Link</div>
              <div className="flex flex-wrap gap-2 items-center">
                <input
                  type="text"
                  readOnly
                  value={bookingUrl}
                  className="flex-1 min-w-[200px] border rounded-lg px-3 py-2 text-xs bg-white text-slate-700"
                />
                <button
                  type="button"
                  onClick={handleCopyBookingLink}
                  className="px-3 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-700"
                >
                  {copiedLink ? 'Copied!' : 'Copy Link'}
                </button>
              </div>
            </div>

            <div className="space-y-2.5 text-sm">
              <label className="flex items-center gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={profile.booking_link_enabled}
                  onChange={(e) => setProfile({ ...profile, booking_link_enabled: e.target.checked })}
                  className="rounded border-slate-300"
                />
                <span className="text-xs font-medium text-slate-700">
                  Enable public booking link for patients
                </span>
              </label>

              <label className="flex items-center gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={profile.ai_receptionist_enabled}
                  onChange={(e) => setProfile({ ...profile, ai_receptionist_enabled: e.target.checked })}
                  className="rounded border-slate-300"
                />
                <span className="text-xs font-medium text-slate-700">
                  Enable AI Booking Receptionist on patient chat
                </span>
              </label>
            </div>

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStep(5)}
                className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                Back
              </button>
              <button
                type="button"
                onClick={handleCompleteOnboarding}
                disabled={saving}
                className="px-5 py-2.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-sm font-semibold shadow-sm disabled:opacity-60"
              >
                {saving ? 'Completing...' : 'Complete Clinic Onboarding'}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
