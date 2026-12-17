"use client"
import React, { useEffect, useState, useCallback } from 'react'
import api from '../lib/api'
import { usePermissions } from '../context/PermissionContext'
import {
  SPECIALTY_OPTIONS,
  WEEKDAYS,
  INITIAL_DOCTOR_FORM,
  parseWorkDaysSet,
  toggleWorkDayInString,
} from '../lib/doctorOptions'

export default function DoctorManagement({ tenant = 'default', onDoctorsChanged = null }) {
  const { can } = usePermissions()

  const canManageDoctors = can('doctors.manage')
  const canViewDoctors = can('doctors.view') || canManageDoctors

  const [doctors, setDoctors] = useState([])
  const [branches, setBranches] = useState([])
  const [loading, setLoading] = useState(false)
  const [editingDoctor, setEditingDoctor] = useState(null)
  const [doctorForm, setDoctorForm] = useState(INITIAL_DOCTOR_FORM)
  const [customSpecialtyMode, setCustomSpecialtyMode] = useState(false)
  const [doctorMsg, setDoctorMsg] = useState({ error: '', success: '' })

  const fetchDoctors = useCallback(async () => {
    if (!canViewDoctors) return []
    setLoading(true)
    try {
      const [docRes, branchRes] = await Promise.all([
        api.get(`/t/${tenant}/admin/doctors`),
        api.get(`/t/${tenant}/branches`).catch(() => ({ data: [] })),
      ])
      const docList = Array.isArray(docRes.data) ? docRes.data : []
      setDoctors(docList)
      setBranches(branchRes.data || [])
      return docList
    } catch (err) {
      setDoctorMsg({ error: err?.response?.data?.message || 'Failed to load doctors', success: '' })
      return []
    } finally {
      setLoading(false)
    }
  }, [tenant, canViewDoctors])

  useEffect(() => {
    fetchDoctors()
  }, [fetchDoctors])

  const [pendingExtraConfirm, setPendingExtraConfirm] = useState(null)

  const submitDoctorPayload = async (confirmExtra = false) => {
    setDoctorMsg({ error: '', success: '' })
    if (!doctorForm.name.trim()) {
      setDoctorMsg({ error: 'Doctor name is required', success: '' })
      return
    }
    try {
      const payload = {
        ...doctorForm,
        slot_minutes: Number(doctorForm.slot_minutes) || 30,
        consultation_fee: Number(doctorForm.consultation_fee) || 0,
        branch_id: doctorForm.branch_id ? Number(doctorForm.branch_id) : null,
        confirm_extra_doctor: Boolean(confirmExtra),
      }
      let savedDoc = null
      if (editingDoctor) {
        const res = await api.patch(`/t/${tenant}/admin/doctors/${editingDoctor.id}`, payload)
        savedDoc = res?.data
        setDoctorMsg({ error: '', success: 'Doctor updated successfully!' })
      } else {
        const res = await api.post(`/t/${tenant}/admin/doctors`, payload)
        savedDoc = res?.data
        setDoctorMsg({ error: '', success: 'Doctor added successfully!' })
      }

      setPendingExtraConfirm(null)
      setEditingDoctor(null)
      setDoctorForm(INITIAL_DOCTOR_FORM)
      setCustomSpecialtyMode(false)
      const freshList = await fetchDoctors()
      const syncedList = freshList.length > 0
        ? freshList
        : savedDoc && savedDoc.name
          ? [...doctors.filter((d) => d.id !== savedDoc.id), savedDoc]
          : doctors
      onDoctorsChanged?.(syncedList)
    } catch (err) {
      const code = err?.response?.data?.code
      const extraInfo = err?.response?.data?.extra_doctor
      if (code === 'EXTRA_DOCTOR_CONFIRM_REQUIRED' && extraInfo) {
        setPendingExtraConfirm(extraInfo)
        setDoctorMsg({ error: '', success: '' })
        return
      }
      setPendingExtraConfirm(null)
      setDoctorMsg({ error: err?.response?.data?.message || 'Failed to save doctor', success: '' })
    }
  }

  const handleSaveDoctor = async (e) => {
    e.preventDefault()
    if (!canManageDoctors) return
    await submitDoctorPayload(false)
  }

  const handleEditClick = (doc) => {
    if (!canManageDoctors) return
    const docSpecialty = doc.specialty || ''
    setEditingDoctor(doc)
    setCustomSpecialtyMode(Boolean(docSpecialty && !SPECIALTY_OPTIONS.includes(docSpecialty)))
    setDoctorForm({
      name: doc.name || '',
      specialty: docSpecialty,
      bio: doc.bio || '',
      work_days: doc.work_days || 'Mon,Tue,Wed,Thu,Fri',
      work_start: doc.work_start || '09:00',
      work_end: doc.work_end || '17:00',
      slot_minutes: doc.slot_minutes || 30,
      consultation_fee: doc.consultation_fee || 0,
      branch_id: doc.branch_id || '',
      branch_name: doc.branch_name || '',
      google_calendar_id: doc.google_calendar_id || '',
    })
    setDoctorMsg({ error: '', success: '' })
  }

  const handleToggleActive = async (doc) => {
    if (!canManageDoctors) return
    const action = doc.active ? 'deactivate' : 'activate'
    if (!window.confirm(`Are you sure you want to ${action} ${doc.name}?`)) return

    try {
      await api.patch(`/t/${tenant}/admin/doctors/${doc.id}`, {
        active: !doc.active,
      })
      const freshList = await fetchDoctors()
      onDoctorsChanged?.(freshList)
    } catch (err) {
      alert(err?.response?.data?.message || 'Failed to update doctor status')
    }
  }

  const selectedWorkDays = parseWorkDaysSet(doctorForm.work_days)

  const toggleWorkDay = (day) => {
    setDoctorForm({ ...doctorForm, work_days: toggleWorkDayInString(doctorForm.work_days, day) })
  }

  if (!canViewDoctors) {
    return (
      <div className="bg-amber-50 border border-amber-200 rounded-xl p-6 text-amber-900 text-center space-y-2">
        <span className="text-2xl" aria-hidden="true">🔒</span>
        <h3 className="font-bold text-sm">Access Restricted</h3>
        <p className="text-xs text-amber-700">
          You lack the &quot;doctors.view&quot; or &quot;doctors.manage&quot; permission to view the clinic doctors directory.
        </p>
      </div>
    )
  }

  return (
    <section className="bg-white border rounded-xl p-5 shadow-sm space-y-6" data-testid="doctor-management">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 border-b pb-4">
        <div>
          <h2 className="text-xl font-bold text-slate-900">Clinic Doctors</h2>
          <p className="text-xs text-slate-500">
            Manage physician profiles, working schedules, consultation slot lengths, and availability.
          </p>
        </div>
        {!canManageDoctors && (
          <span className="inline-flex items-center px-2.5 py-1 rounded-full text-xs font-medium bg-slate-100 text-slate-600 border">
            Read-only (requires doctors.manage to edit)
          </span>
        )}
        {canManageDoctors && editingDoctor && (
          <button
            type="button"
            onClick={() => {
              setEditingDoctor(null)
              setDoctorForm(INITIAL_DOCTOR_FORM)
            }}
            className="text-xs text-blue-600 hover:underline font-medium"
          >
            + Switch to Add New Doctor
          </button>
        )}
      </div>

      {doctorMsg.error && (
        <div className="p-3 bg-red-50 border border-red-200 text-red-700 text-sm rounded-lg">
          {doctorMsg.error}
        </div>
      )}
      {doctorMsg.success && (
        <div className="p-3 bg-green-50 border border-green-200 text-green-700 text-sm rounded-lg">
          {doctorMsg.success}
        </div>
      )}
      {pendingExtraConfirm && (
        <div className="p-4 bg-amber-50 border border-amber-300 text-amber-950 rounded-xl space-y-2 text-xs">
          <div className="font-bold">Extra Doctor Seat Confirmation Required</div>
          <p>{pendingExtraConfirm.message}</p>
          <div className="flex flex-wrap gap-2">
            {!pendingExtraConfirm.requires_checkout && (
              <button
                type="button"
                onClick={() => submitDoctorPayload(true)}
                className="px-3 py-1.5 rounded-lg bg-amber-700 hover:bg-amber-800 text-white font-semibold"
              >
                Confirm &amp; Add (+KES {pendingExtraConfirm.extra_doctor_kes}/mo)
              </button>
            )}
            <button
              type="button"
              onClick={() => setPendingExtraConfirm(null)}
              className="px-3 py-1.5 rounded-lg border border-amber-300 bg-white text-amber-900 font-semibold"
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      {/* Add / Edit Form (gated by doctors.manage) */}
      {canManageDoctors && (
        <form onSubmit={handleSaveDoctor} className="bg-slate-50 p-4 rounded-xl space-y-4 border">
          <h3 className="text-sm font-bold text-slate-800">
            {editingDoctor ? `Edit ${editingDoctor.name}` : 'Add New Doctor'}
          </h3>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1">Doctor Name *</label>
              <input
                type="text"
                required
                placeholder="e.g. Dr. Jane Smith"
                className="w-full border rounded-lg p-2 text-sm bg-white"
                value={doctorForm.name}
                onChange={(e) => setDoctorForm({ ...doctorForm, name: e.target.value })}
              />
            </div>
            <div>
              <label htmlFor="doctor-specialty-select" className="block text-xs font-medium text-slate-700 mb-1">Specialty</label>
              <select
                id="doctor-specialty-select"
                className="w-full border rounded-lg p-2 text-sm bg-white"
                value={customSpecialtyMode ? '__other__' : doctorForm.specialty}
                onChange={(e) => {
                  const val = e.target.value
                  if (val === '__other__') {
                    setCustomSpecialtyMode(true)
                    setDoctorForm({
                      ...doctorForm,
                      specialty: SPECIALTY_OPTIONS.includes(doctorForm.specialty) ? '' : doctorForm.specialty,
                    })
                  } else {
                    setCustomSpecialtyMode(false)
                    setDoctorForm({ ...doctorForm, specialty: val })
                  }
                }}
              >
                <option value="">Select specialty...</option>
                {SPECIALTY_OPTIONS.map((spec) => (
                  <option key={spec} value={spec}>
                    {spec}
                  </option>
                ))}
                <option value="__other__">Other (Custom)...</option>
              </select>
              {customSpecialtyMode && (
                <input
                  type="text"
                  placeholder="Enter custom specialty"
                  className="mt-2 w-full border rounded-lg p-2 text-sm bg-white"
                  value={doctorForm.specialty}
                  onChange={(e) => setDoctorForm({ ...doctorForm, specialty: e.target.value })}
                />
              )}
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1">Slot Length (Minutes)</label>
              <input
                type="number"
                min={10}
                max={120}
                className="w-full border rounded-lg p-2 text-sm bg-white"
                value={doctorForm.slot_minutes}
                onChange={(e) => setDoctorForm({ ...doctorForm, slot_minutes: Number(e.target.value) })}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div>
              <span className="block text-xs font-medium text-slate-700 mb-1">Work Days</span>
              <div className="flex flex-wrap gap-1.5" role="group" aria-label="Work Days">
                {WEEKDAYS.map((day) => {
                  const active = selectedWorkDays.has(day)
                  return (
                    <button
                      key={day}
                      type="button"
                      aria-pressed={active}
                      onClick={() => toggleWorkDay(day)}
                      className={`px-2 py-1.5 rounded-md text-xs font-medium border transition ${
                        active
                          ? 'bg-blue-600 text-white border-blue-600'
                          : 'bg-white text-slate-600 border-slate-200 hover:bg-slate-100'
                      }`}
                    >
                      {day}
                    </button>
                  )
                })}
              </div>
            </div>
            <div>
              <label htmlFor="doctor-work-start" className="block text-xs font-medium text-slate-700 mb-1">Shift Start Time</label>
              <input
                id="doctor-work-start"
                type="time"
                className="w-full border rounded-lg p-2 text-sm bg-white"
                value={doctorForm.work_start}
                onChange={(e) => setDoctorForm({ ...doctorForm, work_start: e.target.value })}
              />
            </div>
            <div>
              <label htmlFor="doctor-work-end" className="block text-xs font-medium text-slate-700 mb-1">Shift End Time</label>
              <input
                id="doctor-work-end"
                type="time"
                className="w-full border rounded-lg p-2 text-sm bg-white"
                value={doctorForm.work_end}
                onChange={(e) => setDoctorForm({ ...doctorForm, work_end: e.target.value })}
              />
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1">Bio / Profile Notes</label>
            <textarea
              rows={2}
              placeholder="e.g. Specialist in cardiovascular wellness and preventative medicine."
              className="w-full border rounded-lg p-2 text-sm bg-white"
              value={doctorForm.bio}
              onChange={(e) => setDoctorForm({ ...doctorForm, bio: e.target.value })}
            />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1">Consultation Fee (KES / USD)</label>
              <input
                type="number"
                min={0}
                placeholder="e.g. 2500"
                className="w-full border rounded-lg p-2 text-sm bg-white"
                value={doctorForm.consultation_fee}
                onChange={(e) => setDoctorForm({ ...doctorForm, consultation_fee: e.target.value })}
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1">Hospital Branch / Wing</label>
              {branches.length > 0 ? (
                <select
                  className="w-full border rounded-lg p-2 text-sm bg-white"
                  value={doctorForm.branch_id}
                  onChange={(e) => {
                    const selected = branches.find((b) => String(b.id) === e.target.value)
                    setDoctorForm({
                      ...doctorForm,
                      branch_id: e.target.value,
                      branch_name: selected ? selected.name : '',
                    })
                  }}
                >
                  <option value="">Main Clinic / All Branches</option>
                  {branches.map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.name}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  type="text"
                  placeholder="e.g. Westlands Wing"
                  className="w-full border rounded-lg p-2 text-sm bg-white"
                  value={doctorForm.branch_name}
                  onChange={(e) => setDoctorForm({ ...doctorForm, branch_name: e.target.value })}
                />
              )}
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1">
              Google Calendar ID (Optional - e.g. dr.smith@clinic.com)
            </label>
            <input
              type="text"
              placeholder="primary or doctor's specific Google Calendar email"
              className="w-full border rounded-lg p-2 text-sm bg-white"
              value={doctorForm.google_calendar_id}
              onChange={(e) => setDoctorForm({ ...doctorForm, google_calendar_id: e.target.value })}
            />
            <span className="text-[10px] text-slate-500">
              Leave blank to sync to the clinic&apos;s default calendar.
            </span>
          </div>

          <div className="flex justify-end gap-2">
            {editingDoctor && (
              <button
                type="button"
                onClick={() => {
                  setEditingDoctor(null)
                  setDoctorForm(INITIAL_DOCTOR_FORM)
                  setCustomSpecialtyMode(false)
                }}
                className="px-3 py-1.5 border rounded-lg text-xs font-medium text-slate-600 hover:bg-slate-100 transition"
              >
                Cancel
              </button>
            )}
            <button
              type="submit"
              className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-xs font-semibold shadow-sm transition"
            >
              {editingDoctor ? 'Update Doctor' : 'Add Doctor'}
            </button>
          </div>
        </form>
      )}

      {/* Doctor Cards / Table */}
      {loading ? (
        <div className="text-center py-8 text-slate-400 text-xs">Loading doctors directory...</div>
      ) : doctors.length === 0 ? (
        <div className="text-center py-8 text-slate-400 text-xs">No doctors configured yet.</div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
          {doctors.map((doc) => (
            <div
              key={doc.id}
              className="border rounded-xl p-4 bg-white shadow-sm flex flex-col justify-between space-y-3"
            >
              <div>
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <h4 className="font-bold text-slate-900 text-sm">{doc.name}</h4>
                    <p className="text-xs text-blue-600 font-medium">{doc.specialty || 'General Practice'}</p>
                  </div>
                  <span
                    className={`px-2 py-0.5 rounded-full text-[10px] font-bold uppercase tracking-wider ${
                      doc.active ? 'bg-emerald-100 text-emerald-800' : 'bg-slate-100 text-slate-500 line-through'
                    }`}
                  >
                    {doc.active ? 'Active' : 'Inactive'}
                  </span>
                </div>

                {doc.bio && <p className="text-xs text-slate-500 mt-2 line-clamp-2">{doc.bio}</p>}

                <div className="mt-3 pt-2 border-t border-slate-100 text-[11px] text-slate-600 space-y-1">
                  <div>
                    <span className="font-medium text-slate-500">Days:</span> {doc.work_days || 'Mon-Fri'}
                  </div>
                  <div>
                    <span className="font-medium text-slate-500">Hours:</span> {doc.work_start} - {doc.work_end} ({doc.slot_minutes || 30}m slots)
                  </div>
                  {doc.consultation_fee > 0 && (
                    <div>
                      <span className="font-medium text-slate-500">Fee:</span> {doc.consultation_fee}
                    </div>
                  )}
                  {doc.branch_name && (
                    <div>
                      <span className="font-medium text-slate-500">Branch:</span> {doc.branch_name}
                    </div>
                  )}
                </div>
              </div>

              {canManageDoctors && (
                <div className="pt-2 border-t border-slate-100 flex items-center justify-end gap-2 text-xs">
                  <button
                    type="button"
                    onClick={() => handleEditClick(doc)}
                    className="text-blue-600 hover:text-blue-800 font-medium"
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    onClick={() => handleToggleActive(doc)}
                    className={`font-medium ${doc.active ? 'text-rose-600 hover:text-rose-800' : 'text-emerald-600 hover:text-emerald-800'}`}
                  >
                    {doc.active ? 'Deactivate' : 'Activate'}
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
