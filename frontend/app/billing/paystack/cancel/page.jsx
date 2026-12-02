"use client"
import React, { Suspense } from 'react'
import { useSearchParams } from 'next/navigation'
import Link from 'next/link'

function PaystackCancelContent() {
  const params = useSearchParams()
  const tenant = params.get('tenant') || 'default'
  const reference = params.get('reference') || ''
  const dashboardHref = `/t/${encodeURIComponent(tenant)}/admin/dashboard`

  return (
    <div className="min-h-screen bg-slate-50 grid place-items-center p-4">
      <div className="bg-white border rounded-2xl shadow-sm max-w-md w-full p-6 text-center space-y-4">
        <div className="text-3xl" aria-hidden="true">↩️</div>
        <h1 className="text-lg font-bold text-slate-900">Checkout Cancelled</h1>
        <p className="text-xs text-slate-600">
          Your Paystack checkout{reference ? ` (${reference})` : ''} was cancelled before completion. No credits were charged.
        </p>
        <Link
          href={dashboardHref}
          className="inline-block px-4 py-2 rounded-lg bg-slate-900 text-white text-xs font-semibold hover:bg-slate-800"
        >
          Return to Billing
        </Link>
      </div>
    </div>
  )
}

export default function PaystackCancelPage() {
  return (
    <Suspense fallback={<div className="min-h-screen grid place-items-center text-sm text-slate-500">Loading...</div>}>
      <PaystackCancelContent />
    </Suspense>
  )
}
