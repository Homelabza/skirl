# Skirl — T1a build spec (first real-world test: fixes, finding your way, install guide)

On 2026-11-26 the owner ran a private build (`1.0.0-test1`) on his own server and used it from a Mac and a phone. The server, the wizard, the test notification and the phone all worked. What follows is everything that did not, or that he could not find without reading the code. Nothing here adds a notification feature; T1b and T1c do.

For one Claude Code session. Read `docs/SPEC.md`, `README.md`, `docs/install.md`, `docs/reverse-proxy.md` and this file. Branch `t1a-test-round`, one PR.

## Ground rules
- Research before code. Where this file says "I have not checked", check it from the source named before building on it, and say in the report what you found.
- The repository stays private. Nothing here publishes anything.
- Plain language in everything a user reads. No sentence in the app or the docs may need the reader to know Skirl's internals.
- No new runtime dependency without saying why in the report. No cgo. SPDX line on every new source file.

## What the test found
| # | Finding | Evidence |
|---|---|---|
| 1 | Pages load slowly | `internal/webui/webui.go` serves every file uncompressed. Behind a proxy that does not compress, the whole app crosses the wire at full size. (Not measured on his server; measure it.) |
| 2 | Overview said "1 server check needs attention. Checked 3 h ago." while Diagnostics, once opened and run, was healthy | The stored run (`diagnostics.Runner.Last`) is only replaced when someone presses "Run checks again". The 3-hour-old result was from the wizard, before the address worked. |
| 3 | Pages do not update by themselves | Only some admin lists poll (`web/src/api/setup.ts`, `manage.ts`); the rest load once. |
| 4 | "built unknown" at the foot of Overview | The image was built without `--build-arg DATE`. The page should not print "unknown". |
| 5 | "Set on the command line (--base-url); change it there." | He set it with `SKIRL_BASE_URL` in `.env`. `web/src/setup/ServerSettings.tsx` names only the flag. |
| 6 | "How do I create topics? Which template do I use? How do I connect my Wazuh server? Where do I read more?" | Topic creation is a `+` icon; connecting a system is a tab inside a topic that does not exist yet; templates are under Admin; there is no help anywhere in the app. |
| 7 | Nothing explains how to write a template | The editor has a one-line hint per field. `docs/` has no templates guide. |
| 8 | Getting from "container is healthy" to "it opens in my browser" took an afternoon | `docs/install.md` has no path for his setup (Cloudflare Tunnel straight to the container), no check after each step, and no "it works on the server but not in my browser" section. |

---

## 1. Compression
- Static files: every text asset (HTML, JS, CSS, JSON, SVG, web manifest, source maps if shipped) is available brotli- and gzip-compressed, made once (at build or at start, your choice; measure both) and never per request. Pick by `Accept-Encoding`; send `Content-Encoding` and `Vary: Accept-Encoding`; the ETag differs per encoding; `HEAD`, `If-None-Match` and `Range` keep working. Already-compressed types (PNG, WOFF2 and the like) are left alone.
- API JSON: gzip for responses over 1 KB when the client accepts it. Never for streams (`/api/v1/events`, the ntfy `/json`, `/sse`, `/raw` and `/ws` routes), never for `/file/`, and never for a response that carries a secret (a new token, the setup token check, anything with a password or key in it). Read up on BREACH before deciding the exclusion list and say in the report what you excluded and why. If you cannot make it clearly safe, compress static files only and say so.
- While there, look at what the first visit downloads: anything in the entry chunk that only admin or the wizard needs moves to a lazy chunk.
- Report a before/after table for a cold visit to `/login`, `/inbox` and `/admin/overview`: requests, bytes over the wire, bytes uncompressed. Add a test that fails when the compressed first load of `/inbox` grows more than 10% over the figure you report.
- Brotli is not in Go's standard library. Compressing at build with Node's `zlib` needs no new dependency; a Go brotli encoder would. Decide and say.

## 2. Server checks that are never stale
- The runner runs the checks itself: once shortly after the server starts listening, then every 30 minutes, and again right after a change to the public address or the proxy settings.
- `GET /api/v1/admin/diagnostics` on a result older than 5 minutes starts a run in the background and says so in the answer (`running: true`); the page shows the old result marked "checking again…" and replaces it when the run ends (section 3 delivers that).
- Overview never says "needs attention" about a result older than 30 minutes without re-checking first.
- The existing limits (one run at a time, one every 10 s) stay. A scheduled run that fails to start is logged, not fatal.
- Tests: a failing check that later passes disappears from Overview without anyone pressing a button.

## 3. Everything updates by itself
Rule: no page needs a reload to show a change made somewhere else. That covers the inbox (already live), the topic list, a topic's tabs, Settings (devices), and every admin page: Overview, People, Topics, Tokens, Delivery log, Diagnostics, Templates, Settings.

- Use the stream each tab already holds (`GET /api/v1/events`); do not open a second one (each open stream costs the server about 40 KB). Add events that say *what changed*, not the data: the client invalidates the matching queries and refetches. Admin-only changes go only to admins' streams.
- When the stream is down, fall back to polling every 30 s and return to the stream when it is back. Remove the fixed `refetchInterval`s this replaces.
- Refetch on tab focus after the tab was hidden for more than a minute.
- Test with two signed-in browsers: a change in one appears in the other within 3 s on every page listed above. List in the report any page you could not make live and why.

## 4. Small wording
- A setting fixed at start names where it was fixed: the flag when it came from a flag, the environment variable (`SKIRL_BASE_URL`) when it came from the environment. The server reports the source; `ServerSettings.tsx`, `StepAddress.tsx` and `TrustProxy.tsx` use it.
- The Overview footer shows the build date only when there is one.
- `docs/install.md`'s build-from-source command passes `VERSION`, `COMMIT` and `DATE` (the `Makefile`'s `docker` target already does).

## 5. "Connect a system"
One guided path from "I have a thing that should notify me" to "its first message arrived". Route `/connect`.

1. **What is sending?** A searchable grid of every sender Skirl has steps for (the tables in `web/src/topic/snippets.ts` and `webhookSnippets.ts`, which stay the single source), grouped: Scripts and commands, Monitoring, Code hosting, Chat-style webhooks, Something else. Each tile has one line saying what you will get.
2. **Where should it go?** Pick an existing topic or name a new one (suggest a name from the sender: `grafana`, `backups`). One sentence says what a topic is.
3. **Set it up.** Exactly what the topic's Send tab shows today for that sender (steps, fields, the publish-only token, the events to receive), reused, not copied.
4. **Waiting for the first message.** The page listens on the tab's stream and, when a message arrives in that topic, shows it with "It works." and two buttons: open the topic, connect another. After 2 minutes without one it shows the three usual reasons (wrong address, token missing, the sender cannot reach this server) and how to check each.

Ways in: the wizard's last step ends with "Connect your first system"; the empty inbox leads with it (the curl example stays below); a "Connect a system" button at the top of the sidebar's Topics section, with the `+` kept for an empty topic and labelled in words, not only an icon; the Topics page.

The topic's Send tab stays as it is and links to `/connect` for "something else".

## 6. Help, inside the app
A "Help" entry in the sidebar, route `/help` and `/help/<page>`. The pages are Markdown files in `docs/help/`, embedded in the binary and rendered with the Markdown renderer the app already has (lazy chunk), so the same text reads properly on GitHub and in the app, and exists once.

Pages, each short, each starting with the one thing most people came for:
- **Start here**: what a topic, a message, a subscription and a token are, in six sentences, and the three things to do first.
- **Topics**: creating, who can see one, public and private, muting, deleting.
- **Sending messages**: from the page, from a script, title, priority, tags, attachments, scheduled messages, replacing a message.
- **Connecting your systems**: how `/connect` works, the list of senders, and what to do when yours is not listed (it probably speaks ntfy: point it here; otherwise "Any webhook").
- **Templates**: section 7.
- **Tokens and access**: what a token can do, publish-only tokens, rotating, people and roles.
- **Phones and browsers**: installing to the Home Screen, allowing notifications, what "received" means, quiet hours.
- **When something does not work**: the troubleshooting list from section 8, plus where Diagnostics is.

Rules: a "Learn more" link from Topics, a topic's Send tab, the template editor, Tokens, Settings → Notifications and Diagnostics goes to the matching page and heading. A test fails when an in-app help link points at a page or heading that does not exist. Every command in a help page is run by a test where that is practical. Help pages are readable without signing in only if they hold nothing about this server; if in doubt, signed-in only.

## 7. Templates you can learn
- `docs/help/templates.md`: what a template is and when you need one (a sender that posts its own JSON); one worked example from a real payload, built up line by line (title, then message, then priority, then a link); the fields a template can set; reading nested fields safely and what happens when a field is missing; the eight or ten functions people actually use, each with a one-line example; the three common mistakes with their error messages; how to test in the preview before saving.
- A complete function reference generated from the code (name, what it does, one example), so it cannot drift: a test fails if a function has no entry or an entry has no function. It is a separate help page.
- In the editor (`web/src/admin/TemplateEditor.tsx`): a "How templates work" panel beside the fields with the short version and a link to the guide; a search box over the function reference that inserts the chosen function at the cursor; "Start from an example" offering the samples in `templateSamples.ts`; error messages that say which field and which line.
- Admin → Templates gets a first paragraph saying what the built-in ones are for and that each has ready-made steps under "Connect a system", with a link per template.

## 8. An install guide a stranger can follow
Rewrite `docs/install.md` and `docs/reverse-proxy.md` in this shape, the one the owner uses for his own servers: start from an empty folder; show every file whole; explain every line of `.env`; after **every** step give one command and the exact output that means it worked; end at "open the address".

One complete path per way of reaching the server, each standing alone (a reader follows one and never jumps):
- **Docker Compose on a machine at home, no proxy** (LAN only, plain HTTP, what does not work without HTTPS).
- **Cloudflare Tunnel** — new. The tunnel's public hostname points straight at the container (`http://skirl:8080`); `cloudflared` and Skirl share a Docker network; the DNS record is the one the tunnel creates, never a hand-made A record. This is the owner's setup and the one path proven outside CI.
- **Traefik that is already running** — labels on the Skirl service joining the existing proxy network.
- **Caddy**, **nginx** — from the tested table.
- **The binary with systemd**.

The two blocks that work on the owner's server, to be used as the Cloudflare Tunnel and Traefik examples (names made generic in the docs: `notify.example.com`, network `proxy`):

```
# /opt/docker/skirl/.env
SKIRL_BASE_URL=https://notify.example.com
SKIRL_SETUP_TOKEN=<output of: openssl rand -hex 32>
```
```yaml
# /opt/docker/skirl/compose.yml
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1
    container_name: skirl
    restart: unless-stopped
    env_file:
      - .env
    volumes:
      - data:/data
    networks:
      - proxy
    labels:   # only for Traefik; leave out for Cloudflare Tunnel
      - traefik.enable=true
      - traefik.docker.network=proxy
      - traefik.http.routers.skirl.rule=Host(`notify.example.com`)
      - traefik.http.routers.skirl.entrypoints=websecure
      - traefik.http.services.skirl.loadbalancer.server.port=8080
volumes:
  data:
networks:
  proxy:
    external: true
```
Cloudflare side: Zero Trust → Networks → Tunnels → the tunnel → Public hostnames → Add: the hostname, service `http://skirl:8080`.

**"It works on the server but not in my browser"** — a section in the install guide and the help page, with one command per cause and what its output means. All four happened in this test:
1. The name points at the wrong place (a hand-made record to a private address beside a tunnel).
2. The name was looked up before it existed and a DNS server still remembers "no such name" (how long that lasts, how to see it: `status: NXDOMAIN` with the zone's SOA line).
3. A network filter blocks the new name: another site on the same address opens, this one is reset during the TLS handshake. Nothing on the server can fix it; how to prove it and what to do.
4. A container with the same name already exists.

Check from the Cloudflare docs, not from memory: the current menu names, and that WebSockets and long-lived streams pass a tunnel without extra settings. Keep the `deploy/` examples in step with the docs through the existing `deploy-examples` test, and add the Cloudflare Tunnel compose file to it. The tunnel path cannot run in CI; mark it in the docs as "run by hand on 2026-11-26".

## Out of scope
New templates, the generic webhook, Wazuh (T1b); the Docker companion (T1c); the hosted cloud; anything in the ntfy-compatible API.

## Acceptance
- A cold first visit behind a proxy that does not compress transfers at least 60% fewer bytes than `1.0.0-test1` (report the real figures).
- Overview and Diagnostics never disagree, and neither shows a result older than 30 minutes as current.
- The two-browser test in section 3 passes for every page listed.
- A new admin who has just finished the wizard can connect a sender and see its first message without opening a topic's tabs, Admin, or any file in the repository (e2e test: wizard → Connect → curl → "It works.").
- Every page in section 6 exists, is reachable from the sidebar, and every "Learn more" link resolves.
- `docs/install.md` has a check after every step, and each path was followed from an empty folder in a container or VM in CI, except the tunnel path.
- Accessibility checks (axe) pass on `/connect` and `/help`, dark and light; both work at phone width.

## Report back
What you built per section; the compression table; what you excluded from API compression and why; any page not made live; every "I have not checked" item and what you found; anything in this spec that turned out wrong; new dependencies; what the owner should test by hand on his server.
