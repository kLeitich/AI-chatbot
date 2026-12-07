"use client"

import { useState } from 'react'
import { useRouter } from 'next/navigation'
import Sidebar from './Sidebar'
import TopBar from './TopBar'
import { signOutClerkSession } from '../../lib/clerkAuth'

const PAGE_TITLES = {
  dashboard: 'Operational Dashboard',
  table: 'Appointment Management',
  list: 'Appointment Management',
  calendar: 'Appointment Management',
  appointments: 'Appointment Management',
  flow: 'Hospital Patient Flow (Triage → Doctor → Lab / Pharmacy)',
  patients: 'Patient Directory',
  doctors: 'Doctors & Schedules',
  records: 'Visits & Medical Records',
  conversations: 'AI Conversations & WhatsApp',
  setup: 'Clinic Setup',
  share: 'Share & Embed',
  integrations: 'WhatsApp & Integrations',
  onboarding: 'Clinic Onboarding',
  'user-onboarding': 'Personal Onboarding',
  analytics: 'Reports & Analytics',
  billing: 'Billing & Credits',
  team: 'Team & Access',
  audit: 'Audit Logs',
  settings: 'Workspace Settings',
}

export default function AppShell({
  activeSection,
  onSelectSection,
  tenant,
  clinicName,
  clinicLogoUrl = '',
  permissions,
  userEmail,
  userFullName,
  userJobTitle,
  userRole,
  onOpenUserOnboarding,
  isPlatformUser,
  searchQuery,
  onSearchChange,
  onNewAppointment,
  canCreateAppointment,
  notifications,
  unreadAICount = 0,
  children,
}) {
  const router = useRouter()
  const [collapsed, setCollapsed] = useState(false)
  const [mobileOpen, setMobileOpen] = useState(false)

  const handleSignOut = async () => {
    if (typeof window !== 'undefined') {
      localStorage.removeItem('token')
      localStorage.removeItem('tenant_id')
      localStorage.removeItem('tenant')
      localStorage.removeItem('role')
    }
    await signOutClerkSession()
    router.replace('/login')
  }

  return (
    <div className="min-h-screen flex bg-[#F5F5F0] text-[#171923]">
      <Sidebar
        activeSection={activeSection}
        onSelectSection={onSelectSection}
        collapsed={collapsed}
        onToggleCollapse={() => setCollapsed((c) => !c)}
        mobileOpen={mobileOpen}
        onCloseMobile={() => setMobileOpen(false)}
        tenant={tenant}
        clinicName={clinicName}
        clinicLogoUrl={clinicLogoUrl}
        permissions={permissions}
        userEmail={userEmail}
        userRole={userRole}
        isPlatformUser={isPlatformUser}
        unreadAICount={unreadAICount}
        onSignOut={handleSignOut}
      />

      <div className="flex-1 min-w-0 flex flex-col">
        <TopBar
          pageTitle={PAGE_TITLES[activeSection] || 'Clinic Workspace'}
          clinicName={clinicName}
          tenant={tenant}
          searchQuery={searchQuery}
          onSearchChange={onSearchChange}
          onOpenMobileMenu={() => setMobileOpen(true)}
          onNewAppointment={onNewAppointment}
          canCreateAppointment={canCreateAppointment}
          notifications={notifications}
          onSelectSection={onSelectSection}
          userEmail={userEmail}
          userFullName={userFullName}
          userJobTitle={userJobTitle}
          userRole={userRole}
          onOpenUserOnboarding={onOpenUserOnboarding}
          onSignOut={handleSignOut}
        />

        <main className="flex-1 p-4 sm:p-6 lg:p-8 max-w-[1440px] w-full mx-auto space-y-6">
          {children}
        </main>
      </div>
    </div>
  )
}
