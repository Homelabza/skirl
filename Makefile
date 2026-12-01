# Skirl build tasks. `make build && ./skirl serve` is all you need to run it.

# The version is the VERSION file, the one place it is written
# (CONTRIBUTING.md, "Versions"); a build from a commit other than the one
# that set it, or from a changed tree, adds +<short commit>.
VERSION ?= $(shell go run ./scripts/release version)
COMMIT  ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
# The web app's build is named by its commit's time, so one commit gives one
# bundle (web/tools/buildId.ts). docker build has no git, so make docker
# passes that time in; for a tree with changes it passes nothing, and that
# build is named by the time it is made.
SOURCE_DATE_EPOCH ?= $(shell [ -z "$$(git status --porcelain -- web docs/help 2>/dev/null)" ] && git log -1 --format=%ct 2>/dev/null)

LDFLAGS   := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
GOBUILD   := go build -trimpath -ldflags "$(LDFLAGS)"

# Same version as CI (.github/workflows/ci.yml). `go run` needs no separate install.
GOLANGCI_LINT_VERSION := v2.15.0
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# An image tag cannot hold "+": a build that is not VERSION's own is tagged
# 1.0.0-test.6_<commit>.
IMAGE ?= skirl:$(subst +,_,$(VERSION))
COMPANION_IMAGE ?= skirl-docker:$(subst +,_,$(VERSION))

# ntfy for the golden check (make compat-golden), pinned by digest.
NTFY_IMAGE ?= binwiederhier/ntfy:v2.38.2@sha256:ca35419d29a834824db2440fa9320897fbe40b026c5fc2360c76ed3501b5e716
NTFY_PORT  ?= 18090
# CI sets SKIRL_E2E_ID (the run's id) so two runs' containers never share a name.
GOLDEN_NAME ?= skirl-golden-ntfy$(SKIRL_E2E_ID)

# No cgo, ever: static binaries and painless cross-compiling.
export CGO_ENABLED := 0

.PHONY: web build test web-test posture e2e e2e-integrations e2e-webhooks e2e-proxies race race-streams race-streams-api race-streams-push race-streams-tmpl compat compat-golden compat-golden-open compat-golden-auth lint spdx emoji vendor-template vendor-template-check run docker docker-companion release-snapshot clean

# npm ci only when the lockfile changed.
web/node_modules/.package-lock.json: web/package-lock.json
	cd web && npm ci

## web: build the web app into web/dist
web: web/node_modules/.package-lock.json
	cd web && npm run build

## build: web app, then the skirl binary with the web app embedded
build: web
	$(GOBUILD) -o skirl ./cmd/skirl

## test: Go tests, compat suite included (package web needs web/dist, so the web app is built first), and the web unit tests
test: web
	go test ./...
	cd web && npm test

## web-test: the web app's unit tests (Vitest)
web-test: web/node_modules/.package-lock.json
	cd web && npm test

## e2e: the web app end to end in Chromium with a fresh data dir (Playwright; first run: cd web && npx playwright install chromium).
## It runs ./skirl-e2e: the release build plus -tags e2epush, which may also send pushes to the tests' fake push service on loopback.
## The proxy tests run too when Docker is there (they are skipped otherwise); e2e-proxies runs only them.
## The integration snippets run when SKIRL_INT_VENV names a venv with Apprise and aiontfy; e2e-integrations makes one and runs only them.
## The webhook entries run when Docker is there (Grafana, Alertmanager and Gitea containers); e2e-webhooks runs only them.
## Every run fails if anything it started tried to contact the outside (web/e2e/offline.ts; Go's tests: internal/push/offline.go).
e2e: web
	$(GOBUILD) -tags e2epush -o skirl-e2e ./cmd/skirl
	cd web && SKIRL_BIN=../skirl-e2e npx playwright test

## e2e-integrations: every "Send to this topic" snippet run for real (needs curl and Python 3.12+; makes web/.venv-integrations)
e2e-integrations: web
	$(GOBUILD) -tags e2epush -o skirl-e2e ./cmd/skirl
	test -x web/.venv-integrations/bin/python || python3 -m venv web/.venv-integrations
	web/.venv-integrations/bin/pip install --quiet apprise==2.3.0 aiontfy==0.8.6
	cd web && SKIRL_BIN=../skirl-e2e SKIRL_INT_VENV=$(CURDIR)/web/.venv-integrations npx playwright test --project=integrations

## e2e-webhooks: every webhook entry of "Send to this topic" given to real Grafana, Alertmanager and Gitea containers, and GitHub's and GitLab's requests replayed (needs Docker)
e2e-webhooks: web
	$(GOBUILD) -tags e2epush -o skirl-e2e ./cmd/skirl
	cd web && SKIRL_BIN=../skirl-e2e SKIRL_E2E_WEBHOOKS=1 npx playwright test --project=webhooks

## e2e-proxies: the connection test behind real nginx, Caddy and Traefik containers (needs Docker)
e2e-proxies: web
	$(GOBUILD) -tags e2epush -o skirl-e2e ./cmd/skirl
	cd web && SKIRL_BIN=../skirl-e2e SKIRL_E2E_PROXIES=1 npx playwright test --project=proxies

## posture: the security posture of a release build started with its defaults (test/posture)
posture: web
	$(GOBUILD) -o skirl-posture ./cmd/skirl
	SKIRL_POSTURE_BIN=$(CURDIR)/skirl-posture go test -count=1 ./test/posture

## race: store, hub, auth, rate limiter, push, settings, diagnostics, API, server, CLI and compat tests under the race detector (needs cgo; tests only)
race: web
	CGO_ENABLED=1 go test -race -count=1 -timeout 20m ./internal/store/ ./internal/hub/ ./internal/auth/ ./internal/ratelimit/ \
		./internal/push/ ./internal/settings/ ./internal/diagnostics/ ./internal/api/ ./internal/server/ ./cmd/skirl/ ./test/compat/

## race-streams: the internal/api tests that open a stream (internal/api/testdata/stream_tests.txt) and its other tests of
## an order under load (internal/api/testdata/repeat_tests.txt), and the internal/push tests of a device's state while
## everything else is written (internal/push/testdata/repeat_tests.txt), and the internal/tmpl tests of a render's
## deadline (internal/tmpl/testdata/repeat_tests.txt), 50 times under the race detector, so an ordering fault that fails
## one run in hundreds shows up (needs cgo). race-streams-api, race-streams-push and race-streams-tmpl are its parts;
## RACE_REPEATS=N runs each N times instead. CI runs race-streams-push and race-streams-tmpl 50 times and
## race-streams-api twice, 25 times in each of two jobs side by side (.github/workflows/ci.yml; scripts/release's
## TestRepeatedTestsRunFiftyTimesInCI). The time limit is 72 s a run for the API's, 36 s for the push tests', 6 s for
## the render's: 60, 30 and 5 minutes for 50.
STREAM_TESTS = $(shell grep -v '^\#' internal/api/testdata/stream_tests.txt | paste -sd'|' -)
API_REPEAT_TESTS = $(shell grep -v '^\#' internal/api/testdata/repeat_tests.txt | paste -sd'|' -)
PUSH_REPEAT_TESTS = $(shell grep -v '^\#' internal/push/testdata/repeat_tests.txt | paste -sd'|' -)
TMPL_REPEAT_TESTS = $(shell grep -v '^\#' internal/tmpl/testdata/repeat_tests.txt | paste -sd'|' -)
RACE_REPEATS ?= 50
race_timeout = $(shell echo $$(( $(RACE_REPEATS) * $(1) )))s
race-streams: race-streams-api race-streams-push race-streams-tmpl
race-streams-api:
	CGO_ENABLED=1 go test -race -count=$(RACE_REPEATS) -timeout $(call race_timeout,72) -run '^($(STREAM_TESTS)|$(API_REPEAT_TESTS))$$' ./internal/api/
race-streams-push:
	CGO_ENABLED=1 go test -race -count=$(RACE_REPEATS) -timeout $(call race_timeout,36) -run '^($(PUSH_REPEAT_TESTS))$$' ./internal/push/
race-streams-tmpl:
	CGO_ENABLED=1 go test -race -count=$(RACE_REPEATS) -timeout $(call race_timeout,6) -run '^($(TMPL_REPEAT_TESTS))$$' ./internal/tmpl/

## compat: the ntfy-compatibility suite against Skirl, started in-process
compat:
	go test -count=1 ./test/compat/

## compat-golden: the same suite against real ntfy containers (needs Docker).
## First an open ntfy for the publish/subscribe tests, then one with
## auth-file and auth-default-access: deny-all for the auth tests, its users
## and tokens made with ntfy's own CLI (test/compat/ntfy-auth-fixtures.sh).
## Two settings differ from a bare `ntfy serve`: the per-visitor request,
## subscription and topic-creation limits are raised so a test suite is not
## throttled (the failed-login limit has no setting and stays at ntfy's
## default), and the message cache is a file, because ntfy's default
## in-memory cache fails writes with "database table is locked" once it holds
## a few thousand messages. Attachments are on (a directory and a base URL,
## which ntfy needs for them) with a 1 MiB file limit, as the in-process
## Skirl of the suite has.
NTFY_AUTH_PORT ?= 18091
# --dns: a loopback address where nothing answers, so the container resolves
# nothing outside this machine; no test contacts the outside (RC1 review,
# item 12; web/e2e/hostaddr.ts, NO_DNS). Pulling the image is the daemon's.
NTFY_TEST_ENV := --dns 127.0.0.2 -e NTFY_CACHE_FILE=/tmp/ntfy-cache.db \
	-e NTFY_VISITOR_REQUEST_LIMIT_BURST=1000000 -e NTFY_VISITOR_REQUEST_LIMIT_REPLENISH=1ms \
	-e NTFY_VISITOR_SUBSCRIPTION_LIMIT=10000 -e NTFY_VISITOR_TOPIC_CREATION_LIMIT_BURST=0 \
	-e NTFY_ATTACHMENT_CACHE_DIR=/tmp/ntfy-attachments -e NTFY_ATTACHMENT_FILE_SIZE_LIMIT=1M \
	-v $(CURDIR)/test/compat/testdata/templates:/etc/ntfy-templates:ro -e NTFY_TEMPLATE_DIR=/etc/ntfy-templates

wait_healthy = for i in $$(seq 1 60); do curl -sf http://127.0.0.1:$(1)/v1/health >/dev/null && exit 0; sleep 0.5; done; \
	echo "ntfy did not become healthy"; docker logs $(2); exit 1

compat-golden: compat-golden-open compat-golden-auth

compat-golden-open:
	@docker rm -f -v $(GOLDEN_NAME) >/dev/null 2>&1 || true
	docker run -d --name $(GOLDEN_NAME) -p 127.0.0.1:$(NTFY_PORT):80 $(NTFY_TEST_ENV) \
		-e NTFY_BASE_URL=http://127.0.0.1:$(NTFY_PORT) $(NTFY_IMAGE) serve
	@$(call wait_healthy,$(NTFY_PORT),$(GOLDEN_NAME))
	SKIRL_COMPAT_URL=http://127.0.0.1:$(NTFY_PORT) SKIRL_COMPAT_TARGET=ntfy SKIRL_COMPAT_SLOW=1 \
		go test -count=1 -v ./test/compat/; status=$$?; \
		docker rm -f -v $(GOLDEN_NAME) >/dev/null; exit $$status

# The auth tests, then (last, because it locks the address out for a while)
# the failed-login limit. The sleep lets the 1-second token expire.
compat-golden-auth:
	@docker rm -f -v $(GOLDEN_NAME)-auth >/dev/null 2>&1 || true
	docker run -d --name $(GOLDEN_NAME)-auth -p 127.0.0.1:$(NTFY_AUTH_PORT):80 $(NTFY_TEST_ENV) \
		-e NTFY_BASE_URL=http://127.0.0.1:$(NTFY_AUTH_PORT) \
		-e NTFY_AUTH_FILE=/tmp/ntfy-auth.db -e NTFY_AUTH_DEFAULT_ACCESS=deny-all $(NTFY_IMAGE) serve
	@$(call wait_healthy,$(NTFY_AUTH_PORT),$(GOLDEN_NAME)-auth)
	@fixtures=$$(test/compat/ntfy-auth-fixtures.sh $(GOLDEN_NAME)-auth) || { docker rm -f -v $(GOLDEN_NAME)-auth >/dev/null; exit 1; }; \
		eval "$$fixtures"; sleep 2; \
		export SKIRL_COMPAT_URL=http://127.0.0.1:$(NTFY_AUTH_PORT) SKIRL_COMPAT_TARGET=ntfy; \
		go test -count=1 -v -run '^TestAuth' ./test/compat/ && \
		SKIRL_COMPAT_AUTH_LIMIT=1 go test -count=1 -v -run '^TestAuthFailureLimit$$' ./test/compat/; status=$$?; \
		docker rm -f -v $(GOLDEN_NAME)-auth >/dev/null; exit $$status

## lint: licence headers, web lint + typecheck, go vet, golangci-lint
lint: spdx web/node_modules/.package-lock.json
	cd web && npm run lint && npm run typecheck
	go vet ./...
	$(GOLANGCI_LINT) run

## spdx: every Go and TypeScript source file starts with the licence line; a
## generated file carries the licence of its source (internal/emoji/gemoji.go,
## internal/tmpl/gotext), and code ported from Sprig is MIT and names Sprig
## (internal/tmpl/funcs; see THIRD_PARTY_NOTICES.md)
spdx:
	@missing=$$(git ls-files --cached --others --exclude-standard '*.go' '*.ts' '*.tsx' | while read -r f; do \
		head -n1 "$$f" | grep -qx '// SPDX-License-Identifier: AGPL-3.0-only' || \
		{ grep -q '^// Code generated .* DO NOT EDIT\.$$' "$$f" && head -n1 "$$f" | grep -q '^// SPDX-License-Identifier: '; } || \
		{ echo "$$f" | grep -q '^internal/tmpl/funcs/' && head -n1 "$$f" | grep -qx '// SPDX-License-Identifier: MIT' && grep -q 'Masterminds/sprig' "$$f"; } || \
		echo "$$f"; done); \
	if [ -n "$$missing" ]; then echo "missing '// SPDX-License-Identifier: AGPL-3.0-only' first line:"; echo "$$missing"; exit 1; fi

## vendor-template: copy text/template from this Go's GOROOT into internal/tmpl/gotext, with Skirl's changes
vendor-template:
	go run ./scripts/vendortemplate

## vendor-template-check: fail if internal/tmpl/gotext differs from what vendor-template would write with go.mod's toolchain (CI runs it)
vendor-template-check:
	go run ./scripts/vendortemplate -check

## emoji: regenerate internal/emoji/gemoji.go from gemoji (fetched at a pinned version and checked)
emoji:
	go generate ./internal/emoji

## run: build and start with default settings
run: build
	./skirl serve

## docker: build the container image
docker:
	docker build \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg DATE=$(DATE) \
		$(if $(SOURCE_DATE_EPOCH),--build-arg SOURCE_DATE_EPOCH=$(SOURCE_DATE_EPOCH)) \
		-t $(IMAGE) .

## docker-companion: the Docker companion's image, skirl-docker:<VERSION> (cmd/skirl-docker, docs/help/docker.md)
docker-companion:
	docker build -f cmd/skirl-docker/Dockerfile \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg DATE=$(DATE) \
		-t $(COMPANION_IMAGE) .

## release-snapshot: every release archive and SHA256SUMS in release/, as the release workflow builds them (scripts/release), with this machine's Go and web/dist; the release itself builds in the Dockerfile's images (scripts/release/build-in-images.sh)
SNAPSHOT_VERSION ?= $(VERSION)
release-snapshot: web
	go run ./scripts/release build $(SNAPSHOT_VERSION) release
	@echo "release/SHA256SUMS written"

clean:
	rm -rf skirl skirl-e2e skirl-posture skirl.exe release web/dist web/e2e-results
