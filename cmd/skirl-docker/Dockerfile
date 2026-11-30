# Skirl's Docker companion (docs/specs/T1c.md, docs/help/docker.md): one
# static binary on the server's runtime image, for the same platforms.
# Build it from the repository's root: docker build -f cmd/skirl-docker/Dockerfile .
# (make docker-companion). The base images are the server's (Dockerfile),
# pinned by tag and digest in the FROM lines, where Dependabot updates them,
# and with no "# syntax=" line, as there (SEC1 CI4);
# cmd/skirl-docker/dockerfile_test.go keeps them equal.

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
# The version is the VERSION file's (CONTRIBUTING.md, "Versions"), as the
# server's: make and the workflows pass it; without it, the file.
ARG VERSION
ARG COMMIT=unknown
ARG DATE=unknown
COPY . .
RUN v="${VERSION:-$(cat VERSION)}" && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -buildvcs=false \
      -ldflags "-s -w -X main.version=${v} -X main.commit=${COMMIT} -X main.date=${DATE}" \
      -o /out/skirl-docker ./cmd/skirl-docker

# Runtime: distroless static, no shell, the nonroot user (65532). The simple
# compose form runs it as root, which reading Docker's socket needs; the
# safer one leaves it nonroot, talking to the proxy.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION
ARG COMMIT=unknown
ARG DATE=unknown
LABEL org.opencontainers.image.title="Skirl Docker companion" \
      org.opencontainers.image.description="Optional companion to Skirl: posts a Skirl topic a message when a container crashes, runs out of memory, fails its health check or keeps restarting, and when it recovers." \
      org.opencontainers.image.source="https://github.com/homelabza/skirl" \
      org.opencontainers.image.url="https://github.com/homelabza/skirl" \
      org.opencontainers.image.documentation="https://github.com/homelabza/skirl/blob/main/docs/help/docker.md" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${DATE}"
COPY --from=build /out/skirl-docker /skirl-docker
# Skirl's licence, and the notices of everything the binary contains
# (THIRD_PARTY_NOTICES.md, SEC1 CI8).
COPY LICENSE THIRD_PARTY_NOTICES.md /usr/share/doc/skirl/
USER 65532:65532
ENTRYPOINT ["/skirl-docker"]
