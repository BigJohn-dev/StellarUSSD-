# ── Build Stage ────────────────────────────────────────────────────────────
FROM golang:1.25-alpine AS builder

WORKDIR /app

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build a statically-linked binary
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o stellarussd .

# ── Runtime Stage ──────────────────────────────────────────────────────────
FROM scratch

# Copy only the binary
COPY --from=builder /app/stellarussd /stellarussd

# Health check (requires curl — switch to alpine if needed)
EXPOSE 8080

ENTRYPOINT ["/stellarussd"]
