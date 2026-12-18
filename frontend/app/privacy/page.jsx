import Link from 'next/link'

export default function PrivacyPolicyPage() {
  return (
    <main className="min-h-screen bg-[#F5F5F0] text-[#171923] px-4 py-12">
      <div className="max-w-3xl mx-auto bg-white border border-[#E6E7EB] rounded-2xl p-8 shadow-sm space-y-6">
        <div className="flex items-center justify-between gap-4 border-b border-[#E6E7EB] pb-4">
          <h1 className="text-2xl font-bold tracking-tight">Booka Privacy Policy</h1>
          <Link href="/" className="text-sm font-semibold text-[#304BFF] hover:underline">
            Back to home
          </Link>
        </div>

        <section className="space-y-2 text-sm text-[#3F4552] leading-relaxed">
          <h2 className="text-base font-bold text-[#171923]">1. Overview</h2>
          <p>
            Booka provides clinic scheduling, WhatsApp booking automation, and operational tooling for healthcare
            providers. Clinics control their own patient scheduling data, while Booka maintains strict access
            controls, encryption at rest for integration secrets, and audit logging.
          </p>
        </section>

        <section className="space-y-2 text-sm text-[#3F4552] leading-relaxed">
          <h2 className="text-base font-bold text-[#171923]">2. Signup Attribution (First-Touch Marketing Tags)</h2>
          <p>
            When a clinic visits Booka through a referral or campaign link, we temporarily store the sanitized
            campaign tags (<code className="text-xs bg-[#F5F5F0] px-1 py-0.5 rounded">utm_source</code>,{' '}
            <code className="text-xs bg-[#F5F5F0] px-1 py-0.5 rounded">utm_medium</code>,{' '}
            <code className="text-xs bg-[#F5F5F0] px-1 py-0.5 rounded">utm_campaign</code>, and{' '}
            <code className="text-xs bg-[#F5F5F0] px-1 py-0.5 rounded">ref</code>) in your browser&apos;s{' '}
            <code className="text-xs bg-[#F5F5F0] px-1 py-0.5 rounded">localStorage</code> for 30 days.
            If you sign up for a clinic account during that period, those tags are sent with your clinic
            registration so we know which channel introduced you to Booka. We do <strong>not</strong> store
            IP addresses for attribution.
          </p>
        </section>

        <section className="space-y-2 text-sm text-[#3F4552] leading-relaxed">
          <h2 className="text-base font-bold text-[#171923]">3. Platform Metrics &amp; CRM Separation</h2>
          <p>
            Internal platform analytics and clinic relationship records hold aggregated counts, revenue sums,
            system health metrics, and clinic staff business contacts only. Patient names, phone numbers,
            emails, message transcripts, prompts, and medical details are never stored in platform metrics or CRM
            records.
          </p>
        </section>

        <section className="space-y-2 text-sm text-[#3F4552] leading-relaxed">
          <h2 className="text-base font-bold text-[#171923]">4. Contact &amp; Data Requests</h2>
          <p>
            Patients seeking copies or corrections of their appointment records should contact their clinic
            directly. Clinic administrators may contact Booka support for account-level inquiries.
          </p>
        </section>
      </div>
    </main>
  )
}
