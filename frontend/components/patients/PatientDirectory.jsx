"use client"

import { useMemo, useState } from 'react'
import { Plus, Search, UserCheck, Users } from 'lucide-react'
import { clinicApi } from '../../services/clinicApi'
import PatientProfile360 from './PatientProfile360'

export default function PatientDirectory({
  tenant,
  patients = [],
  appointments = [],
  selectedPatient,
  onSelectPatient,
  onPatientCreated,
  onPatientUpdated,
  onBookForPatient,
  canCreatePatient = false,
  canManagePatient = canCreatePatient,
  canViewClinicalRecords = false,
  canWriteClinicalRecords = false,
  canWritePrescriptions = false,
  canCreateAppointment = canCreatePatient,
}) {
  const [search, setSearch] = useState('')
  const [genderFilter, setGenderFilter] = useState('all')
  const [showCreateModal, setShowCreateModal] = useState(false)
  const [form, setForm] = useState({ name: '', phone: '', email: '', gender: '', dob: '', blood_type: '', insurance: '' })
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const filteredPatients = useMemo(() => {
    const q = search.trim().toLowerCase()
    return patients.filter((p) => {
      if (genderFilter !== 'all' && (p.gender || '').toLowerCase() !== genderFilter) {
        return false
      }
      if (!q) return true
      return (
        (p.name || '').toLowerCase().includes(q) ||
        (p.phone || '').toLowerCase().includes(q) ||
        (p.email || '').toLowerCase().includes(q) ||
        `bk-${p.id}`.includes(q)
      )
    })
  }, [patients, search, genderFilter])

  const handleCreate = async (e) => {
    e.preventDefault()
    setError('')
    if (!form.name.trim() || !form.phone.trim()) {
      setError('Patient full name and phone number are required.')
      return
    }
    setSaving(true)
    try {
      const created = await clinicApi.createPatient(tenant, {
        name: form.name.trim(),
        phone: form.phone.trim(),
        email: form.email.trim(),
        gender: form.gender,
        dob: form.dob,
        blood_type: form.blood_type,
        insurance: form.insurance.trim(),
      })
      onPatientCreated?.({
        ...created,
        appointment_count: 0,
        gender: created.gender || form.gender || 'Unspecified',
        source: 'directory',
      })
      setForm({ name: '', phone: '', email: '', gender: '', dob: '', blood_type: '', insurance: '' })
      setShowCreateModal(false)
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to register patient')
    } finally {
      setSaving(false)
    }
  }

  if (selectedPatient) {
    return (
      <PatientProfile360
        tenant={tenant}
        patient={selectedPatient}
        appointments={appointments}
        onBack={() => onSelectPatient?.(null)}
        onPatientUpdated={(updated) => {
          onSelectPatient?.(updated)
          onPatientUpdated?.(updated)
        }}
        onBookForPatient={onBookForPatient}
        canManagePatient={canManagePatient}
        canCreateAppointment={canCreateAppointment}
        canViewClinicalRecords={canViewClinicalRecords}
        canWriteClinicalRecords={canWriteClinicalRecords}
        canWritePrescriptions={canWritePrescriptions}
      />
    )
  }

  return (
    <div className="space-y-6" data-testid="patient-directory">
      {/* Header & Controls */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EEF1FF] text-[#304BFF]">
            <Users className="h-5 w-5" />
          </div>
          <div>
            <h2 className="text-lg font-bold text-[#171923]">Patient Directory</h2>
            <p className="text-xs text-[#707582]">
              {patients.length} patient profiles • Click any patient to open their full 360 medical record
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#707582]" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search name, phone, email..."
              className="w-56 sm:w-64 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] pl-8 pr-3 py-2 text-xs text-[#171923] focus:border-[#304BFF] focus:bg-white focus:outline-none"
            />
          </div>

          <select
            value={genderFilter}
            onChange={(e) => setGenderFilter(e.target.value)}
            aria-label="Filter by gender"
            className="rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-xs font-medium text-[#171923] focus:border-[#304BFF] focus:outline-none"
          >
            <option value="all">All Genders</option>
            <option value="female">Female</option>
            <option value="male">Male</option>
          </select>

          {canCreatePatient && (
            <button
              type="button"
              onClick={() => {
                setError('')
                setShowCreateModal(true)
              }}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm"
            >
              <Plus className="h-3.5 w-3.5" />
              Register Patient
            </button>
          )}
        </div>
      </div>

      {/* Patient Table */}
      <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
        <table className="min-w-full text-sm">
          <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB]">
            <tr>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Patient Name
              </th>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                ID
              </th>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Phone
              </th>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Email
              </th>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Gender
              </th>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Registered
              </th>
              <th className="px-4 py-3 text-left text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Last Visit
              </th>
              <th className="px-4 py-3 text-right text-xs font-semibold uppercase tracking-wider text-[#707582]">
                Profile 360
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#E6E7EB]">
            {filteredPatients.length === 0 ? (
              <tr>
                <td colSpan={8} className="p-8 text-center text-xs text-[#707582]">
                  No patients matched your search criteria.
                </td>
              </tr>
            ) : (
              filteredPatients.map((p) => (
                <tr
                  key={`${p.id}-${p.phone || p.name}`}
                  onClick={() => onSelectPatient?.(p)}
                  className="cursor-pointer hover:bg-[#F5F5F0]/70 transition-colors"
                >
                  <td className="px-4 py-3 whitespace-nowrap">
                    <div className="flex items-center gap-2.5">
                      <div className="flex h-8 w-8 items-center justify-center rounded-full bg-[#304BFF] text-xs font-bold text-white">
                        {(p.name || 'PT').slice(0, 2).toUpperCase()}
                      </div>
                      <span className="font-semibold text-[#171923]">{p.name}</span>
                    </div>
                  </td>
                  <td className="px-4 py-3 whitespace-nowrap font-mono text-xs text-[#707582]">
                    BK-{1040 + (Number(p.id || 1) % 8900)}
                  </td>
                  <td className="px-4 py-3 whitespace-nowrap text-xs text-[#171923]">{p.phone || '—'}</td>
                  <td className="px-4 py-3 whitespace-nowrap text-xs text-[#707582]">{p.email || '—'}</td>
                  <td className="px-4 py-3 whitespace-nowrap text-xs text-[#707582]">{p.gender || 'Female'}</td>
                  <td className="px-4 py-3 whitespace-nowrap text-xs text-[#707582] tabular-nums">
                    {(p.created_at || '').slice(0, 10) || '2026-10-01'}
                  </td>
                  <td className="px-4 py-3 whitespace-nowrap text-xs font-medium text-[#171923] tabular-nums">
                    {p.last_visit || 'No visits yet'}
                  </td>
                  <td className="px-4 py-3 whitespace-nowrap text-right">
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        onSelectPatient?.(p)
                      }}
                      className="inline-flex items-center gap-1 rounded-lg bg-[#EEF1FF] px-3 py-1.5 text-xs font-semibold text-[#304BFF] hover:bg-[#DCE3FF]"
                    >
                      <UserCheck className="h-3.5 w-3.5" />
                      Open 360
                    </button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {/* Register Patient Modal */}
      {showCreateModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4">
          <form
            onSubmit={handleCreate}
            className="w-full max-w-md rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <h3 className="text-lg font-bold text-[#171923]">Register New Patient</h3>
            {error && (
              <div className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-xs text-rose-700">
                {error}
              </div>
            )}
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Full Name</label>
                <input
                  required
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="Amara Okafor"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Phone / WhatsApp Number</label>
                <input
                  required
                  value={form.phone}
                  onChange={(e) => setForm({ ...form, phone: e.target.value })}
                  placeholder="+254 712 345 678"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Email Address</label>
                <input
                  type="email"
                  value={form.email}
                  onChange={(e) => setForm({ ...form, email: e.target.value })}
                  placeholder="patient@example.com"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Gender</label>
                  <select
                    value={form.gender}
                    onChange={(e) => setForm({ ...form, gender: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  >
                    <option value="">Select...</option>
                    <option value="Female">Female</option>
                    <option value="Male">Male</option>
                    <option value="Other">Other</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Blood Type</label>
                  <select
                    value={form.blood_type}
                    onChange={(e) => setForm({ ...form, blood_type: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  >
                    <option value="">Unknown</option>
                    {['O+', 'O-', 'A+', 'A-', 'B+', 'B-', 'AB+', 'AB-'].map((b) => (
                      <option key={b} value={b}>
                        {b}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Date of Birth</label>
                  <input
                    type="date"
                    value={form.dob}
                    onChange={(e) => setForm({ ...form, dob: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Insurance</label>
                  <input
                    value={form.insurance}
                    onChange={(e) => setForm({ ...form, insurance: e.target.value })}
                    placeholder="SHA / NHIF / AAR"
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowCreateModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={saving}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0] disabled:opacity-50"
              >
                {saving ? 'Saving...' : 'Save Patient'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
