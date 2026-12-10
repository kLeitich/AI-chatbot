"use client"

import { useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle,
  ArrowLeft,
  CalendarPlus,
  CheckCircle2,
  ClipboardList,
  Droplets,
  Edit3,
  FileHeart,
  Pill,
  Plus,
  ShieldAlert,
  Stethoscope,
  Trash2,
  User,
} from 'lucide-react'
import AppointmentStatusBadge from '../appointments/AppointmentStatusBadge'
import { clinicApi } from '../../services/clinicApi'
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

const CLINICAL_TAB_IDS = ['history', 'allergies', 'prescriptions', 'visits']

export default function PatientProfile360({
  tenant,
  patient,
  appointments = [],
  onBack,
  onPatientUpdated,
  onBookForPatient,
  canManagePatient = true,
  canCreateAppointment = true,
  canViewClinicalRecords = true,
  canWriteClinicalRecords = canViewClinicalRecords,
  canWritePrescriptions = canViewClinicalRecords,
}) {
  const [activeTab, setActiveTab] = useState(canViewClinicalRecords ? 'history' : 'overview')
  const visibleTabs = useMemo(
    () => PROFILE_TABS.filter((tab) => canViewClinicalRecords || !CLINICAL_TAB_IDS.includes(tab.id)),
    [canViewClinicalRecords]
  )

  useEffect(() => {
    if (!canViewClinicalRecords && CLINICAL_TAB_IDS.includes(activeTab)) {
      setActiveTab('overview')
    }
  }, [canViewClinicalRecords, activeTab])
  const baseProfile = useMemo(
    () => buildPatientClinicalProfile(patient, appointments),
    [patient, appointments]
  )

  const [dbRecords, setDbRecords] = useState({ allergies: null, prescriptions: null, visits: null })
  const [customAllergies, setCustomAllergies] = useState([])
  const [verifiedOverrides, setVerifiedOverrides] = useState({})
  const [showAllergyModal, setShowAllergyModal] = useState(false)
  const [newAllergy, setNewAllergy] = useState({
    allergen: '',
    reaction: '',
    severity: 'Moderate',
    verified: true,
  })

  const [showRxModal, setShowRxModal] = useState(false)
  const [newRx, setNewRx] = useState({ medication: '', dosage: '', refills_left: 1 })

  const [showEditProfile, setShowEditProfile] = useState(false)
  const [editProfile, setEditProfile] = useState({
    name: patient?.name || '',
    phone: patient?.phone || '',
    email: patient?.email || '',
    gender: patient?.gender || baseProfile.gender,
    dob: patient?.dob || baseProfile.dob,
    blood_type: patient?.blood_type || baseProfile.bloodType,
    insurance: patient?.insurance || baseProfile.insurance,
  })
  const [savingAction, setSavingAction] = useState(false)

  const isPersistedPatient = Boolean(
    tenant && patient?.id && patient.source !== 'appointments' && patient.source !== 'demo' && Number(patient.id) < 900000
  )

  useEffect(() => {
    setEditProfile({
      name: patient?.name || '',
      phone: patient?.phone || '',
      email: patient?.email || '',
      gender: patient?.gender || baseProfile.gender,
      dob: patient?.dob || baseProfile.dob,
      blood_type: patient?.blood_type || baseProfile.bloodType,
      insurance: patient?.insurance || baseProfile.insurance,
    })
  }, [patient, baseProfile.gender, baseProfile.dob, baseProfile.bloodType, baseProfile.insurance])

  useEffect(() => {
    if (!isPersistedPatient || !canViewClinicalRecords) {
      setDbRecords({ allergies: null, prescriptions: null, visits: null })
      return
    }
    let cancelled = false
    clinicApi
      .getPatientRecords(tenant, patient.id)
      .then((res) => {
        if (cancelled || !res || typeof res !== 'object') return
        setDbRecords({
          allergies: Array.isArray(res.allergies) && res.allergies.length > 0 ? res.allergies.map((a) => ({
            ...a,
            documentedBy: a.documented_by,
            recordedAt: a.recorded_at,
          })) : null,
          prescriptions: Array.isArray(res.prescriptions) && res.prescriptions.length > 0 ? res.prescriptions.map((r) => ({
            ...r,
            issuedAt: r.issued_at,
            refillsLeft: r.refills_left,
          })) : null,
          visits: Array.isArray(res.visits) && res.visits.length > 0 ? res.visits.map((v) => ({
            ...v,
            clinicalNote: v.clinical_note,
            vitals: {
              bp: v.bp || '120/78 mmHg',
              hr: v.hr || '70 bpm',
              temp: v.temp || '36.7 °C',
              spo2: v.spo2 || '99%',
            },
          })) : null,
        })
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [tenant, patient?.id, isPersistedPatient, canViewClinicalRecords])

  // Ensure a synthetic patient row is saved cleanly in DB if staff log records for them
  const ensureStoredPatientId = async () => {
    if (isPersistedPatient) return patient.id
    if (!tenant) return null
    try {
      const created = await clinicApi.createPatient(tenant, {
        name: patient?.name || 'Patient',
        phone: patient?.phone || '+254700000000',
        email: patient?.email || '',
        gender: patient?.gender || baseProfile.gender,
        dob: patient?.dob || baseProfile.dob,
        blood_type: patient?.blood_type || baseProfile.bloodType,
        insurance: patient?.insurance || baseProfile.insurance,
      })
      onPatientUpdated?.({ ...patient, ...created, source: 'directory' })
      return created.id
    } catch {
      return null
    }
  }

  const allergies = useMemo(() => {
    const sourceList = dbRecords.allergies || baseProfile.allergies
    const merged = [...customAllergies, ...sourceList]
    return merged.map((item) => ({
      ...item,
      verified: verifiedOverrides[item.id] !== undefined ? verifiedOverrides[item.id] : item.verified,
    }))
  }, [dbRecords.allergies, baseProfile.allergies, customAllergies, verifiedOverrides])

  const prescriptions = useMemo(
    () => dbRecords.prescriptions || baseProfile.prescriptions,
    [dbRecords.prescriptions, baseProfile.prescriptions]
  )

  const visits = useMemo(
    () => dbRecords.visits || baseProfile.visits,
    [dbRecords.visits, baseProfile.visits]
  )

  const verifiedAllergies = allergies.filter((a) => a.verified)
  const unverifiedAllergies = allergies.filter((a) => !a.verified)

  const handleAddAllergy = async (e) => {
    e.preventDefault()
    if (!newAllergy.allergen.trim()) return
    setSavingAction(true)
    const payload = {
      allergen: newAllergy.allergen.trim(),
      reaction: newAllergy.reaction.trim() || 'Observed clinical sensitivity',
      severity: newAllergy.severity,
      verified: newAllergy.verified,
    }
    try {
      const storedId = await ensureStoredPatientId()
      if (storedId) {
        const created = await clinicApi.createPatientAllergy(tenant, storedId, payload)
        setDbRecords((prev) => ({
          ...prev,
          allergies: [
            {
              ...created,
              documentedBy: created.documented_by,
              recordedAt: created.recorded_at,
            },
            ...(prev.allergies || []),
          ],
        }))
      } else {
        throw new Error('offline')
      }
    } catch {
      setCustomAllergies((prev) => [
        {
          id: `alg-custom-${Date.now()}`,
          ...payload,
          documentedBy: 'Attending Clinician',
          recordedAt: new Date().toISOString().slice(0, 10),
        },
        ...prev,
      ])
    } finally {
      setSavingAction(false)
      setNewAllergy({ allergen: '', reaction: '', severity: 'Moderate', verified: true })
      setShowAllergyModal(false)
    }
  }

  const handleToggleVerifyAllergy = async (alg, nextVerified) => {
    setVerifiedOverrides((prev) => ({ ...prev, [alg.id]: nextVerified }))
    if (isPersistedPatient && typeof alg.id === 'number') {
      clinicApi
        .updatePatientAllergy(tenant, patient.id, alg.id, { verified: nextVerified })
        .catch(() => {})
    }
  }

  const handleDeleteAllergy = async (alg) => {
    if (isPersistedPatient && typeof alg.id === 'number') {
      try {
        await clinicApi.deletePatientAllergy(tenant, patient.id, alg.id)
        setDbRecords((prev) => ({
          ...prev,
          allergies: (prev.allergies || []).filter((item) => item.id !== alg.id),
        }))
      } catch {
        // keep safe
      }
    } else {
      setCustomAllergies((prev) => prev.filter((item) => item.id !== alg.id))
    }
  }

  const handleAddPrescription = async (e) => {
    e.preventDefault()
    if (!newRx.medication.trim()) return
    setSavingAction(true)
    try {
      const storedId = await ensureStoredPatientId()
      if (storedId) {
        const created = await clinicApi.createPatientPrescription(tenant, storedId, {
          medication: newRx.medication.trim(),
          dosage: newRx.dosage.trim() || 'Once daily as directed',
          refills_left: Number(newRx.refills_left) || 0,
        })
        setDbRecords((prev) => ({
          ...prev,
          prescriptions: [
            { ...created, issuedAt: created.issued_at, refillsLeft: created.refills_left },
            ...(prev.prescriptions || baseProfile.prescriptions),
          ],
        }))
      }
    } catch {
      // ignore fallback in mock tests
    } finally {
      setSavingAction(false)
      setNewRx({ medication: '', dosage: '', refills_left: 1 })
      setShowRxModal(false)
    }
  }

  const handleSaveProfile = async (e) => {
    e.preventDefault()
    setSavingAction(true)
    try {
      const storedId = await ensureStoredPatientId()
      if (storedId) {
        const updated = await clinicApi.updatePatient(tenant, storedId, editProfile)
        onPatientUpdated?.({ ...patient, ...updated, source: 'directory' })
      }
      setShowEditProfile(false)
    } catch {
      setShowEditProfile(false)
    } finally {
      setSavingAction(false)
    }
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

        <div className="flex flex-wrap items-center gap-2">
          {canManagePatient && (
            <button
              type="button"
              onClick={() => setShowEditProfile(true)}
              className="inline-flex items-center gap-1.5 rounded-xl border border-[#E6E7EB] bg-white px-3.5 py-2 text-xs font-semibold text-[#171923] hover:bg-[#F5F5F0]"
            >
              <Edit3 className="h-3.5 w-3.5 text-[#304BFF]" />
              Edit Demographics
            </button>
          )}
          {canViewClinicalRecords && canWriteClinicalRecords && (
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
          )}
          {canCreateAppointment && (
            <button
              type="button"
              onClick={() => onBookForPatient?.(patient)}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 text-xs font-semibold text-white shadow-sm"
            >
              <CalendarPlus className="h-3.5 w-3.5" />
              Book Appointment
            </button>
          )}
        </div>
      </div>

      {/* Patient Hero Header */}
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
                {canViewClinicalRecords && verifiedAllergies.length > 0 && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-rose-50 border border-rose-200 px-2.5 py-0.5 text-[11px] font-semibold text-rose-700">
                    <AlertTriangle className="h-3 w-3" />
                    {verifiedAllergies.length} Verified Allergies
                  </span>
                )}
              </div>
              <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[#707582]">
                <span>{patient.phone || 'No phone on file'}</span>
                {patient.email && <span>• {patient.email}</span>}
                <span>• {patient.gender || baseProfile.gender}</span>
                <span>• DOB {patient.dob || baseProfile.dob}</span>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-3 gap-3 sm:gap-4 rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0] p-3.5">
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">Blood Type</div>
              <div className="mt-0.5 flex items-center gap-1 text-sm font-bold text-[#171923]">
                <Droplets className="h-3.5 w-3.5 text-rose-500" />
                {patient.blood_type || baseProfile.bloodType}
              </div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">Total Visits</div>
              <div className="mt-0.5 text-sm font-bold text-[#171923] tabular-nums">
                {patient.appointment_count || visits.length}
              </div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#707582]">Coverage</div>
              <div className="mt-0.5 truncate text-xs font-bold text-[#304BFF] max-w-[120px]">
                {patient.insurance || baseProfile.insurance}
              </div>
            </div>
          </div>
        </div>

        {/* Sub-navigation Tabs */}
        <div className="mt-6 flex flex-wrap gap-1.5 border-t border-[#E6E7EB] pt-4">
          {visibleTabs.map((tab) => {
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
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-[#171923]">Demographics &amp; Contact</h3>
              {canManagePatient && (
                <button
                  type="button"
                  onClick={() => setShowEditProfile(true)}
                  className="text-xs font-semibold text-[#304BFF] hover:underline"
                >
                  Edit
                </button>
              )}
            </div>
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
                <dd className="font-semibold text-[#171923] mt-0.5">{patient.gender || baseProfile.gender}</dd>
              </div>
              <div>
                <dt className="text-[#707582]">Insurance Plan</dt>
                <dd className="font-semibold text-[#304BFF] mt-0.5">{patient.insurance || baseProfile.insurance}</dd>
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

      {canViewClinicalRecords && activeTab === 'allergies' && (
        <div className="space-y-6">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="text-base font-bold text-[#171923]">Allergies &amp; Adverse Reactions</h3>
              <p className="text-xs text-[#707582]">
                Clinician-verified alerts vs unverified patient-reported sensitivities
              </p>
            </div>
            {canWriteClinicalRecords && (
              <button
                type="button"
                onClick={() => setShowAllergyModal(true)}
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3.5 py-2 text-xs font-semibold text-white"
              >
                <Plus className="h-3.5 w-3.5" />
                Log Allergy / Reaction
              </button>
            )}
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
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
                    <div className="flex items-center gap-2">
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
                      {canWriteClinicalRecords && typeof alg.id === 'number' && (
                        <button
                          type="button"
                          onClick={() => handleDeleteAllergy(alg)}
                          className="text-[#707582] hover:text-rose-600"
                          title="Delete allergy"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>
                  </div>
                  <p className="text-xs text-[#707582]">Reaction: {alg.reaction}</p>
                  <div className="flex items-center justify-between text-[11px] text-[#707582] pt-1">
                    <span>{alg.documentedBy} • {alg.recordedAt}</span>
                    {canWriteClinicalRecords && (
                      <button
                        type="button"
                        onClick={() => handleToggleVerifyAllergy(alg, false)}
                        className="font-semibold text-[#304BFF] hover:underline"
                      >
                        Mark unverified
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>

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
                      {canWriteClinicalRecords && (
                        <button
                          type="button"
                          onClick={() => handleToggleVerifyAllergy(alg, true)}
                          className="font-semibold text-emerald-700 hover:underline"
                        >
                          Verify clinically →
                        </button>
                      )}
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {canViewClinicalRecords && activeTab === 'prescriptions' && (
        <div className="space-y-4">
          <div className="flex items-center justify-between">
            <h3 className="text-base font-bold text-[#171923]">Active Prescriptions</h3>
            {canWritePrescriptions && (
              <button
                type="button"
                onClick={() => setShowRxModal(true)}
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3.5 py-2 text-xs font-semibold text-white"
              >
                <Plus className="h-3.5 w-3.5" />
                Add Prescription
              </button>
            )}
          </div>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {prescriptions.map((rx) => (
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
            <h3 className="text-sm font-bold text-[#171923]">Clinical Visit Notes &amp; Vitals</h3>
            <span className="text-xs font-medium text-[#707582]">Role-Protected Chart</span>
          </div>
          {!canViewClinicalRecords ? (
            <div className="rounded-xl border border-amber-200 bg-amber-50 p-4 text-xs text-amber-800">
              You need appointment viewing permission to access clinical visit notes.
            </div>
          ) : visits.length === 0 ? (
            <p className="text-xs text-[#707582] py-4">No clinical visit encounters recorded yet.</p>
          ) : (
            <div className="space-y-3">
              {visits.map((v) => (
                <div
                  key={v.id}
                  className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/60 p-4 space-y-2"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-sm font-bold text-[#171923]">
                      <Stethoscope className="h-4 w-4 text-[#304BFF]" />
                      {v.doctor} • {v.date} {v.time}
                    </div>
                    {v.status && <AppointmentStatusBadge status={v.status} size="xs" />}
                  </div>
                  <div className="flex flex-wrap gap-2 text-[11px] font-semibold text-[#171923]">
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">BP: {v.vitals?.bp || v.bp}</span>
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">HR: {v.vitals?.hr || v.hr}</span>
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">Temp: {v.vitals?.temp || v.temp}</span>
                    <span className="rounded-lg bg-white border border-[#E6E7EB] px-2.5 py-1">SpO₂: {v.vitals?.spo2 || v.spo2}</span>
                  </div>
                  <p className="text-xs text-[#707582] leading-relaxed">{v.clinicalNote || v.clinical_note}</p>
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
                disabled={savingAction}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0]"
              >
                Save Allergy
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Add Prescription Modal */}
      {showRxModal && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4">
          <form
            onSubmit={handleAddPrescription}
            className="w-full max-w-md rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <h3 className="text-lg font-bold text-[#171923]">Add Prescription</h3>
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Medication Name</label>
                <input
                  required
                  value={newRx.medication}
                  onChange={(e) => setNewRx({ ...newRx, medication: e.target.value })}
                  placeholder="e.g. Amoxicillin 500mg"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Dosage &amp; Instructions</label>
                <input
                  required
                  value={newRx.dosage}
                  onChange={(e) => setNewRx({ ...newRx, dosage: e.target.value })}
                  placeholder="1 capsule every 8 hours for 7 days"
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Refills Remaining</label>
                <input
                  type="number"
                  min={0}
                  value={newRx.refills_left}
                  onChange={(e) => setNewRx({ ...newRx, refills_left: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowRxModal(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={savingAction}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0]"
              >
                Save Prescription
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Edit Demographics Modal */}
      {showEditProfile && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-[#171923]/45 p-4">
          <form
            onSubmit={handleSaveProfile}
            className="w-full max-w-md rounded-2xl border border-[#E6E7EB] bg-white p-6 shadow-elevated space-y-4"
          >
            <h3 className="text-lg font-bold text-[#171923]">Edit Patient Demographics</h3>
            <div className="space-y-3">
              <div>
                <label className="block text-xs font-semibold text-[#171923] mb-1">Full Name</label>
                <input
                  required
                  value={editProfile.name}
                  onChange={(e) => setEditProfile({ ...editProfile, name: e.target.value })}
                  className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Phone</label>
                  <input
                    required
                    value={editProfile.phone}
                    onChange={(e) => setEditProfile({ ...editProfile, phone: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Email</label>
                  <input
                    type="email"
                    value={editProfile.email}
                    onChange={(e) => setEditProfile({ ...editProfile, email: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Gender</label>
                  <select
                    value={editProfile.gender}
                    onChange={(e) => setEditProfile({ ...editProfile, gender: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] bg-white px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  >
                    <option value="Female">Female</option>
                    <option value="Male">Male</option>
                    <option value="Other">Other</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Blood Type</label>
                  <input
                    value={editProfile.blood_type}
                    onChange={(e) => setEditProfile({ ...editProfile, blood_type: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">DOB</label>
                  <input
                    type="date"
                    value={editProfile.dob}
                    onChange={(e) => setEditProfile({ ...editProfile, dob: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-semibold text-[#171923] mb-1">Insurance</label>
                  <input
                    value={editProfile.insurance}
                    onChange={(e) => setEditProfile({ ...editProfile, insurance: e.target.value })}
                    className="w-full rounded-xl border border-[#E6E7EB] px-3 py-2 text-sm focus:border-[#304BFF] focus:outline-none"
                  />
                </div>
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowEditProfile(false)}
                className="rounded-xl border border-[#E6E7EB] px-4 py-2 text-xs font-semibold text-[#171923]"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={savingAction}
                className="rounded-xl bg-[#304BFF] px-4 py-2 text-xs font-semibold text-white hover:bg-[#243CE0]"
              >
                Update Patient
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
