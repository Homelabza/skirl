# Contributing to Skirl

Skirl is one person's business, so it takes no outside code: **code contributions are not accepted**. A pull request from outside the project is closed without being merged, however small. What is welcome instead:

- **A bug**: open an issue on GitHub. Say which version (`skirl version`), how it is run (container, binary, behind which proxy), what you did and what happened instead. Never paste a real token or password.
- **A sender** (a tool Skirl should have a ready-made setup for): the issue form [A template for a tool](https://github.com/homelabza/skirl/issues/new?template=template-request.yml), with a body the tool sent, secrets taken out. **Connect a system** links to the same form. Any other feature: an issue saying what you would like and why.
- **No GitHub account?** Write to [support@skirl.app](mailto:support@skirl.app), with the same details.
- **A security problem**: privately, as [SECURITY.md](SECURITY.md) describes, never in an issue.

Skirl is licensed AGPL-3.0-only ([LICENSE](LICENSE)), so you may fork it and change it under that licence. The rest of this file is for people who do: what it needs, how it is laid out and how it is built and tested.

## Requirements

- Go 1.27 or newer
- Node.js 22.12 or newer (CI uses 26 LTS)
- GNU make
- Docker, for `make docker` and the targets below that say so
- Python 3.12 or newer as `python3`, only for `make e2e-integrations`, which makes its venv with it (macOS's own `python3` is older: put a newer one first on `PATH`, and delete `web/.venv-integrations` if an older one made it)

The project never uses cgo. Everything must build and test with `CGO_ENABLED=0` (the Makefile sets it).

## Layout

```
cmd/skirl/         main package: `serve`, `version`, `health`, `backup`, `restore`, and the `user`, `token`, `topic`, `template` commands
cmd/skirl-docker/  the Docker companion (docs/help/docker.md)
internal/server/   wiring: data dir, store, hub, auth, limits, routes, pruner, graceful shutdown
internal/api/      ntfy-compatible publish and subscribe, health, and the native /api/v1
internal/store/    Store interface, SQLite implementation, embedded migrations
internal/hub/      in-memory fan-out to live subscribers
internal/auth/     passwords, tokens, sessions and who may use which topic
internal/ratelimit/ request, subscription, topic-creation and failed-login limits; client addresses
internal/webui/    serves the embedded web app (or proxies to Vite in dev), and the licences at /licences/
licences.go        embeds LICENSE and THIRD_PARTY_NOTICES.md as they are, for internal/webui: no other copy to update
internal/tmpl/     message templates: the engine, its bounds, template files and the built-ins (builtin/*.yml)
internal/tmpl/gotext/ Go's text/template, copied with Skirl's changes (generated: make vendor-template)
internal/tmpl/funcs/  ntfy's template functions, ported from Sprig (MIT) or written fresh
internal/tz/       the embedded time zone database every zone lookup uses
internal/relay/    the interface for native apps' pushes, a no-op in this release
internal/push/     web push to the browsers, the delivery log, the push keys
internal/settings/ the settings that change while the server runs (address, proxy, wizard)
internal/diagnostics/ the server-side checks of Diagnostics
internal/attach/   the files attached to messages
internal/backup/   skirl backup and skirl restore
internal/dockerwatch/ the Docker companion's rules and client
internal/emoji/, internal/shorten/, internal/textsafe/, internal/lockfile/  small helpers (emoji tags, cutting text, escaping text for terminals, the data dir's lock)
internal/durations/ times as people write them ("1 minute", "500 ms"), read and written; web/src/lib/duration.ts is the app's, held to the same cases
web/               React + Vite + TypeScript app; web/embed.go embeds web/dist
deploy/            the Compose files, proxy configurations and systemd unit (made from the wizard's fix table)
test/compat/       black-box ntfy-compatibility suite
test/posture/, test/load/, test/installbox/  the release build's defaults, the load baseline, the install guide's disposable machine
scripts/           release, link check, install guide runner, generators
docs/              the install guide, Help (docs/help, also the app's), ntfy compatibility notes, the API; docs/specs is the record of how Skirl was built
```

## Build and test

```sh
make build             # web app, then ./skirl
make test              # Go tests, compat suite included (builds the web app first: package web embeds web/dist), web unit tests
make web-test          # the web app's unit tests only (Vitest)
make e2e               # the web app end to end in Chromium against ./skirl-e2e (Playwright; once: cd web && npx playwright install chromium)
make e2e-proxies       # the connection test behind real nginx, Caddy and Traefik containers (Docker; skipped in make e2e without it)
make e2e-integrations  # every "Send to this topic" snippet run for real: curl, sh, Python, Apprise, aiontfy, Uptime Kuma's request (Python 3.12+)
make e2e-webhooks      # every webhook entry run for real: Grafana, Alertmanager and Gitea containers, GitHub's and GitLab's requests replayed (Docker)
make race              # store, hub, auth, limits, push, settings, diagnostics, API, server, CLI and compat tests under the race detector (needs cgo, tests only)
make compat            # the ntfy-compatibility suite against Skirl, in-process
make compat-golden     # the same suite against real ntfy containers, open and with auth (Docker)
make lint              # licence headers, oxlint + tsc on the web app, go vet, golangci-lint
make run               # build and start on :8080
make docker            # container image skirl:dev
make release-snapshot  # every release archive + SHA256SUMS in release/, with this machine's Go and web/dist (scripts/release)
scripts/release/build-in-images.sh VERSION DIR  # the same, as the release builds them: from the commit, in the Dockerfile's images (Docker)
make vendor-template-check  # internal/tmpl/gotext matches go.mod's Go (CI)
go run ./scripts/linkcheck  # every relative link and #anchor in the Markdown resolves (CI)
make posture           # the security posture of a release build started with its defaults (test/posture; CI)
go run ./test/load     # the load baseline of docs/performance.md (a few minutes)
```

`go build ./...` and `go test ./...` need `web/dist` to exist. Run `make web` once after cloning.

A change is finished when `make lint test` passes, CI is green, and new behaviour comes with tests.

Some documentation is generated from the code, and a test fails when the two disagree:
- `docs/help/configuration.md` and `docs/help/commands.md`: every flag and environment variable. After changing one: `go test ./cmd/skirl -run TestConfigurationReference -args -update-docs`.
- `docs/api.md`: the `/api/v1` route table. A new route needs a summary in `internal/api/routes_doc_test.go`, then `go test ./internal/api -run TestAPIReference -args -update-docs`.
- `deploy/` and the configurations in `docs/reverse-proxy.md`: made from the setup wizard's fix table. After changing it: `cd web && npm run deploy-examples`. `docs/install.md` shows the deploy files whole, and `web/tools/deployExamples.test.ts` fails when one differs.
- `docs/help/template-functions.md`: every template function, from `internal/tmpl/funcs/docs*.go`. After adding a function or changing its entry: `go run ./scripts/helpfuncs`.
- The image tag and the downloads that `README.md`, `deploy/`, `docs/install.md`, Help and the Send tab's companion give a reader: from `VERSION` (a pre-release's own version, `1` from 1.0.0 on; `docs/install.md`'s downloads and attestations name the version itself). After changing `VERSION`: `go run ./scripts/release install-docs` (`TestInstallDocsAreCurrent` fails until it is run).
- What Help's example outputs say a build is: the version `skirl version` prints, the database's schema (in `skirl version`, backup, restore and their refusals), the Go it is built with and the Wazuh files' revision the Send tab quotes. They come from `VERSION`, the newest migration, `go.mod` and `REVISION` in `deploy/wazuh/custom-skirl.py`; `scripts/release/helpfacts.json` says where each one is. After changing one, a new migration included: `go run ./scripts/release install-docs`. `web/tools/helpVersions.test.ts` fails for a value that differs, and for a version, schema, Go version, build or revision in an example output that no entry of helpfacts.json covers.
- The version Help's Upgrading page goes back to, with its image and archive: the newest version in `scripts/release/published.json` older than `VERSION` (for a release, the newest release, when there is one), written by the same `install-docs`. Once a release is published, add its version to that list in the next pull request: the release workflow refuses to go ahead otherwise. Its plan checks the list against GitHub's published releases (`go run ./scripts/release check-published`), on a tag before anything is published and on every dry run: each release published before the one being made must be listed, under `versions` or `never`, and each version under `versions` must be published. A version built and never published goes under `never`, and is never named.
- `THIRD_PARTY_NOTICES.md`, from its marker line on: every Go module of the two programs, every production package of the web app and every font, with their licences. After adding, removing or upgrading a dependency (a Dependabot pull request too, when a licence changed): `go run ./scripts/release notices` (it needs `web/node_modules`; `TestNoticesAreCurrent` fails until it is run).
- Each sender's steps and events table on its help page in `docs/help/`: the same text the app shows, from `web/src/topic/snippets.ts` and `webhookSnippets.ts`. After changing a sender's steps: `cd web && npm run help-senders` (`web/tools/helpSenders.test.ts` fails until it is run).

No test contacts anything outside this machine, and a run that tries fails, saying what was tried:
- Go: in every test binary the push dialer refuses any name but `localhost` before it is looked up and any address that is not loopback before a socket is opened, and Go's default HTTP client is held to the same; the test binary then ends at once with status 3 and the tests running (`internal/push/offline.go`). Nothing to set: it is on wherever `go test` runs.
- Vitest: each worker refuses a connection to anything but this machine (the loopback, `localhost`, its own addresses, as its interfaces and, on Linux, the kernel's local table have them, and its Docker bridges' networks), and a test file that tried fails, even one that caught the refusal (`web/tools/offline.setup.ts`).
- Playwright: every Skirl the tests start refuses as Go's tests do and writes the attempt down; every Chromium sends whatever is not for this machine, or a name a test maps to it, to a sink on 127.0.0.1 that refuses and writes it down, and resolves no other name; every Node process of the run refuses as Vitest's do; the global teardown fails the run when anything was written (`web/e2e/offline.ts`). In the e2epush build, the push services Diagnostics tries are the fake push service, so its check passes or fails as the test arranges. Test containers get a DNS server that answers nothing, so a tool's own update check or telemetry fails at once (`NO_DNS`, `web/e2e/hostaddr.ts`); pulling images is the Docker daemon's and is allowed.
- Not covered: the programs a test starts that are neither Node nor a Go test binary (curl, Python, sh, git, a release build of `skirl serve`), a Go library's own sockets, and a container contacting an address directly. Point them at 127.0.0.1.

`docs/install.md` is followed in CI: `go run ./scripts/installguide -path <name>` writes each file it shows, runs each command, and runs each step's check until it answers what the page says (the markers are explained in `scripts/installguide`). The help pages in `docs/help/` are the app's Help: a command marked `<!-- test -->` is run by `web/e2e/help.spec.ts`, and a "Learn more" link in the app must name a page and heading that exist (`web/tools/help.test.ts`). A command is always alone in its own copy box, never in a sentence, with what it prints shown apart (a sender's step's `prints`); `web/tools/copyBoxes.test.ts` fails for a shell command in the prose of a sender's steps, a help page or the app.

Every Go and TypeScript file starts with `// SPDX-License-Identifier: AGPL-3.0-only` (`make spdx` checks it). The exceptions carry the licence of what they come from, listed in `THIRD_PARTY_NOTICES.md`: generated files (`internal/emoji/gemoji.go`, `internal/tmpl/gotext`) and the functions ported from Sprig (MIT, naming Sprig in their header).

Message templates run text written by anyone who may publish, so treat every template as hostile:
- Nothing is copied from ntfy. ntfy's source may be read to learn names, argument orders and limits; functions are ported from Sprig or written fresh.
- `internal/tmpl/gotext` is generated from the toolchain's GOROOT by `make vendor-template`. Change `scripts/vendortemplate`, not the generated files; re-run it when the Go version in `go.mod` changes. CI runs `make vendor-template-check` and fails when the copy differs from what the script makes with `go.mod`'s toolchain; if Skirl's changes no longer apply to a new Go, the script stops without writing anything.
- A new function needs an entry in `internal/tmpl/funcs/docs*.go` (then `go run ./scripts/helpfuncs`), its size cap, a case in `test/compat/testdata/template_functions.json` with ntfy's answer (when ntfy has it), and a place in `internal/tmpl/bounds_test.go` if it can build a large value. It runs on the publish's `funcs.Meter` (`internal/tmpl/funcs/meter.go`): a loop over a value calls `m.check()`, so the deadline stops it, and a value it makes is counted with `m.reserve` before it is made when its size is known; what its result does not show (values inside it) it charges with `m.add`. A call the deadline cannot interrupt (one of Go's) must be bounded by its input.
- The built-in templates are tested against `internal/tmpl/testdata/builtin_cases.json`, exact output. After changing one, `go test ./internal/tmpl -run '^TestBuiltins$' -args -update` rewrites the expectations; read the diff before committing it.
- The fuzz targets (`FuzzGuard`, `FuzzRender`) run 30 s each in CI, and with the ones behind the `fuzz` tag (`internal/tmpl/templates_fuzz_test.go`, which hold every render to the engine's time, memory and output promises) and the functions' comparisons with the standard library (`FuzzRegexLikeGo`, `FuzzDeepEqualLikeReflect`) for 4 minutes each in the weekly security workflow; run them longer locally after touching the engine. Every target behind the `fuzz` tag, SEC1's input targets in `internal/api`, `internal/store`, `internal/emoji` and `internal/dockerwatch` included, runs its seed corpus in CI's Go job (`go test -tags fuzz -run '^Fuzz' ./...`).

A test in `test/compat` must pass against both Skirl and ntfy. If it describes behaviour Skirl changes on purpose, call `skirlDiffers(t, "<the difference>")` first and list the difference in `docs/ntfy-compat.md`. Requests carry the admin token unless a test sets its own `Authorization` (`""` for none); tests that need users and tokens call `needAuth(t)` and use the fixtures in `test/compat/fixtures_test.go`, which `ntfy-auth-fixtures.sh` recreates on ntfy. Never print a fixture's password or token.

## Code scanning

CodeQL reads the Go code, the web app's TypeScript and the workflows on every push to main, every pull request and every Monday (`.github/workflows/codeql.yml`); `.github/codeql/codeql-config.yml` says what it leaves out (test code) and why. Its alerts are on the repository's **Security** tab. A pull request fails **No new alert of high severity or above** when its analysis finds an alert of high or critical severity that main has neither open nor dismissed; a test holds that job (`scripts/release/codescanning_test.go`).

An alert is closed in one of these ways, and no other:
- fixed in code, with a test that fails before the fix;
- dismissed as a false positive, with the reason the flagged thing cannot happen, naming the guard and the test that holds the guard;
- dismissed as used in tests, for code that never ships;
- for behaviour Skirl means to have, dismissed as won't fix, naming the section of [claims.md](docs/security/claims.md) that states it.

Never because it is inconvenient, and never with a `// codeql` or `lgtm` comment in the code. Only the owner dismisses, once the reason is written in the pull request (`gh api -X PATCH repos/Homelabza/skirl/code-scanning/alerts/<number> -f state=dismissed -f dismissed_reason='false positive' -f dismissed_comment='<the reason>'`, the reason under 280 characters; `dismissed_reason` is also `used in tests` or `won't fix`), and then runs the pull request's job again.

## Commits

The project's own commits carry its commit address, `no-reply@skirl.app`, as author and committer, never a person's own address: the history is published with the repository. In the owner's clones:

```sh
git config user.email no-reply@skirl.app
```

A merge made on GitHub carries the merging account's GitHub no-reply address instead (`ID+USERNAME@users.noreply.github.com`, while the account keeps its addresses private), so the history holds both, and both are fine: neither is anyone's own address. Check 18 of `scripts/check-going-public.sh` fails on a commit with any other address; the commit address it accepts is written once, in `scripts/goingpublic/commit-address.txt`. [going-public.md](docs/security/going-public.md#0-before-you-start) gives the account's two settings and the check for each. A fork commits with an address of its own, never the project's.

## Versions

The `VERSION` file at the repository's root is the one place the version is written. The Makefile (`make build`, `make docker`, `make docker-companion`), both Dockerfiles' build arguments, both images' labels, `scripts/release` and CI read it; nothing else names a version but the documents' image tag and downloads and Help's example outputs, which `go run ./scripts/release install-docs` writes from it. A build from a commit other than the one that set `VERSION`, or from a tree with changes, adds `+<short commit>` (`1.0.0-test.6+97140aeda559`), so it never passes for the version itself. The Docker companion (`cmd/skirl-docker`) has the server's version.

The scheme:

- `1.0.0-test.N` were the builds the owner ran before the first release candidate; [docs/testing/test-builds.md](docs/testing/test-builds.md) is their record. They were never tagged or published.
- Then `1.0.0-rc.N`, release candidates, then `1.0.0`.
- After that, the patch number for fixes (`1.0.1`), the minor for features (`1.1.0`), and the major (`2.0.0`) only when an upgrade needs the admin to do something.

A pull request that changes what ships raises `VERSION` (then runs `go run ./scripts/release install-docs`, above), and says what changed for the people who run Skirl in `CHANGELOG.md`. (While the version was a test build it also added the build to `docs/testing/test-builds.md`; that record is closed.) What ships is the Go code and what it embeds, the web app, a Dockerfile, `deploy/` and `docs/help/`; tests, test data, CI, scripts and the rest of `docs/` do not, so a pull request that changes only those needs none of it. CI's version job checks this and says what to do; the same check locally:

```sh
go run ./scripts/release check-bump origin/main
```

`CHANGELOG.md`'s `1.0.0` section is the release notes being written: add to it, and keep it written for users, not from commit titles. A `v*` tag must be `v` plus `VERSION` (`v1.0.0-rc.1` for `1.0.0-rc.1`), or the release workflow refuses it.

## CI's runners

Every job's `runs-on` is the repository variable `RUNS_ON` (JSON); without it, GitHub's hosted `ubuntu-latest`. The public repository does not set it, so every job there runs on GitHub's runners. A private copy that should use self-hosted runners sets it:

```sh
gh variable set RUNS_ON --body '["self-hosted","Linux","X64","RUNNER-LABEL"]'
```

with the runners' own label for `RUNNER-LABEL`. The label is not written in the repository on purpose: it names the owner's machine, and a public repository would publish it (CI9, [going-public.md](docs/security/going-public.md#in-the-tree-ci9)).

One exception: a release run started by a `v*` tag runs every job on GitHub's hosted `ubuntu-latest`, whatever `RUNS_ON` says, so what is published is built on a fresh machine that no other repository's jobs have touched (`.github/workflows/release.yml`). Release dry runs follow `RUNS_ON`.

The variable is not what keeps anyone off the runners: a fork's pull request runs its own copy of the workflow files and can name the runners' labels itself. Only GitHub's settings stop it: the runner groups refusing public repositories, no runners of the repository's own, approval for every outside contributor's runs, pull requests limited to collaborators, and the rest in [docs/security/going-public.md](docs/security/going-public.md), each with the command that shows it. Before the repository is made public, every line of `scripts/check-going-public.sh` (read-only) must say `pass`; deleting `RUNS_ON` is one of them, so that every job then runs on GitHub's runners.

The self-hosted runners are permanent VMs, not fresh machines, so the workflows are written to run twice in a row and after a failed run:
- every job starts and ends with `scripts/ci/cleanup.sh` (the end with `--check`, which fails if anything of Skirl's is left running or listening): it removes Skirl's test processes, the containers, networks and volumes named `skirl…`, and the unused volumes made during the job (remove a test container with `docker rm -f -v`, so its anonymous volumes go with it);
- test containers carry the run's id in their names (`SKIRL_E2E_ID`);
- the install job follows `docs/install.md` inside a disposable machine, `test/installbox` (a privileged Ubuntu container with systemd and a Docker of its own), so the guide's apt packages, systemd units, users, `/etc/hosts` lines, test CA and ports never touch the runner; the box is deleted at the end.

A self-hosted runner needs Docker usable by the runner's user, passwordless sudo, and Chromium's system libraries, which the hosted runners install in each run (`--with-deps`). Install them once on each runner:

```sh
sudo npx -y playwright@1.65.1 install-deps chromium
```

(the version in `web/package-lock.json`; run it again when Playwright is upgraded).

## Working on the web app

Run the Vite dev server and point the Go server at it, so hot reload works:

```sh
cd web && npm ci && npm run dev                 # terminal 1, serves :5173
./skirl serve --dev-web=http://localhost:5173   # terminal 2, open http://localhost:8080
```

- Server state lives in TanStack Query (`web/src/api/queries.ts`); the event stream (`web/src/api/events.ts`) updates the same caches. Pure cache updates go in `web/src/api/cache.ts`, with unit tests.
- Plain CSS with the variables in `web/src/styles/tokens.css`; no Tailwind, no CSS-in-JS.
- The embedded app is served with a strict Content-Security-Policy (`internal/webui`): scripts only from Skirl's own origin (`script-src 'self'`, `object-src 'none'`), no inline scripts or `<style>` elements, nothing from other origins. Every answer of the server carries `X-Content-Type-Options: nosniff` (`api.Headers`), so nothing a sender wrote is ever a script of that origin. Two deliberate exceptions (docs/specs/M6b.md): with "Load pictures from other sites" on, `img-src` gains `https:`; and `/sw.js` has its own policy with `connect-src 'self' https: http:`, so the service worker can run a message's http action, which it does only once the reader agreed to its method and address (`web/src/sw/click.ts`; the page and the worker share the allowances through Cache Storage, `web/src/lib/allowedActions.ts`). Outside pictures never include Skirl's own address or one carrying credentials (`web/src/lib/externalImages.ts`), and the ntfy routes answer no picture, frame or script at all (`auth.EmbeddedLoad`). Code the app and the worker share must not be imported by both: the worker must stay one file, and the build fails otherwise. The end-to-end tests fail on any CSP violation, console error or dialog.
- Publisher text is always rendered as text; only `http`, `https`, `mailto`, `tel` and `geo` URLs become links (`web/src/lib/links.ts`).
- `make e2e` writes screenshots, axe summaries and a report to `web/e2e-results/`. Never print a password or token in a test.
- The service worker is `web/src/sw.ts`, built to `/sw.js` as a second Vite entry. It must import nothing the app imports, so it stays one file with no imports.
- The connection checks and the proxy fixes: `web/src/setup/checks.ts` decides each check from what the server saw (`/api/v1/setup/probe`); `web/src/setup/fixes.ts` is the one table of proxy fixes. Every snippet in it is run against the real proxy in `web/e2e/proxies.spec.ts` (Docker; the browser trusts a test certificate and maps `notify.test` to 127.0.0.1). Change a snippet only with that test passing, and add none without a test.
- The "Send to this topic" snippets: `web/src/topic/snippets.ts` is the one table. `web/e2e/integrations.spec.ts` reads it, fills it in as the page does and runs each entry against a Skirl of its own behind TLS: curl, sh and Python as they are, the Apprise CLI, Home Assistant's calls through aiontfy (`web/e2e/integrations/home_assistant.py`), and the request Uptime Kuma's ntfy provider sends, reproduced from its source at a pinned version. A table entry without a runner fails the test, so add none without one. The Python tools are pinned in the Makefile and CI (`apprise==2.3.0`, `aiontfy==0.8.6`, the version Home Assistant requires).
- Any webhook's generic template (docs/specs/T1b.md): its rules are `internal/tmpl/generic.go`, the field names in one list there. `internal/tmpl/testdata/generic/` holds real payloads of seventeen tools with their sources, and `snapshots.json` what generic makes of each; after changing a rule run `go test ./internal/tmpl -run Corpus -update` and read every changed snapshot before committing it. `testdata/wazuh/` does the same for the wazuh template. "Listen for a real message" is `web/src/topic/CaptureBuilder.tsx`; the template it writes is `captureTemplate.ts`, whose forms `internal/tmpl/generic_test.go` renders in Go.
- The admin console (`web/src/admin/`) is its own chunk, loaded when an admin opens it (`web/src/router.tsx`). Tables use `diag-table data-table` with a `data-label` on each cell, so they become stacked cards below 720 px.
- Push in the end-to-end tests: Playwright's Chromium cannot subscribe to a real push service, so the page gets a stub subscription and `web/e2e/fakepush.ts` plays the push service. It decrypts what the server sent and hands it to the worker through the DevTools protocol. The tests run `./skirl-e2e`, built with `-tags e2epush`, which may also send to that fake service on loopback. Release builds cannot. Real devices are checked by hand: `docs/testing/devices.md`.
