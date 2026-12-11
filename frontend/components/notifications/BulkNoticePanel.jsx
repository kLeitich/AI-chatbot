"use client"
import { useCallback, useEffect, useState } from 'react'
import { clinicApi } from '../../services/clinicApi'
import { BillingWarningBanner } from '../billing/BillingWarningLadderModal'

export default function BulkNoticePanel({
  tenant = 'default',
  doctors = [],
  billingSummary = null,
  onRenewNow,
}) {
  const [fromDate, setFromDate] = useState('')
  const [toDate, setToDate] = useState('')
  const [doctorId, setDoctorId] = useState('')
  const [message, setMessage] = useState('')
  const [preview, setPreview] = useState(null)
  const [confirmInput, setConfirmInput] = useState('')
  const [batches, setBatches] = useState([])
  const [busy, setBusy] = useState(false)
  const [statusMsg, setStatusMsg] = useState({ error: '', success: '' })

  const loadBatches = useCallback(async () => {
    try {
      const rows = await clinicApi.listNotificationBatches(tenant)
      setBatches(rows)
    } catch {
      setBatches([])
    }
  }, [tenant])

  useEffect(() => {
    loadBatches()
  }, [loadBatches])

  const charCount = message.length
  const hasNewline = /[\r\n]/.test(message)
  const hasUrl = /(https?:\/\/|www\.|\b[a-z0-9-]+\.(com|net|org|co\.ke|ke)\b)/i.test(message)
  const clientValid = charCount > 0 && charCount <= 160 && !hasNewline && !hasUrl && fromDate && toDate

  const handlePreview = async (e) => {
    e.preventDefault()
    setBusy(true)
    setStatusMsg({ error: '', success: '' })
    try {
      const res = await clinicApi.previewBulkNotice(tenant, {
        doctor_id: doctorId ? Number(doctorId) : 0,
        from: fromDate,
        to: toDate,
        message,
      })
      setPreview(res)
      setConfirmInput('')
    } catch (err) {
      setStatusMsg({ error: err?.response?.data?.message || 'Failed to preview bulk notice', success: '' })
    } finally {
      setBusy(false)
    }
  }

  const handleConfirm = async () => {
    if (!preview?.batch_id) return
    setBusy(true)
    setStatusMsg({ error: '', success: '' })
    try {
      await clinicApi.confirmNotificationBatch(tenant, preview.batch_id, Number(confirmInput))
      setStatusMsg({ error: '', success: `Bulk notice queued for ${preview.total} patient(s).` })
      setPreview(null)
      setMessage('')
      setConfirmInput('')
      await loadBatches()
    } catch (err) {
      setStatusMsg({ error: err?.response?.data?.message || 'Failed to send bulk notice', success: '' })
    } finally {
      setBusy(false)
    }
  }

  const handleCancelBatch = async (batchId) => {
    setBusy(true)
    try {
      await clinicApi.cancelNotificationBatch(tenant, batchId)
      await loadBatches()
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      {(billingSummary?.status === 'past_due' || billingSummary?.is_suspended) && (
        <BillingWarningBanner billingSummary={billingSummary} onRenewNow={onRenewNow} />
      )}

      {statusMsg.error && (
        <div role="alert" className="p-3 rounded-xl bg-rose-50 border border-rose-200 text-xs text-rose-800">
          {statusMsg.error}
        </div>
      )}
      {statusMsg.success && (
        <div className="p-3 rounded-xl bg-emerald-50 border border-emerald-200 text-xs text-emerald-800">
          {statusMsg.success}
        </div>
      )}

      <form onSubmit={handlePreview} className="bg-white border border-[#E6E7EB] rounded-2xl p-5 shadow-card space-y-3 text-xs">
        <div>
          <h3 className="text-sm font-bold text-[#171923]">Send Non-Marketing Bulk Clinic Notice</h3>
          <p className="text-[#707582]">
            Notify patients with active upcoming appointments only (up to 160 characters, no URLs, newlines, or marketing terms).
          </p>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          <div>
            <label className="block font-semibold text-[#171923] mb-1">From Date</label>
            <input
              type="date"
              required
              value={fromDate}
              onChange={(e) => setFromDate(e.target.value)}
              className="w-full border border-[#E6E7EB] rounded-xl px-3 py-1.5"
            />
          </div>
          <div>
            <label className="block font-semibold text-[#171923] mb-1">To Date</label>
            <input
              type="date"
              required
              value={toDate}
              onChange={(e) => setToDate(e.target.value)}
              className="w-full border border-[#E6E7EB] rounded-xl px-3 py-1.5"
            />
          </div>
          <div>
            <label className="block font-semibold text-[#171923] mb-1">Doctor (Optional)</label>
            <select
              value={doctorId}
              onChange={(e) => setDoctorId(e.target.value)}
              className="w-full border border-[#E6E7EB] rounded-xl px-3 py-1.5 bg-white"
            >
              <option value="">All active doctors</option>
              {(Array.isArray(doctors) ? doctors : []).map((d) => (
                <option key={d.id} value={String(d.id)}>
                  {d.name}
                </option>
              ))}
            </select>
          </div>
        </div>

        <div>
          <div className="flex items-center justify-between mb-1">
            <label className="font-semibold text-[#171923]" htmlFor="bulk-notice-textarea">
              Notice Text
            </label>
            <span className={`font-mono ${charCount > 160 ? 'text-rose-700 font-bold' : 'text-[#707582]'}`}>
              {charCount}/160
            </span>
          </div>
          <textarea
            id="bulk-notice-textarea"
            rows={2}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            placeholder="e.g. Clinic parking entrance is moved to Gate B tomorrow morning."
            className="w-full border border-[#E6E7EB] rounded-xl p-2.5"
          />
          {(hasNewline || hasUrl || charCount > 160) && (
            <p className="text-rose-700 font-semibold mt-1">
              {hasUrl ? 'URLs are not allowed.' : hasNewline ? 'Newlines are not allowed.' : 'Maximum 160 characters.'}
            </p>
          )}
        </div>

        <div className="flex justify-end">
          <button
            type="submit"
            disabled={busy || !clientValid}
            className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] disabled:opacity-50 text-white font-semibold"
          >
            {busy ? 'Previewing...' : 'Preview Recipients'}
          </button>
        </div>
      </form>

      {preview && (
        <div className="bg-white border-2 border-[#304BFF] rounded-2xl p-5 shadow-card space-y-3 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="font-bold text-[#171923]">
              Preview Ready: {preview.total} upcoming patient(s) ({preview.reachable} reachable, {preview.unreachable} unreachable)
            </div>
            <button
              type="button"
              onClick={() => setPreview(null)}
              className="text-[#707582] hover:underline"
            >
              Discard
            </button>
          </div>
          {preview.sample_message && (
            <div className="rounded-xl bg-[#F5F5F0] p-3 text-[#171923]">
              <strong>Sample message:</strong> {preview.sample_message}
            </div>
          )}
          <div className="flex flex-wrap items-center gap-3">
            <label className="font-semibold text-[#171923]" htmlFor="bulk-confirm-count">
              Type {preview.total} to confirm send:
            </label>
            <input
              id="bulk-confirm-count"
              type="number"
              value={confirmInput}
              onChange={(e) => setConfirmInput(e.target.value)}
              className="w-28 border border-[#E6E7EB] rounded-lg px-2.5 py-1.5 font-mono"
            />
            <button
              type="button"
              disabled={busy || Number(confirmInput) !== Number(preview.total)}
              onClick={handleConfirm}
              className="px-4 py-1.5 rounded-xl bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white font-semibold"
            >
              Send Bulk Notice
            </button>
          </div>
        </div>
      )}

      {/* Batch History */}
      <div className="bg-white border border-[#E6E7EB] rounded-2xl p-5 shadow-card space-y-3 text-xs">
        <div className="flex items-center justify-between">
          <h4 className="font-bold text-[#171923]">Recent Notification Batches</h4>
          <button
            type="button"
            onClick={loadBatches}
            className="px-2.5 py-1 rounded-lg border border-[#E6E7EB] hover:bg-[#F5F5F0]"
          >
            Refresh
          </button>
        </div>
        {batches.length === 0 ? (
          <p className="text-[#707582]">No emergency or bulk notice batches recorded yet.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="min-w-full">
              <thead className="bg-[#F5F5F0]">
                <tr>
                  <th className="p-2 text-left">ID</th>
                  <th className="p-2 text-left">Kind</th>
                  <th className="p-2 text-left">Status</th>
                  <th className="p-2 text-left">Sent / Total</th>
                  <th className="p-2 text-right">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#E6E7EB]">
                {batches.map((b) => (
                  <tr key={b.id}>
                    <td className="p-2 font-mono">#{b.id}</td>
                    <td className="p-2">{b.kind}</td>
                    <td className="p-2 font-semibold">{b.status}</td>
                    <td className="p-2">
                      {b.progress?.sent ?? 0} / {b.counts?.total ?? 0}
                    </td>
                    <td className="p-2 text-right">
                      {b.status === 'sending' && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => handleCancelBatch(b.id)}
                          className="text-rose-700 hover:underline font-semibold"
                        >
                          Cancel Remaining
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
