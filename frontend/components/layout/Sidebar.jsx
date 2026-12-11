"use client"

import Link from 'next/link'
import ClinicLogo from '../common/ClinicLogo'
import {
  ArrowRightLeft,
  BarChart3,
  Bell,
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
      {
        id: 'schedule',
        label: 'Doctor schedule',
        ownLabel: 'My calendar',
        icon: CalendarDays,
        permKey: 'appointments',
        hideWhenUnauthorized: true,
      },
      { id: 'flow', label: 'Patient Flow', icon: ArrowRightLeft, permKey: 'flow', hideWhenUnauthorized: true },
      { id: 'patients', label: 'Patients', icon: Users, permKey: 'patients', hideWhenUnauthorized: true },
      {
        id: 'doctors',
        label: 'Doctors',
        icon: Stethoscope,
        permKey: 'doctors',
        lockedTestId: 'tab-doctors-locked',
        lockedTitle: 'Requires doctors.view permission',
      },
      { id: 'records', label: 'Visits & Medical Records', icon: FileText, permKey: 'records', hideWhenUnauthorized: true },
      {
        id: 'conversations',
        label: 'AI Conversations',
        icon: MessageSquareText,
        permKey: 'settings',
        aiDot: true,
      },
      {
        id: 'notifications',
        label: 'Notifications',
        icon: Bell,
        permKey: 'notifications',
        hideWhenUnauthorized: true,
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
  clinicLogoUrl = '',
  permissions = {},
  userEmail = '',
  userRole = '',
  isPlatformUser = false,
  onSignOut,
}) {
  const isItemAllowed = (item) => {
    if (!item.permKey) return true
    if (item.permKey === 'appointments') return !!permissions.canViewAppointments
    if (item.permKey === 'patients') return !!permissions.canViewPatients || !!permissions.isAdmin
    if (item.permKey === 'records') return !!permissions.canViewRecords || !!permissions.isAdmin
    if (item.permKey === 'flow') return !!permissions.canViewFlow || !!permissions.isAdmin
    if (item.permKey === 'doctors') return !!permissions.canViewDoctors
    if (item.permKey === 'setup') return !!permissions.canManageSetup || !!permissions.isAdmin
    if (item.permKey === 'settings') return !!permissions.canManageSettings || !!permissions.isAdmin
    if (item.permKey === 'billing') return !!permissions.canViewBilling
    if (item.permKey === 'notifications')
      return !!permissions.canSendNotifications || !!permissions.canManageSettings || !!permissions.isAdmin
    if (item.permKey === 'admin') return !!permissions.isAdmin
    return true
  }

  const isSectionActive = (id) => {
    if (id === 'appointments') {
      return (
        activeSection === 'table' ||
        activeSection === 'list' ||
        activeSection === 'calendar' ||
        activeSection === 'appointments'
      )
    }
    return activeSection === id
  }

  const navContent = (
    <div className="flex h-full flex-col bg-[#142157] text-white border-r border-[#1F3073]">
      {/* Brand header */}
      <div className="flex h-16 items-center justify-between px-4 border-b border-white/10">
        <button
          type="button"
          onClick={() => onSelectSection('dashboard')}
          className="flex items-center gap-2.5 text-left focus:outline-none"
        >
          <div className="relative flex shrink-0 items-center justify-center">
            <ClinicLogo
              logoUrl={clinicLogoUrl}
              clinicName={clinicName || tenant || 'Booka'}
              className="h-9 w-9 rounded-xl ring-1 ring-white/20"
              iconClassName="h-5 w-5"
            />
          </div>
          {!collapsed && (
            <div className="min-w-0">
              <div className="flex items-center gap-1.5">
                <span className="text-base font-bold tracking-tight text-white">Booka</span>
                <span className="rounded bg-[#D6FF3D] px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-[#171923]">
                  AI
                </span>
              </div>
              <p className="truncate text-[11px] font-medium text-blue-200/80">AI Clinic Platform</p>
            </div>
          )}
        </button>

        <button
          type="button"
          onClick={onToggleCollapse}
          className="hidden lg:inline-flex h-8 w-8 items-center justify-center rounded-lg text-blue-200 hover:bg-white/10 hover:text-white transition-colors"
          aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          title={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        >
          {collapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
        </button>

        <button
          type="button"
          onClick={onCloseMobile}
          className="inline-flex lg:hidden h-8 w-8 items-center justify-center rounded-lg text-blue-200 hover:bg-white/10"
          aria-label="Close navigation menu"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* Clinic Workspace Switcher */}
      {!collapsed && (
        <div className="px-3 pt-3.5 pb-2">
          <div className="rounded-xl border border-white/15 bg-white/10 p-2.5 backdrop-blur-xs">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="text-[10px] font-semibold uppercase tracking-wider text-blue-200/80">
                  Workspace Clinic
                </div>
                <div className="truncate text-xs font-bold text-white">
                  {clinicName || tenant || 'Default Clinic'}
                </div>
              </div>
              {isPlatformUser ? (
                <Link
                  href="/platform"
                  className="inline-flex items-center gap-1 rounded-lg bg-[#304BFF] px-2 py-1 text-[11px] font-semibold text-white hover:bg-[#243CE0] transition-colors"
                >
                  Switch
                  <ChevronDown className="h-3 w-3" />
                </Link>
              ) : (
                <span className="rounded-full bg-[#D6FF3D] px-2 py-0.5 text-[10px] font-bold text-[#171923]">
                  /{tenant}
                </span>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Navigation Groups */}
      <nav className="flex-1 overflow-y-auto px-3 py-2 space-y-5" aria-label="Main Navigation">
        {SIDEBAR_NAV_GROUPS.map((group) => {
          const visibleItems = group.items.filter(
            (item) => !(item.hideWhenUnauthorized && !isItemAllowed(item))
          )
          if (visibleItems.length === 0) return null
          return (
            <div key={group.label}>
              {!collapsed && (
                <div className="px-2.5 pb-1.5 text-[10px] font-semibold uppercase tracking-wider text-blue-200/70">
                  {group.label}
                </div>
              )}
              <div className="space-y-1">
                {visibleItems.map((item) => {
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
                        : item.label
                    }
                    data-testid={!allowed ? item.lockedTestId || `sidebar-${item.id}-locked` : `sidebar-${item.id}`}
                    className={`w-full flex items-center gap-3 rounded-xl px-3 py-2 text-xs font-semibold transition-all ${
                      active
                        ? 'bg-[#304BFF] text-white shadow-sm ring-1 ring-white/20'
                        : allowed
                          ? 'text-blue-100 hover:bg-white/10 hover:text-white'
                          : 'text-blue-200/40 cursor-not-allowed'
                    } ${collapsed ? 'justify-center px-2' : ''}`}
                  >
                    <Icon
                      className={`h-4 w-4 shrink-0 ${
                        active ? 'text-[#D6FF3D]' : allowed ? 'text-blue-200' : 'text-blue-200/40'
                      }`}
                    />
                    {!collapsed && (
                      <>
                        <span className="flex-1 truncate text-left">
                          {item.id === 'team' && allowed ? (
                            <>
                              <span>Team</span> &amp; Access
                            </>
                          ) : !allowed &&
                            [
                              'setup',
                              'share',
                              'integrations',
                              'team',
                              'audit',
                              'billing',
                              'doctors',
                              'appointments',
                            ].includes(item.id) ? (
                            `${item.label} 🔒`
                          ) : item.id === 'schedule' && permissions.isOwnCalendarScope && item.ownLabel ? (
                            item.ownLabel
                          ) : (
                            item.label
                          )}
                        </span>
                        {!allowed && <Lock className="h-3.5 w-3.5 shrink-0 opacity-60" />}
                        {allowed && item.aiDot && (
                          <span
                            aria-hidden="true"
                            className="h-2.5 w-2.5 rounded-full bg-[#D6FF3D] ring-2 ring-[#142157]"
                          />
                        )}
                      </>
                    )}
                  </button>
                )
              })}
            </div>
          </div>
          )
        })}
      </nav>

      {/* Bottom User Section */}
      <div className="border-t border-white/10 p-3">
        <div
          className={`flex items-center gap-2.5 rounded-xl bg-white/10 p-2.5 ${
            collapsed ? 'justify-center' : ''
          }`}
        >
          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#D6FF3D] text-xs font-bold text-[#171923]">
            {(userEmail || 'AD').slice(0, 2).toUpperCase()}
          </div>
          {!collapsed && (
            <>
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-white">
                  {userEmail || 'Clinic Administrator'}
                </div>
                <div className="truncate text-[11px] font-medium capitalize text-blue-200/80">
                  {(userRole || 'admin').replace(/_/g, ' ')}
                </div>
              </div>
              <button
                type="button"
                onClick={onSignOut}
                className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-blue-200 hover:bg-white/15 hover:text-white transition-colors"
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
          <div className="fixed inset-0 bg-[#171923]/55 backdrop-blur-xs" onClick={onCloseMobile} />
          <div className="relative z-10 h-full w-72 max-w-[85vw]">{navContent}</div>
        </div>
      )}
    </>
  )
}
