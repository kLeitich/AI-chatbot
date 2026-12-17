import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import BillingTab from '../components/BillingTab'
import DoctorManagement from '../components/DoctorManagement'
import PlatformDashboardPage from '../app/platform/dashboard/page'
import api from '../lib/api'
import { PermissionProvider } from '../context/PermissionContext'

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/t/test-clinic/admin/dashboard',
  useSearchParams: () => new URLSearchParams(),
}))

vi.mock('../lib/api', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('Script 6 PR1 Frontend (Pricing Tab, Annual Billing, Extra Doctors, 14-Day Trial)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('supports BillingTab annual toggle savings, doctor usage summary, and price change notice', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: ['billing.view', 'billing.manage'] } })
      }
      if (url.includes('/admin/billing/catalog')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            daraja_enabled: true,
            paystack_enabled: true,
            plans: [
              { id: 'starter', name: 'Starter', monthly_kes: 1000, annual_kes: 10000, credits_per_month: 50, included_doctors: 1, extra_doctor_kes: null, manual_only: false },
              { id: 'growth', name: 'Growth', monthly_kes: 2500, annual_kes: 25000, credits_per_month: 150, included_doctors: 3, extra_doctor_kes: 800, manual_only: false },
            ],
            packs: [],
          },
        })
      }
      if (url.includes('/admin/billing/invoices') || url.includes('/admin/billing/payments')) {
        return Promise.resolve({ data: [] })
      }
      if (url.includes('/admin/billing')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            plan: 'growth',
            status: 'active',
            billing_interval: 'monthly',
            balance: 150,
            grace_remaining: 10,
            grace_limit: 10,
            doctors: { doctors_used: 4, included_doctors: 3, extra_doctors: 1, extra_doctor_kes: 800, extra_monthly_kes: 800 },
            price_change_notice: 'Upcoming pricing update: Growth moves to KES 2800/mo on 2027-02-01.',
            alerts: [],
            ledger: [],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    render(
      <PermissionProvider>
        <BillingTab tenant="test-clinic" />
      </PermissionProvider>
    )

    expect(await screen.findByText(/Upcoming pricing update: Growth moves/i)).toBeInTheDocument()
    expect(screen.getByTestId('billing-doctors-usage')).toHaveTextContent('4 / 3 included')

    // Switch to Annual toggle -> shows annual KES 25000/yr & savings
    fireEvent.click(screen.getByRole('button', { name: /Annual · Save 2 mo/i }))
    expect(await screen.findByText(/Annual Plans \(2 Months Free\)/i)).toBeInTheDocument()
    expect(screen.getByText(/Save KES 5,000\/yr vs monthly/i)).toBeInTheDocument()
    expect(screen.getByText(/KES 25000\/yr/i)).toBeInTheDocument()
  })

  it('handles EXTRA_DOCTOR_CONFIRM_REQUIRED in DoctorManagement and retries with confirm_extra_doctor=true', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: ['doctors.view', 'doctors.manage'] } })
      }
      if (url.includes('/admin/doctors')) {
        return Promise.resolve({ data: [] })
      }
      if (url.includes('/admin/branches')) {
        return Promise.resolve({ data: [] })
      }
      return Promise.resolve({ data: [] })
    })

    api.post
      .mockRejectedValueOnce({
        response: {
          status: 409,
          data: {
            code: 'EXTRA_DOCTOR_CONFIRM_REQUIRED',
            message: 'Adding an extra doctor adds KES 800/month at your next renewal.',
            extra_doctor: {
              requires_confirmation: true,
              requires_checkout: false,
              extra_doctor_kes: 800,
              message: 'Adding an extra doctor adds KES 800/month at your next renewal.',
            },
          },
        },
      })
      .mockResolvedValueOnce({ data: { id: 5, name: 'Dr. Fourth' } })

    render(
      <PermissionProvider>
        <DoctorManagement tenant="test-clinic" />
      </PermissionProvider>
    )

    const nameInput = await screen.findByPlaceholderText(/Dr\. Jane Smith/i)
    fireEvent.change(nameInput, { target: { value: 'Dr. Fourth' } })
    fireEvent.click(screen.getByRole('button', { name: /Add Doctor/i }))

    expect(await screen.findByText(/Extra Doctor Seat Confirmation Required/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Confirm & Add \(\+KES 800\/mo\)/i }))

    await waitFor(() => {
      expect(api.post).toHaveBeenLastCalledWith(
        '/t/test-clinic/admin/doctors',
        expect.objectContaining({ name: 'Dr. Fourth', confirm_extra_doctor: true })
      )
    })
  })

  it('supports Platform Pricing tab with stale banner, impact preview, and typed confirmation', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/platform/pricebook')) {
        return Promise.resolve({
          data: {
            stale_price_book_banner: true,
            days_since_last_change: 400,
            active: {
              id: 1,
              status: 'active',
              effective_from: '2025-01-01T00:00:00Z',
              data: {
                plans: [
                  { key: 'starter', name: 'Starter', monthly_kes: 1000, annual_kes: 10000, credits_per_month: 50, included_doctors: 1, extra_doctor_kes: null },
                ],
                packs: [{ key: 'pack_20', name: '20 Credits', credits: 20, price_kes: 500 }],
                trial: { days: 14, credits: 10, max_wait_days: 30 },
              },
            },
            versions: [{ id: 1, status: 'active', effective_from: '2025-01-01T00:00:00Z', note: 'Seed v1' }],
          },
        })
      }
      if (url.includes('/platform/billing/tenants')) {
        return Promise.resolve({ data: { tenants: [{ tenant_id: 1, plan: 'starter', status: 'active', billing_interval: 'monthly' }] } })
      }
      if (url.includes('/platform/billing/plans')) {
        return Promise.resolve({ data: { plans: [], packs: [], trial_days: 14 } })
      }
      return Promise.resolve({ data: [] })
    })
    api.post.mockResolvedValueOnce({ data: { version: { id: 2, status: 'active' } } })

    render(<PlatformDashboardPage />)
    await screen.findByText('Platform Overview (Read-Only)')

    fireEvent.click(screen.getByRole('button', { name: /^Pricing$/i }))
    expect(await screen.findByText(/not been updated in over 12 months/i)).toBeInTheDocument()

    const starterMonthly = await screen.findByLabelText('starter monthly_kes')
    fireEvent.change(starterMonthly, { target: { value: '1200' } })
    expect(screen.getByTestId('pricing-impact-preview')).toHaveTextContent('+KES 200')

    fireEvent.change(screen.getByLabelText(/Type "CHANGE PRICES"/i), { target: { value: 'CHANGE PRICES' } })
    fireEvent.change(screen.getByLabelText(/Audit Reason/i), { target: { value: 'Annual price index update for clinics' } })
    fireEvent.click(screen.getByRole('button', { name: /Publish Price Book/i }))

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/platform/pricebook',
        expect.objectContaining({
          typed_confirmation: 'CHANGE PRICES',
          reason: 'Annual price index update for clinics',
        })
      )
    })
  })
})
