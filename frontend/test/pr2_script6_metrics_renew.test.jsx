import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import BillingTab from '../components/BillingTab'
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

describe('Script 6 PR2 Frontend (Renew now + Platform Metrics & CSV export)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    global.URL.createObjectURL = vi.fn(() => 'blob:mock')
    global.URL.revokeObjectURL = vi.fn()
  })

  it('triggers POST /admin/billing/renew-now when clicking Renew now on BillingTab', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: ['billing.view', 'billing.manage'] } })
      }
      if (url.includes('/admin/billing/catalog')) {
        return Promise.resolve({
          data: { billing_enabled: true, daraja_enabled: true, paystack_enabled: false, plans: [], packs: [] },
        })
      }
      if (url.includes('/admin/billing/invoices') || url.includes('/admin/billing/payments')) {
        return Promise.resolve({ data: [] })
      }
      if (url.includes('/admin/billing')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            plan: 'starter',
            status: 'active',
            billing_interval: 'monthly',
            balance: 50,
            grace_remaining: 10,
            grace_limit: 10,
            alerts: [],
            ledger: [],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })
    api.post.mockResolvedValueOnce({ data: { payment_id: 99, provider: 'mpesa_daraja', amount_kes: 1000 } })

    render(
      <PermissionProvider>
        <BillingTab tenant="test-clinic" />
      </PermissionProvider>
    )

    const renewBtn = await screen.findByRole('button', { name: /Renew now/i })
    fireEvent.click(renewBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/t/test-clinic/admin/billing/renew-now', {})
    })
  })

  it('renders Platform Metrics tab with conversion, MRR, no-show comparison, and Export CSV', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/platform/billing/metrics/export')) {
        return Promise.resolve({ data: 'Section,TenantSlug,Metric,Value\n' })
      }
      if (url.includes('/platform/billing/metrics')) {
        return Promise.resolve({
          data: {
            from: '2026-11-17',
            to: '2026-12-17',
            trial_to_paid_conversion: { trials_started: 10, converted: 4, rate_percent: 40 },
            limit_hits: { no_credits: 2, grace_use: 3, upgrade_required: 1, total_hits: 6, upgraded_within_14d: 2, upgrade_rate_percent: 50 },
            payment_failure_rate: { total_attempts: 10, failed: 1, failure_rate_percent: 10 },
            revenue: { mrr_kes: 12500, arr_kes: 150000, arpa_kes: 2500, active_paid_clinics: 5, cancelled_in_period: 0, churn_rate_percent: 0, extra_doctor_revenue_kes: 1600 },
            credit_usage_per_clinic: [{ tenant_id: 1, slug: 'city', name: 'City Clinic', granted: 50, spent: 20, expired: 5 }],
            no_show_by_clinic: [{ tenant_id: 1, slug: 'city', name: 'City Clinic', baseline_no_show_percent: 20, current_appointments: 10, current_no_shows: 1, current_no_show_percent: 10, change_percent: -10 }],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    render(<PlatformDashboardPage />)
    await screen.findByText('Platform Overview (Read-Only)')

    fireEvent.click(screen.getByRole('button', { name: /^Metrics$/i }))
    expect(await screen.findByText('KES 12,500')).toBeInTheDocument()
    expect(screen.getByText('40%')).toBeInTheDocument()
    expect(screen.getByText('-10%')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Export CSV/i }))
    await waitFor(() => {
      expect(api.get).toHaveBeenCalledWith(
        expect.stringContaining('/platform/billing/metrics/export'),
        expect.objectContaining({ responseType: 'blob' })
      )
    })
  })
})
