"use client"
import { useEffect, useState, useCallback } from 'react'
import DashboardNav from '../../../components/DashboardNav'
import api from '../../../lib/api'

export default function PlatformDashboardPage() {
  const [tab, setTab] = useState('tenants') // 'tenants' | 'users' | 'doctors' | 'appointments' | 'audit' | 'billing'

  // Data states
  const [tenants, setTenants] = useState([])
  const [users, setUsers] = useState([])
  const [doctors, setDoctors] = useState([])
  const [appointmentsData, setAppointmentsData] = useState({ appointments: [], total: 0, page: 1, limit: 20 })
  const [auditData, setAuditData] = useState({ logs: [], total: 0, page: 1, limit: 50 })
  const [billingTenants, setBillingTenants] = useState([])
  const [billingPlansData, setBillingPlansData] = useState({ plans: [], packs: [], trial_days: 7 })
  const [billPlanFilter, setBillPlanFilter] = useState('')
  const [billStatusFilter, setBillStatusFilter] = useState('')
  const [mismatchPayments, setMismatchPayments] = useState([])
  const [unallocatedPayments, setUnallocatedPayments] = useState([])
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

  const loadTenants = useCallback(async () => {
    try {
      const res = await api.get('/platform/tenants')
      setTenants(res.data || [])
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
        api.get('/platform/billing/plans').catch(() => ({ data: { plans: [], packs: [], trial_days: 7 } })),
        api.get('/platform/billing/payments?status=amount_mismatch').catch(() => ({ data: [] })),
        api.get('/platform/billing/unallocated').catch(() => ({ data: [] })),
      ])
      const list = Array.isArray(tRes.data?.tenants) ? tRes.data.tenants : []
      setBillingTenants(list)
      if (pRes?.data && typeof pRes.data === 'object' && !Array.isArray(pRes.data)) {
        setBillingPlansData({
          plans: Array.isArray(pRes.data.plans) ? pRes.data.plans : [],
          packs: Array.isArray(pRes.data.packs) ? pRes.data.packs : [],
          trial_days: pRes.data.trial_days || 7,
        })
      }
      setMismatchPayments(Array.isArray(mRes.data) ? mRes.data : [])
      setUnallocatedPayments(Array.isArray(uRes.data) ? uRes.data : [])
    } catch (err) {
      console.error(err)
    }
  }, [])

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
      } catch (err) {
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

  useEffect(() => {
    if (tab === 'billing') loadBillingTenants()
  }, [loadBillingTenants, tab])

  return (
    <div className="min-h-screen bg-slate-50">
      <DashboardNav isPlatform={true} />

      <div className="mx-auto max-w-6xl p-6 space-y-6">
        <div className="rounded-2xl bg-white p-6 shadow-sm border flex items-center justify-between">
          <div>
            <h1 className="text-2xl font-bold text-slate-900">Platform Overview (Read-Only)</h1>
            <p className="mt-1 text-sm text-slate-600">
              System-wide visibility across all clinics, appointments, users, and audit records.
            </p>
          </div>
          <span className="text-xs bg-purple-100 text-purple-800 font-semibold px-3 py-1 rounded-full uppercase tracking-wider">
            Platform Admin
          </span>
        </div>

        {error && (
          <div className="rounded-xl bg-red-50 border border-red-200 p-4 text-sm text-red-700">
            {error}
          </div>
        )}

        {/* Tab Navigation */}
        <div className="flex border-b border-slate-200 space-x-6 text-sm font-medium">
          <button
            onClick={() => setTab('tenants')}
            className={`pb-3 border-b-2 transition ${
              tab === 'tenants' ? 'border-blue-600 text-blue-600 font-semibold' : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            Clinics ({tenants.length})
          </button>
          <button
            onClick={() => setTab('users')}
            className={`pb-3 border-b-2 transition ${
              tab === 'users' ? 'border-blue-600 text-blue-600 font-semibold' : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            Users ({users.length})
          </button>
          <button
            onClick={() => setTab('doctors')}
            className={`pb-3 border-b-2 transition ${
              tab === 'doctors' ? 'border-blue-600 text-blue-600 font-semibold' : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            Doctors ({doctors.length})
          </button>
          <button
            onClick={() => setTab('appointments')}
            className={`pb-3 border-b-2 transition ${
              tab === 'appointments' ? 'border-blue-600 text-blue-600 font-semibold' : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            Appointments ({appointmentsData.total || 0})
          </button>
          <button
            onClick={() => setTab('audit')}
            className={`pb-3 border-b-2 transition ${
              tab === 'audit' ? 'border-blue-600 text-blue-600 font-semibold' : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            Audit Logs ({auditData.total || 0})
          </button>
          <button
            onClick={() => setTab('billing')}
            className={`pb-3 border-b-2 transition ${
              tab === 'billing' ? 'border-blue-600 text-blue-600 font-semibold' : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            Billing ({billingTenants.length})
          </button>
        </div>

        {loading ? (
          <p className="text-center py-12 text-slate-500">Loading platform data...</p>
        ) : (
          <div>
            {/* Tab 1: Clinics */}
            {tab === 'tenants' && (
              <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                {tenants.map((t) => (
                  <div key={t.id} className="rounded-xl bg-white p-5 border shadow-sm space-y-3">
                    <div className="flex items-start justify-between">
                      <h3 className="font-bold text-slate-900 text-base">{t.name}</h3>
                      <span className="text-xs bg-slate-100 text-slate-700 px-2 py-0.5 rounded font-mono">
                        ID: {t.id}
                      </span>
                    </div>
                    <p className="text-xs text-slate-500 font-mono">Slug: {t.slug}</p>
                    <div className="grid grid-cols-2 gap-2 pt-2 border-t text-sm">
                      <div className="bg-slate-50 p-2 rounded">
                        <span className="block text-xs text-slate-500">Users</span>
                        <strong className="text-base text-slate-800">{t.user_count || 0}</strong>
                      </div>
                      <div className="bg-slate-50 p-2 rounded">
                        <span className="block text-xs text-slate-500">Appointments</span>
                        <strong className="text-base text-slate-800">{t.appointment_count || 0}</strong>
                      </div>
                    </div>
                    {/* Read-Only Emergency Settings Display */}
                    <div className="pt-2 border-t space-y-1 text-xs">
                      <div className="flex justify-between items-center text-slate-600">
                        <span className="text-slate-500 font-medium">Emergency Number:</span>
                        <span className="font-mono font-semibold text-slate-800">
                          {t.emergency_number || '999 (default)'}
                        </span>
                      </div>
                      {t.emergency_message && (
                        <div className="text-slate-600 bg-slate-50 p-2 rounded text-[11px] italic border border-slate-100">
                          &ldquo;{t.emergency_message}&rdquo;
                        </div>
                      )}
                    </div>
                    <p className="text-xs text-slate-400">Created: {new Date(t.created_at).toLocaleDateString()}</p>
                  </div>
                ))}
              </div>
            )}

            {/* Tab 2: Users */}
            {tab === 'users' && (
              <div className="overflow-x-auto rounded-xl border bg-white shadow-sm">
                <table className="min-w-full text-sm">
                  <thead className="bg-slate-100 text-slate-700">
                    <tr>
                      <th className="p-3 text-left">Email</th>
                      <th className="p-3 text-left">Role</th>
                      <th className="p-3 text-left">Status</th>
                      <th className="p-3 text-left">Clinic ID</th>
                      <th className="p-3 text-left">Joined</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200">
                    {users.map((u) => (
                      <tr key={u.id} className="hover:bg-slate-50">
                        <td className="p-3 font-medium text-slate-900">{u.email}</td>
                        <td className="p-3">
                          <span className="px-2 py-0.5 rounded text-xs font-semibold bg-slate-100 text-slate-800">
                            {u.role}
                          </span>
                        </td>
                        <td className="p-3">
                          <span className={`px-2 py-0.5 rounded text-xs font-semibold ${
                            u.status === 'active' ? 'bg-green-100 text-green-800' : 'bg-red-100 text-red-800'
                          }`}>
                            {u.status}
                          </span>
                        </td>
                        <td className="p-3 text-slate-600 font-mono text-xs">{u.tenant_id}</td>
                        <td className="p-3 text-slate-500 text-xs">{new Date(u.created_at).toLocaleDateString()}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {/* Tab: Doctors (Read-Only) */}
            {tab === 'doctors' && (
              <div className="space-y-4">
                <div className="rounded-xl border bg-white p-4 shadow-sm flex flex-wrap items-center gap-3">
                  <label className="text-xs font-medium text-slate-600">Filter by Clinic:</label>
                  <select
                    value={docTenantFilter}
                    onChange={(e) => setDocTenantFilter(e.target.value)}
                    className="border rounded-lg p-2 text-xs bg-white text-slate-800"
                  >
                    <option value="">All Clinics</option>
                    {tenants.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name} (ID: {t.id})
                      </option>
                    ))}
                  </select>
                  <span className="text-xs text-slate-400 ml-auto font-mono">
                    Showing {doctors.length} doctor{doctors.length === 1 ? '' : 's'}
                  </span>
                </div>

                <div className="overflow-x-auto rounded-xl border bg-white shadow-sm">
                  <table className="min-w-full text-sm">
                    <thead className="bg-slate-100 text-slate-700">
                      <tr>
                        <th className="p-3 text-left">Doctor ID</th>
                        <th className="p-3 text-left">Clinic ID</th>
                        <th className="p-3 text-left">Name</th>
                        <th className="p-3 text-left">Specialty</th>
                        <th className="p-3 text-left">Working Days</th>
                        <th className="p-3 text-left">Hours</th>
                        <th className="p-3 text-left">Slot</th>
                        <th className="p-3 text-left">Status</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-200">
                      {doctors.length === 0 ? (
                        <tr>
                          <td colSpan={8} className="p-6 text-center text-slate-500">
                            No doctors found matching filters.
                          </td>
                        </tr>
                      ) : (
                        doctors.map((d) => (
                          <tr key={d.id} className="hover:bg-slate-50">
                            <td className="p-3 font-mono text-xs text-slate-500">#{d.id}</td>
                            <td className="p-3 font-mono text-xs text-slate-600">{d.tenant_id}</td>
                            <td className="p-3 font-medium text-slate-900">{d.name}</td>
                            <td className="p-3 text-slate-600">{d.specialty || '-'}</td>
                            <td className="p-3 text-slate-600 text-xs">
                              {Array.isArray(d.work_days) ? d.work_days.join(', ') : d.work_days || 'Mon - Fri'}
                            </td>
                            <td className="p-3 text-slate-600 text-xs">
                              {d.work_start && d.work_end ? `${d.work_start} - ${d.work_end}` : '09:00 - 17:00'}
                            </td>
                            <td className="p-3 text-slate-600 text-xs">{d.slot_minutes || 30}m</td>
                            <td className="p-3">
                              <span
                                className={`px-2 py-0.5 rounded text-xs font-semibold ${
                                  d.active !== false ? 'bg-green-100 text-green-800' : 'bg-slate-100 text-slate-600'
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

            {/* Tab 3: Appointments */}
            {tab === 'appointments' && (
              <div className="space-y-4">
                <div className="rounded-xl border bg-white p-4 shadow-sm space-y-3">
                  <div className="grid grid-cols-2 md:grid-cols-5 gap-3">
                    <input
                      type="number"
                      placeholder="Clinic ID"
                      value={apTenantFilter}
                      onChange={(e) => setApTenantFilter(e.target.value)}
                      className="border rounded-lg p-2 text-xs"
                    />
                    <input
                      type="number"
                      placeholder="Doctor ID"
                      value={apDoctorFilter}
                      onChange={(e) => setApDoctorFilter(e.target.value)}
                      className="border rounded-lg p-2 text-xs"
                    />
                    <input
                      type="date"
                      value={apStartFilter}
                      onChange={(e) => setApStartFilter(e.target.value)}
                      className="border rounded-lg p-2 text-xs"
                    />
                    <input
                      type="date"
                      value={apEndFilter}
                      onChange={(e) => setApEndFilter(e.target.value)}
                      className="border rounded-lg p-2 text-xs"
                    />
                    <select
                      value={apStatusFilter}
                      onChange={(e) => setApStatusFilter(e.target.value)}
                      className="border rounded-lg p-2 text-xs bg-white"
                    >
                      <option value="">All Statuses</option>
                      <option value="pending">pending</option>
                      <option value="confirmed">confirmed</option>
                      <option value="cancelled">cancelled</option>
                    </select>
                  </div>
                </div>

                <div className="overflow-x-auto rounded-xl border bg-white shadow-sm">
                  <table className="min-w-full text-sm">
                    <thead className="bg-slate-100 text-slate-700">
                      <tr>
                        <th className="p-3 text-left">ID</th>
                        <th className="p-3 text-left">Clinic ID</th>
                        <th className="p-3 text-left">Patient</th>
                        <th className="p-3 text-left">Doctor</th>
                        <th className="p-3 text-left">Date</th>
                        <th className="p-3 text-left">Time</th>
                        <th className="p-3 text-left">Reason</th>
                        <th className="p-3 text-left">Source</th>
                        <th className="p-3 text-left">Status</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-200">
                      {appointmentsData.appointments.length === 0 ? (
                        <tr>
                          <td colSpan={9} className="p-6 text-center text-slate-500">
                            No appointments found matching filters.
                          </td>
                        </tr>
                      ) : (
                        appointmentsData.appointments.map((a) => (
                          <tr key={a.id} className="hover:bg-slate-50">
                            <td className="p-3 font-mono text-xs">{a.id}</td>
                            <td className="p-3 font-mono text-xs text-slate-600">{a.tenant_id}</td>
                            <td className="p-3 font-medium text-slate-900">{a.patient_name}</td>
                            <td className="p-3 text-slate-700">{a.doctor}</td>
                            <td className="p-3 text-slate-700 whitespace-nowrap">{a.date}</td>
                            <td className="p-3 text-slate-700 whitespace-nowrap">{a.time}</td>
                            <td className="p-3 text-slate-600 max-w-xs truncate">{a.reason}</td>
                            <td className="p-3 text-slate-600 font-mono text-xs">{a.source || '-'}</td>
                            <td className="p-3">
                              <span className={`px-2 py-0.5 rounded text-xs font-semibold ${
                                a.status === 'confirmed' ? 'bg-green-100 text-green-800' :
                                a.status === 'cancelled' ? 'bg-red-100 text-red-800' :
                                'bg-yellow-100 text-yellow-800'
                              }`}>
                                {a.status}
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

            {/* Tab 4: Audit Logs */}
            {tab === 'audit' && (
              <div className="space-y-4">
                <div className="rounded-xl border bg-white p-4 shadow-sm flex gap-3">
                  <input
                    type="text"
                    placeholder="Filter Action (e.g. login_success, read)"
                    value={auditActionFilter}
                    onChange={(e) => setAuditActionFilter(e.target.value)}
                    className="border rounded-lg p-2 text-xs flex-1"
                  />
                  <input
                    type="text"
                    placeholder="Filter Entity (e.g. user, appointments)"
                    value={auditEntityFilter}
                    onChange={(e) => setAuditEntityFilter(e.target.value)}
                    className="border rounded-lg p-2 text-xs flex-1"
                  />
                </div>

                <div className="overflow-x-auto rounded-xl border bg-white shadow-sm">
                  <table className="min-w-full text-xs">
                    <thead className="bg-slate-100 text-slate-700">
                      <tr>
                        <th className="p-3 text-left">Timestamp</th>
                        <th className="p-3 text-left">Actor Role</th>
                        <th className="p-3 text-left">Actor ID</th>
                        <th className="p-3 text-left">Clinic ID</th>
                        <th className="p-3 text-left">Action</th>
                        <th className="p-3 text-left">Entity</th>
                        <th className="p-3 text-left">Entity ID</th>
                        <th className="p-3 text-left">IP Address</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-200">
                      {auditData.logs.length === 0 ? (
                        <tr>
                          <td colSpan={8} className="p-6 text-center text-slate-500">
                            No audit records found.
                          </td>
                        </tr>
                      ) : (
                        auditData.logs.map((l) => (
                          <tr key={l.id} className="hover:bg-slate-50">
                            <td className="p-3 font-mono whitespace-nowrap text-slate-600">
                              {new Date(l.at).toLocaleString()}
                            </td>
                            <td className="p-3">
                              <span className="font-semibold text-slate-800">{l.actor_role}</span>
                            </td>
                            <td className="p-3 font-mono text-slate-600">{l.actor_user_id || '-'}</td>
                            <td className="p-3 font-mono text-slate-600">{l.tenant_id || 'Platform'}</td>
                            <td className="p-3">
                              <span className="bg-slate-100 px-2 py-0.5 rounded font-mono text-slate-800">
                                {l.action}
                              </span>
                            </td>
                            <td className="p-3 font-medium text-slate-700">{l.entity}</td>
                            <td className="p-3 font-mono text-slate-600">{l.entity_id || '-'}</td>
                            <td className="p-3 font-mono text-slate-500">{l.ip || '-'}</td>
                          </tr>
                        ))
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            )}

            {/* Tab 5: Billing, Subscriptions & Plans */}
            {tab === 'billing' && (
              <div className="space-y-4">
                {billingPlansData.plans.length > 0 && (
                  <div className="rounded-xl border bg-white p-4 shadow-sm space-y-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div>
                        <h3 className="text-sm font-bold text-slate-900">Subscription Plans & 7-Day Trial Overview</h3>
                        <p className="text-xs text-slate-500">
                          Active plan distribution across all clinics ({billingPlansData.trial_days}-day default trial for new signups).
                        </p>
                      </div>
                    </div>
                    <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                      {billingPlansData.plans.map((pl) => (
                        <div key={pl.id} className="border rounded-lg p-3 bg-slate-50 space-y-1">
                          <div className="flex items-center justify-between gap-1">
                            <span className="text-xs font-bold text-slate-900">{pl.name}</span>
                            <span className="px-2 py-0.5 rounded-full bg-white border text-[10px] font-bold text-slate-700">
                              {pl.subscriber_count ?? 0} clinics
                            </span>
                          </div>
                          <div className="text-[11px] text-slate-600">
                            {pl.manual_only ? 'Custom monthly credits' : `${pl.monthly_credits} credits`}
                          </div>
                          <div className="text-xs font-mono font-semibold text-slate-800">
                            {pl.manual_only ? 'Custom KES' : pl.price_kes > 0 ? `KES ${pl.price_kes}/mo` : `${pl.trial_days || 7}-day trial`}
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                <div className="rounded-xl border bg-white p-3 shadow-sm flex flex-wrap items-center gap-3">
                  <label htmlFor="platform-bill-plan-filter" className="text-xs font-medium text-slate-600">Filter Plan:</label>
                  <select
                    id="platform-bill-plan-filter"
                    value={billPlanFilter}
                    onChange={(e) => setBillPlanFilter(e.target.value)}
                    className="border rounded-lg p-1.5 text-xs bg-white text-slate-800"
                  >
                    <option value="">All Plans</option>
                    <option value="free">Free / Trial</option>
                    <option value="starter">Starter</option>
                    <option value="growth">Growth</option>
                    <option value="clinic">Clinic</option>
                    <option value="group">Group</option>
                  </select>

                  <label htmlFor="platform-bill-status-filter" className="text-xs font-medium text-slate-600">Filter Status:</label>
                  <select
                    id="platform-bill-status-filter"
                    value={billStatusFilter}
                    onChange={(e) => setBillStatusFilter(e.target.value)}
                    className="border rounded-lg p-1.5 text-xs bg-white text-slate-800"
                  >
                    <option value="">All Statuses</option>
                    <option value="trialing">Trialing</option>
                    <option value="active">Active</option>
                    <option value="past_due">Past Due</option>
                    <option value="suspended">Suspended</option>
                    <option value="cancelled">Cancelled</option>
                  </select>
                </div>

                <div className="overflow-x-auto rounded-xl border bg-white shadow-sm">
                  <table className="min-w-full text-xs">
                    <thead className="bg-slate-100 text-slate-700">
                      <tr>
                        <th className="p-3 text-left">Clinic</th>
                        <th className="p-3 text-left">Plan</th>
                        <th className="p-3 text-left">Status</th>
                        <th className="p-3 text-left">Trial / Period Ends</th>
                        <th className="p-3 text-left">Balance</th>
                        <th className="p-3 text-left">Grace Debt</th>
                        <th className="p-3 text-left">WhatsApp</th>
                        <th className="p-3 text-left">Actions</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-200">
                      {(() => {
                        const visibleTenants = billingTenants.filter((bt) => {
                          if (billPlanFilter && (bt.plan || 'free') !== billPlanFilter) return false
                          if (billStatusFilter && bt.status !== billStatusFilter) return false
                          return true
                        })
                        if (visibleTenants.length === 0) {
                          return (
                            <tr>
                              <td colSpan={8} className="p-6 text-center text-slate-500">
                                No clinic billing records found.
                              </td>
                            </tr>
                          )
                        }
                        return visibleTenants.map((bt) => (
                          <tr key={bt.tenant_id} className="hover:bg-slate-50">
                            <td className="p-3">
                              <div className="font-semibold text-slate-900">{bt.name}</div>
                              <div className="text-[11px] font-mono text-slate-500">{bt.slug}</div>
                            </td>
                            <td className="p-3 capitalize font-medium">{bt.plan || 'free'}</td>
                            <td className="p-3">
                              <span
                                className={`px-2 py-0.5 rounded font-bold uppercase text-[10px] ${
                                  bt.status === 'active'
                                    ? 'bg-emerald-100 text-emerald-800'
                                    : bt.status === 'trialing'
                                      ? 'bg-blue-100 text-blue-800'
                                      : bt.status === 'past_due'
                                        ? 'bg-amber-100 text-amber-800'
                                        : 'bg-red-100 text-red-800'
                                }`}
                              >
                                {bt.status}
                              </span>
                            </td>
                            <td className="p-3 font-mono text-slate-600 whitespace-nowrap">
                              {bt.status === 'trialing' && bt.trial_ends_at
                                ? new Date(bt.trial_ends_at).toLocaleDateString()
                                : bt.period_end
                                  ? new Date(bt.period_end).toLocaleDateString()
                                  : '-'}
                            </td>
                            <td className="p-3 font-mono font-bold text-slate-900">{bt.balance}</td>
                            <td className="p-3 font-mono text-slate-600">{bt.grace_debt}</td>
                            <td className="p-3">
                              <span className={`px-2 py-0.5 rounded text-[10px] font-semibold ${bt.whatsapp_connected ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-500'}`}>
                                {bt.whatsapp_connected ? 'Connected' : 'Not set'}
                              </span>
                            </td>
                            <td className="p-3">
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
                                className="px-2.5 py-1 rounded bg-slate-900 hover:bg-slate-800 text-white text-xs font-semibold"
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

                {adjustTarget && (
                  <div className="fixed inset-0 bg-black/40 grid place-items-center p-4 z-50">
                    <form onSubmit={submitBillingAdjust} className="bg-white rounded-xl shadow-xl w-full max-w-md p-5 space-y-4">
                      <h3 className="text-base font-bold text-slate-900">
                        Adjust Billing: {adjustTarget.name}
                      </h3>

                      {adjustError && (
                        <div className="p-2.5 rounded bg-red-50 border border-red-200 text-xs text-red-700">
                          {adjustError}
                        </div>
                      )}
                      {adjustSuccess && (
                        <div className="p-2.5 rounded bg-emerald-50 border border-emerald-200 text-xs text-emerald-700">
                          {adjustSuccess}
                        </div>
                      )}

                      <div>
                        <label htmlFor="platform-adjust-type" className="block text-xs font-medium text-slate-700 mb-1">
                          Adjustment Type
                        </label>
                        <select
                          id="platform-adjust-type"
                          className="w-full border rounded-lg p-2 text-sm bg-white"
                          value={adjustForm.type}
                          onChange={(e) => {
                            const nextType = e.target.value
                            setAdjustForm({
                              ...adjustForm,
                              type: nextType,
                              quantity: nextType === 'set_trial' ? 7 : nextType === 'extend_period' ? 14 : adjustForm.quantity,
                            })
                          }}
                        >
                          <option value="grant_credits">Grant Credits</option>
                          <option value="set_plan">Set Subscription Plan</option>
                          <option value="set_trial">Start / Reset 7-Day Trial</option>
                          <option value="set_status">Set Subscription Status</option>
                          <option value="extend_period">Extend Period / Trial (Days)</option>
                        </select>
                      </div>

                      {adjustForm.type === 'set_plan' && (
                        <div>
                          <label htmlFor="platform-adjust-plan" className="block text-xs font-medium text-slate-700 mb-1">
                            Plan
                          </label>
                          <select
                            id="platform-adjust-plan"
                            className="w-full border rounded-lg p-2 text-sm bg-white"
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
                          <label htmlFor="platform-adjust-status" className="block text-xs font-medium text-slate-700 mb-1">
                            Subscription Status
                          </label>
                          <select
                            id="platform-adjust-status"
                            className="w-full border rounded-lg p-2 text-sm bg-white"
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
                          <label htmlFor="platform-adjust-qty" className="block text-xs font-medium text-slate-700 mb-1">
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
                            className="w-full border rounded-lg p-2 text-sm"
                            value={adjustForm.quantity}
                            onChange={(e) => setAdjustForm({ ...adjustForm, quantity: e.target.value })}
                          />
                        </div>
                      )}

                      <div>
                        <label htmlFor="platform-adjust-reason" className="block text-xs font-medium text-slate-700 mb-1">
                          Reason * (min 10 characters)
                        </label>
                        <textarea
                          id="platform-adjust-reason"
                          rows={2}
                          required
                          minLength={10}
                          placeholder="e.g. Goodwill credit adjustment for pilot onboarding"
                          className="w-full border rounded-lg p-2 text-sm"
                          value={adjustForm.reason}
                          onChange={(e) => setAdjustForm({ ...adjustForm, reason: e.target.value })}
                        />
                      </div>

                      <div className="flex justify-end gap-2 pt-2 border-t">
                        <button
                          type="button"
                          onClick={() => setAdjustTarget(null)}
                          className="px-3 py-1.5 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
                        >
                          Cancel
                        </button>
                        <button
                          type="submit"
                          disabled={adjustBusy}
                          className="px-4 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold disabled:opacity-50"
                        >
                          {adjustBusy ? 'Applying...' : 'Apply Adjustment'}
                        </button>
                      </div>
                    </form>
                  </div>
                )}

                {mismatchPayments.length > 0 && (
                  <div className="rounded-xl border border-red-200 bg-white p-4 shadow-sm space-y-2">
                    <h3 className="text-sm font-bold text-red-900">Amount Mismatch Payments ({mismatchPayments.length})</h3>
                    <div className="overflow-x-auto">
                      <table className="min-w-full text-xs">
                        <thead className="bg-red-50 text-red-900">
                          <tr>
                            <th className="p-2 text-left">Payment ID</th>
                            <th className="p-2 text-left">Tenant ID</th>
                            <th className="p-2 text-left">Item</th>
                            <th className="p-2 text-left">Expected (KES)</th>
                            <th className="p-2 text-left">Details</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y">
                          {mismatchPayments.map((mp) => (
                            <tr key={mp.id}>
                              <td className="p-2 font-mono">{mp.id}</td>
                              <td className="p-2 font-mono">{mp.tenant_id}</td>
                              <td className="p-2">{mp.item}</td>
                              <td className="p-2 font-mono">{mp.amount_kes}</td>
                              <td className="p-2 text-red-700">{mp.result_desc}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}

                {unallocatedPayments.length > 0 && (
                  <div className="rounded-xl border border-amber-200 bg-white p-4 shadow-sm space-y-2">
                    <h3 className="text-sm font-bold text-amber-900">Unallocated C2B Payments ({unallocatedPayments.length})</h3>
                    <div className="overflow-x-auto">
                      <table className="min-w-full text-xs">
                        <thead className="bg-amber-50 text-amber-900">
                          <tr>
                            <th className="p-2 text-left">TransID</th>
                            <th className="p-2 text-left">BillRef</th>
                            <th className="p-2 text-left">Amount (KES)</th>
                            <th className="p-2 text-left">Masked Phone</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y">
                          {unallocatedPayments.map((up) => (
                            <tr key={up.id}>
                              <td className="p-2 font-mono">{up.trans_id}</td>
                              <td className="p-2 font-mono">{up.bill_ref_number || '-'}</td>
                              <td className="p-2 font-mono">{up.amount_kes}</td>
                              <td className="p-2 font-mono">{up.masked_phone || '-'}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
