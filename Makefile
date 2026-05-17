.PHONY: build run test test-cover tidy lint clean docker-up docker-down infra-up infra-down \
        simulate-root simulate-balance simulate-create simulate-send simulate-history

# ── Build metadata ─────────────────────────────────────────────────────────
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
BUILD_TIME ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

LDFLAGS := -s -w \
  -X main.version=$(VERSION) \
  -X main.buildTime=$(BUILD_TIME) \
  -X main.gitCommit=$(GIT_COMMIT)

# ── Binary ─────────────────────────────────────────────────────────────────
build:
	go build -ldflags="$(LDFLAGS)" -o stellarussd .

run: build
	./stellarussd

# ── Tests ──────────────────────────────────────────────────────────────────
test:
	go test ./... -v -count=1 -race -timeout 60s

test-cover:
	go test ./... -coverprofile=coverage.out -covermode=atomic -timeout 60s
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# ── Dependencies ───────────────────────────────────────────────────────────
tidy:
	go mod tidy

# ── Lint (requires golangci-lint) ─────────────────────────────────────────
lint:
	golangci-lint run ./...

# ── Docker (full stack) ────────────────────────────────────────────────────
docker-up:
	BUILD_TIME=$(BUILD_TIME) GIT_COMMIT=$(GIT_COMMIT) \
	docker-compose up --build -d
	@echo "Stack is up. Logs: docker-compose logs -f app"

docker-down:
	docker-compose down -v

# ── Local dev: infra only ─────────────────────────────────────────────────
infra-up:
	docker-compose up -d postgres redis
	@echo "PostgreSQL and Redis are up."

infra-down:
	docker-compose stop postgres redis

# ── Health check ───────────────────────────────────────────────────────────
health:
	curl -s http://localhost:8080/health | python3 -m json.tool || curl -s http://localhost:8080/health

# ── USSD simulation (curl) ────────────────────────────────────────────────
# Simulates dialling *123# on number +254700000001

simulate-root:
	@echo "==> Root menu"
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text="

simulate-create:
	@echo "==> Create wallet with PIN 1234"
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text=4*1234*1234"

simulate-balance:
	@echo "==> Check balance (PIN 1234)"
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text=1*1234"

simulate-history:
	@echo "==> Transaction history (PIN 1234)"
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text=3*1234"

simulate-send:
	@echo "==> Send 1 XLM (PIN 1234, confirm)"
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text=2*1234*GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN*1.0*1"

# ── Cleanup ────────────────────────────────────────────────────────────────
clean:
	rm -f stellarussd stellarussd.exe coverage.out coverage.html
