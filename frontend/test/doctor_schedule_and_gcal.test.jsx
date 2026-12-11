import React from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, cleanup, within } from '@testing-library/react'
import IntegrationsSettings from '../components/IntegrationsSettings'
import DoctorScheduleView from '../components/calendar/DoctorScheduleView'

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

describe('Script 5 Part 4 & Part 5 Frontend (GCal Detail Level & Doctor Schedule)', () => {
  beforeEach(() => {
    vi.resetAllMocks()
  })

  afterEach(() => {
    cleanup()
  })

  it('IntegrationsSettings explains minimal default and requires privacy ack checkbox for Full mode', async () => {
    mockGet.mockImplementation((url) => {
      if (url.includes('/admin/settings')) {
        return Promise.resolve({
          data: {
            google_calendar_enabled: true,
            gcal_event_detail: 'minimal',
          },
        })
      }
      return Promise.resolve({ data: [] })
    })
    mockPatch.mockResolvedValue({ data: { gcal_event_detail: 'full' } })

    const { container } = render(<IntegrationsSettings tenant="kilimani" />)
    const utils = within(container)

    const select = await utils.findByLabelText(/Google Calendar Event Detail Level/i)
    expect(select.value).toBe('minimal')
    expect(utils.getByText(/prevent exposing patient names, phone numbers/i)).toBeInTheDocument()

    // Switch to full without ack -> blocked cleanly with error message
    fireEvent.change(select, { target: { value: 'full' } })
    fireEvent.click(utils.getByRole('button', { name: /Save Calendar Sync/i }))
    expect(await utils.findByText(/Please check the privacy acknowledgement/i)).toBeInTheDocument()
    expect(mockPatch).not.toHaveBeenCalled()

    // Check ack checkbox -> saves cleanly
    const ackCheckbox = utils.getByRole('checkbox', { name: /I acknowledge that/i })
    fireEvent.click(ackCheckbox)
    fireEvent.click(utils.getByRole('button', { name: /Save Calendar Sync/i }))
    await waitFor(() => {
      expect(mockPatch).toHaveBeenCalledWith(
        '/t/kilimani/admin/settings',
        expect.objectContaining({
          gcal_event_detail: 'full',
          gcal_full_detail_acknowledged: true,
        })
      )
    })
  })

  it('DoctorScheduleView renders My calendar for own-scope, Busy (Google) blocks, google_busy_error, and Needs Attention actions', async () => {
    mockGet.mockImplementation((url) => {
      if (url.includes('/doctors/2/calendar')) {
        return Promise.resolve({
          data: {
            appointments: [
              {
                id: 501,
                patient_name: 'Grace Wanjiku',
                date: '2026-12-20',
                time: '10:00',
                status: 'confirmed',
              },
            ],
            time_off: [
              {
                id: 10,
                date: '2026-12-20',
                reason: 'Conference',
              },
            ],
            google_busy: [
              {
                start: '2026-12-20T10:00:00+03:00',
                end: '2026-12-20T11:00:00+03:00',
              },
            ],
            google_busy_error: 'Google Calendar busy times could not be loaded right now; local clinic bookings and time off are shown.',
            conflicts: [
              {
                id: 77,
                appointment_id: 501,
                doctor_id: 2,
                patient_name: 'Grace Wanjiku',
                date: '2026-12-20',
                time: '10:00',
                start: '2026-12-20T10:00:00+03:00',
                end: '2026-12-20T11:00:00+03:00',
                status: 'open',
              },
            ],
          },
        })
      }
      return Promise.resolve({ data: {} })
    })
    mockPost.mockResolvedValue({ data: { id: 77, status: 'dismissed' } })

    const onReschedule = vi.fn()
    const onCancel = vi.fn()

    render(
      <DoctorScheduleView
        tenant="kilimani"
        doctors={[
          { id: 1, name: 'Dr. One', active: true },
          { id: 2, name: 'Dr. Two', active: true },
        ]}
        userProfile={{ calendar_scope: 'own', doctor_id: 2 }}
        canEdit={true}
        canCancel={true}
        onRescheduleAppointment={onReschedule}
        onCancelAppointment={onCancel}
        todayInNairobi="2026-12-20"
      />
    )

    expect(await screen.findByText('My calendar')).toBeInTheDocument()
    expect(screen.getByText(/Google Calendar Unavailable/i)).toBeInTheDocument()
    expect(screen.getByText(/Needs Attention/i)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Busy \(Google\) 10:00 to 11:00/i })).toBeInTheDocument()

    // Keyboard focusable appointment button block
    const apptBlock = screen.getByRole('button', { name: /10:00 Grace Wanjiku \(confirmed\) Needs attention/i })
    apptBlock.focus()
    expect(document.activeElement).toBe(apptBlock)

    fireEvent.click(screen.getByRole('button', { name: /^Reschedule$/i }))
    expect(onReschedule).toHaveBeenCalledWith(expect.objectContaining({ id: 501 }))

    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }))
    expect(onCancel).toHaveBeenCalledWith(expect.objectContaining({ id: 501 }))

    fireEvent.click(screen.getByRole('button', { name: /^Dismiss$/i }))
    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/calendar-conflicts/77/dismiss', {})
    })
  })
})
