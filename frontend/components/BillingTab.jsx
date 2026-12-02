"use client"
import React, { useEffect, useState, useCallback } from 'react'
import api from '../lib/api'
import { usePermissions } from '../context/PermissionContext'

const STATUS_BADGE = {
  active: 'bg-emerald-100 text-emerald-800',
  past_due: 'bg-amber-100 text-amber-800',
  suspended: 'bg-red-100 text-red-800',
  cancelled: 'bg-slate-200 text-slate-700',
}

export default function BillingTab({ tenant = 'default' }) {
  const { can, user } = usePermissions()
  const isTenantAdmin = user?.role === 'tenant_admin'
  const canViewBilling = isTenantAdmin || can('billing.view')
  const canManageBilling = isTenantAdmin || can('billing.manage')

  const [billing, setBilling] = useState(null)
  const [catalog, setCatalog] = useState(null)
  const [invoices, setInvoices] = useState([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const loadBilling = useCallback(async () => {
    if (!canViewBilling) return
    setLoading(true)
    setError('')
    try {
      const [sumRes, catRes, invRes] = await Promise.all([
        api.get(`/t/${tenant}/admin/billing`),
        api.get(`/t/${tenant}/admin/billing/catalog`),
        api.get(`/t/${tenant}/admin/billing/invoices`),
      ])
      setBilling(sumRes.data || null)
      setCatalog(catRes.data || null)
      setInvoices(Array.isArray(invRes.data) ? invRes.data : [])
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
  const planName = billing?.plan && billing.plan !== 'free' ? billing.plan : 'Pay-as-you-go'
  const balance = Number(billing?.balance ?? 0)
  const graceRemaining = Number(billing?.grace_remaining ?? 10)
  const alerts = Array.isArray(billing?.alerts) ? billing.alerts : []
  const ledger = Array.isArray(billing?.ledger) ? billing.ledger : []
  const packs = Array.isArray(catalog?.packs) ? catalog.packs : []
  const plans = Array.isArray(catalog?.plans) ? catalog.plans : []
  const onlineCheckoutReady = Boolean(catalog?.daraja_enabled || catalog?.paystack_enabled)

  return (
    <div className="space-y-6">
      {!billing?.billing_enabled && (
        <div className="bg-slate-100 border border-slate-200 rounded-xl px-4 py-3 text-xs text-slate-700">
          Billing enforcement is currently disabled (`BILLING_ENABLED=false`). Online booking remains unrestricted while viewing the credit catalogue.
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
          <div className="flex items-center gap-2">
            <span className="text-xl font-bold text-slate-900 capitalize">{planName}</span>
            <span className={`px-2.5 py-0.5 rounded-full text-xs font-bold uppercase ${STATUS_BADGE[status] || STATUS_BADGE.active}`}>
              {status}
            </span>
          </div>
          {billing?.subscription?.period_end && new Date(billing.subscription.period_end).getFullYear() > 1970 && (
            <div className="text-xs text-slate-500">
              Period ends: {new Date(billing.subscription.period_end).toLocaleDateString()}
            </div>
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

      {/* Catalogue: Credit Packs & Monthly Plans (Buying disabled until Parts B & C) */}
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
              <div key={pack.id} className="border rounded-lg p-3 flex items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-semibold text-slate-900">{pack.name}</div>
                  <div className="text-xs text-slate-500">
                    {pack.credits} credits · Expires in {pack.expiry_months} months
                  </div>
                </div>
                <div className="flex items-center gap-3">
                  <span className="text-sm font-bold text-slate-900">KES {pack.price_kes}</span>
                  <button
                    type="button"
                    disabled={!onlineCheckoutReady || !canManageBilling}
                    title={
                      !onlineCheckoutReady
                        ? 'Payment providers will be enabled in Parts B and C'
                        : 'Requires billing.manage permission'
                    }
                    className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-blue-600 text-white disabled:bg-slate-200 disabled:text-slate-500 disabled:cursor-not-allowed"
                  >
                    Buy Pack
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>

        <div className="bg-white border rounded-xl p-5 shadow-sm space-y-3">
          <div className="flex items-center justify-between border-b pb-2">
            <div>
              <h3 className="font-bold text-slate-900 text-sm">Monthly Plans</h3>
              <p className="text-xs text-slate-500">Monthly credits reset at period end and spend first.</p>
            </div>
          </div>
          <div className="space-y-2">
            {plans.map((pl) => (
              <div key={pl.id} className="border rounded-lg p-3 flex items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-semibold text-slate-900">{pl.name}</div>
                  <div className="text-xs text-slate-500">
                    {pl.manual_only ? 'Custom allocation (manual onboarding)' : `${pl.monthly_credits} booking credits / month`}
                  </div>
                </div>
                <div className="flex items-center gap-3">
                  <span className="text-sm font-bold text-slate-900">
                    {pl.manual_only ? 'Custom' : `KES ${pl.price_kes}/mo`}
                  </span>
                  <button
                    type="button"
                    disabled={pl.manual_only || !onlineCheckoutReady || !canManageBilling}
                    title={
                      pl.manual_only
                        ? 'Contact support for Group plan setup'
                        : !onlineCheckoutReady
                          ? 'Payment providers will be enabled in Parts B and C'
                          : 'Requires billing.manage permission'
                    }
                    className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-900 text-white disabled:bg-slate-200 disabled:text-slate-500 disabled:cursor-not-allowed"
                  >
                    {pl.manual_only ? 'Contact Sales' : 'Subscribe'}
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>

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
