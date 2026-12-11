"use client"

import { useEffect, useState } from 'react'
import {
  Bell,
  CalendarClock,
  CheckCircle2,
  ClipboardCheck,
  Edit3,
  Mail,
  MapPin,
  Phone,
  Stethoscope,
  Trash2,
  X,
  XCircle,
} from 'lucide-react'
import AppointmentStatusBadge from './AppointmentStatusBadge'
import { APPOINTMENT_STATUSES } from '../../mock-data/clinicalData'
import { clinicApi } from '../../services/clinicApi'

function computeCountdownLabel(dateStr) {
  if (!dateStr) return 'Scheduled Visit'
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  const target = new Date(`${dateStr}T00:00:00`)
  if (Number.isNaN(target.getTime())) return dateStr
  const diffDays = Math.round((target.getTime() - today.getTime()) / (1000 * 60 * 60 * 24))
  if (diffDays === 0) return 'Today'
  if (diffDays === 1) return 'Tomorrow'
  if (diffDays > 1) return `In ${diffDays} days`
  return `${Math.abs(diffDays)} days ago`
}

export default function AppointmentDetailDrawer({
  tenant = 'default',
  appointment,
  onClose,
  onEdit,
  onUpdateStatus,
  onConfirm,
  onDecline,
  onDelete,
  canEdit = false,
  canConfirm = false,
  canCancel = false,
  canDelete = false,
}) {
  const [notifTimeline, setNotifTimeline] = useState([])
  const [optedOut, setOptedOut] = useState(false)
  const [declineReason, setDeclineReason] = useState('clinic')

  const apptId = appointment?.id
  useEffect(() => {
    if (!apptId) return
    let active = true
    clinicApi
      .listAppointmentNotifications(tenant, apptId)
      .then((data) => {
        if (!active) return
        setNotifTimeline(Array.isArray(data?.notifications) ? data.notifications : [])
        setOptedOut(Boolean(data?.opted_out))
      })
      .catch(() => {
        if (!active) return
        setNotifTimeline([])
        setOptedOut(false)
      })
    return () => {
      active = false
    }
  }, [tenant, apptId])

  if (!appointment) return null

  const countdown = computeCountdownLabel(appointment.date)

  return (
    <div className="fixed inset-0 z-50 flex justify-end" role="dialog" aria-modal="true" aria-label="Appointment details">
      <div className="fixed inset-0 bg-[#171923]/35 backdrop-blur-xs" onClick={onClose} />

      <div className="relative z-10 flex h-full w-full max-w-lg flex-col bg-white border-l border-[#E6E7EB] shadow-elevated">
        {/* Header */}
        <div className="flex items-start justify-between border-b border-[#E6E7EB] p-5 sm:p-6">
          <div>
            <div className="flex items-center gap-2 mb-1.5">
              <span className="rounded-full bg-[#EEF1FF] px-2.5 py-0.5 text-[11px] font-bold text-[#304BFF]">
                {countdown}
              </span>
              <AppointmentStatusBadge status={appointment.status} size="xs" />
            </div>
            <h2 className="text-lg font-bold text-[#171923]">
              {appointment.patient_name || 'Patient Appointment'}
            </h2>
            <p className="text-xs text-[#707582]">Appointment #{appointment.id}</p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-[#707582] hover:bg-[#F5F5F0]"
            aria-label="Close appointment drawer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-5 sm:p-6 space-y-5">
          {/* Core Slot Card */}
          <div className="rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0] p-4 space-y-3">
            <div className="flex items-center gap-3">
              <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#304BFF] text-white">
                <CalendarClock className="h-5 w-5" />
              </div>
              <div>
                <div className="text-sm font-bold text-[#171923]">
                  {appointment.date} at {appointment.time}
                </div>
                <div className="text-xs text-[#707582]">
                  {appointment.reason || 'General Consultation'}
                </div>
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-2 border-t border-[#E6E7EB] text-xs">
              <div className="flex items-center gap-1.5 text-[#171923]">
                <Stethoscope className="h-3.5 w-3.5 text-[#304BFF]" />
                <span className="font-medium">{appointment.doctor || 'Unassigned'}</span>
              </div>
              {appointment.branch_name && (
                <div className="flex items-center gap-1.5 text-[#707582]">
                  <MapPin className="h-3.5 w-3.5 text-[#304BFF]" />
                  <span>{appointment.branch_name}</span>
                </div>
              )}
              {(appointment.patient_phone || appointment.phone) && (
                <div className="flex items-center gap-1.5 text-[#707582]">
                  <Phone className="h-3.5 w-3.5" />
                  <span>{appointment.patient_phone || appointment.phone}</span>
                </div>
              )}
              {(appointment.patient_email || appointment.email) && (
                <div className="flex items-center gap-1.5 text-[#707582]">
                  <Mail className="h-3.5 w-3.5" />
                  <span className="truncate">{appointment.patient_email || appointment.email}</span>
                </div>
              )}
              {appointment.confirmed_at && (
                <div className="sm:col-span-2 pt-1.5 border-t border-[#E6E7EB] text-[11px] text-[#707582]">
                  Confirmed {new Date(appointment.confirmed_at).toLocaleString()} (
                  {appointment.confirmation_method === 'staff' && appointment.confirmed_by_user_id
                    ? `by staff #${appointment.confirmed_by_user_id}`
                    : appointment.confirmation_method || 'auto'}
                  )
                </div>
              )}
            </div>
          </div>

          {canConfirm && appointment.status === 'pending' && (
            <div className="rounded-2xl border border-[#BECBFF] bg-[#EEF1FF] p-4 space-y-2.5">
              <div className="text-xs font-bold text-[#171923]">Pending Staff Confirmation</div>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => onConfirm?.(appointment)}
                  className="rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3.5 py-2 text-xs font-semibold text-white"
                >
                  Confirm Booking
                </button>
                <select
                  aria-label="Decline reason"
                  value={declineReason}
                  onChange={(e) => setDeclineReason(e.target.value)}
                  className="rounded-xl border border-[#E6E7EB] bg-white px-2.5 py-1.5 text-xs"
                >
                  <option value="clinic">Clinic unavailable</option>
                  <option value="doctor_unavailable">Doctor unavailable</option>
                  <option value="patient">Patient requested</option>
                  <option value="other">Other</option>
                </select>
                <button
                  type="button"
                  onClick={() => onDecline?.(appointment, declineReason)}
                  className="rounded-xl border border-rose-200 bg-rose-50 hover:bg-rose-100 px-3 py-2 text-xs font-semibold text-rose-700"
                >
                  Decline Request
                </button>
              </div>
            </div>
          )}

          {/* Workflow Status Switcher */}
          <div>
            <h3 className="text-xs font-bold uppercase tracking-wider text-[#707582] mb-2.5">
              Update Visit Status
            </h3>
            <div className="grid grid-cols-2 gap-2">
              {APPOINTMENT_STATUSES.map((st) => {
                const isCurrent = (appointment.status || 'pending') === st.key
                const isCancelAction = st.key === 'cancelled'
                const allowed = isCancelAction ? canCancel || canEdit : canEdit
                return (
                  <button
                    key={st.key}
                    type="button"
                    disabled={!allowed || isCurrent}
                    onClick={() => onUpdateStatus?.(appointment, st.key)}
                    className={`flex items-center gap-2 rounded-xl border px-3 py-2 text-xs font-semibold transition-all ${
                      isCurrent
                        ? 'border-[#304BFF] bg-[#EEF1FF] text-[#304BFF]'
                        : allowed
                          ? 'border-[#E6E7EB] bg-white text-[#171923] hover:bg-[#F5F5F0]'
                          : 'border-[#E6E7EB] bg-slate-50 text-[#707582] opacity-50 cursor-not-allowed'
                    }`}
                  >
                    <span className={`h-2 w-2 rounded-full ${st.dotClass}`} />
                    <span>{st.label}</span>
                    {isCurrent && <CheckCircle2 className="ml-auto h-3.5 w-3.5" />}
                  </button>
                )
              })}
            </div>
          </div>

          {/* KURATO-style Before Visit Prep Checklist */}
          <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 space-y-2.5">
            <div className="flex items-center gap-2 text-xs font-bold text-[#171923]">
              <ClipboardCheck className="h-4 w-4 text-[#304BFF]" />
              Before the Visit Checklist
            </div>
            <ul className="space-y-2 text-xs text-[#707582]">
              <li className="flex items-center gap-2">
                <span className="h-1.5 w-1.5 rounded-full bg-[#304BFF]" />
                Verify patient contact number & insurance coverage on arrival
              </li>
              <li className="flex items-center gap-2">
                <span className="h-1.5 w-1.5 rounded-full bg-[#304BFF]" />
                Confirm active allergies & current medication reconciliation
              </li>
              <li className="flex items-center gap-2">
                <span className="h-1.5 w-1.5 rounded-full bg-[#304BFF]" />
                Record pre-consultation vitals (BP, HR, Temp, SpO₂)
              </li>
            </ul>
          </div>

          {/* Notification Delivery Timeline */}
          <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 space-y-2.5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-xs font-bold text-[#171923]">
                <Bell className="h-4 w-4 text-[#304BFF]" />
                Notifications
              </div>
              {optedOut && (
                <span className="rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-bold text-amber-900">
                  Opted Out
                </span>
              )}
            </div>
            {notifTimeline.length === 0 ? (
              <p className="text-xs text-[#707582]">No notifications queued or sent yet.</p>
            ) : (
              <ul className="space-y-2">
                {notifTimeline.map((item) => (
                  <li key={item.id} className="flex items-center justify-between gap-2 text-xs border-b border-[#E6E7EB] last:border-b-0 pb-1.5">
                    <div>
                      <span className="font-semibold text-[#171923]">{item.event_type}</span>
                      <span className="ml-1.5 font-mono text-[10px] text-[#707582]">({item.channel})</span>
                    </div>
                    <div className="text-right">
                      <span className="rounded bg-[#F5F5F0] px-1.5 py-0.5 text-[10px] font-bold text-[#171923]">
                        {item.status}
                      </span>
                      <div className="text-[10px] text-[#707582]">
                        {item.sent_at
                          ? new Date(item.sent_at).toLocaleString()
                          : item.created_at
                            ? new Date(item.created_at).toLocaleString()
                            : ''}
                      </div>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>

        {/* Footer Actions */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[#E6E7EB] bg-[#F5F5F0] px-5 py-4">
          <div className="flex items-center gap-2">
            {canCancel && appointment.status !== 'cancelled' && (
              <button
                type="button"
                onClick={() => onUpdateStatus?.(appointment, 'cancelled')}
                className="inline-flex items-center gap-1.5 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-xs font-semibold text-amber-800 hover:bg-amber-100"
              >
                <XCircle className="h-3.5 w-3.5" />
                Cancel Visit
              </button>
            )}
            {canDelete && (
              <button
                type="button"
                onClick={() => onDelete?.(appointment.id)}
                className="inline-flex items-center gap-1.5 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs font-semibold text-rose-700 hover:bg-rose-100"
              >
                <Trash2 className="h-3.5 w-3.5" />
                Delete
              </button>
            )}
          </div>
          {canEdit && (
            <button
              type="button"
              onClick={() => onEdit?.(appointment)}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm"
            >
              <Edit3 className="h-3.5 w-3.5" />
              Reschedule / Edit
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
