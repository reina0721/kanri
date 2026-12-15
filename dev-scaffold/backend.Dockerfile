# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
        fonts-droid-fallback \
    && rm -rf /var/lib/apt/lists/* \
    && GOBIN=/usr/local/bin CGO_ENABLED=0 go install github.com/air-verse/air@latest

WORKDIR /workspace/backend
ENV KANRI_GO_CACHE=/workspace/backend/.cache

COPY tools/ ./tools/
COPY go.mod go.sum ./
COPY kernel/go.mod ./kernel/
COPY contracts/go.mod ./contracts/

RUN set -a && . ./tools/go.env \
    && mkdir -p "$GOCACHE" "$GOMODCACHE" "$GOTMPDIR" "$TEST_TELEMETRY_DIR" /tmp/kanri-dev /data \
    && printf 'off\n' > "$TEST_TELEMETRY_DIR/mode" \
    && ./tools/go --task prepare \
    && GOWORK="$GOWORK" go mod download

COPY . .

RUN ./tools/go --fast build -o /tmp/kanri-dev/warmup ./cmd/server \
    && rm -f /tmp/kanri-dev/warmup

CMD ["air", "-c", "/etc/kanri/air.toml"]
