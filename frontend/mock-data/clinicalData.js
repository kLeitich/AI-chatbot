export const APPOINTMENT_STATUSES = [
  {
    key: 'pending',
    label: 'Pending',
    badgeClass: 'bg-amber-50 text-amber-800 border-amber-200',
    dotClass: 'bg-amber-500',
    chartColor: '#F59E0B',
  },
  {
    key: 'confirmed',
    label: 'Confirmed',
    badgeClass: 'bg-[#EEF1FF] text-[#304BFF] border-[#BECBFF]',
    dotClass: 'bg-[#304BFF]',
    chartColor: '#304BFF',
  },
  {
    key: 'checked_in',
    label: 'Checked In',
    badgeClass: 'bg-cyan-50 text-cyan-800 border-cyan-200',
    dotClass: 'bg-cyan-500',
    chartColor: '#06B6D4',
  },
  {
    key: 'in_progress',
    label: 'In Progress',
    badgeClass: 'bg-indigo-50 text-indigo-800 border-indigo-200',
    dotClass: 'bg-indigo-600',
    chartColor: '#4F46E5',
  },
  {
    key: 'completed',
    label: 'Completed',
    badgeClass: 'bg-emerald-50 text-emerald-800 border-emerald-200',
    dotClass: 'bg-emerald-500',
    chartColor: '#10B981',
  },
  {
    key: 'cancelled',
    label: 'Cancelled',
    badgeClass: 'bg-rose-50 text-rose-700 border-rose-200',
    dotClass: 'bg-rose-500',
    chartColor: '#F43F5E',
  },
  {
    key: 'no_show',
    label: 'No Show',
    badgeClass: 'bg-slate-100 text-[#707582] border-[#E6E7EB]',
    dotClass: 'bg-[#707582]',
    chartColor: '#707582',
  },
]

export function getStatusMeta(status) {
  const normalized = String(status || 'pending').toLowerCase().trim()
  return (
    APPOINTMENT_STATUSES.find((s) => s.key === normalized) || {
      key: normalized,
      label: normalized.replace(/_/g, ' '),
      badgeClass: 'bg-slate-100 text-[#171923] border-[#E6E7EB]',
      dotClass: 'bg-[#707582]',
      chartColor: '#707582',
    }
  )
}

const DEMO_GENDERS = ['Female', 'Male', 'Female', 'Female', 'Male']
const DEMO_BLOOD_TYPES = ['O+', 'A+', 'B+', 'AB+', 'O-']
const DEMO_INSURANCE = ['SHA / NHIF Gold', 'AAR Health Premier', 'Jubilee Afya', 'Self-Pay']

export function buildPatientClinicalProfile(patient, allAppointments = []) {
  const seed = Number(patient?.id || 1)
  const patientAppts = allAppointments.filter((a) => {
    const apptPhone = a.patient_phone || a.phone
    if (patient?.phone && apptPhone && apptPhone === patient.phone) return true
    return (a.patient_name || '').toLowerCase() === (patient?.name || '').toLowerCase()
  })

  const allergiesSeed = [
    {
      id: `alg-${seed}-1`,
      allergen: 'Penicillin V',
      reaction: 'Urticaria / Generalized Rash',
      severity: 'High',
      verified: true,
      documentedBy: 'Dr. Elena Rostova',
      recordedAt: '2026-09-14',
    },
    {
      id: `alg-${seed}-2`,
      allergen: 'Dust Mites (Dermatophagoides)',
      reaction: 'Seasonal Allergic Rhinitis',
      severity: 'Moderate',
      verified: true,
      documentedBy: 'Dr. Marcus Vance',
      recordedAt: '2026-10-08',
    },
    {
      id: `alg-${seed}-3`,
      allergen: 'Ibuprofen (NSAID)',
      reaction: 'Mild Gastric Irritation (Patient-reported)',
      severity: 'Low',
      verified: false,
      documentedBy: 'Self-reported at intake',
      recordedAt: '2026-11-19',
    },
  ]

  const timelineMonths = [
    {
      month: 'Oct',
      year: '2026',
      highlightMetric: {
        label: 'Fasting Glucose',
        value: '96 mg/dL',
        delta: '-4 mg/dL',
        points: [108, 104, 102, 99, 98, 96],
      },
      events: [
        {
          id: `hist-${seed}-oct-1`,
          date: 'Oct 18',
          type: 'Lab Panel',
          title: 'Comprehensive Metabolic & Lipid Panel',
          summary: 'HbA1c 5.4%, LDL 98 mg/dL, within target clinical reference ranges.',
          clinician: 'Pathology Lab',
        },
        {
          id: `hist-${seed}-oct-2`,
          date: 'Oct 24',
          type: 'Symptom Check',
          title: 'Morning Fatigue Follow-up',
          summary: 'Resolved after vitamin D supplementation and sleep hygiene plan.',
          clinician: 'Primary Care',
        },
      ],
    },
    {
      month: 'Nov',
      year: '2026',
      highlightMetric: {
        label: 'Blood Pressure (Avg)',
        value: '118/76 mmHg',
        delta: 'Optimal',
        points: [126, 124, 122, 120, 119, 118],
      },
      events: [
        {
          id: `hist-${seed}-nov-1`,
          date: 'Nov 09',
          type: 'Procedure',
          title: '12-Lead Resting ECG',
          summary: 'Normal sinus rhythm at 68 bpm; no acute ST-T wave changes observed.',
          clinician: 'Cardiology Suite',
        },
        {
          id: `hist-${seed}-nov-2`,
          date: 'Nov 22',
          type: 'Immunization',
          title: 'Seasonal Influenza Quadrivalent',
          summary: 'Administered left deltoid; no adverse reaction during 15m observation.',
          clinician: 'Nurse Triage',
        },
      ],
    },
    {
      month: 'Dec',
      year: '2026',
      highlightMetric: {
        label: 'Resting Heart Rate',
        value: '67 bpm',
        delta: '-3 bpm',
        points: [74, 72, 70, 69, 68, 67],
      },
      events: [
        {
          id: `hist-${seed}-dec-1`,
          date: 'Dec 02',
          type: 'AI Intake Triage',
          title: 'WhatsApp Pre-Visit Check-in Completed',
          summary: 'Confirmed medication adherence and updated allergy history prior to visit.',
          clinician: 'Booka AI Assistant',
        },
      ],
    },
  ]

  const prescriptions = [
    {
      id: `rx-${seed}-1`,
      medication: 'Cholecalciferol (Vitamin D3)',
      dosage: '2,000 IU once daily with meals',
      prescriber: patient?.last_doctor || 'Dr. Sarah Jenkins',
      issuedAt: '2026-10-24',
      refillsLeft: 2,
      status: 'Active',
    },
    {
      id: `rx-${seed}-2`,
      medication: 'Cetirizine Hydrochloride',
      dosage: '10 mg at bedtime as needed',
      prescriber: 'Dr. Marcus Vance',
      issuedAt: '2026-11-11',
      refillsLeft: 1,
      status: 'Active',
    },
  ]

  const visits = patientAppts.map((a, idx) => ({
    id: a.id || `v-${seed}-${idx}`,
    date: a.date,
    time: a.time,
    doctor: a.doctor || 'Clinic Physician',
    reason: a.reason || 'General Consultation',
    status: a.status,
    branch: a.branch_name || 'Main Clinic',
    vitals: {
      bp: idx % 2 === 0 ? '118/76 mmHg' : '122/78 mmHg',
      hr: idx % 2 === 0 ? '68 bpm' : '72 bpm',
      temp: '36.7 °C',
      spo2: '99%',
    },
    clinicalNote:
      a.status === 'completed'
        ? 'Patient examined in good general condition. Vitals stable; follow-up care plan and preventive guidance discussed.'
        : 'Pre-visit check-in scheduled. Verify allergy list and medication reconciliation upon arrival.',
  }))

  return {
    patientCode: `BK-${String(1040 + (seed % 8900))}`,
    gender: patient?.gender || DEMO_GENDERS[seed % DEMO_GENDERS.length],
    dob: patient?.dob || `${1982 + (seed % 18)}-0${(seed % 8) + 1}-14`,
    bloodType: DEMO_BLOOD_TYPES[seed % DEMO_BLOOD_TYPES.length],
    insurance: DEMO_INSURANCE[seed % DEMO_INSURANCE.length],
    allergies: allergiesSeed,
    timelineMonths,
    prescriptions,
    visits,
    prepChecklist: [
      { id: 'prep-1', label: 'Fast for 8 hours before lab blood draw', done: true },
      { id: 'prep-2', label: 'Bring current prescription bottles or photo', done: true },
      { id: 'prep-3', label: 'Confirm insurance card & photo ID at reception', done: false },
    ],
  }
}

export function buildDemoPatientsFromAppointments(appointments = []) {
  if (appointments.length > 0) {
    const map = new Map()
    appointments.forEach((a, index) => {
      const apptPhone = a.patient_phone || a.phone
      const apptEmail = a.patient_email || a.email
      const key = apptPhone || a.patient_name || `walkin-${index}`
      if (!map.has(key)) {
        map.set(key, {
          id: index + 1,
          name: a.patient_name || 'Walk-in Patient',
          phone: apptPhone || '+254 700 000 000',
          email: apptEmail || '',
          gender: DEMO_GENDERS[index % DEMO_GENDERS.length],
          created_at: a.created_at || new Date().toISOString(),
          last_visit: a.date,
          last_doctor: a.doctor,
          appointment_count: 1,
          source: 'appointments',
        })
      } else {
        const current = map.get(key)
        current.appointment_count += 1
        if (a.date && (!current.last_visit || a.date > current.last_visit)) {
          current.last_visit = a.date
          current.last_doctor = a.doctor
        }
      }
    })
    return Array.from(map.values())
  }

  return [
    {
      id: 101,
      name: 'Amara Okafor',
      phone: '+254 712 483 910',
      email: 'amara.okafor@example.com',
      gender: 'Female',
      created_at: '2026-08-12T09:15:00Z',
      last_visit: '2026-11-28',
      last_doctor: 'Dr. Sarah Jenkins',
      appointment_count: 4,
      source: 'demo',
    },
    {
      id: 102,
      name: 'David Kamau',
      phone: '+254 722 891 340',
      email: 'd.kamau@example.com',
      gender: 'Male',
      created_at: '2026-09-04T11:30:00Z',
      last_visit: '2026-11-30',
      last_doctor: 'Dr. Marcus Vance',
      appointment_count: 2,
      source: 'demo',
    },
    {
      id: 103,
      name: 'Wanjiku Njoroge',
      phone: '+254 733 514 228',
      email: 'wanjiku.n@example.com',
      gender: 'Female',
      created_at: '2026-10-15T14:20:00Z',
      last_visit: '2026-12-01',
      last_doctor: 'Dr. Elena Rostova',
      appointment_count: 3,
      source: 'demo',
    },
  ]
}

export const DEMO_CONVERSATIONS = [
  {
    session_id: 'wa-demo-1001',
    patient_name: 'Amara Okafor',
    patient_phone: '+254 712 483 910',
    current_intent: 'Book Cardiology Follow-up',
    selected_branch_name: 'Westlands Medical Center',
    selected_doctor_name: 'Dr. Marcus Vance',
    selected_date: '2026-12-04',
    selected_time: '10:30',
    selected_reason: 'Annual Heart & BP Review',
    workflow_state: 'awaiting_slot_confirmation',
    awaiting_confirmation: true,
    ai_enabled: true,
    human_handover: false,
    unread_count: 1,
    channel: 'WhatsApp',
    updated_at: new Date(Date.now() - 4 * 60 * 1000).toISOString(),
    last_user_message: 'Yes, 10:30 AM tomorrow works well. Can I get an SMS reminder too?',
    last_ai_message: 'I have held 10:30 AM with Dr. Marcus Vance at Westlands Medical Center. Reply CONFIRM to finalize your booking.',
    messages: [
      { id: 'm1', sender: 'patient', text: 'Hi, I need to schedule a blood pressure check with Dr. Vance this week.', time: '09:12' },
      { id: 'm2', sender: 'ai', text: 'Hello Amara! Dr. Marcus Vance has openings tomorrow at 10:30 AM and 02:00 PM at Westlands Medical Center. Which time fits best?', time: '09:12' },
      { id: 'm3', sender: 'patient', text: 'Yes, 10:30 AM tomorrow works well. Can I get an SMS reminder too?', time: '09:14' },
      { id: 'm4', sender: 'ai', text: 'I have held 10:30 AM with Dr. Marcus Vance at Westlands Medical Center. Reply CONFIRM to finalize your booking.', time: '09:14' },
    ],
  },
  {
    session_id: 'wa-demo-1002',
    patient_name: 'David Kamau',
    patient_phone: '+254 722 891 340',
    current_intent: 'Urgent Paediatric Advice',
    selected_branch_name: 'Main Hospital',
    selected_doctor_name: 'Dr. Sarah Jenkins',
    selected_date: '2026-12-03',
    selected_time: '14:00',
    selected_reason: 'Persistent Fever > 38.5°C',
    workflow_state: 'human_handover',
    awaiting_confirmation: false,
    ai_enabled: false,
    human_handover: true,
    handover_reason: 'Patient requested clinical triage nurse for fever guidance',
    unread_count: 2,
    channel: 'WhatsApp',
    updated_at: new Date(Date.now() - 12 * 60 * 1000).toISOString(),
    last_user_message: 'My son still has a fever after paracetamol. Should we come in earlier than 2 PM?',
    last_ai_message: 'I am connecting you directly with our triage desk right now so a nurse can advise immediately.',
    messages: [
      { id: 'm1', sender: 'patient', text: 'My son still has a fever after paracetamol. Should we come in earlier than 2 PM?', time: '09:04' },
      { id: 'm2', sender: 'ai', text: 'I am connecting you directly with our triage desk right now so a nurse can advise immediately.', time: '09:05' },
    ],
  },
  {
    session_id: 'wa-demo-1003',
    patient_name: 'Wanjiku Njoroge',
    patient_phone: '+254 733 514 228',
    current_intent: 'Appointment Confirmed',
    selected_branch_name: 'Kilimani Annex',
    selected_doctor_name: 'Dr. Elena Rostova',
    selected_date: '2026-12-03',
    selected_time: '11:30',
    selected_reason: 'Dermatology Consultation',
    workflow_state: 'confirmed',
    awaiting_confirmation: false,
    ai_enabled: true,
    human_handover: false,
    unread_count: 0,
    channel: 'WhatsApp',
    updated_at: new Date(Date.now() - 48 * 60 * 1000).toISOString(),
    last_user_message: 'Confirmed, thank you!',
    last_ai_message: 'Your appointment with Dr. Elena Rostova today at 11:30 AM is confirmed. See you soon!',
    messages: [
      { id: 'm1', sender: 'ai', text: 'Your appointment with Dr. Elena Rostova today at 11:30 AM is confirmed. See you soon!', time: '08:20' },
      { id: 'm2', sender: 'patient', text: 'Confirmed, thank you!', time: '08:21' },
    ],
  },
]

export const QUICK_SLOTS = ['09:00', '09:30', '10:30', '11:00', '14:00', '15:30', '16:30']
