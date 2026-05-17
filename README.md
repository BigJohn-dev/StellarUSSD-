# StellarUSSD — Stellar Blockchain Wallet via Feature Phone

**StellarUSSD** is a production-grade backend gateway that brings Stellar blockchain wallets to the **2.7 billion people without smartphones or reliable internet**. Users interact with their crypto wallet using only a basic feature phone and a USSD code — no app, no data plan required.

Built for real-world financial inclusion in Africa and emerging markets.

---

## What It Does

A user dials **`*123#`** on any phone. A menu appears:

```
Welcome to StellarUSSD
1. Check Balance
2. Send XLM
3. Transaction History
4. Create Wallet
5. Change PIN
0. Exit
```

The system handles the rest: PIN authentication, AES-256-GCM seed decryption, Stellar transaction signing, Horizon broadcast, and real-time SMS payment alerts — all within a USSD session.

---

## Architecture

```
Feature Phone → USSD Dial (*123#)
      ↓
Africa's Talking / Arkesel Gateway
      ↓ POST /ussd
┌─────────────────────────────────────────┐
│  Recovery → RequestID → Logger          │
│       → RateLimit (60 req/min/IP)       │
│  ┌──────────────────────────────────┐   │
│  │        USSD Handler              │   │
│  │  - Parse *-separated menu path   │   │
│  │  - Route to action handler       │   │
│  └──────────┬───────────────────────┘   │
└─────────────┼───────────────────────────┘
              │
   ┌──────────┼───────────────┐
   │          │               │
Redis      PostgreSQL      Horizon API
(Sessions) (Wallets/Txns) (Stellar Network)
              │
    Background Payment Watcher
    (SSE stream per account)
              │
     Incoming Payment → SMS via Africa's Talking
```

### Security Layer
- **Seed storage**: AES-256-GCM encrypted with PBKDF2-SHA256 derived key (100k iterations)
- **PIN hashing**: bcrypt (cost 12) — adaptive, salt-inclusive, constant-time verification
- **Transport**: All Horizon API calls over TLS; SSL certs bundled in Docker image
- **Rate limiting**: 60 req/min per IP with X-Forwarded-For proxy support
- **Input validation**: Stellar address checksum verified via SDK (not just length/prefix)
- **Transfer limits**: Hard cap of 10,000 XLM per transaction

---

## Tech Stack

| Layer | Technology |
|---|---|
| Backend | Go 1.25 |
| Blockchain | Stellar Go SDK + Horizon API |
| USSD/SMS | Africa's Talking / Arkesel |
| Database | PostgreSQL 16 |
| Sessions | Redis 7 |
| Container | Docker + Docker Compose |
| Security | bcrypt, PBKDF2, AES-256-GCM |

---

## Quick Start

### Prerequisites
- Docker & Docker Compose
- OR: Go 1.25, PostgreSQL, Redis

### 1. Configure Environment

```bash
cp .env.example .env
```

Open `.env` and set:
```env
# REQUIRED — generate a strong secret:
# openssl rand -base64 48
ENCRYPTION_SECRET=your-strong-random-secret-here

# Optional — Africa's Talking credentials for SMS alerts
AT_USERNAME=your_username
AT_API_KEY=your_api_key
AT_SENDER_ID=StellarUSSD

# Database credentials (change from defaults in production)
POSTGRES_PASSWORD=your_secure_password
```

### 2. Run the Full Stack

```bash
make docker-up
```

This builds the binary with version metadata and starts:
- **StellarUSSD** app on `:8080`
- **PostgreSQL** 16 (persistent volume)
- **Redis** 7 (persistent volume)

### 3. Verify It's Running

```bash
curl http://localhost:8080/health
```

```json
{
  "status": "ok",
  "network": "testnet",
  "version": "1.0.0",
  "db": {"status": "ok"},
  "redis": {"status": "ok"}
}
```

### 4. Simulate USSD Interactions

```bash
# See the main menu
make simulate-root

# Create a wallet with PIN 1234
make simulate-create

# Check balance
make simulate-balance

# View transaction history
make simulate-history
```

### 5. Fund Your Testnet Wallet

After creating a wallet, fund it using the Stellar Friendbot:
```
https://friendbot.stellar.org/?addr=<your-wallet-public-key>
```

---

## Local Development (Without Docker)

```bash
# Start only the infrastructure
make infra-up

# Run the app locally with hot-reload
make run
```

---

## API Endpoints

| Endpoint | Method | Description |
|---|---|---|
| `/ussd` | POST | USSD gateway callback (Africa's Talking format) |
| `/health` | GET | Dependency health check (DB, Redis) |
| `/metrics` | GET | JSON observability counters |
| `/` | GET | Service info and version |

### USSD Request Format

```
POST /ussd
Content-Type: application/x-www-form-urlencoded

sessionId=abc123&phoneNumber=%2B254700000001&text=1%2A1234
```

The `text` field contains the user's menu path, with each selection joined by `*`.

### Health Response
```json
{
  "status": "ok | degraded",
  "network": "testnet | mainnet",
  "version": "1.0.0",
  "db": {"status": "ok | error", "error": "..."},
  "redis": {"status": "ok | disabled | error"}
}
```

### Metrics Response
```json
{
  "uptime_seconds": 3600,
  "ussd_requests": 1250,
  "ussd_errors": 3,
  "balance_checks": 480,
  "wallets_created": 95,
  "transfers_sent": 200,
  "transfers_failed": 5,
  "sms_sent": 310,
  "incoming_payments": 180,
  "rate_limited": 12
}
```

---

## USSD Menu Flow

```
Dial *123#
│
├── 1. Check Balance
│     └── Enter PIN → show XLM balance + address prefix
│
├── 2. Send XLM
│     ├── Enter PIN (verified against bcrypt hash)
│     ├── Enter destination Stellar address (checksum validated)
│     ├── Enter amount in XLM (max 10,000 XLM)
│     ├── Confirm (1=Yes / 2=Cancel)
│     └── → Sign tx, broadcast to Horizon, record in DB
│
├── 3. Transaction History
│     └── Enter PIN → show last 5 transactions (sent/received)
│
├── 4. Create Wallet
│     ├── Set 4-digit PIN
│     ├── Confirm PIN
│     └── → Generate keypair, encrypt seed, store in DB, start payment watcher
│
├── 5. Change PIN
│     ├── Enter current PIN
│     ├── Enter new 4-digit PIN
│     └── Confirm new PIN → update bcrypt hash in DB
│
└── 0. Exit
```

---

## Security Model

### Seed Encryption
```
ENCRYPTION_SECRET (env var)
    ↓ PBKDF2-SHA256 (100,000 iterations, fixed app salt)
32-byte AES key
    ↓ AES-256-GCM (random 12-byte nonce per encryption)
hex(nonce || ciphertext || GCM tag) → stored in PostgreSQL
```

The seed is only decrypted **in-memory** for the duration of a transaction. It is never logged.

### PIN Security
- bcrypt at cost 12 (adaptive — slows brute-force as hardware improves)
- Unique random salt per user (bcrypt generates salt internally)
- `bcrypt.CompareHashAndPassword` is constant-time by design (immune to timing attacks)

### Rate Limiting
- 60 requests per minute per IP
- Respects `X-Forwarded-For` and `X-Real-IP` headers for reverse-proxy deployments
- In-memory; for multi-instance deployments, move state to Redis

---

## Database Schema

```sql
-- Wallet storage
CREATE TABLE wallets (
    phone_number   TEXT PRIMARY KEY,          -- E.164 format
    public_key     TEXT NOT NULL UNIQUE,      -- Stellar public key
    encrypted_seed TEXT NOT NULL,             -- AES-256-GCM encrypted seed
    pin_hash       TEXT NOT NULL,             -- bcrypt hash (cost 12)
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Transaction history
CREATE TABLE transactions (
    id           BIGSERIAL PRIMARY KEY,
    phone_number TEXT NOT NULL REFERENCES wallets(phone_number) ON DELETE CASCADE,
    tx_hash      TEXT NOT NULL,              -- Stellar transaction hash
    direction    TEXT NOT NULL CHECK (direction IN ('sent','received')),
    amount       NUMERIC(20,7) NOT NULL,
    destination  TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes for performance
CREATE INDEX idx_wallets_public_key ON wallets(public_key);
CREATE INDEX idx_txns_phone         ON transactions(phone_number);
CREATE INDEX idx_txns_created_at    ON transactions(created_at DESC);
CREATE INDEX idx_txns_tx_hash       ON transactions(tx_hash);
```

---

## Observability

### Structured Logging
All logs are emitted as JSON to stdout (production-ready for ELK, CloudWatch, Datadog):
```json
{
  "time": "2026-05-17T10:23:01Z",
  "level": "INFO",
  "msg": "http",
  "method": "POST",
  "path": "/ussd",
  "status": 200,
  "latency_ms": 145,
  "request_id": "a3f8b2c1d0e45f67",
  "ip": "196.12.34.56"
}
```

### Request Tracing
Every request receives a unique `X-Request-ID` header (honoured from upstream if provided). This ID flows through all log entries for the lifecycle of the request.

---

## Production Deployment

### Environment Checklist

- [ ] `STELLAR_NETWORK=mainnet`
- [ ] `ENCRYPTION_SECRET` is a strong random secret (≥ 32 chars)
- [ ] `POSTGRES_PASSWORD` is not the default `changeme`
- [ ] Africa's Talking credentials configured for production
- [ ] TLS termination at load balancer / nginx
- [ ] PostgreSQL backups configured
- [ ] Log aggregation set up (Datadog, ELK, CloudWatch)

### Kubernetes

For Kubernetes deployments:
```yaml
resources:
  requests:
    memory: "64Mi"
    cpu: "50m"
  limits:
    memory: "256Mi"
    cpu: "500m"
livenessProbe:
  httpGet:
    path: /health
    port: 8080
  initialDelaySeconds: 15
readinessProbe:
  httpGet:
    path: /health
    port: 8080
```

Secrets should be managed via Kubernetes Secrets or an external secrets manager (AWS Secrets Manager, HashiCorp Vault).

### Scaling Notes

- **Single instance**: The current rate limiter and metrics are in-memory. This is fine for single-node deployments.
- **Multi-instance**: Move rate limit state to Redis; wire metrics to Prometheus/Datadog; use a load balancer with session affinity or rely on Redis for session state (already supported).

---

## Running Tests

```bash
# All tests with race detector
make test

# With HTML coverage report
make test-cover
open coverage.html
```

Tests use no external dependencies — all DB/Redis/Stellar calls are stubbed via nil-dependency injection.

---

## Roadmap

- [x] **Phase 1**: Core USSD session handler + Testnet balance checks
- [x] **Phase 2**: P2P XLM transfers, AES-256-GCM encryption, bcrypt PIN security, real-time SMS alerts
- [x] **Phase 3 (current)**: Production hardening — PBKDF2 key derivation, checksum address validation, exponential backoff watcher, request IDs, proper health checks, configurable build metadata
- [ ] **Phase 4**: USDC and other Stellar asset support; multi-currency balances
- [ ] **Phase 5**: SIM-swap protection; Mobile Money off-ramps (M-PESA, MTN Mobile Money)
- [ ] **Phase 6**: Multi-sig wallet support; delegated signing for enterprise use

---

## Contributing

This is a community-driven project solving real problems for real people.

1. Fork the repository
2. Create a feature branch: `git checkout -b feat/my-feature`
3. Commit with clear messages: `git commit -m "feat: add USDC asset support"`
4. Open a pull request

Please keep pull requests focused. One feature or fix per PR.

---

## Monetisation

The core is open-source. Sustainability comes from:

- **Stellar Community Fund (SCF) grants**
- **Managed Gateway SaaS** — hosted infrastructure for fintechs
- **Small platform fees** on high-volume transaction routing

---

## License

MIT License — see [LICENSE](LICENSE) for details.
