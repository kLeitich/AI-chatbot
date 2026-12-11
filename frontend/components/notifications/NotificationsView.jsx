"use client"
import { useCallback, useEffect, useMemo, useState } from 'react'
import { clinicApi } from '../../services/clinicApi'

import BulkNoticePanel from './BulkNoticePanel'

const EVENT_LABELS = {
  appointment_confirmed: 'Appointment Confirmed',
  booking_unconfirmed: 'Booking Unconfirmed / Expired',
  appointment_rescheduled: 'Appointment Rescheduled',
  appointment_cancelled_by_clinic: 'Cancelled by Clinic',
  doctor_unavailable: 'Doctor Unavailable',
  doctor_changed: 'Doctor Changed',
  bulk_notice: 'Bulk Notice',
  appointment_reminder_24h: '24h Reminder',
  appointment_reminder_3h: '3h Reminder',
}

const SAMPLE_VARS = {
  1: 'Amina Hassan',
  2: 'Kilimani Clinic',
  3: '2026-12-20',
  4: '10:30',
  5: 'Dr. Kim',
  6: 'https://www.booka.co.ke/book/kilimani',
  7: '+254700000000',
}

const TEMPLATE_PARAM_COUNTS = {
  appointment_confirmed: 5,
  booking_unconfirmed: 6,
  appointment_rescheduled: 6,
  appointment_cancelled_by_clinic: 6,
  doctor_unavailable: 7,
  doctor_changed: 6,
  bulk_notice: 6,
}

const MARKETING_WORDS_RE = /\b(offer|offers|discount|discounts|promo|promotion|free|limited time)\b/i
const ADJACENT_VARS_RE = /\{\{\d+\}\}\s*\{\{\d+\}\}/

function lintTemplateGuardrailsClient(eventType, body) {
  const placeholderErr = validateTemplatePlaceholdersClient(eventType, body)
  if (placeholderErr) return placeholderErr
  const clean = String(body || '').trim()
  if (clean.startsWith('{{')) {
    return 'Template body cannot start with a variable placeholder'
  }
  if (clean.endsWith('}}')) {
    return 'Template body cannot end directly with a variable placeholder'
  }
  if (ADJACENT_VARS_RE.test(clean)) {
    return 'Template body cannot contain adjacent variables'
  }
  const marketing = clean.match(MARKETING_WORDS_RE)
  if (marketing) {
    return `Utility templates cannot contain marketing words ("${marketing[0]}")`
  }
  if (/[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]/u.test(clean)) {
    return 'Utility templates cannot contain emojis'
  }
  return ''
}

function getStatusBadgeClass(status) {
  const norm = String(status || 'draft').toUpperCase()
  if (norm === 'APPROVED') return 'bg-emerald-100 text-emerald-800'
  if (norm === 'PENDING' || norm === 'SUBMITTED') return 'bg-blue-100 text-blue-800'
  if (norm === 'REJECTED' || norm === 'DISABLED') return 'bg-rose-100 text-rose-800'
  if (norm === 'PAUSED') return 'bg-amber-100 text-amber-900'
  return 'bg-slate-100 text-slate-700'
}

function validateTemplatePlaceholdersClient(eventType, body) {
  const expected = TEMPLATE_PARAM_COUNTS[eventType] || 0
  if (!body || !String(body).trim()) {
    return 'Template body cannot be empty'
  }
  const matches = [...String(body).matchAll(/\{\{(\d+)\}\}/g)]
  const seen = new Set()
  for (const m of matches) {
    const num = Number(m[1])
    if (Number.isNaN(num) || num < 1 || num > expected) {
      return `Placeholder {{${m[1]}}} is outside valid range {{1}}..{{${expected}}}`
    }
    seen.add(num)
  }
  for (let i = 1; i <= expected; i++) {
    if (!seen.has(i)) {
      return `Missing required placeholder {{${i}}}`
    }
  }
  return ''
}

function renderSamplePreview(body) {
  return String(body || '').replace(/\{\{(\d+)\}\}/g, (_, idx) => SAMPLE_VARS[Number(idx)] || `[Var ${idx}]`)
}

export default function NotificationsView({
  tenant = 'default',
  canViewNotifications = false,
  canManageTemplates = false,
  doctors = [],
  billingSummary = null,
  onRenewNow,
  onOpenEmergencyWizard,
}) {
  const [subTab, setSubTab] = useState(canViewNotifications ? 'log' : 'templates')
  const [notifications, setNotifications] = useState([])
  const [loadingLog, setLoadingLog] = useState(false)
  const [statusFilter, setStatusFilter] = useState('')
  const [channelFilter, setChannelFilter] = useState('')
  const [eventFilter, setEventFilter] = useState('')
  const [unreachableOnly, setUnreachableOnly] = useState(false)

  const [templates, setTemplates] = useState([])
  const [loadingTemplates, setLoadingTemplates] = useState(false)
  const [editingTpl, setEditingTpl] = useState(null)
  const [tplDraftBody, setTplDraftBody] = useState('')
  const [tplDraftEnabled, setTplDraftEnabled] = useState(true)
  const [tplDraftReviewed, setTplDraftReviewed] = useState(false)
  const [tplMsg, setTplMsg] = useState({ error: '', success: '' })

  const [waConn, setWaConn] = useState({
    whatsapp_waba_id: '',
    whatsapp_phone_number_id: '',
    whatsapp_access_token: '',
    whatsapp_access_token_masked: '',
    whatsapp_access_token_configured: false,
  })
  const [editingWaConn, setEditingWaConn] = useState(false)
  const [savingWaConn, setSavingWaConn] = useState(false)
  const [testingWaConn, setTestingWaConn] = useState(false)
  const [waConnMsg, setWaConnMsg] = useState({ error: '', success: '' })
  const [busyTplId, setBusyTplId] = useState(null)
  const [refreshingAll, setRefreshingAll] = useState(false)

  const loadNotifications = useCallback(async () => {
    if (!canViewNotifications) return
    setLoadingLog(true)
    try {
      const params = {}
      if (unreachableOnly) {
        params.unreachable = 'true'
      } else if (statusFilter) {
        params.status = statusFilter
      }
      if (channelFilter) params.channel = channelFilter
      if (eventFilter) params.event_type = eventFilter
      const rows = await clinicApi.listNotifications(tenant, params)
      setNotifications(rows)
    } catch {
      setNotifications([])
    } finally {
      setLoadingLog(false)
    }
  }, [tenant, canViewNotifications, statusFilter, channelFilter, eventFilter, unreachableOnly])

  const loadTemplates = useCallback(async () => {
    if (!canManageTemplates) return
    setLoadingTemplates(true)
    try {
      const [rows, settingsRes] = await Promise.all([
        clinicApi.listNotificationTemplates(tenant),
        clinicApi.getSettings(tenant).catch(() => null),
      ])
      setTemplates(rows)
      if (settingsRes && typeof settingsRes === 'object') {
        setWaConn({
          whatsapp_waba_id: settingsRes.whatsapp_waba_id || '',
          whatsapp_phone_number_id: settingsRes.whatsapp_phone_number_id || '',
          whatsapp_access_token: '',
          whatsapp_access_token_masked: settingsRes.whatsapp_access_token_masked || '',
          whatsapp_access_token_configured: Boolean(settingsRes.whatsapp_access_token_configured),
        })
      }
    } catch {
      setTemplates([])
    } finally {
      setLoadingTemplates(false)
    }
  }, [tenant, canManageTemplates])

  useEffect(() => {
    if (subTab === 'log') {
      loadNotifications()
    } else if (subTab === 'templates') {
      loadTemplates()
    }
  }, [subTab, loadNotifications, loadTemplates])

  const validationError = useMemo(() => {
    if (!editingTpl) return ''
    return lintTemplateGuardrailsClient(editingTpl.event_type, tplDraftBody)
  }, [editingTpl, tplDraftBody])

  const handleSaveWaConnection = async (e) => {
    e.preventDefault()
    setSavingWaConn(true)
    setWaConnMsg({ error: '', success: '' })
    try {
      const payload = {
        whatsapp_waba_id: waConn.whatsapp_waba_id.trim(),
        whatsapp_phone_number_id: waConn.whatsapp_phone_number_id.trim(),
      }
      if (waConn.whatsapp_access_token.trim()) {
        payload.whatsapp_access_token = waConn.whatsapp_access_token.trim()
      }
      const updated = await clinicApi.updateSettings(tenant, payload)
      setWaConn((prev) => ({
        ...prev,
        whatsapp_waba_id: updated?.whatsapp_waba_id ?? prev.whatsapp_waba_id,
        whatsapp_phone_number_id: updated?.whatsapp_phone_number_id ?? prev.whatsapp_phone_number_id,
        whatsapp_access_token: '',
        whatsapp_access_token_masked: updated?.whatsapp_access_token_masked ?? prev.whatsapp_access_token_masked,
        whatsapp_access_token_configured: Boolean(updated?.whatsapp_access_token_configured),
      }))
      setEditingWaConn(false)
      setWaConnMsg({ error: '', success: 'WhatsApp Cloud API credentials saved and encrypted.' })
    } catch (err) {
      setWaConnMsg({ error: err?.response?.data?.message || 'Failed to save WhatsApp Cloud credentials', success: '' })
    } finally {
      setSavingWaConn(false)
    }
  }

  const handleTestWaConnection = async () => {
    setTestingWaConn(true)
    setWaConnMsg({ error: '', success: '' })
    try {
      const res = await clinicApi.testWhatsAppCloudConnection(tenant)
      setWaConnMsg({
        error: '',
        success: `Connected to WABA ${res?.waba_name || res?.waba_id || ''} (${res?.graph_version || 'Graph API'}).`,
      })
    } catch (err) {
      setWaConnMsg({ error: err?.response?.data?.message || 'Connection test failed', success: '' })
    } finally {
      setTestingWaConn(false)
    }
  }

  const handleReviewSwahili = async (tpl) => {
    setBusyTplId(tpl.id)
    setTplMsg({ error: '', success: '' })
    try {
      await clinicApi.reviewSwahiliTemplate(tenant, tpl.id)
      setTplMsg({ error: '', success: `Marked ${tpl.event_type} (SW) as reviewed by a native speaker.` })
      await loadTemplates()
    } catch (err) {
      setTplMsg({ error: err?.response?.data?.message || 'Failed to record native review', success: '' })
    } finally {
      setBusyTplId(null)
    }
  }

  const handleSubmitMeta = async (tpl) => {
    const guardrailErr = lintTemplateGuardrailsClient(tpl.event_type, tpl.body)
    if (guardrailErr) {
      setTplMsg({ error: guardrailErr, success: '' })
      return
    }
    setBusyTplId(tpl.id)
    setTplMsg({ error: '', success: '' })
    try {
      const res = await clinicApi.submitWhatsAppTemplate(tenant, tpl.id)
      setTplMsg({
        error: '',
        success: `Submitted ${res?.whatsapp_template_name || tpl.event_type} to Meta (${res?.whatsapp_status || 'PENDING'}).`,
      })
      await loadTemplates()
    } catch (err) {
      setTplMsg({ error: err?.response?.data?.message || 'Failed to submit template to Meta', success: '' })
    } finally {
      setBusyTplId(null)
    }
  }

  const handleRefreshMeta = async (tpl) => {
    setBusyTplId(tpl.id)
    setTplMsg({ error: '', success: '' })
    try {
      const res = await clinicApi.refreshWhatsAppTemplate(tenant, tpl.id)
      setTplMsg({ error: '', success: `Synced ${tpl.event_type}: status is ${res?.whatsapp_status || 'updated'}.` })
      await loadTemplates()
    } catch (err) {
      setTplMsg({ error: err?.response?.data?.message || 'Failed to refresh template status', success: '' })
    } finally {
      setBusyTplId(null)
    }
  }

  const handleRefreshAllMeta = async () => {
    setRefreshingAll(true)
    setTplMsg({ error: '', success: '' })
    try {
      const res = await clinicApi.refreshAllWhatsAppTemplates(tenant)
      setTplMsg({ error: '', success: `Refreshed ${res?.refreshed ?? 0} Meta template(s).` })
      await loadTemplates()
    } catch (err) {
      setTplMsg({ error: err?.response?.data?.message || 'Failed to refresh templates', success: '' })
    } finally {
      setRefreshingAll(false)
    }
  }

  const handleAcceptCategory = async (tpl) => {
    setBusyTplId(tpl.id)
    setTplMsg({ error: '', success: '' })
    try {
      await clinicApi.acceptTemplateCategoryMismatch(tenant, tpl.id)
      setTplMsg({ error: '', success: `Accepted ${tpl.whatsapp_category || 'non-UTILITY'} billing category for ${tpl.event_type}.` })
      await loadTemplates()
    } catch (err) {
      setTplMsg({ error: err?.response?.data?.message || 'Failed to accept category', success: '' })
    } finally {
      setBusyTplId(null)
    }
  }

  const handleCopyForMetaManager = async (tpl) => {
    const version = tpl.template_version && tpl.template_version > 0 ? tpl.template_version : 1
    const name = tpl.whatsapp_template_name || `booka_${tpl.event_type}_${tpl.language}_v${version}`
    const snippet = `Name: ${name}\nCategory: UTILITY\nLanguage: ${tpl.language}\nParameter format: POSITIONAL\nBody:\n${tpl.body}`
    try {
      if (navigator?.clipboard?.writeText) {
        await navigator.clipboard.writeText(snippet)
      }
      setTplMsg({ error: '', success: `Copied ${name} details for Meta Business Manager.` })
    } catch {
      setTplMsg({ error: '', success: `Ready for Meta Business Manager: ${name}` })
    }
  }

  const handleSaveTemplate = async (e) => {
    e.preventDefault()
    if (!editingTpl) return
    setTplMsg({ error: '', success: '' })
    if (validationError) {
      setTplMsg({ error: validationError, success: '' })
      return
    }
    try {
      await clinicApi.updateNotificationTemplate(tenant, editingTpl.id, {
        body: tplDraftBody,
        enabled: tplDraftEnabled,
        needs_native_review: editingTpl.language === 'sw' ? !tplDraftReviewed : false,
      })
      setTplMsg({ error: '', success: 'Notification template saved.' })
      setEditingTpl(null)
      await loadTemplates()
    } catch (err) {
      setTplMsg({ error: err?.response?.data?.message || 'Failed to save template', success: '' })
    }
  }

  return (
    <div className="space-y-5">
      <div className="bg-white border border-[#E6E7EB] rounded-2xl p-5 shadow-card flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-bold text-[#171923]">Patient Notifications &amp; Templates</h2>
          <p className="text-xs text-[#707582]">
            Delivery audit log, opt-out tracking, unreachable patient call-back list, and non-clinical message templates.
          </p>
        </div>
        <div className="flex gap-2">
          {canViewNotifications && (
            <button
              type="button"
              onClick={() => setSubTab('log')}
              className={`px-3.5 py-2 rounded-xl text-xs font-semibold transition ${
                subTab === 'log'
                  ? 'bg-[#304BFF] text-white'
                  : 'border border-[#E6E7EB] bg-white text-[#171923] hover:bg-[#F5F5F0]'
              }`}
            >
              Delivery Log
            </button>
          )}
          {canViewNotifications && (
            <button
              type="button"
              onClick={() => setSubTab('bulk')}
              className={`px-3.5 py-2 rounded-xl text-xs font-semibold transition ${
                subTab === 'bulk'
                  ? 'bg-[#304BFF] text-white'
                  : 'border border-[#E6E7EB] bg-white text-[#171923] hover:bg-[#F5F5F0]'
              }`}
            >
              Bulk Notices
            </button>
          )}
          {canViewNotifications && onOpenEmergencyWizard && (
            <button
              type="button"
              onClick={() => onOpenEmergencyWizard()}
              className="px-3.5 py-2 rounded-xl text-xs font-semibold bg-rose-600 hover:bg-rose-700 text-white transition"
            >
              Doctor Unavailable
            </button>
          )}
          {canManageTemplates && (
            <button
              type="button"
              onClick={() => setSubTab('templates')}
              className={`px-3.5 py-2 rounded-xl text-xs font-semibold transition ${
                subTab === 'templates'
                  ? 'bg-[#304BFF] text-white'
                  : 'border border-[#E6E7EB] bg-white text-[#171923] hover:bg-[#F5F5F0]'
              }`}
            >
              Message Templates
            </button>
          )}
        </div>
      </div>

      {subTab === 'log' && canViewNotifications && (
        <div className="space-y-4">
          <div className="bg-white border border-[#E6E7EB] rounded-2xl p-4 shadow-card flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              onClick={() => setUnreachableOnly((prev) => !prev)}
              className={`px-3 py-1.5 rounded-xl text-xs font-bold border transition ${
                unreachableOnly
                  ? 'bg-rose-600 text-white border-rose-600'
                  : 'bg-rose-50 text-rose-800 border-rose-200 hover:bg-rose-100'
              }`}
            >
              Unreachable (Call Manually)
            </button>
            <select
              value={statusFilter}
              disabled={unreachableOnly}
              onChange={(e) => setStatusFilter(e.target.value)}
              className="border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs bg-white"
            >
              <option value="">All statuses</option>
              <option value="queued">Queued</option>
              <option value="sent">Sent</option>
              <option value="delivered">Delivered</option>
              <option value="failed">Failed</option>
              <option value="unreachable">Unreachable</option>
              <option value="opted_out">Opted Out</option>
              <option value="skipped_billing">Skipped (Billing)</option>
            </select>
            <select
              value={channelFilter}
              onChange={(e) => setChannelFilter(e.target.value)}
              className="border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs bg-white"
            >
              <option value="">All channels</option>
              <option value="whatsapp_session">WhatsApp Session</option>
              <option value="whatsapp_template">WhatsApp Template</option>
              <option value="sms">SMS</option>
              <option value="none">None / Unreachable</option>
            </select>
            <select
              value={eventFilter}
              onChange={(e) => setEventFilter(e.target.value)}
              className="border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs bg-white"
            >
              <option value="">All events</option>
              {Object.entries(EVENT_LABELS).map(([k, lbl]) => (
                <option key={k} value={k}>
                  {lbl}
                </option>
              ))}
            </select>
            <button
              type="button"
              onClick={loadNotifications}
              className="ml-auto px-3 py-1.5 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
            >
              Refresh
            </button>
          </div>

          <div className="bg-white border border-[#E6E7EB] rounded-2xl overflow-x-auto shadow-card">
            <table className="min-w-full text-xs">
              <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB]">
                <tr>
                  <th className="p-3 text-left font-semibold text-[#707582]">Appt</th>
                  <th className="p-3 text-left font-semibold text-[#707582]">Patient</th>
                  <th className="p-3 text-left font-semibold text-[#707582]">Event</th>
                  <th className="p-3 text-left font-semibold text-[#707582]">Channel</th>
                  <th className="p-3 text-left font-semibold text-[#707582]">Status</th>
                  <th className="p-3 text-left font-semibold text-[#707582]">Recipient / Action</th>
                  <th className="p-3 text-left font-semibold text-[#707582]">Time</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#E6E7EB]">
                {loadingLog ? (
                  <tr>
                    <td colSpan={7} className="p-6 text-center text-[#707582]">
                      Loading notifications...
                    </td>
                  </tr>
                ) : notifications.length === 0 ? (
                  <tr>
                    <td colSpan={7} className="p-6 text-center text-[#707582]">
                      No notifications matching the selected filters.
                    </td>
                  </tr>
                ) : (
                  notifications.map((n) => (
                    <tr key={n.id}>
                      <td className="p-3 font-mono text-[#707582]">#{n.appointment_id}</td>
                      <td className="p-3 font-medium text-[#171923]">{n.patient_name || 'Patient'}</td>
                      <td className="p-3">{EVENT_LABELS[n.event_type] || n.event_type}</td>
                      <td className="p-3 font-mono">{n.channel}</td>
                      <td className="p-3">
                        <span
                          className={`inline-flex items-center rounded-full px-2 py-0.5 text-[11px] font-bold ${
                            n.status === 'sent' || n.status === 'delivered'
                              ? 'bg-emerald-100 text-emerald-800'
                              : n.status === 'queued'
                                ? 'bg-blue-100 text-blue-800'
                                : n.status === 'opted_out'
                                  ? 'bg-amber-100 text-amber-800'
                                  : 'bg-rose-100 text-rose-800'
                          }`}
                        >
                          {n.status}
                        </span>
                        {n.opted_out && (
                          <span className="ml-1.5 inline-flex items-center rounded-full bg-amber-50 border border-amber-200 px-2 py-0.5 text-[10px] font-semibold text-amber-900">
                            Opted Out (STOP/ACHA)
                          </span>
                        )}
                      </td>
                      <td className="p-3">
                        {n.status === 'unreachable' && n.contact_phone ? (
                          <a
                            href={`tel:${n.contact_phone}`}
                            className="inline-flex items-center gap-1 rounded-lg bg-rose-50 border border-rose-200 px-2.5 py-1 font-bold text-rose-800 hover:bg-rose-100"
                          >
                            Call {n.contact_phone}
                          </a>
                        ) : (
                          <span className="font-mono text-[#707582]">{n.to_masked || '-'}</span>
                        )}
                      </td>
                      <td className="p-3 text-[#707582]">
                        {n.sent_at
                          ? new Date(n.sent_at).toLocaleString()
                          : n.created_at
                            ? new Date(n.created_at).toLocaleString()
                            : '-'}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {subTab === 'bulk' && canViewNotifications && (
        <BulkNoticePanel
          tenant={tenant}
          doctors={doctors}
          billingSummary={billingSummary}
          onRenewNow={onRenewNow}
        />
      )}

      {subTab === 'templates' && canManageTemplates && (
        <div className="space-y-4">
          {/* Meta WhatsApp Cloud API Connection Card */}
          <div className="bg-white border border-[#E6E7EB] rounded-2xl p-5 shadow-card space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h3 className="text-sm font-bold text-[#171923]">Meta WhatsApp Cloud API Connection</h3>
                <p className="text-xs text-[#707582]">
                  Submit approved UTILITY templates outside the 24-hour session window. Tokens are encrypted at rest and never exposed after saving.
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => setEditingWaConn((prev) => !prev)}
                  className="px-3 py-1.5 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
                >
                  {editingWaConn ? 'Close Credentials' : 'Configure Cloud API'}
                </button>
                <button
                  type="button"
                  disabled={testingWaConn || !waConn.whatsapp_waba_id || !waConn.whatsapp_access_token_configured}
                  onClick={handleTestWaConnection}
                  className="px-3 py-1.5 rounded-xl bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white text-xs font-semibold"
                >
                  {testingWaConn ? 'Testing...' : 'Test connection'}
                </button>
                <button
                  type="button"
                  disabled={refreshingAll}
                  onClick={handleRefreshAllMeta}
                  className="px-3 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] disabled:opacity-50 text-white text-xs font-semibold"
                >
                  {refreshingAll ? 'Refreshing...' : 'Refresh All Statuses'}
                </button>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-4 text-xs text-[#707582]">
              <span>
                WABA ID: <strong className="text-[#171923] font-mono">{waConn.whatsapp_waba_id || 'Not set'}</strong>
              </span>
              <span>
                Phone Number ID:{' '}
                <strong className="text-[#171923] font-mono">{waConn.whatsapp_phone_number_id || 'Optional (Chatwoot preferred)'}</strong>
              </span>
              <span>
                System-User Token:{' '}
                <strong className="text-[#171923] font-mono">
                  {waConn.whatsapp_access_token_configured ? waConn.whatsapp_access_token_masked || 'Configured' : 'Not configured'}
                </strong>
              </span>
            </div>

            {waConnMsg.error && (
              <div className="p-2.5 rounded-xl bg-rose-50 border border-rose-200 text-xs text-rose-800">{waConnMsg.error}</div>
            )}
            {waConnMsg.success && (
              <div className="p-2.5 rounded-xl bg-emerald-50 border border-emerald-200 text-xs text-emerald-800">
                {waConnMsg.success}
              </div>
            )}

            {editingWaConn && (
              <form onSubmit={handleSaveWaConnection} className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-[#E6E7EB]">
                <div>
                  <label className="block text-[11px] font-semibold text-[#707582] mb-1">WABA ID</label>
                  <input
                    type="text"
                    value={waConn.whatsapp_waba_id}
                    onChange={(e) => setWaConn((prev) => ({ ...prev, whatsapp_waba_id: e.target.value }))}
                    placeholder="e.g. 1029384756"
                    className="w-full border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs font-mono"
                  />
                </div>
                <div>
                  <label className="block text-[11px] font-semibold text-[#707582] mb-1">Phone Number ID (Optional)</label>
                  <input
                    type="text"
                    value={waConn.whatsapp_phone_number_id}
                    onChange={(e) => setWaConn((prev) => ({ ...prev, whatsapp_phone_number_id: e.target.value }))}
                    placeholder="e.g. 9876543210"
                    className="w-full border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs font-mono"
                  />
                </div>
                <div>
                  <label className="block text-[11px] font-semibold text-[#707582] mb-1">System-User Access Token</label>
                  <input
                    type="password"
                    value={waConn.whatsapp_access_token}
                    onChange={(e) => setWaConn((prev) => ({ ...prev, whatsapp_access_token: e.target.value }))}
                    placeholder={waConn.whatsapp_access_token_configured ? 'Leave blank to keep existing token' : 'EAAG...'}
                    className="w-full border border-[#E6E7EB] rounded-xl px-3 py-1.5 text-xs font-mono"
                  />
                </div>
                <div className="md:col-span-3 flex justify-end">
                  <button
                    type="submit"
                    disabled={savingWaConn}
                    className="px-4 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] disabled:opacity-50 text-white text-xs font-semibold"
                  >
                    {savingWaConn ? 'Saving...' : 'Save Cloud API Credentials'}
                  </button>
                </div>
              </form>
            )}

            <div className="rounded-xl bg-[#F5F5F0] border border-[#E6E7EB] p-3 text-[11px] text-[#707582]">
              <strong className="text-[#171923]">Approval guide:</strong> Meta template approval usually takes a few minutes to 24 hours. Keep templates strictly{' '}
              <strong className="text-[#171923]">UTILITY</strong> (no promotional words like discount/free/offer, no emojis, and no placeholders right at the start or end). Editing an approved template automatically increments its version (<code className="font-mono">v2</code>, <code className="font-mono">v3</code>) so your live template continues working until approved.
            </div>
          </div>

          {tplMsg.error && (
            <div className="p-3 rounded-xl bg-rose-50 border border-rose-200 text-xs text-rose-800">{tplMsg.error}</div>
          )}
          {tplMsg.success && (
            <div className="p-3 rounded-xl bg-emerald-50 border border-emerald-200 text-xs text-emerald-800">
              {tplMsg.success}
            </div>
          )}

          {editingTpl && (
            <form
              onSubmit={handleSaveTemplate}
              className="bg-white border border-[#304BFF] rounded-2xl p-5 shadow-card space-y-3"
            >
              <div className="flex items-center justify-between">
                <h3 className="text-sm font-bold text-[#171923]">
                  Edit Template: {EVENT_LABELS[editingTpl.event_type] || editingTpl.event_type} ({editingTpl.language.toUpperCase()})
                </h3>
                <button
                  type="button"
                  onClick={() => setEditingTpl(null)}
                  className="text-xs text-[#707582] hover:underline"
                >
                  Cancel
                </button>
              </div>
              <textarea
                rows={3}
                value={tplDraftBody}
                onChange={(e) => setTplDraftBody(e.target.value)}
                className="w-full border border-[#E6E7EB] rounded-xl p-2.5 text-xs font-mono"
              />
              {validationError && <p className="text-xs text-rose-700 font-semibold">{validationError}</p>}
              <div className="rounded-xl bg-[#F5F5F0] border border-[#E6E7EB] p-3 text-xs text-[#171923]">
                <span className="font-bold text-[#707582] block mb-1">Live Preview (no medical reason included):</span>
                {renderSamplePreview(tplDraftBody)}
              </div>
              <div className="flex flex-wrap items-center gap-4 text-xs">
                <label className="inline-flex items-center gap-2 font-medium text-[#171923]">
                  <input
                    type="checkbox"
                    checked={tplDraftEnabled}
                    onChange={(e) => setTplDraftEnabled(e.target.checked)}
                  />
                  Template enabled
                </label>
                {editingTpl.language === 'sw' && (
                  <label className="inline-flex items-center gap-2 font-medium text-[#171923]">
                    <input
                      type="checkbox"
                      checked={tplDraftReviewed}
                      onChange={(e) => setTplDraftReviewed(e.target.checked)}
                    />
                    Reviewed by a native Swahili speaker
                  </label>
                )}
              </div>
              <button
                type="submit"
                disabled={Boolean(validationError)}
                className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] disabled:opacity-50 text-white text-xs font-semibold"
              >
                Save Template
              </button>
            </form>
          )}

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {loadingTemplates ? (
              <div className="text-xs text-[#707582]">Loading templates...</div>
            ) : (
              templates.map((tpl) => {
                const statusNorm = String(tpl.whatsapp_status || 'draft').toUpperCase()
                const isSubmittedOrPending = statusNorm === 'PENDING' || statusNorm === 'SUBMITTED'
                const isApproved = statusNorm === 'APPROVED'
                const canSubmitMeta =
                  tpl.enabled !== false &&
                  !(tpl.language === 'sw' && tpl.needs_native_review) &&
                  !isSubmittedOrPending &&
                  !isApproved
                const guardrailErr = lintTemplateGuardrailsClient(tpl.event_type, tpl.body)
                return (
                  <div key={tpl.id} className="bg-white border border-[#E6E7EB] rounded-2xl p-4 shadow-card space-y-2.5">
                    <div className="flex items-center justify-between gap-2">
                      <div>
                        <div className="text-xs font-bold text-[#171923]">
                          {EVENT_LABELS[tpl.event_type] || tpl.event_type} · {tpl.language.toUpperCase()}
                        </div>
                        <div className="text-[10px] text-[#707582] font-mono">
                          {tpl.whatsapp_template_name ||
                            `booka_${tpl.event_type}_${tpl.language}_v${tpl.template_version || 1}`}
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5">
                        {tpl.needs_native_review && (
                          <span className="rounded-full bg-amber-100 text-amber-900 px-2 py-0.5 text-[10px] font-bold">
                            Needs Native Review
                          </span>
                        )}
                        <span className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${getStatusBadgeClass(tpl.whatsapp_status)}`}>
                          {tpl.whatsapp_status || 'draft'}
                        </span>
                      </div>
                    </div>

                    <p className="text-xs text-[#707582] bg-[#F5F5F0] rounded-xl p-2.5">{tpl.body}</p>
                    {editingTpl?.id !== tpl.id && (
                      <p className="text-[11px] text-[#171923] bg-white border border-dashed border-[#E6E7EB] rounded-xl px-2.5 py-1.5">
                        <span className="font-semibold text-[#707582]">Preview: </span>
                        {renderSamplePreview(tpl.body)}
                      </p>
                    )}

                    {guardrailErr && (
                      <div className="text-[11px] font-semibold text-rose-700 bg-rose-50 border border-rose-200 rounded-lg px-2.5 py-1.5">
                        Variable / Guardrail Check: {guardrailErr}
                      </div>
                    )}

                    {tpl.rejection_reason && (
                      <div className="text-[11px] text-rose-800 bg-rose-50 border border-rose-200 rounded-lg px-2.5 py-1.5">
                        <strong>Meta Rejection Reason:</strong> {tpl.rejection_reason}
                      </div>
                    )}

                    {tpl.category_mismatch && !tpl.category_accepted && (
                      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-amber-900 bg-amber-50 border border-amber-200 rounded-lg px-2.5 py-1.5">
                        <span>
                          Meta reclassified this template as <strong>{tpl.whatsapp_category || 'non-UTILITY'}</strong> (higher per-message cost). Sending is paused until accepted.
                        </span>
                        <button
                          type="button"
                          disabled={busyTplId === tpl.id}
                          onClick={() => handleAcceptCategory(tpl)}
                          className="px-2.5 py-1 rounded-lg bg-amber-700 text-white font-semibold hover:bg-amber-800 disabled:opacity-50"
                        >
                          Accept Category Cost
                        </button>
                      </div>
                    )}

                    <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {tpl.language === 'sw' && tpl.needs_native_review && (
                          <button
                            type="button"
                            disabled={busyTplId === tpl.id}
                            onClick={() => handleReviewSwahili(tpl)}
                            className="px-2.5 py-1 rounded-lg bg-amber-100 hover:bg-amber-200 text-amber-950 text-[11px] font-semibold"
                          >
                            Mark Native Reviewed
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => handleCopyForMetaManager(tpl)}
                          className="px-2.5 py-1 rounded-lg border border-[#E6E7EB] text-[11px] font-semibold text-[#707582] hover:bg-[#F5F5F0]"
                        >
                          Copy for Meta Business Manager
                        </button>
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => {
                            setEditingTpl(tpl)
                            setTplDraftBody(tpl.body || '')
                            setTplDraftEnabled(tpl.enabled !== false)
                            setTplDraftReviewed(!tpl.needs_native_review)
                            setTplMsg({ error: '', success: '' })
                          }}
                          className="px-3 py-1 rounded-lg border border-[#E6E7EB] text-xs font-semibold text-[#304BFF] hover:bg-[#EEF1FF]"
                        >
                          Edit &amp; Preview
                        </button>
                        {tpl.whatsapp_template_id && (
                          <button
                            type="button"
                            disabled={busyTplId === tpl.id}
                            onClick={() => handleRefreshMeta(tpl)}
                            className="px-2.5 py-1 rounded-lg border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0] disabled:opacity-50"
                          >
                            Refresh
                          </button>
                        )}
                        {!isApproved && (
                          <button
                            type="button"
                            disabled={!canSubmitMeta || Boolean(guardrailErr) || busyTplId === tpl.id}
                            onClick={() => handleSubmitMeta(tpl)}
                            className="px-3 py-1 rounded-lg bg-[#304BFF] hover:bg-[#243CE0] disabled:opacity-50 text-white text-xs font-semibold"
                          >
                            {statusNorm === 'REJECTED' || statusNorm === 'PAUSED' || statusNorm === 'DISABLED'
                              ? 'Resubmit'
                              : isSubmittedOrPending
                                ? 'Pending'
                                : 'Submit'}
                          </button>
                        )}
                      </div>
                    </div>
                  </div>
                )
              })
            )}
          </div>
        </div>
      )}
    </div>
  )
}
