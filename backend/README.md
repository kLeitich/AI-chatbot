# Backend (Go + Fiber + Groq API)

## Run

```bash
cd backend
cp env.example .env
# Edit .env and add your GROQ_API_KEY
go mod tidy
go run .
```

The backend automatically loads environment variables from `.env` file if it exists.

## Environment Variables

| Variable | Default | Description |
|---|---|---|
| `APP_ENV` | `development` (local) / `production` (prod) | Environment mode (`development`, `staging`, `production`). Fails closed to `production` if unset. |
| `PORT` | 8080 | Server port |
| `JWT_SECRET` | Required in prod (min 32 chars) | Secret for JWT token signing (refuses to start with weak/empty secret in prod or staging) |
| `TRUST_PROXY` | `false` | Set to `true` when behind a reverse proxy (e.g. Render) to enable accurate client IP rate limiting |
| `GROQ_API_KEY` | **required** | Groq API key ([get one here](https://console.groq.com/)) |
| `GROQ_MODEL` | `llama-3.3-70b-versatile` | Groq model to use |
| `SQLITE_PATH` | `appointments.db` | SQLite database file path (use `/data/appointments.db` in Docker/Render) |
| `DEFAULT_ADMIN_EMAIL` | `admin@example.com` (dev only) | Optional seed admin email |
| `DEFAULT_ADMIN_PASSWORD` | `admin123` (dev only) | Optional seed admin password |

## Docker and Persistence

The Docker image runs as an unprivileged user (`appuser`) and exposes a persistent volume mount point at `/data`.

### Local Docker Compose
When running via `docker-compose up`, data is stored in the named volume `backend_data` mounted at `/data`, persisting SQLite data across container recreation.

### Render Persistent Disk
When deploying the backend container to Render:
1. Attach a persistent disk in the Render service settings (under **Disks** -> **Add a Disk**).
2. Set Mount Path to `/data`.
3. Set environment variable `SQLITE_PATH=/data/appointments.db`.
4. Ensure `TRUST_PROXY=true` so rate limiting properly resolves client IPs from `X-Forwarded-For`.

## Features

### Intelligent Appointment Booking
- **Conversation State Management**: Tracks appointment details across multiple messages using session IDs
- **Smart Extraction**: Automatically extracts doctor, date, time, patient name, and reason from natural language
- **Context Awareness**: Never asks for information already provided
- **Time Normalization**: Automatically converts "4pm" → "16:00", "2:30pm" → "14:30"
- **Name Extraction**: Handles patterns like "Kevin Leitich, i want to see..." or "my name is..."
- **Doctor Extraction**: Handles "Dr. Kim", "doctor Kim", "i want to see Wangechi"

### API Endpoints (Multitenant)

All tenant-aware endpoints are prefixed with `/t/{tenant}` where `{tenant}` is a slug like `default`, `clinic-a`, etc.

| Method | Endpoint | Description |
|---|---|---|
| GET | `/health` | Health check |
| POST | `/t/{tenant}/chat` | AI-powered chat booking (requires `message` and optional `session_id`) |
| POST | `/t/{tenant}/register` | User registration for that tenant |
| POST | `/t/{tenant}/login` | Admin/user login for that tenant |
| GET | `/t/{tenant}/admin/appointments` | List all appointments (requires JWT) |
| POST | `/t/{tenant}/admin/appointments` | Create appointment manually (requires JWT) |
| PUT | `/t/{tenant}/admin/appointments/:id` | Update appointment (requires JWT) |
| DELETE | `/t/{tenant}/admin/appointments/:id` | Delete appointment (requires JWT) |

### Chat Endpoint Details

**Request (default tenant)**:
```json
{
  "message": "Book me with Dr. Kim for 3 nov at 4pm",
  "session_id": "optional-session-id-for-conversation-memory"
}
```

**Response (partial info)**:
```json
{
  "reply": "What's your name, please?"
}
```

**Response (complete booking)**:
```json
{
  "message": "Perfect! I've booked your appointment...",
  "appointment": {
    "id": 1,
    "patient_name": "Kevin Leitich",
    "doctor": "Dr. Kim",
    "date": "2025-11-03",
    "time": "16:00",
    "reason": "checkup",
    "status": "pending"
  }
}
```

## Development

The backend uses:
- **Fiber v2** for HTTP server
- **GORM** for database ORM
- **SQLite** for data storage
- **Groq API** for AI chat completions
- **JWT** for authentication

## Billing & M-Pesa Daraja Sandbox Testing

Billing and external payment providers default to disabled (`BILLING_ENABLED=false`, `DARAJA_ENABLED=false`, `PAYSTACK_ENABLED=false`).

### Enabling M-Pesa Daraja in Sandbox (`APP_ENV=development`)
1. Copy `env.example` to `.env` (never commit `.env` or live keys).
2. Set:
   - `BILLING_ENABLED=true`
   - `DARAJA_ENABLED=true`
   - `DARAJA_ENV=sandbox`
   - `DARAJA_SHORTCODE=174379` (Safaricom Daraja sandbox STK Lipa Na M-Pesa shortcode)
   - `DARAJA_PASSKEY=<your-sandbox-passkey-from-Daraja-portal>`
   - `DARAJA_CONSUMER_KEY=<your-sandbox-consumer-key>`
   - `DARAJA_CONSUMER_SECRET=<your-sandbox-consumer-secret>`
   - `DARAJA_CALLBACK_BASE_URL=https://<your-ngrok-or-tunnel-url>`
   - `DARAJA_CALLBACK_TOKEN=<random-secret-token>`
3. Optional flags (default `false`):
   - `DARAJA_C2B_ENABLED=true` for Paybill C2B validation/confirmation fallback (`/webhooks/mpesa/c2b/validation/:token`, `/webhooks/mpesa/c2b/confirmation/:token`).
   - `DARAJA_RATIBA_ENABLED=true` to attempt M-Pesa Ratiba standing orders on subscriptions (automatically falls back to STK Push renewal prompts if unsupported on the shortcode).
4. Notice `validateConfig` forbids `DARAJA_ENV=sandbox` or shortcode `174379` when `APP_ENV=production`, and forbids `DARAJA_ENV=production` when `APP_ENV=development`.

### Enabling Paystack (Cards & Mobile Money)
1. Set in `.env` (never commit secrets):
   - `BILLING_ENABLED=true`
   - `PAYSTACK_ENABLED=true`
   - `PAYSTACK_SECRET_KEY=sk_test_...` (use `sk_live_...` in production; `validateConfig` rejects `sk_test_` when `APP_ENV=production` and rejects `sk_live_` when `APP_ENV=development`)
   - `PAYSTACK_PUBLIC_URL=https://app.yourdomain.com` (or `http://localhost:3000` locally, used for return and cancel redirect URLs)
2. Configure your Paystack webhook endpoint in the Paystack dashboard to:
   - `POST <backend-base-url>/webhooks/paystack`
   - Verified via `x-paystack-signature` (HMAC-SHA512 of raw body with `PAYSTACK_SECRET_KEY`) and confirmed via Paystack Verify Transaction (`GET /transaction/verify/:reference`) before granting credits.
3. Provider routing & recurring plans:
   - Card payments always use Paystack; M-Pesa payments use Daraja when `DARAJA_ENABLED=true`, otherwise Paystack's `mobile_money` channel for prepaid packs.
   - Recurring plans on Paystack use card-only Paystack Plans (`channels: ["card"]`); recurring M-Pesa subscriptions remain on the Daraja STK/Ratiba flow.
4. Extensibility:
   - Both `DarajaProvider` and `PaystackProvider` implement the shared `PaymentProvider` interface in `billing_provider.go`, allowing a future payment adapter (such as Stripe) to be added without altering credit ledger, invoice, or enforcement logic.
