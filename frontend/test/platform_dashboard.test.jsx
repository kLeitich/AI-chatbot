import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PlatformDashboardPage from '../app/platform/dashboard/page'
import api from '../lib/api'

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/platform/dashboard',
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

describe('Platform Dashboard (Strictly Read-Only)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.get.mockImplementation((url) => {
      if (url.includes('/platform/tenants')) {
        return Promise.resolve({
          data: [
            {
              id: 1,
              name: 'City Health Clinic',
              slug: 'city-health',
              emergency_number: '999',
              emergency_message: 'Emergency line active',
              user_count: 5,
              appointment_count: 42,
              created_at: '2026-01-01',
            },
          ],
        })
      }
      if (url.includes('/platform/users')) {
        return Promise.resolve({
          data: [
            { id: 10, email: 'admin@cityhealth.com', role: 'tenant_admin', status: 'active', tenant_id: 1, created_at: '2026-01-01' },
          ],
        })
      }
      if (url.includes('/platform/doctors')) {
        return Promise.resolve({
          data: [
            { id: 101, name: 'Dr. Sarah', specialty: 'General', tenant_id: 1, active: true },
          ],
        })
      }
      if (url.includes('/platform/appointments')) {
        return Promise.resolve({
          data: { appointments: [], total: 0, page: 1, limit: 20 },
        })
      }
      if (url.includes('/platform/audit')) {
        return Promise.resolve({
          data: { logs: [], total: 0, page: 1, limit: 50 },
        })
      }
      if (url.includes('/platform/billing/tenants')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            trial_days: 7,
            tenants: [
              {
                tenant_id: 1,
                name: 'City Health Clinic',
                slug: 'city-health',
                plan: 'starter',
                status: 'past_due',
                balance: 0,
                grace_debt: 3,
                expiring_soon_credits: 0,
                whatsapp_connected: true,
              },
            ],
          },
        })
      }
      if (url.includes('/platform/security/chatwoot-unsigned')) {
        return Promise.resolve({
          data: [
            {
              tenant_id: 1,
              slug: 'city-health',
              name: 'City Health Clinic',
              webhook_configured: false,
              enforcement_mode: 'log',
              unsigned_count_24h: 4,
              last_unsigned_at: '2026-12-08T10:00:00Z',
            },
          ],
        })
      }
      if (url.includes('/platform/billing/plans')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            trial_days: 14,
            plans: [
              { id: 'free', name: '14-Day Free Trial', monthly_credits: 10, price_kes: 0, subscriber_count: 0 },
              { id: 'starter', name: 'Starter', monthly_credits: 50, price_kes: 1000, subscriber_count: 1 },
            ],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })
  })

  it('renders read-only views, executes ONLY GET calls, and provides zero mutation controls on non-billing tabs', async () => {
    render(<PlatformDashboardPage />)

    await screen.findByText('Platform Overview (Read-Only)')
    expect(screen.getAllByText('City Health Clinic').length).toBeGreaterThanOrEqual(1)
    expect(await screen.findByText(/WhatsApp Webhook Security \(Rollout Monitor\)/i)).toBeInTheDocument()
    expect(screen.getByText(/WhatsApp webhook not secured/i)).toBeInTheDocument()

    // Switch through all tabs
    const usersTab = screen.getByRole('button', { name: /Users/i })
    fireEvent.click(usersTab)
    await screen.findByText('admin@cityhealth.com')

    const doctorsTab = screen.getByRole('button', { name: /Doctors/i })
    fireEvent.click(doctorsTab)
    await screen.findByText('Dr. Sarah')

    const appointmentsTab = screen.getByRole('button', { name: /Appointments/i })
    fireEvent.click(appointmentsTab)
    await screen.findByText(/No appointments found/i)

    const auditTab = screen.getByRole('button', { name: /Audit Logs/i })
    fireEvent.click(auditTab)
    await screen.findByText(/No audit records found/i)

    // Confirm that NO mutation calls were ever made
    expect(api.post).not.toHaveBeenCalled()
    expect(api.put).not.toHaveBeenCalled()
    expect(api.patch).not.toHaveBeenCalled()
    expect(api.delete).not.toHaveBeenCalled()

    // Confirm that only GET calls were made
    expect(api.get).toHaveBeenCalled()

    // Verify no mutation buttons exist on any non-billing view (e.g. Save, Create, Add, Edit, Delete, Update)
    const allButtons = screen.getAllByRole('button')
    for (const btn of allButtons) {
      const text = btn.textContent.toLowerCase()
      expect(text).not.toMatch(/^(add|create|edit|delete|update|save|deactivate|remove)/i)
    }
  })

  it('supports Billing tab with Adjust modal requiring min 10-char reason and calling POST /platform/billing/tenants/:id/adjust', async () => {
    api.post.mockResolvedValueOnce({ data: { tenant_id: 1, balance: 20 } })
    render(<PlatformDashboardPage />)

    await screen.findByText('Platform Overview (Read-Only)')
    fireEvent.click(screen.getByRole('button', { name: /Billing/i }))

    await screen.findByText('City Health Clinic')
    expect(screen.getByText(/Subscription Plans & 14-Day Trial Overview/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^Adjust$/i }))

    await screen.findByText(/Adjust Billing: City Health Clinic/i)
    expect(screen.getByRole('option', { name: /Start \/ Reset 14-Day Trial/i })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: /Set Subscription Status/i })).toBeInTheDocument()
    const reasonInput = screen.getByLabelText(/Reason \*/i)
    fireEvent.change(reasonInput, { target: { value: 'short' } })
    fireEvent.click(screen.getByRole('button', { name: /Apply Adjustment/i }))
    await screen.findByText(/at least 10 characters/i)
    expect(api.post).not.toHaveBeenCalled()

    fireEvent.change(reasonInput, { target: { value: 'Goodwill onboarding grant for clinic' } })
    fireEvent.click(screen.getByRole('button', { name: /Apply Adjustment/i }))

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/platform/billing/tenants/1/adjust',
        expect.objectContaining({
          type: 'grant_credits',
          quantity: 20,
          reason: 'Goodwill onboarding grant for clinic',
        })
      )
    })
  })
})

