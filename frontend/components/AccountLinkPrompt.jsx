"use client"
import React, { useState } from 'react'

export default function AccountLinkPrompt({
  email = '',
  tenantName = '',
  requiresPassword = false,
  loading = false,
  error = '',
  onContinue,
  onCancel,
}) {
  const [password, setPassword] = useState('')

  const handleSubmit = (e) => {
    e.preventDefault()
    if (onContinue) {
      onContinue({ password })
    }
  }

  return (
    <div className="min-h-screen flex flex-col justify-between bg-[#F5F5F0] p-4">
      <div className="flex-1 grid place-items-center">
        <form
          onSubmit={handleSubmit}
          className="bg-white border border-[#E6E7EB] rounded-2xl p-8 sm:p-10 w-full max-w-md shadow-elevated space-y-6"
        >
          {/* Brand Pair Header: Booka x Google */}
          <div className="flex items-center justify-center gap-3">
            <div
              className="inline-flex items-center justify-center w-9 h-9 rounded-xl bg-[#304BFF] text-white shadow-sm"
              aria-hidden="true"
            >
              <svg className="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2.3}>
                <path strokeLinecap="round" strokeLinejoin="round" d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z" />
              </svg>
            </div>
            <span className="text-slate-400 text-sm font-medium" aria-hidden="true">×</span>
            <div
              className="inline-flex items-center justify-center w-9 h-9 rounded-lg border border-slate-200 bg-white shadow-xs"
              aria-hidden="true"
            >
              <svg className="w-5 h-5" viewBox="0 0 24 24">
                <path
                  fill="#4285F4"
                  d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92c-.26 1.37-1.04 2.53-2.21 3.31v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.09z"
                />
                <path
                  fill="#34A853"
                  d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z"
                />
                <path
                  fill="#FBBC05"
                  d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.06H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.94l2.85-2.22.81-.63z"
                />
                <path
                  fill="#EA4335"
                  d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.06l3.66 2.84c.87-2.6 3.3-4.52 6.16-4.52z"
                />
              </svg>
            </div>
          </div>

          <div className="space-y-2.5 text-left">
            <h1 className="text-xl font-bold text-[#171923]">Account already exists</h1>
            <p className="text-sm text-[#707582] leading-relaxed">
              We found a Booka account already existing with the email address{' '}
              <strong className="font-semibold text-[#171923]">{email || 'your email'}</strong>
              {tenantName ? ` (${tenantName})` : ''}. Do you want to link your{' '}
              <strong className="font-semibold text-[#171923]">Google</strong> account with your Booka account?
            </p>
          </div>

          {error && (
            <div className="rounded-xl bg-rose-50 border border-rose-200 p-3 text-xs text-rose-700 font-medium">
              {error}
            </div>
          )}

          {requiresPassword && (
            <div>
              <label htmlFor="link-account-password" className="block text-xs font-semibold text-[#171923] mb-1">
                Confirm your Booka password to verify ownership
              </label>
              <input
                id="link-account-password"
                type="password"
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Enter your password"
                autoComplete="current-password"
                className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-2.5 text-sm text-[#171923] focus:bg-white focus:outline-none focus:border-[#304BFF] focus:ring-2 focus:ring-[#304BFF]/15"
              />
            </div>
          )}

          <div className="flex items-center gap-3 pt-1">
            <button
              type="submit"
              disabled={loading}
              className="px-6 py-2.5 rounded-xl bg-[#304BFF] hover:bg-[#243CE0] text-white text-sm font-semibold transition shadow-sm disabled:opacity-60 disabled:cursor-not-allowed"
            >
              {loading ? 'Linking...' : 'Continue'}
            </button>
            <button
              type="button"
              disabled={loading}
              onClick={() => onCancel && onCancel()}
              className="px-6 py-2.5 rounded-xl border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] text-[#171923] text-sm font-medium transition disabled:opacity-60"
            >
              Cancel
            </button>
          </div>
        </form>
      </div>

      <footer className="text-center text-xs text-[#707582] py-2">
        © {new Date().getFullYear()} Booka. All Rights Reserved.
      </footer>
    </div>
  )
}
