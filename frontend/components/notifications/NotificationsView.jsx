"use client"
import { useCallback, useEffect, useMemo, useState } from 'react'
import { clinicApi } from '../../services/clinicApi'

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
      const rows = await clinicApi.listNotificationTemplates(tenant)
      setTemplates(rows)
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
    return validateTemplatePlaceholdersClient(editingTpl.event_type, tplDraftBody)
  }, [editingTpl, tplDraftBody])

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

      {subTab === 'templates' && canManageTemplates && (
        <div className="space-y-4">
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
              templates.map((tpl) => (
                <div key={tpl.id} className="bg-white border border-[#E6E7EB] rounded-2xl p-4 shadow-card space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <div className="text-xs font-bold text-[#171923]">
                      {EVENT_LABELS[tpl.event_type] || tpl.event_type} · {tpl.language.toUpperCase()}
                    </div>
                    <div className="flex items-center gap-1.5">
                      {tpl.needs_native_review && (
                        <span className="rounded-full bg-amber-100 text-amber-900 px-2 py-0.5 text-[10px] font-bold">
                          Needs Native Review
                        </span>
                      )}
                      <span className="rounded-full bg-slate-100 text-slate-700 px-2 py-0.5 text-[10px] font-bold">
                        {tpl.whatsapp_status || 'draft'}
                      </span>
                    </div>
                  </div>
                  <p className="text-xs text-[#707582] bg-[#F5F5F0] rounded-xl p-2.5">{tpl.body}</p>
                  <div className="flex justify-end">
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
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}
    </div>
  )
}
