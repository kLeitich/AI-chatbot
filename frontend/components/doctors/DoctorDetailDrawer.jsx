"use client"

import { Calendar, Clock, DollarSign, MapPin, Stethoscope, X } from 'lucide-react'

export default function DoctorDetailDrawer({ doctor, appointments = [], onClose, onBookWithDoctor }) {
  if (!doctor) return null

  const doctorAppts = appointments.filter((a) => a.doctor === doctor.name).slice(0, 5)

  return (
    <div className="fixed inset-0 z-50 flex justify-end" role="dialog" aria-modal="true" aria-label="Doctor schedule details">
      <div className="fixed inset-0 bg-[#171923]/35 backdrop-blur-xs" onClick={onClose} />

      <div className="relative z-10 flex h-full w-full max-w-md flex-col bg-white border-l border-[#E6E7EB] shadow-elevated">
        <div className="flex items-start justify-between border-b border-[#E6E7EB] p-5 sm:p-6">
          <div className="flex items-center gap-3">
            <div className="flex h-12 w-12 items-center justify-center rounded-2xl bg-[#304BFF] text-white font-bold">
              <Stethoscope className="h-6 w-6" />
            </div>
            <div>
              <h2 className="text-lg font-bold text-[#171923]">{doctor.name}</h2>
              <p className="text-xs font-medium text-[#304BFF]">{doctor.specialty || 'General Physician'}</p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-[#707582] hover:bg-[#F5F5F0]"
            aria-label="Close doctor drawer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-5 sm:p-6 space-y-5">
          {doctor.bio && (
            <p className="rounded-xl bg-[#F5F5F0] p-3.5 text-xs text-[#171923] leading-relaxed">
              {doctor.bio}
            </p>
          )}

          <div className="grid grid-cols-2 gap-3 text-xs">
            <div className="rounded-xl border border-[#E6E7EB] p-3">
              <div className="flex items-center gap-1.5 text-[#707582] mb-1">
                <Clock className="h-3.5 w-3.5 text-[#304BFF]" /> Hours
              </div>
              <div className="font-bold text-[#171923]">
                {doctor.work_start || '09:00'} – {doctor.work_end || '17:00'}
              </div>
            </div>
            <div className="rounded-xl border border-[#E6E7EB] p-3">
              <div className="flex items-center gap-1.5 text-[#707582] mb-1">
                <Calendar className="h-3.5 w-3.5 text-[#304BFF]" /> Slot Length
              </div>
              <div className="font-bold text-[#171923]">{doctor.slot_minutes || 30} min</div>
            </div>
            <div className="rounded-xl border border-[#E6E7EB] p-3">
              <div className="flex items-center gap-1.5 text-[#707582] mb-1">
                <MapPin className="h-3.5 w-3.5 text-[#304BFF]" /> Clinic Branch
              </div>
              <div className="font-bold text-[#171923]">{doctor.branch_name || 'Main Clinic'}</div>
            </div>
            <div className="rounded-xl border border-[#E6E7EB] p-3">
              <div className="flex items-center gap-1.5 text-[#707582] mb-1">
                <DollarSign className="h-3.5 w-3.5 text-[#304BFF]" /> Fee
              </div>
              <div className="font-bold text-[#171923]">
                {doctor.consultation_fee ? `KES ${doctor.consultation_fee}` : 'Standard'}
              </div>
            </div>
          </div>

          <div>
            <div className="text-xs font-bold text-[#171923] mb-2">Working Days</div>
            <div className="flex flex-wrap gap-1.5">
              {(doctor.work_days || 'Mon,Tue,Wed,Thu,Fri').split(',').map((day) => (
                <span
                  key={day}
                  className="rounded-lg bg-[#EEF1FF] px-2.5 py-1 text-xs font-semibold text-[#304BFF]"
                >
                  {day.trim()}
                </span>
              ))}
            </div>
          </div>

          {/* Monthly Availability Dot Grid (Image 4 #6 inspired) */}
          <div className="rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0] p-4 space-y-2.5">
            <div className="flex items-center justify-between text-xs">
              <span className="font-bold text-[#171923]">Monthly Availability Matrix</span>
              <span className="text-[11px] font-semibold text-emerald-700">Open Slots</span>
            </div>
            <div className="grid grid-cols-7 gap-2 text-center text-[10px] font-bold text-[#707582]">
              {['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'].map((d) => (
                <div key={d}>{d}</div>
              ))}
            </div>
            <div className="grid grid-cols-7 gap-2">
              {Array.from({ length: 28 }, (_, idx) => {
                const weekdayNames = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']
                const dayName = weekdayNames[idx % 7]
                const workDaysStr = doctor.work_days || 'Mon,Tue,Wed,Thu,Fri'
                const available = workDaysStr.toLowerCase().includes(dayName.toLowerCase())
                return (
                  <div
                    key={idx}
                    title={`${dayName} — ${available ? 'Available' : 'Off Duty'}`}
                    className={`h-6 rounded-lg flex items-center justify-center text-[10px] font-bold ${
                      available
                        ? 'bg-white border border-[#BECBFF] text-[#304BFF]'
                        : 'bg-[#E6E7EB]/60 text-[#707582]/60'
                    }`}
                  >
                    <span
                      className={`h-2 w-2 rounded-full ${
                        available ? 'bg-[#304BFF]' : 'bg-[#707582]/40'
                      }`}
                    />
                  </div>
                )
              })}
            </div>
          </div>

          <div>
            <div className="text-xs font-bold text-[#171923] mb-2">Upcoming Schedule ({doctorAppts.length})</div>
            {doctorAppts.length === 0 ? (
              <p className="text-xs text-[#707582]">No upcoming appointments currently booked.</p>
            ) : (
              <div className="space-y-2">
                {doctorAppts.map((ap) => (
                  <div
                    key={ap.id}
                    className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/70 px-3 py-2 flex items-center justify-between text-xs"
                  >
                    <span className="font-semibold text-[#171923]">{ap.patient_name}</span>
                    <span className="font-bold text-[#304BFF] tabular-nums">
                      {ap.date} {ap.time}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>

        {onBookWithDoctor && (
          <div className="border-t border-[#E6E7EB] bg-[#F5F5F0] p-4">
            <button
              type="button"
              onClick={() => onBookWithDoctor(doctor)}
              className="w-full rounded-xl bg-[#304BFF] hover:bg-[#243CE0] py-2.5 text-xs font-semibold text-white shadow-sm"
            >
              Book with {doctor.name}
            </button>
          </div>
        )}
      </div>
    </div>
  )
}
