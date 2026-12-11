import React from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, cleanup, within } from '@testing-library/react'
import {
  BillingWarningBanner,
  BillingLoginWarningModal,
} from '../components/billing/BillingWarningLadderModal'
import DoctorUnavailableWizardModal from '../components/notifications/DoctorUnavailableWizardModal'
import BulkNoticePanel from '../components/notifications/BulkNoticePanel'
import DoctorDetailDrawer from '../components/doctors/DoctorDetailDrawer'

const mockGet = vi.fn()
const mockPost = vi.fn()

vi.mock('../lib/api', () => ({
  default: {
    get: (...args) => mockGet(...args),
    post: (...args) => mockPost(...args),
    patch: vi.fn(),
    put: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('Script 5 Part 6, 7 & 8 Frontend (Billing Ladder, Emergency Wizard & Bulk Notice)', () => {
  beforeEach(() => {
    vi.resetAllMocks()
  })

  afterEach(() => {
    cleanup()
  })

  it('renders BillingWarningBanner and BillingLoginWarningModal with mandatory consequences and Renew now trigger', () => {
    const onRenew = vi.fn()
    const onClose = vi.fn()
    const summary = {
      status: 'past_due',
      warning_ladder: [
        {
          key: 'ladder:past_due:3',
          threshold: 'past_due',
          days_left: 3,
          title: 'Payment Past Due (3 day(s) before suspension)',
          message: 'Renew within 3 day(s) to avoid suspension.',
          consequences:
            'After suspension you cannot cancel or reschedule appointments, message patients, run doctor-emergency notices or take online bookings; existing appointments stay; renewing restores everything immediately.',
        },
      ],
    }

    const { container } = render(
      <>
        <BillingWarningBanner billingSummary={summary} onRenewNow={onRenew} />
        <BillingLoginWarningModal billingSummary={summary} open={true} onClose={onClose} onRenewNow={onRenew} />
      </>
    )
    const utils = within(container)
    expect(utils.getAllByText(/After suspension you cannot cancel or reschedule appointments/i).length).toBe(2)

    const renewBtns = utils.getAllByRole('button', { name: /Renew now/i })
    fireEvent.click(renewBtns[1])
    expect(onClose).toHaveBeenCalled()
    expect(onRenew).toHaveBeenCalled()
  })

  it('DoctorUnavailableWizardModal walks through preview, unreachable tap-to-call, typed confirm count, and live progress', async () => {
    mockPost.mockImplementation((url) => {
      if (url.includes('/doctor-unavailability/preview')) {
        return Promise.resolve({
          data: {
            batch_id: 91,
            doctor_id: 1,
            total: 2,
            reachable: 1,
            unreachable: 1,
            sample_message: 'Hello Grace, Dr. Kim is unexpectedly unavailable.',
            appointments: [
              {
                appointment_id: 10,
                patient_name: 'Grace Wanjiku',
                date: '2026-12-20',
                time: '09:00',
                reachable: true,
              },
              {
                appointment_id: 11,
                patient_name: 'No WhatsApp Patient',
                patient_phone: '+254799111222',
                date: '2026-12-20',
                time: '10:00',
                reachable: false,
              },
            ],
          },
        })
      }
      if (url.includes('/notification-batches/91/confirm')) {
        return Promise.resolve({ data: { batch: { id: 91, status: 'sending' } } })
      }
      return Promise.resolve({ data: {} })
    })
    mockGet.mockImplementation((url) => {
      if (url.includes('/notification-batches/91')) {
        return Promise.resolve({
          data: {
            batch: { id: 91, status: 'sending' },
            progress: { queued: 1, sent: 1, failed: 0, unreachable: 1 },
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    const { container } = render(
      <DoctorUnavailableWizardModal
        tenant="kilimani"
        open={true}
        doctors={[{ id: 1, name: 'Dr. Kim', active: true }]}
        initialDoctorId="1"
        initialFrom="2026-12-20"
        initialTo="2026-12-20"
        billingSummary={{
          status: 'past_due',
          warning_ladder: [
            { threshold: 'past_due', title: 'Past Due', message: 'Renew soon', consequences: 'Consequences apply.' },
          ],
        }}
        onClose={vi.fn()}
      />
    )
    const utils = within(container)
    expect(utils.getByTestId('billing-ladder-banner')).toBeInTheDocument()

    fireEvent.click(utils.getByRole('button', { name: /Preview Affected Appointments/i }))

    const callLink = await utils.findByRole('link', { name: /Call \+254799111222/i })
    expect(callLink).toHaveAttribute('href', 'tel:+254799111222')

    const confirmBtn = utils.getByRole('button', { name: /Confirm & Send \(2\)/i })
    expect(confirmBtn).toBeDisabled()

    fireEvent.change(utils.getByLabelText(/Type exact count \(2\)/i), { target: { value: '2' } })
    expect(confirmBtn).not.toBeDisabled()
    fireEvent.click(confirmBtn)

    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/notification-batches/91/confirm', { confirm_count: 2 })
    })
  })

  it('DoctorDetailDrawer handles 409 HAS_APPOINTMENTS and offers Handle affected appointments or Keep appointments', async () => {
    mockGet.mockResolvedValue({ data: [] })
    mockPost.mockRejectedValueOnce({
      response: { status: 409, data: { code: 'HAS_APPOINTMENTS', affected_count: 3 } },
    })
    const onHandleConflicts = vi.fn()

    const { container } = render(
      <DoctorDetailDrawer
        tenant="kilimani"
        doctor={{ id: 5, name: 'Dr. Mercy', active: true }}
        appointments={[]}
        onClose={vi.fn()}
        onHandleTimeOffConflicts={onHandleConflicts}
      />
    )
    const utils = within(container)

    const dateInput = container.querySelector('input[type="date"]')
    fireEvent.change(dateInput, { target: { value: '2026-12-22' } })
    fireEvent.click(utils.getByRole('button', { name: /Block date/i }))

    expect(await utils.findByText(/3 active appointment\(s\) exist on 2026-12-22/i)).toBeInTheDocument()

    fireEvent.click(utils.getByRole('button', { name: /Handle affected appointments/i }))
    expect(onHandleConflicts).toHaveBeenCalledWith({
      doctorId: 5,
      from: '2026-12-22',
      to: '2026-12-22',
    })
  })

  it('BulkNoticePanel enforces URL guardrail client-side and supports preview + typed confirm', async () => {
    mockGet.mockResolvedValue({ data: [] })
    mockPost.mockImplementation((url) => {
      if (url.includes('/bulk-notice/preview')) {
        return Promise.resolve({
          data: {
            batch_id: 55,
            total: 4,
            reachable: 4,
            unreachable: 0,
            sample_message: 'Hello Amina, notice: Gate B is now open.',
          },
        })
      }
      return Promise.resolve({ data: { batch: { id: 55, status: 'sending' } } })
    })

    const { container } = render(<BulkNoticePanel tenant="kilimani" doctors={[]} />)
    const utils = within(container)

    const dateInputs = container.querySelectorAll('input[type="date"]')
    fireEvent.change(dateInputs[0], { target: { value: '2026-12-21' } })
    fireEvent.change(dateInputs[1], { target: { value: '2026-12-23' } })

    const textarea = utils.getByLabelText(/Notice Text/i)
    fireEvent.change(textarea, { target: { value: 'Check https://bad.link now' } })
    expect(utils.getByText(/URLs are not allowed/i)).toBeInTheDocument()
    expect(utils.getByRole('button', { name: /Preview Recipients/i })).toBeDisabled()

    fireEvent.change(textarea, { target: { value: 'Gate B is now the main entrance.' } })
    fireEvent.click(utils.getByRole('button', { name: /Preview Recipients/i }))

    expect(await utils.findByText(/Preview Ready: 4 upcoming patient\(s\)/i)).toBeInTheDocument()
    fireEvent.change(utils.getByLabelText(/Type 4 to confirm send/i), { target: { value: '4' } })
    fireEvent.click(utils.getByRole('button', { name: /Send Bulk Notice/i }))

    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith('/t/kilimani/admin/notification-batches/55/confirm', { confirm_count: 4 })
    })
  })
})
