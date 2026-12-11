import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import NotificationsView from '../components/notifications/NotificationsView'

const mockGet = vi.fn()
const mockPost = vi.fn()
const mockPatch = vi.fn()

vi.mock('../lib/api', () => ({
  default: {
    get: (...args) => mockGet(...args),
    post: (...args) => mockPost(...args),
    patch: (...args) => mockPatch(...args),
    put: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('Script 5 Part 3 WhatsApp Templates Frontend', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockResolvedValue(undefined) },
      configurable: true,
    })
  })

  it('renders connection card, Swahili gate, category mismatch, rejection reason, submit, refresh, and copy fallback', async () => {
    mockGet.mockImplementation((url) => {
      if (url.includes('/admin/settings')) {
        return Promise.resolve({
          data: {
            whatsapp_waba_id: 'waba_99',
            whatsapp_phone_number_id: 'phone_88',
            whatsapp_access_token_configured: true,
            whatsapp_access_token_masked: '****xyz9',
          },
        })
      }
      if (url.includes('/admin/notification-templates')) {
        return Promise.resolve({
          data: [
            {
              id: 1,
              event_type: 'appointment_confirmed',
              language: 'sw',
              body: 'Habari {{1}}, miadi yako katika {{2}} ya {{3}} saa {{4}} na {{5}} imethibitishwa.',
              enabled: true,
              whatsapp_status: 'draft',
              needs_native_review: true,
              template_version: 1,
            },
            {
              id: 2,
              event_type: 'appointment_rescheduled',
              language: 'en',
              body: 'Hello {{1}}, your appointment at {{2}} has been moved to {{3}} at {{4}} with {{5}}. If this time does not work, please reply or call {{6}}.',
              enabled: true,
              whatsapp_template_id: 'meta_22',
              whatsapp_template_name: 'booka_appointment_rescheduled_en_v1',
              whatsapp_status: 'REJECTED',
              rejection_reason: 'INVALID_FORMAT',
              category_mismatch: true,
              category_accepted: false,
              whatsapp_category: 'MARKETING',
              needs_native_review: false,
              template_version: 1,
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })

    mockPost.mockImplementation((url) => {
      if (url.endsWith('/admin/whatsapp/test')) {
        return Promise.resolve({ data: { status: 'connected', waba_name: 'Kilimani WABA', graph_version: 'v24.0' } })
      }
      if (url.includes('/review')) {
        return Promise.resolve({ data: { id: 1, needs_native_review: false } })
      }
      if (url.includes('/accept-category')) {
        return Promise.resolve({ data: { id: 2, category_accepted: true } })
      }
      if (url.includes('/submit')) {
        return Promise.resolve({
          data: { id: 2, whatsapp_template_name: 'booka_appointment_rescheduled_en_v2', whatsapp_status: 'PENDING' },
        })
      }
      if (url.endsWith('/refresh')) {
        return Promise.resolve({ data: { refreshed: 1, whatsapp_status: 'APPROVED' } })
      }
      return Promise.resolve({ data: {} })
    })

    render(<NotificationsView tenant="kilimani" canViewNotifications={false} canManageTemplates={true} />)

    expect(await screen.findByText('waba_99')).toBeInTheDocument()
    expect(screen.getByText(/Meta WhatsApp Cloud API Connection/i)).toBeInTheDocument()
    expect(screen.getByText('****xyz9')).toBeInTheDocument()
    expect(screen.getByText('INVALID_FORMAT')).toBeInTheDocument()
    expect(screen.getByText(/MARKETING/i)).toBeInTheDocument()

    // Test connection
    fireEvent.click(screen.getByRole('button', { name: /Test connection/i }))
    expect(await screen.findByText(/Connected to WABA Kilimani WABA/i)).toBeInTheDocument()

    // Swahili template Submit is disabled until reviewed, Mark Native Reviewed unlocks it
    const submitBtn = screen.getByRole('button', { name: /^Submit$/i })
    expect(submitBtn).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: /Mark Native Reviewed/i }))
    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/notification-templates/1/review', { reviewed: true })
    })

    // Accept category mismatch
    fireEvent.click(screen.getByRole('button', { name: /Accept Category Cost/i }))
    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/notification-templates/2/accept-category')
    })

    // Resubmit rejected template
    fireEvent.click(screen.getByRole('button', { name: /Resubmit/i }))
    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/notification-templates/2/submit')
    })

    // Refresh All
    fireEvent.click(screen.getByRole('button', { name: /Refresh All Statuses/i }))
    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/notification-templates/refresh')
    })

    // Copy for Meta Business Manager
    const copyBtns = screen.getAllByRole('button', { name: /Copy for Meta Business Manager/i })
    fireEvent.click(copyBtns[0])
    expect(navigator.clipboard.writeText).toHaveBeenCalled()
  })
})
