"use client"
import { useEffect, useState, useCallback } from 'react'
import api from '../lib/api'
import { clinicApi } from '../services/clinicApi'

export default function IntegrationsSettings({ tenant = 'default' }) {
  const [loading, setLoading] = useState(true)
  const [savingSection, setSavingSection] = useState('')
  const [testingChatwoot, setTestingChatwoot] = useState(false)
  const [copied, setCopied] = useState(false)
  const [copiedGlobal, setCopiedGlobal] = useState(false)
  const [msg, setMsg] = useState({ error: '', success: '' })
  const [sectionStatus, setSectionStatus] = useState({})
  const [testResult, setTestResult] = useState(null)

  const [sessions, setSessions] = useState([])
  const [branches, setBranches] = useState([])
  const [newBranch, setNewBranch] = useState({ name: '', address: '', phone: '' })
  const [calSummary, setCalSummary] = useState(null)
  const [gcalBusy, setGcalBusy] = useState('')
  const [regeneratingSecret, setRegeneratingSecret] = useState(false)
  const [copiedSecret, setCopiedSecret] = useState(false)
  const [copiedTokenUrl, setCopiedTokenUrl] = useState(false)
  const [revealedWebhook, setRevealedWebhook] = useState({ secret: '', token: '' })
  const [webhookMeta, setWebhookMeta] = useState({
    configured: false,
    apiTokenMasked: '',
    whatsappConsentMode: 'notice',
    secretMasked: '',
    tokenMasked: '',
    prevExpiresAt: null,
    enforcement: 'enforce',
    notSecured: false,
    unsignedLast24h: 0,
  })

  const [form, setForm] = useState({
    // Provider Profile & Omnichannel AI Preferences
    provider_type: 'clinic',
    whatsapp_number: '',
    address: '',
    phone: '',
    business_hours: 'Mon-Fri 08:00-17:00, Sat 09:00-13:00',
    cancellation_policy: '',
    rescheduling_policy: '',
    ai_receptionist_enabled: true,
    marketplace_enabled: false,
    handoff_keywords: 'human,agent,receptionist,speak to someone',

    // Chatwoot & WhatsApp
    chatwoot_enabled: false,
    chatwoot_base_url: 'https://app.chatwoot.com',
    chatwoot_api_token: '',
    chatwoot_account_id: '',
    chatwoot_inbox_id: '',

    // Google Calendar
    google_calendar_enabled: false,
    gcal_event_detail: 'minimal',
  })
  const [gcalInitialDetail, setGcalInitialDetail] = useState('minimal')
  const [gcalFullAck, setGcalFullAck] = useState(false)

  const [showTokens, setShowTokens] = useState({
    chatwoot: false,
  })

  const fetchSettingsAndMonitorData = useCallback(async () => {
    setLoading(true)
    setMsg({ error: '', success: '' })
    try {
      const [settingsRes, sessRes, branchRes, gcalRes] = await Promise.all([
        api.get(`/t/${tenant}/admin/settings`),
        api.get(`/t/${tenant}/admin/integrations/chatwoot/sessions`).catch(() => ({ data: [] })),
        api.get(`/t/${tenant}/admin/branches`).catch(() => ({ data: [] })),
        clinicApi.getGoogleCalendarSummary(tenant).catch(() => null),
      ])

      const d = settingsRes.data || {}
      setForm({
        provider_type: d.provider_type || 'clinic',
        whatsapp_number: d.whatsapp_number || '',
        address: d.address || '',
        phone: d.phone || '',
        business_hours: d.business_hours || 'Mon-Fri 08:00-17:00, Sat 09:00-13:00',
        cancellation_policy: d.cancellation_policy || '',
        rescheduling_policy: d.rescheduling_policy || '',
        ai_receptionist_enabled: d.ai_receptionist_enabled !== undefined ? Boolean(d.ai_receptionist_enabled) : true,
        marketplace_enabled: Boolean(d.marketplace_enabled),
        handoff_keywords: d.handoff_keywords || 'human,agent,receptionist,speak to someone',

        chatwoot_enabled: Boolean(d.chatwoot_enabled),
        chatwoot_base_url: d.chatwoot_base_url || 'https://app.chatwoot.com',
        chatwoot_api_token: '',
        chatwoot_account_id: d.chatwoot_account_id ? String(d.chatwoot_account_id) : '',
        chatwoot_inbox_id: d.chatwoot_inbox_id ? String(d.chatwoot_inbox_id) : '',

        google_calendar_enabled: Boolean(d.google_calendar_enabled),
        gcal_event_detail: d.gcal_event_detail || 'minimal',
      })
      setGcalInitialDetail(d.gcal_event_detail || 'minimal')
      setGcalFullAck(false)
      setWebhookMeta({
        configured: Boolean(d.chatwoot_webhook_configured),
        apiTokenMasked: d.chatwoot_api_token_masked || '',
        whatsappConsentMode: d.whatsapp_consent_mode || 'notice',
        secretMasked: d.chatwoot_webhook_secret_masked || '',
        tokenMasked: d.chatwoot_webhook_token_masked || '',
        prevExpiresAt: d.chatwoot_webhook_prev_expires_at || null,
        enforcement: d.chatwoot_webhook_enforcement || 'enforce',
        notSecured: Boolean(d.chatwoot_webhook_not_secured),
        unsignedLast24h: Number(d.chatwoot_unsigned_last_24h || 0),
      })
      setSessions(Array.isArray(sessRes.data) ? sessRes.data : [])
      setBranches(Array.isArray(branchRes.data) ? branchRes.data : [])
      setCalSummary(gcalRes)
    } catch (err) {
      setMsg({
        error: err?.response?.data?.message || 'Failed to load integration settings',
        success: '',
      })
    } finally {
      setLoading(false)
    }
  }, [tenant])

  useEffect(() => {
    fetchSettingsAndMonitorData()
  }, [fetchSettingsAndMonitorData])

  const saveSection = async (sectionKey, payload, successText) => {
    setSavingSection(sectionKey)
    setMsg({ error: '', success: '' })
    setSectionStatus((prev) => ({ ...prev, [sectionKey]: { error: '', success: '' } }))

    try {
      const res = await api.patch(`/t/${tenant}/admin/settings`, payload)
      const d = res?.data
      if (d && typeof d === 'object') {
        if ('chatwoot_webhook_configured' in d || 'chatwoot_webhook_not_secured' in d) {
          setWebhookMeta({
            configured: Boolean(d.chatwoot_webhook_configured),
            apiTokenMasked: d.chatwoot_api_token_masked || webhookMeta.apiTokenMasked || '',
            whatsappConsentMode: d.whatsapp_consent_mode || webhookMeta.whatsappConsentMode || 'notice',
            secretMasked: d.chatwoot_webhook_secret_masked || '',
            tokenMasked: d.chatwoot_webhook_token_masked || '',
            prevExpiresAt: d.chatwoot_webhook_prev_expires_at || null,
            enforcement: d.chatwoot_webhook_enforcement || 'enforce',
            notSecured: Boolean(d.chatwoot_webhook_not_secured),
            unsignedLast24h: Number(d.chatwoot_unsigned_last_24h || 0),
          })
        }
        if (d.revealed_chatwoot_webhook_secret || d.revealed_chatwoot_webhook_token) {
          setRevealedWebhook({
            secret: d.revealed_chatwoot_webhook_secret || '',
            token: d.revealed_chatwoot_webhook_token || '',
          })
        }
      }
      setSectionStatus((prev) => ({ ...prev, [sectionKey]: { error: '', success: successText } }))
      setTimeout(() => {
        setSectionStatus((prev) => ({
          ...prev,
          [sectionKey]: { ...(prev[sectionKey] || {}), success: '' },
        }))
      }, 4000)
    } catch (err) {
      setSectionStatus((prev) => ({
        ...prev,
        [sectionKey]: {
          error: err?.response?.data?.message || err?.message || 'Failed to update settings',
          success: '',
        },
      }))
    } finally {
      setSavingSection('')
    }
  }

  const handleSaveChatwoot = () =>
    saveSection(
      'chatwoot',
      {
        whatsapp_number: form.whatsapp_number.trim(),
        chatwoot_enabled: form.chatwoot_enabled,
        chatwoot_base_url: form.chatwoot_base_url.trim(),
        chatwoot_api_token: form.chatwoot_api_token.trim(),
        chatwoot_account_id: form.chatwoot_account_id ? parseInt(form.chatwoot_account_id, 10) : 0,
        chatwoot_inbox_id: form.chatwoot_inbox_id ? parseInt(form.chatwoot_inbox_id, 10) : 0,
      },
      'WhatsApp & Chatwoot settings saved!'
    )

  const handleRegenerateWebhookSecret = async () => {
    setRegeneratingSecret(true)
    setSectionStatus((prev) => ({ ...prev, chatwoot: { error: '', success: '' } }))
    try {
      const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/webhook-secret/regenerate`)
      const d = res?.data || {}
      setWebhookMeta({
        configured: Boolean(d.chatwoot_webhook_configured),
        secretMasked: d.chatwoot_webhook_secret_masked || '',
        tokenMasked: d.chatwoot_webhook_token_masked || '',
        prevExpiresAt: d.chatwoot_webhook_prev_expires_at || null,
        enforcement: d.chatwoot_webhook_enforcement || 'enforce',
        notSecured: Boolean(d.chatwoot_webhook_not_secured),
        unsignedLast24h: Number(d.chatwoot_unsigned_last_24h || 0),
      })
      setRevealedWebhook({
        secret: d.revealed_chatwoot_webhook_secret || '',
        token: d.revealed_chatwoot_webhook_token || '',
      })
      setSectionStatus((prev) => ({
        ...prev,
        chatwoot: { error: '', success: 'New webhook secret generated! Previous secret remains valid for 24 hours.' },
      }))
    } catch (err) {
      setSectionStatus((prev) => ({
        ...prev,
        chatwoot: {
          error: err?.response?.data?.message || 'Failed to regenerate webhook secret',
          success: '',
        },
      }))
    } finally {
      setRegeneratingSecret(false)
    }
  }

  const handleSaveReceptionist = () =>
    saveSection(
      'receptionist',
      {
        provider_type: form.provider_type,
        phone: form.phone.trim(),
        address: form.address.trim(),
        business_hours: form.business_hours.trim(),
        cancellation_policy: form.cancellation_policy.trim(),
        rescheduling_policy: form.rescheduling_policy.trim(),
        ai_receptionist_enabled: form.ai_receptionist_enabled,
        marketplace_enabled: form.marketplace_enabled,
        handoff_keywords: form.handoff_keywords.trim(),
      },
      'AI Receptionist & provider details saved!'
    )

  const handleSaveCalendar = () => {
    if (form.gcal_event_detail === 'full' && gcalInitialDetail !== 'full' && !gcalFullAck) {
      setSectionStatus((prev) => ({
        ...prev,
        calendar: {
          error: 'Please check the privacy acknowledgement before enabling Full event details.',
          success: '',
        },
      }))
      return
    }
    const payload = {
      google_calendar_enabled: form.google_calendar_enabled,
    }
    if (form.gcal_event_detail !== gcalInitialDetail) {
      payload.gcal_event_detail = form.gcal_event_detail
      if (form.gcal_event_detail === 'full') {
        payload.gcal_full_detail_acknowledged = gcalFullAck || gcalInitialDetail === 'full'
      }
    }
    return saveSection('calendar', payload, 'Google Calendar sync settings saved!')
  }

  const handleTestChatwoot = async () => {
    setTestingChatwoot(true)
    setTestResult(null)
    try {
      const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/test`)
      setTestResult({ ok: true, data: res.data })
    } catch (err) {
      setTestResult({
        ok: false,
        error: err?.response?.data?.message || 'Connection failed. Ensure settings are saved first.',
      })
    } finally {
      setTestingChatwoot(false)
    }
  }

  const handleResumeAI = async (sessionID) => {
    try {
      await api.post(`/t/${tenant}/admin/integrations/chatwoot/sessions/${sessionID}/resume-ai`)
      fetchSettingsAndMonitorData()
    } catch (err) {
      setMsg({ error: 'Failed to resume AI session', success: '' })
    }
  }

  const handleAddBranch = async () => {
    if (!newBranch.name.trim()) return
    try {
      await api.post(`/t/${tenant}/admin/branches`, newBranch)
      setNewBranch({ name: '', address: '', phone: '' })
      fetchSettingsAndMonitorData()
    } catch (err) {
      setMsg({ error: err?.response?.data?.message || 'Failed to add branch', success: '' })
    }
  }

  const handleDeleteBranch = async (id) => {
    try {
      await api.delete(`/t/${tenant}/admin/branches/${id}`)
      fetchSettingsAndMonitorData()
    } catch (err) {
      setMsg({ error: 'Failed to delete branch', success: '' })
    }
  }

  const handleConnectGoogleCalendar = async (mode = 'clinic', doctorId = null) => {
    setGcalBusy(`${mode}:${doctorId || 'clinic'}`)
    setMsg({ error: '', success: '' })
    try {
      const returnTo = typeof window !== 'undefined' ? window.location.pathname : `/t/${tenant}/admin/dashboard`
      const data = await clinicApi.startClinicGoogleCalendarConnect(tenant, { mode, doctorId, returnTo })
      if (data?.auth_url && typeof window !== 'undefined') {
        window.location.href = data.auth_url
      }
    } catch (err) {
      setMsg({
        error: err?.response?.data?.message || 'Unable to start Google Calendar SSO. Ensure GOOGLE_CLIENT_ID is configured on the server.',
        success: '',
      })
    } finally {
      setGcalBusy('')
    }
  }

  const handleDisconnectGoogleCalendar = async (doctorId = null) => {
    setGcalBusy(`disconnect:${doctorId || 'clinic'}`)
    setMsg({ error: '', success: '' })
    try {
      await clinicApi.disconnectAdminGoogleCalendar(tenant, doctorId)
      setMsg({ error: '', success: doctorId ? 'Doctor calendar disconnected.' : 'Clinic calendar disconnected.' })
      await fetchSettingsAndMonitorData()
    } catch (err) {
      setMsg({ error: err?.response?.data?.message || 'Failed to disconnect calendar', success: '' })
    } finally {
      setGcalBusy('')
    }
  }

  // Derive webhook URLs for Chatwoot
  const apiBase =
    process.env.NEXT_PUBLIC_API_URL ||
    (typeof window !== 'undefined' ? `${window.location.protocol}//${window.location.host}` : '')
  const cleanBase = apiBase.replace(/\/+$/, '')
  const webhookUrl = `${cleanBase}/t/${tenant}/webhooks/chatwoot`
  const globalWebhookUrl = `${cleanBase}/webhooks/chatwoot`

  const handleCopy = (val, isGlobal = false) => {
    if (typeof navigator !== 'undefined' && navigator.clipboard) {
      navigator.clipboard.writeText(val)
      if (isGlobal) {
        setCopiedGlobal(true)
        setTimeout(() => setCopiedGlobal(false), 2000)
      } else {
        setCopied(true)
        setTimeout(() => setCopied(false), 2000)
      }
    }
  }

  if (loading) {
    return (
      <div className="bg-white border rounded-xl p-8 text-center text-gray-500 shadow-sm">
        <div className="inline-block animate-spin rounded-full h-8 w-8 border-b-2 border-blue-600 mb-2"></div>
        <p className="text-sm">Loading integration settings...</p>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="bg-white border rounded-xl p-6 shadow-sm">
        <h1 className="text-xl font-bold text-gray-900">Omnichannel Integrations &amp; Provider Configuration</h1>
        <p className="text-sm text-gray-500 mt-1">
          Configure your WhatsApp Business inbox via Chatwoot, AI receptionist rules, Google Calendar sync, and hospital branches. Each integration saves independently.
        </p>
      </div>

      {msg.error && (
        <div className="p-4 bg-red-50 border border-red-200 text-red-700 text-sm rounded-xl">
          {msg.error}
        </div>
      )}
      {msg.success && (
        <div className="p-4 bg-emerald-50 border border-emerald-200 text-emerald-800 text-sm rounded-xl">
          {msg.success}
        </div>
      )}

      <div className="space-y-6">
        {/* SECTION 1: WHATSAPP VIA CHATWOOT */}
        <div className="bg-white border rounded-xl p-6 shadow-sm space-y-5">
          <div className="flex items-center justify-between border-b pb-4">
            <div className="flex items-center gap-3">
              <div className="w-10 h-10 rounded-xl bg-emerald-100 text-emerald-700 flex items-center justify-center font-bold text-lg">
                💬
              </div>
              <div>
                <h2 className="text-base font-bold text-gray-900">WhatsApp Omnichannel (via Chatwoot)</h2>
                <p className="text-xs text-gray-500">
                  Map your dedicated WhatsApp Business inbox to this healthcare provider for isolated multi-tenant bookings.
                </p>
              </div>
            </div>
            <label className="relative inline-flex items-center cursor-pointer">
              <input
                type="checkbox"
                checked={form.chatwoot_enabled}
                onChange={(e) => setForm({ ...form, chatwoot_enabled: e.target.checked })}
                className="sr-only peer"
              />
              <div className="w-11 h-6 bg-gray-200 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-5 after:w-5 after:transition-all peer-checked:bg-emerald-600"></div>
            </label>
          </div>

          <div className="space-y-4">
            {/* Webhook URL Helper */}
            <div className="bg-slate-50 border rounded-xl p-4 space-y-3">
              <div>
                <label className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1">
                  Provider Webhook URL (Dedicated Tenant Endpoint)
                </label>
                <div className="flex gap-2">
                  <input
                    type="text"
                    readOnly
                    value={webhookUrl}
                    className="flex-1 border rounded-lg px-3 py-2 text-xs font-mono bg-white text-slate-800"
                  />
                  <button
                    type="button"
                    onClick={() => handleCopy(webhookUrl, false)}
                    className="px-3 py-2 bg-slate-200 hover:bg-slate-300 text-slate-800 text-xs font-medium rounded-lg transition"
                  >
                    {copied ? 'Copied! ✓' : 'Copy'}
                  </button>
                </div>
              </div>

              <div>
                <label className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1">
                  Global Inbox Router Webhook URL (Routes Multiple Providers by Inbox ID)
                </label>
                <div className="flex gap-2">
                  <input
                    type="text"
                    readOnly
                    value={globalWebhookUrl}
                    className="flex-1 border rounded-lg px-3 py-2 text-xs font-mono bg-white text-slate-800"
                  />
                  <button
                    type="button"
                    onClick={() => handleCopy(globalWebhookUrl, true)}
                    className="px-3 py-2 bg-slate-200 hover:bg-slate-300 text-slate-800 text-xs font-medium rounded-lg transition"
                  >
                    {copiedGlobal ? 'Copied! ✓' : 'Copy'}
                  </button>
                </div>
              </div>

              <p className="text-[11px] text-slate-500">
                Subscribe Chatwoot webhooks to <code>message_created</code> and <code>conversation_status_changed</code>.
              </p>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-semibold text-gray-700 mb-1">
                  Chatwoot Base URL
                </label>
                <input
                  type="url"
                  placeholder="https://app.chatwoot.com"
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  value={form.chatwoot_base_url}
                  onChange={(e) => setForm({ ...form, chatwoot_base_url: e.target.value })}
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-gray-700 mb-1">
                  WhatsApp Business Number
                </label>
                <input
                  type="text"
                  placeholder="e.g. +254712345678"
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  value={form.whatsapp_number}
                  onChange={(e) => setForm({ ...form, whatsapp_number: e.target.value })}
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-gray-700 mb-1">
                  Chatwoot Account ID
                </label>
                <input
                  type="number"
                  placeholder="e.g. 1"
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  value={form.chatwoot_account_id}
                  onChange={(e) => setForm({ ...form, chatwoot_account_id: e.target.value })}
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-gray-700 mb-1">
                  Mapped WhatsApp Inbox ID
                </label>
                <input
                  type="number"
                  placeholder="e.g. 1"
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  value={form.chatwoot_inbox_id}
                  onChange={(e) => setForm({ ...form, chatwoot_inbox_id: e.target.value })}
                />
              </div>

              <div>
                <div className="flex justify-between items-center mb-1">
                  <label className="text-xs font-semibold text-gray-700">API Access Token</label>
                  <button
                    type="button"
                    onClick={() => setShowTokens((s) => ({ ...s, chatwoot: !s.chatwoot }))}
                    className="text-[11px] text-blue-600 hover:underline"
                  >
                    {showTokens.chatwoot ? 'Hide' : 'Show'}
                  </button>
                </div>
                <input
                  type={showTokens.chatwoot ? 'text' : 'password'}
                  placeholder={
                    webhookMeta.apiTokenMasked
                      ? `Configured (${webhookMeta.apiTokenMasked}) — enter new token to replace`
                      : 'Paste Chatwoot User / Bot Token'
                  }
                  className="w-full border rounded-lg p-2.5 text-sm font-mono bg-white"
                  value={form.chatwoot_api_token}
                  onChange={(e) => setForm({ ...form, chatwoot_api_token: e.target.value })}
                />
              </div>

              <div className="flex flex-col justify-between rounded-lg border border-slate-200 bg-slate-50 p-3 space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <div className="text-xs font-semibold text-gray-800">Webhook Security Secret</div>
                    <div className="text-[11px] text-slate-600">
                      {webhookMeta.configured
                        ? `Active (${webhookMeta.secretMasked || 'configured'}) · Mode: ${webhookMeta.enforcement}`
                        : 'Auto-generated (32 random bytes) when WhatsApp is saved.'}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={handleRegenerateWebhookSecret}
                    disabled={regeneratingSecret}
                    className="px-3 py-1.5 rounded-lg border border-slate-300 bg-white hover:bg-slate-100 text-xs font-semibold text-slate-800 disabled:opacity-60"
                  >
                    {regeneratingSecret ? 'Rotating...' : webhookMeta.configured ? 'Regenerate Secret' : 'Generate Secret'}
                  </button>
                </div>
                {webhookMeta.prevExpiresAt && (
                  <div className="text-[11px] text-amber-800 bg-amber-50 border border-amber-200 rounded px-2 py-1">
                    Rotation overlap active: previous secret remains valid until {new Date(webhookMeta.prevExpiresAt).toLocaleString()}.
                  </div>
                )}
              </div>
            </div>

            {webhookMeta.notSecured && (
              <div
                role="alert"
                className="rounded-xl border border-amber-300 bg-amber-50 p-3.5 text-xs text-amber-950 space-y-1"
              >
                <div className="font-bold">WhatsApp webhook not secured</div>
                <p>
                  {webhookMeta.unsignedLast24h > 0
                    ? `Received ${webhookMeta.unsignedLast24h} unsigned webhook request(s) in the last 24 hours. Copy your webhook secret into Chatwoot (or use the tokenized webhook URL) before strict enforcement.`
                    : 'Generate and paste your Chatwoot webhook secret into Chatwoot to sign incoming webhooks.'}
                </p>
              </div>
            )}

            <div className="rounded-xl border border-slate-200 bg-slate-50 p-3.5 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="text-xs font-semibold text-gray-800">WhatsApp Consent Mode</div>
                <p className="text-[11px] text-slate-600">
                  Notice (default) includes the privacy link in the first reply; Explicit requires patients to reply YES before booking.
                </p>
              </div>
              <select
                aria-label="WhatsApp Consent Mode"
                value={webhookMeta.whatsappConsentMode || 'notice'}
                onChange={(e) => {
                  const nextMode = e.target.value
                  setWebhookMeta((prev) => ({ ...prev, whatsappConsentMode: nextMode }))
                  saveSection('chatwoot', { whatsapp_consent_mode: nextMode }, 'WhatsApp consent mode updated!')
                }}
                className="border rounded-lg px-3 py-1.5 text-xs bg-white font-medium text-slate-800"
              >
                <option value="notice">Notice on first reply (default)</option>
                <option value="explicit">Explicit YES before scheduling</option>
              </select>
            </div>

            {(revealedWebhook.secret || revealedWebhook.token) && (
              <div className="rounded-xl border border-emerald-300 bg-emerald-50 p-4 space-y-3 text-xs text-emerald-950">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-bold">
                    Copy your webhook credentials now — they will not be shown again
                  </span>
                  <button
                    type="button"
                    onClick={() => setRevealedWebhook({ secret: '', token: '' })}
                    className="text-[11px] font-semibold underline"
                  >
                    Dismiss
                  </button>
                </div>

                {revealedWebhook.secret && (
                  <div className="space-y-1">
                    <div className="font-semibold">
                      1. Primary (HMAC Signature — paste into Chatwoot Webhook Secret):
                    </div>
                    <div className="flex gap-2">
                      <input
                        type="text"
                        readOnly
                        value={revealedWebhook.secret}
                        className="flex-1 border border-emerald-300 rounded-lg px-2.5 py-1.5 font-mono bg-white text-slate-900"
                      />
                      <button
                        type="button"
                        onClick={() => {
                          if (typeof navigator !== 'undefined' && navigator.clipboard) {
                            navigator.clipboard.writeText(revealedWebhook.secret)
                          }
                          setCopiedSecret(true)
                          setTimeout(() => setCopiedSecret(false), 2000)
                        }}
                        className="px-3 py-1.5 rounded-lg bg-emerald-700 text-white font-semibold"
                      >
                        {copiedSecret ? 'Copied!' : 'Copy Secret'}
                      </button>
                    </div>
                  </div>
                )}

                {revealedWebhook.token && (
                  <div className="space-y-1">
                    <div className="font-semibold">
                      2. Fallback URL (only if your Chatwoot version cannot sign webhooks):
                    </div>
                    <div className="flex gap-2">
                      <input
                        type="text"
                        readOnly
                        value={`${webhookUrl}/${revealedWebhook.token}`}
                        className="flex-1 border border-emerald-300 rounded-lg px-2.5 py-1.5 font-mono bg-white text-slate-900"
                      />
                      <button
                        type="button"
                        onClick={() => {
                          if (typeof navigator !== 'undefined' && navigator.clipboard) {
                            navigator.clipboard.writeText(`${webhookUrl}/${revealedWebhook.token}`)
                          }
                          setCopiedTokenUrl(true)
                          setTimeout(() => setCopiedTokenUrl(false), 2000)
                        }}
                        className="px-3 py-1.5 rounded-lg bg-slate-800 text-white font-semibold"
                      >
                        {copiedTokenUrl ? 'Copied!' : 'Copy Token URL'}
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* Test Connectivity & Save WhatsApp/Chatwoot */}
            <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t">
              <div className="flex flex-wrap items-center gap-3">
                <button
                  type="button"
                  onClick={handleTestChatwoot}
                  disabled={testingChatwoot}
                  className="px-4 py-2 bg-emerald-50 hover:bg-emerald-100 text-emerald-800 border border-emerald-200 rounded-lg text-xs font-semibold transition"
                >
                  {testingChatwoot ? 'Testing Connectivity...' : '🔌 Test Chatwoot & Inbox Connection'}
                </button>
                {testResult && (
                  <span className={`text-xs font-medium ${testResult.ok ? 'text-emerald-700' : 'text-red-600'}`}>
                    {testResult.ok
                      ? `Connected! Account #${testResult.data.account_id} · Inbox Verified: ${
                          testResult.data.inbox_verified ? `Yes (${testResult.data.matched_inbox_name})` : 'No matching inbox found'
                        }`
                      : testResult.error}
                  </span>
                )}
              </div>

              <div className="flex items-center gap-3">
                {sectionStatus.chatwoot?.error && (
                  <span className="text-xs font-medium text-red-600">{sectionStatus.chatwoot.error}</span>
                )}
                {sectionStatus.chatwoot?.success && (
                  <span className="text-xs font-medium text-emerald-700">{sectionStatus.chatwoot.success}</span>
                )}
                <button
                  type="button"
                  onClick={handleSaveChatwoot}
                  disabled={savingSection === 'chatwoot'}
                  className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-xs font-semibold transition shadow-sm disabled:opacity-60"
                >
                  {savingSection === 'chatwoot' ? 'Saving...' : 'Save WhatsApp & Chatwoot'}
                </button>
              </div>
            </div>
          </div>
        </div>

        {/* SECTION 2: AI RECEPTIONIST & PROVIDER PROFILE */}
        <div className="bg-white border rounded-xl p-6 shadow-sm space-y-5">
          <div className="border-b pb-4">
            <h2 className="text-base font-bold text-gray-900">AI Receptionist &amp; Provider Details</h2>
            <p className="text-xs text-gray-500">
              Control AI behavior, hospital address, business hours, policies, and marketplace search visibility.
            </p>
          </div>

          <div className="flex flex-wrap gap-6 bg-slate-50 p-4 rounded-xl border">
            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.ai_receptionist_enabled}
                onChange={(e) => setForm({ ...form, ai_receptionist_enabled: e.target.checked })}
                className="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              <div>
                <span className="text-sm font-semibold text-gray-900 block">Enable AI Receptionist</span>
                <span className="text-[11px] text-gray-500">Auto-handle incoming WhatsApp appointment requests</span>
              </div>
            </label>

            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.marketplace_enabled}
                onChange={(e) => setForm({ ...form, marketplace_enabled: e.target.checked })}
                className="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              <div>
                <span className="text-sm font-semibold text-gray-900 block">Marketplace Cross-Hospital Search</span>
                <span className="text-[11px] text-gray-500">Allow participating provider discovery &amp; cross-referrals</span>
              </div>
            </label>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div>
              <label className="block text-xs font-semibold text-gray-700 mb-1">Provider Type</label>
              <select
                className="w-full border rounded-lg p-2.5 text-sm bg-white"
                value={form.provider_type}
                onChange={(e) => setForm({ ...form, provider_type: e.target.value })}
              >
                <option value="clinic">Outpatient Clinic</option>
                <option value="hospital">Hospital</option>
                <option value="medical_center">Medical Centre</option>
                <option value="specialist_practice">Specialist Practice</option>
              </select>
            </div>

            <div>
              <label className="block text-xs font-semibold text-gray-700 mb-1">Main Phone Line</label>
              <input
                type="text"
                placeholder="+254..."
                className="w-full border rounded-lg p-2.5 text-sm bg-white"
                value={form.phone}
                onChange={(e) => setForm({ ...form, phone: e.target.value })}
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-gray-700 mb-1">Physical Address &amp; Directions</label>
              <input
                type="text"
                placeholder="e.g. 3rd Ngong Ave, Nairobi"
                className="w-full border rounded-lg p-2.5 text-sm bg-white"
                value={form.address}
                onChange={(e) => setForm({ ...form, address: e.target.value })}
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-gray-700 mb-1">Operating / Business Hours</label>
              <input
                type="text"
                placeholder="Mon-Fri 08:00-18:00, Sat 09:00-13:00"
                className="w-full border rounded-lg p-2.5 text-sm bg-white"
                value={form.business_hours}
                onChange={(e) => setForm({ ...form, business_hours: e.target.value })}
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-gray-700 mb-1">Cancellation Policy</label>
              <input
                type="text"
                placeholder="e.g. Free cancellation up to 4 hours prior"
                className="w-full border rounded-lg p-2.5 text-sm bg-white"
                value={form.cancellation_policy}
                onChange={(e) => setForm({ ...form, cancellation_policy: e.target.value })}
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-gray-700 mb-1">Human Handover Keywords</label>
              <input
                type="text"
                placeholder="human,agent,receptionist,speak to someone"
                className="w-full border rounded-lg p-2.5 text-sm bg-white"
                value={form.handoff_keywords}
                onChange={(e) => setForm({ ...form, handoff_keywords: e.target.value })}
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-end gap-3 pt-2 border-t">
            {sectionStatus.receptionist?.error && (
              <span className="text-xs font-medium text-red-600">{sectionStatus.receptionist.error}</span>
            )}
            {sectionStatus.receptionist?.success && (
              <span className="text-xs font-medium text-emerald-700">{sectionStatus.receptionist.success}</span>
            )}
            <button
              type="button"
              onClick={handleSaveReceptionist}
              disabled={savingSection === 'receptionist'}
              className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-xs font-semibold transition shadow-sm disabled:opacity-60"
            >
              {savingSection === 'receptionist' ? 'Saving...' : 'Save AI Receptionist & Details'}
            </button>
          </div>
        </div>

        {/* SECTION 3: GOOGLE CALENDAR 2-WAY SYNC */}
        <div className="bg-white border rounded-xl p-6 shadow-sm space-y-5">
          <div className="flex items-center justify-between border-b pb-4">
            <div className="flex items-center gap-3">
              <div className="w-10 h-10 rounded-xl bg-blue-100 text-blue-700 flex items-center justify-center font-bold text-lg">
                📅
              </div>
              <div>
                <h2 className="text-base font-bold text-gray-900">Google Calendar Two-Way Sync (Clinic &amp; Individual)</h2>
                <p className="text-xs text-gray-500">
                  Sync confirmed appointments to both the clinic calendar and each doctor&apos;s individual Google Calendar.
                </p>
              </div>
            </div>
            <label className="relative inline-flex items-center cursor-pointer">
              <input
                type="checkbox"
                checked={form.google_calendar_enabled}
                onChange={(e) => setForm({ ...form, google_calendar_enabled: e.target.checked })}
                className="sr-only peer"
              />
              <div className="w-11 h-6 bg-gray-200 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-5 after:w-5 after:transition-all peer-checked:bg-blue-600"></div>
            </label>
          </div>

          {/* 1-Click Clinic Google SSO Card */}
          <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/70 p-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="text-xs font-bold text-[#171923]">
                Clinic Master Calendar SSO
              </div>
              <div className="text-[11px] text-[#707582] mt-0.5">
                {calSummary?.clinic?.connected
                  ? `Connected${calSummary.clinic.connected_email ? ` (${calSummary.clinic.connected_email})` : ''} • Calendar: ${calSummary.clinic.calendar_id || 'primary'}`
                  : 'Connect your clinic Google account with 1 click so all bookings appear on the shared clinic calendar.'}
              </div>
            </div>
            <div className="flex items-center gap-2">
              {calSummary?.clinic?.connected && (
                <button
                  type="button"
                  disabled={Boolean(gcalBusy)}
                  onClick={() => handleDisconnectGoogleCalendar(null)}
                  className="px-3 py-2 rounded-xl border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] text-xs font-semibold text-[#171923]"
                >
                  Disconnect
                </button>
              )}
              <button
                type="button"
                disabled={Boolean(gcalBusy)}
                onClick={() => handleConnectGoogleCalendar('clinic', null)}
                className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold shadow-sm transition disabled:opacity-60"
              >
                {calSummary?.clinic?.connected ? 'Reconnect Clinic Google SSO' : 'Connect Clinic Calendar (Google SSO)'}
              </button>
            </div>
          </div>

          {/* Authorized Redirect URI Helper for Google Cloud Console */}
          <div className="rounded-xl border border-[#E6E7EB] bg-slate-50 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-[11px]">
            <div className="min-w-0">
              <span className="font-bold text-[#171923]">Google OAuth Authorized Redirect URI: </span>
              <code className="font-mono text-slate-700 break-all">
                {calSummary?.redirect_uri || `${cleanBase}/auth/google-calendar/callback`}
              </code>
            </div>
            <button
              type="button"
              onClick={() => handleCopy(calSummary?.redirect_uri || `${cleanBase}/auth/google-calendar/callback`, false)}
              className="px-2.5 py-1 rounded-lg border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] font-semibold text-[#171923] shrink-0"
            >
              Copy Redirect URI
            </button>
          </div>

          {/* Individual Doctor Calendars & Access */}
          {Array.isArray(calSummary?.doctors) && calSummary.doctors.length > 0 && (
            <div className="pt-4 border-t border-[#E6E7EB] space-y-3" data-testid="individual-calendars-section">
              <div>
                <h3 className="text-xs font-bold uppercase tracking-wide text-[#171923]">
                  Individual Doctor Calendars (Dual Sync with Clinic Calendar)
                </h3>
                <p className="text-[11px] text-[#707582]">
                  Connect each doctor&apos;s individual Google Calendar here (or let them connect via SSO in their own onboarding) so bookings sync to both their personal calendar and the clinic calendar.
                </p>
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
                {calSummary.doctors.map((doc) => (
                  <div
                    key={doc.doctor_id}
                    className="rounded-xl border border-[#E6E7EB] bg-white p-3 flex items-center justify-between gap-2"
                  >
                    <div className="min-w-0">
                      <div className="text-xs font-bold text-[#171923] truncate">{doc.name}</div>
                      <div className="text-[11px] text-[#707582] truncate">
                        {doc.connected
                          ? `Connected: ${doc.connected_email || doc.calendar_id}`
                          : 'Not connected yet'}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      {doc.connected && (
                        <button
                          type="button"
                          disabled={Boolean(gcalBusy)}
                          onClick={() => handleDisconnectGoogleCalendar(doc.doctor_id)}
                          className="px-2.5 py-1.5 rounded-lg border border-[#E6E7EB] text-[11px] font-semibold text-[#707582] hover:bg-[#F5F5F0]"
                        >
                          Disconnect
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={Boolean(gcalBusy)}
                        onClick={() => handleConnectGoogleCalendar('doctor', doc.doctor_id)}
                        className="px-2.5 py-1.5 rounded-lg bg-[#EEF1FF] hover:bg-[#DCE3FF] text-[#304BFF] text-[11px] font-semibold"
                      >
                        {doc.connected ? 'Reconnect' : 'Connect Google SSO'}
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
          {/* Event Detail Privacy Level (Part 4.2) */}
          <div className="pt-4 border-t border-[#E6E7EB] space-y-2.5">
            <div>
              <label className="block text-xs font-bold text-[#171923]" htmlFor="gcal-event-detail-select">
                Google Calendar Event Detail Level
              </label>
              <p className="text-[11px] text-[#707582] mt-0.5">
                <strong>Minimal</strong> is the default to prevent exposing patient names, phone numbers, and visit reasons to anyone with shared calendar access.
              </p>
            </div>
            <select
              id="gcal-event-detail-select"
              value={form.gcal_event_detail}
              onChange={(e) => setForm({ ...form, gcal_event_detail: e.target.value })}
              className="w-full md:w-80 border border-[#E6E7EB] rounded-lg p-2 text-xs bg-white"
            >
              <option value="minimal">Minimal (Appointment #ID + dashboard link only — recommended)</option>
              <option value="initials">Initials (Appt #ID + patient initials + doctor name)</option>
              <option value="full">Full (Patient name, phone, and visit reason)</option>
            </select>

            {form.gcal_event_detail === 'full' && gcalInitialDetail !== 'full' && (
              <label className="flex items-start gap-2 rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs text-amber-950 cursor-pointer">
                <input
                  type="checkbox"
                  checked={gcalFullAck}
                  onChange={(e) => setGcalFullAck(e.target.checked)}
                  className="mt-0.5 rounded border-amber-400"
                />
                <span>
                  I acknowledge that <strong>Full</strong> mode writes patient names, phone numbers, and visit reasons into Google Calendar event descriptions, which may be visible to anyone with access to the shared calendar.
                </span>
              </label>
            )}
          </div>

          <div className="flex flex-wrap items-center justify-end gap-3 pt-2 border-t">
            {sectionStatus.calendar?.error && (
              <span className="text-xs font-medium text-red-600">{sectionStatus.calendar.error}</span>
            )}
            {sectionStatus.calendar?.success && (
              <span className="text-xs font-medium text-emerald-700">{sectionStatus.calendar.success}</span>
            )}
            <button
              type="button"
              onClick={handleSaveCalendar}
              disabled={savingSection === 'calendar'}
              className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-xs font-semibold transition shadow-sm disabled:opacity-60"
            >
              {savingSection === 'calendar' ? 'Saving...' : 'Save Calendar Sync'}
            </button>
          </div>
        </div>
      </div>

      {/* HOSPITAL BRANCHES / LOCATIONS */}
      <div className="bg-white border rounded-xl p-6 shadow-sm space-y-4">
        <div className="border-b pb-3">
          <h2 className="text-base font-bold text-gray-900">Hospital Branches &amp; Locations</h2>
          <p className="text-xs text-gray-500">Add clinic branches so WhatsApp patients can filter doctors and get directions.</p>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <input
            type="text"
            placeholder="Branch Name (e.g. Westlands)"
            className="border rounded-lg p-2 text-sm"
            value={newBranch.name}
            onChange={(e) => setNewBranch({ ...newBranch, name: e.target.value })}
          />
          <input
            type="text"
            placeholder="Address"
            className="border rounded-lg p-2 text-sm"
            value={newBranch.address}
            onChange={(e) => setNewBranch({ ...newBranch, address: e.target.value })}
          />
          <input
            type="text"
            placeholder="Branch Phone"
            className="border rounded-lg p-2 text-sm"
            value={newBranch.phone}
            onChange={(e) => setNewBranch({ ...newBranch, phone: e.target.value })}
          />
          <button
            type="button"
            onClick={handleAddBranch}
            className="bg-slate-800 hover:bg-slate-900 text-white rounded-lg text-xs font-semibold px-4 py-2 transition"
          >
            + Add Branch
          </button>
        </div>
        {branches.length > 0 && (
          <div className="divide-y border rounded-lg">
            {branches.map((b) => (
              <div key={b.id} className="p-3 flex items-center justify-between text-xs">
                <div>
                  <span className="font-bold text-gray-900">{b.name}</span>
                  {b.address && <span className="text-gray-500 ml-2">· {b.address}</span>}
                  {b.phone && <span className="text-gray-500 ml-2">· {b.phone}</span>}
                </div>
                <button
                  type="button"
                  onClick={() => handleDeleteBranch(b.id)}
                  className="text-rose-600 hover:underline font-medium"
                >
                  Remove
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* LIVE WHATSAPP SESSIONS & HANDOVER MONITOR */}
      <div className="bg-white border rounded-xl p-6 shadow-sm space-y-4">
        <div className="flex items-center justify-between border-b pb-3">
          <div>
            <h2 className="text-base font-bold text-gray-900">WhatsApp Conversation Sessions Monitor</h2>
            <p className="text-xs text-gray-500">Persistent AI conversations and human takeover status.</p>
          </div>
          <button
            type="button"
            onClick={fetchSettingsAndMonitorData}
            className="text-xs text-blue-600 hover:underline font-medium"
          >
            Refresh
          </button>
        </div>

        {sessions.length === 0 ? (
          <p className="text-xs text-gray-500 text-center py-6">No WhatsApp conversations recorded yet.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b text-gray-500 uppercase">
                  <th className="py-2 px-3">Patient</th>
                  <th className="py-2 px-3">Conv ID</th>
                  <th className="py-2 px-3">Workflow State</th>
                  <th className="py-2 px-3">Status</th>
                  <th className="py-2 px-3 text-right">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {sessions.map((s) => (
                  <tr key={s.id} className="hover:bg-slate-50">
                    <td className="py-2.5 px-3">
                      <div className="font-semibold text-gray-900">{s.patient_name || 'Unknown'}</div>
                      <div className="text-gray-500">{s.patient_phone}</div>
                    </td>
                    <td className="py-2.5 px-3 font-mono text-gray-700">#{s.chatwoot_conversation_id}</td>
                    <td className="py-2.5 px-3">{s.workflow_state || 'initial'}</td>
                    <td className="py-2.5 px-3">
                      {s.human_handover ? (
                        <span className="px-2 py-0.5 rounded-full bg-amber-100 text-amber-800 font-semibold">
                          Human Takeover
                        </span>
                      ) : (
                        <span className="px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-800 font-semibold">
                          AI Active
                        </span>
                      )}
                    </td>
                    <td className="py-2.5 px-3 text-right">
                      {s.human_handover && (
                        <button
                          type="button"
                          onClick={() => handleResumeAI(s.session_id)}
                          className="text-blue-600 hover:underline font-semibold"
                        >
                          Resume AI Bot
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  )
}
