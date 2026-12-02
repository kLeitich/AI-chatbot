import React from 'react';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import BillingTab from '../components/BillingTab';
import { PermissionProvider } from '../context/PermissionContext';
import api from '../lib/api';

vi.mock('../lib/api', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
  },
}));

const catalogResponse = {
  packs: [
    { id: 'pack_20', name: '20 Credits Pack', credits: 20, price_kes: 500, expiry_months: 12 },
  ],
  plans: [
    { id: 'starter', name: 'Starter', monthly_credits: 50, price_kes: 1000, manual_only: false },
  ],
  billing_enabled: true,
  daraja_enabled: true,
  paystack_enabled: false,
  payment_options: { mpesa: true, paystack: false },
};

const overviewResponse = {
  billing_enabled: true,
  plan: 'free',
  status: 'active',
  balance: 10,
  grace_limit: 10,
  grace_remaining: 10,
  alerts: [],
  lots: [],
  ledger: [],
};

function setupMockGets(paymentPollFn) {
  api.get.mockImplementation((url) => {
    if (url.includes('/me')) {
      return Promise.resolve({ data: { id: 1, role: 'tenant_admin', permissions: [] } });
    }
    if (url.endsWith('/billing')) return Promise.resolve({ data: overviewResponse });
    if (url.endsWith('/billing/catalog')) return Promise.resolve({ data: catalogResponse });
    if (url.endsWith('/billing/payments')) return Promise.resolve({ data: [] });
    if (url.endsWith('/billing/invoices')) return Promise.resolve({ data: [] });
    if (url.includes('/billing/payments/') && paymentPollFn) {
      return paymentPollFn(url);
    }
    return Promise.resolve({ data: [] });
  });
}

describe('BillingTab Part B M-Pesa Daraja', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('completes M-Pesa pack checkout happy path via polling', async () => {
    let pollCount = 0;
    setupMockGets((url) => {
      if (url.endsWith('/billing/payments/42')) {
        pollCount += 1;
        if (pollCount < 2) {
          return Promise.resolve({ data: { id: 42, status: 'pending' } });
        }
        return Promise.resolve({
          data: { id: 42, status: 'succeeded', receipt_number: 'QBC12345XY' },
        });
      }
      return Promise.resolve({ data: {} });
    });

    api.post.mockResolvedValueOnce({
      data: { payment_id: 42, status: 'pending', masked_phone: '***678' },
    });

    render(
      <PermissionProvider tenant="clinic-a">
        <BillingTab tenant="clinic-a" pollIntervalMs={10} pollTimeoutMs={500} />
      </PermissionProvider>
    );

    const payBtn = await screen.findByRole('button', { name: /Pay with M-Pesa/i });
    fireEvent.click(payBtn);

    const phoneInput = screen.getByLabelText(/M-Pesa Phone Number/i);
    fireEvent.change(phoneInput, { target: { value: '0712345678' } });

    fireEvent.click(screen.getByRole('button', { name: /Send M-Pesa Prompt/i }));

    await waitFor(() => {
      expect(screen.getByText(/Check your phone/i)).toBeInTheDocument();
    });

    await waitFor(() => {
      expect(screen.getByText(/Payment Succeeded!/i)).toBeInTheDocument();
    });
    expect(screen.getByText(/QBC12345XY/i)).toBeInTheDocument();
  });

  it('shows Wrong PIN failure and lets user Retry back to phone form', async () => {
    setupMockGets((url) => {
      if (url.endsWith('/billing/payments/55')) {
        return Promise.resolve({
          data: { id: 55, status: 'failed', result_desc: 'Wrong M-Pesa PIN entered' },
        });
      }
      return Promise.resolve({ data: {} });
    });

    api.post.mockResolvedValueOnce({
      data: { payment_id: 55, status: 'pending', masked_phone: '***678' },
    });

    render(
      <PermissionProvider tenant="clinic-a">
        <BillingTab tenant="clinic-a" pollIntervalMs={10} pollTimeoutMs={500} />
      </PermissionProvider>
    );

    fireEvent.click(await screen.findByRole('button', { name: /Pay with M-Pesa/i }));
    fireEvent.change(screen.getByLabelText(/M-Pesa Phone Number/i), { target: { value: '0712345678' } });
    fireEvent.click(screen.getByRole('button', { name: /Send M-Pesa Prompt/i }));

    await waitFor(() => {
      expect(screen.getByText(/Payment Failed/i)).toBeInTheDocument();
    });
    expect(screen.getByText(/Wrong M-Pesa PIN entered/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Retry/i }));
    expect(screen.getByLabelText(/M-Pesa Phone Number/i)).toBeInTheDocument();
  });

  it('shows Payment Timed Out screen after pollTimeoutMs', async () => {
    setupMockGets((url) => {
      if (url.endsWith('/billing/payments/77')) {
        return Promise.resolve({ data: { id: 77, status: 'pending' } });
      }
      return Promise.resolve({ data: {} });
    });

    api.post.mockResolvedValueOnce({
      data: { payment_id: 77, status: 'pending', masked_phone: '***678' },
    });

    render(
      <PermissionProvider tenant="clinic-a">
        <BillingTab tenant="clinic-a" pollIntervalMs={10} pollTimeoutMs={30} />
      </PermissionProvider>
    );

    fireEvent.click(await screen.findByRole('button', { name: /Pay with M-Pesa/i }));
    fireEvent.change(screen.getByLabelText(/M-Pesa Phone Number/i), { target: { value: '0712345678' } });
    fireEvent.click(screen.getByRole('button', { name: /Send M-Pesa Prompt/i }));

    await waitFor(() => {
      expect(screen.getByText(/Payment Timed Out/i)).toBeInTheDocument();
    });
  });
});
