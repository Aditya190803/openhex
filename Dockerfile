# OpenHex container image: one static binary on a distroless base.
#
#   docker build -t openhex --build-arg VERSION=$(git describe --tags --always) .
#   docker run -p 8080:8080 -e OPENHEX_TRUENAS_URL=192.168.1.10 \
#     -e OPENHEX_TRUENAS_FINGERPRINT=<sha256> openhex
#
# go.mod asks for Go 1.26, so the build stage must be at least that.
ARG GO_VERSION=1.26

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
# Never download another Go toolchain during the build.
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/openhex ./cmd/openhex

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/openhex /openhex
USER nonroot:nonroot
ENV OPENHEX_LISTEN=:8080
EXPOSE 8080
ENTRYPOINT ["/openhex"]
