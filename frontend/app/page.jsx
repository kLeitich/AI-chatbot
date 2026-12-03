import Link from 'next/link'
import {
  Activity,
  ArrowRight,
  BarChart3,
  CalendarDays,
  CheckCircle2,
  MessageSquareText,
  ShieldCheck,
  Sparkles,
  Stethoscope,
} from 'lucide-react'

export default function Page() {
  return (
    <div className="min-h-screen bg-[#F5F5F0] text-[#171923]">
      {/* Top Navigation */}
      <header className="sticky top-0 z-30 border-b border-[#E6E7EB] bg-white/90 backdrop-blur">
        <div className="max-w-6xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <div className="relative flex h-9 w-9 items-center justify-center rounded-xl bg-[#304BFF] text-white shadow-sm">
              <Activity className="h-5 w-5" />
              <span className="absolute -right-1 -top-1 flex h-3.5 w-3.5 items-center justify-center rounded-full bg-[#D6FF3D] text-[#171923] ring-2 ring-white">
                <Sparkles className="h-2 w-2" />
              </span>
            </div>
            <div className="flex items-center gap-2">
              <span className="text-xl font-bold tracking-tight text-[#171923]">Booka</span>
              <span className="hidden sm:inline-block rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[11px] font-bold text-[#171923]">
                AI Clinic OS
              </span>
            </div>
          </div>

          <nav className="flex items-center gap-2.5 sm:gap-3">
            <Link
              href="/t/default"
              className="hidden sm:inline-flex text-xs font-semibold text-[#171923] hover:text-[#304BFF] px-3 py-2 rounded-xl hover:bg-[#F5F5F0] transition"
            >
              Demo Chatbot
            </Link>
            <Link
              href="/login"
              className="text-xs sm:text-sm font-semibold text-[#171923] hover:text-[#304BFF] px-3.5 py-2 rounded-xl border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] transition"
            >
              Login
            </Link>
            <Link
              href="/signup"
              className="text-xs sm:text-sm font-semibold text-white bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2 rounded-xl shadow-sm transition"
            >
              Create an Account
            </Link>
          </nav>
        </div>
      </header>

      {/* Hero Split */}
      <section className="pt-14 pb-16 px-4 sm:px-6 max-w-6xl mx-auto">
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-10 items-center">
          <div className="lg:col-span-6 space-y-6">
            <div className="inline-flex items-center gap-2 rounded-full bg-[#D6FF3D] px-3.5 py-1 text-xs font-bold text-[#171923]">
              <Sparkles className="h-3.5 w-3.5" />
              AI-Powered Multi-Clinic Appointment Platform
            </div>

            <h1 className="text-4xl sm:text-5xl font-extrabold tracking-tight text-[#171923] leading-[1.12]">
              Smarter Clinic Scheduling, Powered by{' '}
              <span className="text-[#304BFF]">WhatsApp AI</span>
            </h1>

            <p className="text-base sm:text-lg text-[#707582] leading-relaxed">
              Manage appointments, Patient 360 medical records, multi-doctor schedules, and automated
              24/7 WhatsApp booking workflows from one Cobalt-sharp command center.
            </p>

            <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-3 pt-1">
              <Link
                href="/signup"
                className="inline-flex items-center justify-center gap-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-6 py-3.5 text-sm font-semibold text-white shadow-sm transition"
              >
                <span>Create an Account</span>
                <ArrowRight className="h-4 w-4" />
              </Link>
              <Link
                href="/t/default"
                className="inline-flex items-center justify-center gap-2 rounded-xl border border-[#E6E7EB] bg-white hover:bg-[#EEF1FF] hover:border-[#BECBFF] px-6 py-3.5 text-sm font-semibold text-[#171923] transition"
              >
                <MessageSquareText className="h-4 w-4 text-[#304BFF]" />
                <span>Try Demo Chatbot</span>
              </Link>
            </div>

            <p className="text-xs text-[#707582]">
              Already registered?{' '}
              <Link href="/login" className="text-[#304BFF] font-semibold hover:underline">
                Sign in to your clinic workspace
              </Link>
            </p>
          </div>

          {/* Mini Workspace Preview Card borrowing from Image 3 & 4 */}
          <div className="lg:col-span-6">
            <div className="rounded-3xl border border-[#E6E7EB] bg-[#142157] p-4 sm:p-5 shadow-elevated text-white">
              <div className="flex items-center justify-between border-b border-white/15 pb-3 mb-4">
                <div className="flex items-center gap-2">
                  <span className="h-2.5 w-2.5 rounded-full bg-[#D6FF3D]" />
                  <span className="text-xs font-bold">Westlands Medical • Live Clinic OS</span>
                </div>
                <span className="rounded-full bg-[#D6FF3D] px-2.5 py-0.5 text-[10px] font-bold text-[#171923]">
                  AI Online
                </span>
              </div>

              <div className="grid grid-cols-2 gap-3 mb-4">
                <div className="rounded-2xl bg-white/10 p-3.5 border border-white/10">
                  <div className="text-[11px] text-blue-200">Today&apos;s Appointments</div>
                  <div className="mt-1 flex items-baseline gap-2">
                    <span className="text-2xl font-bold">24</span>
                    <span className="text-[11px] font-bold text-[#D6FF3D]">+12%</span>
                  </div>
                </div>
                <div className="rounded-2xl bg-white/10 p-3.5 border border-white/10">
                  <div className="text-[11px] text-blue-200">AI WhatsApp Chats</div>
                  <div className="mt-1 flex items-baseline gap-2">
                    <span className="text-2xl font-bold">32</span>
                    <span className="text-[11px] font-bold text-[#D6FF3D]">98% Auto</span>
                  </div>
                </div>
              </div>

              <div className="rounded-2xl bg-white p-4 text-[#171923] space-y-2.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-bold">WhatsApp Booking Request</span>
                  <span className="rounded-full bg-[#EEF1FF] px-2 py-0.5 text-[10px] font-bold text-[#304BFF]">
                    Confirmed
                  </span>
                </div>
                <div className="flex items-center justify-between rounded-xl bg-[#F5F5F0] px-3 py-2 text-xs">
                  <div>
                    <div className="font-bold">Amara Okafor</div>
                    <div className="text-[11px] text-[#707582]">Dr. Sarah Jenkins • Cardiology</div>
                  </div>
                  <span className="font-bold text-[#304BFF]">10:30 AM</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Feature Grid */}
      <section className="py-12 px-4 sm:px-6 max-w-6xl mx-auto border-t border-[#E6E7EB]">
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-5">
          {[
            {
              icon: MessageSquareText,
              title: 'WhatsApp AI Receptionist',
              desc: 'Patients inquire naturally, view live slots, and confirm visits 24/7 with seamless human handover.',
            },
            {
              icon: CalendarDays,
              title: 'Multi-View Scheduling',
              desc: 'Switch effortlessly between Table, List, and Hourly Calendar views across 7 clinical visit statuses.',
            },
            {
              icon: Stethoscope,
              title: 'Patient 360 & Allergies',
              desc: 'Track longitudinal medical timelines, verified allergies, prescriptions, and pre-visit prep checklists.',
            },
            {
              icon: BarChart3,
              title: 'Analytics & Governance',
              desc: 'Role-based staff access, immutable audit trails, billing credits, and real-time fulfillment trends.',
            },
          ].map((feat) => {
            const Icon = feat.icon
            return (
              <div
                key={feat.title}
                className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-card hover:border-[#BECBFF] transition"
              >
                <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EEF1FF] text-[#304BFF] mb-4">
                  <Icon className="h-5 w-5" />
                </div>
                <h3 className="text-sm font-bold text-[#171923] mb-1.5">{feat.title}</h3>
                <p className="text-xs text-[#707582] leading-relaxed">{feat.desc}</p>
              </div>
            )
          })}
        </div>
      </section>

      {/* Footer */}
      <footer className="border-t border-[#E6E7EB] bg-white py-8 px-4 text-xs text-[#707582]">
        <div className="max-w-6xl mx-auto flex flex-col sm:flex-row items-center justify-between gap-4">
          <div className="flex items-center gap-2 font-semibold text-[#171923]">
            <ShieldCheck className="h-4 w-4 text-[#304BFF]" />
            <span>© {new Date().getFullYear()} Booka AI Healthcare Platform</span>
          </div>
          <div className="flex items-center gap-5">
            <Link href="/login" className="hover:text-[#304BFF] font-medium">
              Login
            </Link>
            <Link href="/signup" className="hover:text-[#304BFF] font-medium">
              Create an Account
            </Link>
            <Link href="/t/default" className="hover:text-[#304BFF] font-medium inline-flex items-center gap-1">
              <CheckCircle2 className="h-3.5 w-3.5 text-[#304BFF]" />
              Patient Demo
            </Link>
          </div>
        </div>
      </footer>
    </div>
  )
}
