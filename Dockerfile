# syntax=docker/dockerfile:1

# ---- Build stage ----------------------------------------------------------
# Runs on the builder's native arch and cross-compiles to the target arch,
# so multi-arch `buildx` builds don't pay the cost of QEMU emulation.
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

# Cache dependencies separately from source. The app has no third-party
# modules, so this is effectively a no-op today but keeps the layer correct
# if dependencies are ever added.
COPY go.mod ./
RUN go mod download

COPY . .

# Static, stripped binary — no CGO, so it runs on a bare base image.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/fileshare .

# ---- Runtime stage --------------------------------------------------------
FROM alpine:3.20

# wget (for HEALTHCHECK) ships with busybox; add CA certs for good measure.
RUN apk add --no-cache ca-certificates \
    && addgroup -S app && adduser -S -G app app

WORKDIR /app

# The server resolves templates/ and static/ relative to its working dir,
# so they must live alongside the binary.
COPY --from=builder /out/fileshare /app/fileshare
COPY templates/ /app/templates/
COPY static/css/ /app/static/css/
COPY static/js/ /app/static/js/

# Uploads land here at runtime; declare it as a volume so data survives
# container recreation. Owned by the unprivileged runtime user.
RUN mkdir -p /app/static/uploads && chown -R app:app /app
VOLUME ["/app/static/uploads"]

USER app

# The server binds to PORT inside the container (default 8080). PUBLIC_DOMAIN
# is REQUIRED — it is the host shareable "Copy link" URLs point at, so they
# resolve from other machines (e.g. 192.168.1.50 or https://files.example.com).
# The container will refuse to start until it is set. DEFAULT_TTL sets the
# auto-delete duration applied when an upload omits one (e.g. 30d, 12h, never),
# and CLEANUP_INTERVAL controls how often the sweeper purges expired files. All
# settings also accept a CLI flag (-port, -basepath, -public-domain,
# -default-ttl, -cleanup-interval).
ENV PORT=8080 \
    BASE_PATH="" \
    PUBLIC_DOMAIN="" \
    DEFAULT_TTL="30d" \
    CLEANUP_INTERVAL="1m"
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null "http://localhost:${PORT}${BASE_PATH}/" || exit 1

ENTRYPOINT ["/app/fileshare"]
