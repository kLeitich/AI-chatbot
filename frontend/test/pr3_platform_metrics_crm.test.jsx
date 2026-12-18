import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PlatformDashboardPage from '../app/platform/dashboard/page'
import api from '../lib/api'
import { captureFirstTouchAttribution, getFirstTouchAttribution, sanitizeAttributionValue } from '../lib/attribution'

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

describe('Attribution helper (6.14)', () => {
  beforeEach(() => {
    window.localStorage.clear()
    window.history.replaceState({}, '', '/')
  })

  it('sanitizes tags and persists valid first-touch without overwriting', () => {
    expect(sanitizeAttributionValue('WhatsApp_Ads')).toBe('whatsapp_ads')
    expect(sanitizeAttributionValue('bad tag!')).toBe('')

    window.history.replaceState({}, '', '/?utm_source=partner_a&utm_campaign=q1_2027&ref=dr_ke')
    captureFirstTouchAttribution()
    expect(getFirstTouchAttribution()).toEqual({
      signup_source: 'partner_a',
      signup_medium: '',
      signup_campaign: 'q1_2027',
      signup_ref: 'dr_ke',
    })

    // Second visit with different tags must NOT overwrite first-touch
    window.history.replaceState({}, '', '/?utm_source=other')
    captureFirstTouchAttribution()
    expect(getFirstTouchAttribution().signup_source).toBe('partner_a')
  })
})

describe('PR3 Platform Metrics & CRM UI (6.18)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.get.mockImplementation((url) => {
      if (url.includes('/platform/tenants')) return Promise.resolve({ data: [] })
      if (url.includes('/platform/users')) return Promise.resolve({ data: [] })
      if (url.includes('/platform/doctors')) return Promise.resolve({ data: [] })
      if (url.includes('/platform/appointments')) return Promise.resolve({ data: { appointments: [], total: 0 } })
      if (url.includes('/platform/audit')) return Promise.resolve({ data: { logs: [], total: 0 } })
      if (url.includes('/platform/security/chatwoot-unsigned')) return Promise.resolve({ data: [] })
      if (url.includes('/platform/metrics/overview')) {
        return Promise.resolve({
          data: {
            from: '2026-11-19',
            to: '2026-12-18',
            mrr_kes: 7500,
            arr_kes: 90000,
            active_clinics_30d: 3,
            bookings_period: 120,
            bookings_prev_period: 100,
            bookings_today: 8,
            gross_margin_pct: 92.5,
            llm_cost_kes: 300,
            error_5xx_pct_15m: 0.2,
            at_risk_mrr_kes: 2500,
            new_signups: 2,
            new_signups_prev: 1,
            no_contact_risk_14d: 1,
            overdue_tasks: 2,
            bookings_sparkline: [{ date: '2026-12-17', value: 5 }, { date: '2026-12-18', value: 8 }],
            alerts: [{ code: 'JOB_OVERDUE', severity: 'critical', title: 'Background job overdue: pending_expiry', detail: 'Last ran 3h ago', tenant_slug: 'alpha-clinic' }],
          },
        })
      }
      if (url.includes('/platform/crm/filters')) return Promise.resolve({ data: [] })
      if (url.includes('/platform/crm/accounts/42')) {
        return Promise.resolve({
          data: {
            account: {
              id: 42, tenant_id: 1, name: 'Alpha Clinic', stage: 'customer', mrr_kes: 2500,
              plan: 'growth', primary_phone: '+254712345678', contacts: [],
              health: { score: 88, label: 'healthy', factors: [{ key: 'booking_trend', label: 'Booking Trend', score: 30, max_score: 30, detail: 'Growing' }] },
            },
            notes: [], tasks: [], timeline: [], billing_summary: { status: 'active', lifetime_rev_kes: 5000, credit_balance: 40 },
            integrations: { google_calendar_enabled: true, whatsapp_chatwoot_enabled: true, chatwoot_webhook_secured: true, whatsapp_templates_approved: 2, whatsapp_templates_total: 4 },
            usage_trend_12w: [{ week_start: '2026-12-14', bookings: 12 }],
            doctors_count: 2, branches_count: 1, price_snapshot: { price_version_id: 1 },
          },
        })
      }
      if (url.includes('/platform/crm/accounts')) {
        return Promise.resolve({
          data: {
            items: [{ id: 42, name: 'Alpha Clinic', stage: 'customer', source: 'direct', plan: 'growth', mrr_kes: 2500, open_task_count: 1, health: { score: 88, label: 'healthy' } }],
            total: 1,
          },
        })
      }
      if (url.includes('/platform/crm/pipeline')) {
        return Promise.resolve({
          data: {
            total_accounts: 1,
            total_pipeline_mrr: 2500,
            columns: [{ stage: 'customer', count: 1, mrr_kes: 2500, cards: [{ id: 42, name: 'Alpha Clinic', stage: 'customer', plan: 'growth', days_since_activity: 2, health: { score: 88, label: 'healthy' } }] }],
          },
        })
      }
      if (url.includes('/platform/crm/tasks')) {
        return Promise.resolve({
          data: { items: [{ id: 9, title: 'Call Alpha Clinic', account_name: 'Alpha Clinic', status: 'open', overdue: true }], total: 1 },
        })
      }
      return Promise.resolve({ data: {} })
    })
    api.post.mockResolvedValue({ data: { id: 1 } })
    api.patch.mockResolvedValue({ data: { id: 42 } })
  })

  it('renders Overview KPIs & alerts, opens Client Profile with no-PII warning, and completes Tasks', async () => {
    render(<PlatformDashboardPage />)
    await screen.findByText('Platform Overview (Read-Only)')

    // Overview tab
    fireEvent.click(screen.getByRole('button', { name: /^Overview$/i }))
    expect(await screen.findByText('KES 7,500')).toBeInTheDocument()
    expect(screen.getByText(/Background job overdue: pending_expiry/i)).toBeInTheDocument()

    // Clients tab & Profile Drawer
    fireEvent.click(screen.getByRole('button', { name: /^Clients$/i }))
    expect(await screen.findByText('Alpha Clinic')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^Open$/i }))
    expect(await screen.findByText(/Do not enter patient information in CRM notes/i)).toBeInTheDocument()
    expect(screen.getByText(/Health Score Formula/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Close profile/i }))

    // Pipeline stage change prompts for required reason
    vi.spyOn(window, 'prompt').mockReturnValue('Upgraded during check-in')
    fireEvent.click(screen.getByRole('button', { name: /^Pipeline$/i }))
    const stageSelect = await screen.findByLabelText(/Move Alpha Clinic stage/i)
    fireEvent.change(stageSelect, { target: { value: 'trial' } })
    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith('/platform/crm/accounts/42', {
        stage: 'trial',
        reason: 'Upgraded during check-in',
        lost_reason: undefined,
      })
    })

    // Tasks tab
    fireEvent.click(screen.getByRole('button', { name: /^Tasks$/i }))
    expect(await screen.findByText('Call Alpha Clinic')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Mark Done/i }))
    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith('/platform/crm/tasks/9', { status: 'done' })
    })
  })
})
