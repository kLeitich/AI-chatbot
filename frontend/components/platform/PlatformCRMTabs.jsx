"use client"

import { useState } from 'react'
import { AlertCircle, CheckCircle2, Phone, Plus, Search, Trash2, X } from 'lucide-react'
import { BarChartSVG, formatKES, HealthBadge } from './PlatformVisuals'

const STAGES = ['lead', 'signed_up', 'onboarding', 'trial', 'customer', 'at_risk', 'past_due', 'churned', 'lost']

export function ClientsTab({
  accountsData,
  loading,
  filters,
  setFilters,
  savedFilters,
  onSaveFilter,
  onDeleteFilter,
  onExportCSV,
  onOpenProfile,
  onCreateLead,
}) {
  const [showLeadModal, setShowLeadModal] = useState(false)
  const [leadForm, setLeadForm] = useState({ name: '', source: 'outbound', contact_name: '', contact_phone: '', contact_email: '' })
  const [filterName, setFilterName] = useState('')
  const items = accountsData?.items || []

  const submitLead = async (e) => {
    e.preventDefault()
    if (!leadForm.name.trim()) return
    await onCreateLead(leadForm)
    setLeadForm({ name: '', source: 'outbound', contact_name: '', contact_phone: '', contact_email: '' })
    setShowLeadModal(false)
  }

  return (
    <div className="space-y-4">
      <div className="rounded-2xl border border-[#E6E7EB] bg-white p-4 shadow-sm space-y-3">
        <div className="flex flex-wrap items-center gap-2 justify-between">
          <div className="flex flex-wrap items-center gap-2 flex-1">
            <div className="relative min-w-[200px] flex-1 max-w-xs">
              <Search className="w-3.5 h-3.5 text-[#707582] absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                placeholder="Search clinic, slug, county..."
                value={filters.search}
                onChange={(e) => setFilters({ ...filters, search: e.target.value })}
                className="w-full pl-8 pr-3 py-1.5 border border-[#E6E7EB] rounded-xl text-xs"
              />
            </div>
            <select aria-label="Filter by stage" value={filters.stage} onChange={(e) => setFilters({ ...filters, stage: e.target.value })} className="border border-[#E6E7EB] rounded-xl px-2.5 py-1.5 text-xs bg-white">
              <option value="">All stages</option>
              {STAGES.map((st) => <option key={st} value={st}>{st}</option>)}
            </select>
            <select aria-label="Filter by health" value={filters.health} onChange={(e) => setFilters({ ...filters, health: e.target.value })} className="border border-[#E6E7EB] rounded-xl px-2.5 py-1.5 text-xs bg-white">
              <option value="">All health</option>
              <option value="healthy">healthy</option>
              <option value="watch">watch</option>
              <option value="at-risk">at-risk</option>
            </select>
            <select aria-label="Filter by plan" value={filters.plan} onChange={(e) => setFilters({ ...filters, plan: e.target.value })} className="border border-[#E6E7EB] rounded-xl px-2.5 py-1.5 text-xs bg-white">
              <option value="">All plans</option>
              <option value="free">free</option>
              <option value="starter">starter</option>
              <option value="growth">growth</option>
              <option value="clinic">clinic</option>
            </select>
          </div>
          <div className="flex items-center gap-2">
            <button type="button" onClick={onExportCSV} className="px-3 py-1.5 rounded-xl border border-[#E6E7EB] text-xs font-semibold hover:bg-[#F5F5F0]">
              Export CSV
            </button>
            <button type="button" onClick={() => setShowLeadModal(true)} className="inline-flex items-center gap-1 px-3 py-1.5 rounded-xl bg-[#304BFF] text-white text-xs font-semibold hover:bg-[#243CE0]">
              <Plus className="w-3.5 h-3.5" />
              New Lead
            </button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs pt-2 border-t border-[#F0F1F4]">
          <input
            type="text"
            placeholder="Save current filter as..."
            value={filterName}
            onChange={(e) => setFilterName(e.target.value)}
            className="border border-[#E6E7EB] rounded-lg px-2.5 py-1 text-xs w-44"
          />
          <button
            type="button"
            onClick={() => {
              if (!filterName.trim()) return
              onSaveFilter(filterName.trim(), filters)
              setFilterName('')
            }}
            className="px-2.5 py-1 rounded-lg bg-[#EEF1FF] text-[#304BFF] font-semibold"
          >
            Pin filter
          </button>
          {(savedFilters || []).map((sf) => (
            <span key={sf.id} className="inline-flex items-center gap-1 rounded-full border border-[#E6E7EB] bg-[#F5F5F0] px-2.5 py-0.5 text-[11px]">
              <button
                type="button"
                className="font-medium hover:text-[#304BFF]"
                onClick={() => {
                  try { setFilters({ ...filters, ...JSON.parse(sf.filters_json || '{}') }) } catch { /* noop */ }
                }}
              >
                {sf.name}
              </button>
              <button type="button" aria-label={`Delete filter ${sf.name}`} onClick={() => onDeleteFilter(sf.id)}>
                <Trash2 className="w-3 h-3 text-[#707582] hover:text-rose-600" />
              </button>
            </span>
          ))}
        </div>
      </div>

      <div className="rounded-2xl border border-[#E6E7EB] bg-white shadow-sm overflow-x-auto">
        {loading && items.length === 0 ? (
          <div className="p-8 text-xs text-[#707582]">Loading CRM accounts...</div>
        ) : items.length === 0 ? (
          <div className="p-8 text-xs text-[#707582]">No CRM accounts match the current filters.</div>
        ) : (
          <table className="w-full text-xs text-left">
            <thead className="bg-[#F5F5F0]/70 text-[#707582] border-b border-[#E6E7EB]">
              <tr>
                <th className="py-2.5 px-4">Clinic / Lead</th>
                <th className="py-2.5 px-3">Stage</th>
                <th className="py-2.5 px-3">Health</th>
                <th className="py-2.5 px-3">Plan</th>
                <th className="py-2.5 px-3">MRR</th>
                <th className="py-2.5 px-3">Owner</th>
                <th className="py-2.5 px-3">Open Tasks</th>
                <th className="py-2.5 px-4">Profile</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#F0F1F4]">
              {items.map((a) => (
                <tr key={a.id} className="hover:bg-[#F5F5F0]/40">
                  <td className="py-2.5 px-4">
                    <div className="font-semibold text-[#171923]">{a.name}</div>
                    <div className="text-[11px] text-[#707582]">{a.source} {a.county ? `• ${a.county}` : ''}</div>
                  </td>
                  <td className="py-2.5 px-3"><span className="px-2 py-0.5 rounded-full bg-[#EEF1FF] text-[#304BFF] font-semibold text-[11px]">{a.stage}</span></td>
                  <td className="py-2.5 px-3"><HealthBadge health={a.health} /></td>
                  <td className="py-2.5 px-3">{a.plan || '—'}</td>
                  <td className="py-2.5 px-3 font-semibold">{formatKES(a.mrr_kes)}</td>
                  <td className="py-2.5 px-3 text-[#4F5565]">{a.owner_email || 'Unassigned'}</td>
                  <td className="py-2.5 px-3">{a.open_task_count || 0}</td>
                  <td className="py-2.5 px-4">
                    <button type="button" onClick={() => onOpenProfile(a.id)} className="text-[#304BFF] font-semibold hover:underline">
                      Open
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      {showLeadModal && (
        <div className="fixed inset-0 z-50 bg-black/40 grid place-items-center p-4">
          <form onSubmit={submitLead} className="bg-white rounded-2xl border border-[#E6E7EB] p-6 w-full max-w-md space-y-3 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-[#171923]">New Prospect Lead</h3>
              <button type="button" onClick={() => setShowLeadModal(false)}><X className="w-4 h-4" /></button>
            </div>
            <p className="text-[11px] text-amber-800 bg-amber-50 border border-amber-200 rounded-lg px-2.5 py-1.5">
              Clinic staff business contacts only — do not enter patient information.
            </p>
            <input required placeholder="Clinic name" value={leadForm.name} onChange={(e) => setLeadForm({ ...leadForm, name: e.target.value })} className="w-full border rounded-xl px-3 py-2 text-xs" />
            <input placeholder="Source (e.g. outbound, referral)" value={leadForm.source} onChange={(e) => setLeadForm({ ...leadForm, source: e.target.value })} className="w-full border rounded-xl px-3 py-2 text-xs" />
            <input placeholder="Primary staff contact name" value={leadForm.contact_name} onChange={(e) => setLeadForm({ ...leadForm, contact_name: e.target.value })} className="w-full border rounded-xl px-3 py-2 text-xs" />
            <input placeholder="Staff phone (+254...)" value={leadForm.contact_phone} onChange={(e) => setLeadForm({ ...leadForm, contact_phone: e.target.value })} className="w-full border rounded-xl px-3 py-2 text-xs" />
            <input type="email" placeholder="Staff email" value={leadForm.contact_email} onChange={(e) => setLeadForm({ ...leadForm, contact_email: e.target.value })} className="w-full border rounded-xl px-3 py-2 text-xs" />
            <button type="submit" className="w-full bg-[#304BFF] text-white rounded-xl py-2 text-xs font-semibold">Submit Lead</button>
          </form>
        </div>
      )}
    </div>
  )
}

export function ClientProfileModal({
  profile,
  onClose,
  onChangeStage,
  onAddNote,
  onAddActivity,
  onAddTask,
  onToggleTask,
  onAddContact,
}) {
  const [noteBody, setNoteBody] = useState('')
  const [actForm, setActForm] = useState({ type: 'call', outcome: '', summary: '' })
  const [taskTitle, setTaskTitle] = useState('')
  const [stageTarget, setStageTarget] = useState(profile?.account?.stage || '')
  const [stageReason, setStageReason] = useState('')
  const [lostReason, setLostReason] = useState('')
  const [contactForm, setContactForm] = useState({ name: '', role: '', phone: '', email: '' })

  if (!profile || !profile.account) return null
  const acct = profile.account
  const cleanWa = String(acct.primary_phone || '').replace(/[^\d]/g, '')
  const health = acct.health || {}

  return (
    <div className="fixed inset-0 z-50 bg-black/45 flex justify-end">
      <div className="bg-white w-full max-w-3xl h-full overflow-y-auto p-6 space-y-6 shadow-2xl">
        <div className="flex items-start justify-between gap-4 border-b border-[#E6E7EB] pb-4">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-xl font-bold text-[#171923]">{acct.name}</h2>
              <span className="px-2 py-0.5 rounded-full bg-[#EEF1FF] text-[#304BFF] text-xs font-semibold">{acct.stage}</span>
              <HealthBadge health={health} />
            </div>
            <div className="mt-1.5 flex flex-wrap items-center gap-3 text-xs text-[#4F5565]">
              <span>MRR: <strong>{formatKES(acct.mrr_kes)}</strong></span>
              <span>Plan: <strong>{acct.plan || '—'}</strong></span>
              <span>Owner: <strong>{acct.owner_email || 'Unassigned'}</strong></span>
              {acct.primary_phone && (
                <a href={`tel:${acct.primary_phone}`} className="inline-flex items-center gap-1 text-[#304BFF] font-semibold hover:underline">
                  <Phone className="w-3.5 h-3.5" /> {acct.primary_phone}
                </a>
              )}
              {cleanWa && (
                <a href={`https://wa.me/${cleanWa}`} target="_blank" rel="noreferrer" className="text-emerald-700 font-semibold hover:underline">
                  WhatsApp
                </a>
              )}
            </div>
          </div>
          <button type="button" aria-label="Close profile" onClick={onClose} className="p-1.5 rounded-lg hover:bg-[#F5F5F0]">
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Stage change with required reason */}
        <div className="rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/50 p-4 space-y-2 text-xs">
          <div className="font-bold text-[#171923]">Change Stage (Manual Override)</div>
          <div className="flex flex-wrap gap-2">
            <select aria-label="Target stage" value={stageTarget} onChange={(e) => setStageTarget(e.target.value)} className="border rounded-lg px-2 py-1.5 bg-white">
              {STAGES.map((st) => <option key={st} value={st}>{st}</option>)}
            </select>
            <input placeholder="Reason (required, min 3 chars)" value={stageReason} onChange={(e) => setStageReason(e.target.value)} className="border rounded-lg px-2.5 py-1.5 flex-1 min-w-[180px] bg-white" />
            {stageTarget === 'lost' && (
              <input placeholder="Lost reason (required)" value={lostReason} onChange={(e) => setLostReason(e.target.value)} className="border rounded-lg px-2.5 py-1.5 flex-1 min-w-[150px] bg-white" />
            )}
            <button
              type="button"
              onClick={async () => {
                await onChangeStage(acct.id, stageTarget, stageReason, lostReason)
                setStageReason('')
                setLostReason('')
              }}
              className="px-3 py-1.5 rounded-lg bg-[#304BFF] text-white font-semibold"
            >
              Apply Stage
            </button>
          </div>
        </div>

        {/* Health formula & factors */}
        {health.factors && health.factors.length > 0 && (
          <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-2 text-xs">
            <div className="font-bold text-[#171923]">Health Score Formula (0–100)</div>
            <p className="text-[11px] text-[#707582]">
              Booking trend (30 pts) + Credit runway (20 pts) + Payment status (20 pts) + Setup completeness (15 pts) + Integration health (15 pts). Labels: healthy (75+), watch (50–74), at-risk (&lt;50 or past due/suspended).
            </p>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1">
              {health.factors.map((f) => (
                <div key={f.key} className="rounded-lg bg-[#F5F5F0] p-2.5">
                  <div className="flex justify-between font-semibold"><span>{f.label}</span><span>{f.score}/{f.max_score}</span></div>
                  <div className="text-[11px] text-[#4F5565]">{f.detail}</div>
                </div>
              ))}
            </div>
          </div>
        )}

        {/* Billing, Integrations & 12-week Usage */}
        {acct.tenant_id && (
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
            <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-1.5">
              <div className="font-bold text-[#171923] mb-1">Billing &amp; Usage</div>
              <div>Status: <strong>{profile.billing_summary?.status}</strong></div>
              <div>Lifetime revenue: <strong>{formatKES(profile.billing_summary?.lifetime_rev_kes)}</strong></div>
              <div>Credit balance: <strong>{profile.billing_summary?.credit_balance}</strong></div>
              <div>Doctors: <strong>{profile.doctors_count}</strong> • Branches: <strong>{profile.branches_count}</strong></div>
              <div>Price snapshot v{profile.price_snapshot?.price_version_id || 1}</div>
            </div>
            <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-1.5">
              <div className="font-bold text-[#171923] mb-1">Integrations Status</div>
              <div>Google Calendar: <strong>{profile.integrations?.google_calendar_enabled ? 'Connected' : 'Off'}</strong></div>
              <div>WhatsApp Chatwoot: <strong>{profile.integrations?.whatsapp_chatwoot_enabled ? 'On' : 'Off'}</strong></div>
              <div>Webhook secured: <strong>{profile.integrations?.chatwoot_webhook_secured ? 'Yes' : 'No'}</strong></div>
              <div>Approved WA Templates: <strong>{profile.integrations?.whatsapp_templates_approved}/{profile.integrations?.whatsapp_templates_total}</strong></div>
            </div>
          </div>
        )}

        {profile.usage_trend_12w && profile.usage_trend_12w.length > 0 && (
          <div className="rounded-xl border border-[#E6E7EB] p-4">
            <div className="text-xs font-bold text-[#171923] mb-2">Bookings (Last 12 Weeks)</div>
            <BarChartSVG items={profile.usage_trend_12w.map((w) => ({ label: w.week_start, value: w.bookings }))} />
          </div>
        )}

        {/* Notes with mandatory zero-patient-info warning */}
        <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-2 text-xs">
          <div className="font-bold text-[#171923]">Internal Notes</div>
          <div className="flex items-center gap-1.5 text-[11px] text-amber-800 bg-amber-50 border border-amber-200 rounded-lg px-2.5 py-1.5">
            <AlertCircle className="w-3.5 h-3.5 shrink-0" />
            Do not enter patient information in CRM notes or activity logs.
          </div>
          <div className="flex gap-2">
            <textarea
              rows={2}
              maxLength={2000}
              placeholder="Write account note (max 2000 chars, no patient PII)..."
              value={noteBody}
              onChange={(e) => setNoteBody(e.target.value)}
              className="flex-1 border rounded-xl p-2 text-xs"
            />
            <button
              type="button"
              onClick={async () => {
                if (!noteBody.trim()) return
                await onAddNote(acct.id, noteBody.trim())
                setNoteBody('')
              }}
              className="px-3 rounded-xl bg-[#171923] text-white font-semibold"
            >
              Post Note
            </button>
          </div>
        </div>

        {/* Manual Activity Log Form */}
        <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-2 text-xs">
          <div className="font-bold text-[#171923]">Log Manual Activity</div>
          <div className="flex flex-wrap gap-2">
            <select value={actForm.type} onChange={(e) => setActForm({ ...actForm, type: e.target.value })} className="border rounded-lg px-2 py-1.5">
              {['call', 'whatsapp', 'visit', 'email', 'demo', 'other'].map((ty) => <option key={ty} value={ty}>{ty}</option>)}
            </select>
            <input placeholder="Outcome (optional)" value={actForm.outcome} onChange={(e) => setActForm({ ...actForm, outcome: e.target.value })} className="border rounded-lg px-2.5 py-1.5 w-36" />
            <input placeholder="Summary (max 500 chars, no patient info)" value={actForm.summary} onChange={(e) => setActForm({ ...actForm, summary: e.target.value })} className="border rounded-lg px-2.5 py-1.5 flex-1 min-w-[160px]" />
            <button
              type="button"
              onClick={async () => {
                if (!actForm.summary.trim()) return
                await onAddActivity(acct.id, actForm)
                setActForm({ type: 'call', outcome: '', summary: '' })
              }}
              className="px-3 py-1.5 rounded-lg bg-[#304BFF] text-white font-semibold"
            >
              Log Activity
            </button>
          </div>
        </div>

        {/* Staff Contacts & Tasks */}
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
          <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-2">
            <div className="font-bold text-[#171923]">Clinic Staff Contacts</div>
            {(acct.contacts || []).map((ct) => (
              <div key={ct.id} className="rounded-lg bg-[#F5F5F0] p-2">
                <div className="font-semibold">{ct.name} {ct.is_primary ? '(Primary)' : ''}</div>
                <div className="text-[11px] text-[#4F5565]">{ct.role} {ct.phone} {ct.email}</div>
              </div>
            ))}
            <div className="space-y-1.5 pt-2 border-t border-[#F0F1F4]">
              <input placeholder="Name" value={contactForm.name} onChange={(e) => setContactForm({ ...contactForm, name: e.target.value })} className="w-full border rounded-lg px-2 py-1" />
              <input placeholder="Role" value={contactForm.role} onChange={(e) => setContactForm({ ...contactForm, role: e.target.value })} className="w-full border rounded-lg px-2 py-1" />
              <input placeholder="Phone" value={contactForm.phone} onChange={(e) => setContactForm({ ...contactForm, phone: e.target.value })} className="w-full border rounded-lg px-2 py-1" />
              <input placeholder="Email" value={contactForm.email} onChange={(e) => setContactForm({ ...contactForm, email: e.target.value })} className="w-full border rounded-lg px-2 py-1" />
              <button
                type="button"
                onClick={async () => {
                  if (!contactForm.name.trim()) return
                  await onAddContact(acct.id, contactForm)
                  setContactForm({ name: '', role: '', phone: '', email: '' })
                }}
                className="w-full rounded-lg bg-[#EEF1FF] text-[#304BFF] py-1.5 font-semibold"
              >
                New Contact
              </button>
            </div>
          </div>

          <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-2">
            <div className="font-bold text-[#171923]">Follow-Up Tasks</div>
            {(profile.tasks || []).map((tk) => (
              <div key={tk.id} className="flex items-center justify-between gap-2 rounded-lg bg-[#F5F5F0] p-2">
                <div>
                  <div className={tk.status === 'done' ? 'line-through text-[#707582]' : 'font-semibold'}>{tk.title}</div>
                  <div className="text-[11px] text-[#707582]">{tk.created_by} • {tk.status}</div>
                </div>
                {tk.status !== 'done' && (
                  <button type="button" onClick={() => onToggleTask(tk.id, 'done')} className="text-emerald-700 font-semibold">
                    <CheckCircle2 className="w-4 h-4" />
                  </button>
                )}
              </div>
            ))}
            <div className="flex gap-1.5 pt-2 border-t border-[#F0F1F4]">
              <input placeholder="New follow-up task..." value={taskTitle} onChange={(e) => setTaskTitle(e.target.value)} className="flex-1 border rounded-lg px-2 py-1" />
              <button
                type="button"
                onClick={async () => {
                  if (!taskTitle.trim()) return
                  await onAddTask(acct.id, taskTitle.trim())
                  setTaskTitle('')
                }}
                className="px-2.5 py-1 rounded-lg bg-[#304BFF] text-white font-semibold"
              >
                Queue
              </button>
            </div>
          </div>
        </div>

        {/* Merged Timeline */}
        <div className="rounded-xl border border-[#E6E7EB] p-4 space-y-2 text-xs">
          <div className="font-bold text-[#171923]">Merged Timeline</div>
          {(profile.timeline || []).map((item) => (
            <div key={`${item.kind}-${item.id}`} className="border-l-2 border-[#304BFF]/40 pl-3 py-1">
              <div className="flex items-center gap-2 text-[11px] text-[#707582]">
                <span className="font-bold uppercase text-[#171923]">{item.type}</span>
                <span>{new Date(item.at).toLocaleString()}</span>
              </div>
              <div className="text-[#3F4552] whitespace-pre-wrap">{item.body}</div>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

export function PipelineTab({ data, loading, onChangeStage, onOpenProfile }) {
  if (loading && !data) return <div className="p-8 text-sm text-[#707582]">Loading CRM pipeline...</div>
  if (!data) return <div className="p-8 text-sm text-[#707582]">Pipeline unavailable.</div>

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between text-xs text-[#4F5565]">
        <span>Total Pipeline Accounts: <strong>{data.total_accounts || 0}</strong></span>
        <span>Total Pipeline MRR: <strong>{formatKES(data.total_pipeline_mrr)}</strong></span>
      </div>
      <div className="flex gap-3 overflow-x-auto pb-4">
        {(data.columns || []).map((col) => (
          <div key={col.stage} className="min-w-[230px] max-w-[230px] rounded-2xl border border-[#E6E7EB] bg-[#F5F5F0]/70 p-3 space-y-2.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-bold uppercase text-[#171923]">{col.stage} ({col.count})</span>
              <span className="text-[11px] font-semibold text-[#304BFF]">{formatKES(col.mrr_kes)}</span>
            </div>
            <div className="space-y-2">
              {(col.cards || []).map((card) => (
                <div key={card.id} className="rounded-xl border border-[#E6E7EB] bg-white p-3 shadow-sm space-y-1.5 text-xs">
                  <button type="button" onClick={() => onOpenProfile(card.id)} className="font-bold text-[#171923] hover:text-[#304BFF] text-left">
                    {card.name}
                  </button>
                  <div className="flex items-center justify-between gap-1">
                    <span className="text-[11px] text-[#707582]">{card.plan || 'lead'}</span>
                    <HealthBadge health={card.health} />
                  </div>
                  <div className="text-[11px] text-[#707582]">
                    {card.days_since_activity !== null && card.days_since_activity !== undefined ? `${card.days_since_activity}d since activity` : 'New'}
                  </div>
                  <select
                    aria-label={`Move ${card.name} stage`}
                    value={card.stage}
                    onChange={(e) => {
                      const next = e.target.value
                      if (next === card.stage) return
                      const reason = window.prompt(`Reason for moving ${card.name} to ${next}:`)
                      if (!reason || reason.trim().length < 3) return
                      let lr = ''
                      if (next === 'lost') {
                        lr = window.prompt('Lost reason (required):') || ''
                        if (!lr.trim()) return
                      }
                      onChangeStage(card.id, next, reason.trim(), lr.trim())
                    }}
                    className="w-full border border-[#E6E7EB] rounded-lg px-1.5 py-1 text-[11px] bg-white"
                  >
                    {STAGES.map((st) => <option key={st} value={st}>{st}</option>)}
                  </select>
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}

export function TasksTab({ data, loading, scope, setScope, onUpdateStatus }) {
  const items = data?.items || []
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        {[
          ['all', 'All Open'],
          ['mine', 'Mine'],
          ['due_today', 'Due Today'],
          ['overdue', 'Overdue'],
        ].map(([k, lbl]) => (
          <button
            key={k}
            type="button"
            onClick={() => setScope(k)}
            className={`px-3 py-1.5 rounded-xl text-xs font-semibold border ${scope === k ? 'bg-[#304BFF] text-white border-[#304BFF]' : 'bg-white text-[#4F5565] border-[#E6E7EB]'}`}
          >
            {lbl}
          </button>
        ))}
      </div>
      <div className="rounded-2xl border border-[#E6E7EB] bg-white shadow-sm overflow-x-auto">
        {loading && items.length === 0 ? (
          <div className="p-8 text-xs text-[#707582]">Loading tasks...</div>
        ) : items.length === 0 ? (
          <div className="p-8 text-xs text-[#707582]">No tasks match this filter.</div>
        ) : (
          <table className="w-full text-xs text-left">
            <thead className="bg-[#F5F5F0]/70 text-[#707582] border-b border-[#E6E7EB]">
              <tr><th className="py-2.5 px-4">Task</th><th className="py-2.5 px-3">Account</th><th className="py-2.5 px-3">Assignee</th><th className="py-2.5 px-3">Due</th><th className="py-2.5 px-3">Status</th><th className="py-2.5 px-4">Actions</th></tr>
            </thead>
            <tbody className="divide-y divide-[#F0F1F4]">
              {items.map((tk) => (
                <tr key={tk.id}>
                  <td className="py-2.5 px-4 font-semibold text-[#171923]">{tk.title}</td>
                  <td className="py-2.5 px-3">{tk.account_name}</td>
                  <td className="py-2.5 px-3">{tk.assignee_email || '—'}</td>
                  <td className={`py-2.5 px-3 ${tk.overdue ? 'text-rose-700 font-bold' : ''}`}>{tk.due_at ? new Date(tk.due_at).toLocaleDateString() : '—'}</td>
                  <td className="py-2.5 px-3">{tk.status}</td>
                  <td className="py-2.5 px-4 space-x-2">
                    {tk.status !== 'done' && (
                      <button type="button" onClick={() => onUpdateStatus(tk.id, 'done')} className="text-emerald-700 font-semibold hover:underline">Mark Done</button>
                    )}
                    {tk.status === 'open' && (
                      <button type="button" onClick={() => onUpdateStatus(tk.id, 'snoozed')} className="text-amber-700 font-semibold hover:underline">Snooze</button>
                    )}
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
