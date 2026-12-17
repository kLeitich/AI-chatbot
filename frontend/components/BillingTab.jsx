"use client"
import React, { useEffect, useState, useCallback, useRef } from 'react'
import api from '../lib/api'
import { usePermissions } from '../context/PermissionContext'

const STATUS_BADGE = {
  trialing: 'bg-blue-100 text-blue-800',
  active: 'bg-emerald-100 text-emerald-800',
  past_due: 'bg-amber-100 text-amber-800',
  suspended: 'bg-red-100 text-red-800',
  cancelled: 'bg-slate-200 text-slate-700',
}

const POLL_TIMEOUT_MS = 90000
const POLL_INTERVAL_MS = 2000

export default function BillingTab({ tenant = 'default', pollIntervalMs = POLL_INTERVAL_MS, pollTimeoutMs = POLL_TIMEOUT_MS }) {
  const { can, user } = usePermissions()
  const isTenantAdmin = user?.role === 'tenant_admin'
  const canViewBilling = isTenantAdmin || can('billing.view')
  const canManageBilling = isTenantAdmin || can('billing.manage')

  const [billing, setBilling] = useState(null)
  const [catalog, setCatalog] = useState(null)
  const [invoices, setInvoices] = useState([])
  const [payments, setPayments] = useState([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [subActionMsg, setSubActionMsg] = useState('')
  const [subActionBusy, setSubActionBusy] = useState(false)

  // Checkout & Polling State (Daraja M-Pesa STK Push + Paystack Card/Mobile Money)
  const [planInterval, setPlanInterval] = useState('monthly') // 'monthly' | 'annual'
  const [checkoutTarget, setCheckoutTarget] = useState(null) // { kind: 'pack'|'plan'|'extra_doctor', item: object, providerMode: 'mpesa_daraja'|'paystack', channel: 'card'|'mobile_money', billingInterval?: 'monthly'|'annual' }
  const [mpesaPhone, setMpesaPhone] = useState('')
  const [checkoutState, setCheckoutState] = useState('form') // 'form' | 'waiting' | 'succeeded' | 'failed' | 'timeout'
  const [checkoutError, setCheckoutError] = useState('')
  const [activePayment, setActivePayment] = useState(null)
  const pollTimerRef = useRef(null)

  const clearPollTimer = useCallback(() => {
    if (pollTimerRef.current) {
      clearTimeout(pollTimerRef.current)
      pollTimerRef.current = null
    }
  }, [])

  useEffect(() => {
    return () => clearPollTimer()
  }, [clearPollTimer])

  const loadBilling = useCallback(async () => {
    if (!canViewBilling) return
    setLoading(true)
    setError('')
    try {
      const [sumRes, catRes, invRes, payRes] = await Promise.all([
        api.get(`/t/${tenant}/admin/billing`),
        api.get(`/t/${tenant}/admin/billing/catalog`),
        api.get(`/t/${tenant}/admin/billing/invoices`),
        api.get(`/t/${tenant}/admin/billing/payments`).catch(() => ({ data: [] })),
      ])
      setBilling(sumRes.data || null)
      setCatalog(catRes.data || null)
      setInvoices(Array.isArray(invRes.data) ? invRes.data : [])
      setPayments(Array.isArray(payRes.data) ? payRes.data : [])
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to load billing details')
    } finally {
      setLoading(false)
    }
  }, [tenant, canViewBilling])

  useEffect(() => {
    loadBilling()
  }, [loadBilling])

  const dismissAlert = async (alertId) => {
    try {
      await api.post(`/t/${tenant}/admin/billing/alerts/${alertId}/dismiss`)
      setBilling((prev) =>
        prev
          ? { ...prev, alerts: (prev.alerts || []).filter((a) => a.id !== alertId) }
          : prev
      )
    } catch {
      // ignore dismiss error
    }
  }

  const startPollingPayment = useCallback(
    (paymentId, startedAt, label = 'payment') => {
      clearPollTimer()
      const pollOnce = async () => {
        if (Date.now() - startedAt >= pollTimeoutMs) {
          setCheckoutState('timeout')
          setCheckoutError(`Timed out waiting for ${label} confirmation (90 seconds). Please retry if you did not complete the checkout.`)
          return
        }
        try {
          const res = await api.get(`/t/${tenant}/admin/billing/payments/${paymentId}`)
          const p = res?.data
          if (p) {
            setActivePayment((prev) => ({ ...(prev || {}), ...p }))
            if (p.status === 'succeeded') {
              setCheckoutState('succeeded')
              loadBilling()
              return
            }
            if (p.status === 'failed' || p.status === 'amount_mismatch') {
              setCheckoutState('failed')
              setCheckoutError(p.result_desc || `${label} failed.`)
              loadBilling()
              return
            }
            if (p.status === 'expired') {
              setCheckoutState('timeout')
              setCheckoutError(p.result_desc || 'Payment request expired.')
              loadBilling()
              return
            }
          }
        } catch {
          // continue polling until timeout
        }
        pollTimerRef.current = setTimeout(pollOnce, pollIntervalMs)
      }
      pollTimerRef.current = setTimeout(pollOnce, pollIntervalMs)
    },
    [tenant, clearPollTimer, loadBilling, pollIntervalMs, pollTimeoutMs]
  )

  const openDarajaCheckout = (kind, itemObj, billingIntervalOverride) => {
    clearPollTimer()
    const interval = kind === 'plan' ? billingIntervalOverride || planInterval : undefined
    setCheckoutTarget({ kind, item: itemObj, providerMode: 'mpesa_daraja', channel: 'mpesa', billingInterval: interval })
    setCheckoutState('form')
    setCheckoutError('')
    setActivePayment(null)
  }

  const startPaystackCheckout = async (kind, itemObj, channel, billingIntervalOverride) => {
    clearPollTimer()
    const interval = kind === 'plan' ? billingIntervalOverride || planInterval : undefined
    setCheckoutTarget({ kind, item: itemObj, providerMode: 'paystack', channel, billingInterval: interval })
    setCheckoutState('waiting')
    setCheckoutError('')
    setActivePayment(null)
    try {
      const payload = {
        kind,
        item: itemObj.id,
        channel,
      }
      if (kind === 'plan' && interval) {
        payload.billing_interval = interval
      }
      const res = await api.post(`/t/${tenant}/admin/billing/checkout/paystack`, payload)
      const data = res?.data || {}
      setActivePayment(data)
      if (data.authorization_url && typeof window !== 'undefined' && window.open) {
        try {
          window.open(data.authorization_url, '_blank', 'noopener,noreferrer')
        } catch {
          // Popup blocked; link button remains visible in modal
        }
      }
      if (data.payment_id) {
        startPollingPayment(data.payment_id, Date.now(), 'Paystack')
      } else {
        setCheckoutState('failed')
        setCheckoutError('No payment ID returned from Paystack checkout.')
      }
    } catch (err) {
      setCheckoutState('failed')
      setCheckoutError(err?.response?.data?.message || 'Failed to initiate Paystack checkout')
    }
  }

  const closeCheckout = () => {
    clearPollTimer()
    setCheckoutTarget(null)
    setCheckoutState('form')
    setCheckoutError('')
    setActivePayment(null)
  }

  const handleMpesaSubmit = async (e) => {
    e.preventDefault()
    if (!checkoutTarget) return
    setCheckoutError('')

    const cleanPhone = mpesaPhone.trim()
    if (!cleanPhone) {
      setCheckoutError('Please enter your M-Pesa phone number (e.g. 0712345678).')
      return
    }

    setCheckoutState('waiting')
    try {
      const payload = {
        kind: checkoutTarget.kind,
        item: checkoutTarget.item.id,
        phone: cleanPhone,
      }
      if (checkoutTarget.kind === 'plan' && checkoutTarget.billingInterval) {
        payload.billing_interval = checkoutTarget.billingInterval
      }
      const res = await api.post(`/t/${tenant}/admin/billing/checkout/mpesa`, payload)
      const data = res?.data || {}
      setActivePayment(data)
      if (data.payment_id) {
        startPollingPayment(data.payment_id, Date.now(), 'M-Pesa')
      } else {
        setCheckoutState('failed')
        setCheckoutError('No payment ID returned from checkout.')
      }
    } catch (err) {
      setCheckoutState('failed')
      setCheckoutError(err?.response?.data?.message || 'Failed to initiate M-Pesa STK Push')
    }
  }

  const handleManageCard = async () => {
    setSubActionMsg('')
    setSubActionBusy(true)
    try {
      const res = await api.get(`/t/${tenant}/admin/billing/subscriptions/manage-link`)
      const url = res?.data?.url
      if (url && typeof window !== 'undefined' && window.open) {
        window.open(url, '_blank', 'noopener,noreferrer')
      }
      setSubActionMsg(url ? `Card management link ready: ${url}` : 'Card management link retrieved.')
    } catch (err) {
      setSubActionMsg(err?.response?.data?.message || 'Unable to generate card management link.')
    } finally {
      setSubActionBusy(false)
    }
  }

  const dismissPriceNotice = async () => {
    try {
      await api.post(`/t/${tenant}/admin/billing/price-notice/dismiss`)
      setBilling((prev) => (prev ? { ...prev, price_change_notice: '' } : prev))
    } catch {
      // ignore
    }
  }

  const handleRenewNow = async () => {
    setSubActionMsg('')
    setSubActionBusy(true)
    try {
      const res = await api.post(`/t/${tenant}/admin/billing/renew-now`, {})
      const data = res?.data || {}
      if (data.authorization_url) {
        if (typeof window !== 'undefined' && window.open) {
          window.open(data.authorization_url, '_blank', 'noopener,noreferrer')
        }
        setSubActionMsg('Paystack renewal checkout opened; credits & period will extend from your current period end.')
      } else if (data.payment_id) {
        setCheckoutTarget({
          kind: 'plan',
          item: { id: billing?.plan || 'starter', name: `${planName} Renewal`, price_kes: data.amount_kes || 0 },
          providerMode: data.provider || 'mpesa_daraja',
          channel: 'mpesa',
        })
        setActivePayment(data)
        setCheckoutState('waiting')
        startPollingPayment(data.payment_id, Date.now(), 'M-Pesa Renewal')
      } else {
        setSubActionMsg(data.message || 'Renewal initiated.')
      }
    } catch (err) {
      setSubActionMsg(err?.response?.data?.message || 'Unable to start renewal.')
    } finally {
      setSubActionBusy(false)
    }
  }

  const handleScheduleIntervalSwitch = async (targetInterval) => {
    setSubActionMsg('')
    setSubActionBusy(true)
    try {
      const res = await api.post(`/t/${tenant}/admin/billing/interval`, {
        billing_interval: targetInterval,
        when: targetInterval === 'monthly' ? 'period_end' : 'renewal',
      })
      setSubActionMsg(res?.data?.message || `Scheduled switch to ${targetInterval}.`)
      await loadBilling()
    } catch (err) {
      setSubActionMsg(err?.response?.data?.message || 'Unable to change billing interval.')
    } finally {
      setSubActionBusy(false)
    }
  }

  const handleCancelSubscription = async () => {
    setSubActionMsg('')
    setSubActionBusy(true)
    try {
      const res = await api.post(`/t/${tenant}/admin/billing/subscriptions/cancel`)
      setSubActionMsg(res?.data?.message || 'Subscription cancelled.')
      await loadBilling()
    } catch (err) {
      setSubActionMsg(err?.response?.data?.message || 'Failed to cancel subscription.')
    } finally {
      setSubActionBusy(false)
    }
  }

  if (!canViewBilling) {
    return (
      <div className="bg-amber-50 border border-amber-200 rounded-xl p-6 text-amber-900 text-center space-y-2">
        <h3 className="font-bold text-sm">Billing Access Restricted</h3>
        <p className="text-xs text-amber-700">
          You lack the &quot;billing.view&quot; permission to view clinic billing details.
        </p>
      </div>
    )
  }

  if (loading) {
    return <div className="py-8 text-center text-sm text-slate-500">Loading billing details...</div>
  }

  if (error) {
    return (
      <div className="bg-red-50 border border-red-200 rounded-xl p-4 text-sm text-red-700 flex items-center justify-between">
        <span>{error}</span>
        <button
          type="button"
          onClick={loadBilling}
          className="px-3 py-1 bg-red-600 text-white rounded text-xs font-semibold"
        >
          Retry
        </button>
      </div>
    )
  }

  const status = billing?.status || 'active'
  const subObj = billing?.subscription || {}
  const planName = billing?.plan && billing.plan !== 'free' ? billing.plan : 'Pay-as-you-go'
  const balance = Number(billing?.balance ?? 0)
  const graceRemaining = Number(billing?.grace_remaining ?? 10)
  const alerts = Array.isArray(billing?.alerts) ? billing.alerts : []
  const ledger = Array.isArray(billing?.ledger) ? billing.ledger : []
  const packs = Array.isArray(catalog?.packs) ? catalog.packs : []
  const plans = Array.isArray(catalog?.plans) ? catalog.plans : []

  const darajaEnabled = Boolean(catalog?.daraja_enabled)
  const paystackEnabled = Boolean(catalog?.paystack_enabled)
  const cardEnabled = Boolean(paystackEnabled || catalog?.payment_options?.card)
  const mpesaEnabled = Boolean(darajaEnabled || paystackEnabled || catalog?.payment_options?.mpesa)
  const mpesaProvider =
    catalog?.payment_options?.mpesa_provider || (darajaEnabled ? 'mpesa_daraja' : paystackEnabled ? 'paystack' : '')
  const onlineCheckoutReady = cardEnabled || mpesaEnabled

  const hasPaystackSubscription =
    subObj?.provider === 'paystack' &&
    typeof subObj?.provider_ref === 'string' &&
    subObj.provider_ref.startsWith('SUB_') &&
    status !== 'cancelled'
  const hasCancelableSubscription =
    Boolean(billing?.plan && billing.plan !== 'free' && status !== 'cancelled')

  return (
    <div className="space-y-6">
      {!billing?.billing_enabled && (
        <div className="bg-slate-100 border border-slate-200 rounded-xl px-4 py-3 text-xs text-slate-700">
          Billing enforcement is currently disabled (`BILLING_ENABLED=false`). Online booking remains unrestricted while viewing the credit catalogue.
        </div>
      )}

      {billing?.price_change_notice && (
        <div role="alert" className="rounded-xl border border-indigo-200 bg-indigo-50 px-4 py-3 flex items-center justify-between gap-3 text-xs text-indigo-950">
          <span className="font-medium">{billing.price_change_notice}</span>
          <button
            type="button"
            onClick={dismissPriceNotice}
            className="px-2 py-1 border border-indigo-200 rounded bg-white text-indigo-700 hover:bg-indigo-100 text-[11px] font-semibold shrink-0"
          >
            Dismiss
          </button>
        </div>
      )}

      {alerts.map((al) => (
        <div
          key={al.id}
          role="alert"
          className={`rounded-xl border px-4 py-3 flex items-center justify-between gap-3 text-xs ${
            al.alert_type === 'suspended' || al.alert_type === 'zero_credits'
              ? 'bg-red-50 border-red-200 text-red-900'
              : 'bg-amber-50 border-amber-200 text-amber-900'
          }`}
        >
          <span className="font-medium">{al.message}</span>
          <button
            type="button"
            onClick={() => dismissAlert(al.id)}
            className="px-2 py-1 border rounded bg-white text-slate-600 hover:bg-slate-50 text-[11px] font-semibold shrink-0"
          >
            Dismiss
          </button>
        </div>
      ))}

      {/* Balance & Subscription Summary */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-1">
          <div className="text-xs font-semibold text-slate-500 uppercase">Booking Credits Balance</div>
          <div className="text-3xl font-bold text-slate-900">{balance}</div>
          <div className="text-xs text-slate-500">
            Grace buffer remaining: <span className="font-semibold text-slate-700">{graceRemaining}</span> of {billing?.grace_limit ?? 10}
          </div>
          {billing?.earliest_expiry && (
            <div className="text-[11px] text-slate-500 pt-1">
              Earliest expiry: {new Date(billing.earliest_expiry).toLocaleDateString()}
            </div>
          )}
        </div>

        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-2">
          <div className="text-xs font-semibold text-slate-500 uppercase">Current Plan & Status</div>
          <div className="flex items-center gap-2 flex-wrap">
            <span className="text-xl font-bold text-slate-900 capitalize">{planName}</span>
            <span className={`px-2.5 py-0.5 rounded-full text-xs font-bold uppercase ${STATUS_BADGE[status] || STATUS_BADGE.active}`}>
              {status}
            </span>
            {billing?.plan && billing.plan !== 'free' && (
              <span className="px-2 py-0.5 rounded-full text-[10px] font-bold uppercase bg-slate-100 text-slate-700 border">
                {billing?.billing_interval === 'annual' ? 'Annual' : 'Monthly'}
              </span>
            )}
          </div>
          {status === 'trialing' && billing?.trial_ends_at && (
            <div className="text-xs text-blue-700 font-medium">
              14-Day Free Trial ends: {new Date(billing.trial_ends_at).toLocaleDateString()} ({billing?.trial_days_remaining ?? 0} days left)
            </div>
          )}
          {status === 'trialing' && !billing?.trial_ends_at && (
            <div className="text-xs text-blue-700 font-medium">
              14-Day Free Trial ({billing?.trial_credits ?? 10} credits · clock starts once booking link &amp; first doctor are active)
            </div>
          )}
          {billing?.doctors && (
            <div className="text-xs text-slate-600" data-testid="billing-doctors-usage">
              Doctors: <span className="font-semibold text-slate-900">{billing.doctors.doctors_used}</span>
              {billing.doctors.included_doctors > 0 ? ` / ${billing.doctors.included_doctors} included` : ' active'}
              {billing.doctors.extra_doctors > 0 && billing.doctors.extra_doctor_kes ? ` (+${billing.doctors.extra_doctors} extra · KES ${billing.doctors.extra_monthly_kes}/mo)` : ''}
            </div>
          )}
          {canManageBilling && billing?.plan && billing.plan !== 'free' && billing.plan !== 'group' && (status === 'active' || status === 'past_due' || status === 'suspended') && (
            <div className="flex flex-wrap gap-2 pt-1">
              <button
                type="button"
                disabled={subActionBusy || !onlineCheckoutReady}
                onClick={handleRenewNow}
                className="px-2.5 py-1 rounded bg-emerald-600 hover:bg-emerald-700 text-white text-[11px] font-semibold disabled:opacity-50"
              >
                Renew now
              </button>
              {status === 'active' && billing?.billing_interval === 'annual' ? (
                <button
                  type="button"
                  disabled={subActionBusy || billing?.pending_billing_interval === 'monthly'}
                  onClick={() => handleScheduleIntervalSwitch('monthly')}
                  className="px-2.5 py-1 rounded border text-[11px] font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50"
                >
                  {billing?.pending_billing_interval === 'monthly' ? 'Switching to Monthly at Period End' : 'Switch to Monthly at Period End'}
                </button>
              ) : (
                <button
                  type="button"
                  disabled={subActionBusy || billing?.pending_billing_interval === 'annual'}
                  onClick={() => handleScheduleIntervalSwitch('annual')}
                  className="px-2.5 py-1 rounded border text-[11px] font-semibold text-indigo-700 border-indigo-200 hover:bg-indigo-50 disabled:opacity-50"
                >
                  {billing?.pending_billing_interval === 'annual' ? 'Annual Switch Scheduled' : 'Switch to Annual at Renewal (Save 2 Months)'}
                </button>
              )}
              {status !== 'active' && billing?.billing_interval === 'monthly' && null}
            </div>
          )}
          {subObj?.period_end && status !== 'trialing' && new Date(subObj.period_end).getFullYear() > 1970 && (
            <div className="text-xs text-slate-500">
              Period ends: {new Date(subObj.period_end).toLocaleDateString()}
            </div>
          )}
          {canManageBilling && (hasPaystackSubscription || hasCancelableSubscription) && (
            <div className="flex flex-wrap gap-2 pt-1">
              {hasPaystackSubscription && (
                <button
                  type="button"
                  disabled={subActionBusy}
                  onClick={handleManageCard}
                  className="px-2.5 py-1 rounded border text-[11px] font-semibold text-slate-700 hover:bg-slate-50"
                >
                  Update Card
                </button>
              )}
              {hasCancelableSubscription && (
                <button
                  type="button"
                  disabled={subActionBusy}
                  onClick={handleCancelSubscription}
                  className="px-2.5 py-1 rounded border border-red-200 text-[11px] font-semibold text-red-700 hover:bg-red-50"
                >
                  Cancel Subscription
                </button>
              )}
            </div>
          )}
          {subActionMsg && (
            <div className="text-[11px] text-slate-600 break-all">{subActionMsg}</div>
          )}
        </div>

        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-1">
          <div className="text-xs font-semibold text-slate-500 uppercase">Tax & Credit Policy</div>
          <div className="text-xs text-slate-700">
            All prices are VAT-exclusive ({catalog?.vat_registered ? `${catalog.vat_rate}% VAT applies` : 'VAT not registered'}).
          </div>
          <div className="text-xs text-slate-500 pt-1">
            Staff dashboard bookings cost 0 credits. Cancellations within 24 hours refund 1 credit.
          </div>
        </div>
      </div>

      {/* Catalogue: Credit Packs & Monthly Plans */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-3">
          <div className="flex items-center justify-between border-b pb-2">
            <div>
              <h3 className="font-bold text-slate-900 text-sm">Prepaid Credit Packs</h3>
              <p className="text-xs text-slate-500">Valid for 12 months. Used after monthly plan credits.</p>
            </div>
            {!onlineCheckoutReady && (
              <span className="text-[11px] bg-slate-100 text-slate-600 px-2 py-0.5 rounded font-medium">
                Online checkout pending
              </span>
            )}
          </div>
          <div className="space-y-2">
            {packs.map((pack) => (
              <div key={pack.id} className="border rounded-lg p-3 flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-semibold text-slate-900">{pack.name}</div>
                  <div className="text-xs text-slate-500">
                    {pack.credits} credits · Expires in {pack.expiry_months} months
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-bold text-slate-900 mr-1">KES {pack.price_kes}</span>
                  {!onlineCheckoutReady ? (
                    <button
                      type="button"
                      disabled
                      title="Payment providers will be enabled in Parts B and C"
                      className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-200 text-slate-500 cursor-not-allowed"
                    >
                      Buy Pack
                    </button>
                  ) : (
                    <>
                      {mpesaEnabled && (
                        <button
                          type="button"
                          disabled={!canManageBilling}
                          onClick={() =>
                            mpesaProvider === 'mpesa_daraja'
                              ? openDarajaCheckout('pack', pack)
                              : startPaystackCheckout('pack', pack, 'mobile_money')
                          }
                          title={!canManageBilling ? 'Requires billing.manage permission' : 'Pay with M-Pesa'}
                          className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-emerald-600 hover:bg-emerald-700 text-white disabled:bg-slate-200 disabled:text-slate-500 disabled:cursor-not-allowed"
                        >
                          Pay with M-Pesa
                        </button>
                      )}
                      {cardEnabled && (
                        <button
                          type="button"
                          disabled={!canManageBilling}
                          onClick={() => startPaystackCheckout('pack', pack, 'card')}
                          title={!canManageBilling ? 'Requires billing.manage permission' : 'Pay by card'}
                          className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-indigo-600 hover:bg-indigo-700 text-white disabled:bg-slate-200 disabled:text-slate-500 disabled:cursor-not-allowed"
                        >
                          Pay by card
                        </button>
                      )}
                    </>
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>

        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b pb-2">
            <div>
              <h3 className="font-bold text-slate-900 text-sm">
                {planInterval === 'annual' ? 'Annual Plans (2 Months Free)' : 'Monthly Plans'}
              </h3>
              <p className="text-xs text-slate-500">
                {planInterval === 'annual'
                  ? 'Billed annually (10x monthly price). Credits grant each month & expire at month end.'
                  : 'Monthly credits reset at period end and spend first.'}
              </p>
            </div>
            <div className="inline-flex rounded-lg border bg-slate-100 p-0.5 text-xs font-semibold" role="group" aria-label="Billing Interval Toggle">
              <button
                type="button"
                onClick={() => setPlanInterval('monthly')}
                className={`px-2.5 py-1 rounded-md ${planInterval === 'monthly' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-600'}`}
              >
                Monthly
              </button>
              <button
                type="button"
                onClick={() => setPlanInterval('annual')}
                className={`px-2.5 py-1 rounded-md ${planInterval === 'annual' ? 'bg-indigo-600 text-white shadow-xs' : 'text-slate-600'}`}
              >
                Annual · Save 2 mo
              </button>
            </div>
          </div>
          <div className="space-y-2">
            {plans.map((pl) => {
              const monthlyPrice = pl.monthly_kes ?? pl.price_kes ?? 0
              const annualPrice = pl.annual_kes || monthlyPrice * 10
              const savingKES = Math.max(0, monthlyPrice * 12 - annualPrice)
              const displayPrice = planInterval === 'annual' ? annualPrice : monthlyPrice
              const includedDocs = pl.included_doctors || 0
              const extraDocKes = pl.extra_doctor_kes
              return (
              <div key={pl.id} className="border rounded-lg p-3 flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-semibold text-slate-900">{pl.name}</div>
                  <div className="text-xs text-slate-500">
                    {pl.manual_only
                      ? 'Custom allocation (manual onboarding)'
                      : `${pl.credits_per_month ?? pl.monthly_credits} credits / mo · ${includedDocs} included doctor(s)${extraDocKes ? ` (+KES ${extraDocKes}/mo extra)` : ''}`}
                  </div>
                  {!pl.manual_only && planInterval === 'annual' && savingKES > 0 && (
                    <div className="text-[11px] font-semibold text-emerald-700">
                      Save KES {savingKES.toLocaleString()}/yr vs monthly
                    </div>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-bold text-slate-900 mr-1">
                    {pl.manual_only ? 'Custom' : `KES ${displayPrice}/${planInterval === 'annual' ? 'yr' : 'mo'}`}
                  </span>
                  {pl.manual_only ? (
                    <button
                      type="button"
                      disabled
                      title="Contact support for Group plan setup"
                      className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-200 text-slate-500 cursor-not-allowed"
                    >
                      Contact Sales
                    </button>
                  ) : !onlineCheckoutReady || (!cardEnabled && !darajaEnabled) ? (
                    <button
                      type="button"
                      disabled
                      title="Payment providers will be enabled in Parts B and C"
                      className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-200 text-slate-500 cursor-not-allowed"
                    >
                      Subscribe
                    </button>
                  ) : (
                    <>
                      {darajaEnabled && (
                        <button
                          type="button"
                          disabled={!canManageBilling}
                          onClick={() => openDarajaCheckout('plan', { ...pl, price_kes: displayPrice }, planInterval)}
                          title={!canManageBilling ? 'Requires billing.manage permission' : 'Subscribe with M-Pesa'}
                          className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-emerald-600 hover:bg-emerald-700 text-white disabled:bg-slate-200 disabled:text-slate-500 disabled:cursor-not-allowed"
                        >
                          Subscribe (M-Pesa)
                        </button>
                      )}
                      {cardEnabled && (
                        <button
                          type="button"
                          disabled={!canManageBilling}
                          onClick={() => startPaystackCheckout('plan', { ...pl, price_kes: displayPrice }, 'card', planInterval)}
                          title={!canManageBilling ? 'Requires billing.manage permission' : 'Subscribe by card (recurring)'}
                          className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-indigo-600 hover:bg-indigo-700 text-white disabled:bg-slate-200 disabled:text-slate-500 disabled:cursor-not-allowed"
                        >
                          Subscribe by card
                        </button>
                      )}
                    </>
                  )}
                </div>
              </div>
              )
            })}
          </div>
        </div>
      </div>

      {/* Checkout & Polling Modal (M-Pesa Daraja + Paystack) */}
      {checkoutTarget && (
        <div className="fixed inset-0 bg-black/50 grid place-items-center p-4 z-50">
          <div className="bg-white rounded-2xl shadow-xl w-full max-w-md p-6 space-y-4">
            <div className="flex items-center justify-between border-b pb-3">
              <h3 className="text-base font-bold text-slate-900">
                {checkoutTarget.providerMode === 'paystack'
                  ? `${checkoutTarget.channel === 'card' ? 'Pay by Card' : 'Pay with M-Pesa (Paystack)'}: ${checkoutTarget.item.name}`
                  : `Pay with M-Pesa: ${checkoutTarget.item.name}`}
              </h3>
              <button
                type="button"
                onClick={closeCheckout}
                className="text-slate-400 hover:text-slate-600 text-sm font-bold"
              >
                ✕
              </button>
            </div>

            {checkoutState === 'form' && checkoutTarget.providerMode === 'mpesa_daraja' && (
              <form onSubmit={handleMpesaSubmit} className="space-y-4">
                <div className="bg-slate-50 border rounded-lg p-3 text-xs space-y-1">
                  <div className="flex justify-between">
                    <span className="text-slate-600">Item</span>
                    <span className="font-semibold text-slate-900">{checkoutTarget.item.name}</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-slate-600">Amount (VAT-exclusive)</span>
                    <span className="font-bold text-slate-900">KES {checkoutTarget.item.price_kes}</span>
                  </div>
                </div>

                {checkoutError && (
                  <div className="p-2.5 rounded-lg bg-red-50 border border-red-200 text-xs text-red-700">
                    {checkoutError}
                  </div>
                )}

                <div>
                  <label htmlFor="mpesa-phone-input" className="block text-xs font-medium text-slate-700 mb-1">
                    M-Pesa Phone Number *
                  </label>
                  <input
                    id="mpesa-phone-input"
                    type="tel"
                    required
                    placeholder="e.g. 0712345678 or 254712345678"
                    className="w-full border rounded-lg p-2.5 text-sm"
                    value={mpesaPhone}
                    onChange={(e) => setMpesaPhone(e.target.value)}
                  />
                </div>

                <div className="flex justify-end gap-2 pt-2 border-t">
                  <button
                    type="button"
                    onClick={closeCheckout}
                    className="px-4 py-2 rounded-lg border text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    className="px-4 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold"
                  >
                    Send M-Pesa Prompt
                  </button>
                </div>
              </form>
            )}

            {checkoutState === 'waiting' && (
              <div className="py-4 text-center space-y-3">
                <div className="w-10 h-10 rounded-full border-4 border-emerald-200 border-t-emerald-600 animate-spin mx-auto" />
                {checkoutTarget.providerMode === 'paystack' ? (
                  <>
                    <h4 className="text-sm font-bold text-slate-900">Complete payment in Paystack</h4>
                    <p className="text-xs text-slate-600">
                      Complete your <strong>KES {checkoutTarget.item.price_kes}</strong> payment in the Paystack checkout window.
                    </p>
                    {activePayment?.authorization_url && (
                      <a
                        href={activePayment.authorization_url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-block px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold"
                      >
                        Open Paystack Checkout
                      </a>
                    )}
                    <p className="text-[11px] text-slate-400">Waiting for confirmation (up to 90 seconds)...</p>
                  </>
                ) : (
                  <>
                    <h4 className="text-sm font-bold text-slate-900">Check your phone</h4>
                    <p className="text-xs text-slate-600">
                      An M-Pesa STK prompt for <strong>KES {checkoutTarget.item.price_kes}</strong> was sent to{' '}
                      <span className="font-mono">{activePayment?.masked_phone || mpesaPhone}</span>. Enter your M-Pesa PIN to complete payment.
                    </p>
                    <p className="text-[11px] text-slate-400">Waiting for confirmation (up to 90 seconds)...</p>
                  </>
                )}
                <button
                  type="button"
                  onClick={closeCheckout}
                  className="px-4 py-1.5 rounded-lg border text-xs text-slate-600 hover:bg-slate-50"
                >
                  Close
                </button>
              </div>
            )}

            {checkoutState === 'succeeded' && (
              <div className="py-3 text-center space-y-3">
                <div className="text-3xl" aria-hidden="true">✅</div>
                <h4 className="text-sm font-bold text-emerald-800">Payment Succeeded!</h4>
                <p className="text-xs text-slate-600">
                  Receipt: <strong className="font-mono">{activePayment?.receipt_number || activePayment?.provider_ref || 'Confirmed'}</strong>. Your booking credits have been credited.
                </p>
                <button
                  type="button"
                  onClick={closeCheckout}
                  className="px-5 py-2 rounded-lg bg-emerald-600 text-white text-xs font-semibold hover:bg-emerald-700"
                >
                  Done
                </button>
              </div>
            )}

            {(checkoutState === 'failed' || checkoutState === 'timeout') && (
              <div className="py-3 text-center space-y-3">
                <div className="text-3xl" aria-hidden="true">⚠️</div>
                <h4 className="text-sm font-bold text-red-800">
                  {checkoutState === 'timeout' ? 'Payment Timed Out' : 'Payment Failed'}
                </h4>
                <p className="text-xs text-red-700">{checkoutError}</p>
                <div className="flex justify-center gap-2 pt-2">
                  <button
                    type="button"
                    onClick={closeCheckout}
                    className="px-4 py-2 rounded-lg border text-xs text-slate-700"
                  >
                    Close
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      clearPollTimer()
                      if (checkoutTarget.providerMode === 'paystack') {
                        startPaystackCheckout(checkoutTarget.kind, checkoutTarget.item, checkoutTarget.channel)
                      } else {
                        setCheckoutState('form')
                        setCheckoutError('')
                      }
                    }}
                    className="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold"
                  >
                    Retry
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Payments History */}
      {payments.length > 0 && (
        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-3">
          <h3 className="font-bold text-slate-900 text-sm">Recent Payments</h3>
          <div className="overflow-x-auto">
            <table className="min-w-full text-xs">
              <thead className="bg-slate-100 text-slate-600 uppercase">
                <tr>
                  <th className="p-2 text-left">Date</th>
                  <th className="p-2 text-left">Provider</th>
                  <th className="p-2 text-left">Item</th>
                  <th className="p-2 text-left">Amount (KES)</th>
                  <th className="p-2 text-left">Phone</th>
                  <th className="p-2 text-left">Status</th>
                  <th className="p-2 text-left">Receipt / Details</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {payments.map((p) => (
                  <tr key={p.id}>
                    <td className="p-2 font-mono text-slate-600 whitespace-nowrap">
                      {new Date(p.created_at).toLocaleString()}
                    </td>
                    <td className="p-2 font-mono">{p.provider}</td>
                    <td className="p-2 font-semibold">{p.item}</td>
                    <td className="p-2 font-mono">{p.amount_kes}</td>
                    <td className="p-2 font-mono text-slate-500">{p.masked_phone || '-'}</td>
                    <td className="p-2 font-bold uppercase">{p.status}</td>
                    <td className="p-2 text-slate-600">{p.receipt_number || p.result_desc || '-'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Credit Usage & Ledger History */}
      <div className="bg-white border rounded-xl p-5 shadow-sm space-y-3">
        <h3 className="font-bold text-slate-900 text-sm">Credit Usage & Ledger History</h3>
        <div className="overflow-x-auto">
          <table className="min-w-full text-xs">
            <thead className="bg-slate-100 text-slate-600 uppercase">
              <tr>
                <th className="p-2 text-left">Date</th>
                <th className="p-2 text-left">Type</th>
                <th className="p-2 text-left">Credits</th>
                <th className="p-2 text-left">Actor</th>
                <th className="p-2 text-left">Note</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {ledger.length === 0 ? (
                <tr>
                  <td colSpan={5} className="p-4 text-center text-slate-500">
                    No credit transactions recorded yet.
                  </td>
                </tr>
              ) : (
                ledger.map((row) => (
                  <tr key={row.id}>
                    <td className="p-2 font-mono whitespace-nowrap text-slate-600">
                      {new Date(row.created_at).toLocaleString()}
                    </td>
                    <td className="p-2 font-semibold capitalize">{row.entry_type}</td>
                    <td className={`p-2 font-mono font-bold ${row.qty >= 0 ? 'text-emerald-700' : 'text-red-700'}`}>
                      {row.qty > 0 ? `+${row.qty}` : row.qty}
                    </td>
                    <td className="p-2 text-slate-600">{row.actor || '-'}</td>
                    <td className="p-2 text-slate-600">{row.note || '-'}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Invoices */}
      <div className="bg-white border rounded-xl p-5 shadow-sm space-y-3">
        <h3 className="font-bold text-slate-900 text-sm">Invoices</h3>
        <div className="overflow-x-auto">
          <table className="min-w-full text-xs">
            <thead className="bg-slate-100 text-slate-600 uppercase">
              <tr>
                <th className="p-2 text-left">Invoice #</th>
                <th className="p-2 text-left">Issued</th>
                <th className="p-2 text-left">Subtotal (KES)</th>
                <th className="p-2 text-left">VAT (KES)</th>
                <th className="p-2 text-left">Total (KES)</th>
                <th className="p-2 text-left">eTIMS Status</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {invoices.length === 0 ? (
                <tr>
                  <td colSpan={6} className="p-4 text-center text-slate-500">
                    No invoices issued yet.
                  </td>
                </tr>
              ) : (
                invoices.map((inv) => (
                  <tr key={inv.id}>
                    <td className="p-2 font-mono font-semibold text-slate-900">{inv.invoice_number}</td>
                    <td className="p-2 font-mono text-slate-600">{new Date(inv.issued_at).toLocaleDateString()}</td>
                    <td className="p-2 font-mono">{inv.subtotal_kes}</td>
                    <td className="p-2 font-mono">{inv.vat_kes}</td>
                    <td className="p-2 font-mono font-bold">{inv.total_kes}</td>
                    <td className="p-2 font-mono text-slate-500">{inv.etims_status}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
