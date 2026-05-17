# ── Build Stage ────────────────────────────────────────────────────────────
FROM golang:1.25-alpine AS builder

# Install CA certificates and git (needed for go modules & HTTPS to Horizon)
RUN apk add --no-cache ca-certificates tzdata git

WORKDIR /app

# Cache dependencies before copying source (better layer caching)
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build a statically-linked binary with version metadata
ARG VERSION=dev
ARG BUILD_TIME=unknown
ARG GIT_COMMIT=unknown

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w \
      -X main.version=${VERSION} \
      -X main.buildTime=${BUILD_TIME} \
      -X main.gitCommit=${GIT_COMMIT}" \
    -o stellarussd .

# ── Runtime Stage ──────────────────────────────────────────────────────────
FROM scratch

# Copy CA certs so the binary can make HTTPS calls to Horizon
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
# Copy timezone data for slog timestamps
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
# Copy the binary
COPY --from=builder /app/stellarussd /stellarussd

EXPOSE 8080

# Run as a non-root numeric UID (scratch has no users, set via runAsUser in k8s)
USER 65534

ENTRYPOINT ["/stellarussd"]
