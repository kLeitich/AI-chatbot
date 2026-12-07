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
    <div className="min-h-screen bg-[#F5F5F0] grid place-items-center p-4">
      <div className="bg-white border border-[#E6E7EB] rounded-2xl shadow-card max-w-md w-full p-8 text-center space-y-4">
        <div className="text-3xl" aria-hidden="true">↩️</div>
        <h1 className="text-lg font-bold text-[#171923]">Checkout Cancelled</h1>
        <p className="text-xs text-[#707582]">
          Your Paystack checkout{reference ? ` (${reference})` : ''} was cancelled before completion. No credits were charged.
        </p>
        <Link
          href={dashboardHref}
          className="inline-block px-5 py-2.5 rounded-xl bg-[#304BFF] text-white text-xs font-semibold hover:bg-[#243CE0] transition shadow-sm"
        >
          Return to Billing
        </Link>
      </div>
    </div>
  )
}

export default function PaystackCancelPage() {
  return (
    <Suspense fallback={<div className="min-h-screen bg-[#F5F5F0] grid place-items-center text-sm text-[#707582]">Loading...</div>}>
      <PaystackCancelContent />
    </Suspense>
  )
}
