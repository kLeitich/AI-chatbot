"use client"
import { useEffect, useMemo, useState, useCallback, useRef } from 'react'
import { useRouter } from 'next/navigation'
import api from '../lib/api'
import { usePermissions } from '../context/PermissionContext'
import AppShell from './layout/AppShell'
import OverviewDashboard from './dashboard/OverviewDashboard'
import AppointmentTable from './AppointmentTable'
import AppointmentListView from './AppointmentListView'
import AppointmentDetailDrawer from './appointments/AppointmentDetailDrawer'
import PatientDirectory from './patients/PatientDirectory'
import PatientFlowBoard from './flow/PatientFlowBoard'
import VisitsRecordsView from './medical-records/VisitsRecordsView'
import AIConversationsInbox from './conversations/AIConversationsInbox'
import ReportsAnalyticsView from './analytics/ReportsAnalyticsView'
import DoctorDetailDrawer from './doctors/DoctorDetailDrawer'
import Calendar from './Calendar'
import TeamManagement from './TeamManagement'
import ClinicSetup from './ClinicSetup'
import AuditLogTable from './AuditLogTable'
import ShareAndEmbed from './ShareAndEmbed'
import IntegrationsSettings from './IntegrationsSettings'
import DoctorManagement from './DoctorManagement'
import ClinicOnboarding from './ClinicOnboarding'
import UserOnboarding from './UserOnboarding'
import BillingTab from './BillingTab'
import NotificationsView from './notifications/NotificationsView'
import DoctorScheduleView from './calendar/DoctorScheduleView'
import DoctorUnavailableWizardModal from './notifications/DoctorUnavailableWizardModal'
import {
  BillingWarningBanner,
  BillingLoginWarningModal,
  getPrimaryLadderWarning,
} from './billing/BillingWarningLadderModal'
import { clinicApi } from '../services/clinicApi'
import { useClinicFavicon } from '../lib/useClinicFavicon'
import {
  APPOINTMENT_STATUSES,
  buildDemoPatientsFromAppointments,
  DEMO_CONVERSATIONS,
} from '../mock-data/clinicalData'

function extractErrorInfo(err) {
  if (!err) return null
  const status = err.response?.status || 'ERROR'
  const code = err.response?.data?.code || (err.response?.status ? `HTTP_${err.response.status}` : 'REQUEST_FAILED')
  const message = err.response?.data?.message || err.message || 'An unexpected error occurred'
  return { status, code, message }
}

export default function AdminDashboard({ tenant = 'default' }) {
  const permCtx = usePermissions()
  const [appointments, setAppointments] = useState([])
  const [editing, setEditing] = useState(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState(null)
  const [view, setView] = useState('dashboard')
  const [calendarMode, setCalendarMode] = useState('month')
  const [currentDate, setCurrentDate] = useState(new Date())
  const router = useRouter()

  // Clinical modules state
  const [patients, setPatients] = useState([])
  const [selectedPatient, setSelectedPatient] = useState(null)
  const [inspectedAppointment, setInspectedAppointment] = useState(null)
  const [inspectedDoctor, setInspectedDoctor] = useState(null)
  const [aiSessions, setAiSessions] = useState([])
  const [globalSearch, setGlobalSearch] = useState('')
  const [clinicName, setClinicName] = useState('')
  const [clinicLogoUrl, setClinicLogoUrl] = useState('')
  useClinicFavicon(clinicLogoUrl)

  // Onboarding & billing summary state
  const [onboardingStatus, setOnboardingStatus] = useState(null)
  const [billingSummary, setBillingSummary] = useState(null)
  const [gcalBanner, setGcalBanner] = useState(null)
  const [webhookWarning, setWebhookWarning] = useState(null)
  const [clinicalNoticeDismissed, setClinicalNoticeDismissed] = useState(false)
  const [emergencyWizardState, setEmergencyWizardState] = useState({ open: false, doctorId: '', from: '', to: '' })
  const [billingModalOpen, setBillingModalOpen] = useState(false)
  const hasShownBillingModalRef = useRef(false)
  const onboardingDismissedRef = useRef(false)
  const hasAutoOpenedOnboardingRef = useRef(false)
  const userOnboardingDismissedRef = useRef(false)
  const hasAutoOpenedUserOnboardingRef = useRef(false)
  const hasAutoDefaultedOwnScheduleRef = useRef(false)
  const recentlySyncedDoctorsRef = useRef(false)

  // Modal helpers for doctors, availability, and conflict alternatives
  const [activeDoctors, setActiveDoctors] = useState([])
  const [availableSlots, setAvailableSlots] = useState([])
  const [loadingSlots, setLoadingSlots] = useState(false)
  const [modalError, setModalError] = useState('')
  const [conflictAlternatives, setConflictAlternatives] = useState([])

  const todayInNairobi = useMemo(() => {
    try {
      return new Intl.DateTimeFormat('en-CA', {
        timeZone: 'Africa/Nairobi',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
      }).format(new Date())
    } catch {
      return new Date().toISOString().slice(0, 10)
    }
  }, [])

  const editingDoctor = editing?.doctor
  const editingDate = editing?.date

  useEffect(() => {
    if (!editingDoctor || !editingDate) {
      setAvailableSlots([])
      return
    }
    let cancelled = false
    const fetchSlots = async () => {
      setLoadingSlots(true)
      try {
        const res = await api.get(`/t/${tenant}/availability`, {
          params: { doctor: editingDoctor, date: editingDate },
        })
        if (!cancelled) {
          setAvailableSlots(res.data?.slots || [])
        }
      } catch {
        if (!cancelled) setAvailableSlots([])
      } finally {
        if (!cancelled) setLoadingSlots(false)
      }
    }
    fetchSlots()
    return () => {
      cancelled = true
    }
  }, [editingDoctor, editingDate, tenant])

  // User profile & permissions from /t/:tenant/me
  const [localUserProfile, setLocalUserProfile] = useState(null)
  const [forcePasswordChange, setForcePasswordChange] = useState(false)
  const [forceCurrentPassword, setForceCurrentPassword] = useState('')
  const [forceNewPassword, setForceNewPassword] = useState('')
  const [forceConfirmPassword, setForceConfirmPassword] = useState('')
  const [forcePasswordError, setForcePasswordError] = useState('')
  const [forcePasswordSuccess, setForcePasswordSuccess] = useState('')

  const userProfile = permCtx.user || localUserProfile

  const can = useCallback(
    (permission) => {
      if (permCtx.user) {
        return permCtx.can(permission)
      }
      if (!userProfile) return false
      if (userProfile.role === 'tenant_admin') return true
      return (userProfile.permissions || []).includes(permission)
    },
    [permCtx, userProfile]
  )

  // Filters
  const [fPatient, setFPatient] = useState('')
  const [fDoctor, setFDoctor] = useState('')
  const [fDate, setFDate] = useState('')
  const [fTime, setFTime] = useState('')
  const [fReason, setFReason] = useState('')
  const [fStatus, setFStatus] = useState('')
  const [selectedPendingIds, setSelectedPendingIds] = useState([])
  const [confirmBanner, setConfirmBanner] = useState(null)

  // Check /me and load appointments
  const loadProfileAndData = useCallback(async () => {
    setLoading(true)
    setLoadError(null)
    try {
      let profile = permCtx.user
      if (!profile) {
        const meRes = await api.get(`/t/${tenant}/me`)
        profile = meRes.data
        setLocalUserProfile(profile)
      }

      if (profile?.must_change_password) {
        setForcePasswordChange(true)
      }

      const isAdminOrSetup =
        profile?.role === 'tenant_admin' ||
        (profile?.permissions || []).includes('settings.manage') ||
        (profile?.permissions || []).includes('doctors.manage')

      if (
        profile?.user_onboarding_completed === false &&
        !isAdminOrSetup &&
        !userOnboardingDismissedRef.current &&
        !hasAutoOpenedUserOnboardingRef.current
      ) {
        hasAutoOpenedUserOnboardingRef.current = true
        setView('user-onboarding')
      } else if (
        String(profile?.calendar_scope || 'all').toLowerCase() === 'own' &&
        !hasAutoDefaultedOwnScheduleRef.current &&
        (profile?.role === 'tenant_admin' || (profile?.permissions || []).includes('appointments.view'))
      ) {
        hasAutoDefaultedOwnScheduleRef.current = true
        setView('schedule')
      }

      const canView = profile?.role === 'tenant_admin' || (profile?.permissions || []).includes('appointments.view')
      if (canView) {
        const res = await api.get(`/t/${tenant}/admin/appointments`)
        setAppointments(res.data || [])
      } else {
        setAppointments([])
      }
    } catch (e) {
      if (e?.response?.status === 401) {
        localStorage.removeItem('token')
        router.replace('/login?notice=session_ended')
        return
      }
      setLoadError(extractErrorInfo(e))
    } finally {
      setLoading(false)
    }
  }, [tenant, permCtx.user, router])

  useEffect(() => {
    if (permCtx.error && !permCtx.user && permCtx.error.response?.status !== 401) {
      setLoadError(extractErrorInfo(permCtx.error))
      setLoading(false)
    }
  }, [permCtx.error, permCtx.user])

  const handleRetry = async () => {
    setLoading(true)
    setLoadError(null)
    try {
      if (permCtx.refresh) {
        await permCtx.refresh()
      }
      const meRes = await api.get(`/t/${tenant}/me`)
      const profile = meRes.data
      setLocalUserProfile(profile)
      if (profile.must_change_password) {
        setForcePasswordChange(true)
      }
      const canView = profile.role === 'tenant_admin' || (profile.permissions || []).includes('appointments.view')
      if (canView) {
        const res = await api.get(`/t/${tenant}/admin/appointments`)
        setAppointments(res.data || [])
      } else {
        setAppointments([])
      }
      setLoadError(null)
    } catch (e) {
      if (e?.response?.status === 401) {
        localStorage.removeItem('token')
        router.replace('/login?notice=session_ended')
        return
      }
      setLoadError(extractErrorInfo(e))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadProfileAndData()
  }, [loadProfileAndData])

  // Permission flags
  const isTenantAdmin = userProfile?.role === 'tenant_admin'
  const canViewAppointments = can('appointments.view')
  const canCreateAppointments = can('appointments.create')
  const canEditAppointments = can('appointments.edit')
  const canConfirmAppointments = can('appointments.confirm')
  const canCancelAppointments = can('appointments.cancel')
  const canDeleteAppointments = can('appointments.delete')
  const canSendNotifications = can('notifications.send')
  const canAccessDoctors = can('doctors.view') || can('doctors.manage')
  const canViewPatients = can('patients.view')
  const canManagePatients = can('patients.manage')
  const canViewRecords = can('records.view')
  const canWriteRecords = can('records.write')
  const canWritePrescriptions = can('prescriptions.write')
  const canViewFlow = can('flow.view')
  const canManageFlow = can('flow.manage')
  const canAccessSetup = can('reasons.manage') || can('settings.manage')
  const canManageSettings = can('settings.manage')
  const canAccessAudit = isTenantAdmin
  const canViewBilling = isTenantAdmin || can('billing.view')
  const canAccessOnboarding = isTenantAdmin || canManageSettings || can('doctors.manage')

  const lostClinicalUsers = useMemo(() => {
    if (!isTenantAdmin || clinicalNoticeDismissed || userProfile?.clinical_migration_dismissed) {
      return []
    }
    return Array.isArray(userProfile?.clinical_migration_lost_users)
      ? userProfile.clinical_migration_lost_users
      : []
  }, [isTenantAdmin, clinicalNoticeDismissed, userProfile])

  const handleDismissClinicalNotice = async () => {
    setClinicalNoticeDismissed(true)
    try {
      await clinicApi.dismissClinicalAccessNotice(tenant)
      await permCtx.refresh?.()
    } catch {
      // keep dismissed in current session
    }
  }
  const isAccountSuspended = Boolean(
    billingSummary?.billing_enabled &&
      (billingSummary?.status === 'suspended' ||
        (billingSummary?.status === 'trialing' && billingSummary?.trial_expired))
  )

  const loadDoctors = useCallback(async () => {
    try {
      const [publicRes, adminRes] = await Promise.all([
        api.get(`/t/${tenant}/doctors`).catch(() => null),
        canAccessDoctors ? api.get(`/t/${tenant}/admin/doctors`).catch(() => null) : Promise.resolve(null),
      ])
      const adminList = Array.isArray(adminRes?.data)
        ? adminRes.data.filter((d) => d.active !== false)
        : null
      const publicList = Array.isArray(publicRes?.data)
        ? publicRes.data.filter((d) => d.active !== false)
        : []
      const nextList = adminList && adminList.length > 0 ? adminList : publicList
      if (nextList.length > 0 || !recentlySyncedDoctorsRef.current) {
        setActiveDoctors(nextList)
      }
    } catch (e) {
      console.error('Failed to load doctors:', e)
    }
  }, [tenant, canAccessDoctors])

  const handleDoctorsChanged = useCallback(
    (updatedList) => {
      if (Array.isArray(updatedList)) {
        recentlySyncedDoctorsRef.current = true
        setActiveDoctors(updatedList.filter((d) => d.active !== false))
      }
      loadDoctors()
    },
    [loadDoctors]
  )

  useEffect(() => {
    loadDoctors()
  }, [loadDoctors])

  useEffect(() => {
    if (view === 'table' || view === 'list' || view === 'calendar') {
      loadDoctors()
    }
  }, [view, loadDoctors])

  // Load clinic public name + logo + AI sessions + patients gracefully
  useEffect(() => {
    let cancelled = false
    api
      .get(`/t/${tenant}/public-config`)
      .then((res) => {
        if (cancelled) return
        if (res?.data?.name) setClinicName(res.data.name)
        if (typeof res?.data?.logo_url === 'string') setClinicLogoUrl(res.data.logo_url)
      })
      .catch(() => {})
    const onBrandingUpdated = (evt) => {
      if (typeof evt?.detail?.logo_url === 'string') {
        setClinicLogoUrl(evt.detail.logo_url)
      }
      if (typeof evt?.detail?.name === 'string' && evt.detail.name) {
        setClinicName(evt.detail.name)
      }
    }
    if (typeof window !== 'undefined') {
      window.addEventListener('booka:clinic-branding-updated', onBrandingUpdated)
    }
    return () => {
      cancelled = true
      if (typeof window !== 'undefined') {
        window.removeEventListener('booka:clinic-branding-updated', onBrandingUpdated)
      }
    }
  }, [tenant])

  useEffect(() => {
    let cancelled = false
    if (!canManageSettings && !isTenantAdmin) return
    clinicApi
      .listChatwootSessions(tenant)
      .then((rows) => {
        if (!cancelled && Array.isArray(rows)) setAiSessions(rows)
      })
      .catch(() => {})
    api
      .get(`/t/${tenant}/admin/settings`)
      .then((res) => {
        if (cancelled) return
        if (res?.data?.chatwoot_webhook_not_secured) {
          setWebhookWarning({
            unsignedLast24h: Number(res.data.chatwoot_unsigned_last_24h || 0),
          })
        } else {
          setWebhookWarning(null)
        }
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [tenant, canManageSettings, isTenantAdmin])

  useEffect(() => {
    let cancelled = false
    if (!canViewPatients) {
      setPatients([])
      return
    }
    clinicApi
      .listPatients(tenant)
      .then((rows) => {
        if (!cancelled) {
          if (Array.isArray(rows) && rows.length > 0) {
            setPatients(rows)
          } else {
            setPatients(buildDemoPatientsFromAppointments(appointments))
          }
        }
      })
      .catch(() => {
        if (!cancelled) {
          setPatients(buildDemoPatientsFromAppointments(appointments))
        }
      })
    return () => {
      cancelled = true
    }
  }, [tenant, canViewPatients, appointments])

  const loadOnboardingStatus = useCallback(async () => {
    if (!canAccessOnboarding) return
    try {
      const res = await api.get(`/t/${tenant}/admin/onboarding`)
      const data = res?.data
      if (data && typeof data === 'object' && !Array.isArray(data) && typeof data.onboarding_completed === 'boolean') {
        setOnboardingStatus(data)
        const forceParam =
          typeof window !== 'undefined' &&
          new URLSearchParams(window.location.search).get('onboarding') === '1'
        if (
          (forceParam || data.onboarding_completed === false) &&
          !onboardingDismissedRef.current &&
          !hasAutoOpenedOnboardingRef.current
        ) {
          hasAutoOpenedOnboardingRef.current = true
          setView('onboarding')
        }
      }
    } catch {
      // ignore if onboarding status endpoint is unavailable in stripped test mocks
    }
  }, [tenant, canAccessOnboarding])

  useEffect(() => {
    if (typeof window === 'undefined') return
    const qs = new URLSearchParams(window.location.search)
    const gcalStatus = qs.get('gcal')
    const gcalErr = qs.get('gcal_error')
    const gcalMode = qs.get('mode') || 'individual'
    if (gcalStatus === 'connected') {
      setGcalBanner({
        ok: true,
        text:
          gcalMode === 'clinic'
            ? 'Clinic Master Google Calendar connected via SSO!'
            : gcalMode === 'doctor'
              ? 'Doctor Google Calendar connected via SSO!'
              : 'Your personal Google Calendar has been connected via SSO! Appointments will sync to both your calendar and the clinic calendar.',
      })
    } else if (gcalErr) {
      setGcalBanner({ ok: false, text: `Google Calendar connection did not complete (${gcalErr}).` })
    }
  }, [])

  useEffect(() => {
    loadOnboardingStatus()
  }, [loadOnboardingStatus])

  const loadBillingSummary = useCallback(async () => {
    if (!canViewBilling) return
    try {
      const res = await api.get(`/t/${tenant}/admin/billing`)
      const data = res?.data
      if (data && typeof data === 'object' && !Array.isArray(data) && typeof data.status === 'string') {
        setBillingSummary(data)
      }
    } catch {
      // ignore if billing endpoint is absent in unit test mocks
    }
  }, [tenant, canViewBilling])

  useEffect(() => {
    loadBillingSummary()
  }, [loadBillingSummary])

  const filtered = useMemo(() => {
    const match = (val, q) => String(val || '').toLowerCase().includes(String(q || '').toLowerCase())
    const gq = globalSearch.trim().toLowerCase()
    return (appointments || []).filter((a) => {
      const passesLocal =
        match(a.patient_name, fPatient) &&
        match(a.doctor, fDoctor) &&
        (fDate ? String(a.date || '').startsWith(fDate) : true) &&
        match(a.time, fTime) &&
        match(a.reason, fReason) &&
        (fStatus ? String(a.status || '') === fStatus : true)
      if (!passesLocal) return false
      if (!gq) return true
      return (
        match(a.patient_name, gq) ||
        match(a.doctor, gq) ||
        match(a.reason, gq) ||
        match(a.phone, gq)
      )
    })
  }, [appointments, fPatient, fDoctor, fDate, fTime, fReason, fStatus, globalSearch])

  const clearFilters = () => {
    setFPatient(''); setFDoctor(''); setFDate(''); setFTime(''); setFReason(''); setFStatus('')
  }

  const onCancel = async (a) => {
    if (!confirm(`Cancel appointment #${a.id}?`)) return
    try {
      await api.put(`/t/${tenant}/admin/appointments/${a.id}`, { status: 'cancelled' })
      setInspectedAppointment(null)
      loadProfileAndData()
    } catch (e) {
      alert(e?.response?.data?.message || 'Failed to cancel appointment')
    }
  }

  const onDelete = async (aOrId) => {
    const id = typeof aOrId === 'object' ? aOrId.id : aOrId
    if (!confirm(`Delete appointment #${id}?`)) return
    try {
      await api.delete(`/t/${tenant}/admin/appointments/${id}`)
      setInspectedAppointment(null)
      loadProfileAndData()
    } catch (e) {
      alert(e?.response?.data?.message || 'Failed to delete appointment')
    }
  }

  const handleStatusTransition = async (appointment, nextStatus) => {
    try {
      await clinicApi.updateAppointmentStatus(tenant, appointment.id, { status: nextStatus })
      setInspectedAppointment((prev) => (prev?.id === appointment.id ? { ...prev, status: nextStatus } : prev))
      await loadProfileAndData()
    } catch (e) {
      alert(e?.response?.data?.message || 'Failed to update appointment status')
    }
  }

  const handleConfirmAppointment = async (appointment) => {
    setConfirmBanner(null)
    try {
      const updated = await clinicApi.confirmAppointment(tenant, appointment.id)
      setSelectedPendingIds((prev) => prev.filter((id) => id !== appointment.id))
      setInspectedAppointment((prev) => (prev?.id === appointment.id ? updated : prev))
      setConfirmBanner({ ok: true, text: `Confirmed appointment #${appointment.id}.` })
      await loadProfileAndData()
    } catch (e) {
      setConfirmBanner({ ok: false, text: e?.response?.data?.message || 'Failed to confirm appointment' })
    }
  }

  const handleDeclineAppointment = async (appointment, reasonCategory = 'clinic') => {
    setConfirmBanner(null)
    try {
      const updated = await clinicApi.declineAppointment(tenant, appointment.id, reasonCategory)
      setSelectedPendingIds((prev) => prev.filter((id) => id !== appointment.id))
      setInspectedAppointment((prev) => (prev?.id === appointment.id ? updated : prev))
      setConfirmBanner({ ok: true, text: `Declined pending appointment #${appointment.id}.` })
      await loadProfileAndData()
    } catch (e) {
      setConfirmBanner({ ok: false, text: e?.response?.data?.message || 'Failed to decline appointment' })
    }
  }

  const handleToggleSelectPending = (id) => {
    setSelectedPendingIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const handleBulkConfirm = async () => {
    if (selectedPendingIds.length === 0) return
    setConfirmBanner(null)
    try {
      const res = await clinicApi.bulkConfirmAppointments(tenant, selectedPendingIds)
      setSelectedPendingIds([])
      const failedCount = Number(res?.failed_count || 0)
      const confirmedCount = Number(res?.confirmed_count || 0)
      setConfirmBanner({
        ok: failedCount === 0,
        text:
          failedCount > 0
            ? `Confirmed ${confirmedCount} appointment(s); ${failedCount} failed.`
            : `Confirmed ${confirmedCount} pending appointment(s).`,
      })
      await loadProfileAndData()
    } catch (e) {
      setConfirmBanner({ ok: false, text: e?.response?.data?.message || 'Bulk confirmation failed' })
    }
  }

  const onSave = async () => {
    setModalError('')
    setConflictAlternatives([])
    if (!editing?.patient_name?.trim() || !editing?.doctor?.trim() || !editing?.date || !editing?.time) {
      setModalError('Please fill in patient name, doctor, date, and time.')
      return
    }
    if (editing.date < todayInNairobi) {
      setModalError('Cannot book an appointment in the past.')
      return
    }

    const { id, ...rest } = editing
    try {
      if (id) {
        await api.put(`/t/${tenant}/admin/appointments/${id}`, rest)
      } else {
        await api.post(`/t/${tenant}/admin/appointments`, rest)
      }
      setEditing(null)
      setModalError('')
      setConflictAlternatives([])
      await loadProfileAndData()
    } catch (e) {
      const code = e?.response?.data?.code
      const msg = e?.response?.data?.message || 'Failed to save appointment'
      const alts = e?.response?.data?.alternatives || []

      setModalError(msg)
      if (code === 'SLOT_TAKEN' || e?.response?.status === 409) {
        setConflictAlternatives(alts)
      }
    }
  }

  const onAddFromCalendar = (draft) => {
    setModalError('')
    setConflictAlternatives([])
    loadDoctors()
    setEditing({ ...draft })
  }
  const onAddFromTable = () => {
    setModalError('')
    setConflictAlternatives([])
    loadDoctors()
    setEditing({ patient_name: '', doctor: '', date: '', time: '', reason: '', status: 'pending' })
  }
  const onEditAppointment = (appt) => {
    setModalError('')
    setConflictAlternatives([])
    loadDoctors()
    setInspectedAppointment(null)
    setEditing(appt)
  }

  const handleForcedPasswordSubmit = async (e) => {
    e.preventDefault()
    setForcePasswordError('')
    setForcePasswordSuccess('')

    if (forceNewPassword !== forceConfirmPassword) {
      setForcePasswordError('New passwords do not match')
      return
    }
    if (forceNewPassword.length < 10) {
      setForcePasswordError('Password must be at least 10 characters long')
      return
    }

    try {
      await api.post(`/t/${tenant}/change-password`, {
        current_password: forceCurrentPassword,
        new_password: forceNewPassword,
      })
      setForcePasswordSuccess('Password updated successfully! Redirecting...')
      setTimeout(() => {
        setForcePasswordChange(false)
        loadProfileAndData()
      }, 1500)
    } catch (err) {
      setForcePasswordError(err?.response?.data?.message || 'Failed to change password')
    }
  }

  const handleSidebarSelect = (sectionId) => {
    setSelectedPatient(null)
    if (sectionId === 'appointments') {
      setView('table')
    } else {
      setView(sectionId)
    }
  }

  const dashboardNotifications = useMemo(() => {
    const notes = []
    const pendingCount = appointments.filter((a) => a.status === 'pending').length
    if (pendingCount > 0) {
      notes.push({
        id: 'pending-confirm',
        title: `${pendingCount} Pending Confirmation${pendingCount > 1 ? 's' : ''}`,
        subtitle: 'Review and confirm upcoming patient bookings',
        targetSection: 'table',
      })
    }
    const effectiveSessions = aiSessions.length > 0 ? aiSessions : DEMO_CONVERSATIONS
    const handoverCount = effectiveSessions.filter((s) => s.human_handover).length
    if (handoverCount > 0) {
      notes.push({
        id: 'ai-handover',
        title: `${handoverCount} WhatsApp Handover Request${handoverCount > 1 ? 's' : ''}`,
        subtitle: 'Patients waiting for human reception follow-up',
        targetSection: 'conversations',
      })
    }
    return notes
  }, [appointments, aiSessions])

  const effectiveSessions = aiSessions.length > 0 ? aiSessions : DEMO_CONVERSATIONS
  const showQuickNewAppt =
    !['team', 'setup', 'share', 'audit', 'doctors', 'onboarding', 'billing', 'integrations', 'analytics', 'settings', 'notifications'].includes(
      view
    ) &&
    canCreateAppointments &&
    !isAccountSuspended

  return (
    <AppShell
      activeSection={view}
      onSelectSection={handleSidebarSelect}
      tenant={tenant}
      clinicName={clinicName}
      clinicLogoUrl={clinicLogoUrl}
      permissions={{
        canViewAppointments,
        canViewPatients,
        canViewRecords,
        canViewFlow,
        canViewDoctors: canAccessDoctors,
        canManageSetup: canAccessSetup,
        canManageSettings,
        canViewBilling,
        canSendNotifications,
        isAdmin: isTenantAdmin,
        isOwnCalendarScope: String(userProfile?.calendar_scope || 'all').toLowerCase() === 'own',
      }}
      userEmail={userProfile?.email}
      userFullName={userProfile?.full_name}
      userJobTitle={userProfile?.job_title}
      userRole={userProfile?.role}
      onOpenUserOnboarding={() => {
        userOnboardingDismissedRef.current = false
        setView('user-onboarding')
      }}
      searchQuery={globalSearch}
      onSearchChange={setGlobalSearch}
      onNewAppointment={onAddFromTable}
      canCreateAppointment={showQuickNewAppt}
      notifications={dashboardNotifications}
    >
      {forcePasswordChange && (
        <div className="fixed inset-0 bg-[#171923]/85 z-50 flex items-center justify-center p-4">
          <div className="bg-white rounded-2xl shadow-elevated max-w-md w-full p-6 space-y-4 border border-[#E6E7EB]">
            <div className="border-b border-[#E6E7EB] pb-3">
              <h2 className="text-xl font-bold text-[#171923]">Password Change Required</h2>
              <p className="text-sm text-[#707582] mt-1">
                You must update your temporary password before accessing the system.
              </p>
            </div>

            {forcePasswordError && (
              <div className="bg-rose-50 border border-rose-200 text-rose-700 text-sm p-3 rounded-xl">
                {forcePasswordError}
              </div>
            )}
            {forcePasswordSuccess && (
              <div className="bg-emerald-50 border border-emerald-200 text-emerald-700 text-sm p-3 rounded-xl">
                {forcePasswordSuccess}
              </div>
            )}

            <form onSubmit={handleForcedPasswordSubmit} className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] uppercase mb-1">Current / Temp Password</label>
                <input
                  type="password"
                  required
                  value={forceCurrentPassword}
                  onChange={(e) => setForceCurrentPassword(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl p-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-[#171923] uppercase mb-1">New Password (min 10 chars)</label>
                <input
                  type="password"
                  required
                  value={forceNewPassword}
                  onChange={(e) => setForceNewPassword(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl p-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  placeholder="Min 10 characters"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-[#171923] uppercase mb-1">Confirm New Password</label>
                <input
                  type="password"
                  required
                  value={forceConfirmPassword}
                  onChange={(e) => setForceConfirmPassword(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl p-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>

              <button
                type="submit"
                className="w-full bg-[#304BFF] hover:bg-[#243CE0] text-white font-semibold py-2.5 rounded-xl text-sm mt-2"
              >
                Change Password &amp; Continue
              </button>
            </form>
          </div>
        </div>
      )}

      {/* Contextual Appointment Mode Switcher (Table / List / Calendar + Month/Week/Day) - Appointments tab only */}
      {canViewAppointments && (view === 'table' || view === 'list' || view === 'calendar') && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="inline-flex items-center rounded-xl border border-[#E6E7EB] bg-white p-1 shadow-card">
            <button
              type="button"
              className={`px-3.5 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                view === 'table' ? 'bg-[#304BFF] text-white shadow-xs' : 'text-[#171923] hover:bg-[#F5F5F0]'
              }`}
              onClick={() => setView('table')}
            >
              Table
            </button>
            <button
              type="button"
              className={`px-3.5 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                view === 'list' ? 'bg-[#304BFF] text-white shadow-xs' : 'text-[#171923] hover:bg-[#F5F5F0]'
              }`}
              onClick={() => setView('list')}
            >
              List
            </button>
            <button
              type="button"
              className={`px-3.5 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                view === 'calendar' ? 'bg-[#304BFF] text-white shadow-xs' : 'text-[#171923] hover:bg-[#F5F5F0]'
              }`}
              onClick={() => setView('calendar')}
            >
              Calendar
            </button>
          </div>

          {view === 'calendar' && (
            <div className="inline-flex rounded-xl border border-[#E6E7EB] bg-white p-1 shadow-card">
              <button
                type="button"
                className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                  calendarMode === 'month' ? 'bg-[#171923] text-white' : 'text-[#171923] hover:bg-[#F5F5F0]'
                }`}
                onClick={() => setCalendarMode('month')}
              >
                Month
              </button>
              <button
                type="button"
                className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                  calendarMode === 'week' ? 'bg-[#171923] text-white' : 'text-[#171923] hover:bg-[#F5F5F0]'
                }`}
                onClick={() => setCalendarMode('week')}
              >
                Week
              </button>
              <button
                type="button"
                className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                  calendarMode === 'day' ? 'bg-[#171923] text-white' : 'text-[#171923] hover:bg-[#F5F5F0]'
                }`}
                onClick={() => setCalendarMode('day')}
              >
                Day
              </button>
            </div>
          )}
        </div>
      )}

      {/* Account Suspension & Trial / Onboarding Alerts */}
      {isAccountSuspended && !loadError && (
        <div role="alert" className="bg-rose-50 border border-rose-200 rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs text-rose-900">
          <div>
            <span className="font-bold">Account Suspended (Read-Only):</span>{' '}
            {billingSummary?.trial_expired
              ? 'Your free trial has ended (14 days or 10 trial credits reached). Subscribe to a plan under Billing to restore full access.'
              : 'Your clinic subscription is suspended due to non-payment. Dashboard actions are read-only until settled.'}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {canViewAppointments && (
              <button
                type="button"
                onClick={async () => {
                  try {
                    const csv = await clinicApi.exportAppointmentsCSV(tenant)
                    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
                    const url = URL.createObjectURL(blob)
                    const a = document.createElement('a')
                    a.href = url
                    a.download = 'appointments-export.csv'
                    a.click()
                    URL.revokeObjectURL(url)
                  } catch {
                    // ignore
                  }
                }}
                className="px-3 py-1.5 rounded-xl border border-rose-300 bg-white hover:bg-rose-100 text-rose-900 font-semibold"
              >
                Export Affected CSV
              </button>
            )}
            {canViewBilling && (
              <button
                type="button"
                onClick={() => setView('billing')}
                className="px-3 py-1.5 rounded-xl bg-rose-600 hover:bg-rose-700 text-white font-semibold"
              >
                View Billing
              </button>
            )}
          </div>
        </div>
      )}

      {canViewBilling && !loadError && view !== 'billing' && getPrimaryLadderWarning(billingSummary) && (
        <BillingWarningBanner
          billingSummary={billingSummary}
          onRenewNow={() => setView('billing')}
        />
      )}

      {!isAccountSuspended && billingSummary?.billing_enabled && billingSummary?.status === 'trialing' && !billingSummary?.trial_expired && view !== 'billing' && canViewBilling && !loadError && (
        <div className="bg-[#EEF1FF] border border-[#BECBFF] rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs text-[#171923]">
          <div>
            <span className="font-bold text-[#304BFF]">Free Trial Active:</span>{' '}
            {billingSummary?.trial_days_remaining ?? 7} day(s) or {billingSummary?.balance ?? 0} trial credit(s) remaining (trial ends when either runs out). Subscribe anytime to keep online booking uninterrupted.
          </div>
          <button
            type="button"
            onClick={() => setView('billing')}
            className="px-3 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white font-semibold"
          >
            Choose Plan
          </button>
        </div>
      )}

      {!isAccountSuspended && billingSummary?.billing_enabled && Array.isArray(billingSummary.alerts) && billingSummary.alerts.length > 0 && view !== 'billing' && canViewBilling && !loadError && (
        <div className="bg-amber-50 border border-amber-200 rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs text-amber-900">
          <div className="font-medium">{billingSummary.alerts[0].message}</div>
          <button
            type="button"
            onClick={() => setView('billing')}
            className="px-3 py-1.5 rounded-xl bg-amber-600 hover:bg-amber-700 text-white font-semibold"
          >
            View Billing
          </button>
        </div>
      )}

      {onboardingStatus && !onboardingStatus.onboarding_completed && view !== 'onboarding' && canAccessOnboarding && !loadError && (
        <div className="bg-[#EEF1FF] border border-[#BECBFF] rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3">
          <div className="text-xs text-[#171923]">
            <span className="font-bold text-[#304BFF]">Clinic Onboarding In Progress:</span>{' '}
            Complete your clinic profile, doctors, visit reasons, WhatsApp integration, and subscription setup (Step{' '}
            {onboardingStatus.onboarding_step || 1} of 6).
          </div>
          <button
            type="button"
            onClick={() => {
              onboardingDismissedRef.current = false
              setView('onboarding')
            }}
            className="px-3 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold transition"
          >
            Resume Onboarding
          </button>
        </div>
      )}

      {webhookWarning && (canManageSettings || isTenantAdmin) && !loadError && (
        <div
          role="alert"
          className="rounded-2xl border border-amber-300 bg-amber-50 px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-xs text-amber-950"
        >
          <div>
            <span className="font-bold">WhatsApp webhook not secured:</span>{' '}
            {webhookWarning.unsignedLast24h > 0
              ? `Received ${webhookWarning.unsignedLast24h} unsigned Chatwoot webhook(s) in the last 24 hours. Open Integrations to configure your signing secret.`
              : 'Configure your Chatwoot webhook secret in Integrations to verify incoming WhatsApp webhooks.'}
          </div>
          <button
            type="button"
            onClick={() => setView('integrations')}
            className="px-3 py-1.5 rounded-xl bg-amber-700 hover:bg-amber-800 text-white text-xs font-semibold transition"
          >
            Secure Webhook
          </button>
        </div>
      )}

      {lostClinicalUsers.length > 0 && !loadError && (
        <div
          role="status"
          data-testid="clinical-access-migration-notice"
          className="rounded-2xl border border-[#BECBFF] bg-[#EEF1FF] px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs text-[#171923]"
        >
          <div>
            <span className="font-bold text-[#304BFF]">Clinical Access Updated (Least Privilege):</span>{' '}
            Non-doctor staff ({lostClinicalUsers.map((u) => u.email || u.full_name).join(', ')}) no longer have access to clinical notes, allergies, or prescriptions by default. Review Team &amp; Access to assign the Clinician preset or clinical permissions if needed.
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setView('team')}
              className="px-3 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold transition"
            >
              Review Team
            </button>
            <button
              type="button"
              onClick={handleDismissClinicalNotice}
              className="px-3 py-1.5 rounded-xl border border-[#BECBFF] bg-white hover:bg-[#F5F5F0] text-[#171923] text-xs font-semibold transition"
            >
              Dismiss Notice
            </button>
          </div>
        </div>
      )}

      {gcalBanner && !loadError && (
        <div
          className={`rounded-2xl border px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-xs ${
            gcalBanner.ok
              ? 'bg-emerald-50 border-emerald-200 text-emerald-900'
              : 'bg-rose-50 border-rose-200 text-rose-900'
          }`}
        >
          <span className="font-semibold">{gcalBanner.text}</span>
          <button
            type="button"
            onClick={() => setGcalBanner(null)}
            className="text-xs font-bold underline"
          >
            Dismiss
          </button>
        </div>
      )}

      {userProfile?.calendar_scope === 'own' && !loadError && (
        <div className="bg-[#EEF1FF] border border-[#BECBFF] rounded-2xl px-4 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-[#171923]">
          <div>
            <span className="font-bold text-[#304BFF]">Own Schedule View:</span>{' '}
            Your clinic administrator scoped your account to view and manage only appointments assigned to your schedule.
          </div>
        </div>
      )}

      {userProfile?.user_onboarding_completed === false && view !== 'user-onboarding' && view !== 'onboarding' && !loadError && (
        <div className="bg-[#F5F5F0] border border-[#E6E7EB] rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-3">
          <div className="text-xs text-[#171923]">
            <span className="font-bold text-[#304BFF]">Personal Profile Setup:</span>{' '}
            Complete your personal onboarding to set your clinical title, schedule link, and preferences.
          </div>
          <button
            type="button"
            onClick={() => {
              userOnboardingDismissedRef.current = false
              setView('user-onboarding')
            }}
            className="px-3 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold transition"
          >
            Complete My Onboarding
          </button>
        </div>
      )}

      {/* Primary View Switcher */}
      {loadError ? (
        <div
          role="alert"
          className="bg-rose-50 border-2 border-rose-300 rounded-2xl p-6 text-rose-900 shadow-sm space-y-3 my-4"
        >
          <div className="flex items-center gap-2">
            <span className="text-2xl" aria-hidden="true">⚠️</span>
            <h2 className="text-lg font-bold">Failed to Load Dashboard Data</h2>
          </div>
          <p className="text-sm text-rose-800">
            An error occurred while loading your profile or clinic appointments.
          </p>
          <div className="bg-white/90 p-3 rounded-xl border border-rose-200 text-xs font-mono text-rose-950 space-y-1">
            <div><span className="font-semibold">Status:</span> {loadError.status}</div>
            <div><span className="font-semibold">Code:</span> {loadError.code}</div>
            {loadError.message && (
              <div><span className="font-semibold">Details:</span> {loadError.message}</div>
            )}
          </div>
          {loadError.status === 404 && (
            <div className="bg-amber-50 border border-amber-200 rounded-xl p-3 text-xs text-amber-900 space-y-1">
              <p className="font-semibold">Clinic or user account not found on the backend server.</p>
              <p>If your server recently restarted or uses an ephemeral database, the clinic may need to be registered again.</p>
            </div>
          )}
          <div className="pt-2 flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleRetry}
              className="px-4 py-2 bg-rose-600 hover:bg-rose-700 text-white text-xs font-bold rounded-xl transition shadow-sm inline-flex items-center gap-2"
            >
              🔄 Retry
            </button>
            {loadError.status === 404 && (
              <>
                <a
                  href="/signup"
                  className="px-4 py-2 bg-[#171923] hover:bg-slate-800 text-white text-xs font-bold rounded-xl transition shadow-sm inline-flex items-center"
                >
                  Register Clinic (/signup)
                </a>
                <a
                  href="/login"
                  className="px-4 py-2 border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] text-[#171923] text-xs font-bold rounded-xl transition shadow-sm inline-flex items-center"
                >
                  Log In Again
                </a>
              </>
            )}
          </div>
        </div>
      ) : view === 'dashboard' ? (
        <OverviewDashboard
          appointments={appointments}
          doctors={activeDoctors}
          patients={patients}
          sessions={effectiveSessions}
          onNavigate={handleSidebarSelect}
          onSelectAppointment={(ap) => setInspectedAppointment(ap)}
          onSelectPatient={(pt) => {
            if (!canViewPatients) return
            setSelectedPatient(pt)
            setView('patients')
          }}
          onNewAppointment={onAddFromTable}
          canCreateAppointment={canCreateAppointments && !isAccountSuspended}
        />
      ) : view === 'flow' ? (
        canViewFlow ? (
          <PatientFlowBoard
            tenant={tenant}
            appointments={appointments}
            doctors={activeDoctors}
            canCreate={canManageFlow && !isAccountSuspended}
            canEdit={canManageFlow && !isAccountSuspended}
            onAppointmentsChanged={loadProfileAndData}
          />
        ) : (
          <div className="rounded-2xl border border-amber-200 bg-amber-50 p-5 text-xs text-amber-900">
            You do not have permission (flow.view) to access Patient Flow.
          </div>
        )
      ) : view === 'patients' ? (
        canViewPatients ? (
          <PatientDirectory
            tenant={tenant}
            patients={patients}
            appointments={appointments}
            selectedPatient={selectedPatient}
            onSelectPatient={setSelectedPatient}
            onPatientCreated={(created) => setPatients((prev) => [created, ...prev])}
            onPatientUpdated={(updated) =>
              setPatients((prev) =>
                prev.map((item) =>
                  item.id === updated.id || (item.phone && item.phone === updated.phone)
                    ? { ...item, ...updated }
                    : item
                )
              )
            }
            onBookForPatient={(pt) => {
              loadDoctors()
              setEditing({
                patient_name: pt.name || '',
                patient_phone: pt.phone || '',
                patient_email: pt.email || '',
                doctor: activeDoctors[0]?.name || '',
                date: todayInNairobi,
                time: '10:30',
                reason: '',
                status: 'pending',
              })
            }}
            canCreatePatient={canManagePatients && !isAccountSuspended}
            canManagePatient={canManagePatients && !isAccountSuspended}
            canCreateAppointment={canCreateAppointments && !isAccountSuspended}
            canViewClinicalRecords={canViewRecords}
            canWriteClinicalRecords={canWriteRecords && !isAccountSuspended}
            canWritePrescriptions={canWritePrescriptions && !isAccountSuspended}
          />
        ) : (
          <div className="rounded-2xl border border-amber-200 bg-amber-50 p-5 text-xs text-amber-900">
            You do not have permission (patients.view) to access the Patient Directory.
          </div>
        )
      ) : view === 'records' ? (
        canViewRecords ? (
          <VisitsRecordsView
            tenant={tenant}
            appointments={appointments}
            doctors={activeDoctors}
            onSelectAppointment={(ap) => setInspectedAppointment(ap)}
            onQuickBookSlot={({ date, time, doctor }) => {
              loadDoctors()
              setEditing({
                patient_name: '',
                doctor: doctor || '',
                date: date || todayInNairobi,
                time: time || '10:30',
                reason: 'Follow-up Consultation',
                status: 'confirmed',
              })
            }}
            canCreateAppointment={canCreateAppointments && !isAccountSuspended}
            canViewRecords={canViewRecords}
            canWriteRecords={canWriteRecords && !isAccountSuspended}
          />
        ) : (
          <div className="rounded-2xl border border-amber-200 bg-amber-50 p-5 text-xs text-amber-900">
            You do not have permission (records.view) to access Visits &amp; Medical Records.
          </div>
        )
      ) : view === 'conversations' ? (
        <AIConversationsInbox
          tenant={tenant}
          clinicName={clinicName}
          clinicLogoUrl={clinicLogoUrl}
          liveSessions={aiSessions}
          onSessionsChange={setAiSessions}
          onCreateBookingFromIntent={(draft) => {
            loadDoctors()
            setEditing({
              patient_name: draft.patient_name || '',
              patient_phone: draft.phone || '',
              doctor: draft.doctor || '',
              date: draft.date || todayInNairobi,
              time: draft.time || '10:30',
              reason: draft.reason || '',
              status: 'confirmed',
            })
          }}
        />
      ) : view === 'analytics' ? (
        <ReportsAnalyticsView
          tenant={tenant}
          appointments={appointments}
          doctors={activeDoctors}
          patients={patients}
          sessions={effectiveSessions}
        />
      ) : view === 'onboarding' ? (
        <ClinicOnboarding
          tenant={tenant}
          initialData={onboardingStatus}
          onDoctorsChanged={handleDoctorsChanged}
          onSkip={() => {
            onboardingDismissedRef.current = true
            hasAutoOpenedOnboardingRef.current = true
            setView(canViewAppointments ? 'dashboard' : 'doctors')
          }}
          onCompleted={() => {
            onboardingDismissedRef.current = true
            hasAutoOpenedOnboardingRef.current = true
            setOnboardingStatus((prev) =>
              prev
                ? { ...prev, onboarding_completed: true, onboarding_step: 6 }
                : { onboarding_completed: true, onboarding_step: 6 }
            )
            loadDoctors()
            loadOnboardingStatus()
            setView(canViewAppointments ? 'dashboard' : 'doctors')
          }}
        />
      ) : view === 'user-onboarding' ? (
        <UserOnboarding
          tenant={tenant}
          userProfile={userProfile}
          doctors={activeDoctors}
          clinicName={clinicName}
          onSkip={() => {
            userOnboardingDismissedRef.current = true
            hasAutoOpenedUserOnboardingRef.current = true
            setView(canViewAppointments ? 'dashboard' : 'doctors')
          }}
          onCompleted={(updatedUser) => {
            userOnboardingDismissedRef.current = true
            hasAutoOpenedUserOnboardingRef.current = true
            if (updatedUser) setLocalUserProfile(updatedUser)
            if (permCtx.refresh) permCtx.refresh()
            loadDoctors()
            setView(canViewAppointments ? 'dashboard' : 'doctors')
          }}
        />
      ) : view === 'doctors' ? (
        <div className="space-y-4">
          {activeDoctors.length > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-[#E6E7EB] bg-white px-4 py-3 shadow-card">
              <span className="text-xs font-semibold text-[#171923]">
                Inspect doctor availability & upcoming queue:
              </span>
              <div className="flex flex-wrap gap-1.5">
                {activeDoctors.map((doc) => (
                  <button
                    key={doc.id}
                    type="button"
                    onClick={() => setInspectedDoctor(doc)}
                    className="rounded-xl bg-[#EEF1FF] px-3 py-1.5 text-xs font-semibold text-[#304BFF] hover:bg-[#DCE3FF]"
                  >
                    {doc.name} Schedule
                  </button>
                ))}
              </div>
            </div>
          )}
          <DoctorManagement tenant={tenant} onDoctorsChanged={handleDoctorsChanged} />
        </div>
      ) : view === 'team' ? (
        <TeamManagement tenant={tenant} />
      ) : view === 'setup' || view === 'settings' ? (
        <div className="space-y-4">
          {canAccessOnboarding && (
            <div className="bg-white border border-[#E6E7EB] rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-2 shadow-card">
              <div className="text-xs text-[#707582]">
                Want a guided walkthrough of profile, doctors, visit reasons, WhatsApp integration, and subscription plans?
              </div>
              <button
                type="button"
                onClick={() => {
                  onboardingDismissedRef.current = false
                  setView('onboarding')
                }}
                className="px-3.5 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold transition"
              >
                Open Clinic Onboarding Wizard
              </button>
            </div>
          )}
          <ClinicSetup tenant={tenant} includeDoctors={false} />
        </div>
      ) : view === 'share' ? (
        <ShareAndEmbed tenant={tenant} />
      ) : view === 'integrations' ? (
        <IntegrationsSettings tenant={tenant} />
      ) : view === 'audit' ? (
        <AuditLogTable tenant={tenant} />
      ) : view === 'billing' ? (
        <BillingTab tenant={tenant} />
      ) : view === 'schedule' ? (
        <DoctorScheduleView
          tenant={tenant}
          doctors={activeDoctors}
          userProfile={userProfile}
          canEdit={canEditAppointments && !isAccountSuspended}
          canCancel={canCancelAppointments && !isAccountSuspended}
          onSelectAppointment={(ap) => setInspectedAppointment(ap)}
          onRescheduleAppointment={onEditAppointment}
          onCancelAppointment={(ap) => handleStatusTransition(ap, 'cancelled')}
          todayInNairobi={todayInNairobi}
        />
      ) : view === 'notifications' ? (
        <NotificationsView
          tenant={tenant}
          canViewNotifications={canSendNotifications || isTenantAdmin}
          canManageTemplates={canManageSettings || isTenantAdmin}
          doctors={activeDoctors}
          billingSummary={billingSummary}
          onRenewNow={() => setView('billing')}
          onOpenEmergencyWizard={() =>
            setEmergencyWizardState({
              open: true,
              doctorId: '',
              from: todayInNairobi,
              to: todayInNairobi,
            })
          }
        />
      ) : (
        <>
          {appointments.some((a) => a.status === 'pending') && (
            <div className="bg-[#EEF1FF] border border-[#BECBFF] rounded-2xl px-4 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
              <div className="flex items-center gap-2">
                <span className="inline-flex items-center rounded-full bg-[#304BFF] px-2.5 py-0.5 text-[11px] font-bold text-white">
                  Needs confirmation: {appointments.filter((a) => a.status === 'pending').length}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setFStatus(fStatus === 'pending' ? '' : 'pending')
                    setView('table')
                  }}
                  className="font-semibold text-[#304BFF] hover:underline"
                >
                  {fStatus === 'pending' ? 'Show all statuses' : 'Filter pending list'}
                </button>
              </div>
              {canConfirmAppointments && !isAccountSuspended && selectedPendingIds.length > 0 && (
                <button
                  type="button"
                  onClick={handleBulkConfirm}
                  className="rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3 py-1.5 text-xs font-semibold text-white"
                >
                  Confirm Selected ({selectedPendingIds.length})
                </button>
              )}
            </div>
          )}
          {confirmBanner && (
            <div
              className={`rounded-2xl border px-4 py-2.5 text-xs font-semibold ${
                confirmBanner.ok
                  ? 'bg-emerald-50 border-emerald-200 text-emerald-800'
                  : 'bg-rose-50 border-rose-200 text-rose-800'
              }`}
            >
              {confirmBanner.text}
            </div>
          )}
          {(view === 'table' || view === 'list') && (
            <div className="bg-white border border-[#E6E7EB] rounded-2xl p-4 shadow-card space-y-2.5">
              <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-6 gap-2.5">
                <input value={fPatient} onChange={(e)=>setFPatient(e.target.value)} className="border border-[#E6E7EB] rounded-xl p-2 text-xs min-w-0 w-full focus:border-[#304BFF] focus:outline-none" placeholder="Filter patient" />
                <input value={fDoctor} onChange={(e)=>setFDoctor(e.target.value)} className="border border-[#E6E7EB] rounded-xl p-2 text-xs min-w-0 w-full focus:border-[#304BFF] focus:outline-none" placeholder="Filter doctor" />
                <input value={fDate} onChange={(e)=>setFDate(e.target.value)} className="border border-[#E6E7EB] rounded-xl p-2 text-xs min-w-0 w-full focus:border-[#304BFF] focus:outline-none" placeholder="Filter date" title="Filter date (YYYY-MM-DD)" />
                <input value={fTime} onChange={(e)=>setFTime(e.target.value)} className="border border-[#E6E7EB] rounded-xl p-2 text-xs min-w-0 w-full focus:border-[#304BFF] focus:outline-none" placeholder="Filter time" title="Filter time (HH:MM)" />
                <input value={fReason} onChange={(e)=>setFReason(e.target.value)} className="border border-[#E6E7EB] rounded-xl p-2 text-xs min-w-0 w-full focus:border-[#304BFF] focus:outline-none" placeholder="Filter reason" />
                <select value={fStatus} onChange={(e)=>setFStatus(e.target.value)} className="border border-[#E6E7EB] rounded-xl p-2 text-xs bg-white min-w-0 w-full focus:border-[#304BFF] focus:outline-none">
                  <option value="">All statuses</option>
                  {APPOINTMENT_STATUSES.map((s) => (
                    <option key={s.key} value={s.key}>
                      {s.key}
                    </option>
                  ))}
                </select>
              </div>
              <div className="flex justify-end">
                <button className="text-xs font-semibold text-[#304BFF] hover:underline" onClick={clearFilters}>Clear filters</button>
              </div>
            </div>
          )}

          {loading ? (
            <p className="text-center py-8 text-sm text-[#707582]">Loading appointments...</p>
          ) : view === 'table' ? (
            <AppointmentTable
              appointments={filtered}
              onInspect={(ap) => setInspectedAppointment(ap)}
              onEdit={canEditAppointments ? onEditAppointment : undefined}
              onConfirm={canConfirmAppointments && !isAccountSuspended ? handleConfirmAppointment : undefined}
              onDecline={canConfirmAppointments && !isAccountSuspended ? (ap) => handleDeclineAppointment(ap, 'clinic') : undefined}
              onCancel={canCancelAppointments ? onCancel : undefined}
              onDelete={canDeleteAppointments ? onDelete : undefined}
              selectedIds={selectedPendingIds}
              onToggleSelect={canConfirmAppointments && !isAccountSuspended ? handleToggleSelectPending : undefined}
              canEdit={canEditAppointments}
              canConfirm={canConfirmAppointments && !isAccountSuspended}
              canCancel={canCancelAppointments}
              canDelete={canDeleteAppointments}
            />
          ) : view === 'list' ? (
            <AppointmentListView
              appointments={filtered}
              rawCount={(appointments || []).length}
              onInspect={(ap) => setInspectedAppointment(ap)}
              onEdit={canEditAppointments ? onEditAppointment : undefined}
              onCancel={canCancelAppointments ? onCancel : undefined}
              onDelete={canDeleteAppointments ? onDelete : undefined}
              canEdit={canEditAppointments}
              canCancel={canCancelAppointments}
              canDelete={canDeleteAppointments}
            />
          ) : (
            <Calendar
              view={calendarMode}
              date={currentDate}
              onChangeDate={setCurrentDate}
              appointments={filtered}
              onAdd={canCreateAppointments ? onAddFromCalendar : undefined}
              onEdit={canEditAppointments ? onEditAppointment : undefined}
              onCancel={canCancelAppointments ? onCancel : undefined}
              onDelete={canDeleteAppointments ? onDelete : undefined}
              canCreate={canCreateAppointments}
              canEdit={canEditAppointments}
              canCancel={canCancelAppointments}
              canDelete={canDeleteAppointments}
            />
          )}
        </>
      )}

      {/* Drawers */}
      <AppointmentDetailDrawer
        tenant={tenant}
        appointment={inspectedAppointment}
        onClose={() => setInspectedAppointment(null)}
        onEdit={onEditAppointment}
        onUpdateStatus={handleStatusTransition}
        onConfirm={handleConfirmAppointment}
        onDecline={handleDeclineAppointment}
        onDelete={onDelete}
        canEdit={canEditAppointments && !isAccountSuspended}
        canConfirm={canConfirmAppointments && !isAccountSuspended}
        canCancel={canCancelAppointments && !isAccountSuspended}
        canDelete={canDeleteAppointments && !isAccountSuspended}
      />

      <DoctorDetailDrawer
        tenant={tenant}
        doctor={inspectedDoctor}
        appointments={appointments}
        onClose={() => setInspectedDoctor(null)}
        onHandleTimeOffConflicts={
          canSendNotifications || isTenantAdmin
            ? ({ doctorId, from, to }) =>
                setEmergencyWizardState({
                  open: true,
                  doctorId: String(doctorId),
                  from,
                  to,
                })
            : undefined
        }
        onBookWithDoctor={
          canCreateAppointments && !isAccountSuspended
            ? (doc) => {
                setInspectedDoctor(null)
                setEditing({
                  patient_name: '',
                  doctor: doc.name,
                  date: todayInNairobi,
                  time: '10:30',
                  reason: '',
                  status: 'pending',
                })
              }
            : undefined
        }
      />

      {/* Create / Edit Appointment Modal */}
      {editing && (
        <div className="fixed inset-0 bg-[#171923]/45 backdrop-blur-xs grid place-items-center p-4 z-50 overflow-y-auto">
          <div className="bg-white border border-[#E6E7EB] rounded-2xl shadow-elevated w-full max-w-lg p-6 space-y-4">
            <h3 className="text-lg font-bold text-[#171923]">
              {editing.id ? `Edit Appointment #${editing.id}` : 'Create Appointment'}
            </h3>

            {modalError && (
              <div className="p-3 bg-rose-50 border border-rose-200 rounded-xl text-sm text-rose-700 space-y-2">
                <p className="font-semibold">{modalError}</p>
                {conflictAlternatives.length > 0 && (
                  <div className="mt-2 pt-2 border-t border-rose-200">
                    <p className="text-xs font-semibold text-[#171923] mb-1.5">
                      Available alternative slots:
                    </p>
                    <div className="flex flex-wrap gap-1.5">
                      {conflictAlternatives.map((alt) => (
                        <button
                          type="button"
                          key={alt}
                          onClick={() => {
                            setEditing((prev) => ({ ...prev, time: alt }))
                            setConflictAlternatives([])
                            setModalError('')
                          }}
                          className="px-2.5 py-1 text-xs font-bold bg-white text-[#304BFF] border border-[#BECBFF] rounded-lg shadow-xs hover:bg-[#EEF1FF] transition"
                        >
                          ⏱️ {alt}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}

            <div className="grid grid-cols-2 gap-3">
              <L label="Patient Name *">
                <input
                  required
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm focus:border-[#304BFF] focus:outline-none"
                  value={editing.patient_name || ''}
                  onChange={(e) => setEditing({ ...editing, patient_name: e.target.value })}
                  placeholder="e.g. John Doe"
                />
              </L>

              <L label="Doctor *">
                <select
                  required
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                  value={editing.doctor || ''}
                  onChange={(e) => setEditing({ ...editing, doctor: e.target.value, time: '' })}
                >
                  <option value="">Select a doctor...</option>
                  {activeDoctors.map((doc) => (
                    <option key={doc.id} value={doc.name}>
                      {doc.name} {doc.specialty ? `(${doc.specialty})` : ''}
                    </option>
                  ))}
                  {editing.doctor && !activeDoctors.some((d) => d.name === editing.doctor) && (
                    <option value={editing.doctor}>{editing.doctor}</option>
                  )}
                </select>
              </L>

              <L label="Date *">
                <input
                  type="date"
                  required
                  min={todayInNairobi}
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm focus:border-[#304BFF] focus:outline-none"
                  value={editing.date || ''}
                  onChange={(e) => setEditing({ ...editing, date: e.target.value, time: '' })}
                />
                <span className="text-[10px] text-[#707582]">Clinic Timezone: Africa/Nairobi</span>
              </L>

              <L label="Time *">
                {editing.doctor && editing.date && availableSlots.length > 0 ? (
                  <select
                    className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                    value={editing.time || ''}
                    onChange={(e) => setEditing({ ...editing, time: e.target.value })}
                  >
                    <option value="">Select an available slot...</option>
                    {availableSlots.map((slot) => (
                      <option key={slot} value={slot}>
                        {slot}
                      </option>
                    ))}
                    {editing.time && !availableSlots.includes(editing.time) && (
                      <option value={editing.time}>{editing.time} (Current)</option>
                    )}
                  </select>
                ) : (
                  <input
                    type="time"
                    required
                    className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm focus:border-[#304BFF] focus:outline-none"
                    value={editing.time || ''}
                    onChange={(e) => setEditing({ ...editing, time: e.target.value })}
                  />
                )}
                {loadingSlots && (
                  <span className="text-[10px] text-[#304BFF] animate-pulse">Loading slots...</span>
                )}
                {!loadingSlots && editing.doctor && editing.date && availableSlots.length === 0 && (
                  <span className="text-[10px] text-amber-600">No free slots on this date</span>
                )}
              </L>

              <L label="Patient Phone">
                <input
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm focus:border-[#304BFF] focus:outline-none"
                  value={editing.patient_phone || editing.phone || ''}
                  onChange={(e) => setEditing({ ...editing, patient_phone: e.target.value })}
                  placeholder="+254 712 345 678"
                />
              </L>

              <L label="Patient Email">
                <input
                  type="email"
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm focus:border-[#304BFF] focus:outline-none"
                  value={editing.patient_email || editing.email || ''}
                  onChange={(e) => setEditing({ ...editing, patient_email: e.target.value })}
                  placeholder="patient@example.com"
                />
              </L>

              <L label="Reason" className="col-span-2">
                <input
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm focus:border-[#304BFF] focus:outline-none"
                  value={editing.reason || ''}
                  onChange={(e) => setEditing({ ...editing, reason: e.target.value })}
                  placeholder="e.g. General consultation"
                />
              </L>

              <L label="Status" className="col-span-2">
                <select
                  className="border border-[#E6E7EB] rounded-xl p-2 w-full text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                  value={editing.status || 'pending'}
                  onChange={(e) => setEditing({ ...editing, status: e.target.value })}
                >
                  {APPOINTMENT_STATUSES.map((s) => (
                    <option key={s.key} value={s.key}>
                      {s.key}
                    </option>
                  ))}
                </select>
              </L>
            </div>

            <div className="flex justify-end gap-2 pt-3 border-t border-[#E6E7EB]">
              <button
                type="button"
                className="px-4 py-2 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0] transition"
                onClick={() => {
                  setEditing(null)
                  setModalError('')
                  setConflictAlternatives([])
                }}
              >
                Cancel
              </button>
              <button
                type="button"
                className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold shadow-sm transition"
                onClick={onSave}
              >
                {editing.id ? 'Save Changes' : 'Create Appointment'}
              </button>
            </div>
          </div>
        </div>
      )}
      <DoctorUnavailableWizardModal
        tenant={tenant}
        open={emergencyWizardState.open}
        doctors={activeDoctors}
        initialDoctorId={emergencyWizardState.doctorId}
        initialFrom={emergencyWizardState.from}
        initialTo={emergencyWizardState.to}
        billingSummary={billingSummary}
        onRenewNow={() => {
          setEmergencyWizardState({ open: false, doctorId: '', from: '', to: '' })
          setView('billing')
        }}
        onClose={() => setEmergencyWizardState({ open: false, doctorId: '', from: '', to: '' })}
        onCompleted={() => loadProfileAndData()}
      />

      <BillingLoginWarningModal
        billingSummary={billingSummary}
        open={
          billingModalOpen ||
          (!hasShownBillingModalRef.current &&
            canViewBilling &&
            Boolean(getPrimaryLadderWarning(billingSummary)) &&
            (() => {
              hasShownBillingModalRef.current = true
              return true
            })())
        }
        onClose={() => {
          hasShownBillingModalRef.current = true
          setBillingModalOpen(false)
        }}
        onRenewNow={() => {
          hasShownBillingModalRef.current = true
          setBillingModalOpen(false)
          setView('billing')
        }}
      />
    </AppShell>
  )
}

function L({ label, children, className = '' }) {
  return (
    <label className={`flex flex-col gap-1 ${className}`}>
      <span className="text-xs font-semibold text-[#707582]">{label}</span>
      {children}
    </label>
  )
}
