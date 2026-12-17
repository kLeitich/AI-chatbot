import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import ClinicSetup from '../components/ClinicSetup'
import DoctorManagement from '../components/DoctorManagement'
import { PermissionProvider } from '../context/PermissionContext'
import api from '../lib/api'

vi.mock('../lib/api', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('ClinicSetup Component', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    window.confirm = vi.fn(() => true)
  })

  const adminProfile = {
    id: 1,
    role: 'tenant_admin',
    permissions: [],
  }

  const sampleDoctors = [
    {
      id: 1,
      name: 'Dr. John Doe',
      specialty: 'Cardiology',
      work_days: 'Mon,Tue,Wed',
      work_start: '09:00',
      work_end: '17:00',
      slot_minutes: 30,
      active: true,
    },
  ]

  const sampleReasons = [
    { id: 10, label: 'General Checkup', active: true },
  ]

  const sampleSettings = {
    emergency_number: '+254711223344',
    emergency_message: 'Please contact emergency services immediately.',
  }

  function renderWithAdmin(ui) {
    api.get.mockImplementation((url) => {
      if (url.includes('/me')) return Promise.resolve({ data: adminProfile })
      if (url.includes('/admin/doctors')) return Promise.resolve({ data: sampleDoctors })
      if (url.includes('/admin/reasons')) return Promise.resolve({ data: sampleReasons })
      if (url.includes('/admin/settings')) return Promise.resolve({ data: sampleSettings })
      return Promise.resolve({ data: {} })
    })

    return render(<PermissionProvider tenant="test-clinic">{ui}</PermissionProvider>)
  }

  it('renders doctors, handles add, edit, and deactivate doctor', async () => {
    api.post.mockResolvedValueOnce({ data: { id: 2, name: 'Dr. Jane' } })
    api.patch.mockResolvedValueOnce({ data: { success: true } })

    renderWithAdmin(<ClinicSetup tenant="test-clinic" />)

    await screen.findByText('Dr. John Doe')
    expect(screen.getByText('Cardiology')).toBeInTheDocument()

    // Add Doctor
    const nameInput = screen.getByPlaceholderText(/Dr\. Jane Smith/i)
    fireEvent.change(nameInput, { target: { value: 'Dr. Jane' } })
    const addBtn = screen.getByRole('button', { name: /^Add Doctor$/i })
    fireEvent.click(addBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/t/test-clinic/admin/doctors',
        expect.objectContaining({ name: 'Dr. Jane' })
      )
    })

    // Deactivate Doctor (first Deactivate button on page)
    const deactivateBtns = screen.getAllByRole('button', { name: /Deactivate/i })
    fireEvent.click(deactivateBtns[0])

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/admin/doctors/1',
        { active: false }
      )
    })
  })

  it('handles add and deactivate visit reasons', async () => {
    api.post.mockResolvedValueOnce({ data: { id: 11, label: 'Dental Cleaning' } })
    api.patch.mockResolvedValueOnce({ data: { success: true } })

    renderWithAdmin(<ClinicSetup tenant="test-clinic" />)

    await screen.findByText('General Checkup')

    // Add Reason
    const reasonInput = screen.getByPlaceholderText(/e\.g\. Dental Checkup/i)
    fireEvent.change(reasonInput, { target: { value: 'Dental Cleaning' } })
    const addReasonBtn = screen.getByRole('button', { name: /^Add Reason$/i })
    fireEvent.click(addReasonBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/t/test-clinic/admin/reasons',
        { label: 'Dental Cleaning' }
      )
    })

    // Deactivate Reason (second Deactivate button on page)
    const deactivateBtns = screen.getAllByRole('button', { name: /Deactivate/i })
    fireEvent.click(deactivateBtns[1])

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/t/test-clinic/admin/reasons/10',
        { active: false }
      )
    })

    // Click suggested visit reason pill
    const suggestionBtn = screen.getByRole('button', { name: /\+ Prescription Refill/i })
    fireEvent.click(suggestionBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/t/test-clinic/admin/reasons',
        { label: 'Prescription Refill' }
      )
    })

    // Delete visit reason
    const deleteBtns = screen.getAllByRole('button', { name: /^Delete$/i })
    fireEvent.click(deleteBtns[0])

    await waitFor(() => {
      expect(api.delete).toHaveBeenCalledWith('/t/test-clinic/admin/reasons/10')
    })
  })

  it('handles emergency settings update and displays validation error on invalid input', async () => {
    api.patch.mockRejectedValueOnce({
      response: {
        data: {
          code: 'VALIDATION_ERROR',
          message: 'emergency_number contains invalid characters',
        },
      },
    })

    renderWithAdmin(<ClinicSetup tenant="test-clinic" />)

    await screen.findByDisplayValue('+254711223344')

    const saveBtn = screen.getByRole('button', { name: /Save Emergency Settings/i })
    fireEvent.click(saveBtn)

    await waitFor(() => {
      expect(screen.getByText(/emergency_number contains invalid characters/i)).toBeInTheDocument()
    })
  })

  it('allows clinic admin to rename the clinic and save a custom clinic logo URL', async () => {
    const logoUrl = 'https://cdn.example.com/sunrise-logo.png'
    api.patch.mockResolvedValueOnce({ data: { name: 'Westlands Heart Centre', logo_url: logoUrl } })

    renderWithAdmin(<ClinicSetup tenant="test-clinic" />)

    await screen.findByDisplayValue('+254711223344')
    const nameInput = await screen.findByLabelText(/Clinic Name/i)
    fireEvent.change(nameInput, { target: { value: 'Westlands Heart Centre' } })

    const logoInput = await screen.findByLabelText(/Or Logo Image URL/i)
    fireEvent.change(logoInput, { target: { value: logoUrl } })
    fireEvent.click(screen.getByRole('button', { name: /Save Clinic Profile/i }))

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith('/t/test-clinic/admin/settings', {
        name: 'Westlands Heart Centre',
        logo_url: logoUrl,
      })
    })
    expect(await screen.findByText(/Clinic profile & logo saved/i)).toBeInTheDocument()
  })
})

describe('DoctorManagement Component', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    window.confirm = vi.fn(() => true)
  })

  it('adds a doctor and cleanly resets all controlled fields when switching from Edit to Add', async () => {
    const existingDoc = {
      id: 7,
      name: 'Dr. Existing',
      specialty: 'Pediatrics',
      bio: 'Child care',
      work_days: 'Mon,Wed,Fri',
      work_start: '08:00',
      work_end: '16:00',
      slot_minutes: 20,
      consultation_fee: 3000,
      branch_id: 2,
      branch_name: 'Westlands Wing',
      google_calendar_id: 'dr@clinic.test',
      active: true,
    }

    api.get.mockImplementation((url) => {
      if (url.includes('/me')) return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: [] } })
      if (url.includes('/admin/doctors')) return Promise.resolve({ data: [existingDoc] })
      if (url.includes('/branches')) return Promise.resolve({ data: [{ id: 2, name: 'Westlands Wing' }] })
      return Promise.resolve({ data: [] })
    })
    api.post.mockResolvedValueOnce({ data: { id: 8, name: 'Dr. New' } })

    const onDoctorsChanged = vi.fn()

    render(
      <PermissionProvider tenant="test-clinic">
        <DoctorManagement tenant="test-clinic" onDoctorsChanged={onDoctorsChanged} />
      </PermissionProvider>
    )

    await screen.findByText('Dr. Existing')

    // Click Edit then Cancel — optional fields must reset cleanly without becoming undefined
    fireEvent.click(screen.getByRole('button', { name: /^Edit$/i }))
    expect(screen.getByDisplayValue('dr@clinic.test')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }))

    const calInput = screen.getByPlaceholderText(/primary or doctor's specific Google Calendar email/i)
    const feeInput = screen.getByPlaceholderText(/e\.g\. 2500/i)
    expect(calInput.value).toBe('')
    expect(Number(feeInput.value)).toBe(0)

    // Verify specialty dropdown, weekday toggles, and time inputs
    const specialtySelect = screen.getByLabelText(/Specialty/i)
    expect(specialtySelect.tagName).toBe('SELECT')
    fireEvent.change(specialtySelect, { target: { value: '__other__' } })
    const customSpecialtyInput = screen.getByPlaceholderText(/Enter custom specialty/i)
    fireEvent.change(customSpecialtyInput, { target: { value: 'Nephrology' } })

    const satBtn = screen.getByRole('button', { name: 'Sat' })
    const friBtn = screen.getByRole('button', { name: 'Fri' })
    fireEvent.click(friBtn)
    fireEvent.click(satBtn)

    const startInput = screen.getByLabelText(/Shift Start Time/i)
    const endInput = screen.getByLabelText(/Shift End Time/i)
    expect(startInput.type).toBe('time')
    expect(endInput.type).toBe('time')
    fireEvent.change(startInput, { target: { value: '08:30' } })
    fireEvent.change(endInput, { target: { value: '16:30' } })

    // Add a new doctor
    fireEvent.change(screen.getByPlaceholderText(/Dr\. Jane Smith/i), { target: { value: 'Dr. New' } })
    fireEvent.click(screen.getByRole('button', { name: /^Add Doctor$/i }))

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/t/test-clinic/admin/doctors',
        expect.objectContaining({
          name: 'Dr. New',
          specialty: 'Nephrology',
          work_days: 'Mon,Tue,Wed,Thu,Sat',
          work_start: '08:30',
          work_end: '16:30',
          slot_minutes: 30,
          consultation_fee: 0,
          branch_id: null,
          google_calendar_id: '',
        })
      )
      expect(onDoctorsChanged).toHaveBeenCalled()
    })
  })
})
