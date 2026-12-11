import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import AppointmentDetailDrawer from '../components/appointments/AppointmentDetailDrawer'
import NotificationsView from '../components/notifications/NotificationsView'

const mockGet = vi.fn()
const mockPatch = vi.fn()

vi.mock('../lib/api', () => ({
  default: {
    get: (...args) => mockGet(...args),
    post: vi.fn(),
    patch: (...args) => mockPatch(...args),
    put: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('Script 5 Part 1 & Part 2 Frontend Controls', () => {
  beforeEach(() => {
    vi.resetAllMocks()
  })

  it('AppointmentDetailDrawer shows Confirm/Decline for pending bookings, confirmed metadata, and notifications timeline', async () => {
    mockGet.mockImplementation((url) => {
      if (url.includes('/notifications')) {
        return Promise.resolve({
          data: {
            opted_out: true,
            notifications: [
              {
                id: 1,
                event_type: 'appointment_confirmed',
                channel: 'whatsapp_session',
                status: 'sent',
                sent_at: '2026-12-10T09:00:00Z',
              },
            ],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    const onConfirm = vi.fn()
    const onDecline = vi.fn()

    render(
      <AppointmentDetailDrawer
        tenant="kilimani"
        appointment={{
          id: 42,
          patient_name: 'Amina Hassan',
          doctor: 'Dr. Kim',
          date: '2026-12-20',
          time: '10:30',
          status: 'pending',
          confirmed_at: '2026-12-10T08:30:00Z',
          confirmation_method: 'staff',
          confirmed_by_user_id: 7,
        }}
        canConfirm={true}
        onConfirm={onConfirm}
        onDecline={onDecline}
        onClose={vi.fn()}
      />
    )

    expect(await screen.findByText(/appointment_confirmed/i)).toBeInTheDocument()
    expect(screen.getByText(/Opted Out/i)).toBeInTheDocument()
    expect(screen.getByText(/by staff #7/i)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Confirm Booking/i }))
    expect(onConfirm).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByRole('button', { name: /Decline Request/i }))
    expect(onDecline).toHaveBeenCalledWith(expect.objectContaining({ id: 42 }), 'clinic')
  })

  it('NotificationsView supports unreachable call-back links and template variable validation/preview', async () => {
    mockGet.mockImplementation((url, cfg) => {
      if (url.includes('/admin/notifications')) {
        if (cfg?.params?.unreachable === 'true') {
          return Promise.resolve({
            data: [
              {
                id: 11,
                appointment_id: 88,
                patient_name: 'Grace Wanjiku',
                event_type: 'doctor_unavailable',
                channel: 'none',
                status: 'unreachable',
                contact_phone: '+254712345678',
                opted_out: false,
                created_at: '2026-12-10T10:00:00Z',
              },
            ],
          })
        }
        return Promise.resolve({
          data: [
            {
              id: 10,
              appointment_id: 87,
              patient_name: 'John Otieno',
              event_type: 'appointment_confirmed',
              channel: 'whatsapp_session',
              status: 'sent',
              to_masked: '*********901',
              opted_out: true,
              sent_at: '2026-12-10T09:15:00Z',
            },
          ],
        })
      }
      if (url.includes('/admin/notification-templates')) {
        return Promise.resolve({
          data: [
            {
              id: 5,
              event_type: 'appointment_confirmed',
              language: 'sw',
              body: 'Habari {{1}}, miadi yako katika {{2}} ya {{3}} saa {{4}} na {{5}} imethibitishwa.',
              enabled: true,
              whatsapp_status: 'draft',
              needs_native_review: true,
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })
    mockPatch.mockResolvedValue({ data: { id: 5 } })

    render(<NotificationsView tenant="kilimani" canViewNotifications={true} canManageTemplates={true} />)

    expect(await screen.findByText('John Otieno')).toBeInTheDocument()
    expect(screen.getByText(/Opted Out \(STOP\/ACHA\)/i)).toBeInTheDocument()

    // Click Unreachable quick filter
    fireEvent.click(screen.getByRole('button', { name: /Unreachable \(Call Manually\)/i }))
    const callLink = await screen.findByRole('link', { name: /Call \+254712345678/i })
    expect(callLink).toHaveAttribute('href', 'tel:+254712345678')

    // Switch to Message Templates
    fireEvent.click(screen.getByRole('button', { name: /Message Templates/i }))
    expect(await screen.findByText(/Needs Native Review/i)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Edit & Preview/i }))
    const textarea = screen.getByRole('textbox')
    fireEvent.change(textarea, { target: { value: 'Habari {{1}} only missing vars' } })
    expect(await screen.findByText(/Missing required placeholder \{\{2\}\}/i)).toBeInTheDocument()

    fireEvent.change(textarea, {
      target: { value: 'Habari {{1}}, miadi yako {{2}} tarehe {{3}} saa {{4}} na {{5}} iko sawa.' },
    })
    await waitFor(() => {
      expect(screen.getByText(/Amina Hassan/i)).toBeInTheDocument()
    })
  })
})
