"use client"
import { useState, useEffect } from 'react'
import { useRouter } from 'next/navigation'
import api from '../lib/api'
import AccountLinkPrompt from './AccountLinkPrompt'
import { captureFirstTouchAttribution, getFirstTouchAttribution } from '../lib/attribution'
import {
  initiateClerkGoogleAuth,
  checkAndSyncClerkSession,
  confirmClerkAccountLink,
  cancelClerkAccountLink,
  getPostAuthRedirectPath,
} from '../lib/clerkAuth'

export default function CompanySignup() {
  const [formData, setFormData] = useState({
    company_name: '',
    admin_email: '',
    admin_password: '',
    admin_password_confirm: '',
    clinic_type: '',
    county: '',
    branch_count: '1',
    expected_monthly_bookings_band: '',
  })
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [successMessage, setSuccessMessage] = useState('')
  const [linkPrompt, setLinkPrompt] = useState(null)
  const router = useRouter()

  useEffect(() => {
    captureFirstTouchAttribution()
    checkAndSyncClerkSession({
      onProgress: (status) => {
        setLoading(true)
        setSuccessMessage(status)
      },
      onSuccess: (data) => {
        setLinkPrompt(null)
        setSuccessMessage('Account and clinic practice ready! Redirecting to dashboard...')
        const target = getPostAuthRedirectPath(data)
        setTimeout(() => {
          router.replace(target)
        }, 700)
      },
      onLinkRequired: (info) => {
        setSuccessMessage('')
        setError('')
        setLoading(false)
        setLinkPrompt(info)
      },
      onError: (errMsg) => {
        setSuccessMessage('')
        setError(errMsg)
        setLoading(false)
      },
    })
  }, [router])

  const handleChange = (e) => {
    const { name, value } = e.target
    setFormData((prev) => ({ ...prev, [name]: value }))
  }

  const handleSubmit = async (e) => {
    e.preventDefault()
    setError('')
    setLoading(true)

    // Validation
    if (!formData.company_name.trim()) {
      setError('Company name is required')
      setLoading(false)
      return
    }
    if (!formData.admin_email.trim()) {
      setError('Email is required')
      setLoading(false)
      return
    }
    if (formData.admin_password.length < 10) {
      setError('Password must be at least 10 characters long')
      setLoading(false)
      return
    }
    if (formData.admin_password !== formData.admin_password_confirm) {
      setError('Passwords do not match')
      setLoading(false)
      return
    }

    try {
      const attr = getFirstTouchAttribution()
      const parsedBranches = Number.parseInt(formData.branch_count, 10)
      const res = await api.post('/auth/register', {
        company_name: formData.company_name,
        admin_email: formData.admin_email,
        admin_password: formData.admin_password,
        signup_source: attr.signup_source,
        signup_medium: attr.signup_medium,
        signup_campaign: attr.signup_campaign,
        signup_ref: attr.signup_ref,
        clinic_type: formData.clinic_type || undefined,
        county: formData.county.trim() || undefined,
        branch_count: Number.isFinite(parsedBranches) && parsedBranches > 0 ? parsedBranches : 1,
        expected_monthly_bookings_band: formData.expected_monthly_bookings_band || undefined,
      })

      const { tenant_id, token, role } = res.data || {}
      if (tenant_id && token) {
        localStorage.setItem('token', token)
        localStorage.setItem('tenant_id', tenant_id)
        localStorage.setItem('tenant', tenant_id)
        localStorage.setItem('role', role || 'tenant_admin')
        setSuccessMessage('Registration successful! Redirecting to clinic onboarding...')
        setTimeout(() => {
          router.replace(`/t/${tenant_id}/admin/dashboard?onboarding=1`)
        }, 900)
        return
      }
      setError('Registration completed but no tenant or token returned.')
    } catch (e) {
      const message = e?.response?.data?.message || e?.response?.data?.error || 'Registration failed. Please try again.'
      setError(message)
    } finally {
      setLoading(false)
    }
  }

  const handleGoogleSignUp = async () => {
    setError('')
    setSuccessMessage('')
    setLoading(true)
    try {
      const result = await initiateClerkGoogleAuth({
        mode: 'signUp',
        companyName: formData.company_name,
        onProgress: (status) => setSuccessMessage(status),
        onSuccess: (data) => {
          setLinkPrompt(null)
          setSuccessMessage('Account and clinic practice ready! Redirecting to dashboard...')
          const target = getPostAuthRedirectPath(data)
          setTimeout(() => {
            router.replace(target)
          }, 700)
        },
        onLinkRequired: (info) => {
          setSuccessMessage('')
          setError('')
          setLoading(false)
          setLinkPrompt(info)
        },
        onError: (errMsg) => {
          setSuccessMessage('')
          setError(errMsg)
          setLoading(false)
        },
      })
      if (!result) {
        setSuccessMessage('')
        setLoading(false)
      }
    } catch (err) {
      setSuccessMessage('')
      setError(err?.message || 'Google sign-up failed')
      setLoading(false)
    }
  }

  const handleConfirmLink = async ({ password: linkPassword = '' } = {}) => {
    setError('')
    setLoading(true)
    try {
      await confirmClerkAccountLink({
        password: linkPassword,
        onProgress: (status) => setSuccessMessage(status),
        onSuccess: (data) => {
          setLinkPrompt(null)
          setSuccessMessage('Google account linked! Redirecting to dashboard...')
          const target = getPostAuthRedirectPath(data)
          setTimeout(() => {
            router.replace(target)
          }, 700)
        },
        onError: (errMsg) => {
          setSuccessMessage('')
          setError(errMsg)
          setLoading(false)
        },
      })
    } catch {
      setLoading(false)
    }
  }

  const handleCancelLink = async () => {
    setError('')
    setSuccessMessage('')
    setLinkPrompt(null)
    await cancelClerkAccountLink()
  }

  if (linkPrompt) {
    return (
      <AccountLinkPrompt
        email={linkPrompt.email}
        tenantName={linkPrompt.tenant?.name || ''}
        requiresPassword={Boolean(linkPrompt.requires_password)}
        loading={loading}
        error={error}
        onContinue={handleConfirmLink}
        onCancel={handleCancelLink}
      />
    )
  }

  return (
    <div className="min-h-screen grid place-items-center p-4 bg-[#F5F5F0]">
      <form
        onSubmit={handleSubmit}
        className="bg-white border border-[#E6E7EB] rounded-2xl p-8 w-full max-w-md shadow-elevated space-y-5"
      >
        <div className="space-y-2 text-center">
          <div className="inline-flex items-center justify-center w-12 h-12 rounded-2xl bg-[#304BFF] text-white shadow-sm mb-1">
            <svg className="w-6 h-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2.5}>
              <path strokeLinecap="round" strokeLinejoin="round" d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z" />
            </svg>
          </div>
          <h2 className="text-2xl font-bold text-[#171923]">Create your clinic</h2>
          <p className="text-sm text-[#707582]">
            Set up your Booka clinic workspace, scheduling, and WhatsApp booking desk
          </p>
        </div>

        <div>
          <label className="block text-xs font-semibold text-[#171923] mb-1">Clinic / Practice Name</label>
          <input
            type="text"
            name="company_name"
            value={formData.company_name}
            onChange={handleChange}
            placeholder="Your Clinic Name"
            className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-3 text-sm text-[#171923] focus:bg-white focus:outline-none focus:border-[#304BFF] focus:ring-2 focus:ring-[#304BFF]/15"
          />
        </div>

        <div>
          <label className="block text-xs font-semibold text-[#171923] mb-1">Admin Email</label>
          <input
            type="email"
            name="admin_email"
            value={formData.admin_email}
            onChange={handleChange}
            placeholder="admin@clinic.com"
            className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-3 text-sm text-[#171923] focus:bg-white focus:outline-none focus:border-[#304BFF] focus:ring-2 focus:ring-[#304BFF]/15"
          />
        </div>

        <div>
          <label className="block text-xs font-semibold text-[#171923] mb-1">Password</label>
          <input
            type="password"
            name="admin_password"
            value={formData.admin_password}
            onChange={handleChange}
            placeholder="At least 10 characters"
            className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-3 text-sm text-[#171923] focus:bg-white focus:outline-none focus:border-[#304BFF] focus:ring-2 focus:ring-[#304BFF]/15"
          />
          <p className="text-xs text-[#707582] mt-1">Must be at least 10 characters long.</p>
        </div>

        <div>
          <label className="block text-xs font-semibold text-[#171923] mb-1">Confirm Password</label>
          <input
            type="password"
            name="admin_password_confirm"
            value={formData.admin_password_confirm}
            onChange={handleChange}
            placeholder="Confirm your password"
            className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-3 text-sm text-[#171923] focus:bg-white focus:outline-none focus:border-[#304BFF] focus:ring-2 focus:ring-[#304BFF]/15"
          />
        </div>

        <div className="grid grid-cols-2 gap-3 pt-1">
          <div>
            <label className="block text-xs font-semibold text-[#171923] mb-1">Clinic Type (optional)</label>
            <select
              name="clinic_type"
              value={formData.clinic_type}
              onChange={handleChange}
              className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-2.5 text-xs text-[#171923] focus:bg-white"
            >
              <option value="">Select type</option>
              <option value="general">General</option>
              <option value="dental">Dental</option>
              <option value="paediatric">Paediatric</option>
              <option value="dermatology">Dermatology</option>
              <option value="eye">Eye</option>
              <option value="maternity">Maternity</option>
              <option value="other">Other</option>
            </select>
          </div>
          <div>
            <label className="block text-xs font-semibold text-[#171923] mb-1">County / Town (optional)</label>
            <input
              type="text"
              name="county"
              value={formData.county}
              onChange={handleChange}
              placeholder="e.g. Nairobi"
              className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-2.5 text-xs text-[#171923] focus:bg-white"
            />
          </div>
        </div>

        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className="block text-xs font-semibold text-[#171923] mb-1">Branches</label>
            <input
              type="number"
              min="1"
              max="500"
              name="branch_count"
              value={formData.branch_count}
              onChange={handleChange}
              className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-2.5 text-xs text-[#171923] focus:bg-white"
            />
          </div>
          <div>
            <label className="block text-xs font-semibold text-[#171923] mb-1">Expected Monthly Bookings</label>
            <select
              name="expected_monthly_bookings_band"
              value={formData.expected_monthly_bookings_band}
              onChange={handleChange}
              className="w-full border border-[#E6E7EB] bg-[#F5F5F0]/50 rounded-xl p-2.5 text-xs text-[#171923] focus:bg-white"
            >
              <option value="">Select band</option>
              <option value="1-50">1–50</option>
              <option value="51-200">51–200</option>
              <option value="201-500">201–500</option>
              <option value="500+">500+</option>
            </select>
          </div>
        </div>

        {error && (
          <div className="rounded-xl bg-rose-50 border border-rose-200 p-3 text-xs text-rose-700 font-medium">
            {error}
          </div>
        )}
        {successMessage && (
          <div className="rounded-xl bg-emerald-50 border border-emerald-200 p-3 text-xs text-emerald-700 font-medium">
            {successMessage}
          </div>
        )}

        <button
          type="submit"
          disabled={loading}
          className="w-full bg-[#304BFF] text-white rounded-xl p-3 text-sm font-semibold hover:bg-[#243CE0] transition shadow-sm disabled:opacity-60 disabled:cursor-not-allowed"
        >
          {loading ? 'Creating Account...' : 'Create Account'}
        </button>

        <div className="relative my-2">
          <div className="absolute inset-0 flex items-center">
            <div className="w-full border-t border-[#E6E7EB]" />
          </div>
          <div className="relative flex justify-center text-xs uppercase">
            <span className="bg-white px-2 text-[#707582] font-medium">Or continue with</span>
          </div>
        </div>

        <button
          type="button"
          onClick={handleGoogleSignUp}
          disabled={loading}
          className="w-full flex items-center justify-center gap-2 rounded-xl border border-[#E6E7EB] bg-white p-3 text-sm font-semibold text-[#171923] transition hover:bg-[#F5F5F0] shadow-sm disabled:opacity-60"
        >
          <svg className="w-4 h-4" viewBox="0 0 24 24">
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
          Sign up with Google
        </button>

        <div className="text-center text-xs text-[#707582] space-y-1">
          <div>
            Already have an account?{' '}
            <a href="/login" className="text-[#304BFF] font-semibold hover:underline">
              Sign In
            </a>
          </div>
          <div>
            By creating an account, you agree to our{' '}
            <a href="/privacy" className="text-[#304BFF] font-medium hover:underline">
              Privacy Policy
            </a>
            .
          </div>
        </div>
      </form>
    </div>
  )
}
