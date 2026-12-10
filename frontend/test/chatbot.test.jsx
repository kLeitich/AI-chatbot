import React from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import Chatbot from '../components/Chatbot'
import api from '../lib/api'

vi.mock('../lib/api', () => ({
  default: {
    post: vi.fn(),
    get: vi.fn(),
  },
}))

describe('Chatbot Component', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    // Mock scrollIntoView which jsdom does not implement
    Element.prototype.scrollIntoView = vi.fn()
  })

  it('renders high-contrast emergency card and tap-to-call buttons when emergency response arrives', async () => {
    api.post.mockResolvedValueOnce({
      data: {
        reply: 'Please seek urgent medical help immediately.',
        emergency: true,
        emergency_category: 'chest_pain',
        emergency_number: '+254711223344',
        session_id: 'sess-123',
      },
    })

    render(<Chatbot tenant="test-clinic" />)

    fireEvent.click(screen.getByTestId('consent-checkbox'))
    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'I have severe chest pain and cannot breathe' } })

    const sendBtn = screen.getByRole('button', { name: /Send/i })
    fireEvent.click(sendBtn)

    await waitFor(() => {
      expect(screen.getByRole('alert')).toBeInTheDocument()
    })

    expect(screen.getByText(/Medical Emergency Detected/i)).toBeInTheDocument()
    expect(screen.getByText(/Please seek urgent medical help immediately/i)).toBeInTheDocument()

    // Tap-to-call buttons
    const clinicCallBtn = screen.getByRole('link', { name: /Call Clinic \(\+254711223344\)/i })
    expect(clinicCallBtn).toHaveAttribute('href', 'tel:+254711223344')

    const call999 = screen.getByRole('link', { name: /Call 999/i })
    expect(call999).toHaveAttribute('href', 'tel:999')

    const call112 = screen.getByRole('link', { name: /Call 112/i })
    expect(call112).toHaveAttribute('href', 'tel:112')
  })

  it('deduplicates call buttons when clinic emergency number is 999 or 112', async () => {
    api.post.mockResolvedValueOnce({
      data: {
        reply: 'Emergency help.',
        emergency: true,
        emergency_number: '999',
        session_id: 'sess-123',
      },
    })

    render(<Chatbot tenant="test-clinic" />)
    fireEvent.click(screen.getByTestId('consent-checkbox'))
    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'help' } })
    fireEvent.click(screen.getByRole('button', { name: /Send/i }))

    await waitFor(() => {
      expect(screen.getByRole('alert')).toBeInTheDocument()
    })

    // Should only have one 999 link and one 112 link, no "Call Clinic"
    const call999Links = screen.getAllByRole('link', { name: /999/i })
    expect(call999Links).toHaveLength(1)
    expect(screen.queryByRole('link', { name: /Call Clinic/i })).not.toBeInTheDocument()
  })

  it('does NOT render emergency card when response.emergency is false even if reply has keywords', async () => {
    api.post.mockResolvedValueOnce({
      data: {
        reply: 'In case of an emergency, our clinic operates 24/7.',
        emergency: false,
        session_id: 'sess-123',
      },
    })

    render(<Chatbot tenant="test-clinic" />)
    fireEvent.click(screen.getByTestId('consent-checkbox'))
    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'Are you open for emergencies?' } })
    fireEvent.click(screen.getByRole('button', { name: /Send/i }))

    await waitFor(() => {
      expect(screen.getByText(/In case of an emergency, our clinic operates 24\/7/i)).toBeInTheDocument()
    })

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('clears session id and resets conversation when Start New Conversation is clicked', async () => {
    localStorage.setItem('chat_session_id_test-clinic', 'sess-old-789')

    api.post.mockResolvedValueOnce({
      data: {
        reply: 'Doctor is available at 2pm',
        session_id: 'sess-new-123',
      },
    })

    render(<Chatbot tenant="test-clinic" />)

    fireEvent.click(screen.getByTestId('consent-checkbox'))
    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'Check schedule' } })
    fireEvent.click(screen.getByRole('button', { name: /Send/i }))

    await waitFor(() => {
      expect(screen.getByText('Doctor is available at 2pm')).toBeInTheDocument()
    })
    expect(localStorage.getItem('chat_session_id_test-clinic')).toBe('sess-new-123')

    // Click "Start new conversation"
    const newConvBtn = screen.getByRole('button', { name: /Start new conversation/i })
    fireEvent.click(newConvBtn)

    // Verify session in localStorage is removed
    expect(localStorage.getItem('chat_session_id_test-clinic')).toBeNull()

    // Verify conversation was reset to initial greeting
    expect(screen.queryByText('Doctor is available at 2pm')).not.toBeInTheDocument()
    expect(screen.getByText(/Hi! I can book a doctor appointment/i)).toBeInTheDocument()
  })

  it('shows gentle retry message on network / 500 error and preserves history', async () => {
    api.post.mockRejectedValueOnce(new Error('Network error 500'))

    render(<Chatbot tenant="test-clinic" />)

    fireEvent.click(screen.getByTestId('consent-checkbox'))
    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'Book with Dr. Jane' } })
    fireEvent.click(screen.getByRole('button', { name: /Send/i }))

    await waitFor(() => {
      expect(
        screen.getByText(/I'm having trouble connecting right now. Please check your connection/i)
      ).toBeInTheDocument()
    })

    // User message is preserved in history
    expect(screen.getByText('Book with Dr. Jane')).toBeInTheDocument()
  })

  it('displays NO_CREDITS friendly message with clinic emergency number', async () => {
    api.post.mockRejectedValueOnce({
      response: {
        status: 403,
        data: {
          code: 'NO_CREDITS',
          message: 'Online booking is unavailable, please call the clinic.',
          emergency_number: '+254799111222',
        },
      },
    })

    render(<Chatbot tenant="test-clinic" publicConfig={{ name: 'City Clinic', emergency_number: '+254799111222' }} />)
    fireEvent.click(screen.getByTestId('consent-checkbox'))
    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'Book me tomorrow' } })
    fireEvent.click(screen.getByRole('button', { name: /Send/i }))

    await waitFor(() => {
      expect(screen.getByText(/Online booking is unavailable, please call the clinic/i)).toBeInTheDocument()
      expect(screen.getByText(/\+254799111222/)).toBeInTheDocument()
    })
  })

  it('displays clinic custom logo in conversation UI and updates document favicon', () => {
    const customLogo = 'https://cdn.example.com/westlands-logo.png'
    render(<Chatbot tenant="westlands" publicConfig={{ name: 'Westlands Clinic', logo_url: customLogo }} />)

    const logoImgs = screen.getAllByAltText('Westlands Clinic logo')
    expect(logoImgs.length).toBeGreaterThanOrEqual(2)
    logoImgs.forEach((img) => {
      expect(img).toHaveAttribute('src', customLogo)
    })

    const faviconLink = document.head.querySelector('link[rel="icon"]')
    expect(faviconLink).not.toBeNull()
    expect(faviconLink.getAttribute('href')).toBe(customLogo)
  })

  it('requires explicit I agree consent before first message and unlocks Send once checked', async () => {
    api.post.mockResolvedValueOnce({
      data: { reply: 'Hello!', session_id: 'sess-consent' },
    })
    render(<Chatbot tenant="test-clinic" publicConfig={{ name: 'Consent Clinic', consent_policy_version: '2026-12' }} />)

    const sendBtn = screen.getByRole('button', { name: /Send/i })
    expect(sendBtn).toBeDisabled()

    const checkbox = screen.getByTestId('consent-checkbox')
    fireEvent.click(checkbox)
    expect(sendBtn).not.toBeDisabled()

    const input = screen.getByPlaceholderText(/Book me with Dr./i)
    fireEvent.change(input, { target: { value: 'Hi there' } })
    fireEvent.click(sendBtn)

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/t/test-clinic/chat', {
        message: 'Hi there',
        consent_accepted: true,
        policy_version: '2026-12',
      })
    })
  })
})

