"use client"

import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  ArrowRight,
  ArrowRightLeft,
  CheckCircle2,
  ClipboardPlus,
  Clock,
  FlaskConical,
  History,
  Pill,
  Plus,
  RefreshCw,
  Stethoscope,
  X,
} from 'lucide-react'
import { clinicApi } from '../../services/clinicApi'

export const FLOW_STAGES = [
  {
    id: 'triage',
    label: 'Triage',
    subtitle: 'Vitals & Nurse Assessment',
    icon: Activity,
    badgeClass: 'bg-cyan-50 text-cyan-800 border-cyan-200',
    dotClass: 'bg-cyan-500',
    actions: [
      { to: 'doctor', label: '→ Doctor', style: 'bg-[#304BFF] text-white hover:bg-[#243CE0]' },
      { to: 'lab', label: '→ Lab', style: 'bg-amber-50 text-amber-800 border border-amber-200 hover:bg-amber-100' },
    ],
  },
  {
    id: 'doctor',
    label: 'With Doctor',
    subtitle: 'Consultation & Diagnosis',
    icon: Stethoscope,
    badgeClass: 'bg-[#EEF1FF] text-[#304BFF] border-[#BECBFF]',
    dotClass: 'bg-[#304BFF]',
    actions: [
      { to: 'lab', label: '→ Lab', style: 'bg-amber-50 text-amber-800 border border-amber-200 hover:bg-amber-100' },
      { to: 'pharmacy', label: '→ Pharmacy', style: 'bg-indigo-50 text-indigo-800 border border-indigo-200 hover:bg-indigo-100' },
      { to: 'discharged', label: 'Discharge', style: 'bg-emerald-50 text-emerald-800 border border-emerald-200 hover:bg-emerald-100' },
    ],
  },
  {
    id: 'lab',
    label: 'Laboratory',
    subtitle: 'Diagnostics & Results',
    icon: FlaskConical,
    badgeClass: 'bg-amber-50 text-amber-800 border-amber-200',
    dotClass: 'bg-amber-500',
    actions: [
      { to: 'doctor', label: '→ Doctor', style: 'bg-[#304BFF] text-white hover:bg-[#243CE0]' },
      { to: 'pharmacy', label: '→ Pharmacy', style: 'bg-indigo-50 text-indigo-800 border border-indigo-200 hover:bg-indigo-100' },
    ],
  },
  {
    id: 'pharmacy',
    label: 'Pharmacy',
    subtitle: 'Dispensing & Counseling',
    icon: Pill,
    badgeClass: 'bg-indigo-50 text-indigo-800 border-indigo-200',
    dotClass: 'bg-indigo-600',
    actions: [
      { to: 'discharged', label: '→ Discharge', style: 'bg-emerald-600 text-white hover:bg-emerald-700' },
      { to: 'doctor', label: '← Doctor', style: 'bg-[#F5F5F0] text-[#171923] border border-[#E6E7EB] hover:bg-[#E6E7EB]' },
    ],
  },
  {
    id: 'discharged',
    label: 'Discharged',
    subtitle: 'Visit Completed',
    icon: CheckCircle2,
    badgeClass: 'bg-emerald-50 text-emerald-800 border-emerald-200',
    dotClass: 'bg-emerald-500',
    actions: [
      { to: 'triage', label: 'Re-admit Triage', style: 'bg-[#F5F5F0] text-[#171923] border border-[#E6E7EB] hover:bg-[#E6E7EB]' },
    ],
  },
]

const PRIORITY_BADGE = {
  emergency: 'bg-rose-100 text-rose-800 border-rose-200',
  urgent: 'bg-[#D6FF3D] text-[#171923] border-[#171923]/20',
  routine: 'bg-[#F5F5F0] text-[#707582] border-[#E6E7EB]',
}

function formatWaitDuration(enteredAt) {
  if (!enteredAt) return 'Just now'
  const diffMin = Math.max(0, Math.round((Date.now() - new Date(enteredAt).getTime()) / 60000))
  if (diffMin < 1) return 'Just now'
  if (diffMin < 60) return `${diffMin}m`
  const hrs = Math.floor(diffMin / 60)
  return `${hrs}h ${diffMin % 60}m`
}

export default function PatientFlowBoard({
  tenant,
  appointments = [],
  doctors = [],
  canCreate = false,
  canEdit = false,
  onAppointmentsChanged,
}) {
  const [items, setItems] = useState([])
  const [loading, setLoading] = useState(true)
  const [movingId, setMovingId] = useState(null)
  const [showCheckInModal, setShowCheckInModal] = useState(false)
  const [selectedCard, setSelectedCard] = useState(null)
  const [cardEvents, setCardEvents] = useState([])
  const [handoffDraft, setHandoffDraft] = useState({
    to_stage: 'doctor',
    doctor: '',
    triage_vitals: '',
    lab_orders: '',
    pharmacy_notes: '',
    handoff_note: '',
  })

  const [checkInForm, setCheckInForm] = useState({
    appointment_id: '',
    patient_name: '',
    patient_phone: '',
    doctor: doctors[0]?.name || '',
    priority: 'routine',
    triage_vitals: 'BP 120/78 • 36.7°C • SpO2 99%',
    chief_complaint: '',
  })
  const [savingCheckIn, setSavingCheckIn] = useState(false)
  const [error, setError] = useState('')

  const loadFlow = useCallback(async () => {
    if (!tenant) return
    try {
      const data = await clinicApi.listPatientFlow(tenant)
      setItems(Array.isArray(data?.items) ? data.items : [])
    } catch {
      // keep existing items cleanly on transient network error
    } finally {
      setLoading(false)
    }
  }, [tenant])

  useEffect(() => {
    loadFlow()
  }, [loadFlow])

  const openCheckInModal = (prefillAppt = null) => {
    setError('')
    setCheckInForm({
      appointment_id: prefillAppt?.id ? String(prefillAppt.id) : '',
      patient_name: prefillAppt?.patient_name || '',
      patient_phone: prefillAppt?.patient_phone || prefillAppt?.phone || '',
      doctor: prefillAppt?.doctor || doctors[0]?.name || '',
      priority: 'routine',
      triage_vitals: 'BP 120/78 • 36.7°C • SpO2 99%',
      chief_complaint: prefillAppt?.reason || '',
    })
    setShowCheckInModal(true)
  }

  const handleSelectAppointmentToPreFill = (apptId) => {
    if (!apptId) {
      setCheckInForm((prev) => ({ ...prev, appointment_id: '' }))
      return
    }
    const found = appointments.find((a) => String(a.id) === String(apptId))
    if (found) {
      setCheckInForm((prev) => ({
        ...prev,
        appointment_id: String(found.id),
        patient_name: found.patient_name || prev.patient_name,
        patient_phone: found.patient_phone || found.phone || prev.patient_phone,
        doctor: found.doctor || prev.doctor,
        chief_complaint: found.reason || prev.chief_complaint,
      }))
    }
  }

  const handleCheckInSubmit = async (e) => {
    e.preventDefault()
    if (!checkInForm.patient_name.trim()) {
      setError('Patient name is required.')
      return
    }
    setSavingCheckIn(true)
    setError('')
    try {
      const payload = {
        appointment_id: checkInForm.appointment_id ? Number(checkInForm.appointment_id) : null,
        patient_name: checkInForm.patient_name.trim(),
        patient_phone: checkInForm.patient_phone.trim(),
        doctor: checkInForm.doctor,
        stage: 'triage',
        priority: checkInForm.priority,
        triage_vitals: checkInForm.triage_vitals.trim(),
        chief_complaint: checkInForm.chief_complaint.trim(),
      }
      const created = await clinicApi.createPatientFlow(tenant, payload)
      setItems((prev) => [created, ...prev])
      setShowCheckInModal(false)
      if (payload.appointment_id) onAppointmentsChanged?.()
    } catch (err) {
      setError(err?.response?.data?.message || 'Failed to check patient into triage')
    } finally {
      setSavingCheckIn(false)
    }
  }

  const handleQuickMove = async (card, targetStage) => {
    setMovingId(card.id)
    try {
      const updated = await clinicApi.movePatientFlow(tenant, card.id, {
        to_stage: targetStage,
        handoff_note: `Moved from ${card.stage} to ${targetStage}`,
      })
      setItems((prev) => prev.map((it) => (it.id === card.id ? updated : it)))
      if (card.appointment_id) onAppointmentsChanged?.()
    } catch {
      // keep state clean
    } finally {
      setMovingId(null)
    }
  }

  const openCardInspector = async (card) => {
    setSelectedCard(card)
    setHandoffDraft({
      to_stage: card.stage,
      doctor: card.doctor || '',
      triage_vitals: card.triage_vitals || '',
      lab_orders: card.lab_orders || '',
      pharmacy_notes: card.pharmacy_notes || '',
      handoff_note: '',
    })
    setCardEvents([])
    try {
      const evts = await clinicApi.getPatientFlowEvents(tenant, card.id)
      setCardEvents(evts)
    } catch {
      setCardEvents([])
    }
  }

  const handleSaveHandoff = async (e) => {
    e.preventDefault()
    if (!selectedCard) return
    setMovingId(selectedCard.id)
    try {
      const updated = await clinicApi.movePatientFlow(tenant, selectedCard.id, handoffDraft)
      setItems((prev) => prev.map((it) => (it.id === selectedCard.id ? updated : it)))
      setSelectedCard(null)
      if (selectedCard.appointment_id) onAppointmentsChanged?.()
    } catch {
      setSelectedCard(null)
    } finally {
      setMovingId(null)
    }
  }

  const checkInEligibleAppts = useMemo(() => {
    const activeFlowApptIds = new Set(items.filter((i) => i.appointment_id).map((i) => i.appointment_id))
    return appointments.filter(
      (a) => a.status !== 'cancelled' && a.status !== 'completed' && !activeFlowApptIds.has(a.id)
    )
  }, [appointments, items])

  return (
    <div className="space-y-5" data-testid="patient-flow-board">
      {/* Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EEF1FF] text-[#304BFF]">
            <ArrowRightLeft className="h-5 w-5" />
          </div>
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-lg font-bold text-[#171923]">Hospital Patient Flow Board</h2>
              <span className="rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[10px] font-bold text-[#171923]">
                Live Care Pipeline
              </span>
            </div>
            <p className="text-xs text-[#707582]">
              Route patients smoothly across Triage → Doctor → Laboratory / Pharmacy → Discharge
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={loadFlow}
            className="inline-flex items-center gap-1.5 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-3 py-2 text-xs font-semibold text-[#171923] hover:bg-[#E6E7EB]/60"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </button>
          {canCreate && (
            <button
              type="button"
              onClick={() => openCheckInModal(null)}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm"
            >
              <Plus className="h-3.5 w-3.5" />
              Check In to Triage
            </button>
          )}
        </div>
      </div>

      {/* Pipeline Columns */}
      {loading ? (
        <p className="py-10 text-center text-xs text-[#707582]">Loading hospital queue...</p>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-5 gap-4 items-start">
          {FLOW_STAGES.map((stage) => {
            const Icon = stage.icon
            const stageItems = items.filter((item) => item.stage === stage.id)
            return (
              <section
                key={stage.id}
                data-testid={`flow-column-${stage.id}`}
                className="rounded-2xl border border-[#E6E7EB] bg-white shadow-card flex flex-col overflow-hidden"
              >
                {/* Column Header */}
                <div className="border-b border-[#E6E7EB] bg-[#F5F5F0]/70 px-4 py-3 flex items-center justify-between">
                  <div className="flex items-center gap-2 min-w-0">
                    <Icon className="h-4 w-4 text-[#304BFF] shrink-0" />
                    <div className="min-w-0">
                      <h3 className="text-xs font-bold text-[#171923] truncate">{stage.label}</h3>
                      <p className="text-[10px] text-[#707582] truncate">{stage.subtitle}</p>
                    </div>
                  </div>
                  <span
                    className={`rounded-full border px-2 py-0.5 text-[11px] font-bold tabular-nums ${stage.badgeClass}`}
                  >
                    {stageItems.length}
                  </span>
                </div>

                {/* Column Cards */}
                <div className="p-3 space-y-2.5 min-h-[260px]">
                  {stageItems.length === 0 ? (
                    <div className="rounded-xl border border-dashed border-[#E6E7EB] p-4 text-center text-[11px] text-[#707582]">
                      No patients in {stage.label}
                    </div>
                  ) : (
                    stageItems.map((card) => (
                      <div
                        key={card.id}
                        data-testid={`flow-card-${card.id}`}
                        className="rounded-xl border border-[#E6E7EB] bg-white p-3 shadow-xs hover:border-[#304BFF]/40 transition space-y-2.5"
                      >
                        <div className="flex items-start justify-between gap-2">
                          <button
                            type="button"
                            onClick={() => openCardInspector(card)}
                            className="text-left min-w-0"
                          >
                            <div className="truncate text-xs font-bold text-[#171923] hover:text-[#304BFF]">
                              {card.patient_name}
                            </div>
                            <div className="truncate text-[11px] text-[#707582]">
                              {card.doctor || 'Unassigned Doctor'}
                            </div>
                          </button>
                          <span
                            className={`rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase shrink-0 ${
                              PRIORITY_BADGE[card.priority] || PRIORITY_BADGE.routine
                            }`}
                          >
                            {card.priority || 'routine'}
                          </span>
                        </div>

                        {card.chief_complaint && (
                          <div className="text-[11px] text-[#171923] bg-[#F5F5F0] rounded-lg px-2 py-1 truncate">
                            {card.chief_complaint}
                          </div>
                        )}
                        {card.triage_vitals && (
                          <div className="text-[10px] font-mono text-[#707582] truncate">
                            Vitals: {card.triage_vitals}
                          </div>
                        )}
                        {card.lab_orders && (
                          <div className="text-[10px] text-amber-800 bg-amber-50 rounded px-2 py-0.5 truncate">
                            Lab: {card.lab_orders}
                          </div>
                        )}
                        {card.pharmacy_notes && (
                          <div className="text-[10px] text-indigo-800 bg-indigo-50 rounded px-2 py-0.5 truncate">
                            Rx: {card.pharmacy_notes}
                          </div>
                        )}

                        <div className="flex items-center justify-between text-[10px] text-[#707582] pt-1 border-t border-[#E6E7EB]">
                          <span className="inline-flex items-center gap-1">
                            <Clock className="h-3 w-3" />
                            {formatWaitDuration(card.entered_stage_at)}
                          </span>
                          <button
                            type="button"
                            onClick={() => openCardInspector(card)}
                            className="font-semibold text-[#304BFF] hover:underline inline-flex items-center gap-0.5"
                          >
                            Details <ArrowRight className="h-2.5 w-2.5" />
                          </button>
                        </div>

                        {/* One-Click Routing Buttons */}
                        {canEdit && (
                          <div className="flex flex-wrap gap-1.5 pt-1">
                            {stage.actions.map((act) => (
                              <button
                                key={act.to}
                                type="button"
                                disabled={movingId === card.id}
                                onClick={() => handleQuickMove(card, act.to)}
                                className={`flex-1 rounded-lg px-2 py-1 text-[10px] font-bold whitespace-nowrap transition disabled:opacity-50 ${act.style}`}
                              >
                                {act.label}
                              </button>
                            ))}
                          </div>
                        )}
                      </div>
                    ))
                  )}
                </div>
              </section>
            )
          })}
        </div>
      )}

      {/* Check-In to Triage Modal */}
      {showCheckInModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4">
          <form
            onSubmit={handleCheckInSubmit}
            className="w-full max-w-lg rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <ClipboardPlus className="h-5 w-5 text-[#304BFF]" />
                <h3 className="text-lg font-bold text-[#171923]">Check In Patient to Triage</h3>
              </div>
              <button
                type="button"
                onClick={() => setShowCheckInModal(false)}
                className="rounded-lg p-1 text-[#707582] hover:bg-[#F5F5F0]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {error && (
              <div className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-xs text-rose-700">
                {error}
              </div>
            )}

            {checkInEligibleAppts.length > 0 && (
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">
                  Link Existing Appointment (Optional)
                </label>
                <select
                  value={checkInForm.appointment_id}
                  onChange={(e) => handleSelectAppointmentToPreFill(e.target.value)}
                  className="w-full rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-3 py-2 text-xs focus:border-[#304BFF] focus:outline-none"
                >
                  <option value="">Walk-in / Unscheduled Patient</option>
                  {checkInEligibleAppts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.date} {a.time} — {a.patient_name} ({a.doctor})
                    </option>
                  ))}
                </select>
              </div>
            )}

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Patient Name *</label>
                <input
                  required
                  value={checkInForm.patient_name}
                  onChange={(e) => setCheckInForm({ ...checkInForm, patient_name: e.target.value })}
                  placeholder="Amara Okafor"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Phone</label>
                <input
                  value={checkInForm.patient_phone}
                  onChange={(e) => setCheckInForm({ ...checkInForm, patient_phone: e.target.value })}
                  placeholder="+254 712 345 678"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Assigned Doctor</label>
                <select
                  value={checkInForm.doctor}
                  onChange={(e) => setCheckInForm({ ...checkInForm, doctor: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                >
                  <option value="">Assign later</option>
                  {doctors.map((d) => (
                    <option key={d.id} value={d.name}>
                      {d.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Triage Priority</label>
                <select
                  value={checkInForm.priority}
                  onChange={(e) => setCheckInForm({ ...checkInForm, priority: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                >
                  <option value="routine">Routine</option>
                  <option value="urgent">Urgent</option>
                  <option value="emergency">Emergency</option>
                </select>
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Initial Triage Vitals</label>
                <input
                  value={checkInForm.triage_vitals}
                  onChange={(e) => setCheckInForm({ ...checkInForm, triage_vitals: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Chief Complaint / Reason</label>
                <input
                  value={checkInForm.chief_complaint}
                  onChange={(e) => setCheckInForm({ ...checkInForm, chief_complaint: e.target.value })}
                  placeholder="Fever, chest pain, annual review..."
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>

            <div className="flex justify-end gap-2 pt-2 border-t border-[#E6E7EB]">
              <button
                type="button"
                onClick={() => setShowCheckInModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={savingCheckIn}
                className="rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white"
              >
                {savingCheckIn ? 'Checking In...' : 'Send to Triage'}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Card Handoff & Stage Notes Modal */}
      {selectedCard && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4 overflow-y-auto">
          <form
            onSubmit={handleSaveHandoff}
            className="w-full max-w-lg rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <div className="flex items-start justify-between">
              <div>
                <h3 className="text-lg font-bold text-[#171923]">{selectedCard.patient_name}</h3>
                <p className="text-xs text-[#707582]">Current Stage: {selectedCard.stage.toUpperCase()}</p>
              </div>
              <button
                type="button"
                onClick={() => setSelectedCard(null)}
                className="rounded-lg p-1 text-[#707582] hover:bg-[#F5F5F0]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Route To Department</label>
                <select
                  value={handoffDraft.to_stage}
                  onChange={(e) => setHandoffDraft({ ...handoffDraft, to_stage: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                >
                  {FLOW_STAGES.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.label}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Doctor</label>
                <input
                  value={handoffDraft.doctor}
                  onChange={(e) => setHandoffDraft({ ...handoffDraft, doctor: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Triage Vitals</label>
                <input
                  value={handoffDraft.triage_vitals}
                  onChange={(e) => setHandoffDraft({ ...handoffDraft, triage_vitals: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Laboratory Orders / Results</label>
                <input
                  value={handoffDraft.lab_orders}
                  onChange={(e) => setHandoffDraft({ ...handoffDraft, lab_orders: e.target.value })}
                  placeholder="CBC, Malaria RDT, Lipid Panel..."
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Pharmacy Prescriptions / Dispensing</label>
                <input
                  value={handoffDraft.pharmacy_notes}
                  onChange={(e) => setHandoffDraft({ ...handoffDraft, pharmacy_notes: e.target.value })}
                  placeholder="Amoxicillin 500mg TDS x 5d, Paracetamol..."
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Handoff Note</label>
                <input
                  value={handoffDraft.handoff_note}
                  onChange={(e) => setHandoffDraft({ ...handoffDraft, handoff_note: e.target.value })}
                  placeholder="Reason for transfer or clinical handoff instruction"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>

            {cardEvents.length > 0 && (
              <div className="rounded-xl bg-[#F5F5F0] p-3 space-y-1.5 max-h-32 overflow-y-auto">
                <div className="flex items-center gap-1.5 text-[11px] font-bold text-[#171923]">
                  <History className="h-3.5 w-3.5 text-[#304BFF]" />
                  Movement History
                </div>
                {cardEvents.map((ev) => (
                  <div key={ev.id} className="text-[11px] text-[#707582] flex items-center justify-between gap-2">
                    <span>
                      {ev.from_stage ? `${ev.from_stage} → ` : ''}
                      <strong className="text-[#171923]">{ev.to_stage}</strong>
                      {ev.note ? ` — ${ev.note}` : ''}
                    </span>
                    <span className="shrink-0 font-mono text-[10px]">
                      {ev.moved_at ? new Date(ev.moved_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : ''}
                    </span>
                  </div>
                ))}
              </div>
            )}

            <div className="flex justify-end gap-2 pt-2 border-t border-[#E6E7EB]">
              <button
                type="button"
                onClick={() => setSelectedCard(null)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Close
              </button>
              {canEdit && (
                <button
                  type="submit"
                  disabled={movingId === selectedCard.id}
                  className="rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white"
                >
                  Save &amp; Route Patient
                </button>
              )}
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
