.PHONY: build run test tidy lint clean docker-up docker-down

# ── Binary ─────────────────────────────────────────────────────────────────
build:
	go build -ldflags="-s -w" -o stellarussd .

run: build
	./stellarussd

# ── Tests ──────────────────────────────────────────────────────────────────
test:
	go test ./... -v -count=1

test-cover:
	go test ./... -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# ── Dependencies ───────────────────────────────────────────────────────────
tidy:
	go mod tidy

# ── Lint (requires golangci-lint) ─────────────────────────────────────────
lint:
	golangci-lint run ./...

# ── Docker ─────────────────────────────────────────────────────────────────
docker-up:
	docker-compose up --build -d
	@echo "Stack is up. Tail logs: docker-compose logs -f"

docker-down:
	docker-compose down -v

# ── Local dev: spin up only infra ─────────────────────────────────────────
infra-up:
	docker-compose up -d postgres redis

infra-down:
	docker-compose stop postgres redis

# ── USSD simulation (curl) ────────────────────────────────────────────────
# Simulate dialling *123# on number +254700000001
simulate-root:
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text="

simulate-balance:
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text=1*1234"

simulate-create:
	curl -s -X POST http://localhost:8080/ussd \
		-d "sessionId=test-abc" \
		-d "phoneNumber=+254700000001" \
		-d "text=4*1234*1234"

# ── Cleanup ────────────────────────────────────────────────────────────────
clean:
	rm -f stellarussd stellarussd.exe coverage.out coverage.html
