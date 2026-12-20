# OpenHex container image: one static binary on a distroless base.
#
#   docker build -t openhex --build-arg VERSION=$(git describe --tags --always) .
#   docker run -p 8080:8080 -v openhex-state:/data \
#     -e OPENHEX_TRUENAS_URL=192.168.1.10 -e OPENHEX_TRUENAS_FINGERPRINT=<sha256> openhex
#
# OpenHex serves HTTPS on 8080 (http:// on the same port redirects). Its
# self-signed certificate is kept in /data; mount a volume there so the
# certificate, and the fingerprint people checked, survive a new container.
# Published images: ghcr.io/aditya190803/openhex (linux/amd64 and arm64).
#
# go.mod asks for Go 1.26, so the build stage must be at least that.
ARG GO_VERSION=1.26

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
# Never download another Go toolchain during the build.
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/openhex ./cmd/openhex \
	&& mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/Aditya190803/openhex" \
	org.opencontainers.image.description="A friendly, fully local web interface for TrueNAS" \
	org.opencontainers.image.licenses="MIT"
COPY --from=build /out/openhex /openhex
# The state folder belongs to the unprivileged user, so a new volume
# mounted there is writable.
COPY --from=build --chown=65532:65532 /out/data /data
USER nonroot:nonroot
ENV OPENHEX_LISTEN=:8080 OPENHEX_STATE_DIR=/data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/openhex"]
