"use client"

import { useEffect } from 'react'

export const DEFAULT_FAVICON_URL = '/icon.svg'

export function isSafeLogoUrl(raw) {
  if (!raw || typeof raw !== 'string') return false
  const val = raw.trim()
  if (!val) return false
  const lower = val.toLowerCase()
  if (
    lower.startsWith('data:image/png;base64,') ||
    lower.startsWith('data:image/jpeg;base64,') ||
    lower.startsWith('data:image/jpg;base64,') ||
    lower.startsWith('data:image/webp;base64,') ||
    lower.startsWith('data:image/gif;base64,')
  ) {
    return true
  }
  if (lower.startsWith('https://') || lower.startsWith('/')) {
    return true
  }
  if (
    lower.startsWith('http://localhost') ||
    lower.startsWith('http://127.0.0.1')
  ) {
    return true
  }
  return false
}

export function notifyClinicBrandingUpdated(detail = {}) {
  if (typeof window !== 'undefined' && typeof window.dispatchEvent === 'function') {
    window.dispatchEvent(new CustomEvent('booka:clinic-branding-updated', { detail }))
  }
}

export function useClinicFavicon(logoUrl) {
  useEffect(() => {
    if (typeof document === 'undefined' || !document.head) return

    const safeHref = isSafeLogoUrl(logoUrl) ? logoUrl.trim() : DEFAULT_FAVICON_URL

    const applyIcon = (rel) => {
      let link = document.head.querySelector(`link[rel="${rel}"][data-clinic-favicon="true"]`)
      if (!link) {
        // Also reuse existing static icon link if present so browsers switch cleanly
        link = document.head.querySelector(`link[rel="${rel}"]`)
      }
      if (!link) {
        link = document.createElement('link')
        link.rel = rel
        document.head.appendChild(link)
      }
      link.setAttribute('data-clinic-favicon', 'true')
      link.href = safeHref
    }

    applyIcon('icon')
    applyIcon('shortcut icon')

    return () => {
      if (typeof document === 'undefined' || !document.head) return
      document.head
        .querySelectorAll('link[data-clinic-favicon="true"]')
        .forEach((node) => {
          node.href = DEFAULT_FAVICON_URL
        })
    }
  }, [logoUrl])
}

export async function compressLogoFile(file) {
  if (!file) throw new Error('No file selected')
  const allowed = ['image/png', 'image/jpeg', 'image/jpg', 'image/webp', 'image/gif']
  if (file.type && !allowed.includes(file.type.toLowerCase())) {
    throw new Error('Please upload a PNG, JPEG, WebP, or GIF image')
  }
  if (file.size > 2 * 1024 * 1024) {
    throw new Error('Logo image must be smaller than 2 MB')
  }

  const rawDataUrl = await new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('Failed to read image file'))
    reader.readAsDataURL(file)
  })

  if (typeof document === 'undefined') return rawDataUrl

  return new Promise((resolve) => {
    const img = new Image()
    img.onload = () => {
      try {
        const maxSize = 128
        const scale = Math.min(1, maxSize / Math.max(img.width || maxSize, img.height || maxSize))
        const w = Math.max(1, Math.round((img.width || maxSize) * scale))
        const h = Math.max(1, Math.round((img.height || maxSize) * scale))
        const canvas = document.createElement('canvas')
        canvas.width = w
        canvas.height = h
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          resolve(rawDataUrl)
          return
        }
        ctx.drawImage(img, 0, 0, w, h)
        resolve(canvas.toDataURL('image/png'))
      } catch {
        resolve(rawDataUrl)
      }
    }
    img.onerror = () => resolve(rawDataUrl)
    img.src = rawDataUrl
  })
}
