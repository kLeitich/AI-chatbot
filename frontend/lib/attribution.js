const STORAGE_KEY = 'booka_first_touch_attribution'
const TTL_MS = 30 * 24 * 60 * 60 * 1000
const TAG_RE = /^[a-z0-9_-]{1,40}$/

export function sanitizeAttributionValue(raw) {
  if (!raw || typeof raw !== 'string') return ''
  const clean = raw.trim().toLowerCase()
  return TAG_RE.test(clean) ? clean : ''
}

export function captureFirstTouchAttribution() {
  if (typeof window === 'undefined') return null
  try {
    const existingRaw = window.localStorage.getItem(STORAGE_KEY)
    if (existingRaw) {
      const existing = JSON.parse(existingRaw)
      if (existing && typeof existing.expires_at === 'number' && existing.expires_at > Date.now()) {
        return existing
      }
      window.localStorage.removeItem(STORAGE_KEY)
    }
    const params = new URLSearchParams(window.location.search || '')
    const utmSource = sanitizeAttributionValue(params.get('utm_source'))
    const utmMedium = sanitizeAttributionValue(params.get('utm_medium'))
    const utmCampaign = sanitizeAttributionValue(params.get('utm_campaign'))
    const ref = sanitizeAttributionValue(params.get('ref'))
    if (!utmSource && !utmMedium && !utmCampaign && !ref) {
      return null
    }
    const payload = {
      signup_source: utmSource || 'direct',
      signup_medium: utmMedium,
      signup_campaign: utmCampaign,
      signup_ref: ref,
      expires_at: Date.now() + TTL_MS,
    }
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(payload))
    return payload
  } catch {
    return null
  }
}

export function getStoredFirstTouchAttribution() {
  if (typeof window === 'undefined') return null
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed.expires_at !== 'number' || parsed.expires_at <= Date.now()) {
      window.localStorage.removeItem(STORAGE_KEY)
      return null
    }
    return {
      signup_source: sanitizeAttributionValue(parsed.signup_source) || 'direct',
      signup_medium: sanitizeAttributionValue(parsed.signup_medium),
      signup_campaign: sanitizeAttributionValue(parsed.signup_campaign),
      signup_ref: sanitizeAttributionValue(parsed.signup_ref),
    }
  } catch {
    return null
  }
}

export function getFirstTouchAttribution() {
  return getStoredFirstTouchAttribution() || { signup_source: 'direct', signup_medium: '', signup_campaign: '', signup_ref: '' }
}
