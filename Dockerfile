# =============================================================================
# Stage 1 — Builder
# =============================================================================
FROM golang:1.21-alpine AS builder

# librdkafka is required by confluent-kafka-go (CGo binding)
RUN apk update && apk upgrade && \
    apk add --no-cache \
        bash \
        git \
        openssh \
        librdkafka-dev \
        build-base \
        pkgconf

WORKDIR /build

# Download dependencies first (layer-cached unless go.mod/go.sum change)
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build
COPY . .
RUN CGO_ENABLED=1 GOOS=linux \
    go build -a \
    -ldflags="-w -s" \
    -o /go-kafka-alert .

# =============================================================================
# Stage 2 — Runtime
# =============================================================================
# We can't use scratch because confluent-kafka-go links librdkafka at runtime.
# alpine keeps the image small (~10 MB) while providing the necessary libs.
FROM alpine:3.19

RUN apk add --no-cache librdkafka ca-certificates tzdata

WORKDIR /app
COPY --from=builder /go-kafka-alert ./go-kafka-alert
COPY --from=builder /build/configuration.json ./configuration.json

# Run as non-root user
RUN addgroup -S appgroup && adduser -S appuser -G appgroup
USER appuser

ENTRYPOINT ["./go-kafka-alert"]
# Default flags — override at runtime:
# docker run go-kafka-alert -loglevel=info -profile=prod -config=http://config:8888