FROM golang:1.27-bookworm AS builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    gcc pkg-config libsqlite3-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=2.0.0
RUN CGO_ENABLED=1 go build -tags "libsqlite3" -trimpath \
    -ldflags="-s -w -X main.appVersion=${VERSION}" \
    -o /out/banxunlei .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates libsqlite3-0 tzdata \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /out/banxunlei /usr/local/bin/banxunlei
VOLUME ["/app/data"]
EXPOSE 8765
ENTRYPOINT ["banxunlei", "-c", "/app/config.json"]
