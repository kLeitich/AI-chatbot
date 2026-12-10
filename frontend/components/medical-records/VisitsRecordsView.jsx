"use client"

import { useEffect, useMemo, useState } from 'react'
import {
  Activity,
  CalendarDays,
  CheckCircle2,
  ClipboardCheck,
  FileText,
  Pill,
  Plus,
  Stethoscope,
} from 'lucide-react'
import AppointmentStatusBadge from '../appointments/AppointmentStatusBadge'
import { clinicApi } from '../../services/clinicApi'
import { QUICK_SLOTS } from '../../mock-data/clinicalData'

function buildUpcomingDays(count = 7) {
  const days = []
  const now = new Date()
  for (let i = 0; i < count; i++) {
    const dt = new Date(now.getTime() + i * 24 * 60 * 60 * 1000)
    const y = dt.getFullYear()
    const m = String(dt.getMonth() + 1).padStart(2, '0')
    const d = String(dt.getDate()).padStart(2, '0')
    days.push({
      iso: `${y}-${m}-${d}`,
      label: dt.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' }),
    })
  }
  return days
}

export default function VisitsRecordsView({
  tenant,
  appointments = [],
  doctors = [],
  onSelectAppointment,
  onQuickBookSlot,
  canCreateAppointment = false,
  canViewRecords = true,
  canWriteRecords = canCreateAppointment,
}) {
  const days = useMemo(() => buildUpcomingDays(7), [])
  const [selectedDay, setSelectedDay] = useState(days[0]?.iso || '')
  const [selectedDoctor, setSelectedDoctor] = useState(doctors[0]?.name || '')
  const [selectedSlot, setSelectedSlot] = useState('10:30')
  const [dbVisits, setDbVisits] = useState([])
  const [showRecordModal, setShowRecordModal] = useState(false)
  const [visitForm, setVisitForm] = useState({
    patient_name: '',
    doctor: doctors[0]?.name || '',
    diagnosis: '',
    bp: '120/78 mmHg',
    hr: '70 bpm',
    temp: '36.7 °C',
    spo2: '99%',
    clinical_note: '',
  })
  const [savingVisit, setSavingVisit] = useState(false)
  const [checklist, setChecklist] = useState({
    fasting: true,
    meds: true,
    triage: false,
  })

  useEffect(() => {
    if (!tenant || !canViewRecords) return
    let cancelled = false
    clinicApi
      .listVisits(tenant)
      .then((rows) => {
        if (!cancelled && Array.isArray(rows)) setDbVisits(rows)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [tenant, canViewRecords])

  const nextVisit = useMemo(() => {
    const active = appointments.filter((a) => a.status !== 'cancelled' && a.status !== 'completed')
    return active[0] || appointments[0] || null
  }, [appointments])

  const clinicalVisits = useMemo(() => {
    if (dbVisits.length > 0) {
      return dbVisits.map((v) => ({
        ...v,
        vitals: `${v.bp || '120/78 mmHg'} • ${v.hr || '70 bpm'} • ${v.temp || '36.7°C'}`,
        rxSummary: v.diagnosis || v.clinical_note || 'Recorded Encounter',
      }))
    }
    return appointments.slice(0, 12).map((ap, idx) => ({
      ...ap,
      vitals: idx % 2 === 0 ? '118/76 mmHg • 68 bpm • 36.7°C' : '122/80 mmHg • 74 bpm • 36.8°C',
      diagnosis: ap.reason || 'General Preventive Consultation',
      rxSummary: idx % 2 === 0 ? 'Vitamin D3 2,000 IU QD' : 'Paracetamol 500mg PRN',
    }))
  }, [dbVisits, appointments])

  const handleSaveVisit = async (e) => {
    e.preventDefault()
    if (!visitForm.patient_name.trim()) return
    setSavingVisit(true)
    try {
      const created = await clinicApi.createVisit(tenant, {
        ...visitForm,
        date: days[0]?.iso || new Date().toISOString().slice(0, 10),
        time: new Date().toTimeString().slice(0, 5),
        checklist_json: JSON.stringify(checklist),
      })
      setDbVisits((prev) => [created, ...prev])
      setVisitForm({
        patient_name: '',
        doctor: doctors[0]?.name || '',
        diagnosis: '',
        bp: '120/78 mmHg',
        hr: '70 bpm',
        temp: '36.7 °C',
        spo2: '99%',
        clinical_note: '',
      })
      setShowRecordModal(false)
    } catch {
      setShowRecordModal(false)
    } finally {
      setSavingVisit(false)
    }
  }

  return (
    <div className="space-y-6" data-testid="visits-records-view">
      {/* Split Header: Next Visit Countdown & Checklist + Follow-up Slot Grid */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-6">
        <div className="xl:col-span-5 rounded-2xl border border-[#E6E7EB] bg-white p-5 sm:p-6 shadow-card space-y-5">
          <div className="flex items-start justify-between gap-3">
            <div>
              <span className="inline-flex items-center gap-1.5 rounded-full bg-[#EEF1FF] px-2.5 py-0.5 text-[11px] font-bold text-[#304BFF]">
                <CalendarDays className="h-3 w-3" />
                Active Encounter Queue
              </span>
              <h2 className="mt-2 text-lg font-bold text-[#171923]">
                {nextVisit ? nextVisit.patient_name : 'No Upcoming Visit Selected'}
              </h2>
              <p className="text-xs text-[#707582]">
                {nextVisit
                  ? `${nextVisit.doctor} • ${nextVisit.date} at ${nextVisit.time}`
                  : 'Upcoming patient visits and intake checklists appear here.'}
              </p>
            </div>
            {nextVisit && <AppointmentStatusBadge status={nextVisit.status} size="xs" />}
          </div>

          <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] p-4 space-y-2.5">
            <div className="flex items-center gap-2 text-xs font-bold text-[#171923]">
              <ClipboardCheck className="h-4 w-4 text-[#304BFF]" />
              Before the Visit Prep
            </div>
            {[
              { key: 'fasting', label: 'Confirm 8-hour fasting lab readiness' },
              { key: 'meds', label: 'Review current medications & verified allergies' },
              { key: 'triage', label: 'Record nursing triage vitals prior to rooming' },
            ].map((item) => (
              <label
                key={item.key}
                className="flex items-center gap-2.5 text-xs text-[#171923] cursor-pointer"
              >
                <input
                  type="checkbox"
                  checked={!!checklist[item.key]}
                  onChange={() =>
                    setChecklist((prev) => ({ ...prev, [item.key]: !prev[item.key] }))
                  }
                  className="rounded border-[#E6E7EB] text-[#304BFF]"
                />
                <span>{item.label}</span>
              </label>
            ))}
          </div>
        </div>

        {/* Right: Quick Follow-up Slot Picker */}
        <div className="xl:col-span-7 rounded-2xl border border-[#E6E7EB] bg-white p-5 sm:p-6 shadow-card space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-base font-bold text-[#171923]">Book a Follow-Up Slot</h3>
              <p className="text-xs text-[#707582]">
                Select clinician, date, and open time to schedule a patient follow-up encounter
              </p>
            </div>
            {doctors.length > 0 && (
              <select
                value={selectedDoctor}
                onChange={(e) => setSelectedDoctor(e.target.value)}
                aria-label="Follow-up Doctor"
                className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-3 py-1.5 text-xs font-semibold text-[#171923] focus:border-[#304BFF] focus:outline-none"
              >
                {doctors.map((d) => (
                  <option key={d.id} value={d.name}>
                    {d.name}
                  </option>
                ))}
              </select>
            )}
          </div>

          <div className="flex gap-2 overflow-x-auto pb-1">
            {days.map((d) => (
              <button
                key={d.iso}
                type="button"
                onClick={() => setSelectedDay(d.iso)}
                className={`shrink-0 rounded-xl px-3 py-2 text-xs font-semibold border transition-colors ${
                  selectedDay === d.iso
                    ? 'bg-[#304BFF] border-[#304BFF] text-white'
                    : 'bg-[#F5F5F0] border-[#E6E7EB] text-[#171923] hover:bg-[#EEF1FF]'
                }`}
              >
                {d.label}
              </button>
            ))}
          </div>

          <div className="grid grid-cols-3 sm:grid-cols-7 gap-2">
            {QUICK_SLOTS.map((slot) => (
              <button
                key={slot}
                type="button"
                onClick={() => setSelectedSlot(slot)}
                className={`rounded-xl border py-2 text-xs font-bold tabular-nums transition-colors ${
                  selectedSlot === slot
                    ? 'bg-[#D6FF3D] border-[#171923]/20 text-[#171923]'
                    : 'bg-white border-[#E6E7EB] text-[#171923] hover:bg-[#F5F5F0]'
                }`}
              >
                {slot}
              </button>
            ))}
          </div>

          <div className="flex items-center justify-between pt-2 border-t border-[#E6E7EB]">
            <div className="text-xs text-[#707582]">
              Selected: <span className="font-bold text-[#171923]">{selectedDay}</span> at{' '}
              <span className="font-bold text-[#304BFF]">{selectedSlot}</span>
              {selectedDoctor ? ` with ${selectedDoctor}` : ''}
            </div>
            {canCreateAppointment && (
              <button
                type="button"
                onClick={() =>
                  onQuickBookSlot?.({
                    date: selectedDay,
                    time: selectedSlot,
                    doctor: selectedDoctor,
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white"
              >
                <CheckCircle2 className="h-3.5 w-3.5" />
                Confirm Slot in Form
              </button>
            )}
          </div>
        </div>
      </div>

      {/* Encounter & Medical Records Table */}
      <div className="rounded-2xl border border-[#E6E7EB] bg-white shadow-card overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[#E6E7EB] px-5 py-4">
          <div className="flex items-center gap-2">
            <FileText className="h-4 w-4 text-[#304BFF]" />
            <h3 className="text-sm font-bold text-[#171923]">Recent Clinical Encounters &amp; Vitals</h3>
          </div>
          <div className="flex items-center gap-3">
            <span className="text-xs font-medium text-[#707582]">{clinicalVisits.length} encounters</span>
            {canWriteRecords && (
              <button
                type="button"
                onClick={() => setShowRecordModal(true)}
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3 py-1.5 text-xs font-semibold text-white"
              >
                <Plus className="h-3.5 w-3.5" />
                Record Visit &amp; Vitals
              </button>
            )}
          </div>
        </div>

        <div className="divide-y divide-[#E6E7EB]">
          {clinicalVisits.length === 0 ? (
            <p className="p-6 text-center text-xs text-[#707582]">No visits recorded yet.</p>
          ) : (
            clinicalVisits.map((visit) => (
              <div
                key={visit.id}
                onClick={() => !visit.clinical_note && onSelectAppointment?.(visit)}
                className="flex flex-col lg:flex-row lg:items-center justify-between gap-3 px-5 py-4 hover:bg-[#F5F5F0]/70 cursor-pointer transition-colors"
              >
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-bold text-[#171923]">{visit.patient_name}</span>
                    {visit.status && <AppointmentStatusBadge status={visit.status} size="xs" />}
                  </div>
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[#707582]">
                    <span className="inline-flex items-center gap-1">
                      <Stethoscope className="h-3.5 w-3.5 text-[#304BFF]" />
                      {visit.doctor}
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <Activity className="h-3.5 w-3.5 text-emerald-600" />
                      {visit.vitals}
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <Pill className="h-3.5 w-3.5 text-[#304BFF]" />
                      {visit.rxSummary}
                    </span>
                  </div>
                </div>
                <div className="text-xs font-semibold text-[#304BFF] shrink-0">
                  {visit.date} • {visit.time}
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {/* Record Clinical Visit & Vitals Modal */}
      {showRecordModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4">
          <form
            onSubmit={handleSaveVisit}
            className="w-full max-w-lg rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <h3 className="text-lg font-bold text-[#171923]">Record Clinical Visit &amp; Vitals</h3>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Patient Name</label>
                <input
                  required
                  value={visitForm.patient_name}
                  onChange={(e) => setVisitForm({ ...visitForm, patient_name: e.target.value })}
                  placeholder="Amara Okafor"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Doctor</label>
                <input
                  value={visitForm.doctor}
                  onChange={(e) => setVisitForm({ ...visitForm, doctor: e.target.value })}
                  placeholder="Dr. Sarah Jenkins"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Blood Pressure</label>
                <input
                  value={visitForm.bp}
                  onChange={(e) => setVisitForm({ ...visitForm, bp: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Heart Rate</label>
                <input
                  value={visitForm.hr}
                  onChange={(e) => setVisitForm({ ...visitForm, hr: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Temperature</label>
                <input
                  value={visitForm.temp}
                  onChange={(e) => setVisitForm({ ...visitForm, temp: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">SpO₂</label>
                <input
                  value={visitForm.spo2}
                  onChange={(e) => setVisitForm({ ...visitForm, spo2: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Diagnosis</label>
                <input
                  value={visitForm.diagnosis}
                  onChange={(e) => setVisitForm({ ...visitForm, diagnosis: e.target.value })}
                  placeholder="Primary clinical diagnosis"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="col-span-2">
                <label className="block text-xs font-semibold text-[#171923] mb-1">Clinical Notes</label>
                <textarea
                  rows={2}
                  value={visitForm.clinical_note}
                  onChange={(e) => setVisitForm({ ...visitForm, clinical_note: e.target.value })}
                  placeholder="Symptoms, examination findings, and care plan"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowRecordModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={savingVisit}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0]"
              >
                {savingVisit ? 'Saving...' : 'Save Encounter'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
