"use client"

import Link from 'next/link'
import {
  Activity,
  BarChart3,
  CalendarDays,
  ChevronDown,
  CreditCard,
  FileText,
  History,
  LayoutDashboard,
  Lock,
  LogOut,
  MessageSquareText,
  PanelLeftClose,
  PanelLeftOpen,
  Plug,
  Settings,
  Share2,
  ShieldCheck,
  Sparkles,
  Stethoscope,
  Users,
  Wrench,
  X,
} from 'lucide-react'

export const SIDEBAR_NAV_GROUPS = [
  {
    label: 'Clinical Operations',
    items: [
      { id: 'dashboard', label: 'Dashboard', icon: LayoutDashboard },
      {
        id: 'appointments',
        label: 'Appointments',
        icon: CalendarDays,
        permKey: 'appointments',
        lockedTestId: 'tab-appointments-locked',
        lockedTitle: 'Requires appointments.view permission',
      },
      { id: 'patients', label: 'Patients', icon: Users, permKey: 'appointments' },
      {
        id: 'doctors',
        label: 'Doctors',
        icon: Stethoscope,
        permKey: 'doctors',
        lockedTestId: 'tab-doctors-locked',
        lockedTitle: 'Requires doctors.view permission',
      },
      { id: 'records', label: 'Visits & Medical Records', icon: FileText, permKey: 'appointments' },
      {
        id: 'conversations',
        label: 'AI Conversations',
        icon: MessageSquareText,
        permKey: 'settings',
        aiDot: true,
      },
    ],
  },
  {
    label: 'Clinic Management',
    items: [
      {
        id: 'setup',
        label: 'Clinic Setup',
        icon: Wrench,
        permKey: 'setup',
        lockedTestId: 'tab-setup-locked',
        lockedTitle: 'Requires reasons.manage or settings.manage permission',
      },
      {
        id: 'share',
        label: 'Share & Embed',
        icon: Share2,
        permKey: 'settings',
        lockedTestId: 'tab-share-locked',
        lockedTitle: 'Requires settings.manage permission',
      },
      {
        id: 'integrations',
        label: 'Integrations',
        icon: Plug,
        permKey: 'settings',
        lockedTestId: 'tab-integrations-locked',
        lockedTitle: 'Requires settings.manage permission',
      },
      { id: 'analytics', label: 'Reports & Analytics', icon: BarChart3 },
      {
        id: 'billing',
        label: 'Billing',
        icon: CreditCard,
        permKey: 'billing',
        lockedTestId: 'tab-billing-locked',
        lockedTitle: 'Requires billing.view permission',
      },
      {
        id: 'team',
        label: 'Team & Access',
        icon: ShieldCheck,
        permKey: 'admin',
        lockedTestId: 'tab-team-locked',
        lockedTitle: 'Requires clinic administrator access',
      },
      {
        id: 'audit',
        label: 'Audit',
        icon: History,
        permKey: 'admin',
        lockedTestId: 'tab-audit-locked',
        lockedTitle: 'Requires clinic administrator access',
      },
      { id: 'settings', label: 'Settings', icon: Settings, permKey: 'setup' },
    ],
  },
]

export default function Sidebar({
  activeSection,
  onSelectSection,
  collapsed,
  onToggleCollapse,
  mobileOpen,
  onCloseMobile,
  tenant,
  clinicName,
  permissions = {},
  userEmail = '',
  userRole = '',
  isPlatformUser = false,
  onSignOut,
}) {
  const isItemAllowed = (item) => {
    if (!item.permKey) return true
    if (item.permKey === 'appointments') return !!permissions.canViewAppointments
    if (item.permKey === 'doctors') return !!permissions.canViewDoctors
    if (item.permKey === 'setup') return !!permissions.canManageSetup || !!permissions.isAdmin
    if (item.permKey === 'settings') return !!permissions.canManageSettings || !!permissions.isAdmin
    if (item.permKey === 'billing') return !!permissions.canViewBilling
    if (item.permKey === 'admin') return !!permissions.isAdmin
    return true
  }

  const isSectionActive = (id) => {
    if (id === 'appointments') {
      return activeSection === 'table' || activeSection === 'list' || activeSection === 'calendar' || activeSection === 'appointments'
    }
    return activeSection === id
  }

  const navContent = (
    <div className="flex h-full flex-col bg-white border-r border-[#E6E7EB]">
      {/* Brand header */}
      <div className="flex h-16 items-center justify-between px-4 border-b border-[#E6E7EB]">
        <button
          type="button"
          onClick={() => onSelectSection('dashboard')}
          className="flex items-center gap-2.5 text-left focus:outline-none"
        >
          <div className="relative flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-[#304BFF] text-white shadow-sm">
            <Activity className="h-5 w-5" />
            <span
              className="absolute -right-1 -top-1 flex h-3.5 w-3.5 items-center justify-center rounded-full bg-[#D6FF3D] text-[#171923] ring-2 ring-white"
              title="AI Receptionist Active"
            >
              <Sparkles className="h-2 w-2" />
            </span>
          </div>
          {!collapsed && (
            <div className="min-w-0">
              <div className="flex items-center gap-1.5">
                <span className="text-base font-bold tracking-tight text-[#171923]">Booka</span>
                <span className="rounded bg-[#D6FF3D] px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-[#171923]">
                  AI
                </span>
              </div>
              <p className="truncate text-[11px] font-medium text-[#707582]">Clinic Platform</p>
            </div>
          )}
        </button>

        <button
          type="button"
          onClick={onToggleCollapse}
          className="hidden lg:inline-flex h-8 w-8 items-center justify-center rounded-lg text-[#707582] hover:bg-[#F5F5F0] hover:text-[#171923] transition-colors"
          aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          title={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        >
          {collapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
        </button>

        <button
          type="button"
          onClick={onCloseMobile}
          className="inline-flex lg:hidden h-8 w-8 items-center justify-center rounded-lg text-[#707582] hover:bg-[#F5F5F0]"
          aria-label="Close navigation menu"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* Clinic Workspace Switcher */}
      {!collapsed && (
        <div className="px-3 pt-3 pb-2">
          <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] p-2.5">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">
                  Active Clinic
                </div>
                <div className="truncate text-xs font-bold text-[#171923]">
                  {clinicName || tenant || 'Default Clinic'}
                </div>
              </div>
              {isPlatformUser ? (
                <Link
                  href="/platform"
                  className="inline-flex items-center gap-1 rounded-lg bg-white px-2 py-1 text-[11px] font-semibold text-[#304BFF] border border-[#E6E7EB] hover:bg-[#EEF1FF] transition-colors"
                >
                  Switch
                  <ChevronDown className="h-3 w-3" />
                </Link>
              ) : (
                <span className="rounded-full bg-white px-2 py-0.5 text-[10px] font-semibold text-[#304BFF] border border-[#E6E7EB]">
                  /{tenant}
                </span>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Navigation Groups */}
      <nav className="flex-1 overflow-y-auto px-3 py-2 space-y-5" aria-label="Main Navigation">
        {SIDEBAR_NAV_GROUPS.map((group) => (
          <div key={group.label}>
            {!collapsed && (
              <div className="px-2.5 pb-1.5 text-[10px] font-semibold uppercase tracking-wider text-[#707582]">
                {group.label}
              </div>
            )}
            <div className="space-y-1">
              {group.items.map((item) => {
                const Icon = item.icon
                const active = isSectionActive(item.id)
                const allowed = isItemAllowed(item)
                return (
                  <button
                    key={item.id}
                    type="button"
                    disabled={!allowed}
                    onClick={() => {
                      if (!allowed) return
                      onSelectSection(item.id)
                      onCloseMobile?.()
                    }}
                    title={
                      !allowed
                        ? item.lockedTitle || `${item.label} (permission required)`
                        : collapsed
                          ? item.label
                          : item.label
                    }
                    data-testid={!allowed ? item.lockedTestId || `sidebar-${item.id}-locked` : `sidebar-${item.id}`}
                    className={`w-full flex items-center gap-3 rounded-xl px-3 py-2 text-xs font-semibold transition-all ${
                      active
                        ? 'bg-[#304BFF] text-white shadow-sm'
                        : allowed
                          ? 'text-[#171923] hover:bg-[#F5F5F0]'
                          : 'text-[#707582]/60 cursor-not-allowed opacity-60'
                    } ${collapsed ? 'justify-center px-2' : ''}`}
                  >
                    <Icon
                      className={`h-4 w-4 shrink-0 ${
                        active ? 'text-white' : allowed ? 'text-[#707582]' : 'text-[#707582]/60'
                      }`}
                    />
                    {!collapsed && (
                      <>
                        <span className="flex-1 truncate text-left">
                          {item.id === 'team' && allowed ? (
                            <>
                              <span>Team</span> &amp; Access
                            </>
                          ) : !allowed && ['setup', 'share', 'integrations', 'team', 'audit', 'billing', 'doctors', 'appointments'].includes(item.id) ? (
                            `${item.label} 🔒`
                          ) : (
                            item.label
                          )}
                        </span>
                        {!allowed && <Lock className="h-3.5 w-3.5 shrink-0 opacity-70" />}
                        {allowed && item.aiDot && (
                          <span
                            aria-hidden="true"
                            className="h-2.5 w-2.5 rounded-full bg-[#D6FF3D] ring-1 ring-[#171923]/20"
                          />
                        )}
                      </>
                    )}
                  </button>
                )
              })}
            </div>
          </div>
        ))}
      </nav>

      {/* Bottom User Section */}
      <div className="border-t border-[#E6E7EB] p-3">
        <div
          className={`flex items-center gap-2.5 rounded-xl bg-[#F5F5F0] p-2.5 ${
            collapsed ? 'justify-center' : ''
          }`}
        >
          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#304BFF] text-xs font-bold text-white">
            {(userEmail || 'AD').slice(0, 2).toUpperCase()}
          </div>
          {!collapsed && (
            <>
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-[#171923]">
                  {userEmail || 'Clinic Administrator'}
                </div>
                <div className="truncate text-[11px] font-medium capitalize text-[#707582]">
                  {(userRole || 'admin').replace(/_/g, ' ')}
                </div>
              </div>
              <button
                type="button"
                onClick={onSignOut}
                className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-[#707582] hover:bg-white hover:text-rose-600 transition-colors"
                title="Sign out"
                aria-label="Sign out"
              >
                <LogOut className="h-4 w-4" />
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  )

  return (
    <>
      <aside
        className={`hidden lg:block shrink-0 transition-all duration-200 ${
          collapsed ? 'w-[76px]' : 'w-64'
        }`}
      >
        <div className="sticky top-0 h-screen">{navContent}</div>
      </aside>

      {mobileOpen && (
        <div className="fixed inset-0 z-50 flex lg:hidden" role="dialog" aria-modal="true">
          <div className="fixed inset-0 bg-[#171923]/40 backdrop-blur-xs" onClick={onCloseMobile} />
          <div className="relative z-10 h-full w-72 max-w-[85vw]">{navContent}</div>
        </div>
      )}
    </>
  )
}
