import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import AdminDashboard from '../components/AdminDashboard'
import { PermissionProvider } from '../context/PermissionContext'
import api from '../lib/api'

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/t/default/admin/dashboard',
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

const sampleAppointments = [
  {
    id: 1,
    patient_name: 'Amara Okafor',
    phone: '+254712000111',
    doctor: 'Dr. Sarah Jenkins',
    date: new Date().toISOString().slice(0, 10),
    time: '09:30',
    reason: 'Cardiac Screening',
    status: 'checked_in',
    source: 'whatsapp',
  },
  {
    id: 2,
    patient_name: 'David Kamau',
    phone: '+254722000222',
    doctor: 'Dr. Marcus Vance',
    date: new Date().toISOString().slice(0, 10),
    time: '11:00',
    reason: 'Follow-up Check',
    status: 'pending',
    source: 'portal',
  },
]

describe('AI Doctor Appointment Platform UI Master Suite', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({
          data: { id: 1, email: 'admin@booka.internal', role: 'tenant_admin', permissions: [] },
        })
      }
      if (url.includes('/appointments')) {
        return Promise.resolve({ data: sampleAppointments })
      }
      if (url.includes('/doctors')) {
        return Promise.resolve({
          data: [
            { id: 1, name: 'Dr. Sarah Jenkins', specialty: 'Cardiology', work_start: '08:00', work_end: '16:00', active: true },
          ],
        })
      }
      if (url.includes('/patients')) {
        return Promise.resolve({
          data: [
            {
              id: 501,
              name: 'Amara Okafor',
              phone: '+254712000111',
              email: 'amara@example.com',
              appointment_count: 2,
              last_visit: '2026-11-28',
              last_doctor: 'Dr. Sarah Jenkins',
              created_at: '2026-09-01T10:00:00Z',
            },
          ],
        })
      }
      if (url.includes('/integrations/chatwoot/sessions')) {
        return Promise.resolve({
          data: [
            {
              session_id: 'wa-session-42',
              patient_name: 'Amara Okafor',
              patient_phone: '+254712000111',
              current_intent: 'Book ECG',
              selected_doctor_name: 'Dr. Sarah Jenkins',
              selected_date: '2026-12-04',
              selected_time: '10:30',
              ai_enabled: true,
              human_handover: false,
              last_user_message: 'Need ECG follow-up',
              last_ai_message: 'Holding 10:30 with Dr. Sarah Jenkins.',
              updated_at: new Date().toISOString(),
            },
          ],
        })
      }
      if (url.includes('/public-config')) {
        return Promise.resolve({ data: { name: 'Booka Westlands Clinic' } })
      }
      return Promise.resolve({ data: [] })
    })
  })

  it('renders Operational Dashboard overview cards, collapses sidebar cleanly, and navigates clinical modules', async () => {
    render(
      <PermissionProvider tenant="default">
        <AdminDashboard tenant="default" />
      </PermissionProvider>
    )

    expect(await screen.findByTestId('operational-dashboard')).toBeInTheDocument()
    expect(screen.getAllByText("Today's Appointments").length).toBeGreaterThanOrEqual(2)
    expect(screen.getByText('Patients Checked In')).toBeInTheDocument()
    expect(screen.getByText('Pending Confirmations')).toBeInTheDocument()
    expect(screen.getAllByText('AI Conversations').length).toBeGreaterThanOrEqual(2)

    // Collapse sidebar & re-expand
    const collapseBtn = screen.getByRole('button', { name: 'Collapse sidebar' })
    fireEvent.click(collapseBtn)
    expect(screen.getByRole('button', { name: 'Expand sidebar' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Expand sidebar' }))

    // Navigate to Patients Directory & open KURATO Patient Profile 360
    fireEvent.click(screen.getByTestId('sidebar-patients'))
    expect(await screen.findByTestId('patient-directory')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Open 360/i }))
    expect(await screen.findByTestId('patient-profile-360')).toBeInTheDocument()
    expect(screen.getByText('Longitudinal Medical History')).toBeInTheDocument()

    // Switch to Allergies tab & log a new reaction
    fireEvent.click(screen.getByRole('button', { name: /Allergies/i }))
    expect(screen.getByText(/Penicillin V/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Log Allergy \/ Reaction/i }))
    fireEvent.change(screen.getByPlaceholderText(/Amoxicillin, Latex/i), {
      target: { value: 'Sulfonamides' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save Allergy' }))
    expect(await screen.findByText('Sulfonamides')).toBeInTheDocument()

    // Navigate to Visits & Medical Records
    fireEvent.click(screen.getByTestId('sidebar-records'))
    expect(await screen.findByTestId('visits-records-view')).toBeInTheDocument()
    expect(screen.getByText('Book a Follow-Up Slot')).toBeInTheDocument()
  })

  it('supports 3-panel AI Conversations Inbox handover and Reports & Analytics charts', async () => {
    api.post.mockResolvedValue({
      data: {
        session_id: 'wa-session-42',
        patient_name: 'Amara Okafor',
        patient_phone: '+254712000111',
        current_intent: 'Book ECG',
        selected_doctor_name: 'Dr. Sarah Jenkins',
        ai_enabled: false,
        human_handover: true,
      },
    })

    render(
      <PermissionProvider tenant="default">
        <AdminDashboard tenant="default" />
      </PermissionProvider>
    )

    await screen.findByTestId('operational-dashboard')

    // Open AI Conversations 3-panel inbox
    fireEvent.click(screen.getByTestId('sidebar-conversations'))
    expect(await screen.findByTestId('ai-conversations-inbox')).toBeInTheDocument()
    expect(screen.getByText('Extracted Appointment Intent')).toBeInTheDocument()

    const takeOverBtn = screen.getByRole('button', { name: /Take Over Conversation/i })
    fireEvent.click(takeOverBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/t/default/admin/integrations/chatwoot/sessions/wa-session-42/handover',
        expect.any(Object)
      )
    })

    // Navigate to Reports & Analytics
    fireEvent.click(screen.getByTestId('sidebar-analytics'))
    expect(await screen.findByTestId('reports-analytics-view')).toBeInTheDocument()
    expect(screen.getByText('Appointment Volume Trend')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '90 Days' }))
    expect(screen.getAllByText(/90d/i).length).toBeGreaterThanOrEqual(1)

    // Billing tab should not display Appointment Table/List/Calendar switcher
    fireEvent.click(screen.getByTestId('sidebar-billing'))
    expect(screen.queryByRole('button', { name: 'Table' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'List' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Calendar' })).not.toBeInTheDocument()

    // Appointments tab shows Table/List/Calendar switcher
    fireEvent.click(screen.getByTestId('sidebar-appointments'))
    expect(screen.getByRole('button', { name: 'Table' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'List' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Calendar' })).toBeInTheDocument()
  })

  it('renders Hospital Patient Flow Board and moves a patient from Triage to Doctor', async () => {
    const flowCard = {
      id: 101,
      appointment_id: 1,
      patient_name: 'Amara Okafor',
      patient_phone: '+254712000111',
      doctor: 'Dr. Sarah Jenkins',
      stage: 'triage',
      priority: 'urgent',
      triage_vitals: 'BP 118/76 • 36.8°C',
      chief_complaint: 'Cardiac Screening',
      entered_stage_at: new Date().toISOString(),
    }

    const baseGet = api.get.getMockImplementation()
    api.get.mockImplementation((url) => {
      if (url.includes('/patient-flow')) {
        return Promise.resolve({
          data: {
            items: [flowCard],
            counts: { triage: 1, doctor: 0, lab: 0, pharmacy: 0, discharged: 0 },
          },
        })
      }
      return baseGet(url)
    })

    api.patch.mockResolvedValueOnce({
      data: {
        ...flowCard,
        stage: 'doctor',
      },
    })

    render(
      <PermissionProvider tenant="default">
        <AdminDashboard tenant="default" />
      </PermissionProvider>
    )

    await screen.findByTestId('operational-dashboard')

    fireEvent.click(screen.getByTestId('sidebar-flow'))
    expect(await screen.findByTestId('patient-flow-board')).toBeInTheDocument()

    const triageCol = screen.getByTestId('flow-column-triage')
    expect(await screen.findByTestId('flow-card-101')).toBeInTheDocument()
    expect(triageCol).toHaveTextContent('Amara Okafor')

    const moveToDoctorBtn = screen.getByRole('button', { name: '→ Doctor' })
    fireEvent.click(moveToDoctorBtn)

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/default/admin/patient-flow/101/move',
        expect.objectContaining({ to_stage: 'doctor' })
      )
    })

    const doctorCol = screen.getByTestId('flow-column-doctor')
    await waitFor(() => {
      expect(doctorCol).toHaveTextContent('Amara Okafor')
    })
  })
})
