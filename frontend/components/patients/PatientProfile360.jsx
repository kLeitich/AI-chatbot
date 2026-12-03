"use client"

import { useMemo, useState } from 'react'
import {
  AlertTriangle,
  ArrowLeft,
  CalendarPlus,
  CheckCircle2,
  ClipboardList,
  Droplets,
  FileHeart,
  Pill,
  Plus,
  ShieldAlert,
  Stethoscope,
  User,
} from 'lucide-react'
import AppointmentStatusBadge from '../appointments/AppointmentStatusBadge'
import { buildPatientClinicalProfile } from '../../mock-data/clinicalData'

function MiniSparkline({ points = [], color = '#304BFF' }) {
  if (!points.length) return null
  const min = Math.min(...points)
  const max = Math.max(...points)
  const range = Math.max(max - min, 1)
  const width = 140
  const height = 40
  const coords = points
    .map((val, idx) => {
      const x = (idx / Math.max(points.length - 1, 1)) * width
      const y = height - ((val - min) / range) * (height - 8) - 4
      return `${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')

  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="overflow-visible">
      <polyline
        fill="none"
        stroke={color}
        strokeWidth="2.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        points={coords}
      />
    </svg>
  )
}

const PROFILE_TABS = [
  { id: 'overview', label: 'Personal Information', icon: User },
  { id: 'appointments', label: 'Appointment History', icon: CalendarPlus },
  { id: 'history', label: 'Medical History', icon: FileHeart },
  { id: 'allergies', label: 'Allergies', icon: ShieldAlert },
  { id: 'prescriptions', label: 'Prescriptions', icon: Pill },
  { id: 'visits', label: 'Visits & Clinical Notes', icon: ClipboardList },
]

export default function PatientProfile360({
  patient,
  appointments = [],
  onBack,
  onBookForPatient,
  canViewClinicalRecords = true,
}) {
  const [activeTab, setActiveTab] = useState('history')
  const baseProfile = useMemo(
    () => buildPatientClinicalProfile(patient, appointments),
    [patient, appointments]
  )
  const [customAllergies, setCustomAllergies] = useState([])
  const [verifiedOverrides, setVerifiedOverrides] = useState({})
  const [showAllergyModal, setShowAllergyModal] = useState(false)
  const [newAllergy, setNewAllergy] = useState({
    allergen: '',
    reaction: '',
    severity: 'Moderate',
    verified: true,
  })

  const allergies = useMemo(() => {
    const merged = [...customAllergies, ...baseProfile.allergies]
    return merged.map((item) => ({
      ...item,
      verified: verifiedOverrides[item.id] !== undefined ? verifiedOverrides[item.id] : item.verified,
    }))
  }, [baseProfile.allergies, customAllergies, verifiedOverrides])

  const verifiedAllergies = allergies.filter((a) => a.verified)
  const unverifiedAllergies = allergies.filter((a) => !a.verified)

  const handleAddAllergy = (e) => {
    e.preventDefault()
    if (!newAllergy.allergen.trim()) return
    setCustomAllergies((prev) => [
      {
        id: `alg-custom-${Date.now()}`,
        allergen: newAllergy.allergen.trim(),
        reaction: newAllergy.reaction.trim() || 'Observed clinical sensitivity',
        severity: newAllergy.severity,
        verified: newAllergy.verified,
        documentedBy: 'Attending Clinician',
        recordedAt: new Date().toISOString().slice(0, 10),
      },
      ...prev,
    ])
    setNewAllergy({ allergen: '', reaction: '', severity: 'Moderate', verified: true })
    setShowAllergyModal(false)
  }

  return (
    <div className="space-y-6" data-testid="patient-profile-360">
      {/* Top Bar Back & Action */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center gap-2 rounded-xl border border-[#E6E7EB] bg-white px-3.5 py-2 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0] transition-colors"
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Patients Directory
        </button>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setActiveTab('allergies')
              setShowAllergyModal(true)
            }}
            className="inline-flex items-center gap-1.5 rounded-xl border border-[#E6E7EB] bg-white px-3.5 py-2 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
          >
            <Plus className="h-3.5 w-3.5 text-[#304BFF]" />
            Log Reaction
          </button>
          <button
            type="button"
            onClick={() => onBookForPatient?.(patient)}
            className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm"
          >
            <CalendarPlus className="h-3.5 w-3.5" />
            Book Appointment
          </button>
        </div>
      </div>

      {/* KURATO-style Patient Hero Header */}
      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 sm:p-6 shadow-card">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-5">
          <div className="flex items-center gap-4">
            <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-2xl bg-[#304BFF] text-xl font-bold text-white shadow-sm">
              {(patient.name || 'PT').slice(0, 2).toUpperCase()}
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-xl font-bold tracking-tight text-[#171923]">{patient.name}</h2>
                <span className="rounded-full bg-[#EEF1FF] px-2.5 py-0.5 text-xs font-bold text-[#304BFF]">
                  {baseProfile.patientCode}
                </span>
                {verifiedAllergies.length > 0 && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-rose-50 border border-rose-200 px-2.5 py-0.5 text-[11px] font-semibold text-rose-700">
                    <AlertTriangle className="h-3 w-3" />
                    {verifiedAllergies.length} Verified Allergies
                  </span>
                )}
              </div>
              <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[#707582]">
                <span>{patient.phone || 'No phone on file'}</span>
                {patient.email && <span>• {patient.email}</span>}
                <span>• {baseProfile.gender}</span>
                <span>• DOB {baseProfile.dob}</span>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-3 gap-3 sm:gap-4 rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0] p-3.5">
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">Blood Type</div>
              <div className="mt-0.5 flex items-center gap-1 text-sm font-bold text-[#171923]">
                <Droplets className="h-3.5 w-3.5 text-rose-500" />
                {baseProfile.bloodType}
              </div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">Total Visits</div>
              <div className="mt-0.5 text-sm font-bold text-[#171923] tabular-nums">
                {patient.appointment_count || baseProfile.visits.length}
              </div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">Coverage</div>
              <div className="mt-0.5 truncate text-xs font-bold text-[#304BFF] max-w-[120px]">
                {baseProfile.insurance}
              </div>
            </div>
          </div>
        </div>

        {/* Sub-navigation Tabs */}
        <div className="mt-6 flex flex-wrap gap-1.5 border-t border-[#E6E7EB] pt-4">
          {PROFILE_TABS.map((tab) => {
            const Icon = tab.icon
            const active = activeTab === tab.id
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold transition-all ${
                  active
                    ? 'bg-[#304BFF] text-white shadow-sm'
                    : 'bg-[#F5F5F0] text-[#171923] hover:bg-[#E6E7EB]/70'
                }`}
              >
                <Icon className="h-3.5 w-3.5" />
                {tab.label}
              </button>
            )
          })}
        </div>
      </div>

      {/* Tab Content */}
      {activeTab === 'overview' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
          <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
            <h3 className="text-sm font-bold text-[#171923]">Demographics & Contact</h3>
            <dl className="grid grid-cols-2 gap-3 text-xs">
              <div>
                <dt className="text-[#707582]">Full Name</dt>
                <dd className="font-semibold text-[#171923] mt-0.5">{patient.name}</dd>
              </div>
              <div>
                <dt className="text-[#707582]">Patient ID</dt>
                <dd className="font-semibold text-[#171923] mt-0.5">{baseProfile.patientCode}</dd>
              </div>
              <div>
                <dt className="text-[#707582]">Phone / WhatsApp</dt>
                <dd className="font-semibold text-[#171923] mt-0.5">{patient.phone || '—'}</dd>
              </div>
              <div>
                <dt className="text-[#707582]">Email</dt>
                <dd className="font-semibold text-[#171923] mt-0.5">{patient.email || '—'}</dd>
              </div>
              <div>
                <dt className="text-[#707582]">Gender</dt>
                <dd className="font-semibold text-[#171923] mt-0.5">{baseProfile.gender}</dd>
              </div>
              <div>
                <dt className="text-[#707582]">Insurance Plan</dt>
                <dd className="font-semibold text-[#304BFF] mt-0.5">{baseProfile.insurance}</dd>
              </div>
            </dl>
          </div>

          <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
            <h3 className="text-sm font-bold text-[#171923]">Pre-Visit Care Checklist</h3>
            <div className="space-y-2">
              {baseProfile.prepChecklist.map((item) => (
                <div
                  key={item.id}
                  className="flex items-center gap-2.5 rounded-xl bg-[#F5F5F0] px-3.5 py-2.5 text-xs"
                >
                  <CheckCircle2
                    className={`h-4 w-4 shrink-0 ${item.done ? 'text-emerald-600' : 'text-[#707582]'}`}
                  />
                  <span className={item.done ? 'text-[#171923] font-medium' : 'text-[#707582]'}>
                    {item.label}
                  </span>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      {activeTab === 'history' && (
        <div className="space-y-4">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="text-base font-bold text-[#171923]">Longitudinal Medical History</h3>
              <p className="text-xs text-[#707582]">
                Monthly clinical timeline tracking vitals, labs, procedures, and AI triage check-ins
              </p>
            </div>
            <span className="rounded-full bg-[#D6FF3D] px-2.5 py-1 text-[11px] font-bold text-[#171923]">
              Scrollable Timeline
            </span>
          </div>

          {/* Horizontal Scrollable KURATO Monthly Cards */}
          <div className="timeline-scroll flex gap-4 overflow-x-auto pb-3">
            {baseProfile.timelineMonths.map((bucket) => (
              <div
                key={`${bucket.month}-${bucket.year}`}
                className="w-80 sm:w-96 shrink-0 rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card flex flex-col justify-between space-y-4"
              >
                <div>
                  <div className="flex items-center justify-between mb-3">
                    <span className="rounded-xl bg-[#304BFF] px-3 py-1 text-xs font-bold text-white">
                      {bucket.month} {bucket.year}
                    </span>
                    <span className="text-[11px] font-semibold text-emerald-700 bg-emerald-50 border border-emerald-200 px-2 py-0.5 rounded-full">
                      {bucket.highlightMetric.delta}
                    </span>
                  </div>

                  {/* Sparkline Vitals Card */}
                  <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] p-3.5 flex items-center justify-between gap-3">
                    <div>
                      <div className="text-[11px] font-medium text-[#707582]">
                        {bucket.highlightMetric.label}
                      </div>
                      <div className="text-lg font-bold text-[#171923] tabular-nums mt-0.5">
                        {bucket.highlightMetric.value}
                      </div>
                    </div>
                    <MiniSparkline points={bucket.highlightMetric.points} />
                  </div>
                </div>

                {/* Month Events */}
                <div className="space-y-2.5">
                  {bucket.events.map((ev) => (
                    <div
                      key={ev.id}
                      className="rounded-xl border border-[#E6E7EB] p-3 hover:border-[#304BFF]/40 transition-colors"
                    >
                      <div className="flex items-center justify-between gap-2 text-[11px] mb-1">
                        <span className="font-bold text-[#304BFF]">{ev.type}</span>
                        <span className="text-[#707582]">{ev.date}</span>
                      </div>
                      <div className="text-xs font-bold text-[#171923]">{ev.title}</div>
                      <p className="text-[11px] text-[#707582] mt-1 leading-relaxed">{ev.summary}</p>
                    </div>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {activeTab === 'allergies' && (
        <div className="space-y-6">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="text-base font-bold text-[#171923]">Allergies & Adverse Reactions</h3>
              <p className="text-xs text-[#707582]">
                Clinician-verified alerts vs unverified patient-reported sensitivities
              </p>
            </div>
            <button
              type="button"
              onClick={() => setShowAllergyModal(true)}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3.5 py-2 text-xs font-semibold text-white"
            >
              <Plus className="h-3.5 w-3.5" />
              Log Allergy / Reaction
            </button>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
            {/* Verified */}
            <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
              <div className="flex items-center justify-between">
                <h4 className="text-xs font-bold uppercase tracking-wider text-emerald-700">
                  Verified Allergies ({verifiedAllergies.length})
                </h4>
                <span className="rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[10px] font-bold text-emerald-700">
                  Clinical Chart
                </span>
              </div>
              {verifiedAllergies.map((alg) => (
                <div
                  key={alg.id}
                  className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/70 p-3.5 space-y-1.5"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-bold text-[#171923]">{alg.allergen}</span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${
                        alg.severity === 'High'
                          ? 'bg-rose-100 text-rose-800'
                          : alg.severity === 'Moderate'
                            ? 'bg-amber-100 text-amber-800'
                            : 'bg-slate-200 text-[#171923]'
                      }`}
                    >
                      {alg.severity} Severity
                    </span>
                  </div>
                  <p className="text-xs text-[#707582]">Reaction: {alg.reaction}</p>
                  <div className="flex items-center justify-between text-[11px] text-[#707582] pt-1">
                    <span>{alg.documentedBy} • {alg.recordedAt}</span>
                    <button
                      type="button"
                      onClick={() =>
                        setVerifiedOverrides((prev) => ({ ...prev, [alg.id]: false }))
                      }
                      className="font-semibold text-[#304BFF] hover:underline"
                    >
                      Mark unverified
                    </button>
                  </div>
                </div>
              ))}
            </div>

            {/* Unverified */}
            <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
              <div className="flex items-center justify-between">
                <h4 className="text-xs font-bold uppercase tracking-wider text-amber-700">
                  Unverified / Self-Reported ({unverifiedAllergies.length})
                </h4>
                <span className="rounded-full bg-amber-50 border border-amber-200 px-2 py-0.5 text-[10px] font-bold text-amber-700">
                  Needs Review
                </span>
              </div>
              {unverifiedAllergies.length === 0 ? (
                <p className="text-xs text-[#707582] py-4">No unverified sensitivities pending review.</p>
              ) : (
                unverifiedAllergies.map((alg) => (
                  <div
                    key={alg.id}
                    className="rounded-xl border border-amber-200 bg-amber-50/40 p-3.5 space-y-1.5"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-sm font-bold text-[#171923]">{alg.allergen}</span>
                      <span className="rounded-full bg-white border border-amber-200 px-2 py-0.5 text-[10px] font-bold text-amber-800">
                        {alg.severity} Severity
                      </span>
                    </div>
                    <p className="text-xs text-[#707582]">Reaction: {alg.reaction}</p>
                    <div className="flex items-center justify-between text-[11px] text-[#707582] pt-1">
                      <span>{alg.documentedBy} • {alg.recordedAt}</span>
                      <button
                        type="button"
                        onClick={() =>
                          setVerifiedOverrides((prev) => ({ ...prev, [alg.id]: true }))
                        }
                        className="font-semibold text-emerald-700 hover:underline"
                      >
                        Verify clinically →
                      </button>
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {activeTab === 'prescriptions' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {baseProfile.prescriptions.map((rx) => (
            <div
              key={rx.id}
              className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-2"
            >
              <div className="flex items-center justify-between">
                <span className="text-sm font-bold text-[#171923]">{rx.medication}</span>
                <span className="rounded-full bg-emerald-50 border border-emerald-200 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-700">
                  {rx.status}
                </span>
              </div>
              <p className="text-xs font-medium text-[#304BFF]">{rx.dosage}</p>
              <div className="flex items-center justify-between pt-2 border-t border-[#E6E7EB] text-xs text-[#707582]">
                <span>Prescribed by {rx.prescriber}</span>
                <span>{rx.refillsLeft} refills left</span>
              </div>
            </div>
          ))}
        </div>
      )}

      {activeTab === 'appointments' && (
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-3">
          <h3 className="text-sm font-bold text-[#171923]">Patient Appointment History</h3>
          {baseProfile.visits.length === 0 ? (
            <p className="text-xs text-[#707582] py-4">No past or upcoming appointments found for this patient.</p>
          ) : (
            <div className="divide-y divide-[#E6E7EB]">
              {baseProfile.visits.map((v) => (
                <div key={v.id} className="py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                  <div>
                    <div className="text-sm font-semibold text-[#171923]">
                      {v.date} • {v.time} — {v.reason}
                    </div>
                    <div className="text-xs text-[#707582]">
                      {v.doctor} • {v.branch}
                    </div>
                  </div>
                  <AppointmentStatusBadge status={v.status} size="xs" />
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {activeTab === 'visits' && (
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card space-y-4">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-bold text-[#171923]">Clinical Visit Notes & Vitals</h3>
            <span className="text-xs font-medium text-[#707582]">Role-Protected Chart</span>
          </div>
          {!canViewClinicalRecords ? (
            <div className="rounded-xl border border-amber-200 bg-amber-50 p-4 text-xs text-amber-800">
              You need appointment viewing permission to access clinical visit notes.
            </div>
          ) : baseProfile.visits.length === 0 ? (
            <p className="text-xs text-[#707582] py-4">No clinical visit encounters recorded yet.</p>
          ) : (
            <div className="space-y-3">
              {baseProfile.visits.map((v) => (
                <div
                  key={v.id}
                  className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-4 space-y-2"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-sm font-bold text-[#171923]">
                      <Stethoscope className="h-4 w-4 text-[#304BFF]" />
                      {v.doctor} • {v.date} {v.time}
                    </div>
                    <AppointmentStatusBadge status={v.status} size="xs" />
                  </div>
                  <div className="flex flex-wrap gap-2 text-[11px] font-semibold text-[#171923]">
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">BP: {v.vitals.bp}</span>
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">HR: {v.vitals.hr}</span>
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">Temp: {v.vitals.temp}</span>
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">SpO₂: {v.vitals.spo2}</span>
                  </div>
                  <p className="text-xs text-[#707582] leading-relaxed">{v.clinicalNote}</p>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Log Reaction Modal */}
      {showAllergyModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4">
          <form
            onSubmit={handleAddAllergy}
            className="w-full max-w-md rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <h3 className="text-lg font-bold text-[#171923]">Log Patient Allergy / Reaction</h3>
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Allergen</label>
                <input
                  required
                  value={newAllergy.allergen}
                  onChange={(e) => setNewAllergy({ ...newAllergy, allergen: e.target.value })}
                  placeholder="e.g. Amoxicillin, Latex, Peanuts"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Reaction Details</label>
                <input
                  value={newAllergy.reaction}
                  onChange={(e) => setNewAllergy({ ...newAllergy, reaction: e.target.value })}
                  placeholder="e.g. Mild hives, wheezing"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Severity</label>
                  <select
                    value={newAllergy.severity}
                    onChange={(e) => setNewAllergy({ ...newAllergy, severity: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  >
                    <option value="Low">Low</option>
                    <option value="Moderate">Moderate</option>
                    <option value="High">High</option>
                  </select>
                </div>
                <div className="flex items-end pb-2">
                  <label className="flex items-center gap-2 text-xs font-semibold text-[#171923] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={newAllergy.verified}
                      onChange={(e) => setNewAllergy({ ...newAllergy, verified: e.target.checked })}
                      className="rounded border-[#E6E7EB] text-[#304BFF]"
                    />
                    Clinically Verified
                  </label>
                </div>
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowAllergyModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Cancel
              </button>
              <button
                type="submit"
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0]"
              >
                Save Allergy
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
