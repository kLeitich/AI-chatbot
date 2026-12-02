import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import BillingTab from '../components/BillingTab'
import PaystackReturnPage from '../app/billing/paystack/return/page'
import { PermissionProvider } from '../context/PermissionContext'
import api from '../lib/api'

vi.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams('tenant=clinic-c&reference=psk_test_ref_1'),
}))

vi.mock('../lib/api', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
  },
}))

const paystackCatalog = {
  packs: [
    { id: 'pack_20', name: '20 Credits Pack', credits: 20, price_kes: 500, expiry_months: 12 },
  ],
  plans: [
    { id: 'starter', name: 'Starter', monthly_credits: 50, price_kes: 1000, manual_only: false },
  ],
  billing_enabled: true,
  daraja_enabled: false,
  paystack_enabled: true,
  payment_options: {
    card: true,
    mpesa: true,
    card_provider: 'paystack',
    mpesa_provider: 'paystack',
  },
}

const activePaystackOverview = {
  billing_enabled: true,
  plan: 'starter',
  status: 'active',
  subscription: {
    plan: 'starter',
    status: 'active',
    provider: 'paystack',
    provider_ref: 'SUB_mock_1',
  },
  balance: 50,
  grace_limit: 10,
  grace_remaining: 10,
  alerts: [],
  lots: [],
  ledger: [],
}

describe('BillingTab & Return Page Part C Paystack', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.open = vi.fn()
  })

  it('shows Pay by card and Pay with M-Pesa (routed to Paystack when Daraja disabled) and polls Paystack checkout', async () => {
    let polls = 0
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: [] } })
      if (url.endsWith('/billing')) return Promise.resolve({ data: activePaystackOverview })
      if (url.endsWith('/billing/catalog')) return Promise.resolve({ data: paystackCatalog })
      if (url.endsWith('/billing/invoices')) return Promise.resolve({ data: [] })
      if (url.endsWith('/billing/payments')) return Promise.resolve({ data: [] })
      if (url.endsWith('/billing/payments/88')) {
        polls += 1
        return Promise.resolve({
          data: polls < 2 ? { id: 88, status: 'pending' } : { id: 88, status: 'succeeded', receipt_number: 'PSK-999' },
        })
      }
      return Promise.resolve({ data: [] })
    })

    api.post.mockResolvedValueOnce({
      data: {
        payment_id: 88,
        reference: 'psk_ref_88',
        authorization_url: 'https://checkout.paystack.com/psk_ref_88',
        status: 'pending',
      },
    })

    render(
      <PermissionProvider tenant="clinic-c">
        <BillingTab tenant="clinic-c" pollIntervalMs={10} pollTimeoutMs={500} />
      </PermissionProvider>
    )

    const cardBtn = await screen.findByRole('button', { name: /Pay by card/i })
    expect(screen.getByRole('button', { name: /Pay with M-Pesa/i })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Subscribe by card/i })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Update Card/i })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Cancel Subscription/i })).toBeInTheDocument()

    fireEvent.click(cardBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/t/clinic-c/admin/billing/checkout/paystack', {
        kind: 'pack',
        item: 'pack_20',
        channel: 'card',
      })
    })

    await waitFor(() => {
      expect(screen.getByText(/Payment Succeeded!/i)).toBeInTheDocument()
    })
    expect(screen.getByText(/PSK-999/i)).toBeInTheDocument()
  })

  it('routes Paystack return page verification cleanly', async () => {
    api.get.mockResolvedValueOnce({
      data: { status: 'succeeded', provider_ref: 'psk_test_ref_1', amount_kes: 500 },
    })

    render(<PaystackReturnPage />)

    await waitFor(() => {
      expect(screen.getByText(/Payment Verified & Credits Added/i)).toBeInTheDocument()
    })
    expect(screen.getByText(/psk_test_ref_1/i)).toBeInTheDocument()
  })
})
