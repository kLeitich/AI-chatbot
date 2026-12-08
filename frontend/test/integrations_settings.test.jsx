import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import IntegrationsSettings from '../components/IntegrationsSettings'
import api from '../lib/api'

vi.mock('../lib/api', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
}))

describe('IntegrationsSettings', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    api.get.mockImplementation((url) => {
      if (url.includes('/admin/settings')) {
        return Promise.resolve({
          data: {
            provider_type: 'clinic',
            whatsapp_number: '+254700000001',
            phone: '+254700000002',
            address: 'Westlands, Nairobi',
            business_hours: 'Mon-Fri 08:00-17:00',
            cancellation_policy: '24h notice',
            ai_receptionist_enabled: true,
            marketplace_enabled: false,
            handoff_keywords: 'human,agent',
            chatwoot_enabled: true,
            chatwoot_base_url: 'https://app.chatwoot.com',
            chatwoot_account_id: 12,
            chatwoot_inbox_id: 34,
            google_calendar_enabled: true,
          },
        })
      }
      if (url.includes('/admin/integrations/google-calendar/summary')) {
        return Promise.resolve({
          data: {
            clinic: { connected: false, calendar_id: 'primary' },
            doctors: [{ doctor_id: 5, name: 'Dr. Jane', connected: false, calendar_id: 'primary' }],
          },
        })
      }
      return Promise.resolve({ data: [] })
    })
    api.patch.mockResolvedValue({ data: {} })
  })

  it('hides manual Google OAuth credential inputs and Clerk SSO card while keeping SSO buttons', async () => {
    render(<IntegrationsSettings tenant="demo-clinic" />)

    await screen.findByText(/WhatsApp Omnichannel \(via Chatwoot\)/i)

    expect(screen.queryByText(/Google Client ID/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/Google Client Secret/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/OAuth Refresh Token/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/Calendar ID \(e\.g\./i)).not.toBeInTheDocument()
    expect(screen.queryByText(/Clerk Single Sign-On/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/Clerk Publishable Key/i)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Save All Settings/i })).not.toBeInTheDocument()

    expect(screen.getByRole('button', { name: /Connect Clinic Calendar \(Google SSO\)/i })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Connect Google SSO/i })).toBeInTheDocument()
  })

  it('saves WhatsApp/Chatwoot, AI Receptionist, and Google Calendar independently', async () => {
    render(<IntegrationsSettings tenant="demo-clinic" />)

    const saveChatwootBtn = await screen.findByRole('button', { name: /Save WhatsApp & Chatwoot/i })
    fireEvent.click(saveChatwootBtn)

    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith('/t/demo-clinic/admin/settings', {
        whatsapp_number: '+254700000001',
        chatwoot_enabled: true,
        chatwoot_base_url: 'https://app.chatwoot.com',
        chatwoot_api_token: '',
        chatwoot_account_id: 12,
        chatwoot_inbox_id: 34,
      })
    })
    expect(await screen.findByText(/WhatsApp & Chatwoot settings saved!/i)).toBeInTheDocument()

    api.patch.mockClear()
    fireEvent.click(screen.getByRole('button', { name: /Save AI Receptionist & Details/i }))
    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith('/t/demo-clinic/admin/settings', {
        provider_type: 'clinic',
        phone: '+254700000002',
        address: 'Westlands, Nairobi',
        business_hours: 'Mon-Fri 08:00-17:00',
        cancellation_policy: '24h notice',
        rescheduling_policy: '',
        ai_receptionist_enabled: true,
        marketplace_enabled: false,
        handoff_keywords: 'human,agent',
      })
    })
    expect(await screen.findByText(/AI Receptionist & provider details saved!/i)).toBeInTheDocument()

    api.patch.mockClear()
    fireEvent.click(screen.getByRole('button', { name: /Save Calendar Sync/i }))
    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith('/t/demo-clinic/admin/settings', {
        google_calendar_enabled: true,
      })
    })
    expect(await screen.findByText(/Google Calendar sync settings saved!/i)).toBeInTheDocument()
  })

  it('shows unsecured webhook warning and reveals regenerated webhook secret once with fallback token URL', async () => {
    api.get.mockImplementation((url) => {
      if (url.includes('/admin/settings')) {
        return Promise.resolve({
          data: {
            chatwoot_enabled: true,
            chatwoot_webhook_configured: true,
            chatwoot_webhook_secret_masked: '••••abcd',
            chatwoot_webhook_enforcement: 'log',
            chatwoot_webhook_not_secured: true,
            chatwoot_unsigned_last_24h: 3,
          },
        })
      }
      return Promise.resolve({ data: [] })
    })
    api.post.mockResolvedValueOnce({
      data: {
        chatwoot_webhook_configured: true,
        chatwoot_webhook_secret_masked: '••••wxyz',
        chatwoot_webhook_prev_expires_at: '2026-12-09T12:00:00Z',
        chatwoot_webhook_enforcement: 'log',
        chatwoot_webhook_not_secured: false,
        revealed_chatwoot_webhook_secret: 'new-32byte-secret-value-123456',
        revealed_chatwoot_webhook_token: 'new-32byte-token-value-abcdef',
      },
    })

    render(<IntegrationsSettings tenant="demo-clinic" />)

    expect(await screen.findByText(/WhatsApp webhook not secured/i)).toBeInTheDocument()
    expect(screen.getByText(/3 unsigned webhook request\(s\) in the last 24 hours/i)).toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/HMAC Secret or Webhook Token/i)).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Regenerate Secret/i }))

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/t/demo-clinic/admin/integrations/chatwoot/webhook-secret/regenerate')
    })

    expect(await screen.findByDisplayValue('new-32byte-secret-value-123456')).toBeInTheDocument()
    expect(screen.getByDisplayValue(/\/t\/demo-clinic\/webhooks\/chatwoot\/new-32byte-token-value-abcdef/)).toBeInTheDocument()
  })
})
