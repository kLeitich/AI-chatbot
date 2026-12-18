"use client"

import { useEffect, useState, useCallback, useMemo } from 'react'
import { useRouter } from 'next/navigation'
import {
  Activity,
  AlertTriangle,
  Building2,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  CreditCard,
  History,
  Kanban,
  KeyRound,
  LayoutDashboard,
  ListTodo,
  LogOut,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Server,
  ShieldCheck,
  Sparkles,
  Stethoscope,
  TrendingUp,
  UserPlus,
  Users,
  X,
} from 'lucide-react'
import api from '../../../lib/api'
import { signOutClerkSession } from '../../../lib/clerkAuth'
import AppointmentStatusBadge from '../../../components/appointments/AppointmentStatusBadge'
import { APPOINTMENT_STATUSES } from '../../../mock-data/clinicalData'
import { DateRangeControls } from '../../../components/platform/PlatformVisuals'
import { OverviewTab, RevenueTab, UsageTab, SignupsTab, HealthTab } from '../../../components/platform/PlatformAnalyticsTabs'
import { ClientsTab, ClientProfileModal, PipelineTab, TasksTab } from '../../../components/platform/PlatformCRMTabs'

export default function PlatformDashboardPage() {
  const router = useRouter()
  const [tab, setTab] = useState('tenants') // 'tenants' | 'users' | 'doctors' | 'appointments' | 'audit' | 'billing'
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')

  // Account menu & password modal
  const [showProfileMenu, setShowProfileMenu] = useState(false)
  const [showPasswordModal, setShowPasswordModal] = useState(false)
  const [passwordData, setPasswordData] = useState({ currentPassword: '', newPassword: '', confirmPassword: '' })
  const [pwdError, setPwdError] = useState('')
  const [pwdSuccess, setPwdSuccess] = useState('')
  const [pwdSaving, setPwdSaving] = useState(false)

  // Data states
  const [tenants, setTenants] = useState([])
  const [unsignedWebhooks, setUnsignedWebhooks] = useState([])
  const [users, setUsers] = useState([])
  const [doctors, setDoctors] = useState([])
  const [appointmentsData, setAppointmentsData] = useState({ appointments: [], total: 0, page: 1, limit: 20 })
  const [auditData, setAuditData] = useState({ logs: [], total: 0, page: 1, limit: 50 })
  const [billingTenants, setBillingTenants] = useState([])
  const [billingPlansData, setBillingPlansData] = useState({ plans: [], packs: [], trial_days: 14 })
  const [billPlanFilter, setBillPlanFilter] = useState('')
  const [billStatusFilter, setBillStatusFilter] = useState('')
  const [mismatchPayments, setMismatchPayments] = useState([])
  const [unallocatedPayments, setUnallocatedPayments] = useState([])
  const [priceBookMeta, setPriceBookMeta] = useState({ active: null, versions: [], stale_price_book_banner: false, days_since_last_change: 0 })
  const [priceDraft, setPriceDraft] = useState(null)
  const [priceApplyToExisting, setPriceApplyToExisting] = useState(false)
  const [priceEffectiveFrom, setPriceEffectiveFrom] = useState('')
  const [priceConfirmLarge, setPriceConfirmLarge] = useState(false)
  const [priceTypedConfirm, setPriceTypedConfirm] = useState('')
  const [priceReason, setPriceReason] = useState('')
  const [priceBusy, setPriceBusy] = useState(false)
  const [priceErr, setPriceErr] = useState('')
  const [priceMsg, setPriceMsg] = useState('')
  const [metricsData, setMetricsData] = useState(null)
  const [metricsFrom, setMetricsFrom] = useState('')
  const [metricsTo, setMetricsTo] = useState('')
  const [metricsLoading, setMetricsLoading] = useState(false)
  const [analyticsRange, setAnalyticsRange] = useState('30d')
  const [analyticsFrom, setAnalyticsFrom] = useState('')
  const [analyticsTo, setAnalyticsTo] = useState('')
  const [overviewData, setOverviewData] = useState(null)
  const [revenueData, setRevenueData] = useState(null)
  const [usageData, setUsageData] = useState(null)
  const [signupsData, setSignupsData] = useState(null)
  const [healthData, setHealthData] = useState(null)
  const [analyticsLoading, setAnalyticsLoading] = useState(false)
  const [crmAccountsData, setCrmAccountsData] = useState({ items: [], total: 0 })
  const [crmFilters, setCrmFilters] = useState({ search: '', stage: '', health: '', plan: '' })
  const [crmSavedFilters, setCrmSavedFilters] = useState([])
  const [crmPipelineData, setCrmPipelineData] = useState(null)
  const [crmTasksData, setCrmTasksData] = useState({ items: [], total: 0 })
  const [crmTaskScope, setCrmTaskScope] = useState('all')
  const [crmProfile, setCrmProfile] = useState(null)
  const [crmLoading, setCrmLoading] = useState(false)
  const [adjustTarget, setAdjustTarget] = useState(null)
  const [adjustForm, setAdjustForm] = useState({ type: 'grant_credits', quantity: 20, plan: 'starter', status: 'active', reason: '' })
  const [adjustError, setAdjustError] = useState('')
  const [adjustSuccess, setAdjustSuccess] = useState('')
  const [adjustBusy, setAdjustBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  // Doctor filter
  const [docTenantFilter, setDocTenantFilter] = useState('')

  // Appointment filters
  const [apTenantFilter, setApTenantFilter] = useState('')
  const [apDoctorFilter, setApDoctorFilter] = useState('')
  const [apStartFilter, setApStartFilter] = useState('')
  const [apEndFilter, setApEndFilter] = useState('')
  const [apStatusFilter, setApStatusFilter] = useState('')
  const [apPage, setApPage] = useState(1)

  // Audit filters
  const [auditActionFilter, setAuditActionFilter] = useState('')
  const [auditEntityFilter, setAuditEntityFilter] = useState('')
  const [auditPage, setAuditPage] = useState(1)

  const handleLogout = async () => {
    if (typeof window !== 'undefined') {
      localStorage.removeItem('token')
      localStorage.removeItem('tenant_id')
      localStorage.removeItem('tenant')
      localStorage.removeItem('role')
    }
    await signOutClerkSession()
    router.replace('/login')
  }

  const handleChangePassword = async () => {
    setPwdError('')
    setPwdSuccess('')
    if (!passwordData.currentPassword || !passwordData.newPassword) {
      setPwdError('Current and new password required')
      return
    }
    if (passwordData.newPassword !== passwordData.confirmPassword) {
      setPwdError('New passwords do not match')
      return
    }
    if (passwordData.newPassword.length < 10) {
      setPwdError('New password must be at least 10 characters long')
      return
    }

    setPwdSaving(true)
    try {
      await api.post('/auth/change-password', {
        current_password: passwordData.currentPassword,
        new_password: passwordData.newPassword,
      })
      setPwdSuccess('Password changed successfully!')
      setPasswordData({ currentPassword: '', newPassword: '', confirmPassword: '' })
      setTimeout(() => setShowPasswordModal(false), 1200)
    } catch (err) {
      setPwdError(err?.response?.data?.message || 'Failed to change password')
    } finally {
      setPwdSaving(false)
    }
  }

  const loadTenants = useCallback(async () => {
    try {
      const [tRes, uRes] = await Promise.all([
        api.get('/platform/tenants'),
        api.get('/platform/security/chatwoot-unsigned').catch(() => ({ data: [] })),
      ])
      setTenants(tRes.data || [])
      setUnsignedWebhooks(Array.isArray(uRes.data) ? uRes.data : [])
    } catch (err) {
      console.error(err)
    }
  }, [])

  const loadUsers = useCallback(async () => {
    try {
      const res = await api.get('/platform/users')
      setUsers(res.data || [])
    } catch (err) {
      console.error(err)
    }
  }, [])

  const loadDoctors = useCallback(async () => {
    try {
      const params = new URLSearchParams()
      if (docTenantFilter) params.set('tenant_id', docTenantFilter)
      const res = await api.get(`/platform/doctors?${params.toString()}`)
      setDoctors(res.data || [])
    } catch (err) {
      console.error(err)
    }
  }, [docTenantFilter])

  const loadAppointments = useCallback(async () => {
    try {
      const params = new URLSearchParams()
      if (apTenantFilter) params.set('tenant_id', apTenantFilter)
      if (apDoctorFilter) params.set('doctor_id', apDoctorFilter)
      if (apStartFilter) params.set('start_date', apStartFilter)
      if (apEndFilter) params.set('end_date', apEndFilter)
      if (apStatusFilter) params.set('status', apStatusFilter)
      params.set('page', String(apPage))
      params.set('limit', '20')

      const res = await api.get(`/platform/appointments?${params.toString()}`)
      setAppointmentsData(res.data || { appointments: [], total: 0, page: 1, limit: 20 })
    } catch (err) {
      console.error(err)
    }
  }, [apTenantFilter, apDoctorFilter, apStartFilter, apEndFilter, apStatusFilter, apPage])

  const loadAuditLogs = useCallback(async () => {
    try {
      const params = new URLSearchParams()
      if (auditActionFilter) params.set('action', auditActionFilter)
      if (auditEntityFilter) params.set('entity', auditEntityFilter)
      params.set('page', String(auditPage))
      params.set('limit', '50')

      const res = await api.get(`/platform/audit?${params.toString()}`)
      setAuditData(res.data || { logs: [], total: 0, page: 1, limit: 50 })
    } catch (err) {
      console.error(err)
    }
  }, [auditActionFilter, auditEntityFilter, auditPage])

  const loadBillingTenants = useCallback(async () => {
    try {
      const [tRes, pRes, mRes, uRes] = await Promise.all([
        api.get('/platform/billing/tenants'),
        api.get('/platform/billing/plans').catch(() => ({ data: { plans: [], packs: [], trial_days: 14 } })),
        api.get('/platform/billing/payments?status=amount_mismatch').catch(() => ({ data: [] })),
        api.get('/platform/billing/unallocated').catch(() => ({ data: [] })),
      ])
      const list = Array.isArray(tRes.data?.tenants) ? tRes.data.tenants : []
      setBillingTenants(list)
      if (pRes?.data && typeof pRes.data === 'object' && !Array.isArray(pRes.data)) {
        setBillingPlansData({
          plans: Array.isArray(pRes.data.plans) ? pRes.data.plans : [],
          packs: Array.isArray(pRes.data.packs) ? pRes.data.packs : [],
          trial_days: pRes.data.trial_days || 14,
        })
      }
      setMismatchPayments(Array.isArray(mRes.data) ? mRes.data : [])
      setUnallocatedPayments(Array.isArray(uRes.data) ? uRes.data : [])
    } catch (err) {
      console.error(err)
    }
  }, [])

  const loadPriceBook = useCallback(async () => {
    try {
      const res = await api.get('/platform/pricebook')
      const payload = res?.data || {}
      setPriceBookMeta({
        active: payload.active || null,
        versions: Array.isArray(payload.versions) ? payload.versions : [],
        stale_price_book_banner: Boolean(payload.stale_price_book_banner),
        days_since_last_change: Number(payload.days_since_last_change || 0),
      })
      if (payload.active?.data) {
        setPriceDraft(JSON.parse(JSON.stringify(payload.active.data)))
      }
    } catch (err) {
      console.error(err)
    }
  }, [])

  const loadMetrics = useCallback(async () => {
    setMetricsLoading(true)
    try {
      const params = new URLSearchParams()
      if (metricsFrom) params.set('from', metricsFrom)
      if (metricsTo) params.set('to', metricsTo)
      const q = params.toString() ? `?${params.toString()}` : ''
      const res = await api.get(`/platform/billing/metrics${q}`)
      setMetricsData(res?.data || null)
    } catch (err) {
      console.error(err)
    } finally {
      setMetricsLoading(false)
    }
  }, [metricsFrom, metricsTo])

  const handleExportMetricsCSV = async () => {
    try {
      const params = new URLSearchParams()
      if (metricsFrom) params.set('from', metricsFrom)
      if (metricsTo) params.set('to', metricsTo)
      const q = params.toString() ? `?${params.toString()}` : ''
      const res = await api.get(`/platform/billing/metrics/export${q}`, { responseType: 'blob' })
      const blob = new Blob([res?.data || ''], { type: 'text/csv;charset=utf-8;' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `booka-billing-metrics-${metricsFrom || '30d'}-to-${metricsTo || 'today'}.csv`
      a.click()
      URL.revokeObjectURL(url)
    } catch (err) {
      console.error(err)
    }
  }

  const handlePublishPriceBook = async (e) => {
    e.preventDefault()
    if (!priceDraft) return
    setPriceErr('')
    setPriceMsg('')
    if (String(priceTypedConfirm).trim() !== 'CHANGE PRICES') {
      setPriceErr('Type CHANGE PRICES exactly to confirm pricing update.')
      return
    }
    if (String(priceReason).trim().length < 10) {
      setPriceErr('Reason is required (minimum 10 characters).')
      return
    }
    setPriceBusy(true)
    try {
      const payload = {
        typed_confirmation: String(priceTypedConfirm).trim(),
        reason: String(priceReason).trim(),
        apply_to_existing: priceApplyToExisting,
        confirm_large_change: priceConfirmLarge,
        data: priceDraft,
      }
      if (priceEffectiveFrom.trim()) {
        payload.effective_from = new Date(priceEffectiveFrom).toISOString()
      }
      const res = await api.post('/platform/pricebook', payload)
      setPriceMsg(`Saved price book v${res?.data?.version?.id || ''} (${res?.data?.version?.status || 'active'}).`)
      setPriceTypedConfirm('')
      setPriceReason('')
      setPriceConfirmLarge(false)
      await Promise.all([loadPriceBook(), loadBillingTenants()])
    } catch (err) {
      setPriceErr(err?.response?.data?.message || 'Failed to publish price book')
    } finally {
      setPriceBusy(false)
    }
  }

  const submitBillingAdjust = async (e) => {
    e.preventDefault()
    if (!adjustTarget) return
    setAdjustError('')
    setAdjustSuccess('')

    const reason = String(adjustForm.reason || '').trim()
    if (reason.length < 10) {
      setAdjustError('Reason is required and must be at least 10 characters.')
      return
    }

    setAdjustBusy(true)
    try {
      await api.post(`/platform/billing/tenants/${adjustTarget.tenant_id}/adjust`, {
        type: adjustForm.type,
        quantity: Number(adjustForm.quantity) || 0,
        plan: adjustForm.plan,
        status: adjustForm.status,
        reason,
      })
      setAdjustSuccess('Billing adjustment applied and audited.')
      await Promise.all([loadBillingTenants(), loadAuditLogs()])
      setTimeout(() => {
        setAdjustTarget(null)
        setAdjustSuccess('')
      }, 600)
    } catch (err) {
      setAdjustError(err?.response?.data?.message || 'Failed to apply billing adjustment')
    } finally {
      setAdjustBusy(false)
    }
  }

  useEffect(() => {
    const init = async () => {
      setLoading(true)
      setError('')
      try {
        await Promise.all([loadTenants(), loadUsers(), loadDoctors(), loadAppointments(), loadAuditLogs()])
      } catch {
        setError('Failed to load platform data. Please check authentication.')
      } finally {
        setLoading(false)
      }
    }
    init()
  }, [loadTenants, loadUsers, loadDoctors, loadAppointments, loadAuditLogs])

  useEffect(() => {
    if (tab === 'doctors') loadDoctors()
  }, [loadDoctors, tab])

  useEffect(() => {
    if (tab === 'appointments') loadAppointments()
  }, [loadAppointments, tab])

  useEffect(() => {
    if (tab === 'audit') loadAuditLogs()
  }, [loadAuditLogs, tab])

  const buildAnalyticsQS = useCallback((extra = {}) => {
    const sp = new URLSearchParams()
    if (analyticsRange === 'custom' && analyticsFrom && analyticsTo) {
      sp.set('from', analyticsFrom)
      sp.set('to', analyticsTo)
    } else {
      sp.set('range', analyticsRange === 'custom' ? '30d' : analyticsRange)
    }
    Object.entries(extra).forEach(([k, v]) => {
      if (v !== undefined && v !== null && String(v) !== '') sp.set(k, String(v))
    })
    return sp.toString()
  }, [analyticsRange, analyticsFrom, analyticsTo])

  const loadAnalyticsTab = useCallback(async (targetTab) => {
    setAnalyticsLoading(true)
    try {
      const qs = buildAnalyticsQS()
      if (targetTab === 'overview') {
        const res = await api.get(`/platform/metrics/overview?${qs}`)
        setOverviewData(res.data || null)
      } else if (targetTab === 'revenue') {
        const res = await api.get(`/platform/metrics/revenue?${qs}`)
        setRevenueData(res.data || null)
      } else if (targetTab === 'usage') {
        const res = await api.get(`/platform/metrics/usage?${qs}`)
        setUsageData(res.data || null)
      } else if (targetTab === 'signups') {
        const res = await api.get(`/platform/metrics/signups?${qs}`)
        setSignupsData(res.data || null)
      } else if (targetTab === 'health') {
        const res = await api.get(`/platform/metrics/health?${qs}`)
        setHealthData(res.data || null)
      }
    } catch (e) {
      setError(e?.response?.data?.message || `Failed to load ${targetTab} metrics`)
    } finally {
      setAnalyticsLoading(false)
    }
  }, [buildAnalyticsQS])

  const loadCRMAccounts = useCallback(async () => {
    setCrmLoading(true)
    try {
      const sp = new URLSearchParams()
      if (crmFilters.search) sp.set('search', crmFilters.search)
      if (crmFilters.stage) sp.set('stage', crmFilters.stage)
      if (crmFilters.health) sp.set('health', crmFilters.health)
      if (crmFilters.plan) sp.set('plan', crmFilters.plan)
      const [acctRes, filtRes] = await Promise.all([
        api.get(`/platform/crm/accounts?${sp.toString()}`),
        api.get('/platform/crm/filters'),
      ])
      setCrmAccountsData(acctRes.data || { items: [], total: 0 })
      setCrmSavedFilters(Array.isArray(filtRes.data) ? filtRes.data : [])
    } catch (e) {
      setError(e?.response?.data?.message || 'Failed to load CRM accounts')
    } finally {
      setCrmLoading(false)
    }
  }, [crmFilters])

  const loadCRMPipeline = useCallback(async () => {
    setCrmLoading(true)
    try {
      const res = await api.get('/platform/crm/pipeline')
      setCrmPipelineData(res.data || null)
    } catch (e) {
      setError(e?.response?.data?.message || 'Failed to load CRM pipeline')
    } finally {
      setCrmLoading(false)
    }
  }, [])

  const loadCRMTasks = useCallback(async () => {
    setCrmLoading(true)
    try {
      const res = await api.get(`/platform/crm/tasks?scope=${encodeURIComponent(crmTaskScope)}`)
      setCrmTasksData(res.data || { items: [], total: 0 })
    } catch (e) {
      setError(e?.response?.data?.message || 'Failed to load CRM tasks')
    } finally {
      setCrmLoading(false)
    }
  }, [crmTaskScope])

  const openCRMProfile = async (accountId) => {
    try {
      const res = await api.get(`/platform/crm/accounts/${accountId}`)
      setCrmProfile(res.data || null)
    } catch (e) {
      setError(e?.response?.data?.message || 'Failed to open client profile')
    }
  }

  const downloadPlatformCSV = async (endpoint, filename) => {
    try {
      const res = await api.get(endpoint, { responseType: 'blob' })
      const blob = new Blob([res.data], { type: 'text/csv;charset=utf-8;' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = filename
      a.click()
      URL.revokeObjectURL(url)
    } catch (e) {
      setError(e?.response?.data?.message || 'CSV export failed')
    }
  }

  useEffect(() => {
    if (tab === 'billing') loadBillingTenants()
    if (tab === 'pricing') {
      loadBillingTenants()
      loadPriceBook()
    }
    if (tab === 'metrics') {
      loadMetrics()
    }
    if (['overview', 'revenue', 'usage', 'signups', 'health'].includes(tab)) {
      loadAnalyticsTab(tab)
    }
    if (tab === 'clients') {
      loadCRMAccounts()
    }
    if (tab === 'pipeline') {
      loadCRMPipeline()
    }
    if (tab === 'tasks') {
      loadCRMTasks()
    }
  }, [loadBillingTenants, loadMetrics, loadPriceBook, loadAnalyticsTab, loadCRMAccounts, loadCRMPipeline, loadCRMTasks, tab])

  const filteredTenants = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return tenants
    return tenants.filter(
      (t) =>
        (t.name || '').toLowerCase().includes(q) ||
        (t.slug || '').toLowerCase().includes(q) ||
        String(t.id).includes(q)
    )
  }, [tenants, searchQuery])

  const filteredUsers = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return users
    return users.filter(
      (u) =>
        (u.email || '').toLowerCase().includes(q) ||
        (u.role || '').toLowerCase().includes(q) ||
        String(u.tenant_id || '').includes(q)
    )
  }, [users, searchQuery])

  const filteredDoctors = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return doctors
    return doctors.filter(
      (d) =>
        (d.name || '').toLowerCase().includes(q) ||
        (d.specialty || '').toLowerCase().includes(q)
    )
  }, [doctors, searchQuery])

  const navItems = [
    { id: 'overview', label: 'Overview', icon: LayoutDashboard },
    { id: 'revenue', label: 'Revenue', icon: TrendingUp },
    { id: 'usage', label: 'Usage', icon: Activity },
    { id: 'signups', label: 'Signups', icon: UserPlus },
    { id: 'health', label: 'Health', icon: Server },
    { id: 'clients', label: 'Clients', icon: Building2 },
    { id: 'pipeline', label: 'Pipeline', icon: Kanban },
    { id: 'tasks', label: 'Tasks', icon: ListTodo },
    { id: 'tenants', label: `Clinics (${tenants.length})`, icon: Building2 },
    { id: 'users', label: `Users (${users.length})`, icon: Users },
    { id: 'doctors', label: `Doctors (${doctors.length})`, icon: Stethoscope },
    { id: 'appointments', label: `Appointments (${appointmentsData.total || 0})`, icon: CalendarDays },
    { id: 'audit', label: `Audit Logs (${auditData.total || 0})`, icon: History },
    { id: 'billing', label: `Billing (${billingTenants.length})`, icon: CreditCard },
    { id: 'pricing', label: 'Pricing', icon: ShieldCheck },
    { id: 'metrics', label: 'Metrics', icon: Activity },
  ]

  const sidebarContent = (
    <div className="flex h-full flex-col bg-[#142157] text-white border-r border-[#1F3073]">
      <div className="flex h-16 items-center justify-between px-4 border-b border-white/10">
        <button
          type="button"
          onClick={() => setTab('tenants')}
          className="flex items-center gap-2.5 text-left focus:outline-none"
        >
          <div className="relative flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-[#304BFF] text-white shadow-sm ring-1 ring-white/20">
            <Activity className="h-5 w-5" />
            <span className="absolute -right-1 -top-1 flex h-3.5 w-3.5 items-center justify-center rounded-full bg-[#D6FF3D] text-[#171923] ring-2 ring-[#142157]">
              <Sparkles className="h-2 w-2" />
            </span>
          </div>
          {!sidebarCollapsed && (
            <div className="min-w-0">
              <div className="flex items-center gap-1.5">
                <span className="text-base font-bold tracking-tight text-white">Booka</span>
                <span className="rounded bg-[#D6FF3D] px-1.5 py-0.5 text-[10px] font-bold uppercase text-[#171923]">
                  OS
                </span>
              </div>
              <p className="truncate text-[11px] font-medium text-blue-200/80">Platform Control</p>
            </div>
          )}
        </button>

        <button
          type="button"
          onClick={() => setSidebarCollapsed((c) => !c)}
          className="hidden lg:inline-flex h-8 w-8 items-center justify-center rounded-lg text-blue-200 hover:bg-white/10 hover:text-white transition-colors"
          aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        >
          {sidebarCollapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
        </button>

        <button
          type="button"
          onClick={() => setMobileMenuOpen(false)}
          className="inline-flex lg:hidden h-8 w-8 items-center justify-center rounded-lg text-blue-200 hover:bg-white/10"
          aria-label="Close menu"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {!sidebarCollapsed && (
        <div className="px-3 pt-3.5 pb-2">
          <div className="rounded-xl border border-white/15 bg-white/10 p-2.5">
            <div className="flex items-center justify-between gap-2">
              <div>
                <div className="text-[10px] font-semibold uppercase tracking-wider text-blue-200/80">
                  Governance Mode
                </div>
                <div className="text-xs font-bold text-white">Global Multi-Clinic</div>
              </div>
              <span className="rounded-full bg-[#D6FF3D] px-2 py-0.5 text-[10px] font-bold text-[#171923]">
                Read-Only
              </span>
            </div>
          </div>
        </div>
      )}

      <nav className="flex-1 overflow-y-auto px-3 py-2 space-y-1" aria-label="Platform Navigation">
        {!sidebarCollapsed && (
          <div className="px-2.5 pb-1.5 text-[10px] font-semibold uppercase tracking-wider text-blue-200/70">
            Platform Directory
          </div>
        )}
        {navItems.map((item) => {
          const Icon = item.icon
          const active = tab === item.id
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => {
                setTab(item.id)
                setMobileMenuOpen(false)
              }}
              className={`w-full flex items-center gap-3 rounded-xl px-3 py-2.5 text-xs font-semibold transition-all ${
                active
                  ? 'bg-[#304BFF] text-white shadow-sm ring-1 ring-white/20'
                  : 'text-blue-100 hover:bg-white/10 hover:text-white'
              } ${sidebarCollapsed ? 'justify-center px-2' : ''}`}
            >
              <Icon className={`h-4 w-4 shrink-0 ${active ? 'text-[#D6FF3D]' : 'text-blue-200'}`} />
              {!sidebarCollapsed && <span className="flex-1 truncate text-left">{item.label}</span>}
            </button>
          )
        })}
      </nav>

      <div className="border-t border-white/10 p-3">
        <div
          className={`flex items-center gap-2.5 rounded-xl bg-white/10 p-2.5 ${
            sidebarCollapsed ? 'justify-center' : ''
          }`}
        >
          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#D6FF3D] text-xs font-bold text-[#171923]">
            PA
          </div>
          {!sidebarCollapsed && (
            <>
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-white">Platform Admin</div>
                <div className="truncate text-[11px] font-medium text-blue-200/80">Superuser Scope</div>
              </div>
              <button
                type="button"
                onClick={handleLogout}
                className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-blue-200 hover:bg-white/15 hover:text-white transition-colors"
                title="Sign out"
                aria-label="Sign out"
              >
                <LogOut className="h-4 w-4" />
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  )

  return (
    <div className="min-h-screen flex bg-[#F5F5F0] text-[#171923]">
      {/* Desktop Sidebar */}
      <aside className={`hidden lg:block shrink-0 transition-all duration-200 ${sidebarCollapsed ? 'w-[76px]' : 'w-64'}`}>
        <div className="sticky top-0 h-screen">{sidebarContent}</div>
      </aside>

      {/* Mobile Sidebar Drawer */}
      {mobileMenuOpen && (
        <div className="fixed inset-0 z-50 flex lg:hidden" role="dialog" aria-modal="true">
          <div className="fixed inset-0 bg-[#171923]/55 backdrop-blur-xs" onClick={() => setMobileMenuOpen(false)} />
          <div className="relative z-10 h-full w-72 max-w-[85vw]">{sidebarContent}</div>
        </div>
      )}

      {/* Main Content */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Top Bar */}
        <header className="sticky top-0 z-30 border-b border-[#E6E7EB] bg-white/95 backdrop-blur">
          <div className="flex h-16 items-center justify-between gap-3 px-4 sm:px-6">
            <div className="flex items-center gap-3 min-w-0">
              <button
                type="button"
                onClick={() => setMobileMenuOpen(true)}
                className="inline-flex lg:hidden h-9 w-9 items-center justify-center rounded-xl border border-[#E6E7EB] bg-white text-[#171923]"
                aria-label="Open menu"
              >
                <Menu className="h-4 w-4" />
              </button>
              <div className="min-w-0">
                <div className="hidden sm:flex items-center gap-1.5 text-[11px] font-medium text-[#707582]">
                  <span>Booka Platform</span>
                  <span>/</span>
                  <span className="font-semibold text-[#304BFF] capitalize">{tab}</span>
                </div>
                <div className="text-sm sm:text-base font-bold text-[#171923] truncate">
                  Multi-Clinic Governance Console
                </div>
              </div>
            </div>

            <div className="hidden md:flex flex-1 max-w-md mx-4">
              <div className="relative w-full">
                <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[#707582]" />
                <input
                  type="search"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder="Search clinics, users, doctors..."
                  className="w-full rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] pl-9 pr-3 py-2 text-xs text-[#171923] placeholder:text-[#707582] focus:border-[#304BFF] focus:bg-white focus:outline-none"
                />
              </div>
            </div>

            <div className="relative">
              <button
                type="button"
                onClick={() => setShowProfileMenu((prev) => !prev)}
                className="inline-flex items-center gap-2 rounded-xl border border-[#E6E7EB] bg-white px-3 py-1.5 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                <ShieldCheck className="h-4 w-4 text-[#304BFF]" />
                <span>Account</span>
              </button>

              {showProfileMenu && (
                <div className="absolute right-0 mt-2 w-48 rounded-2xl border border-[#E6E7EB] bg-white py-1.5 shadow-elevated z-50">
                  <button
                    type="button"
                    onClick={() => {
                      setShowPasswordModal(true)
                      setShowProfileMenu(false)
                      setPwdError('')
                      setPwdSuccess('')
                    }}
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs font-medium text-[#171923] hover:bg-[#F5F5F0]"
                  >
                    <KeyRound className="h-3.5 w-3.5 text-[#707582]" />
                    Change Password
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setShowProfileMenu(false)
                      handleLogout()
                    }}
                    className="flex w-full items-center gap-2 border-t border-[#E6E7EB] px-3.5 py-2 text-left text-xs font-semibold text-rose-600 hover:bg-rose-50"
                  >
                    <LogOut className="h-3.5 w-3.5" />
                    Log Out
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>

        <main className="flex-1 p-4 sm:p-6 lg:p-8 max-w-[1440px] w-full mx-auto space-y-6">
          {/* Hero Header Card */}
          <div className="rounded-2xl bg-white p-5 sm:p-6 shadow-card border border-[#E6E7EB] flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-[#171923]">
                Platform Overview (Read-Only)
              </h1>
              <p className="mt-1 text-xs sm:text-sm text-[#707582]">
                System-wide visibility across all clinics, doctors, appointments, billing plans, and audit records.
              </p>
            </div>
            <span className="inline-flex items-center gap-1.5 self-start sm:self-center text-xs bg-[#D6FF3D] text-[#171923] font-bold px-3 py-1.5 rounded-full uppercase tracking-wider">
              <ShieldCheck className="h-3.5 w-3.5" />
              Platform Admin
            </span>
          </div>

          {/* Summary KPI Strip */}
          <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
            <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex items-center gap-3.5">
              <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-[#EEF1FF] text-[#304BFF]">
                <Building2 className="h-5 w-5" />
              </div>
              <div>
                <div className="text-2xl font-bold text-[#171923] tabular-nums">{tenants.length}</div>
                <div className="text-xs font-medium text-[#707582]">Registered Clinics</div>
              </div>
            </div>
            <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex items-center gap-3.5">
              <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-cyan-50 text-cyan-700">
                <Users className="h-5 w-5" />
              </div>
              <div>
                <div className="text-2xl font-bold text-[#171923] tabular-nums">{users.length}</div>
                <div className="text-xs font-medium text-[#707582]">Platform &amp; Clinic Users</div>
              </div>
            </div>
            <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex items-center gap-3.5">
              <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-emerald-50 text-emerald-700">
                <Stethoscope className="h-5 w-5" />
              </div>
              <div>
                <div className="text-2xl font-bold text-[#171923] tabular-nums">{doctors.length}</div>
                <div className="text-xs font-medium text-[#707582]">Active Clinicians</div>
              </div>
            </div>
            <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex items-center gap-3.5">
              <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-[#D6FF3D] text-[#171923]">
                <CalendarDays className="h-5 w-5" />
              </div>
              <div>
                <div className="text-2xl font-bold text-[#171923] tabular-nums">
                  {appointmentsData.total || 0}
                </div>
                <div className="text-xs font-medium text-[#707582]">Total Bookings Logged</div>
              </div>
            </div>
          </div>

          {error && (
            <div className="rounded-2xl bg-rose-50 border border-rose-200 p-4 text-sm text-rose-700">
              {error}
            </div>
          )}

          {loading ? (
            <p className="text-center py-12 text-sm text-[#707582]">Loading platform data...</p>
          ) : (
            <div>
              {/* Tab 1: Clinics */}
              {tab === 'tenants' && (
                <div className="space-y-6">
                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div>
                        <h2 className="text-sm font-bold text-[#171923]">
                          WhatsApp Webhook Security (Rollout Monitor)
                        </h2>
                        <p className="text-xs text-[#707582]">
                          Clinics still receiving unsigned Chatwoot webhooks (wait 48 hours empty before setting{' '}
                          <code>CHATWOOT_WEBHOOK_ENFORCEMENT=enforce</code>).
                        </p>
                      </div>
                      <span
                        className={`px-2.5 py-1 rounded-full text-xs font-bold ${
                          unsignedWebhooks.length > 0
                            ? 'bg-amber-100 text-amber-900'
                            : 'bg-emerald-100 text-emerald-800'
                        }`}
                      >
                        {unsignedWebhooks.length} Unsecured
                      </span>
                    </div>

                    {unsignedWebhooks.length === 0 ? (
                      <p className="text-xs text-emerald-700 font-medium bg-emerald-50 border border-emerald-200 rounded-xl px-3 py-2">
                        All WhatsApp clinics are currently receiving signed webhooks.
                      </p>
                    ) : (
                      <div className="overflow-x-auto rounded-xl border border-[#E6E7EB]">
                        <table className="min-w-full text-xs">
                          <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                            <tr>
                              <th className="px-3 py-2 text-left font-semibold uppercase">Clinic</th>
                              <th className="px-3 py-2 text-left font-semibold uppercase">Status</th>
                              <th className="px-3 py-2 text-left font-semibold uppercase">Mode</th>
                              <th className="px-3 py-2 text-left font-semibold uppercase">Last 24h Unsigned</th>
                              <th className="px-3 py-2 text-left font-semibold uppercase">Last Unsigned At</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-[#E6E7EB]">
                            {unsignedWebhooks.map((row) => (
                              <tr key={row.tenant_id}>
                                <td className="px-3 py-2 font-semibold text-[#171923]">
                                  {row.name}{' '}
                                  <span className="font-mono text-[#304BFF]">/{row.slug}</span>
                                </td>
                                <td className="px-3 py-2">
                                  <span className="px-2 py-0.5 rounded-full bg-amber-100 text-amber-900 font-semibold">
                                    WhatsApp webhook not secured
                                  </span>
                                </td>
                                <td className="px-3 py-2 font-mono">{row.enforcement_mode}</td>
                                <td className="px-3 py-2 font-bold tabular-nums">{row.unsigned_count_24h || 0}</td>
                                <td className="px-3 py-2 text-[#707582]">
                                  {row.last_unsigned_at ? new Date(row.last_unsigned_at).toLocaleString() : 'Never'}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    )}
                  </div>

                  <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                  {filteredTenants.length === 0 ? (
                    <div className="col-span-full rounded-2xl border border-[#E6E7EB] bg-white p-8 text-center text-xs text-[#707582]">
                      No clinics found matching your filter.
                    </div>
                  ) : (
                    filteredTenants.map((t) => (
                      <div key={t.id} className="rounded-2xl bg-white p-5 border border-[#E6E7EB] shadow-card space-y-3.5">
                        <div className="flex items-start justify-between gap-2">
                          <div>
                            <h3 className="font-bold text-[#171923] text-base">{t.name}</h3>
                            <p className="text-xs text-[#304BFF] font-mono mt-0.5">/{t.slug}</p>
                          </div>
                          <span className="text-[11px] bg-[#EEF1FF] text-[#304BFF] px-2.5 py-0.5 rounded-full font-bold font-mono">
                            ID: {t.id}
                          </span>
                        </div>
                        <div className="grid grid-cols-2 gap-2.5 pt-2 border-t border-[#E6E7EB] text-sm">
                          <div className="bg-[#F5F5F0] p-2.5 rounded-xl">
                            <span className="block text-[11px] text-[#707582]">Users</span>
                            <strong className="text-base font-bold text-[#171923] tabular-nums">
                              {t.user_count || 0}
                            </strong>
                          </div>
                          <div className="bg-[#F5F5F0] p-2.5 rounded-xl">
                            <span className="block text-[11px] text-[#707582]">Appointments</span>
                            <strong className="text-base font-bold text-[#171923] tabular-nums">
                              {t.appointment_count || 0}
                            </strong>
                          </div>
                        </div>
                        <div className="pt-2 border-t border-[#E6E7EB] space-y-1.5 text-xs">
                          <div className="flex justify-between items-center text-[#707582]">
                            <span className="font-medium">Emergency Line:</span>
                            <span className="font-mono font-semibold text-[#171923]">
                              {t.emergency_number || '999 (default)'}
                            </span>
                          </div>
                          {t.emergency_message && (
                            <div className="text-[#707582] bg-[#F5F5F0] p-2.5 rounded-xl text-[11px] italic border border-[#E6E7EB]">
                              &ldquo;{t.emergency_message}&rdquo;
                            </div>
                          )}
                        </div>
                        <p className="text-[11px] text-[#707582]">
                          Created: {new Date(t.created_at).toLocaleDateString()}
                        </p>
                      </div>
                    ))
                  )}
                  </div>
                </div>
              )}

              {/* Tab 2: Users */}
              {tab === 'users' && (
                <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
                  <table className="min-w-full text-sm">
                    <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                      <tr>
                        <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Email</th>
                        <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Role</th>
                        <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Status</th>
                        <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Clinic ID</th>
                        <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Joined</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[#E6E7EB]">
                      {filteredUsers.map((u) => (
                        <tr key={u.id} className="hover:bg-[#F5F5F0]/60">
                          <td className="px-4 py-3 font-semibold text-[#171923]">{u.email}</td>
                          <td className="px-4 py-3">
                            <span className="px-2.5 py-0.5 rounded-full text-xs font-semibold bg-[#EEF1FF] text-[#304BFF]">
                              {u.role}
                            </span>
                          </td>
                          <td className="px-4 py-3">
                            <span
                              className={`px-2.5 py-0.5 rounded-full text-xs font-semibold ${
                                u.status === 'active'
                                  ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                                  : 'bg-rose-50 text-rose-700 border border-rose-200'
                              }`}
                            >
                              {u.status}
                            </span>
                          </td>
                          <td className="px-4 py-3 text-[#707582] font-mono text-xs">{u.tenant_id}</td>
                          <td className="px-4 py-3 text-[#707582] text-xs">
                            {new Date(u.created_at).toLocaleDateString()}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}

              {/* Tab 3: Doctors */}
              {tab === 'doctors' && (
                <div className="space-y-4">
                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex flex-wrap items-center gap-3">
                    <label className="text-xs font-semibold text-[#707582]">Filter by Clinic:</label>
                    <select
                      value={docTenantFilter}
                      onChange={(e) => setDocTenantFilter(e.target.value)}
                      className="border border-[#E6E7EB] rounded-xl p-2 text-xs bg-white text-[#171923] focus:border-[#304BFF] focus:outline-none"
                    >
                      <option value="">All Clinics</option>
                      {tenants.map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.name} (ID: {t.id})
                        </option>
                      ))}
                    </select>
                    <span className="text-xs text-[#707582] ml-auto font-mono">
                      Showing {filteredDoctors.length} doctor{filteredDoctors.length === 1 ? '' : 's'}
                    </span>
                  </div>

                  <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
                    <table className="min-w-full text-sm">
                      <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                        <tr>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Doctor ID</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Clinic ID</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Name</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Specialty</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Working Days</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Hours</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Slot</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Status</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[#E6E7EB]">
                        {filteredDoctors.length === 0 ? (
                          <tr>
                            <td colSpan={8} className="p-6 text-center text-xs text-[#707582]">
                              No doctors found matching filters.
                            </td>
                          </tr>
                        ) : (
                          filteredDoctors.map((d) => (
                            <tr key={d.id} className="hover:bg-[#F5F5F0]/60">
                              <td className="px-4 py-3 font-mono text-xs text-[#707582]">#{d.id}</td>
                              <td className="px-4 py-3 font-mono text-xs text-[#707582]">{d.tenant_id}</td>
                              <td className="px-4 py-3 font-semibold text-[#171923]">{d.name}</td>
                              <td className="px-4 py-3 text-[#707582]">{d.specialty || '-'}</td>
                              <td className="px-4 py-3 text-[#707582] text-xs">
                                {Array.isArray(d.work_days) ? d.work_days.join(', ') : d.work_days || 'Mon - Fri'}
                              </td>
                              <td className="px-4 py-3 text-[#707582] text-xs">
                                {d.work_start && d.work_end ? `${d.work_start} - ${d.work_end}` : '09:00 - 17:00'}
                              </td>
                              <td className="px-4 py-3 text-[#707582] text-xs">{d.slot_minutes || 30}m</td>
                              <td className="px-4 py-3">
                                <span
                                  className={`px-2.5 py-0.5 rounded-full text-xs font-semibold ${
                                    d.active !== false
                                      ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                                      : 'bg-slate-100 text-[#707582] border border-[#E6E7EB]'
                                  }`}
                                >
                                  {d.active !== false ? 'Active' : 'Inactive'}
                                </span>
                              </td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {/* Tab 4: Appointments */}
              {tab === 'appointments' && (
                <div className="space-y-4">
                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card">
                    <div className="grid grid-cols-2 md:grid-cols-5 gap-3">
                      <input
                        type="number"
                        placeholder="Clinic ID"
                        value={apTenantFilter}
                        onChange={(e) => {
                          setApPage(1)
                          setApTenantFilter(e.target.value)
                        }}
                        className="border border-[#E6E7EB] rounded-xl p-2 text-xs focus:border-[#304BFF] focus:outline-none"
                      />
                      <input
                        type="number"
                        placeholder="Doctor ID"
                        value={apDoctorFilter}
                        onChange={(e) => {
                          setApPage(1)
                          setApDoctorFilter(e.target.value)
                        }}
                        className="border border-[#E6E7EB] rounded-xl p-2 text-xs focus:border-[#304BFF] focus:outline-none"
                      />
                      <input
                        type="date"
                        value={apStartFilter}
                        onChange={(e) => {
                          setApPage(1)
                          setApStartFilter(e.target.value)
                        }}
                        className="border border-[#E6E7EB] rounded-xl p-2 text-xs focus:border-[#304BFF] focus:outline-none"
                      />
                      <input
                        type="date"
                        value={apEndFilter}
                        onChange={(e) => {
                          setApPage(1)
                          setApEndFilter(e.target.value)
                        }}
                        className="border border-[#E6E7EB] rounded-xl p-2 text-xs focus:border-[#304BFF] focus:outline-none"
                      />
                      <select
                        value={apStatusFilter}
                        onChange={(e) => {
                          setApPage(1)
                          setApStatusFilter(e.target.value)
                        }}
                        className="border border-[#E6E7EB] rounded-xl p-2 text-xs bg-white focus:border-[#304BFF] focus:outline-none"
                      >
                        <option value="">All Statuses</option>
                        {APPOINTMENT_STATUSES.map((s) => (
                          <option key={s.key} value={s.key}>
                            {s.label}
                          </option>
                        ))}
                      </select>
                    </div>
                  </div>

                  <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
                    <table className="min-w-full text-sm">
                      <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                        <tr>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">ID</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Clinic ID</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Patient</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Doctor</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Date</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Time</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Reason</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Source</th>
                          <th className="px-4 py-3 text-left text-xs font-semibold uppercase">Status</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[#E6E7EB]">
                        {appointmentsData.appointments.length === 0 ? (
                          <tr>
                            <td colSpan={9} className="p-6 text-center text-xs text-[#707582]">
                              No appointments found matching filters.
                            </td>
                          </tr>
                        ) : (
                          appointmentsData.appointments.map((a) => (
                            <tr key={a.id} className="hover:bg-[#F5F5F0]/60">
                              <td className="px-4 py-3 font-mono text-xs text-[#707582]">#{a.id}</td>
                              <td className="px-4 py-3 font-mono text-xs text-[#707582]">{a.tenant_id}</td>
                              <td className="px-4 py-3 font-semibold text-[#171923]">{a.patient_name}</td>
                              <td className="px-4 py-3 text-[#171923]">{a.doctor}</td>
                              <td className="px-4 py-3 text-[#707582] whitespace-nowrap tabular-nums">{a.date}</td>
                              <td className="px-4 py-3 font-semibold text-[#304BFF] whitespace-nowrap tabular-nums">
                                {a.time}
                              </td>
                              <td className="px-4 py-3 text-[#707582] max-w-xs truncate">{a.reason}</td>
                              <td className="px-4 py-3 text-[#707582] font-mono text-xs">{a.source || '-'}</td>
                              <td className="px-4 py-3">
                                <AppointmentStatusBadge status={a.status} size="xs" />
                              </td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>

                  {appointmentsData.total > appointmentsData.limit && (
                    <div className="flex items-center justify-between text-xs text-[#707582]">
                      <span>
                        Page {apPage} of {Math.ceil(appointmentsData.total / appointmentsData.limit)}
                      </span>
                      <div className="flex gap-2">
                        <button
                          type="button"
                          disabled={apPage <= 1}
                          onClick={() => setApPage((p) => Math.max(1, p - 1))}
                          className="inline-flex items-center gap-1 rounded-xl border border-[#E6E7EB] bg-white px-3 py-1.5 font-semibold text-[#171923] disabled:opacity-50"
                        >
                          <ChevronLeft className="h-3.5 w-3.5" /> Previous
                        </button>
                        <button
                          type="button"
                          disabled={apPage * appointmentsData.limit >= appointmentsData.total}
                          onClick={() => setApPage((p) => p + 1)}
                          className="inline-flex items-center gap-1 rounded-xl border border-[#E6E7EB] bg-white px-3 py-1.5 font-semibold text-[#171923] disabled:opacity-50"
                        >
                          Next <ChevronRight className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              )}

              {/* Tab 5: Audit Logs */}
              {tab === 'audit' && (
                <div className="space-y-4">
                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex flex-wrap gap-3">
                    <input
                      type="text"
                      placeholder="Filter Action (e.g. login_success, read)"
                      value={auditActionFilter}
                      onChange={(e) => {
                        setAuditPage(1)
                        setAuditActionFilter(e.target.value)
                      }}
                      className="border border-[#E6E7EB] rounded-xl p-2 text-xs flex-1 min-w-[200px] focus:border-[#304BFF] focus:outline-none"
                    />
                    <input
                      type="text"
                      placeholder="Filter Entity (e.g. user, appointments)"
                      value={auditEntityFilter}
                      onChange={(e) => {
                        setAuditPage(1)
                        setAuditEntityFilter(e.target.value)
                      }}
                      className="border border-[#E6E7EB] rounded-xl p-2 text-xs flex-1 min-w-[200px] focus:border-[#304BFF] focus:outline-none"
                    />
                  </div>

                  <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
                    <table className="min-w-full text-xs">
                      <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                        <tr>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Timestamp</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Actor Role</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Actor ID</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Clinic ID</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Action</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Entity</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Entity ID</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">IP Address</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[#E6E7EB]">
                        {auditData.logs.length === 0 ? (
                          <tr>
                            <td colSpan={8} className="p-6 text-center text-[#707582]">
                              No audit records found.
                            </td>
                          </tr>
                        ) : (
                          auditData.logs.map((l) => (
                            <tr key={l.id} className="hover:bg-[#F5F5F0]/60">
                              <td className="px-4 py-3 font-mono whitespace-nowrap text-[#707582]">
                                {new Date(l.at).toLocaleString()}
                              </td>
                              <td className="px-4 py-3">
                                <span className="font-semibold text-[#171923]">{l.actor_role}</span>
                              </td>
                              <td className="px-4 py-3 font-mono text-[#707582]">{l.actor_user_id || '-'}</td>
                              <td className="px-4 py-3 font-mono text-[#707582]">{l.tenant_id || 'Platform'}</td>
                              <td className="px-4 py-3">
                                <span className="bg-[#EEF1FF] px-2 py-0.5 rounded font-mono font-semibold text-[#304BFF]">
                                  {l.action}
                                </span>
                              </td>
                              <td className="px-4 py-3 font-medium text-[#171923]">{l.entity}</td>
                              <td className="px-4 py-3 font-mono text-[#707582]">{l.entity_id || '-'}</td>
                              <td className="px-4 py-3 font-mono text-[#707582]">{l.ip || '-'}</td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {/* Tab 6: Billing, Subscriptions & Plans */}
              {tab === 'billing' && (
                <div className="space-y-5">
                  {billingPlansData.plans.length > 0 && (
                    <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3.5">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <h3 className="text-sm font-bold text-[#171923]">
                            Subscription Plans &amp; 14-Day Trial Overview
                          </h3>
                          <p className="text-xs text-[#707582]">
                            Active plan distribution across all clinics ({billingPlansData.trial_days || 14}-day default trial for new signups).
                          </p>
                        </div>
                        <span className="rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[11px] font-bold text-[#171923]">
                          {billingPlansData.trial_days || 14}-Day Trial Policy
                        </span>
                      </div>
                      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                        {billingPlansData.plans.map((pl) => (
                          <div
                            key={pl.id}
                            className="border border-[#E6E7EB] rounded-xl p-3.5 bg-[#F5F5F0] space-y-1.5"
                          >
                            <div className="flex items-center justify-between gap-1">
                              <span className="text-xs font-bold text-[#171923]">{pl.name}</span>
                              <span className="px-2 py-0.5 rounded-full bg-white border border-[#E6E7EB] text-[10px] font-bold text-[#304BFF]">
                                {pl.subscriber_count ?? 0} clinics
                              </span>
                            </div>
                            <div className="text-[11px] text-[#707582]">
                              {pl.manual_only ? 'Custom monthly credits' : `${pl.monthly_credits} credits`}
                            </div>
                            <div className="text-xs font-mono font-bold text-[#171923]">
                              {pl.manual_only
                                ? 'Custom KES'
                                : pl.price_kes > 0
                                  ? `KES ${pl.price_kes}/mo`
                                  : `${pl.trial_days || 7}-day trial`}
                            </div>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}

                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex flex-wrap items-center gap-3">
                    <label htmlFor="platform-bill-plan-filter" className="text-xs font-semibold text-[#707582]">
                      Filter Plan:
                    </label>
                    <select
                      id="platform-bill-plan-filter"
                      value={billPlanFilter}
                      onChange={(e) => setBillPlanFilter(e.target.value)}
                      className="border border-[#E6E7EB] rounded-xl p-2 text-xs bg-white text-[#171923] focus:border-[#304BFF] focus:outline-none"
                    >
                      <option value="">All Plans</option>
                      <option value="free">Free / Trial</option>
                      <option value="starter">Starter</option>
                      <option value="growth">Growth</option>
                      <option value="clinic">Clinic</option>
                      <option value="group">Group</option>
                    </select>

                    <label htmlFor="platform-bill-status-filter" className="text-xs font-semibold text-[#707582]">
                      Filter Status:
                    </label>
                    <select
                      id="platform-bill-status-filter"
                      value={billStatusFilter}
                      onChange={(e) => setBillStatusFilter(e.target.value)}
                      className="border border-[#E6E7EB] rounded-xl p-2 text-xs bg-white text-[#171923] focus:border-[#304BFF] focus:outline-none"
                    >
                      <option value="">All Statuses</option>
                      <option value="trialing">Trialing</option>
                      <option value="active">Active</option>
                      <option value="past_due">Past Due</option>
                      <option value="suspended">Suspended</option>
                      <option value="cancelled">Cancelled</option>
                    </select>
                  </div>

                  <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
                    <table className="min-w-full text-xs">
                      <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                        <tr>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Clinic</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Plan</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Status</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Trial / Period Ends</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Balance</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Grace Debt</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">WhatsApp</th>
                          <th className="px-4 py-3 text-left font-semibold uppercase">Actions</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[#E6E7EB]">
                        {(() => {
                          const visibleTenants = billingTenants.filter((bt) => {
                            if (billPlanFilter && (bt.plan || 'free') !== billPlanFilter) return false
                            if (billStatusFilter && bt.status !== billStatusFilter) return false
                            return true
                          })
                          if (visibleTenants.length === 0) {
                            return (
                              <tr>
                                <td colSpan={8} className="p-6 text-center text-[#707582]">
                                  No clinic billing records found.
                                </td>
                              </tr>
                            )
                          }
                          return visibleTenants.map((bt) => (
                            <tr key={bt.tenant_id} className="hover:bg-[#F5F5F0]/60">
                              <td className="px-4 py-3">
                                <div className="font-bold text-[#171923]">{bt.name}</div>
                                <div className="text-[11px] font-mono text-[#707582]">{bt.slug}</div>
                                {bt.trial_flag_reason && (
                                  <span className="mt-1 inline-block rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-bold text-amber-900 border border-amber-300">
                                    Review: {bt.trial_flag_reason}
                                  </span>
                                )}
                              </td>
                              <td className="px-4 py-3 capitalize font-semibold text-[#171923]">
                                {bt.plan || 'free'}
                                {bt.billing_interval === 'annual' && (
                                  <span className="ml-1 text-[10px] font-normal text-indigo-700">(Annual)</span>
                                )}
                              </td>
                              <td className="px-4 py-3">
                                <span
                                  className={`px-2.5 py-0.5 rounded-full font-bold uppercase text-[10px] ${
                                    bt.status === 'active'
                                      ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                                      : bt.status === 'trialing'
                                        ? 'bg-[#EEF1FF] text-[#304BFF] border border-[#BECBFF]'
                                        : bt.status === 'past_due'
                                          ? 'bg-amber-50 text-amber-800 border border-amber-200'
                                          : 'bg-rose-50 text-rose-700 border border-rose-200'
                                  }`}
                                >
                                  {bt.status}
                                </span>
                              </td>
                              <td className="px-4 py-3 font-mono text-[#707582] whitespace-nowrap">
                                {bt.status === 'trialing' && bt.trial_ends_at
                                  ? new Date(bt.trial_ends_at).toLocaleDateString()
                                  : bt.period_end
                                    ? new Date(bt.period_end).toLocaleDateString()
                                    : '-'}
                              </td>
                              <td className="px-4 py-3 font-mono font-bold text-[#171923] tabular-nums">
                                {bt.balance}
                              </td>
                              <td className="px-4 py-3 font-mono text-[#707582] tabular-nums">{bt.grace_debt}</td>
                              <td className="px-4 py-3">
                                <span
                                  className={`px-2 py-0.5 rounded-full text-[10px] font-semibold ${
                                    bt.whatsapp_connected
                                      ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                                      : 'bg-[#F5F5F0] text-[#707582] border border-[#E6E7EB]'
                                  }`}
                                >
                                  {bt.whatsapp_connected ? 'Connected' : 'Not set'}
                                </span>
                              </td>
                              <td className="px-4 py-3">
                                <button
                                  type="button"
                                  onClick={() => {
                                    setAdjustError('')
                                    setAdjustSuccess('')
                                    setAdjustForm({
                                      type: 'grant_credits',
                                      quantity: 20,
                                      plan: bt.plan || 'starter',
                                      status: bt.status || 'active',
                                      reason: '',
                                    })
                                    setAdjustTarget(bt)
                                  }}
                                  className="px-3 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold shadow-xs transition-colors"
                                >
                                  Adjust
                                </button>
                              </td>
                            </tr>
                          ))
                        })()}
                      </tbody>
                    </table>
                  </div>

                  {mismatchPayments.length > 0 && (
                    <div className="rounded-2xl border border-rose-200 bg-white p-5 shadow-card space-y-3">
                      <div className="flex items-center gap-2 text-sm font-bold text-rose-900">
                        <AlertTriangle className="h-4 w-4 text-rose-600" />
                        Amount Mismatch Payments ({mismatchPayments.length})
                      </div>
                      <div className="overflow-x-auto">
                        <table className="min-w-full text-xs">
                          <thead className="bg-rose-50 text-rose-900">
                            <tr>
                              <th className="p-2.5 text-left">Payment ID</th>
                              <th className="p-2.5 text-left">Tenant ID</th>
                              <th className="p-2.5 text-left">Item</th>
                              <th className="p-2.5 text-left">Expected (KES)</th>
                              <th className="p-2.5 text-left">Details</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-rose-100">
                            {mismatchPayments.map((mp) => (
                              <tr key={mp.id}>
                                <td className="p-2.5 font-mono">{mp.id}</td>
                                <td className="p-2.5 font-mono">{mp.tenant_id}</td>
                                <td className="p-2.5">{mp.item}</td>
                                <td className="p-2.5 font-mono">{mp.amount_kes}</td>
                                <td className="p-2.5 text-rose-700">{mp.result_desc}</td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  )}

                  {unallocatedPayments.length > 0 && (
                    <div className="rounded-2xl border border-amber-200 bg-white p-5 shadow-card space-y-3">
                      <h3 className="text-sm font-bold text-amber-900">
                        Unallocated C2B Payments ({unallocatedPayments.length})
                      </h3>
                      <div className="overflow-x-auto">
                        <table className="min-w-full text-xs">
                          <thead className="bg-amber-50 text-amber-900">
                            <tr>
                              <th className="p-2.5 text-left">TransID</th>
                              <th className="p-2.5 text-left">BillRef</th>
                              <th className="p-2.5 text-left">Amount (KES)</th>
                              <th className="p-2.5 text-left">Masked Phone</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-amber-100">
                            {unallocatedPayments.map((up) => (
                              <tr key={up.id}>
                                <td className="p-2.5 font-mono">{up.trans_id}</td>
                                <td className="p-2.5 font-mono">{up.bill_ref_number || '-'}</td>
                                <td className="p-2.5 font-mono">{up.amount_kes}</td>
                                <td className="p-2.5 font-mono">{up.masked_phone || '-'}</td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  )}
                </div>
              )}

              {/* Tab 7: Pricing (Platform Price Book Management) */}
              {tab === 'pricing' && (
                <div className="space-y-5">
                  {priceBookMeta.stale_price_book_banner && (
                    <div role="alert" className="rounded-2xl border border-amber-300 bg-amber-50 px-4 py-3 text-xs text-amber-950 font-medium">
                      Notice: The active price book has not been updated in over 12 months ({priceBookMeta.days_since_last_change} days). Review plan &amp; pack pricing below.
                    </div>
                  )}

                  {priceDraft && (
                    <form onSubmit={handlePublishPriceBook} className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-5">
                      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[#E6E7EB] pb-3">
                        <div>
                          <h3 className="text-sm font-bold text-[#171923]">
                            Editable Price Book (Active: v{priceBookMeta.active?.id || 1})
                          </h3>
                          <p className="text-xs text-[#707582]">
                            All amounts are integer KES. Existing subscribers keep their current price snapshot unless Apply to Existing (30-day advance notice) is selected.
                          </p>
                        </div>
                      </div>

                      {priceErr && (
                        <div className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-xs text-rose-700">{priceErr}</div>
                      )}
                      {priceMsg && (
                        <div className="rounded-xl border border-emerald-200 bg-emerald-50 p-3 text-xs text-emerald-700">{priceMsg}</div>
                      )}

                      {/* Plans Table */}
                      <div className="overflow-x-auto">
                        <table className="min-w-full text-xs">
                          <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                            <tr>
                              <th className="px-3 py-2 text-left uppercase">Plan</th>
                              <th className="px-3 py-2 text-left uppercase">Monthly (KES)</th>
                              <th className="px-3 py-2 text-left uppercase">Annual (KES)</th>
                              <th className="px-3 py-2 text-left uppercase">Credits / mo</th>
                              <th className="px-3 py-2 text-left uppercase">Included Docs</th>
                              <th className="px-3 py-2 text-left uppercase">Extra Doc (KES)</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-[#E6E7EB]">
                            {(priceDraft.plans || []).map((pl, idx) => (
                              <tr key={pl.key}>
                                <td className="px-3 py-2 font-bold capitalize">{pl.name || pl.key}</td>
                                <td className="px-3 py-2">
                                  <input
                                    type="number"
                                    min={1}
                                    aria-label={`${pl.key} monthly_kes`}
                                    className="w-24 border rounded-lg px-2 py-1 text-xs"
                                    value={pl.monthly_kes}
                                    onChange={(e) => {
                                      const val = Number(e.target.value) || 0
                                      setPriceDraft((prev) => ({
                                        ...prev,
                                        plans: prev.plans.map((p, i) => (i === idx ? { ...p, monthly_kes: val } : p)),
                                      }))
                                    }}
                                  />
                                </td>
                                <td className="px-3 py-2">
                                  <input
                                    type="number"
                                    min={1}
                                    aria-label={`${pl.key} annual_kes`}
                                    className="w-28 border rounded-lg px-2 py-1 text-xs"
                                    value={pl.annual_kes}
                                    onChange={(e) => {
                                      const val = Number(e.target.value) || 0
                                      setPriceDraft((prev) => ({
                                        ...prev,
                                        plans: prev.plans.map((p, i) => (i === idx ? { ...p, annual_kes: val } : p)),
                                      }))
                                    }}
                                  />
                                </td>
                                <td className="px-3 py-2">
                                  <input
                                    type="number"
                                    min={1}
                                    className="w-20 border rounded-lg px-2 py-1 text-xs"
                                    value={pl.credits_per_month}
                                    onChange={(e) => {
                                      const val = Number(e.target.value) || 0
                                      setPriceDraft((prev) => ({
                                        ...prev,
                                        plans: prev.plans.map((p, i) => (i === idx ? { ...p, credits_per_month: val } : p)),
                                      }))
                                    }}
                                  />
                                </td>
                                <td className="px-3 py-2">
                                  <input
                                    type="number"
                                    min={1}
                                    className="w-16 border rounded-lg px-2 py-1 text-xs"
                                    value={pl.included_doctors}
                                    onChange={(e) => {
                                      const val = Number(e.target.value) || 0
                                      setPriceDraft((prev) => ({
                                        ...prev,
                                        plans: prev.plans.map((p, i) => (i === idx ? { ...p, included_doctors: val } : p)),
                                      }))
                                    }}
                                  />
                                </td>
                                <td className="px-3 py-2">
                                  {pl.extra_doctor_kes == null ? (
                                    <span className="text-[#707582]">Not allowed</span>
                                  ) : (
                                    <input
                                      type="number"
                                      min={1}
                                      className="w-24 border rounded-lg px-2 py-1 text-xs"
                                      value={pl.extra_doctor_kes}
                                      onChange={(e) => {
                                        const val = Number(e.target.value) || 0
                                        setPriceDraft((prev) => ({
                                          ...prev,
                                          plans: prev.plans.map((p, i) => (i === idx ? { ...p, extra_doctor_kes: val } : p)),
                                        }))
                                      }}
                                    />
                                  )}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>

                      {/* Packs & Trial Defaults */}
                      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                        <div className="border rounded-xl p-3 bg-[#F5F5F0]/60 space-y-2 text-xs">
                          <div className="font-bold text-[#171923]">Credit Packs</div>
                          {(priceDraft.packs || []).map((pk, idx) => (
                            <div key={pk.key} className="flex items-center justify-between gap-2">
                              <span className="font-medium">{pk.name || pk.key}</span>
                              <div className="flex items-center gap-2">
                                <input
                                  type="number"
                                  min={1}
                                  className="w-16 border rounded px-2 py-1 bg-white"
                                  value={pk.credits}
                                  onChange={(e) => {
                                    const val = Number(e.target.value) || 0
                                    setPriceDraft((prev) => ({
                                      ...prev,
                                      packs: prev.packs.map((x, i) => (i === idx ? { ...x, credits: val } : x)),
                                    }))
                                  }}
                                />
                                <span>cr / KES</span>
                                <input
                                  type="number"
                                  min={1}
                                  className="w-20 border rounded px-2 py-1 bg-white"
                                  value={pk.price_kes}
                                  onChange={(e) => {
                                    const val = Number(e.target.value) || 0
                                    setPriceDraft((prev) => ({
                                      ...prev,
                                      packs: prev.packs.map((x, i) => (i === idx ? { ...x, price_kes: val } : x)),
                                    }))
                                  }}
                                />
                              </div>
                            </div>
                          ))}
                        </div>
                        <div className="border rounded-xl p-3 bg-[#F5F5F0]/60 space-y-2 text-xs">
                          <div className="font-bold text-[#171923]">Trial &amp; Impact Preview</div>
                          <div className="grid grid-cols-3 gap-2">
                            <label className="block">
                              <span className="text-[11px] text-[#707582]">Trial Days</span>
                              <input
                                type="number"
                                min={1}
                                className="w-full border rounded px-2 py-1 bg-white mt-0.5"
                                value={priceDraft.trial?.days ?? 14}
                                onChange={(e) =>
                                  setPriceDraft((prev) => ({ ...prev, trial: { ...prev.trial, days: Number(e.target.value) || 1 } }))
                                }
                              />
                            </label>
                            <label className="block">
                              <span className="text-[11px] text-[#707582]">Trial Credits</span>
                              <input
                                type="number"
                                min={1}
                                className="w-full border rounded px-2 py-1 bg-white mt-0.5"
                                value={priceDraft.trial?.credits ?? 10}
                                onChange={(e) =>
                                  setPriceDraft((prev) => ({ ...prev, trial: { ...prev.trial, credits: Number(e.target.value) || 1 } }))
                                }
                              />
                            </label>
                            <label className="block">
                              <span className="text-[11px] text-[#707582]">Max Wait (d)</span>
                              <input
                                type="number"
                                min={1}
                                className="w-full border rounded px-2 py-1 bg-white mt-0.5"
                                value={priceDraft.trial?.max_wait_days ?? 30}
                                onChange={(e) =>
                                  setPriceDraft((prev) => ({ ...prev, trial: { ...prev.trial, max_wait_days: Number(e.target.value) || 1 } }))
                                }
                              />
                            </label>
                          </div>
                          {(() => {
                            const activePlansMap = new Map((priceBookMeta.active?.data?.plans || []).map((p) => [p.key, p]))
                            const draftPlansMap = new Map((priceDraft.plans || []).map((p) => [p.key, p]))
                            let affected = 0
                            let deltaKES = 0
                            for (const bt of billingTenants) {
                              const k = (bt.plan || '').toLowerCase()
                              const oldPl = activePlansMap.get(k)
                              const newPl = draftPlansMap.get(k)
                              if (!oldPl || !newPl) continue
                              if (bt.status !== 'active' && bt.status !== 'past_due') continue
                              if (oldPl.monthly_kes !== newPl.monthly_kes || oldPl.annual_kes !== newPl.annual_kes) {
                                affected += 1
                                deltaKES += bt.billing_interval === 'annual' ? Math.round((newPl.annual_kes - oldPl.annual_kes) / 12) : newPl.monthly_kes - oldPl.monthly_kes
                              }
                            }
                            return (
                              <div className="pt-2 border-t text-[11px] text-[#171923]" data-testid="pricing-impact-preview">
                                Impact preview: <strong>{affected}</strong> active subscription(s) affected · Estimated monthly delta:{' '}
                                <strong>{deltaKES >= 0 ? `+KES ${deltaKES}` : `-KES ${Math.abs(deltaKES)}`}</strong>
                              </div>
                            )
                          })()}
                        </div>
                      </div>

                      {/* Confirmation Controls */}
                      <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
                        <div>
                          <label htmlFor="price-effective-from" className="block font-semibold text-[#171923] mb-1">
                            Schedule Effective From (optional)
                          </label>
                          <input
                            id="price-effective-from"
                            type="datetime-local"
                            className="w-full border rounded-xl px-3 py-2 bg-white"
                            value={priceEffectiveFrom}
                            onChange={(e) => setPriceEffectiveFrom(e.target.value)}
                          />
                        </div>
                        <div>
                          <label htmlFor="price-typed-confirm" className="block font-semibold text-[#171923] mb-1">
                            Type &quot;CHANGE PRICES&quot; to confirm *
                          </label>
                          <input
                            id="price-typed-confirm"
                            type="text"
                            required
                            placeholder="CHANGE PRICES"
                            className="w-full border rounded-xl px-3 py-2 bg-white"
                            value={priceTypedConfirm}
                            onChange={(e) => setPriceTypedConfirm(e.target.value)}
                          />
                        </div>
                      </div>
                      <div className="space-y-2 text-xs">
                        <label className="flex items-center gap-2">
                          <input
                            type="checkbox"
                            checked={priceApplyToExisting}
                            onChange={(e) => setPriceApplyToExisting(e.target.checked)}
                          />
                          <span>Apply to existing subscribers (effective at first renewal at least 30 days after publish)</span>
                        </label>
                        <label className="flex items-center gap-2">
                          <input
                            type="checkbox"
                            checked={priceConfirmLarge}
                            onChange={(e) => setPriceConfirmLarge(e.target.checked)}
                          />
                          <span>Confirm large price changes (&gt; +/-50% vs current version)</span>
                        </label>
                      </div>
                      <div>
                        <label htmlFor="price-reason" className="block text-xs font-semibold text-[#171923] mb-1">
                          Audit Reason * (min 10 characters)
                        </label>
                        <textarea
                          id="price-reason"
                          rows={2}
                          required
                          minLength={10}
                          className="w-full border rounded-xl p-2.5 text-xs bg-white"
                          value={priceReason}
                          onChange={(e) => setPriceReason(e.target.value)}
                        />
                      </div>
                      <div className="flex justify-end">
                        <button
                          type="submit"
                          disabled={priceBusy}
                          className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold disabled:opacity-50"
                        >
                          {priceBusy ? 'Publishing...' : priceEffectiveFrom ? 'Schedule Price Book' : 'Publish Price Book'}
                        </button>
                      </div>
                    </form>
                  )}

                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
                    <h3 className="text-sm font-bold text-[#171923]">Price Book History</h3>
                    <div className="overflow-x-auto">
                      <table className="min-w-full text-xs">
                        <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                          <tr>
                            <th className="px-3 py-2 text-left">Version</th>
                            <th className="px-3 py-2 text-left">Status</th>
                            <th className="px-3 py-2 text-left">Effective From</th>
                            <th className="px-3 py-2 text-left">Apply Existing</th>
                            <th className="px-3 py-2 text-left">Note</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[#E6E7EB]">
                          {(priceBookMeta.versions || []).map((v) => (
                            <tr key={v.id}>
                              <td className="px-3 py-2 font-mono font-bold">v{v.id}</td>
                              <td className="px-3 py-2 uppercase font-semibold">{v.status}</td>
                              <td className="px-3 py-2 font-mono">{v.effective_from ? new Date(v.effective_from).toLocaleString() : '-'}</td>
                              <td className="px-3 py-2">{v.apply_to_existing ? 'Yes (+30d)' : 'No'}</td>
                              <td className="px-3 py-2 text-[#707582]">{v.note}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                </div>
              )}

              {/* Tab 8: Metrics & Conversion Analytics */}
              {tab === 'metrics' && (
                <div className="space-y-5">
                  <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card flex flex-wrap items-end justify-between gap-3">
                    <div className="flex flex-wrap items-end gap-3 text-xs">
                      <div>
                        <label htmlFor="metrics-from" className="block font-semibold text-[#707582] mb-1">From</label>
                        <input
                          id="metrics-from"
                          type="date"
                          value={metricsFrom}
                          onChange={(e) => setMetricsFrom(e.target.value)}
                          className="border border-[#E6E7EB] rounded-xl px-3 py-1.5 bg-white"
                        />
                      </div>
                      <div>
                        <label htmlFor="metrics-to" className="block font-semibold text-[#707582] mb-1">To</label>
                        <input
                          id="metrics-to"
                          type="date"
                          value={metricsTo}
                          onChange={(e) => setMetricsTo(e.target.value)}
                          className="border border-[#E6E7EB] rounded-xl px-3 py-1.5 bg-white"
                        />
                      </div>
                      <button
                        type="button"
                        onClick={loadMetrics}
                        disabled={metricsLoading}
                        className="px-3.5 py-2 rounded-xl bg-[#304BFF] text-white font-semibold hover:bg-[#243CE0] disabled:opacity-50"
                      >
                        {metricsLoading ? 'Loading...' : 'Refresh Metrics'}
                      </button>
                    </div>
                    <button
                      type="button"
                      onClick={handleExportMetricsCSV}
                      className="px-3.5 py-2 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] hover:bg-[#EAEAE3] text-xs font-semibold text-[#171923]"
                    >
                      Export CSV
                    </button>
                  </div>

                  {metricsData && (
                    <>
                      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
                        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card space-y-1">
                          <div className="text-[11px] font-semibold uppercase text-[#707582]">MRR / ARR</div>
                          <div className="text-xl font-bold text-[#171923]">KES {(metricsData.revenue?.mrr_kes || 0).toLocaleString()}</div>
                          <div className="text-xs text-[#707582]">
                            ARR: KES {(metricsData.revenue?.arr_kes || 0).toLocaleString()} · ARPA: KES {(metricsData.revenue?.arpa_kes || 0).toLocaleString()}
                          </div>
                          <div className="text-[11px] text-emerald-700 font-semibold">
                            Extra-doctor rev: KES {(metricsData.revenue?.extra_doctor_revenue_kes || 0).toLocaleString()}
                          </div>
                        </div>

                        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card space-y-1">
                          <div className="text-[11px] font-semibold uppercase text-[#707582]">Trial-to-Paid Conversion</div>
                          <div className="text-xl font-bold text-[#171923]">{metricsData.trial_to_paid_conversion?.rate_percent ?? 0}%</div>
                          <div className="text-xs text-[#707582]">
                            {metricsData.trial_to_paid_conversion?.converted ?? 0} converted / {metricsData.trial_to_paid_conversion?.trials_started ?? 0} trials
                          </div>
                          <div className="text-[11px] text-[#707582]">
                            Churn: {metricsData.revenue?.churn_rate_percent ?? 0}% ({metricsData.revenue?.cancelled_in_period ?? 0} cancelled)
                          </div>
                        </div>

                        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card space-y-1">
                          <div className="text-[11px] font-semibold uppercase text-[#707582]">Limit Hits &amp; 14d Upgrades</div>
                          <div className="text-xl font-bold text-[#171923]">{metricsData.limit_hits?.total_hits ?? 0} hits</div>
                          <div className="text-xs text-[#707582]">
                            NO_CREDITS: {metricsData.limit_hits?.no_credits ?? 0} · Grace: {metricsData.limit_hits?.grace_use ?? 0} · UpgradeReq: {metricsData.limit_hits?.upgrade_required ?? 0}
                          </div>
                          <div className="text-[11px] text-[#304BFF] font-semibold">
                            Upgraded within 14d: {metricsData.limit_hits?.upgraded_within_14d ?? 0} ({metricsData.limit_hits?.upgrade_rate_percent ?? 0}%)
                          </div>
                        </div>

                        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-card space-y-1">
                          <div className="text-[11px] font-semibold uppercase text-[#707582]">Payment Failure Rate</div>
                          <div className="text-xl font-bold text-[#171923]">{metricsData.payment_failure_rate?.failure_rate_percent ?? 0}%</div>
                          <div className="text-xs text-[#707582]">
                            {metricsData.payment_failure_rate?.failed ?? 0} failed / {metricsData.payment_failure_rate?.total_attempts ?? 0} attempts
                          </div>
                        </div>
                      </div>

                      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
                        <h3 className="text-sm font-bold text-[#171923]">Credit Usage per Clinic</h3>
                        <div className="overflow-x-auto">
                          <table className="min-w-full text-xs">
                            <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                              <tr>
                                <th className="px-3 py-2 text-left">Clinic</th>
                                <th className="px-3 py-2 text-right">Granted</th>
                                <th className="px-3 py-2 text-right">Spent</th>
                                <th className="px-3 py-2 text-right">Expired</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-[#E6E7EB]">
                              {(metricsData.credit_usage_per_clinic || []).map((row) => (
                                <tr key={row.tenant_id}>
                                  <td className="px-3 py-2 font-medium">{row.name} ({row.slug})</td>
                                  <td className="px-3 py-2 text-right font-mono">{row.granted}</td>
                                  <td className="px-3 py-2 text-right font-mono">{row.spent}</td>
                                  <td className="px-3 py-2 text-right font-mono">{row.expired}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      </div>

                      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
                        <h3 className="text-sm font-bold text-[#171923]">No-Show Rate vs Baseline</h3>
                        <div className="overflow-x-auto">
                          <table className="min-w-full text-xs">
                            <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB] text-[#707582]">
                              <tr>
                                <th className="px-3 py-2 text-left">Clinic</th>
                                <th className="px-3 py-2 text-right">Baseline %</th>
                                <th className="px-3 py-2 text-right">Current %</th>
                                <th className="px-3 py-2 text-right">No-Shows / Total</th>
                                <th className="px-3 py-2 text-right">Change %</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-[#E6E7EB]">
                              {(metricsData.no_show_by_clinic || []).map((row) => (
                                <tr key={row.tenant_id}>
                                  <td className="px-3 py-2 font-medium">{row.name} ({row.slug})</td>
                                  <td className="px-3 py-2 text-right font-mono">
                                    {row.baseline_no_show_percent != null ? `${row.baseline_no_show_percent}%` : '-'}
                                  </td>
                                  <td className="px-3 py-2 text-right font-mono">{row.current_no_show_percent}%</td>
                                  <td className="px-3 py-2 text-right font-mono">{row.current_no_shows} / {row.current_appointments}</td>
                                  <td className="px-3 py-2 text-right font-mono">
                                    {row.change_percent != null ? `${row.change_percent > 0 ? '+' : ''}${row.change_percent}%` : '-'}
                                  </td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      </div>
                    </>
                  )}
                </div>
              )}

              {/* Script 6 PR3 Platform Analytics Tabs */}
              {['overview', 'revenue', 'usage', 'signups', 'health'].includes(tab) && (
                <div className="space-y-4">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <h2 className="text-lg font-bold capitalize text-[#171923]">{tab}</h2>
                    <DateRangeControls
                      range={analyticsRange}
                      setRange={setAnalyticsRange}
                      customFrom={analyticsFrom}
                      setCustomFrom={setAnalyticsFrom}
                      customTo={analyticsTo}
                      setCustomTo={setAnalyticsTo}
                      onExport={['revenue', 'usage', 'signups'].includes(tab)
                        ? () => downloadPlatformCSV(`/platform/metrics/${tab}?${buildAnalyticsQS({ format: 'csv' })}`, `booka-${tab}.csv`)
                        : null}
                    />
                  </div>
                  {tab === 'overview' && (
                    <OverviewTab
                      data={overviewData}
                      loading={analyticsLoading}
                      onNavigateTab={setTab}
                      onOpenClinic={(slug) => {
                        setCrmFilters({ ...crmFilters, search: slug })
                        setTab('clients')
                      }}
                    />
                  )}
                  {tab === 'revenue' && <RevenueTab data={revenueData} loading={analyticsLoading} />}
                  {tab === 'usage' && <UsageTab data={usageData} loading={analyticsLoading} />}
                  {tab === 'signups' && (
                    <SignupsTab
                      data={signupsData}
                      loading={analyticsLoading}
                      onCreateTask={async (accountId, title) => {
                        if (!accountId) return
                        await api.post('/platform/crm/tasks', { account_id: accountId, title })
                        setTab('tasks')
                      }}
                    />
                  )}
                  {tab === 'health' && <HealthTab data={healthData} loading={analyticsLoading} />}
                </div>
              )}

              {/* Script 6 PR3 CRM Tabs */}
              {tab === 'clients' && (
                <ClientsTab
                  accountsData={crmAccountsData}
                  loading={crmLoading}
                  filters={crmFilters}
                  setFilters={setCrmFilters}
                  savedFilters={crmSavedFilters}
                  onSaveFilter={async (name, filters) => {
                    await api.post('/platform/crm/filters', { name, filters })
                    await loadCRMAccounts()
                  }}
                  onDeleteFilter={async (id) => {
                    await api.delete(`/platform/crm/filters/${id}`)
                    await loadCRMAccounts()
                  }}
                  onExportCSV={() => {
                    const sp = new URLSearchParams({ format: 'csv' })
                    if (crmFilters.search) sp.set('search', crmFilters.search)
                    if (crmFilters.stage) sp.set('stage', crmFilters.stage)
                    if (crmFilters.health) sp.set('health', crmFilters.health)
                    if (crmFilters.plan) sp.set('plan', crmFilters.plan)
                    downloadPlatformCSV(`/platform/crm/accounts?${sp.toString()}`, 'booka-crm-accounts.csv')
                  }}
                  onOpenProfile={openCRMProfile}
                  onCreateLead={async (lead) => {
                    await api.post('/platform/crm/leads', lead)
                    await loadCRMAccounts()
                  }}
                />
              )}

              {tab === 'pipeline' && (
                <PipelineTab
                  data={crmPipelineData}
                  loading={crmLoading}
                  onOpenProfile={openCRMProfile}
                  onChangeStage={async (accountId, stage, reason, lostReason) => {
                    await api.patch(`/platform/crm/accounts/${accountId}`, {
                      stage,
                      reason,
                      lost_reason: lostReason || undefined,
                    })
                    await loadCRMPipeline()
                  }}
                />
              )}

              {tab === 'tasks' && (
                <TasksTab
                  data={crmTasksData}
                  loading={crmLoading}
                  scope={crmTaskScope}
                  setScope={setCrmTaskScope}
                  onUpdateStatus={async (taskId, status) => {
                    await api.patch(`/platform/crm/tasks/${taskId}`, { status })
                    await loadCRMTasks()
                  }}
                />
              )}
            </div>
          )}
        </main>
      </div>

      {crmProfile && (
        <ClientProfileModal
          profile={crmProfile}
          onClose={() => setCrmProfile(null)}
          onChangeStage={async (accountId, stage, reason, lostReason) => {
            await api.patch(`/platform/crm/accounts/${accountId}`, {
              stage,
              reason,
              lost_reason: lostReason || undefined,
            })
            await openCRMProfile(accountId)
            if (tab === 'clients') loadCRMAccounts()
            if (tab === 'pipeline') loadCRMPipeline()
          }}
          onAddNote={async (accountId, body) => {
            await api.post('/platform/crm/notes', { account_id: accountId, body })
            await openCRMProfile(accountId)
          }}
          onAddActivity={async (accountId, payload) => {
            await api.post('/platform/crm/activities', { account_id: accountId, ...payload })
            await openCRMProfile(accountId)
          }}
          onAddTask={async (accountId, title) => {
            await api.post('/platform/crm/tasks', { account_id: accountId, title })
            await openCRMProfile(accountId)
          }}
          onToggleTask={async (taskId, status) => {
            await api.patch(`/platform/crm/tasks/${taskId}`, { status })
            if (crmProfile?.account?.id) await openCRMProfile(crmProfile.account.id)
          }}
          onAddContact={async (accountId, ct) => {
            await api.post('/platform/crm/contacts', { account_id: accountId, ...ct })
            await openCRMProfile(accountId)
          }}
        />
      )}

      {/* Adjust Billing Modal */}
      {adjustTarget && (
        <div className="fixed inset-0 bg-[#171923]/50 backdrop-blur-xs grid place-items-center p-4 z-50">
          <form
            onSubmit={submitBillingAdjust}
            className="bg-white border border-[#E6E7EB] rounded-2xl shadow-elevated w-full max-w-md p-6 space-y-4"
          >
            <h3 className="text-lg font-bold text-[#171923]">
              Adjust Billing: {adjustTarget.name}
            </h3>

            {adjustError && (
              <div className="p-3 rounded-xl bg-rose-50 border border-rose-200 text-xs text-rose-700">
                {adjustError}
              </div>
            )}
            {adjustSuccess && (
              <div className="p-3 rounded-xl bg-emerald-50 border border-emerald-200 text-xs text-emerald-700">
                {adjustSuccess}
              </div>
            )}

            <div>
              <label htmlFor="platform-adjust-type" className="block text-xs font-semibold text-[#171923] mb-1">
                Adjustment Type
              </label>
              <select
                id="platform-adjust-type"
                className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                value={adjustForm.type}
                onChange={(e) => {
                  const nextType = e.target.value
                  setAdjustForm({
                    ...adjustForm,
                    type: nextType,
                    quantity: nextType === 'set_trial' ? 14 : nextType === 'extend_period' ? 14 : adjustForm.quantity,
                  })
                }}
              >
                <option value="grant_credits">Grant Credits</option>
                <option value="set_plan">Set Subscription Plan</option>
                <option value="set_trial">Start / Reset 14-Day Trial</option>
                <option value="set_status">Set Subscription Status</option>
                <option value="extend_period">Extend Period / Trial (Days)</option>
              </select>
            </div>

            {adjustForm.type === 'set_plan' && (
              <div>
                <label htmlFor="platform-adjust-plan" className="block text-xs font-semibold text-[#171923] mb-1">
                  Plan
                </label>
                <select
                  id="platform-adjust-plan"
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                  value={adjustForm.plan}
                  onChange={(e) => setAdjustForm({ ...adjustForm, plan: e.target.value })}
                >
                  <option value="starter">Starter (50 credits)</option>
                  <option value="growth">Growth (150 credits)</option>
                  <option value="clinic">Clinic (400 credits)</option>
                  <option value="group">Group (Custom)</option>
                </select>
              </div>
            )}

            {adjustForm.type === 'set_status' && (
              <div>
                <label htmlFor="platform-adjust-status" className="block text-xs font-semibold text-[#171923] mb-1">
                  Subscription Status
                </label>
                <select
                  id="platform-adjust-status"
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm bg-white focus:border-[#304BFF] focus:outline-none"
                  value={adjustForm.status}
                  onChange={(e) => setAdjustForm({ ...adjustForm, status: e.target.value })}
                >
                  <option value="trialing">Trialing</option>
                  <option value="active">Active</option>
                  <option value="past_due">Past Due</option>
                  <option value="suspended">Suspended (Read-Only)</option>
                  <option value="cancelled">Cancelled</option>
                </select>
              </div>
            )}

            {(adjustForm.type === 'grant_credits' ||
              adjustForm.type === 'extend_period' ||
              adjustForm.type === 'set_trial' ||
              (adjustForm.type === 'set_plan' && adjustForm.plan === 'group')) && (
              <div>
                <label htmlFor="platform-adjust-qty" className="block text-xs font-semibold text-[#171923] mb-1">
                  {adjustForm.type === 'extend_period'
                    ? 'Days to Extend'
                    : adjustForm.type === 'set_trial'
                      ? 'Trial Length (Days)'
                      : 'Credits Quantity'}
                </label>
                <input
                  id="platform-adjust-qty"
                  type="number"
                  min={1}
                  required
                  className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm focus:border-[#304BFF] focus:outline-none"
                  value={adjustForm.quantity}
                  onChange={(e) => setAdjustForm({ ...adjustForm, quantity: e.target.value })}
                />
              </div>
            )}

            <div>
              <label htmlFor="platform-adjust-reason" className="block text-xs font-semibold text-[#171923] mb-1">
                Reason * (min 10 characters)
              </label>
              <textarea
                id="platform-adjust-reason"
                rows={2}
                required
                minLength={10}
                placeholder="e.g. Goodwill credit adjustment for pilot onboarding"
                className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-sm focus:border-[#304BFF] focus:outline-none"
                value={adjustForm.reason}
                onChange={(e) => setAdjustForm({ ...adjustForm, reason: e.target.value })}
              />
            </div>

            <div className="flex justify-end gap-2 pt-2 border-t border-[#E6E7EB]">
              <button
                type="button"
                onClick={() => setAdjustTarget(null)}
                className="px-4 py-2 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={adjustBusy}
                className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold disabled:opacity-50"
              >
                {adjustBusy ? 'Applying...' : 'Apply Adjustment'}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Password Modal */}
      {showPasswordModal && (
        <div className="fixed inset-0 bg-[#171923]/50 backdrop-blur-xs grid place-items-center p-4 z-50">
          <div className="bg-white border border-[#E6E7EB] rounded-2xl shadow-elevated w-full max-w-md p-6 space-y-4">
            <h2 className="text-lg font-bold text-[#171923]">Change Password</h2>
            {pwdError && (
              <div className="text-xs text-rose-700 bg-rose-50 border border-rose-200 p-3 rounded-xl">
                {pwdError}
              </div>
            )}
            {pwdSuccess && (
              <div className="text-xs text-emerald-700 bg-emerald-50 border border-emerald-200 p-3 rounded-xl">
                {pwdSuccess}
              </div>
            )}
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Current Password</label>
                <input
                  type="password"
                  value={passwordData.currentPassword}
                  onChange={(e) => setPasswordData({ ...passwordData, currentPassword: e.target.value })}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">New Password</label>
                <input
                  type="password"
                  value={passwordData.newPassword}
                  onChange={(e) => setPasswordData({ ...passwordData, newPassword: e.target.value })}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Confirm Password</label>
                <input
                  type="password"
                  value={passwordData.confirmPassword}
                  onChange={(e) => setPasswordData({ ...passwordData, confirmPassword: e.target.value })}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowPasswordModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={pwdSaving}
                onClick={handleChangePassword}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0] disabled:opacity-50"
              >
                {pwdSaving ? 'Updating...' : 'Save Password'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
