"use client"

export const BILLING_CONSEQUENCES_TEXT =
  'After suspension you cannot cancel or reschedule appointments, message patients, run doctor-emergency notices or take online bookings; existing appointments stay; renewing restores everything immediately.'

export function getPrimaryLadderWarning(billingSummary) {
  const ladder = Array.isArray(billingSummary?.warning_ladder) ? billingSummary.warning_ladder : []
  return ladder.length > 0 ? ladder[0] : null
}

export function BillingWarningBanner({ billingSummary, onRenewNow, className = '' }) {
  const warning = getPrimaryLadderWarning(billingSummary)
  if (!warning) return null

  const isCritical = warning.threshold === 'suspended' || warning.threshold === 'past_due'
  const wrapClass = isCritical
    ? 'bg-rose-50 border-rose-300 text-rose-950'
    : 'bg-amber-50 border-amber-300 text-amber-950'

  return (
    <div
      role="alert"
      data-testid="billing-ladder-banner"
      className={`rounded-2xl border px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs ${wrapClass} ${className}`}
    >
      <div className="space-y-0.5 max-w-3xl">
        <div className="font-bold">
          {warning.title}: {warning.message}
        </div>
        <div className="opacity-90">{warning.consequences || BILLING_CONSEQUENCES_TEXT}</div>
      </div>
      {onRenewNow && (
        <button
          type="button"
          onClick={onRenewNow}
          className="px-3.5 py-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white font-semibold shrink-0"
        >
          Renew now
        </button>
      )}
    </div>
  )
}

export function BillingLoginWarningModal({ billingSummary, open, onClose, onRenewNow }) {
  const warning = getPrimaryLadderWarning(billingSummary)
  if (!open || !warning) return null

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="billing-ladder-modal-title"
      className="fixed inset-0 z-50 bg-[#171923]/70 flex items-center justify-center p-4"
    >
      <div className="bg-white border border-[#E6E7EB] rounded-2xl max-w-md w-full p-6 shadow-elevated space-y-4">
        <div className="space-y-1">
          <span className="inline-flex rounded-full bg-rose-100 text-rose-800 px-2.5 py-0.5 text-[10px] font-bold uppercase">
            Billing Notice ({warning.threshold})
          </span>
          <h3 id="billing-ladder-modal-title" className="text-base font-bold text-[#171923]">
            {warning.title}
          </h3>
          <p className="text-xs text-[#707582]">{warning.message}</p>
        </div>

        <div className="rounded-xl bg-amber-50 border border-amber-200 p-3 text-xs text-amber-950">
          {warning.consequences || BILLING_CONSEQUENCES_TEXT}
        </div>

        <div className="flex items-center justify-end gap-2 pt-2">
          <button
            type="button"
            onClick={onClose}
            className="px-3.5 py-2 rounded-xl border border-[#E6E7EB] text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
          >
            Dismiss
          </button>
          <button
            type="button"
            onClick={() => {
              onClose?.()
              onRenewNow?.()
            }}
            className="px-4 py-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold"
          >
            Renew now
          </button>
        </div>
      </div>
    </div>
  )
}
