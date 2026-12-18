"use client"

import { AlertTriangle, CheckCircle2, Clock, Server, ShieldAlert, TrendingUp } from 'lucide-react'
import { BarChartSVG, formatKES, deltaPct, KPICard, SparklineSVG, MetricTooltip } from './PlatformVisuals'

export function OverviewTab({ data, loading, onNavigateTab, onOpenClinic }) {
  if (loading && !data) return <div className="p-8 text-sm text-[#707582]">Loading platform overview...</div>
  if (!data) return <div className="p-8 text-sm text-[#707582]">Overview metrics unavailable.</div>

  const alerts = data.alerts || []
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
        <KPICard
          label="MRR"
          value={formatKES(data.mrr_kes)}
          tooltip="Monthly Recurring Revenue: active + past_due subscriptions. Annual plans counted as annual_kes / 12. Trials and packs excluded."
          sub={`ARR: ${formatKES(data.arr_kes)}`}
        />
        <KPICard
          label="Active Clinics (30d)"
          value={Number(data.active_clinics_30d || 0).toLocaleString()}
          tooltip="Clinics with at least one login or booking in the past 30 days."
        />
        <KPICard
          label="Bookings (Period)"
          value={Number(data.bookings_period || 0).toLocaleString()}
          delta={deltaPct(data.bookings_period, data.bookings_prev_period)}
          tooltip="Total appointments created in selected date range compared with the previous period of equal length."
          sub={`Today: ${Number(data.bookings_today || 0).toLocaleString()}`}
        />
        <KPICard
          label="Gross Margin %"
          value={`${Number(data.gross_margin_pct || 0).toFixed(1)}%`}
          tooltip="(Cash collected - Estimated Groq LLM cost) / Cash collected. SMS cost added in a later release."
          sub={`LLM cost: ${formatKES(data.llm_cost_kes)}`}
        />
        <KPICard
          label="API 5xx Rate (15m)"
          value={`${Number(data.error_5xx_pct_15m || 0).toFixed(2)}%`}
          tooltip="Percentage of HTTP responses returning 5xx in the rolling 15-minute window."
          highlight={Number(data.error_5xx_pct_15m || 0) > 2 ? 'danger' : 'default'}
        />
        <KPICard
          label="At-Risk MRR"
          value={formatKES(data.at_risk_mrr_kes)}
          tooltip="MRR from clinics currently past_due, suspended, or flagged at_risk in CRM."
          highlight={Number(data.at_risk_mrr_kes || 0) > 0 ? 'warning' : 'default'}
        />
        <KPICard
          label="New Signups"
          value={Number(data.new_signups || 0).toLocaleString()}
          delta={deltaPct(data.new_signups, data.new_signups_prev)}
          tooltip="Clinics registered during the selected range vs previous period."
        />
        <KPICard
          label="No Contact 14d (Risk)"
          value={Number(data.no_contact_risk_14d || 0).toLocaleString()}
          tooltip="At-risk or past-due accounts with zero manual CRM activities or notes in the past 14 days."
          highlight={Number(data.no_contact_risk_14d || 0) > 0 ? 'warning' : 'default'}
        />
        <KPICard
          label="Overdue CRM Tasks"
          value={Number(data.overdue_tasks || 0).toLocaleString()}
          tooltip="Open CRM follow-up tasks past their due date."
          highlight={Number(data.overdue_tasks || 0) > 0 ? 'warning' : 'default'}
        />
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
        <div className="flex items-center justify-between mb-3">
          <h3 className="text-sm font-bold text-[#171923] flex items-center gap-2">
            <TrendingUp className="w-4 h-4 text-[#304BFF]" />
            Daily Bookings Trend
          </h3>
          <span className="text-[11px] text-[#707582]">{data.from} → {data.to}</span>
        </div>
        <SparklineSVG data={data.bookings_sparkline || []} height={44} />
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-bold text-[#171923] flex items-center gap-2">
            <AlertTriangle className="w-4 h-4 text-amber-600" />
            Needs Attention ({alerts.length})
          </h3>
          <button
            type="button"
            onClick={() => onNavigateTab('health')}
            className="text-xs font-semibold text-[#304BFF] hover:underline"
          >
            View Health
          </button>
        </div>
        {alerts.length === 0 ? (
          <div className="flex items-center gap-2 text-xs text-emerald-700 bg-emerald-50 border border-emerald-200 rounded-xl p-3">
            <CheckCircle2 className="w-4 h-4" />
            All health, billing, and integration checks are clear.
          </div>
        ) : (
          <div className="space-y-2">
            {alerts.map((al, idx) => (
              <div
                key={`${al.code}-${al.tenant_id || idx}`}
                className={`rounded-xl border p-3 flex flex-wrap items-center justify-between gap-2 text-xs ${al.severity === 'critical' ? 'border-rose-200 bg-rose-50/70' : 'border-amber-200 bg-amber-50/70'}`}
              >
                <div>
                  <div className="font-bold text-[#171923] flex items-center gap-1.5">
                    <span className={`uppercase text-[10px] px-1.5 py-0.5 rounded font-bold ${al.severity === 'critical' ? 'bg-rose-200 text-rose-900' : 'bg-amber-200 text-amber-900'}`}>
                      {al.severity}
                    </span>
                    {al.title}
                  </div>
                  <div className="text-[#4F5565] mt-0.5">{al.detail}</div>
                </div>
                {al.tenant_slug && (
                  <button
                    type="button"
                    onClick={() => onOpenClinic(al.tenant_slug)}
                    className="text-xs font-semibold text-[#304BFF] hover:underline"
                  >
                    Open {al.tenant_slug}
                  </button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

export function RevenueTab({ data, loading }) {
  if (loading && !data) return <div className="p-8 text-sm text-[#707582]">Loading revenue metrics...</div>
  if (!data) return <div className="p-8 text-sm text-[#707582]">Revenue metrics unavailable.</div>

  const bridge = data.mrr_bridge || {}
  const funnel = data.trial_funnel || {}
  const credits = data.credits || {}
  const forecast = data.renewal_forecast_30d || {}

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <KPICard label="MRR" value={formatKES(data.mrr_kes)} tooltip="Monthly recurring revenue (annual / 12; packs and trials excluded)." sub={`ARR: ${formatKES(data.arr_kes)}`} />
        <KPICard label="ARPA" value={formatKES(data.arpa_kes)} tooltip="Average MRR per active/past-due paying clinic." sub={`${data.paying_clinics || 0} paying clinics`} />
        <KPICard label="NRR / GRR" value={`${bridge.nrr_pct || 0}% / ${bridge.grr_pct || 0}%`} tooltip="Net and Gross Revenue Retention computed from MRR bridge." sub={`Churn: ${bridge.churn_pct || 0}%`} />
        <KPICard
          label="LTV"
          value={data.ltv_available ? formatKES(data.ltv_kes) : 'Need 3+ mo data'}
          tooltip="ARPA x gross margin / monthly churn. Requires 3+ months of platform data."
        />
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
          <h3 className="text-sm font-bold text-[#171923] mb-3">
            MRR Bridge <MetricTooltip text="Monthly movement from starting MRR through new, expansion, contraction, churn, and reactivation." />
          </h3>
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs">
            {[
              ['Starting', bridge.starting_mrr],
              ['New', bridge.new],
              ['Expansion', bridge.expansion],
              ['Contraction', bridge.contraction],
              ['Churned', bridge.churned],
              ['Reactivation', bridge.reactivation],
            ].map(([k, v]) => (
              <div key={k} className="rounded-xl bg-[#F5F5F0] p-3">
                <div className="text-[#707582]">{k}</div>
                <div className="font-bold text-[#171923] mt-0.5">{formatKES(v)}</div>
              </div>
            ))}
          </div>
          <div className="mt-3 text-xs text-[#4F5565] flex justify-between border-t border-[#E6E7EB] pt-2.5">
            <span>Annual vs Monthly Mix</span>
            <span className="font-semibold">{data.annual_count || 0} annual / {data.monthly_count || 0} monthly</span>
          </div>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm space-y-3">
          <h3 className="text-sm font-bold text-[#171923]">Revenue by Source &amp; Provider</h3>
          <BarChartSVG
            items={Object.entries(data.revenue_by_source || {}).map(([label, value]) => ({ label, value }))}
            color="#304BFF"
          />
          <div className="grid grid-cols-2 gap-2 text-xs pt-2 border-t border-[#E6E7EB]">
            <div>Cash: <strong>{formatKES(data.cash_collected_kes)}</strong></div>
            <div>Invoiced: <strong>{formatKES(data.invoiced_kes)}</strong></div>
            <div>M-Pesa: <strong>{formatKES(data.revenue_by_provider?.mpesa)}</strong></div>
            <div>Card: <strong>{formatKES(data.revenue_by_provider?.card)}</strong></div>
            <div>Past-Due: <strong>{formatKES(data.past_due_amount_kes)}</strong></div>
            <div>Ratiba Share: <strong>{data.ratiba_share_pct || 0}%</strong></div>
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-3 gap-5">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm space-y-2 text-xs">
          <h3 className="text-sm font-bold text-[#171923] mb-2">30-Day Renewal Forecast</h3>
          <div>Expected: <strong>{formatKES(forecast.expected_kes)}</strong></div>
          <div>At Risk: <strong className="text-rose-700">{formatKES(forecast.at_risk_kes)}</strong></div>
          <div>Payment Success Rate: <strong>{data.payment_success_rate || 0}%</strong></div>
          <div className="text-[#707582]">Retries recovered: +0 ({data.retry_recovery?.attempt_0 || 0}), +1 ({data.retry_recovery?.attempt_1 || 0}), +3 ({data.retry_recovery?.attempt_3 || 0}), +5 ({data.retry_recovery?.attempt_5 || 0})</div>
        </div>
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm space-y-2 text-xs">
          <h3 className="text-sm font-bold text-[#171923] mb-2">Trial Funnel</h3>
          <div>Signed up: <strong>{funnel.signed_up || 0}</strong></div>
          <div>Setup complete: <strong>{funnel.setup_complete || 0}</strong> ({funnel.median_days_to_setup || 0}d med)</div>
          <div>First booking: <strong>{funnel.first_confirmed_booking || 0}</strong> ({funnel.median_days_to_booking || 0}d med)</div>
          <div>Paid: <strong>{funnel.paid || 0}</strong> ({funnel.median_days_to_paid || 0}d med)</div>
        </div>
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm space-y-2 text-xs">
          <h3 className="text-sm font-bold text-[#171923] mb-2">Credits &amp; Margin</h3>
          <div>Granted: <strong>{credits.purchased || 0}</strong> / Spent: <strong>{credits.spent || 0}</strong></div>
          <div>Expired (Breakage): <strong>{credits.expired || 0}</strong> ({credits.breakage_pct || 0}%)</div>
          <div>Cost / Booking: <strong>{formatKES(data.cost_per_booking)}</strong></div>
          <div>Overall Gross Margin: <strong>{data.gross_margin_pct || 0}%</strong></div>
        </div>
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm overflow-x-auto">
        <h3 className="text-sm font-bold text-[#171923] mb-3">Gross Margin by Clinic</h3>
        <table className="w-full text-xs text-left">
          <thead className="text-[#707582] border-b border-[#E6E7EB]">
            <tr>
              <th className="py-2 pr-3">Clinic</th>
              <th className="py-2 pr-3">Revenue</th>
              <th className="py-2 pr-3">Est. LLM Cost</th>
              <th className="py-2 pr-3">Margin</th>
              <th className="py-2 pr-3">Bookings</th>
              <th className="py-2">Cost / Booking</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#F0F1F4]">
            {(data.margin_by_clinic || []).map((m) => (
              <tr key={m.tenant_id}>
                <td className="py-2 pr-3 font-medium text-[#171923]">{m.name}</td>
                <td className="py-2 pr-3">{formatKES(m.revenue_kes)}</td>
                <td className="py-2 pr-3">{formatKES(m.llm_cost_kes)}</td>
                <td className={`py-2 pr-3 font-semibold ${m.gross_margin_kes < 0 ? 'text-rose-700' : 'text-emerald-700'}`}>{formatKES(m.gross_margin_kes)} ({m.gross_margin_pct}%)</td>
                <td className="py-2 pr-3">{m.bookings}</td>
                <td className="py-2">{formatKES(m.cost_per_booking)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

export function UsageTab({ data, loading }) {
  if (loading && !data) return <div className="p-8 text-sm text-[#707582]">Loading usage metrics...</div>
  if (!data) return <div className="p-8 text-sm text-[#707582]">Usage metrics unavailable.</div>

  const adopt = data.feature_adoption || {}
  const funnel = data.booking_funnel || {}
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <KPICard label="Active Clinics (7d / 30d)" value={`${data.active_clinics_7d || 0} / ${data.active_clinics_30d || 0}`} tooltip="Clinics with a login or booking in the past 7 or 30 days." />
        <KPICard label="Total Bookings" value={Number(data.bookings_total || 0).toLocaleString()} sub={`Avg/clinic: ${data.bookings_per_clinic || 0}`} />
        <KPICard label="No-Show / Cancel Rate" value={`${data.no_show_rate_pct || 0}% / ${data.cancellation_rate_pct || 0}%`} sub={`Pending expiry: ${data.pending_expiry_rate_pct || 0}%`} />
        <KPICard label="Emergencies Detected" value={Number(data.emergencies_total || 0).toLocaleString()} tooltip="Aggregate emergency keyword triggers only (no patient text stored)." sub={`Activation med: ${data.median_activation_hours || 0}h`} />
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
          <h3 className="text-sm font-bold text-[#171923] mb-3">Bookings by Source</h3>
          <BarChartSVG items={Object.entries(data.bookings_by_source || {}).map(([label, value]) => ({ label, value }))} />
        </div>
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
          <h3 className="text-sm font-bold text-[#171923] mb-3">Aggregate Booking Funnel &amp; Feature Adoption</h3>
          <div className="grid grid-cols-3 gap-2 text-xs mb-4">
            <div className="rounded-xl bg-[#EEF1FF] p-3">
              <div className="text-[#4F5565]">Chat Started</div>
              <div className="text-lg font-bold text-[#171923]">{funnel.chat_started || 0}</div>
            </div>
            <div className="rounded-xl bg-[#EEF1FF] p-3">
              <div className="text-[#4F5565]">Slot Offered</div>
              <div className="text-lg font-bold text-[#171923]">{funnel.slot_offered || 0}</div>
            </div>
            <div className="rounded-xl bg-[#EEF1FF] p-3">
              <div className="text-[#4F5565]">Confirmed</div>
              <div className="text-lg font-bold text-[#171923]">{funnel.booking_confirmed || 0}</div>
            </div>
          </div>
          <div className="grid grid-cols-2 gap-2 text-xs text-[#4F5565]">
            <div>Google Calendar: <strong>{adopt.google_calendar || 0}/{adopt.total_clinics || 0}</strong></div>
            <div>WhatsApp Connected: <strong>{adopt.whatsapp_chatwoot || 0}/{adopt.total_clinics || 0}</strong></div>
            <div>Approved Templates: <strong>{adopt.approved_templates || 0}</strong></div>
            <div>Manual Confirm Mode: <strong>{adopt.manual_confirmation || 0}</strong></div>
            <div>Embed Widget: <strong>{adopt.embed_widget || 0}</strong></div>
            <div>Avg Team Size: <strong>{adopt.avg_team_size || 0}</strong></div>
          </div>
        </div>
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm overflow-x-auto">
        <h3 className="text-sm font-bold text-[#171923] mb-3">No-Show Rate vs Baseline</h3>
        <table className="w-full text-xs text-left">
          <thead className="text-[#707582] border-b border-[#E6E7EB]">
            <tr><th className="py-2 pr-3">Clinic</th><th className="py-2 pr-3">Baseline %</th><th className="py-2 pr-3">Current %</th><th className="py-2">Delta</th></tr>
          </thead>
          <tbody className="divide-y divide-[#F0F1F4]">
            {(data.no_show_vs_baseline || []).map((r) => (
              <tr key={r.tenant_id}>
                <td className="py-2 pr-3 font-medium">{r.slug}</td>
                <td className="py-2 pr-3">{r.baseline_no_show_pct ?? '—'}</td>
                <td className="py-2 pr-3">{r.current_no_show_pct}%</td>
                <td className="py-2">{r.delta_pct !== null && r.delta_pct !== undefined ? `${r.delta_pct > 0 ? '+' : ''}${r.delta_pct}%` : '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

export function SignupsTab({ data, loading, onCreateTask }) {
  if (loading && !data) return <div className="p-8 text-sm text-[#707582]">Loading signups data...</div>
  if (!data) return <div className="p-8 text-sm text-[#707582]">Signup metrics unavailable.</div>

  const crm = data.crm_metrics || {}
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <KPICard label="Today / 7d / 30d" value={`${data.signups_today || 0} / ${data.signups_7d || 0} / ${data.signups_30d || 0}`} tooltip="New clinic registrations in Nairobi time." />
        <KPICard label="Period Signups" value={data.signups_period || 0} delta={deltaPct(data.signups_period, data.signups_prev_period)} />
        <KPICard label="Lead → Signup Rate" value={`${crm.lead_to_signup_rate_pct || 0}%`} sub={`Median: ${crm.lead_to_signup_med_days || 0}d`} />
        <KPICard label="Time to 1st Booking" value={`${data.median_time_to_first_booking_h || 0}h`} tooltip="Median hours from signup to first confirmed booking." />
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-3 gap-5">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
          <h3 className="text-sm font-bold text-[#171923] mb-3">By Source</h3>
          <BarChartSVG items={Object.entries(data.by_source || {}).map(([label, value]) => ({ label, value }))} />
        </div>
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
          <h3 className="text-sm font-bold text-[#171923] mb-3">By Clinic Type</h3>
          <BarChartSVG items={Object.entries(data.by_clinic_type || {}).map(([label, value]) => ({ label, value }))} color="#142157" />
        </div>
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm">
          <h3 className="text-sm font-bold text-[#171923] mb-3">Onboarding Drop-Off (Highest Step)</h3>
          <BarChartSVG items={Object.entries(data.onboarding_step_dropoff || {}).map(([label, value]) => ({ label: `Step ${label}`, value }))} color="#059669" />
        </div>
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm overflow-x-auto">
        <h3 className="text-sm font-bold text-[#171923] mb-3">Weekly Cohort Funnel</h3>
        <table className="w-full text-xs text-left">
          <thead className="text-[#707582] border-b border-[#E6E7EB]">
            <tr><th className="py-2 pr-3">Week</th><th className="py-2 pr-3">Signed Up</th><th className="py-2 pr-3">Setup Done</th><th className="py-2 pr-3">1st Booking</th><th className="py-2 pr-3">Paid</th><th className="py-2">Med Days to Paid</th></tr>
          </thead>
          <tbody className="divide-y divide-[#F0F1F4]">
            {(data.weekly_cohorts || []).map((cg) => (
              <tr key={cg.week_start}>
                <td className="py-2 pr-3 font-medium">{cg.week_start}</td>
                <td className="py-2 pr-3">{cg.signed_up}</td>
                <td className="py-2 pr-3">{cg.setup_complete}</td>
                <td className="py-2 pr-3">{cg.first_booking}</td>
                <td className="py-2 pr-3">{cg.paid}</td>
                <td className="py-2">{cg.median_days_to_paid}d</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm overflow-x-auto">
        <h3 className="text-sm font-bold text-[#171923] mb-3">Stalled Signups (No Progress 3+ Days)</h3>
        {(data.stalled_signups || []).length === 0 ? (
          <div className="text-xs text-[#707582]">No stalled signups right now.</div>
        ) : (
          <table className="w-full text-xs text-left">
            <thead className="text-[#707582] border-b border-[#E6E7EB]">
              <tr><th className="py-2 pr-3">Clinic</th><th className="py-2 pr-3">Source</th><th className="py-2 pr-3">Step</th><th className="py-2 pr-3">Staff Contact</th><th className="py-2">Action</th></tr>
            </thead>
            <tbody className="divide-y divide-[#F0F1F4]">
              {(data.stalled_signups || []).map((st) => (
                <tr key={st.tenant_id}>
                  <td className="py-2 pr-3 font-semibold">{st.name}</td>
                  <td className="py-2 pr-3">{st.signup_source}</td>
                  <td className="py-2 pr-3">{st.highest_step}/6</td>
                  <td className="py-2 pr-3">{st.contact_email || '—'} {st.contact_phone ? `• ${st.contact_phone}` : ''}</td>
                  <td className="py-2">
                    <button
                      type="button"
                      onClick={() => onCreateTask(st.account_id, `Follow up stalled onboarding for ${st.name}`)}
                      className="text-[#304BFF] font-semibold hover:underline"
                    >
                      Follow-up task
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}

export function HealthTab({ data, loading }) {
  if (loading && !data) return <div className="p-8 text-sm text-[#707582]">Loading system health...</div>
  if (!data) return <div className="p-8 text-sm text-[#707582]">Health telemetry unavailable.</div>

  const llm = data.llm || {}
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <KPICard label="5xx Rate (15m)" value={`${data.recent_15m_5xx_pct || 0}%`} sub={`${data.recent_15m_5xx || 0}/${data.recent_15m_reqs || 0} reqs`} highlight={data.recent_15m_5xx_pct > 2 ? 'danger' : 'default'} />
        <KPICard label="LLM Error / Timeout" value={`${llm.error_pct || 0}% / ${llm.timeout_pct || 0}%`} sub={`p95: ${llm.p95_ms || 0}ms • ${formatKES(llm.est_cost_kes)}`} highlight={llm.error_pct > 5 ? 'danger' : 'default'} />
        <KPICard label="Notif Queue Depth" value={data.notification_queue_depth || 0} sub={`Oldest: ${data.notification_oldest_min || 0} min`} highlight={data.notification_oldest_min > 30 ? 'warning' : 'default'} />
        <KPICard label="Database Size" value={`${((Number(data.database_size_bytes || 0)) / (1024 * 1024)).toFixed(2)} MB`} sub={`Unalloc C2B: ${data.unallocated_c2b || 0}`} />
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm overflow-x-auto">
          <h3 className="text-sm font-bold text-[#171923] flex items-center gap-2 mb-3"><Clock className="w-4 h-4 text-[#304BFF]" />Background Jobs</h3>
          <table className="w-full text-xs text-left">
            <thead className="text-[#707582] border-b border-[#E6E7EB]">
              <tr><th className="py-2 pr-3">Job</th><th className="py-2 pr-3">Status</th><th className="py-2 pr-3">Items</th><th className="py-2">Overdue</th></tr>
            </thead>
            <tbody className="divide-y divide-[#F0F1F4]">
              {(data.jobs || []).map((j) => (
                <tr key={j.name}>
                  <td className="py-2 pr-3 font-medium">{j.name}</td>
                  <td className="py-2 pr-3">{j.status}</td>
                  <td className="py-2 pr-3">{j.items ?? '—'}</td>
                  <td className="py-2">{j.overdue ? <span className="text-rose-700 font-bold">OVERDUE</span> : 'OK'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm space-y-3 text-xs">
          <h3 className="text-sm font-bold text-[#171923] flex items-center gap-2"><ShieldAlert className="w-4 h-4 text-[#304BFF]" />Webhooks, Payments &amp; Integrations</h3>
          <div>Pending payments &gt;10m: <strong>{data.payments_pending_10m || 0}</strong></div>
          <div>Amount mismatches: <strong>{data.amount_mismatches || 0}</strong></div>
          <div>Google token errors (24h): <strong>{data.google_token_errors_24h || 0}</strong> • Disconnected: <strong>{data.google_disconnected || 0}</strong></div>
          <div className="border-t border-[#E6E7EB] pt-2">
            <div className="font-semibold mb-1">Webhooks</div>
            {(data.webhooks || []).map((w) => (
              <div key={w.provider} className="flex justify-between py-0.5">
                <span className="uppercase">{w.provider}</span>
                <span>{w.success} ok / {w.failure} fail / <strong className={w.sig_fail > 0 ? 'text-rose-700' : ''}>{w.sig_fail} sig fail</strong></span>
              </div>
            ))}
          </div>
          <div className="border-t border-[#E6E7EB] pt-2">
            <div className="font-semibold mb-1">WhatsApp Template Statuses</div>
            <div className="flex flex-wrap gap-2">
              {Object.entries(data.whatsapp_templates || {}).map(([st, cnt]) => (
                <span key={st} className="px-2 py-0.5 rounded bg-[#F5F5F0] font-medium">{st}: {cnt}</span>
              ))}
            </div>
          </div>
        </div>
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-5 shadow-sm overflow-x-auto">
        <h3 className="text-sm font-bold text-[#171923] flex items-center gap-2 mb-3"><Server className="w-4 h-4 text-[#304BFF]" />API Route Groups (Pattern-Only Telemetry)</h3>
        <table className="w-full text-xs text-left">
          <thead className="text-[#707582] border-b border-[#E6E7EB]">
            <tr><th className="py-2 pr-3">Date</th><th className="py-2 pr-3">Route Group</th><th className="py-2 pr-3">Requests</th><th className="py-2 pr-3">5xx</th><th className="py-2 pr-3">p50 (ms)</th><th className="py-2">p95 (ms)</th></tr>
          </thead>
          <tbody className="divide-y divide-[#F0F1F4]">
            {(data.requests_by_group || []).map((r) => (
              <tr key={`${r.date}-${r.route_group}`}>
                <td className="py-2 pr-3">{r.date}</td>
                <td className="py-2 pr-3 font-medium">{r.route_group}</td>
                <td className="py-2 pr-3">{r.count}</td>
                <td className="py-2 pr-3">{r.errors_5xx}</td>
                <td className="py-2 pr-3">{r.p50_ms}</td>
                <td className="py-2">{r.p95_ms}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
