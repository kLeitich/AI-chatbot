export const SPECIALTY_OPTIONS = [
  'General Practice',
  'Cardiology',
  'Pediatrics',
  'Dermatology',
  'Obstetrics & Gynecology',
  'Orthopedics',
  'Neurology',
  'ENT (Otolaryngology)',
  'Ophthalmology',
  'Psychiatry',
  'Dentistry',
  'Urology',
  'Gastroenterology',
  'Endocrinology',
  'Pulmonology',
  'Physiotherapy',
  'Radiology',
]

export const SUGGESTED_VISIT_REASONS = [
  'General Consultation',
  'Follow-up Visit',
  'Routine Checkup',
  'Lab Results Review',
  'Prescription Refill',
  'Vaccination / Immunization',
  'Antenatal / Maternity Care',
  'Pediatrics Consultation',
  'Dental Checkup',
  'Dental Cleaning / Scaling',
  'Cardiology Consultation',
  'Dermatology / Skin Review',
  'Eye / Vision Exam',
  'ENT Consultation',
  'Physiotherapy Session',
  'Diagnostic / Ultrasound Scan',
  'Minor Procedure / Dressing',
  'Annual Health Screening',
  'Travel Medicine / Clearance',
  'Mental Health / Counseling',
]

export const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']

export const PROVIDER_TYPES = [
  { value: 'clinic', label: 'Outpatient Clinic' },
  { value: 'hospital', label: 'Hospital' },
  { value: 'medical_center', label: 'Medical Center' },
  { value: 'specialist_practice', label: 'Specialist Practice' },
  { value: 'dental', label: 'Dental Clinic' },
  { value: 'diagnostic_lab', label: 'Diagnostic Lab' },
]

export const TIMEZONE_OPTIONS = [
  'Africa/Nairobi',
  'Africa/Kampala',
  'Africa/Dar_es_Salaam',
  'Africa/Kigali',
  'Africa/Lagos',
  'Africa/Johannesburg',
  'Europe/London',
  'America/New_York',
  'UTC',
]

export const INITIAL_DOCTOR_FORM = {
  name: '',
  specialty: '',
  bio: '',
  work_days: 'Mon,Tue,Wed,Thu,Fri',
  work_start: '09:00',
  work_end: '17:00',
  slot_minutes: 30,
  consultation_fee: 0,
  branch_id: '',
  branch_name: '',
  google_calendar_id: '',
}

export function parseWorkDaysSet(workDaysStr) {
  return new Set(
    String(workDaysStr || '')
      .split(',')
      .map((d) => d.trim())
      .filter(Boolean)
  )
}

export function toggleWorkDayInString(workDaysStr, day) {
  const next = parseWorkDaysSet(workDaysStr)
  if (next.has(day)) {
    next.delete(day)
  } else {
    next.add(day)
  }
  return WEEKDAYS.filter((d) => next.has(d)).join(',')
}
