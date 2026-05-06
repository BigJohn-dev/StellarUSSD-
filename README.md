# StellarUSSD — Stellar Wallet via USSD

**StellarUSSD** is an open-source, production-ready backend gateway designed to provide financial services to the millions of people who lack reliable internet access or smartphones. By leveraging the Stellar network and USSD technology, this project allows users to interact with digital assets using simple feature phones.

---

## 🚀 Key Features

- **No Internet Required:** Access Stellar wallets via standard `*123#` USSD codes.
- **PIN-Secured Wallets:** 4-digit PIN authentication required for all sensitive operations (sending funds, viewing balances, changing PINs).
- **Asset Management:** Send and receive XLM instantly over the Stellar network.
- **Real-Time Payment Alerts:** Built-in Server-Sent Events (SSE) watcher listens to the Horizon network and sends SMS notifications via Africa's Talking the moment a payment is received.
- **Bank-Grade Security:** Stellar secret seeds are never stored in plaintext. They are encrypted at rest using **AES-256-GCM** encryption before being persisted to PostgreSQL.
- **Observability:** Structured JSON logging (`slog`) and lock-free, zero-dependency atomic `/metrics` for production monitoring.
- **Rate Limiting:** In-memory sliding-window rate limiter protects the gateway from abuse.

## 🛠 Tech Stack

- **Backend:** Go 1.25 (High-concurrency logic, strict linting)
- **Blockchain:** Stellar Go SDK (Horizon API)
- **USSD & SMS Gateway:** Africa’s Talking / Arkesel
- **Database:** PostgreSQL (Wallet storage, PIN hashes, Transaction History) & Redis (Session Management)
- **Infrastructure:** Docker & Docker Compose

## 🏗 System Architecture

1. **User dials USSD code** on a feature phone.
2. **Gateway receives the request**, rate-limits it, and handles stateful session logic via Redis.
3. **Authentication:** User enters their 4-digit PIN, which is verified against a SHA-256 hash in PostgreSQL.
4. **Stellar Layer** decrypts the user's AES-256-GCM encrypted seed in-memory, signs the transaction, and broadcasts it to Horizon.
5. **Real-time Watcher:** A background goroutine streams incoming payments from Horizon and fires SMS alerts directly to users.

## 🧭 USSD Menu Flow

The application handles standard Africa's Talking `text` payloads to build a stateful menu:

```text
CON Welcome to StellarUSSD 🌟
1. Check Balance         (Requires PIN)
2. Send XLM              (Requires PIN -> Destination -> Amount -> Confirm)
3. Transaction History   (Requires PIN -> Displays last 3 transactions)
4. Create Wallet         (Set PIN -> Confirm PIN -> Auto-generates keys)
5. Change PIN            (Old PIN -> New PIN -> Confirm)
0. Exit
```

## 🚀 Quick Start (Local Development)

The repository includes a `Makefile` and `docker-compose.yml` for instant local setup.

### 1. Environment Setup

Copy the example environment file:
```bash
cp .env.example .env
```
*Note: Make sure to set a secure `ENCRYPTION_SECRET` and add your Africa's Talking credentials if you want SMS alerts to work.*

### 2. Run with Docker

To spin up the entire stack (PostgreSQL, Redis, and the Go application):
```bash
make docker-up
```

### 3. Run Locally (Go Build)

If you prefer to run the Go app on your host machine while keeping infra in Docker:
```bash
# Start Postgres & Redis
make infra-up

# Build and run the app
make run
```

### 4. Testing & Simulation

We've provided curl targets in the Makefile to simulate USSD interactions without needing a live phone:
```bash
make simulate-root      # Triggers the main menu
make simulate-create    # Simulates creating a wallet with PIN 1234
make simulate-balance   # Simulates checking balance with PIN 1234
```

To run the unit tests and coverage:
```bash
make test
make test-cover
```

## 📈 Roadmap (Brick by Brick)

- [x] **Phase 1:** Core USSD session handler & Testnet balance checks.
- [x] **Phase 2:** Peer-to-Peer transfers, AES encryption, PIN security, and real-time SMS alerts.
- [ ] **Phase 3:** USDC asset integration and Multi-sig support.
- [ ] **Phase 4:** SIM-swap security layers and local Mobile Money off-ramps.

## 🤝 Contributing

I want to make this a community-driven project. We are building digital solutions for real-world problems.
1. **Fork** the project.
2. **Create** your feature branch.
3. **Commit** your changes.
4. **Open** a Pull Request.

## 💰 Monetization Strategy

While the core is open source, the project sustains itself through:
- **Stellar Community Fund (SCF) Grants.**
- **Managed Gateway SaaS:** Charging fintechs to use our hosted infrastructure.
- **Small Platform Fees:** Micro-fees on high-volume transactions.

## 📄 License

Distributed under the MIT License.
