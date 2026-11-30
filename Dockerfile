# The base images are pinned by tag and digest (checked 2026-11-24) in the
# FROM lines themselves, where Dependabot's docker ecosystem finds and
# updates them (.github/dependabot.yml; it reads no ARG). There is no
# "# syntax=" line: the Dockerfile frontend is the one built into BuildKit,
# which the workflows pin by digest (.github/tools/Dockerfile), so nothing
# that builds the image is fetched by a tag that can move (SEC1 CI4).
# scripts/release/build-in-images.sh builds the release archives in the
# web and build stages' images.

# 1. Web app. Runs on the build machine's platform: its output is plain files.
FROM --platform=$BUILDPLATFORM node:26.13.1-alpine3.24@sha256:6bd9ab43c0ec0190ca7b2d193906cb8b7edf6e7f4afa43ddeccd6452710bffb5 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
# The help pages the app shows (web/src/help/pages.ts) live in docs/help.
COPY docs/help/ /src/docs/help/
# The commit's time names the web app's build (web/tools/buildId.ts), so one
# commit gives one bundle, the release archives' as well (SEC1 CI7): make
# docker and the release pass it; without it, the time of the build.
ARG SOURCE_DATE_EPOCH
RUN npm run build

# 2. Go binary, cross-compiled for the target platform without cgo.
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
ARG TARGETOS
ARG TARGETARCH
# v7 for linux/arm/v7; empty elsewhere.
ARG TARGETVARIANT
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
# Declared after the download: a build argument invalidates the cache of
# every RUN step after its declaration, so a new version or commit would
# otherwise download every module again. The version is the VERSION file's
# (CONTRIBUTING.md, "Versions"): make docker and the workflows pass it, with
# +<commit> for a build that is not VERSION's own; without it, the file.
ARG VERSION
ARG COMMIT=unknown
ARG DATE=unknown
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN v="${VERSION:-$(cat VERSION)}" && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -buildvcs=false \
      -ldflags "-s -w -X main.version=${v} -X main.commit=${COMMIT} -X main.date=${DATE}" \
      -o /out/skirl ./cmd/skirl \
 && mkdir -p /out/data

# 3. Runtime: distroless static, no shell, runs as the nonroot user (65532).
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION
ARG COMMIT=unknown
ARG DATE=unknown
LABEL org.opencontainers.image.title="Skirl" \
      org.opencontainers.image.description="Self-hosted notification server: ntfy-compatible, with a setup wizard, an admin console, synced history and delivery proof." \
      org.opencontainers.image.source="https://github.com/homelabza/skirl" \
      org.opencontainers.image.url="https://github.com/homelabza/skirl" \
      org.opencontainers.image.documentation="https://github.com/homelabza/skirl/blob/main/docs/install.md" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${DATE}"
COPY --from=build /out/skirl /skirl
# Skirl's licence, and the notices of everything the binary contains
# (THIRD_PARTY_NOTICES.md, SEC1 CI8).
COPY LICENSE THIRD_PARTY_NOTICES.md /usr/share/doc/skirl/
# Owned by the runtime user so a fresh named volume is writable, and 0700
# (--chmod: COPY makes the directory itself, 0755 otherwise):
# the database, the push keys and the files are readable by it only (a new
# named volume takes this mode; Skirl also corrects it at each start).
COPY --from=build --chown=65532:65532 --chmod=0700 /out/data /data
USER 65532:65532
# The other commands (docker exec skirl /skirl user list, backup, …) find
# the database here too: without it they opened ./data in the working
# directory and made a new, empty database there (docs/help/commands.md).
ENV SKIRL_DATA_DIR=/data
VOLUME ["/data"]
EXPOSE 8080
# No shell or curl in the image: the binary checks itself. It reads
# SKIRL_LISTEN as serve does, so set the address there, not as a flag.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/skirl", "health"]
ENTRYPOINT ["/skirl", "serve", "--data-dir=/data"]
