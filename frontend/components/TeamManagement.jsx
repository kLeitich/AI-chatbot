"use client"
import { useEffect, useState, useCallback } from 'react'
import api from '../lib/api'
import { clinicApi } from '../services/clinicApi'

const PERMISSION_GROUPS = [
  {
    key: 'scheduling',
    label: 'Scheduling & Operations',
    permissions: [
      'appointments.view',
      'appointments.create',
      'appointments.edit',
      'appointments.confirm',
      'appointments.cancel',
      'appointments.delete',
      'doctors.view',
      'doctors.manage',
      'reasons.manage',
      'settings.manage',
      'billing.view',
      'notifications.send',
    ],
  },
  {
    key: 'clinical',
    label: 'Clinical',
    permissions: [
      'patients.view',
      'patients.manage',
      'records.view',
      'records.write',
      'prescriptions.write',
      'flow.view',
      'flow.manage',
    ],
  },
]

const PRESET_MAP = {
  viewer: ['appointments.view', 'doctors.view'],
  doctor: [
    'appointments.view',
    'appointments.create',
    'appointments.edit',
    'doctors.view',
    'patients.view',
    'records.view',
    'records.write',
    'prescriptions.write',
    'flow.view',
  ],
  clinician: [
    'patients.view',
    'records.view',
    'records.write',
    'prescriptions.write',
    'flow.view',
  ],
  receptionist: [
    'appointments.view',
    'appointments.create',
    'appointments.edit',
    'appointments.confirm',
    'appointments.cancel',
    'doctors.view',
    'patients.view',
    'patients.manage',
    'flow.view',
    'flow.manage',
  ],
  manager: [
    'appointments.view',
    'appointments.create',
    'appointments.edit',
    'appointments.confirm',
    'appointments.cancel',
    'appointments.delete',
    'doctors.view',
    'doctors.manage',
    'reasons.manage',
    'settings.manage',
    'patients.view',
    'patients.manage',
    'records.view',
    'flow.view',
    'flow.manage',
  ],
}

export default function TeamManagement({ tenant }) {
  const [users, setUsers] = useState([])
  const [doctors, setDoctors] = useState([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [tempPasswordNotice, setTempPasswordNotice] = useState(null)

  // Add user modal state
  const [showAddModal, setShowAddModal] = useState(false)
  const [addEmail, setAddEmail] = useState('')
  const [addName, setAddName] = useState('')
  const [addJobTitle, setAddJobTitle] = useState('Receptionist')
  const [addDoctorId, setAddDoctorId] = useState('')
  const [addCalendarScope, setAddCalendarScope] = useState('all')
  const [addCanSyncOwnCalendar, setAddCanSyncOwnCalendar] = useState(true)
  const [addPreset, setAddPreset] = useState('receptionist')
  const [customPerms, setCustomPerms] = useState([])
  const [addPassword, setAddPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)

  // Edit permissions modal state
  const [editPermUser, setEditPermUser] = useState(null)
  const [editPermPreset, setEditPermPreset] = useState('custom')
  const [editPerms, setEditPerms] = useState([])
  const [editPermError, setEditPermError] = useState('')
  const [editPermSubmitting, setEditPermSubmitting] = useState(false)

  // Edit visibility & calendar scope modal state
  const [editVisUser, setEditVisUser] = useState(null)
  const [editVisScope, setEditVisScope] = useState('all')
  const [editVisSyncOwn, setEditVisSyncOwn] = useState(true)
  const [editVisDoctorId, setEditVisDoctorId] = useState('')
  const [editVisJobTitle, setEditVisJobTitle] = useState('')
  const [editVisSubmitting, setEditVisSubmitting] = useState(false)
  const [editVisError, setEditVisError] = useState('')

  const loadUsers = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [usersRes, docsRes] = await Promise.all([
        api.get(`/t/${tenant}/admin/users`),
        api.get(`/t/${tenant}/admin/doctors`).catch(() => ({ data: [] })),
      ])
      setUsers(usersRes.data || [])
      setDoctors(Array.isArray(docsRes?.data) ? docsRes.data : [])
    } catch (e) {
      setError(e?.response?.data?.message || 'Failed to load team members')
    } finally {
      setLoading(false)
    }
  }, [tenant])

  useEffect(() => {
    loadUsers()
  }, [loadUsers])

  const handleToggleStatus = async (user) => {
    const newStatus = user.status === 'active' ? 'disabled' : 'active'
    const confirmMsg = newStatus === 'disabled'
      ? `Are you sure you want to disable ${user.email}? They will immediately lose access.`
      : `Enable account for ${user.email}?`
    if (!confirm(confirmMsg)) return

    setError('')
    try {
      await api.patch(`/t/${tenant}/admin/users/${user.id}/status`, { status: newStatus })
      await loadUsers()
    } catch (e) {
      const msg = e?.response?.data?.message || 'Failed to update user status'
      setError(msg)
      alert(msg)
    }
  }

  const handleResetPassword = async (user) => {
    if (!confirm(`Reset password for ${user.email}? A temporary password will be generated.`)) return

    setError('')
    try {
      const res = await api.post(`/t/${tenant}/admin/users/${user.id}/reset-password`, {})
      setTempPasswordNotice({
        email: user.email,
        password: res.data?.temporary_password,
        action: 'reset',
      })
      await loadUsers()
    } catch (e) {
      const msg = e?.response?.data?.message || 'Failed to reset password'
      setError(msg)
      alert(msg)
    }
  }

  const handleAddUserSubmit = async (e) => {
    e.preventDefault()
    setSubmitting(true)
    setError('')
    try {
      const payload = {
        email: addEmail,
        name: addName,
        job_title: addJobTitle,
        calendar_scope: addCalendarScope,
        can_sync_own_calendar: addCanSyncOwnCalendar,
      }
      if (addDoctorId) {
        payload.doctor_id = Number(addDoctorId)
      }
      if (addPreset === 'custom') {
        payload.permissions = customPerms
      } else {
        payload.preset = addPreset
      }
      if (addPassword.trim()) {
        payload.password = addPassword.trim()
      }

      const res = await api.post(`/t/${tenant}/admin/users`, payload)
      setTempPasswordNotice({
        email: res.data?.email || addEmail,
        password: res.data?.temporary_password,
        inviteToken: res.data?.invite_token || '',
        action: 'create',
      })
      setShowAddModal(false)
      setAddEmail('')
      setAddName('')
      setAddJobTitle('Receptionist')
      setAddDoctorId('')
      setAddCalendarScope('all')
      setAddCanSyncOwnCalendar(true)
      setAddPassword('')
      setAddPreset('receptionist')
      setCustomPerms([])
      await loadUsers()
    } catch (e) {
      const msg = e?.response?.data?.message || 'Failed to create user'
      setError(msg)
      alert(msg)
    } finally {
      setSubmitting(false)
    }
  }

  const openEditPermissions = (user) => {
    setEditPermUser(user)
    setEditPerms([...(user.permissions || [])])
    setEditPermPreset('custom')
    setEditPermError('')
  }

  const handleEditPresetChange = (preset) => {
    setEditPermPreset(preset)
    if (preset !== 'custom' && PRESET_MAP[preset]) {
      setEditPerms([...PRESET_MAP[preset]])
    }
  }

  const toggleEditPerm = (perm) => {
    setEditPermPreset('custom')
    if (editPerms.includes(perm)) {
      setEditPerms(editPerms.filter((p) => p !== perm))
    } else {
      setEditPerms([...editPerms, perm])
    }
  }

  const handleUpdatePermissionsSubmit = async (e) => {
    e.preventDefault()
    if (!editPermUser) return
    setEditPermSubmitting(true)
    setEditPermError('')

    try {
      const payload = editPermPreset === 'custom'
        ? { permissions: editPerms }
        : { preset: editPermPreset }

      await api.patch(`/t/${tenant}/admin/users/${editPermUser.id}/permissions`, payload)
      setEditPermUser(null)
      await loadUsers()
    } catch (err) {
      setEditPermError(err?.response?.data?.message || 'Failed to update permissions')
    } finally {
      setEditPermSubmitting(false)
    }
  }

  const toggleCustomPerm = (perm) => {
    if (customPerms.includes(perm)) {
      setCustomPerms(customPerms.filter((p) => p !== perm))
    } else {
      setCustomPerms([...customPerms, perm])
    }
  }

  const openEditVisibility = (user) => {
    setEditVisUser(user)
    setEditVisScope(user.calendar_scope === 'own' ? 'own' : 'all')
    setEditVisSyncOwn(user.can_sync_own_calendar !== false)
    setEditVisDoctorId(user.doctor_id ? String(user.doctor_id) : '')
    setEditVisJobTitle(user.job_title || '')
    setEditVisError('')
  }

  const handleUpdateVisibilitySubmit = async (e) => {
    e.preventDefault()
    if (!editVisUser) return
    setEditVisSubmitting(true)
    setEditVisError('')
    try {
      await clinicApi.updateUserVisibility(tenant, editVisUser.id, {
        calendar_scope: editVisScope,
        can_sync_own_calendar: editVisSyncOwn,
        doctor_id: editVisDoctorId ? Number(editVisDoctorId) : 0,
        job_title: editVisJobTitle.trim(),
      })
      setEditVisUser(null)
      await loadUsers()
    } catch (err) {
      setEditVisError(err?.response?.data?.message || 'Failed to update calendar visibility')
    } finally {
      setEditVisSubmitting(false)
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-xl font-semibold text-slate-900">Team & Access</h2>
          <p className="text-sm text-slate-500">Add users and control what each person can do</p>
        </div>
        <button
          onClick={() => setShowAddModal(true)}
          className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium rounded-lg shadow-sm transition"
        >
          + Add Staff Member
        </button>
      </div>

      {tempPasswordNotice && (
        <div className="bg-amber-50 border border-amber-300 rounded-xl p-4 text-amber-900 flex items-start justify-between">
          <div>
            <h4 className="font-semibold text-amber-900">Temporary Password Generated</h4>
            <p className="text-sm mt-1">
              For account: <strong className="font-mono">{tempPasswordNotice.email}</strong>
            </p>
            <p className="text-sm mt-1">
              Temporary Password: <strong className="bg-white px-2 py-0.5 border border-amber-200 rounded font-mono text-base">{tempPasswordNotice.password}</strong>
            </p>
            {tempPasswordNotice.inviteToken && (
              <p className="text-xs mt-1.5">
                Google SSO Invite Token (7d):{' '}
                <strong className="bg-white px-2 py-0.5 border border-amber-200 rounded font-mono select-all">
                  {tempPasswordNotice.inviteToken}
                </strong>
              </p>
            )}
            <p className="text-xs text-amber-700 mt-2">
              Please copy this password and securely share it with the team member. They will be required to change it on their next login.
            </p>
          </div>
          <button
            onClick={() => setTempPasswordNotice(null)}
            className="text-amber-700 hover:text-amber-900 font-bold ml-4"
          >
            ✕
          </button>
        </div>
      )}

      {error && (
        <div className="bg-red-50 border border-red-200 text-red-700 p-3 rounded-lg text-sm">
          {error}
        </div>
      )}

      {loading ? (
        <p className="text-gray-500 py-6 text-center">Loading team members...</p>
      ) : (
        <div className="overflow-x-auto border rounded-xl bg-white shadow-sm">
          <table className="min-w-full text-sm">
            <thead className="bg-slate-100 text-slate-700">
              <tr>
                <th className="p-3 text-left">User</th>
                <th className="p-3 text-left">Role</th>
                <th className="p-3 text-left">Status</th>
                <th className="p-3 text-left">Permissions</th>
                <th className="p-3 text-left">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200">
              {users.map((u) => (
                <tr key={u.id} className="hover:bg-slate-50">
                  <td className="p-3">
                    <div className="font-medium text-slate-900">
                      {u.full_name ? `${u.full_name} ` : ''}
                      <span className={u.full_name ? 'text-xs text-slate-500 font-normal' : ''}>
                        {u.full_name ? `(${u.email})` : u.email}
                      </span>
                    </div>
                    <div className="flex flex-wrap gap-1 mt-1">
                      {u.job_title && (
                        <span className="text-[10px] font-semibold text-[#304BFF] bg-[#EEF1FF] px-1.5 py-0.5 rounded">
                          {u.job_title}
                        </span>
                      )}
                      {u.role !== 'tenant_admin' && (
                        <>
                          <span
                            className={`text-[10px] font-semibold px-1.5 py-0.5 rounded ${
                              u.calendar_scope === 'own'
                                ? 'bg-amber-50 text-amber-800 border border-amber-200'
                                : 'bg-slate-100 text-slate-600'
                            }`}
                          >
                            {u.calendar_scope === 'own' ? 'Own Schedule Only' : 'All Clinic'}
                          </span>
                          <span
                            className={`text-[10px] font-semibold px-1.5 py-0.5 rounded ${
                              u.user_onboarding_completed
                                ? 'bg-emerald-50 text-emerald-700'
                                : 'bg-slate-100 text-slate-600'
                            }`}
                          >
                            {u.user_onboarding_completed ? 'Onboarded' : 'Onboarding Pending'}
                          </span>
                        </>
                      )}
                      {u.google_calendar_connected && (
                        <span className="text-[10px] font-semibold text-emerald-800 bg-emerald-50 border border-emerald-200 px-1.5 py-0.5 rounded">
                          GCal Synced{u.google_connected_email ? ` (${u.google_connected_email})` : ''}
                        </span>
                      )}
                      {u.must_change_password && (
                        <span className="text-xs text-amber-600 bg-amber-50 border border-amber-200 px-1.5 py-0.5 rounded">
                          Must change password
                        </span>
                      )}
                    </div>
                  </td>
                  <td className="p-3">
                    <span className={`px-2 py-0.5 rounded text-xs font-semibold ${
                      u.role === 'tenant_admin' ? 'bg-purple-100 text-purple-800' : 'bg-slate-100 text-slate-800'
                    }`}>
                      {u.role}
                    </span>
                  </td>
                  <td className="p-3">
                    <span className={`px-2 py-0.5 rounded text-xs font-semibold ${
                      u.status === 'active' ? 'bg-green-100 text-green-800' : 'bg-red-100 text-red-800'
                    }`}>
                      {u.status}
                    </span>
                  </td>
                  <td className="p-3 max-w-xs">
                    {u.role === 'tenant_admin' ? (
                      <span className="text-xs text-slate-500 italic">Full Clinic Admin Access</span>
                    ) : (
                      <div className="flex flex-wrap gap-1">
                        {(u.permissions || []).length === 0 ? (
                          <span className="text-xs text-gray-400 italic">No permissions assigned</span>
                        ) : (
                          (u.permissions || []).map((p) => (
                            <span key={p} className="bg-blue-50 text-blue-700 text-xs px-1.5 py-0.5 rounded border border-blue-200">
                              {p}
                            </span>
                          ))
                        )}
                      </div>
                    )}
                  </td>
                  <td className="p-3">
                    <div className="flex flex-wrap gap-2">
                      {u.role !== 'tenant_admin' && (
                        <>
                          <button
                            onClick={() => openEditPermissions(u)}
                            className="px-2.5 py-1 rounded text-xs font-medium bg-blue-600 hover:bg-blue-700 text-white transition"
                          >
                            Edit Permissions
                          </button>
                          <button
                            onClick={() => openEditVisibility(u)}
                            className="px-2.5 py-1 rounded text-xs font-medium bg-[#142157] hover:bg-[#1E2F7A] text-white transition"
                          >
                            Calendar &amp; Scope
                          </button>
                          <button
                            onClick={() => handleToggleStatus(u)}
                            className={`px-2.5 py-1 rounded text-xs font-medium text-white transition ${
                              u.status === 'active' ? 'bg-gray-600 hover:bg-gray-700' : 'bg-green-600 hover:bg-green-700'
                            }`}
                          >
                            {u.status === 'active' ? 'Disable' : 'Enable'}
                          </button>
                        </>
                      )}
                      <button
                        onClick={() => handleResetPassword(u)}
                        className="px-2.5 py-1 rounded text-xs font-medium bg-amber-600 hover:bg-amber-700 text-white transition"
                      >
                        Reset Password
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Edit Permissions Modal */}
      {editPermUser && (
        <div className="fixed inset-0 bg-black/50 grid place-items-center p-4 z-50">
          <div className="bg-white rounded-2xl shadow-xl w-full max-w-md p-6 space-y-4">
            <div>
              <h3 className="text-lg font-bold text-slate-900">Edit Permissions</h3>
              <p className="text-xs text-slate-500">Updating access privileges for {editPermUser.email}</p>
            </div>

            {editPermError && (
              <div className="p-3 bg-red-50 border border-red-200 text-red-700 text-xs rounded-lg">
                {editPermError}
              </div>
            )}

            <form onSubmit={handleUpdatePermissionsSubmit} className="space-y-4">
              <div>
                <label className="block text-xs font-semibold text-slate-700 mb-1">Apply Role Preset</label>
                <select
                  value={editPermPreset}
                  onChange={(e) => handleEditPresetChange(e.target.value)}
                  className="w-full border rounded-lg p-2 text-sm bg-white"
                >
                  <option value="custom">Custom Selection</option>
                  <option value="clinician">Clinician (Patients, clinical notes, allergies &amp; prescriptions)</option>
                  <option value="doctor">Doctor (Appointments + Clinician chart access)</option>
                  <option value="viewer">Viewer (View appointments & doctors only)</option>
                  <option value="receptionist">Receptionist (Appointments, demographics &amp; patient flow)</option>
                  <option value="manager">Manager (Operations + read-only clinical records)</option>
                </select>
              </div>

              <div className="border rounded-lg p-3 bg-slate-50 space-y-3 max-h-72 overflow-y-auto">
                {PERMISSION_GROUPS.map((group) => (
                  <div key={group.key} className="space-y-1.5" data-testid={`permission-group-${group.key}`}>
                    <span className="text-[11px] font-bold uppercase tracking-wider text-slate-600 block">
                      {group.label}
                    </span>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                      {group.permissions.map((perm) => (
                        <label key={perm} className="flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={editPerms.includes(perm)}
                            onChange={() => toggleEditPerm(perm)}
                          />
                          <span>{perm}</span>
                        </label>
                      ))}
                    </div>
                  </div>
                ))}
              </div>

              <div className="flex justify-end gap-2 pt-2 border-t">
                <button
                  type="button"
                  onClick={() => setEditPermUser(null)}
                  className="px-4 py-2 border rounded-lg text-sm text-slate-700 hover:bg-slate-50"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={editPermSubmitting}
                  className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm font-medium transition disabled:opacity-60"
                >
                  {editPermSubmitting ? 'Saving...' : 'Save Permissions'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Add Staff Modal */}
      {showAddModal && (
        <div className="fixed inset-0 bg-black/50 grid place-items-center p-4 z-50">
          <div className="bg-white rounded-2xl shadow-xl w-full max-w-lg p-6 space-y-4">
            <h3 className="text-lg font-semibold text-slate-900">Add Staff Member</h3>
            <form onSubmit={handleAddUserSubmit} className="space-y-4">
              <div>
                <label className="block text-sm font-medium text-slate-700 mb-1">Email Address *</label>
                <input
                  type="email"
                  required
                  value={addEmail}
                  onChange={(e) => setAddEmail(e.target.value)}
                  className="w-full border rounded-lg p-2.5 text-sm"
                  placeholder="staff@clinic.com"
                />
              </div>

              <div>
                <label className="block text-sm font-medium text-slate-700 mb-1">Name (Optional)</label>
                <input
                  type="text"
                  value={addName}
                  onChange={(e) => setAddName(e.target.value)}
                  className="w-full border rounded-lg p-2.5 text-sm"
                  placeholder="Jane Wanjiku"
                />
              </div>

              <div>
                <label className="block text-sm font-medium text-slate-700 mb-1">Role Preset</label>
                <select
                  value={addPreset}
                  onChange={(e) => {
                    const nextPreset = e.target.value
                    setAddPreset(nextPreset)
                    if (nextPreset === 'clinician') setAddJobTitle('Clinician')
                    else if (nextPreset === 'doctor') setAddJobTitle('Doctor')
                    else if (nextPreset === 'receptionist') setAddJobTitle('Receptionist')
                    else if (nextPreset === 'manager') setAddJobTitle('Clinic Manager')
                  }}
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                >
                  <option value="clinician">Clinician (Patients, clinical notes, allergies &amp; prescriptions)</option>
                  <option value="doctor">Doctor (Appointments + Clinician chart access)</option>
                  <option value="receptionist">Receptionist (Appointments, demographics &amp; patient flow)</option>
                  <option value="viewer">Viewer (View appointments & doctors only)</option>
                  <option value="manager">Manager (Operations + read-only clinical records)</option>
                  <option value="custom">Custom Permissions</option>
                </select>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-sm font-medium text-slate-700 mb-1">Job Title</label>
                  <input
                    type="text"
                    value={addJobTitle}
                    onChange={(e) => setAddJobTitle(e.target.value)}
                    className="w-full border rounded-lg p-2.5 text-sm"
                    placeholder="e.g. Doctor, Nurse, Receptionist"
                  />
                </div>
                {doctors.length > 0 && (
                  <div>
                    <label className="block text-sm font-medium text-slate-700 mb-1">
                      Link Doctor Profile (Optional)
                    </label>
                    <select
                      value={addDoctorId}
                      onChange={(e) => setAddDoctorId(e.target.value)}
                      className="w-full border rounded-lg p-2.5 text-sm bg-white"
                    >
                      <option value="">None</option>
                      {doctors.map((d) => (
                        <option key={d.id} value={d.id}>
                          {d.name}
                        </option>
                      ))}
                    </select>
                  </div>
                )}
              </div>

              {addPreset === 'custom' && (
                <div className="border rounded-lg p-3 bg-slate-50 space-y-3 max-h-64 overflow-y-auto">
                  {PERMISSION_GROUPS.map((group) => (
                    <div key={group.key} className="space-y-1.5">
                      <span className="text-[11px] font-bold uppercase tracking-wider text-slate-600 block">
                        {group.label}
                      </span>
                      <div className="grid grid-cols-2 gap-2">
                        {group.permissions.map((perm) => (
                          <label key={perm} className="flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={customPerms.includes(perm)}
                              onChange={() => toggleCustomPerm(perm)}
                            />
                            <span>{perm}</span>
                          </label>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              )}

              <div>
                <label className="block text-sm font-medium text-slate-700 mb-1">Visibility Scope (Who Can See What)</label>
                <select
                  value={addCalendarScope}
                  onChange={(e) => setAddCalendarScope(e.target.value)}
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                >
                  <option value="all">Entire Clinic (See all appointments &amp; clinic calendar)</option>
                  <option value="own">Own Schedule Only (See only own appointments &amp; personal calendar)</option>
                </select>
                <label className="mt-2 flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={addCanSyncOwnCalendar}
                    onChange={(e) => setAddCanSyncOwnCalendar(e.target.checked)}
                  />
                  <span>Allow user to connect &amp; sync their personal Google Calendar via SSO</span>
                </label>
              </div>

              <div>
                <label className="block text-sm font-medium text-slate-700 mb-1">
                  Temporary Password (Leave blank to auto-generate)
                </label>
                <input
                  type="text"
                  value={addPassword}
                  onChange={(e) => setAddPassword(e.target.value)}
                  className="w-full border rounded-lg p-2.5 text-sm font-mono"
                  placeholder="Leave empty for secure generated password"
                />
              </div>

              <div className="flex justify-end gap-3 pt-2">
                <button
                  type="button"
                  onClick={() => setShowAddModal(false)}
                  className="px-4 py-2 border rounded-lg text-sm text-slate-700 hover:bg-slate-50"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={submitting}
                  className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm font-medium"
                >
                  {submitting ? 'Creating...' : 'Create Staff Member'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
      {/* Edit Visibility & Calendar Scope Modal */}
      {editVisUser && (
        <div className="fixed inset-0 bg-black/50 grid place-items-center p-4 z-50">
          <div className="bg-white rounded-2xl shadow-xl w-full max-w-md p-6 space-y-4">
            <div>
              <h3 className="text-lg font-bold text-slate-900">Calendar &amp; Visibility Scope</h3>
              <p className="text-xs text-slate-500">
                Control which schedules {editVisUser.full_name || editVisUser.email} can see and whether they can connect their personal Google Calendar.
              </p>
            </div>

            {editVisError && (
              <div className="p-3 bg-red-50 border border-red-200 text-red-700 text-xs rounded-lg">
                {editVisError}
              </div>
            )}

            <form onSubmit={handleUpdateVisibilitySubmit} className="space-y-4">
              <div>
                <label htmlFor="vis-scope-select" className="block text-xs font-semibold text-slate-700 mb-1">
                  Appointment &amp; Calendar Visibility
                </label>
                <select
                  id="vis-scope-select"
                  value={editVisScope}
                  onChange={(e) => setEditVisScope(e.target.value)}
                  className="w-full border rounded-lg p-2.5 text-sm bg-white"
                >
                  <option value="all">All Clinic Appointments &amp; Calendars</option>
                  <option value="own">Own Schedule Only (Linked Doctor&apos;s Appointments)</option>
                </select>
              </div>

              <div>
                <label htmlFor="vis-job-title" className="block text-xs font-semibold text-slate-700 mb-1">
                  Job Title
                </label>
                <input
                  id="vis-job-title"
                  type="text"
                  value={editVisJobTitle}
                  onChange={(e) => setEditVisJobTitle(e.target.value)}
                  className="w-full border rounded-lg p-2 text-sm bg-white"
                  placeholder="Doctor, Nurse, Receptionist"
                />
              </div>

              {doctors.length > 0 && (
                <div>
                  <label htmlFor="vis-doctor-link" className="block text-xs font-semibold text-slate-700 mb-1">
                    Linked Doctor Profile
                  </label>
                  <select
                    id="vis-doctor-link"
                    value={editVisDoctorId}
                    onChange={(e) => setEditVisDoctorId(e.target.value)}
                    className="w-full border rounded-lg p-2.5 text-sm bg-white"
                  >
                    <option value="">Not linked to a doctor</option>
                    {doctors.map((d) => (
                      <option key={d.id} value={d.id}>
                        {d.name}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <label className="flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                <input
                  type="checkbox"
                  checked={editVisSyncOwn}
                  onChange={(e) => setEditVisSyncOwn(e.target.checked)}
                />
                <span>Allow personal Google Calendar SSO connection</span>
              </label>

              <div className="flex justify-end gap-2 pt-2 border-t">
                <button
                  type="button"
                  onClick={() => setEditVisUser(null)}
                  className="px-4 py-2 border rounded-lg text-sm text-slate-700 hover:bg-slate-50"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={editVisSubmitting}
                  className="px-4 py-2 bg-[#304BFF] hover:bg-[#243CE0] text-white rounded-lg text-sm font-medium transition disabled:opacity-60"
                >
                  {editVisSubmitting ? 'Saving...' : 'Save Visibility'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  )
}
