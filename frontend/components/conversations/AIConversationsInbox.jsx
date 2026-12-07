"use client"

import { useEffect, useMemo, useState } from 'react'
import {
  Bot,
  CalendarCheck2,
  Clock,
  Headset,
  MapPin,
  MessageSquareText,
  Phone,
  Search,
  Send,
  Sparkles,
  Stethoscope,
  UserRoundCheck,
  Wand2,
} from 'lucide-react'
import { clinicApi } from '../../services/clinicApi'
import { DEMO_CONVERSATIONS, QUICK_SLOTS } from '../../mock-data/clinicalData'
import ClinicLogo from '../common/ClinicLogo'

function buildThreadMessages(session) {
  if (Array.isArray(session.messages) && session.messages.length > 0) {
    return session.messages
  }
  const msgs = []
  if (session.last_user_message) {
    msgs.push({
      id: `${session.session_id}-u`,
      sender: 'patient',
      text: session.last_user_message,
      time: session.updated_at
        ? new Date(session.updated_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
        : 'Now',
    })
  }
  if (session.last_ai_message) {
    msgs.push({
      id: `${session.session_id}-ai`,
      sender: session.human_handover ? 'human' : 'ai',
      text: session.last_ai_message,
      time: session.updated_at
        ? new Date(session.updated_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
        : 'Now',
      slots: QUICK_SLOTS.slice(0, 3),
    })
  }
  return msgs
}

export default function AIConversationsInbox({
  tenant,
  clinicName = '',
  clinicLogoUrl = '',
  liveSessions = [],
  onSessionsChange,
  onCreateBookingFromIntent,
}) {
  const [filterMode, setFilterMode] = useState('all')
  const [search, setSearch] = useState('')
  const [localDemoSessions, setLocalDemoSessions] = useState(DEMO_CONVERSATIONS)
  const [customReplies, setCustomReplies] = useState({})
  const [liveMessagesMap, setLiveMessagesMap] = useState({})
  const [composerText, setComposerText] = useState('')
  const [busySessionId, setBusySessionId] = useState(null)
  const [sendingReply, setSendingReply] = useState(false)
  const [selectedSlot, setSelectedSlot] = useState('')

  const usingDemo = liveSessions.length === 0
  const sessions = usingDemo ? localDemoSessions : liveSessions

  const [selectedId, setSelectedId] = useState(sessions[0]?.session_id || null)

  useEffect(() => {
    if (!selectedId && sessions.length > 0) {
      setSelectedId(sessions[0].session_id)
    } else if (selectedId && !sessions.some((s) => s.session_id === selectedId) && sessions.length > 0) {
      setSelectedId(sessions[0].session_id)
    }
  }, [sessions, selectedId])

  useEffect(() => {
    if (usingDemo || !tenant || !selectedId) return
    let cancelled = false
    clinicApi
      .listChatwootMessages(tenant, selectedId)
      .then((msgs) => {
        if (!cancelled && Array.isArray(msgs) && msgs.length > 0) {
          setLiveMessagesMap((prev) => ({ ...prev, [selectedId]: msgs }))
        }
      })
      .catch(() => {})
    clinicApi.markChatwootSessionRead(tenant, selectedId).catch(() => {})
    return () => {
      cancelled = true
    }
  }, [usingDemo, tenant, selectedId])

  const filteredSessions = useMemo(() => {
    const q = search.trim().toLowerCase()
    return sessions.filter((s) => {
      if (filterMode === 'ai' && s.human_handover) return false
      if (filterMode === 'handover' && !s.human_handover) return false
      if (filterMode === 'awaiting' && !s.awaiting_confirmation) return false
      if (!q) return true
      return (
        (s.patient_name || '').toLowerCase().includes(q) ||
        (s.patient_phone || '').toLowerCase().includes(q) ||
        (s.current_intent || '').toLowerCase().includes(q) ||
        (s.last_user_message || '').toLowerCase().includes(q)
      )
    })
  }, [sessions, filterMode, search])

  const activeSession = useMemo(() => {
    return sessions.find((s) => s.session_id === selectedId) || filteredSessions[0] || null
  }, [sessions, filteredSessions, selectedId])

  const activeMessages = useMemo(() => {
    if (!activeSession) return []
    const dbMsgs = liveMessagesMap[activeSession.session_id]
    const base = Array.isArray(dbMsgs) && dbMsgs.length > 0 ? dbMsgs.map((m) => ({
      id: m.id,
      sender: m.sender,
      text: m.text,
      time: m.created_at ? new Date(m.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : 'Now',
    })) : buildThreadMessages(activeSession)
    const extra = customReplies[activeSession.session_id] || []
    return [...base, ...extra]
  }, [activeSession, liveMessagesMap, customReplies])

  const handleToggleHandover = async (session) => {
    const isCurrentlyHandover = !!session.human_handover
    setBusySessionId(session.session_id)
    try {
      if (usingDemo) {
        setLocalDemoSessions((prev) =>
          prev.map((item) =>
            item.session_id === session.session_id
              ? {
                  ...item,
                  human_handover: !isCurrentlyHandover,
                  ai_enabled: isCurrentlyHandover,
                  workflow_state: isCurrentlyHandover ? 'initial' : 'human_handover',
                }
              : item
          )
        )
      } else {
        const updated = isCurrentlyHandover
          ? await clinicApi.resumeAISession(tenant, session.session_id)
          : await clinicApi.handoverSession(tenant, session.session_id)
        onSessionsChange?.(
          liveSessions.map((item) =>
            item.session_id === session.session_id ? updated : item
          )
        )
      }
    } catch {
      // Preserve clean state on network failure
    } finally {
      setBusySessionId(null)
    }
  }

  const handleSendReply = async (e) => {
    e.preventDefault()
    if (!activeSession || !composerText.trim() || sendingReply) return
    const text = composerText.trim()
    setComposerText('')

    if (usingDemo) {
      const msg = {
        id: `reply-${Date.now()}`,
        sender: 'human',
        text,
        time: new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
      }
      setCustomReplies((prev) => ({
        ...prev,
        [activeSession.session_id]: [...(prev[activeSession.session_id] || []), msg],
      }))
      return
    }

    setSendingReply(true)
    try {
      const res = await clinicApi.replyChatwootSession(tenant, activeSession.session_id, text)
      const savedMsg = res?.message
      const updatedSess = res?.session
      const uiMsg = {
        id: savedMsg?.id || `reply-${Date.now()}`,
        sender: savedMsg?.sender || 'human',
        text: savedMsg?.text || text,
        time: new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
      }
      setCustomReplies((prev) => ({
        ...prev,
        [activeSession.session_id]: [...(prev[activeSession.session_id] || []), uiMsg],
      }))
      if (updatedSess) {
        onSessionsChange?.(
          liveSessions.map((item) =>
            item.session_id === activeSession.session_id ? updatedSess : item
          )
        )
      }
    } catch {
      setCustomReplies((prev) => ({
        ...prev,
        [activeSession.session_id]: [
          ...(prev[activeSession.session_id] || []),
          {
            id: `reply-${Date.now()}`,
            sender: 'human',
            text,
            time: new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
          },
        ],
      }))
    } finally {
      setSendingReply(false)
    }
  }

  const handleSuggestReply = () => {
    if (!activeSession) return
    const doc = activeSession.selected_doctor_name || 'our specialist'
    const slot = selectedSlot || activeSession.selected_time || '10:30'
    setComposerText(
      `Hi ${activeSession.patient_name || 'there'}, I have reserved ${slot} with ${doc}. Please reply CONFIRM to lock in your visit!`
    )
  }

  const readinessScore = activeSession?.selected_doctor_name ? 92 : 76
  const filledBars = Math.round((readinessScore / 100) * 16)

  return (
    <div className="space-y-4" data-testid="ai-conversations-inbox">
      {/* Header Banner */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[#E6E7EB] bg-white px-5 py-4 shadow-card">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#D6FF3D] text-[#171923]">
            <MessageSquareText className="h-5 w-5" />
          </div>
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-base font-bold text-[#171923]">AI Conversations (WhatsApp Inbox)</h2>
              <span className="rounded-full bg-[#D6FF3D] px-2 py-0.5 text-[10px] font-bold text-[#171923]">
                {usingDemo ? 'Interactive Preview' : 'Live Synced'}
              </span>
            </div>
            <p className="text-xs text-[#707582]">
              Monitor AI WhatsApp chats, pick available time slots, take over conversations, and confirm bookings.
            </p>
          </div>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {[
            { id: 'all', label: `All (${sessions.length})` },
            { id: 'ai', label: 'AI Handled' },
            { id: 'handover', label: 'Needs Human' },
            { id: 'awaiting', label: 'Awaiting Confirmation' },
          ].map((chip) => (
            <button
              key={chip.id}
              type="button"
              onClick={() => setFilterMode(chip.id)}
              className={`rounded-xl px-3 py-1.5 text-xs font-semibold transition-colors ${
                filterMode === chip.id
                  ? 'bg-[#304BFF] text-white'
                  : 'bg-[#F5F5F0] text-[#171923] hover:bg-[#E6E7EB]/60'
              }`}
            >
              {chip.label}
            </button>
          ))}
        </div>
      </div>

      {/* 3-Panel Support Workspace */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 min-h-[620px]">
        {/* Left Panel: Conversation List */}
        <section className="lg:col-span-3 rounded-2xl border border-[#E6E7EB] bg-white shadow-card flex flex-col overflow-hidden">
          <div className="p-3 border-b border-[#E6E7EB]">
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#707582]" />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search phone or patient..."
                className="w-full rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] pl-8 pr-3 py-2 text-xs text-[#171923] focus:border-[#304BFF] focus:bg-white focus:outline-none"
              />
            </div>
          </div>

          <div className="flex-1 overflow-y-auto divide-y divide-[#E6E7EB]">
            {filteredSessions.length === 0 ? (
              <p className="p-6 text-center text-xs text-[#707582]">No matching conversations.</p>
            ) : (
              filteredSessions.map((sess) => {
                const isSelected = activeSession?.session_id === sess.session_id
                return (
                  <button
                    key={sess.session_id}
                    type="button"
                    onClick={() => {
                      setSelectedId(sess.session_id)
                      setSelectedSlot(sess.selected_time || '')
                    }}
                    className={`w-full p-3.5 text-left transition-colors ${
                      isSelected ? 'bg-[#EEF1FF]/75 border-l-4 border-l-[#304BFF]' : 'hover:bg-[#F5F5F0]/70'
                    }`}
                  >
                    <div className="flex items-start gap-2.5">
                      <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#142157] text-[11px] font-bold text-[#D6FF3D]">
                        {(sess.patient_name || sess.patient_phone || 'WA').slice(0, 2).toUpperCase()}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center justify-between gap-2">
                          <span className="truncate text-xs font-bold text-[#171923]">
                            {sess.patient_name || sess.patient_phone || 'Patient'}
                          </span>
                          <span className="text-[10px] text-[#707582] shrink-0">
                            {sess.updated_at
                              ? new Date(sess.updated_at).toLocaleTimeString([], {
                                  hour: '2-digit',
                                  minute: '2-digit',
                                })
                              : 'Active'}
                          </span>
                        </div>
                        <p className="truncate text-[11px] text-[#707582] mt-0.5">
                          {sess.last_user_message || sess.current_intent || 'WhatsApp inquiry'}
                        </p>
                        <div className="mt-2 flex items-center justify-between gap-2">
                          <span
                            className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-bold ${
                              sess.human_handover
                                ? 'bg-amber-100 text-amber-800'
                                : 'bg-[#D6FF3D] text-[#171923]'
                            }`}
                          >
                            {sess.human_handover ? (
                              <>
                                <Headset className="h-2.5 w-2.5" />
                                Handover
                              </>
                            ) : (
                              <>
                                <Sparkles className="h-2.5 w-2.5" />
                                AI
                              </>
                            )}
                          </span>
                          {sess.unread_count > 0 && (
                            <span className="flex h-4 min-w-[16px] items-center justify-center rounded-full bg-[#304BFF] px-1 text-[10px] font-bold text-white">
                              {sess.unread_count}
                            </span>
                          )}
                        </div>
                      </div>
                    </div>
                  </button>
                )
              })
            )}
          </div>
        </section>

        {/* Middle Panel: Chat Thread + Interactive Slot Chips + Takeover */}
        <section className="lg:col-span-5 rounded-2xl border border-[#E6E7EB] bg-white shadow-card flex flex-col overflow-hidden">
          {!activeSession ? (
            <div className="flex-1 grid place-items-center p-8 text-center text-xs text-[#707582]">
              Select a conversation on the left to inspect transcript and booking intent.
            </div>
          ) : (
            <>
              {/* Transcript Header */}
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#E6E7EB] px-4 py-3.5">
                <div className="flex items-center gap-2.5">
                  <div className="flex h-9 w-9 items-center justify-center rounded-full bg-[#304BFF] text-xs font-bold text-white">
                    {(activeSession.patient_name || 'PT').slice(0, 2).toUpperCase()}
                  </div>
                  <div>
                    <div className="flex items-center gap-2">
                      <h3 className="text-sm font-bold text-[#171923]">
                        {activeSession.patient_name || 'WhatsApp Contact'}
                      </h3>
                      <span
                        className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${
                          activeSession.human_handover
                            ? 'bg-amber-100 text-amber-800'
                            : 'bg-[#D6FF3D] text-[#171923]'
                        }`}
                      >
                        {activeSession.human_handover ? 'Human Mode' : 'AI Active'}
                      </span>
                    </div>
                    <div className="text-[11px] text-[#707582]">
                      {activeSession.patient_phone || 'Connected via WhatsApp'}
                    </div>
                  </div>
                </div>

                <button
                  type="button"
                  disabled={busySessionId === activeSession.session_id}
                  onClick={() => handleToggleHandover(activeSession)}
                  className={`inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-semibold transition-colors ${
                    activeSession.human_handover
                      ? 'bg-[#D6FF3D] text-[#171923] hover:brightness-95'
                      : 'bg-[#304BFF] text-white hover:bg-[#243CE0]'
                  }`}
                >
                  {activeSession.human_handover ? (
                    <>
                      <Bot className="h-3.5 w-3.5" />
                      Resume AI Receptionist
                    </>
                  ) : (
                    <>
                      <UserRoundCheck className="h-3.5 w-3.5" />
                      Take Over Conversation
                    </>
                  )}
                </button>
              </div>

              {/* Handover Banner (Image 1 callout card style) */}
              {activeSession.human_handover && (
                <div className="m-3 mb-0 rounded-xl border border-amber-200 bg-amber-50 px-3.5 py-2.5 text-xs text-amber-950 flex items-center justify-between gap-2">
                  <div>
                    <div className="font-bold">Human Staff Handover Assigned</div>
                    <div className="text-[11px] text-amber-800">
                      {activeSession.handover_reason || 'Patient requested direct staff follow-up.'}
                    </div>
                  </div>
                </div>
              )}

              {/* Messages */}
              <div className="flex-1 overflow-y-auto bg-[#F5F5F0]/70 p-4 space-y-3">
                {activeMessages.map((msg, idx) => {
                  const isPatient = msg.sender === 'patient'
                  const showInteractiveSlots =
                    !isPatient && idx === activeMessages.length - 1
                  return (
                    <div
                      key={msg.id}
                      className={`flex flex-col ${isPatient ? 'items-start' : 'items-end'}`}
                    >
                      <div className="mb-1 flex items-center gap-1.5 text-[10px] font-semibold text-[#707582]">
                        {!isPatient && clinicLogoUrl && (
                          <ClinicLogo
                            logoUrl={clinicLogoUrl}
                            clinicName={clinicName || 'Clinic'}
                            className="h-4 w-4 rounded-md"
                            iconClassName="h-2.5 w-2.5"
                          />
                        )}
                        {!isPatient && msg.sender === 'ai' && (
                          <span className="rounded bg-[#D6FF3D] px-1.5 py-0.5 text-[9px] font-bold text-[#171923]">
                            AI Draft
                          </span>
                        )}
                        <span>
                          {isPatient
                            ? activeSession.patient_name || 'Patient'
                            : msg.sender === 'ai'
                              ? clinicName || 'Booka AI'
                              : 'Staff Agent'}
                        </span>
                        <span>• {msg.time}</span>
                      </div>
                      <div
                        className={`max-w-[85%] rounded-2xl px-3.5 py-2.5 text-xs leading-relaxed ${
                          isPatient
                            ? 'bg-white border border-[#E6E7EB] text-[#171923] shadow-xs'
                            : 'bg-[#EEF1FF] border border-[#BECBFF] text-[#171923]'
                        }`}
                      >
                        <p>{msg.text}</p>
                        {showInteractiveSlots && (
                          <div className="mt-2.5 pt-2 border-t border-[#BECBFF]/70 flex flex-wrap gap-1.5">
                            {QUICK_SLOTS.slice(0, 3).map((slot) => (
                              <button
                                key={slot}
                                type="button"
                                onClick={() => setSelectedSlot(slot)}
                                className={`rounded-lg px-2.5 py-1 text-[11px] font-bold tabular-nums transition ${
                                  (selectedSlot || activeSession.selected_time) === slot
                                    ? 'bg-[#304BFF] text-white'
                                    : 'bg-white text-[#304BFF] border border-[#BECBFF] hover:bg-[#304BFF] hover:text-white'
                                }`}
                              >
                                {slot}
                              </button>
                            ))}
                          </div>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>

              {/* Composer + Suggest Reply pill (Image 1) */}
              <form
                onSubmit={handleSendReply}
                className="border-t border-[#E6E7EB] bg-white p-3 space-y-2"
              >
                <div className="flex items-center justify-between">
                  <button
                    type="button"
                    onClick={handleSuggestReply}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-[#EEF1FF] px-2.5 py-1 text-[11px] font-semibold text-[#304BFF] hover:bg-[#DCE3FF] transition-colors"
                  >
                    <Wand2 className="h-3 w-3" />
                    Suggest Reply
                  </button>
                  <span className="text-[10px] text-[#707582]">WhatsApp Connected</span>
                </div>
                <div className="flex items-center gap-2">
                  <input
                    value={composerText}
                    onChange={(e) => setComposerText(e.target.value)}
                    placeholder="Write a staff reply to patient..."
                    className="flex-1 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-3 py-2 text-xs text-[#171923] focus:border-[#304BFF] focus:bg-white focus:outline-none"
                  />
                  <button
                    type="submit"
                    className="inline-flex items-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-3.5 py-2 text-xs font-semibold text-white"
                  >
                    <Send className="h-3.5 w-3.5" />
                    Send
                  </button>
                </div>
              </form>
            </>
          )}
        </section>

        {/* Right Panel: Patient Profile Cover + Readiness Gauge + Booking Intent (Images 1, 3, 4) */}
        <section className="lg:col-span-4 rounded-2xl border border-[#E6E7EB] bg-white shadow-card flex flex-col overflow-hidden justify-between">
          {!activeSession ? (
            <div className="grid place-items-center h-full p-6 text-xs text-[#707582]">
              No conversation selected.
            </div>
          ) : (
            <>
              <div>
                {/* Top Cobalt Banner + Overlapping Avatar (Image 1 inspired) */}
                <div className="h-16 bg-gradient-to-r from-[#142157] to-[#304BFF]" />
                <div className="px-5 pb-4">
                  <div className="-mt-7 flex items-end justify-between gap-2 mb-3">
                    <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-[#D6FF3D] text-base font-bold text-[#171923] ring-4 ring-white shadow-sm">
                      {(activeSession.patient_name || 'PT').slice(0, 2).toUpperCase()}
                    </div>
                    <span className="rounded-full bg-[#EEF1FF] px-2.5 py-0.5 text-[11px] font-bold text-[#304BFF]">
                      {activeSession.workflow_state || 'active'}
                    </span>
                  </div>
                  <h3 className="text-base font-bold text-[#171923]">
                    {activeSession.patient_name || 'Walk-in Lead'}
                  </h3>
                  <div className="flex items-center gap-1.5 text-xs text-[#707582] mt-0.5">
                    <Phone className="h-3.5 w-3.5 text-[#304BFF]" />
                    <span>{activeSession.patient_phone || 'Not shared'}</span>
                  </div>

                  {/* Segmented Booking Readiness Bar (Image 1 inspired) */}
                  <div className="mt-4 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] p-3">
                    <div className="flex items-center justify-between text-[11px] font-semibold mb-1.5">
                      <span className="text-[#707582]">Booking Readiness</span>
                      <span className="text-[#304BFF] tabular-nums">{readinessScore}%</span>
                    </div>
                    <div className="grid grid-cols-16 gap-1">
                      {Array.from({ length: 16 }, (_, idx) => (
                        <div
                          key={idx}
                          className={`h-2.5 rounded-xs ${
                            idx < filledBars ? 'bg-[#304BFF]' : 'bg-[#E6E7EB]'
                          }`}
                        />
                      ))}
                    </div>
                  </div>

                  {/* Extracted Appointment Intent */}
                  <div className="mt-4 pt-3 border-t border-[#E6E7EB]">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-[#707582] mb-2.5">
                      Extracted Appointment Intent
                    </div>
                    <dl className="space-y-2 text-xs">
                      <div className="flex items-center justify-between gap-2">
                        <dt className="text-[#707582]">Intent</dt>
                        <dd className="font-semibold text-[#171923]">
                          {activeSession.current_intent || 'Schedule Appointment'}
                        </dd>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <dt className="flex items-center gap-1 text-[#707582]">
                          <MapPin className="h-3.5 w-3.5" /> Selected Clinic
                        </dt>
                        <dd className="font-semibold text-[#171923]">
                          {activeSession.selected_branch_name || 'Main Clinic'}
                        </dd>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <dt className="flex items-center gap-1 text-[#707582]">
                          <Stethoscope className="h-3.5 w-3.5" /> Preferred Doctor
                        </dt>
                        <dd className="font-semibold text-[#304BFF]">
                          {activeSession.selected_doctor_name || 'Any Available'}
                        </dd>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <dt className="flex items-center gap-1 text-[#707582]">
                          <Clock className="h-3.5 w-3.5" /> Preferred Date
                        </dt>
                        <dd className="font-semibold text-[#171923] tabular-nums">
                          {activeSession.selected_date || new Date().toISOString().slice(0, 10)}
                        </dd>
                      </div>
                    </dl>
                  </div>

                  {/* Slot Selector */}
                  <div className="mt-4 pt-3 border-t border-[#E6E7EB]">
                    <div className="text-xs font-bold text-[#171923] mb-2">Available Slots</div>
                    <div className="flex flex-wrap gap-1.5">
                      {QUICK_SLOTS.map((slot) => {
                        const active = (selectedSlot || activeSession.selected_time) === slot
                        return (
                          <button
                            key={slot}
                            type="button"
                            onClick={() => setSelectedSlot(slot)}
                            className={`rounded-lg border px-2.5 py-1 text-[11px] font-bold tabular-nums transition-colors ${
                              active
                                ? 'bg-[#304BFF] border-[#304BFF] text-white'
                                : 'bg-[#F5F5F0] border-[#E6E7EB] text-[#171923] hover:bg-[#EEF1FF]'
                            }`}
                          >
                            {slot}
                          </button>
                        )
                      })}
                    </div>
                  </div>
                </div>
              </div>

              <div className="p-5 pt-0">
                <button
                  type="button"
                  onClick={() =>
                    onCreateBookingFromIntent?.({
                      patient_name: activeSession.patient_name || '',
                      phone: activeSession.patient_phone || '',
                      doctor: activeSession.selected_doctor_name || '',
                      date: activeSession.selected_date || new Date().toISOString().slice(0, 10),
                      time: selectedSlot || activeSession.selected_time || '10:30',
                      reason: activeSession.selected_reason || '',
                    })
                  }
                  className="w-full inline-flex items-center justify-center gap-2 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-4 py-2.5 text-xs font-semibold text-white shadow-sm"
                >
                  <CalendarCheck2 className="h-4 w-4" />
                  Confirm Booking
                </button>
              </div>
            </>
          )}
        </section>
      </div>
    </div>
  )
}
