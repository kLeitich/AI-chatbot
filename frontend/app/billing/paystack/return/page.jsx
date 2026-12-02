"use client"
import React, { Suspense, useEffect, useState } from 'react'
import { useSearchParams } from 'next/navigation'
import Link from 'next/link'
import api from '../../../../lib/api'

function PaystackReturnContent() {
  const params = useSearchParams()
  const tenant = params.get('tenant') || 'default'
  const reference = params.get('reference') || params.get('trxref') || ''
  const explicitStatus = params.get('status') || ''

  const [state, setState] = useState(explicitStatus === 'cancelled' ? 'cancelled' : 'verifying')
  const [payment, setPayment] = useState(null)
  const [error, setError] = useState('')

  useEffect(() => {
    if (explicitStatus === 'cancelled') {
      setState('cancelled')
      return
    }
    if (!reference) {
      setState('missing')
      return
    }
    let active = true
    api
      .get(`/t/${encodeURIComponent(tenant)}/admin/billing/paystack/verify`, {
        params: { reference },
      })
      .then((res) => {
        if (!active) return
        const p = res?.data
        setPayment(p || null)
        if (p?.status === 'succeeded') setState('succeeded')
        else if (p?.status === 'failed' || p?.status === 'amount_mismatch' || p?.status === 'expired') {
          setState('failed')
          setError(p?.result_desc || `Payment ${p?.status}`)
        } else {
          setState('pending')
        }
      })
      .catch((err) => {
        if (!active) return
        setState('error')
        setError(err?.response?.data?.message || 'Could not verify Paystack transaction.')
      })

    return () => {
      active = false
    }
  }, [tenant, reference, explicitStatus])

  const dashboardHref = `/t/${encodeURIComponent(tenant)}/admin/dashboard`

  return (
    <div className="min-h-screen bg-slate-50 grid place-items-center p-4">
      <div className="bg-white border rounded-2xl shadow-sm max-w-md w-full p-6 text-center space-y-4">
        <h1 className="text-lg font-bold text-slate-900">Paystack Checkout Return</h1>

        {state === 'verifying' && (
          <p className="text-sm text-slate-600">Verifying your Paystack payment...</p>
        )}

        {state === 'succeeded' && (
          <>
            <div className="text-3xl" aria-hidden="true">✅</div>
            <p className="text-sm font-semibold text-emerald-700">Payment Verified & Credits Added</p>
            <p className="text-xs text-slate-600">
              Reference: <span className="font-mono">{payment?.provider_ref || reference}</span> · Amount: KES {payment?.amount_kes ?? '-'}
            </p>
          </>
        )}

        {state === 'cancelled' && (
          <>
            <div className="text-3xl" aria-hidden="true">↩️</div>
            <p className="text-sm font-semibold text-slate-700">Payment Cancelled</p>
            <p className="text-xs text-slate-500">No charge was completed. You can retry checkout anytime from Billing.</p>
          </>
        )}

        {(state === 'failed' || state === 'error' || state === 'pending' || state === 'missing') && (
          <>
            <div className="text-3xl" aria-hidden="true">⚠️</div>
            <p className="text-sm font-semibold text-amber-800">
              {state === 'pending' ? 'Payment Still Pending' : state === 'missing' ? 'Missing Transaction Reference' : 'Payment Verification Issue'}
            </p>
            {error && <p className="text-xs text-red-700">{error}</p>}
          </>
        )}

        <div className="pt-2">
          <Link
            href={dashboardHref}
            className="inline-block px-4 py-2 rounded-lg bg-slate-900 text-white text-xs font-semibold hover:bg-slate-800"
          >
            Back to Clinic Dashboard
          </Link>
        </div>
      </div>
    </div>
  )
}

export default function PaystackReturnPage() {
  return (
    <Suspense fallback={<div className="min-h-screen grid place-items-center text-sm text-slate-500">Loading...</div>}>
      <PaystackReturnContent />
    </Suspense>
  )
}
