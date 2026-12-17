import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import AdminDashboard from '../components/AdminDashboard'
import ClinicOnboarding from '../components/ClinicOnboarding'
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

describe('Clinic Onboarding Process & Live Doctor Sync', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    window.history.replaceState({}, '', '/t/test-clinic/admin/dashboard')
  })

  it('walks through all 4 onboarding steps and syncs newly added doctors', async () => {
    const doctorsList = []
    const reasonsList = []

    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: [] } })
      }
      if (url.includes('/admin/onboarding')) {
        return Promise.resolve({
          data: {
            tenant_slug: 'test-clinic',
            tenant_name: 'Horizon Clinic',
            onboarding_completed: false,
            onboarding_step: 1,
            doctor_count: doctorsList.length,
            reason_count: reasonsList.length,
            settings: {
              name: 'Horizon Clinic',
              provider_type: 'clinic',
              timezone: 'Africa/Nairobi',
              booking_link_enabled: true,
              ai_receptionist_enabled: true,
            },
          },
        })
      }
      if (url.includes('/admin/doctors')) {
        return Promise.resolve({ data: [...doctorsList] })
      }
      if (url.includes('/admin/reasons')) {
        return Promise.resolve({ data: [...reasonsList] })
      }
      if (url.endsWith('/billing')) {
        return Promise.resolve({
          data: {
            billing_enabled: true,
            plan: 'free',
            status: 'trialing',
            trial_days_remaining: 7,
            balance: 10,
          },
        })
      }
      if (url.includes('/billing/catalog')) {
        return Promise.resolve({
          data: {
            daraja_enabled: true,
            paystack_enabled: true,
            plans: [
              { id: 'starter', name: 'Starter', monthly_credits: 50, price_kes: 1000, manual_only: false },
              { id: 'growth', name: 'Growth', monthly_credits: 150, price_kes: 2500, manual_only: false },
            ],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })

    api.patch.mockResolvedValue({ data: {} })
    api.post.mockImplementation((url, payload) => {
      if (url.includes('/admin/doctors')) {
        const created = { id: 42, ...payload, active: true }
        doctorsList.push(created)
        return Promise.resolve({ data: created })
      }
      if (url.includes('/admin/reasons')) {
        const created = { id: 10, label: payload.label, active: true }
        reasonsList.push(created)
        return Promise.resolve({ data: created })
      }
      return Promise.resolve({ data: {} })
    })

    const onCompleted = vi.fn()
    const onDoctorsChanged = vi.fn()

    render(
      <PermissionProvider tenant="test-clinic">
        <ClinicOnboarding
          tenant="test-clinic"
          onCompleted={onCompleted}
          onDoctorsChanged={onDoctorsChanged}
        />
      </PermissionProvider>
    )

    // Step 1: Clinic Profile
    await screen.findByDisplayValue('Horizon Clinic')
    fireEvent.change(screen.getByLabelText(/Clinic Phone Number/i), {
      target: { value: '+254712345678' },
    })
    fireEvent.click(screen.getByRole('button', { name: /Save & Continue/i }))

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/admin/settings',
        expect.objectContaining({
          name: 'Horizon Clinic',
          phone: '+254712345678',
          onboarding_step: 2,
        })
      )
    })

    // Step 2: Add Doctor
    await screen.findByText(/2\. Add Your Doctors/i)
    fireEvent.change(screen.getByPlaceholderText(/Dr\. Paul Oboth/i), {
      target: { value: 'Dr. Paul Oboth' },
    })
    fireEvent.change(screen.getByLabelText(/Specialty/i), {
      target: { value: 'Cardiology' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^Add Doctor$/i }))

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/t/test-clinic/admin/doctors',
        expect.objectContaining({ name: 'Dr. Paul Oboth', specialty: 'Cardiology' })
      )
      expect(onDoctorsChanged).toHaveBeenCalledWith(
        expect.arrayContaining([expect.objectContaining({ name: 'Dr. Paul Oboth' })])
      )
    })

    fireEvent.click(screen.getByRole('button', { name: /Continue to Visit Reasons/i }))

    // Step 3: Visit Reasons & Emergency
    await screen.findByText(/3\. Visit Reasons & Emergency Guidance/i)
    fireEvent.click(screen.getByRole('button', { name: /\+ General Consultation/i }))
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/t/test-clinic/admin/reasons', {
        label: 'General Consultation',
      })
    })

    fireEvent.change(screen.getByLabelText(/Emergency Phone Number/i), {
      target: { value: '+254700111222' },
    })
    fireEvent.click(screen.getByRole('button', { name: /Save & Continue/i }))

    // Step 4: WhatsApp Integration
    await screen.findByText(/4\. WhatsApp & Omnichannel Integration/i)
    fireEvent.change(screen.getByLabelText(/WhatsApp Business Number/i), {
      target: { value: '+254711000999' },
    })
    fireEvent.click(screen.getByRole('button', { name: /Save & Continue/i }))

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/admin/settings',
        expect.objectContaining({
          whatsapp_number: '+254711000999',
          onboarding_step: 5,
        })
      )
    })

    // Step 5: Subscription & 14-Day Free Trial
    await screen.findByText(/5\. Subscription Plan & 14-Day Free Trial/i)
    expect(screen.getByText(/14-Day Free Trial Active/i)).toBeInTheDocument()
    expect(screen.getByText('Starter')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Continue with 14-Day Free Trial/i }))

    // Step 6: Launch
    await screen.findByText(/6\. Review & Launch Clinic Booking/i)
    expect(screen.getByText(/WhatsApp Integration/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Complete Clinic Onboarding/i }))

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/admin/settings',
        expect.objectContaining({
          onboarding_completed: true,
          onboarding_step: 6,
        })
      )
      expect(onCompleted).toHaveBeenCalled()
    })
  })

  it('auto-opens onboarding in AdminDashboard and updates Create Appointment dropdown immediately after adding doctor in Doctors tab', async () => {
    const savedDoctors = []

    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: [] } })
      }
      if (url.includes('/admin/onboarding')) {
        return Promise.resolve({
          data: {
            tenant_slug: 'test-clinic',
            tenant_name: 'Test Clinic',
            onboarding_completed: false,
            onboarding_step: 1,
            settings: { name: 'Test Clinic' },
          },
        })
      }
      if (url.includes('/admin/doctors')) {
        return Promise.resolve({ data: [...savedDoctors] })
      }
      if (url.endsWith('/doctors')) {
        // Intentionally return empty stale cache to prove synchronous propagation from DoctorManagement works too
        return Promise.resolve({ data: [] })
      }
      if (url.includes('/appointments')) {
        return Promise.resolve({ data: [] })
      }
      return Promise.resolve({ data: [] })
    })

    api.post.mockImplementation((url, payload) => {
      if (url.includes('/admin/doctors')) {
        const doc = { id: 15, ...payload, active: true }
        savedDoctors.push(doc)
        return Promise.resolve({ data: doc })
      }
      return Promise.resolve({ data: {} })
    })

    render(
      <PermissionProvider tenant="test-clinic">
        <AdminDashboard tenant="test-clinic" />
      </PermissionProvider>
    )

    // Onboarding wizard opens automatically for incomplete clinic
    const skipBtn = await screen.findByRole('button', { name: /Skip for now/i })

    // Skip onboarding for now -> shows resume banner & dashboard tabs
    fireEvent.click(skipBtn)
    await screen.findByRole('button', { name: /Resume Onboarding/i })

    // Switch to Doctors tab and add a doctor
    fireEvent.click(screen.getByRole('button', { name: 'Doctors' }))
    await screen.findByPlaceholderText(/Dr\. Jane Smith/i)
    fireEvent.change(screen.getByPlaceholderText(/Dr\. Jane Smith/i), {
      target: { value: 'Dr. Grace Achieng' },
    })
    fireEvent.change(screen.getByLabelText(/Specialty/i), {
      target: { value: 'Pediatrics' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^Add Doctor$/i }))

    await screen.findByText(/Doctor added successfully/i)

    // Switch back to Appointments tab (Table view) and open + New Appointment
    fireEvent.click(screen.getByTestId('sidebar-appointments'))
    fireEvent.click(screen.getByRole('button', { name: 'Table' }))
    const addBtn = await screen.findByText('+ New Appointment')
    fireEvent.click(addBtn)

    await screen.findByRole('heading', { name: /Create Appointment/i })
    await screen.findByRole('option', { name: 'Dr. Grace Achieng (Pediatrics)' })
  })

  it('auto-opens personal UserOnboarding for invited doctor users and completes onboarding', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) {
        return Promise.resolve({
          data: {
            id: 22,
            email: 'dr.sarah@testclinic.internal',
            full_name: '',
            job_title: 'Doctor',
            doctor_id: 1,
            user_onboarding_completed: false,
            role: 'staff',
            permissions: ['appointments.view', 'appointments.create', 'appointments.edit', 'doctors.view'],
          },
        })
      }
      if (url.includes('/doctors')) {
        return Promise.resolve({
          data: [
            {
              id: 1,
              name: 'Dr. Sarah Jenkins',
              specialty: 'General Practice',
              work_days: 'Mon,Tue,Wed,Thu,Fri',
              work_start: '09:00',
              work_end: '17:00',
              slot_minutes: 30,
              active: true,
            },
          ],
        })
      }
      if (url.includes('/me/google-calendar/status')) {
        return Promise.resolve({
          data: {
            connected: false,
            can_sync_own_calendar: true,
            calendar_scope: 'own',
            clinic_calendar_connected: true,
            clinic_calendar_email: 'clinic@westlands.com',
            google_oauth_configured: true,
          },
        })
      }
      if (url.includes('/me/google-calendar/connect')) {
        return Promise.resolve({ data: { auth_url: 'https://accounts.google.com/o/oauth2/v2/auth?state=abc' } })
      }
      if (url.includes('/public-config')) {
        return Promise.resolve({ data: { name: 'Westlands Medical Centre' } })
      }
      return Promise.resolve({ data: [] })
    })

    api.patch.mockResolvedValue({
      data: {
        id: 22,
        email: 'dr.sarah@testclinic.internal',
        full_name: 'Dr. Sarah Jenkins',
        job_title: 'Doctor',
        doctor_id: 1,
        user_onboarding_completed: true,
        role: 'staff',
        permissions: ['appointments.view', 'appointments.create', 'appointments.edit', 'doctors.view'],
      },
    })

    render(
      <PermissionProvider tenant="test-clinic">
        <AdminDashboard tenant="test-clinic" />
      </PermissionProvider>
    )

    expect(await screen.findByTestId('user-onboarding')).toBeInTheDocument()
    const calBtn = await screen.findByRole('button', { name: /Connect My Google Calendar/i })
    fireEvent.click(calBtn)
    await waitFor(() => {
      expect(api.get).toHaveBeenCalledWith(
        '/t/test-clinic/me/google-calendar/connect',
        expect.objectContaining({ params: expect.objectContaining({ mode: 'individual' }) })
      )
    })

    const nameInput = screen.getByLabelText(/Full Name/i)
    fireEvent.change(nameInput, { target: { value: 'Dr. Sarah Jenkins' } })
    fireEvent.click(screen.getByRole('button', { name: /Save & Continue/i }))

    await screen.findByText(/2\. Your Role Workspace Tools/i)
    fireEvent.click(screen.getByRole('button', { name: /Continue to Checklist/i }))

    await screen.findByText(/3\. Ready to Start Your Shift/i)
    fireEvent.click(screen.getByRole('button', { name: /Complete Personal Onboarding/i }))

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/me/onboarding',
        expect.objectContaining({
          full_name: 'Dr. Sarah Jenkins',
          user_onboarding_completed: true,
        })
      )
    })
  })
})
