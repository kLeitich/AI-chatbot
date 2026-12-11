"use client"
import { useEffect, useState } from 'react'
import { clinicApi } from '../../services/clinicApi'
import { BillingWarningBanner } from '../billing/BillingWarningLadderModal'

export default function DoctorUnavailableWizardModal({
  tenant = 'default',
  open = false,
  doctors = [],
  initialDoctorId = '',
  initialFrom = '',
  initialTo = '',
  billingSummary = null,
  onRenewNow,
  onClose,
  onCompleted,
}) {
  const activeDoctors = (Array.isArray(doctors) ? doctors : []).filter((d) => d.active !== false)
  const [doctorId, setDoctorId] = useState(initialDoctorId ? String(initialDoctorId) : '')
  const [fromDate, setFromDate] = useState(initialFrom || '')
  const [toDate, setToDate] = useState(initialTo || initialFrom || '')
  const [reasonCategory, setReasonCategory] = useState('emergency')
  const [action, setAction] = useState('cancel_and_notify')
  const [reassignToDoctorId, setReassignToDoctorId] = useState('')

  const [step, setStep] = useState('form') // form | preview | progress
  const [preview, setPreview] = useState(null)
  const [confirmInput, setConfirmInput] = useState('')
  const [batchDetail, setBatchDetail] = useState(null)
  const [busy, setBusy] = useState(false)
  const [errorMsg, setErrorMsg] = useState('')

  useEffect(() => {
    if (open) {
      if (initialDoctorId) setDoctorId(String(initialDoctorId))
      else if (!doctorId && activeDoctors[0]?.id) setDoctorId(String(activeDoctors[0].id))
      if (initialFrom) setFromDate(initialFrom)
      if (initialTo) setToDate(initialTo)
      else if (initialFrom) setToDate(initialFrom)
      setStep('form')
      setPreview(null)
      setConfirmInput('')
      setBatchDetail(null)
      setErrorMsg('')
    }
  }, [open, initialDoctorId, initialFrom, initialTo]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (step !== 'progress' || !preview?.batch_id) return
    let active = true
    const poll = async () => {
      try {
        const res = await clinicApi.getNotificationBatch(tenant, preview.batch_id)
        if (active) setBatchDetail(res)
      } catch {
        // ignore transient poll error
      }
    }
    poll()
    const timer = setInterval(poll, 3000)
    return () => {
      active = false
      clearInterval(timer)
    }
  }, [step, preview?.batch_id, tenant])

  if (!open) return null

  const handlePreview = async (e) => {
    e.preventDefault()
    setBusy(true)
    setErrorMsg('')
    try {
      const payload = {
        doctor_id: Number(doctorId),
        from: fromDate,
        to: toDate,
        reason_category: reasonCategory,
        action,
      }
      if (action === 'reassign') {
        payload.reassign_to_doctor_id = Number(reassignToDoctorId)
      }
      const res = await clinicApi.previewDoctorUnavailability(tenant, payload)
      setPreview(res)
      setConfirmInput('')
      setStep('preview')
    } catch (err) {
      setErrorMsg(err?.response?.data?.message || 'Failed to preview affected appointments')
    } finally {
      setBusy(false)
    }
  }

  const handleConfirm = async () => {
    if (!preview?.batch_id) return
    setBusy(true)
    setErrorMsg('')
    try {
      await clinicApi.confirmNotificationBatch(tenant, preview.batch_id, Number(confirmInput))
      const detail = await clinicApi.getNotificationBatch(tenant, preview.batch_id).catch(() => null)
      setBatchDetail(detail)
      setStep('progress')
      onCompleted?.()
    } catch (err) {
      setErrorMsg(err?.response?.data?.message || 'Failed to confirm emergency batch')
    } finally {
      setBusy(false)
    }
  }

  const handleCancelBatch = async () => {
    if (!preview?.batch_id) return
    setBusy(true)
    try {
      await clinicApi.cancelNotificationBatch(tenant, preview.batch_id)
      const detail = await clinicApi.getNotificationBatch(tenant, preview.batch_id).catch(() => null)
      setBatchDetail(detail)
    } finally {
      setBusy(false)
    }
  }

  const unreachableList = (preview?.appointments || []).filter((a) => !a.reachable)

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Doctor Unavailable Emergency Wizard"
      className="fixed inset-0 z-50 bg-[#171923]/75 flex items-center justify-center p-4 overflow-y-auto"
    >
      <div className="bg-white border border-[#E6E7EB] rounded-2xl max-w-2xl w-full p-6 shadow-elevated space-y-4 my-8">
        <div className="flex items-center justify-between border-b border-[#E6E7EB] pb-3">
          <div>
            <h3 className="text-base font-bold text-[#171923]">Doctor Unavailable (Emergency) Wizard</h3>
            <p className="text-xs text-[#707582]">
              Lock doctor dates cleanly, cancel or reassign appointments, and notify affected patients without exposing medical reasons.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="px-2.5 py-1 rounded-lg border border-[#E6E7EB] text-xs font-semibold text-[#707582] hover:bg-[#F5F5F0]"
          >
            Close
          </button>
        </div>

        {(billingSummary?.status === 'past_due' || billingSummary?.is_suspended) && (
          <BillingWarningBanner billingSummary={billingSummary} onRenewNow={onRenewNow} />
        )}

        {errorMsg && (
          <div role="alert" className="rounded-xl bg-rose-50 border border-rose-200 p-3 text-xs text-rose-800 font-medium">
            {errorMsg}
          </div>
        )}

        {step === 'form' && (
          <form onSubmit={handlePreview} className="space-y-3 text-xs">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block font-semibold text-[#171923] mb-1">Doctor</label>
                <select
                  required
                  value={doctorId}
                  onChange={(e) => setDoctorId(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 bg-white"
                >
                  <option value="">Select doctor</option>
                  {activeDoctors.map((d) => (
                    <option key={d.id} value={String(d.id)}>
                      {d.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block font-semibold text-[#171923] mb-1">Reason Category</label>
                <select
                  value={reasonCategory}
                  onChange={(e) => setReasonCategory(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 bg-white"
                >
                  <option value="emergency">Emergency</option>
                  <option value="illness">Illness</option>
                  <option value="other">Other</option>
                </select>
              </div>
              <div>
                <label className="block font-semibold text-[#171923] mb-1">From Date</label>
                <input
                  type="date"
                  required
                  value={fromDate}
                  onChange={(e) => setFromDate(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2"
                />
              </div>
              <div>
                <label className="block font-semibold text-[#171923] mb-1">To Date</label>
                <input
                  type="date"
                  required
                  value={toDate}
                  onChange={(e) => setToDate(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2"
                />
              </div>
            </div>

            <div>
              <label className="block font-semibold text-[#171923] mb-1">Action for Affected Appointments</label>
              <select
                value={action}
                onChange={(e) => setAction(e.target.value)}
                className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 bg-white"
              >
                <option value="cancel_and_notify">Cancel appointments &amp; notify patients with rebook link</option>
                <option value="reassign">Reassign to another doctor when slot is free</option>
              </select>
            </div>

            {action === 'reassign' && (
              <div>
                <label className="block font-semibold text-[#171923] mb-1">Replacement Doctor</label>
                <select
                  required
                  value={reassignToDoctorId}
                  onChange={(e) => setReassignToDoctorId(e.target.value)}
                  className="w-full border border-[#E6E7EB] rounded-xl px-3 py-2 bg-white"
                >
                  <option value="">Select replacement doctor</option>
                  {activeDoctors
                    .filter((d) => String(d.id) !== String(doctorId))
                    .map((d) => (
                      <option key={d.id} value={String(d.id)}>
                        {d.name}
                      </option>
                    ))}
                </select>
              </div>
            )}

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="submit"
                disabled={busy || !doctorId || !fromDate || !toDate}
                className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] disabled:opacity-50 text-white font-semibold"
              >
                {busy ? 'Loading Preview...' : 'Preview Affected Appointments'}
              </button>
            </div>
          </form>
        )}

        {step === 'preview' && preview && (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-3 gap-2">
              <div className="rounded-xl bg-[#F5F5F0] p-3">
                <div className="text-[#707582]">Affected Total</div>
                <div className="text-lg font-bold text-[#171923]">{preview.total}</div>
              </div>
              <div className="rounded-xl bg-emerald-50 p-3">
                <div className="text-emerald-800">Auto-Reachable</div>
                <div className="text-lg font-bold text-emerald-900">{preview.reachable}</div>
              </div>
              <div className="rounded-xl bg-rose-50 p-3">
                <div className="text-rose-800">Unreachable</div>
                <div className="text-lg font-bold text-rose-900">{preview.unreachable}</div>
              </div>
            </div>

            {preview.sample_message && (
              <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] p-3">
                <div className="font-bold text-[#707582] mb-1">Rendered Message Preview:</div>
                <p className="text-[#171923]">{preview.sample_message}</p>
              </div>
            )}

            {unreachableList.length > 0 && (
              <div className="rounded-xl border border-rose-200 bg-rose-50 p-3 space-y-2">
                <div className="font-bold text-rose-900">Unreachable: call these patients manually</div>
                <div className="space-y-1">
                  {unreachableList.map((ap) => (
                    <div key={ap.appointment_id} className="flex items-center justify-between bg-white rounded-lg px-2.5 py-1.5 border border-rose-200">
                      <span>
                        {ap.patient_name} ({ap.date} {ap.time})
                      </span>
                      {ap.patient_phone ? (
                        <a
                          href={`tel:${ap.patient_phone}`}
                          className="font-bold text-rose-800 hover:underline"
                        >
                          Call {ap.patient_phone}
                        </a>
                      ) : (
                        <span className="text-[#707582]">No phone on file</span>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="rounded-xl border border-amber-200 bg-amber-50 p-3 space-y-2">
              <label className="block font-bold text-amber-950" htmlFor="emergency-confirm-count">
                Type exact count ({preview.total}) to confirm and execute:
              </label>
              <input
                id="emergency-confirm-count"
                type="number"
                value={confirmInput}
                onChange={(e) => setConfirmInput(e.target.value)}
                placeholder={String(preview.total)}
                className="w-36 border border-amber-300 rounded-lg px-2.5 py-1.5 bg-white font-mono"
              />
            </div>

            <div className="flex justify-between gap-2">
              <button
                type="button"
                onClick={() => setStep('form')}
                className="px-3.5 py-2 rounded-xl border border-[#E6E7EB] font-semibold text-[#171923]"
              >
                Back
              </button>
              <button
                type="button"
                disabled={busy || Number(confirmInput) !== Number(preview.total)}
                onClick={handleConfirm}
                className="px-4 py-2 rounded-xl bg-rose-600 hover:bg-rose-700 disabled:opacity-50 text-white font-semibold"
              >
                {busy ? 'Executing...' : `Confirm & Send (${preview.total})`}
              </button>
            </div>
          </div>
        )}

        {step === 'progress' && (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-4 gap-2">
              <div className="rounded-xl bg-[#F5F5F0] p-3">
                <div className="text-[#707582]">Queued</div>
                <div className="text-base font-bold text-[#171923]">{batchDetail?.progress?.queued ?? 0}</div>
              </div>
              <div className="rounded-xl bg-emerald-50 p-3">
                <div className="text-emerald-800">Sent</div>
                <div className="text-base font-bold text-emerald-900">{batchDetail?.progress?.sent ?? 0}</div>
              </div>
              <div className="rounded-xl bg-rose-50 p-3">
                <div className="text-rose-800">Failed</div>
                <div className="text-base font-bold text-rose-900">{batchDetail?.progress?.failed ?? 0}</div>
              </div>
              <div className="rounded-xl bg-amber-50 p-3">
                <div className="text-amber-800">Unreachable</div>
                <div className="text-base font-bold text-amber-900">{batchDetail?.progress?.unreachable ?? 0}</div>
              </div>
            </div>

            <div className="flex justify-end gap-2">
              {batchDetail?.batch?.status === 'sending' && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleCancelBatch}
                  className="px-3.5 py-2 rounded-xl border border-rose-300 text-rose-800 font-semibold hover:bg-rose-50"
                >
                  Stop Unsent Messages
                </button>
              )}
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-xl bg-[#304BFF] text-white font-semibold"
              >
                Done
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
