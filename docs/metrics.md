# Booka Platform Metrics & CRM Definitions

All platform metrics and CRM records strictly store **counts, sums, timings, IDs, and clinic staff business contacts**. Patient names, phone numbers, emails, message transcripts, LLM prompts/responses, raw URLs, and query strings are **never** stored in telemetry or CRM tables.

## Foundation & Retention
- **Daily Rollup (`MetricDaily`)**: Unique on `(date, tenant_scope, key, dims_hash)` in `Africa/Nairobi` timezone. Rolled daily at 00:30 EAT (idempotent upsert), backfilled 90 days on startup, pruned after **13 months**.
- **LLM Usage (`LLMUsageDaily`)**: Daily per-tenant calls, `input_tokens`, `output_tokens`, `errors`, `timeouts`, `p95_ms`. Estimated cost in KES uses:
  `((input_tokens / 1,000,000) * LLM_PRICE_INPUT_PER_M + (output_tokens / 1,000,000) * LLM_PRICE_OUTPUT_PER_M) * USD_KES_RATE`
  (defaults: `$0.59/M` input, `$0.79/M` output, `129.0` KES/USD). Zero prompts or responses are stored.
- **Request Stats (`RequestStatDaily`)**: Aggregated strictly by Fiber route pattern bucket (`auth`, `chat`, `public_booking`, `webhooks`, `billing`, `tenant_admin`, `platform`, `health`, `other`, `unmatched`). Never stores raw URLs or query strings.
- **Background Jobs (`JobRun`)**: Records `name`, `started_at`, `finished_at`, `status`, `error_code`, and `items` for `daily_billing_job`, `daraja_renewals`, `pending_expiry`, `notification_worker`, `whatsapp_template_sync`, `calendar_conflict_scan`, and `metrics_rollup`.
- **Prometheus Export**: Optional `GET /internal/metrics` guarded by `Authorization: Bearer $METRICS_TOKEN`. Returns `404` when `METRICS_TOKEN` is unset.

## Revenue Definitions
- **MRR**: Sum of active and `past_due` paid subscriptions (`free`, `payg`, and trials excluded). Monthly plans contribute `monthly_kes`; annual plans contribute `annual_kes / 12`. Credit packs, extra-doctor one-offs, and manual adjustments are tracked separately and never counted in MRR.
- **ARR**: `MRR * 12`.
- **ARPA**: `MRR / paying_clinics`.
- **MRR Bridge**: `Starting MRR + New + Expansion + Reactivation - Contraction - Churned = Ending MRR`.
- **NRR**: `(Starting MRR + Expansion + Reactivation - Contraction - Churned) / Starting MRR * 100`.
- **GRR**: `(Starting MRR - Contraction - Churned) / Starting MRR * 100`.
- **Gross Margin %**: `(Cash Collected - Estimated LLM Cost) / Cash Collected * 100` (SMS cost to be added when SMS provider ships).
- **LTV**: `ARPA * (Gross Margin %) / Monthly Churn` — shown only when 3+ months (`>= 90` days) of platform history exist and churn is non-zero. No CAC is computed.
- **Credit Breakage %**: `Credits Expired / Credits Granted * 100`.

## Clinic Health Score (0–100)
| Factor | Max Points | Basis |
| --- | ---: | --- |
| Booking Trend | 30 | Last 30d confirmed bookings vs previous 30d (or early ramp for new clinics) |
| Credit Runway | 20 | Days of runway at last-30d average daily burn |
| Payment Status | 20 | Active (20), Trial (18; 13 if ending in <=3d), Past Due (5), Suspended/Cancelled (0) |
| Setup Completeness | 15 | Active doctor + hours (5), booking link enabled (5), onboarding completed (5) |
| Integration Health | 15 | WhatsApp secured (8; 5 unsecured; 3 web-only) + Google Calendar healthy (7; 4 unused; 0 disconnected/error) |

Labels: **healthy** (75–100), **watch** (50–74), **at-risk** (<50, or subscription `past_due`/`suspended`/`cancelled`).

## Needs-Attention Alerts (Thresholds)
- `HIGH_5XX_RATE`: API 5xx rate `> 2.0%` in rolling 15 minutes (min 5 requests)
- `HIGH_LLM_ERROR_RATE`: Groq error rate `> 5.0%` today
- `JOB_OVERDUE`: Last `JobRun.started_at` older than `2x` expected interval
- `NOTIFICATION_QUEUE_LAG`: Oldest queued notification older than `30` minutes
- `PAYMENT_PENDING_STALE`: Payment stuck `pending` for `> 10` minutes
- `PAYMENT_AMOUNT_MISMATCH`: Any payment flagged `amount_mismatch`
- `WEBHOOK_SIG_SPIKE`: `>= 5` signature failures today for a provider
- `HIGH_PAYMENT_FAILURE_RATE`: Daily payment failure rate `> 20.0%` (min 3 attempts)
- `CLINIC_BILLING_RISK`: Subscription `past_due` or `suspended`
- `LOW_CREDITS_ACTIVE_CLINIC`: Remaining credits `< 10%` with bookings in last 14 days
- `NO_BOOKINGS_14D`: Activated clinic with 0 bookings in past 14 days
- `GOOGLE_DISCONNECTED`: Clinic previously connected Google Calendar, now disabled/missing token/erroring
- `NEGATIVE_GROSS_MARGIN`: 30-day estimated LLM cost exceeds 30-day revenue

Optional email digests and new-signup alerts are sent to `PLATFORM_ALERT_EMAIL` using existing SMTP settings (disabled when unset).

## Signup Attribution & CRM Privacy
- First-touch tags (`utm_source`, `utm_medium`, `utm_campaign`, `ref`) are validated against `^[a-z0-9_-]{1,40}$` (invalid or absent defaults `signup_source` to `direct`), stored client-side in `localStorage` for 30 days, and sent at registration. **No IP address is stored.**
- CRM write routes are strictly `platform_admin`-only, isolated to `/platform/crm/*`, and audit-logged with **IDs and changed field names only** (never note body text).
- CSV exports never include patient names, phone numbers, emails, or clinical fields.
