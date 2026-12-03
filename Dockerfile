# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags="-s -w" -o /out/eiga ./cmd/eiga

FROM alpine:3.21

RUN apk add --no-cache ca-certificates ffmpeg tzdata \
    && addgroup -S -g 1000 eiga \
    && adduser -S -D -H -u 1000 -G eiga eiga \
    && mkdir -p /eiga/config /eiga/data /eiga/plugins /eiga/Media \
    && chown -R eiga:eiga /eiga

COPY --from=builder /out/eiga /usr/local/bin/eiga

USER eiga
WORKDIR /eiga

EXPOSE 8082

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8082/ >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/eiga"]
CMD ["-config", "/eiga/config/config.toml"]
