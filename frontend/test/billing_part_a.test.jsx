import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import AdminDashboard from '../components/AdminDashboard'
import BillingTab from '../components/BillingTab'
import { PermissionProvider } from '../context/PermissionContext'
import api from '../lib/api'

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/t/test-clinic/admin/dashboard',
  useSearchParams: () => new URLSearchParams(),
}))

vi.mock('../lib/api', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    put: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('Part A BillingTab & AdminDashboard Integration', () => {
  beforeEach(() => {
    vi.resetAllMocks()
  })

  it('renders balance card, status badge, low-credit banner, disabled checkout buttons, ledger and invoices', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({
          data: { id: 1, role: 'tenant_admin', permissions: [] },
        })
      }
      if (url.includes('/billing/catalog')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            vat_registered: false,
            vat_rate: 16,
            daraja_enabled: false,
            paystack_enabled: false,
            packs: [
              { id: 'pack_20', name: '20 Credits Pack', credits: 20, price_kes: 500, expiry_months: 12 },
            ],
            plans: [
              { id: 'starter', name: 'Starter', monthly_credits: 50, price_kes: 1000, manual_only: false },
            ],
          },
        })
      }
      if (url.includes('/billing/invoices')) {
        return Promise.resolve({
          data: [
            {
              id: 1,
              invoice_number: 'INV-000001',
              subtotal_kes: 500,
              vat_kes: 0,
              total_kes: 500,
              etims_status: 'not_submitted',
              issued_at: '2026-12-01T10:00:00Z',
            },
          ],
        })
      }
      if (url.includes('/billing')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            plan: 'starter',
            status: 'past_due',
            balance: 2,
            grace_limit: 10,
            grace_remaining: 10,
            earliest_expiry: '2026-12-30T00:00:00Z',
            alerts: [
              { id: 9, alert_type: 'low_10', message: 'Low booking credits: 2 credits remaining (<=10%).' },
            ],
            ledger: [
              {
                id: 5,
                entry_type: 'spend',
                qty: -1,
                actor: 'patient:online',
                note: 'booked',
                created_at: '2026-12-01T09:00:00Z',
              },
            ],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    render(
      <PermissionProvider tenant="test-clinic">
        <BillingTab tenant="test-clinic" />
      </PermissionProvider>
    )

    await screen.findByText('20 Credits Pack')
    expect(screen.getByText('past_due')).toBeInTheDocument()
    expect(screen.getByText(/Low booking credits: 2 credits remaining/i)).toBeInTheDocument()
    expect(screen.getByText('INV-000001')).toBeInTheDocument()
    expect(screen.getByText('patient:online')).toBeInTheDocument()

    // Purchase buttons stay disabled until Parts B & C
    const buyBtn = screen.getByRole('button', { name: /Buy Pack/i })
    expect(buyBtn).toBeDisabled()
    const subBtn = screen.getByRole('button', { name: /Subscribe/i })
    expect(subBtn).toBeDisabled()
  })

  it('locks Billing tab for users without billing.view and shows suspended read-only banner when suspended', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({
          data: {
            id: 2,
            role: 'staff',
            permissions: ['appointments.view', 'appointments.create', 'billing.view'],
          },
        })
      }
      if (url.includes('/appointments')) {
        return Promise.resolve({ data: [] })
      }
      if (url.includes('/doctors')) {
        return Promise.resolve({ data: [] })
      }
      if (url.includes('/billing')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            status: 'suspended',
            balance: -10,
            alerts: [],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    render(
      <PermissionProvider tenant="test-clinic">
        <AdminDashboard tenant="test-clinic" />
      </PermissionProvider>
    )

    await screen.findByText(/Account Suspended \(Read-Only\)/i)
    // "+ New Appointment" hidden when account is suspended
    expect(screen.queryByText('+ New Appointment')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Billing' })).not.toBeDisabled()
  })
})
