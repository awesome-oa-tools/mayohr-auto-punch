# syntax=docker/dockerfile:1

# Build with the platform of the builder and cross-compile: Go needs no
# emulation, so a multi-platform build stays fast.
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/mayohr-punch ./cmd/mayohr-punch

FROM debian:trixie-slim
# Chromium from Debian, which gets its security updates. The CJK fonts make the
# screenshots of the Chinese pages readable.
RUN apt-get update \
 && apt-get install -y --no-install-recommends chromium ca-certificates fonts-noto-cjk \
 && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home --uid 1000 --shell /usr/sbin/nologin mayohr
COPY --from=build /out/mayohr-punch /usr/local/bin/mayohr-punch

ENV CHROME_PATH=/usr/bin/chromium \
    HEADLESS=true
USER mayohr
WORKDIR /home/mayohr
# Settings: mount a directory with .env at /home/mayohr/.mayohr-auto-punch, or
# pass the variables with -e. Screenshots go to its screenshots directory.
ENTRYPOINT ["mayohr-punch"]
