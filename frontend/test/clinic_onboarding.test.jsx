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

    // Step 4: Launch
    await screen.findByText(/4\. Review & Launch Clinic Booking/i)
    fireEvent.click(screen.getByRole('button', { name: /Complete Clinic Onboarding/i }))

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/admin/settings',
        expect.objectContaining({
          onboarding_completed: true,
          onboarding_step: 4,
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

    // Switch back to Table and open + New Appointment
    fireEvent.click(screen.getByRole('button', { name: 'Table' }))
    const addBtn = await screen.findByText('+ New Appointment')
    fireEvent.click(addBtn)

    await screen.findByRole('heading', { name: /Create Appointment/i })
    await screen.findByRole('option', { name: 'Dr. Grace Achieng (Pediatrics)' })
  })
})
