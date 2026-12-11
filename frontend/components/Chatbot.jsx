"use client"
import { useEffect, useRef, useState } from 'react'
import { RotateCcw, Send, ShieldCheck } from 'lucide-react'
import api from '../lib/api'
import ClinicLogo from './common/ClinicLogo'
import { useClinicFavicon } from '../lib/useClinicFavicon'

const QUICK_PROMPTS = [
  'Book a consultation tomorrow morning',
  'Which doctors are available this week?',
  'Check available afternoon slots',
]

function Toast({ text, onClose }) {
  useEffect(() => {
    const id = setTimeout(onClose, 2500)
    return () => clearTimeout(id)
  }, [onClose])
  return (
    <div className="fixed top-4 right-4 rounded-xl bg-[#142157] text-white px-4 py-2.5 text-xs font-semibold shadow-elevated z-50 border border-white/10">
      {text}
    </div>
  )
}

function EmergencyCard({ text, emergencyNumber }) {
  const rawClinic = emergencyNumber && emergencyNumber.trim() ? emergencyNumber.trim() : ''
  const cleanClinic = rawClinic.replace(/[\s-]/g, '')

  const buttons = []
  if (
    cleanClinic &&
    cleanClinic !== '999' &&
    cleanClinic !== '112' &&
    cleanClinic !== '+999' &&
    cleanClinic !== '+112'
  ) {
    buttons.push({
      href: `tel:${cleanClinic}`,
      label: `📞 Call Clinic (${rawClinic})`,
      className:
        'inline-flex items-center gap-2 px-4 py-2 bg-white text-red-800 font-bold rounded-lg shadow hover:bg-red-50 text-sm focus:outline-none focus:ring-2 focus:ring-white transition',
    })
  }

  buttons.push({
    href: 'tel:999',
    label: '📞 Call 999',
    className:
      'inline-flex items-center gap-2 px-4 py-2 bg-white text-red-800 font-bold rounded-lg shadow hover:bg-red-50 text-sm focus:outline-none focus:ring-2 focus:ring-white transition',
  })

  buttons.push({
    href: 'tel:112',
    label: '📞 Call 112',
    className:
      'inline-flex items-center gap-2 px-4 py-2 bg-red-900 text-white font-bold rounded-lg shadow hover:bg-red-950 text-sm border border-red-600 focus:outline-none focus:ring-2 focus:ring-white transition',
  })

  // Deduplicate by href
  const seen = new Set()
  const dedupedButtons = buttons.filter((b) => {
    if (seen.has(b.href)) return false
    seen.add(b.href)
    return true
  })

  return (
    <div className="w-full bg-red-700 text-white p-4 rounded-xl border-2 border-red-900 shadow-lg space-y-3" role="alert">
      <div className="flex items-center gap-2">
        <span className="text-2xl" aria-hidden="true">🚨</span>
        <h3 className="text-lg font-bold tracking-wide uppercase">Medical Emergency Detected</h3>
      </div>
      <p className="text-sm text-red-50 font-medium whitespace-pre-line leading-relaxed">{text}</p>
      <div className="pt-2 border-t border-red-600/60 flex flex-wrap gap-2">
        {dedupedButtons.map((btn) => (
          <a key={btn.href} href={btn.href} className={btn.className}>
            {btn.label}
          </a>
        ))}
      </div>
    </div>
  )
}

function MessageBubble({ role, text, emergency, emergencyNumber, clinicLogoUrl, clinicName }) {
  const isUser = role === 'user'

  if (emergency) {
    return (
      <div className="flex justify-start w-full my-2">
        <EmergencyCard text={text} emergencyNumber={emergencyNumber} />
      </div>
    )
  }

  return (
    <div className={`flex ${isUser ? 'justify-end' : 'justify-start'}`}>
      <div
        className={`max-w-[82%] px-4 py-3 text-sm leading-relaxed ${
          isUser
            ? 'rounded-2xl rounded-tr-sm bg-[#304BFF] text-white shadow-sm'
            : 'rounded-2xl rounded-tl-sm border border-[#E6E7EB] bg-white text-[#171923] shadow-xs'
        }`}
      >
        {!isUser && (
          <div className="mb-1.5 flex items-center gap-1.5 text-[10px] font-bold uppercase tracking-wider text-[#707582]">
            {clinicLogoUrl && (
              <ClinicLogo
                logoUrl={clinicLogoUrl}
                clinicName={clinicName}
                className="h-4 w-4 rounded-md"
                iconClassName="h-2.5 w-2.5"
              />
            )}
            <span>Clinic Desk</span>
          </div>
        )}
        <div className="whitespace-pre-line">{text}</div>
      </div>
    </div>
  )
}

const memoryStorage = {}

export function safeGetStorage(key) {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      return localStorage.getItem(key)
    }
  } catch {
    // In-memory fallback if storage access restricted (e.g. third-party iframe)
  }
  return memoryStorage[key] || null
}

export function safeSetStorage(key, val) {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      localStorage.setItem(key, val)
      return
    }
  } catch {
    // In-memory fallback
  }
  memoryStorage[key] = String(val)
}

export function safeRemoveStorage(key) {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      localStorage.removeItem(key)
    }
  } catch {
    // In-memory fallback
  }
  delete memoryStorage[key]
}

export default function Chatbot({
  tenant = 'default',
  publicConfig = null,
  initialContext = null,
  isEmbed = false,
}) {
  const clinicName = publicConfig?.name || 'our clinic'
  const clinicLogoUrl = publicConfig?.logo_url || ''
  const privacyUrl = publicConfig?.privacy_url
  useClinicFavicon(isEmbed ? '' : clinicLogoUrl)
  const greetingText = publicConfig?.name
    ? `Hi! Welcome to ${publicConfig.name}. I can book a doctor appointment for you. Tell me your details.`
    : 'Hi! I can book a doctor appointment. Tell me details.'
  const initialGreeting = { role: 'ai', text: greetingText }
  const [messages, setMessages] = useState([initialGreeting])
  const [input, setInput] = useState('')
  const [loading, setLoading] = useState(false)
  const [toast, setToast] = useState(null)
  const [sessionId, setSessionId] = useState('')
  const [consentAccepted, setConsentAccepted] = useState(false)
  const [consentError, setConsentError] = useState('')
  const bottomRef = useRef(null)
  const hasConsented = consentAccepted || messages.some((m) => m.role === 'user')

  useEffect(() => {
    if (!publicConfig?.name) return
    setMessages((prev) => {
      if (prev.length === 1 && prev[0].role === 'ai' && !prev[0].emergency) {
        const nextGreeting = `Hi! Welcome to ${publicConfig.name}. I can book a doctor appointment for you. Tell me your details.`
        if (prev[0].text !== nextGreeting) {
          return [{ role: 'ai', text: nextGreeting }]
        }
      }
      return prev
    })
  }, [publicConfig?.name])

  // Initialize sessionId from safe storage if previously established
  useEffect(() => {
    const k = 'chat_session_id_' + tenant
    const v = safeGetStorage(k)
    if (v) setSessionId(v)
  }, [tenant])

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [messages, loading])

  const startNewConversation = () => {
    setMessages([initialGreeting])
    setInput('')
    setSessionId('')
    setConsentAccepted(false)
    setConsentError('')
    safeRemoveStorage('chat_session_id_' + tenant)
  }

  const send = async () => {
    const userText = input.trim()
    if (!userText || loading) return
    if (!hasConsented) {
      setConsentError('Please agree to the scheduling and privacy notice before sending your first message.')
      return
    }
    setConsentError('')
    const isFirstUserMessage = messages.filter((m) => m.role === 'user').length === 0
    setMessages((prev) => [...prev, { role: 'user', text: userText }])
    setInput('')
    setLoading(true)
    try {
      const payload = { message: userText }
      if (sessionId) payload.session_id = sessionId
      if (isFirstUserMessage) {
        payload.consent_accepted = true
        if (publicConfig?.consent_policy_version) {
          payload.policy_version = publicConfig.consent_policy_version
        }
      }

      // Pass context on the first user message only
      const userMessageCount = messages.filter((m) => m.role === 'user').length
      if (userMessageCount === 0 && initialContext) {
        const ctx = {}
        const rawDoc = initialContext.doctor_id ?? initialContext.doctor
        if (rawDoc !== undefined && rawDoc !== null && rawDoc !== '') {
          const docId = Number(rawDoc)
          if (!isNaN(docId) && docId > 0) ctx.doctor_id = docId
        }
        const rawReason = initialContext.reason_id ?? initialContext.reason
        if (rawReason !== undefined && rawReason !== null && rawReason !== '') {
          const rId = Number(rawReason)
          if (!isNaN(rId) && rId > 0) ctx.reason_id = rId
        }
        if (initialContext.source && String(initialContext.source).trim()) {
          ctx.source = String(initialContext.source).trim()
        }
        if (initialContext.waiver_token && String(initialContext.waiver_token).trim()) {
          payload.waiver_token = String(initialContext.waiver_token).trim()
        }
        if (Object.keys(ctx).length > 0) {
          payload.context = ctx
        }
      }

      const res = await api.post(`/t/${tenant}/chat`, payload)
      const { message, reply, appointment, session_id, emergency, emergency_category, emergency_number } = res.data || {}
      if (session_id) {
        setSessionId(session_id)
        safeSetStorage('chat_session_id_' + tenant, session_id)
      }
      const aiText = reply || message || "Hmm, I didn’t catch that."
      const isEmergency = Boolean(emergency)

      setMessages((prev) => [
        ...prev,
        {
          role: 'ai',
          text: aiText,
          emergency: isEmergency,
          emergencyNumber: emergency_number || '999',
          emergencyCategory: emergency_category,
        },
      ])
      if (appointment) setToast('Appointment created!')
    } catch (e) {
      const errCode = e.response?.data?.code
      if (errCode === 'BOOKING_DISABLED' || errCode === 'NO_CREDITS' || errCode === 'TENANT_SUSPENDED') {
        const emNum = e.response?.data?.emergency_number || publicConfig?.emergency_number
        const baseText =
          e.response?.data?.message ||
          (errCode === 'BOOKING_DISABLED'
            ? 'Online booking is currently disabled for this clinic.'
            : 'Online booking is unavailable, please call the clinic.')
        setMessages((prev) => [
          ...prev,
          {
            role: 'ai',
            text: emNum && !String(baseText).includes(emNum) ? `${baseText} Emergency line: ${emNum}.` : baseText,
          },
        ])
      } else {
        setMessages((prev) => [
          ...prev,
          {
            role: 'ai',
            text: "I'm having trouble connecting right now. Please check your connection and try sending your message again.",
          },
        ])
      }
    } finally {
      setLoading(false)
    }
  }

  const onKey = (e) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      send()
    }
  }

  const showQuickPrompts = messages.length === 1 && !loading

  return (
    <div
      className={
        isEmbed
          ? 'w-full h-full flex flex-col bg-white'
          : 'max-w-3xl mx-auto w-full px-4 py-4 sm:py-6'
      }
    >
      <div
        className={`flex flex-col overflow-hidden bg-white border border-[#E6E7EB] ${
          isEmbed ? 'h-full rounded-none border-0' : 'rounded-2xl shadow-card'
        }`}
      >
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#E6E7EB] bg-white px-5 py-4">
          <div className="flex items-center gap-3 min-w-0">
            <ClinicLogo
              logoUrl={clinicLogoUrl}
              clinicName={publicConfig?.name || 'Clinic Appointment Desk'}
              className="h-10 w-10 rounded-xl"
              iconClassName="h-5 w-5"
            />
            <div className="min-w-0">
              <h1 className="truncate text-base sm:text-lg font-bold tracking-tight text-[#171923]">
                {publicConfig?.name ? publicConfig.name : 'Clinic Appointment Desk'}
              </h1>
              <div className="flex items-center gap-1.5 text-xs text-[#707582]">
                <span className="h-2 w-2 rounded-full bg-emerald-500" />
                <span>Online scheduling assistant • Instant booking</span>
              </div>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={startNewConversation}
              className="inline-flex items-center gap-1.5 rounded-xl border border-[#E6E7EB] bg-[#F5F5F0] px-3 py-2 text-xs font-semibold text-[#171923] hover:bg-[#E6E7EB]/70 transition"
            >
              <RotateCcw className="h-3.5 w-3.5 text-[#707582]" />
              <span>Start new conversation</span>
            </button>
          </div>
        </div>

        {/* Message Feed */}
        <div
          className={`bg-[#F5F5F0]/60 px-4 sm:px-5 py-5 overflow-y-auto space-y-3.5 ${
            isEmbed ? 'flex-1 min-h-[280px]' : 'h-[56vh] min-h-[380px]'
          }`}
        >
          {messages.map((m, i) => (
            <MessageBubble
              key={i}
              role={m.role}
              text={m.text}
              emergency={m.emergency}
              emergencyNumber={m.emergencyNumber}
              clinicLogoUrl={clinicLogoUrl}
              clinicName={clinicName}
            />
          ))}

          {showQuickPrompts && (
            <div className="pt-2 flex flex-wrap gap-2">
              {QUICK_PROMPTS.map((prompt) => (
                <button
                  key={prompt}
                  type="button"
                  onClick={() => setInput(prompt)}
                  className="rounded-full border border-[#E6E7EB] bg-white px-3.5 py-1.5 text-xs font-medium text-[#171923] hover:border-[#304BFF] hover:text-[#304BFF] shadow-xs transition"
                >
                  {prompt}
                </button>
              ))}
            </div>
          )}

          {loading && (
            <div className="flex justify-start">
              <div className="inline-flex items-center gap-1.5 rounded-2xl rounded-tl-sm border border-[#E6E7EB] bg-white px-4 py-3 shadow-xs">
                <span className="animate-pulse w-2 h-2 bg-[#304BFF] rounded-full" />
                <span className="animate-pulse w-2 h-2 bg-[#304BFF]/70 rounded-full" />
                <span className="animate-pulse w-2 h-2 bg-[#304BFF]/40 rounded-full" />
              </div>
            </div>
          )}
          <div ref={bottomRef} />
        </div>

        {/* Explicit Consent & Composer */}
        <div className="border-t border-[#E6E7EB] bg-white px-4 sm:px-5 py-3.5 space-y-2.5">
          {!hasConsented ? (
            <label
              data-testid="explicit-consent-box"
              className="flex items-start gap-2.5 rounded-xl border border-[#BECBFF] bg-[#EEF1FF]/60 p-3 text-xs text-[#171923] leading-relaxed cursor-pointer select-none"
            >
              <input
                type="checkbox"
                data-testid="consent-checkbox"
                checked={consentAccepted}
                onChange={(e) => {
                  setConsentAccepted(e.target.checked)
                  if (e.target.checked) setConsentError('')
                }}
                className="mt-0.5 h-4 w-4 rounded border-[#304BFF] text-[#304BFF] focus:ring-[#304BFF]"
              />
              <span>
                <strong>I agree</strong> that {clinicName} may process my name, preferred appointment time, and visit reason using an automated scheduling assistant.
                {privacyUrl && (
                  <>
                    {' '}
                    <a
                      href={privacyUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="underline text-[#304BFF] hover:text-[#243CE0] font-semibold"
                    >
                      Privacy Policy
                    </a>
                  </>
                )}
              </span>
            </label>
          ) : (
            <div className="flex items-center gap-2 text-[11px] text-[#707582]">
              <ShieldCheck className="h-3.5 w-3.5 text-emerald-600 shrink-0" />
              <span>
                Consent recorded for this session.
                {privacyUrl && (
                  <>
                    {' '}
                    <a
                      href={privacyUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="underline text-[#304BFF] hover:text-[#243CE0] font-semibold"
                    >
                      Privacy Policy
                    </a>
                  </>
                )}
              </span>
            </div>
          )}

          {consentError && (
            <div className="text-xs font-medium text-rose-700" role="alert">
              {consentError}
            </div>
          )}

          <div className="flex items-end gap-2.5">
            <textarea
              value={input}
              maxLength={1000}
              onKeyDown={onKey}
              onChange={(e) => setInput(e.target.value)}
              placeholder="e.g., Book me with Dr. Kim tomorrow at 10am for checkup"
              className="flex-1 resize-none rounded-xl border border-[#E6E7EB] bg-[#F5F5F0]/70 px-3.5 py-2.5 text-sm text-[#171923] placeholder:text-[#707582] focus:bg-white focus:outline-none focus:ring-2 focus:ring-[#304BFF]/25 focus:border-[#304BFF] transition"
              rows={2}
            />
            <button
              type="button"
              onClick={send}
              className="inline-flex items-center justify-center gap-1.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] px-5 py-3 text-sm font-semibold text-white shadow-sm disabled:opacity-50 transition shrink-0"
              disabled={loading || !hasConsented}
            >
              <Send className="h-4 w-4" />
              <span>Send</span>
            </button>
          </div>
        </div>
      </div>
      {toast && <Toast text={toast} onClose={() => setToast(null)} />}
    </div>
  )
}
