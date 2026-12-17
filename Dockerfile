# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=0.1.0
ARG COMMIT=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/geckoo ./cmd/geckoo

FROM alpine:3.21
RUN apk add --no-cache ca-certificates iputils tzdata \
    && adduser -D -u 10001 geckoo \
    && mkdir -p /data /etc/geckoo \
    && chown -R geckoo:geckoo /data /etc/geckoo

COPY --from=builder /out/geckoo /usr/local/bin/geckoo
COPY config.example.yml /etc/geckoo/config.yml

USER geckoo
WORKDIR /data

ENTRYPOINT ["/usr/local/bin/geckoo"]
CMD ["--config", "/etc/geckoo/config.yml", "--no-tui"]
