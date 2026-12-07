"use client"

import { useState } from 'react'
import {
  Bell,
  Building2,
  ChevronRight,
  KeyRound,
  LogOut,
  Menu,
  Plus,
  Search,
  Sparkles,
  UserCheck,
  UserPlus,
} from 'lucide-react'
import api from '../../lib/api'

export default function TopBar({
  pageTitle,
  clinicName,
  tenant,
  searchQuery,
  onSearchChange,
  onOpenMobileMenu,
  onNewAppointment,
  canCreateAppointment,
  notifications = [],
  onSelectSection,
  userEmail = '',
  userFullName = '',
  userJobTitle = '',
  userRole = '',
  onOpenUserOnboarding,
  onSignOut,
}) {
  const [showNotifications, setShowNotifications] = useState(false)
  const [showProfileMenu, setShowProfileMenu] = useState(false)
  const [showPasswordModal, setShowPasswordModal] = useState(false)
  const [showAddUserModal, setShowAddUserModal] = useState(false)
  const [passwordData, setPasswordData] = useState({
    currentPassword: '',
    newPassword: '',
    confirmPassword: '',
  })
  const [newUserData, setNewUserData] = useState({ email: '', password: '', role: 'user' })
  const [modalError, setModalError] = useState('')
  const [modalSuccess, setModalSuccess] = useState('')
  const [saving, setSaving] = useState(false)

  const handleChangePassword = async () => {
    setModalError('')
    setModalSuccess('')
    if (!passwordData.currentPassword || !passwordData.newPassword) {
      setModalError('Current and new password required')
      return
    }
    if (passwordData.newPassword !== passwordData.confirmPassword) {
      setModalError('New passwords do not match')
      return
    }
    if (passwordData.newPassword.length < 10) {
      setModalError('New password must be at least 10 characters long')
      return
    }

    setSaving(true)
    try {
      await api.post(`/t/${tenant}/change-password`, {
        current_password: passwordData.currentPassword,
        new_password: passwordData.newPassword,
      })
      setModalSuccess('Password changed successfully!')
      setPasswordData({ currentPassword: '', newPassword: '', confirmPassword: '' })
      setTimeout(() => setShowPasswordModal(false), 1200)
    } catch (err) {
      setModalError(err?.response?.data?.message || 'Failed to change password')
    } finally {
      setSaving(false)
    }
  }

  const handleAddUser = async () => {
    setModalError('')
    setModalSuccess('')
    if (!newUserData.email || !newUserData.password) {
      setModalError('Email and password required')
      return
    }
    if (newUserData.password.length < 10) {
      setModalError('Password must be at least 10 characters long')
      return
    }

    setSaving(true)
    try {
      await api.post(`/t/${tenant}/admin/users`, {
        email: newUserData.email,
        password: newUserData.password,
        role: newUserData.role,
      })
      setModalSuccess('User added successfully!')
      setNewUserData({ email: '', password: '', role: 'user' })
      setTimeout(() => setShowAddUserModal(false), 1200)
    } catch (err) {
      setModalError(err?.response?.data?.message || 'Failed to add user')
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <header className="sticky top-0 z-30 border-b border-[#E6E7EB] bg-white/95 backdrop-blur">
        <div className="flex h-16 items-center justify-between gap-3 px-4 sm:px-6">
          {/* Left: Mobile drawer + Breadcrumbs */}
          <div className="flex items-center gap-3 min-w-0">
            <button
              type="button"
              onClick={onOpenMobileMenu}
              className="inline-flex lg:hidden h-9 w-9 items-center justify-center rounded-xl border border-[#E6E7EB] bg-white text-[#171923] hover:bg-[#F5F5F0]"
              aria-label="Open navigation menu"
            >
              <Menu className="h-4 w-4" />
            </button>
            <div className="min-w-0">
              <div className="hidden sm:flex items-center gap-1.5 text-[11px] font-medium text-[#707582]">
                <span className="truncate max-w-[160px]">{clinicName || tenant}</span>
                <ChevronRight className="h-3 w-3 shrink-0" />
                <span className="text-[#304BFF] font-semibold">{pageTitle}</span>
              </div>
              <h1 className="truncate text-base sm:text-lg font-bold tracking-tight text-[#171923]">
                {pageTitle}
              </h1>
            </div>
          </div>

          {/* Center: Global Search */}
          <div className="hidden md:flex flex-1 max-w-md mx-4">
            <div className="relative w-full">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[#707582]" />
              <input
                type="search"
                value={searchQuery}
                onChange={(e) => onSearchChange?.(e.target.value)}
                placeholder="Search patients, doctors, or bookings..."
                aria-label="Global workspace search"
                className="w-full rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] pl-9 pr-3 py-2 text-xs text-[#171923] placeholder:text-[#707582] focus:border-[#304BFF] focus:bg-white focus:outline-none focus:ring-2 focus:ring-[#304BFF]/15"
              />
            </div>
          </div>

          {/* Right: Clinic badge, Quick CTA, Notifications, Profile */}
          <div className="flex items-center gap-2 sm:gap-3">
            <div className="hidden xl:flex items-center gap-1.5 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-2.5 py-1.5 text-xs font-medium text-[#171923]">
              <Building2 className="h-3.5 w-3.5 text-[#304BFF]" />
              <span className="max-w-[140px] truncate">{clinicName || tenant}</span>
            </div>

            {canCreateAppointment && (
              <button
                type="button"
                onClick={onNewAppointment}
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3.5 py-2 text-xs sm:text-sm font-semibold text-white shadow-sm transition-colors"
              >
                <Plus className="h-4 w-4 shrink-0" />
                <span>+ New Appointment</span>
              </button>
            )}

            {/* Notifications */}
            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setShowNotifications((prev) => !prev)
                  setShowProfileMenu(false)
                }}
                aria-label="Notifications"
                className="relative inline-flex h-9 w-9 items-center justify-center rounded-xl border border-[#E6E7EB] bg-white text-[#171923] hover:bg-[#F5F5F0] transition-colors"
              >
                <Bell className="h-4 w-4" />
                {notifications.length > 0 && (
                  <span className="absolute -right-1 -top-1 flex h-4 min-w-[16px] items-center justify-center rounded-full bg-[#D6FF3D] px-1 text-[10px] font-bold text-[#171923] ring-2 ring-white">
                    {notifications.length}
                  </span>
                )}
              </button>

              {showNotifications && (
                <div className="absolute right-0 mt-2 w-80 rounded-2xl border border-[#E6E7EB] bg-white p-3 shadow-elevated z-50">
                  <div className="flex items-center justify-between border-b border-[#E6E7EB] pb-2 mb-2">
                    <span className="text-xs font-bold text-[#171923]">Live Clinic Alerts</span>
                    <span className="inline-flex items-center gap-1 rounded-full bg-[#D6FF3D] px-2 py-0.5 text-[10px] font-bold text-[#171923]">
                      <Sparkles className="h-2.5 w-2.5" />
                      AI Live
                    </span>
                  </div>
                  {notifications.length === 0 ? (
                    <p className="py-4 text-center text-xs text-[#707582]">All caught up — no pending alerts.</p>
                  ) : (
                    <div className="space-y-1.5 max-h-64 overflow-y-auto">
                      {notifications.map((note) => (
                        <button
                          key={note.id}
                          type="button"
                          onClick={() => {
                            setShowNotifications(false)
                            if (note.targetSection) onSelectSection?.(note.targetSection)
                          }}
                          className="w-full text-left rounded-xl p-2 hover:bg-[#F5F5F0] transition-colors"
                        >
                          <div className="text-xs font-semibold text-[#171923]">{note.title}</div>
                          <div className="text-[11px] text-[#707582]">{note.subtitle}</div>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>

            {/* Profile Dropdown */}
            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setShowProfileMenu((prev) => !prev)
                  setShowNotifications(false)
                }}
                className="inline-flex items-center gap-2 rounded-xl border border-[#E6E7EB] bg-white px-2.5 py-1.5 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0] transition-colors"
              >
                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-[#304BFF] text-[10px] font-bold text-white">
                  {(userFullName || userEmail || 'AD').slice(0, 2).toUpperCase()}
                </span>
                <span className="hidden sm:inline max-w-[120px] truncate">
                  {userFullName || (userEmail ? userEmail.split('@')[0] : 'Profile')}
                </span>
              </button>

              {showProfileMenu && (
                <div className="absolute right-0 mt-2 w-56 rounded-2xl border border-[#E6E7EB] bg-white py-1.5 shadow-elevated z-50">
                  <div className="px-3.5 py-2 border-b border-[#E6E7EB]">
                    <div className="truncate text-xs font-semibold text-[#171923]">
                      {userFullName || userEmail || 'Signed in staff'}
                    </div>
                    <div className="text-[11px] capitalize text-[#707582]">
                      {userJobTitle || (userRole || 'clinic admin').replace(/_/g, ' ')}
                    </div>
                  </div>
                  {onOpenUserOnboarding && (
                    <button
                      type="button"
                      onClick={() => {
                        setShowProfileMenu(false)
                        onOpenUserOnboarding()
                      }}
                      className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs font-medium text-[#171923] hover:bg-[#F5F5F0]"
                    >
                      <UserCheck className="h-3.5 w-3.5 text-[#304BFF]" />
                      My Profile &amp; Onboarding
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => {
                      setShowPasswordModal(true)
                      setShowProfileMenu(false)
                      setModalError('')
                      setModalSuccess('')
                    }}
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs font-medium text-[#171923] hover:bg-[#F5F5F0]"
                  >
                    <KeyRound className="h-3.5 w-3.5 text-[#707582]" />
                    Edit Password
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setShowAddUserModal(true)
                      setShowProfileMenu(false)
                      setModalError('')
                      setModalSuccess('')
                    }}
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs font-medium text-[#171923] hover:bg-[#F5F5F0]"
                  >
                    <UserPlus className="h-3.5 w-3.5 text-[#707582]" />
                    Quick Add Staff User
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setShowProfileMenu(false)
                      onSignOut?.()
                    }}
                    className="flex w-full items-center gap-2 border-t border-[#E6E7EB] px-3.5 py-2 text-left text-xs font-semibold text-rose-600 hover:bg-rose-50"
                  >
                    <LogOut className="h-3.5 w-3.5" />
                    Log Out
                  </button>
                </div>
              )}
            </div>
          </div>
        </div>
      </header>

      {/* Change Password Modal */}
      {showPasswordModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4 backdrop-blur-xs">
          <div className="w-full max-w-md rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4">
            <h2 className="text-lg font-bold text-[#171923]">Change Password</h2>
            {modalError && (
              <div className="rounded-xl bg-rose-50 border border-rose-200 p-3 text-xs text-rose-700">
                {modalError}
              </div>
            )}
            {modalSuccess && (
              <div className="rounded-xl bg-emerald-50 border border-emerald-200 p-3 text-xs text-emerald-700">
                {modalSuccess}
              </div>
            )}
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Current Password</label>
                <input
                  type="password"
                  value={passwordData.currentPassword}
                  onChange={(e) => setPasswordData({ ...passwordData, currentPassword: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">New Password</label>
                <input
                  type="password"
                  value={passwordData.newPassword}
                  onChange={(e) => setPasswordData({ ...passwordData, newPassword: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Confirm Password</label>
                <input
                  type="password"
                  value={passwordData.confirmPassword}
                  onChange={(e) => setPasswordData({ ...passwordData, confirmPassword: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowPasswordModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={saving}
                onClick={handleChangePassword}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0] disabled:opacity-50"
              >
                {saving ? 'Updating...' : 'Save Password'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Quick Add User Modal */}
      {showAddUserModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4 backdrop-blur-xs">
          <div className="w-full max-w-md rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4">
            <h2 className="text-lg font-bold text-[#171923]">Add Clinic Staff Member</h2>
            {modalError && (
              <div className="rounded-xl bg-rose-50 border border-rose-200 p-3 text-xs text-rose-700">
                {modalError}
              </div>
            )}
            {modalSuccess && (
              <div className="rounded-xl bg-emerald-50 border border-emerald-200 p-3 text-xs text-emerald-700">
                {modalSuccess}
              </div>
            )}
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Staff Email</label>
                <input
                  type="email"
                  value={newUserData.email}
                  onChange={(e) => setNewUserData({ ...newUserData, email: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  placeholder="nurse@clinic.com"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Temporary Password</label>
                <input
                  type="password"
                  value={newUserData.password}
                  onChange={(e) => setNewUserData({ ...newUserData, password: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Role</label>
                <select
                  value={newUserData.role}
                  onChange={(e) => setNewUserData({ ...newUserData, role: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                >
                  <option value="user">Reception / Staff</option>
                  <option value="clinic_admin">Clinic Admin</option>
                </select>
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowAddUserModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={saving}
                onClick={handleAddUser}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0] disabled:opacity-50"
              >
                {saving ? 'Adding...' : 'Create User'}
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  )
}
