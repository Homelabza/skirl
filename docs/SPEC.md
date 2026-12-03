# Skirl v1 — build spec

Status: draft 1, 2026-11-24. Repository: `homelabza/skirl`. For use with Claude Code.
Parameter names and aliases for the ntfy-compatible API are in [`ntfy-compat.md`](ntfy-compat.md).
Mockups: https://claude.ai/artifact/6biTFCGJ9b41i6f9c1FwMm

## 1. What Skirl is
A self-hosted notification server with a hosted cloud option. Anything that can send to ntfy can send to Skirl by changing the URL. Skirl adds: setup with no config file, an admin console, server-side history with synced read state, and per-device proof of delivery.

Not in v1: native phone apps, push relay service, email/SMS/phone-call delivery, message templates, escalation, flood control, UnifiedPush, Matrix gateway, clustering.

## 2. Locked decisions
| Area | Decision |
|---|---|
| Name | Skirl (wordmark lowercase `skirl`) |
| Server | New Go server, single binary, web UI embedded with `embed` |
| Compatibility | ntfy publish + subscribe HTTP API |
| Phone client v1 | Installable web app (PWA) with web push |
| Product | Free self-hosted (no limits, no paid-only features) + paid hosted cloud, one codebase |
| Web UI | React + Vite + TypeScript, single-page app. No Next.js |
| Licence | Server and web app AGPL-3.0-only (SPDX `AGPL-3.0-only`; every Go and TypeScript source file starts with an `SPDX-License-Identifier` line). CLI and client libraries MIT or Apache-2.0. No outside code: issues are welcome, pull requests are not accepted (CONTRIBUTING.md) |
| Themes | Dark ("Night watch") and light, user-switchable, plus match-system |
| Native apps | Release 2. v1 server must already contain the device-key and relay protocol hooks (section 9.4) |

## 3. Stack
Use the latest stable release of each at build time. Versions in brackets are what research on 2026-11-24 saw; verify before pinning.

Backend
- Go, standard library `net/http` router.
- SQLite via `modernc.org/sqlite` (pure Go, no cgo, so cross-compiling and static binaries stay simple; expect some speed cost against the cgo driver). PostgreSQL via `pgx` for the hosted cloud. All SQL behind one store interface with two implementations.
- Web push: `github.com/ergochat/webpush-go/v2` (maintained fork; the original `SherClockHolmes/webpush-go` is flagged as inactive). If it does not fit, implement RFC 8291 + RFC 8292 directly; it is small.
- WebSocket: one maintained library (candidate `github.com/coder/websocket`) — not researched, verify.
- Password hashing: argon2id.

Frontend
- React [19.3], Vite [8.3], TypeScript [7.0], linted with oxlint (as built in M0).
- TypeScript 7 is new: before adding a web dependency, confirm it works with TypeScript 7. Checked on 2026-11-25 with TypeScript 7.0.2 and Vite 8.3: React Router 8.5, TanStack Query 5.108 and Base UI 1.9 type-check and build.
- Base UI (`@base-ui/react`, stable since Dec 2025, [1.9]) for unstyled accessible primitives. No Material UI, no stock shadcn theme.
- Styling: plain CSS with CSS variables for the two themes (section 11). No Tailwind.
- Service worker: one hand-written file built by a second Vite entry, plus a static manifest. `vite-plugin-pwa` 2.0 works with this toolchain (checked 2026-11-25) but adds 319 packages for a build step the app does not need, so it is not used.
- Data fetching and routing: TanStack Query [5.108] and React Router [8.5] in library mode (`createBrowserRouter`).

## 4. Repository layout
```
/cmd/skirl            main package: serve, admin subcommands
/internal/api         HTTP handlers (ntfy-compatible + native /api/v1)
/internal/store       store interface, sqlite and postgres implementations, migrations
/internal/hub         in-memory fan-out to live subscribers
/internal/push        web push sender, device registry, delivery log
/internal/auth        sessions, tokens, access checks
/internal/ratelimit   request, subscription, topic-creation and failed-login limits; client address behind a proxy
/internal/setup       first-run wizard checks
/internal/relay       release-2 relay client (interfaces and stubs only in v1)
/internal/webui       serves the web app (embedded files, or a proxy to Vite in dev)
/web                  React app; web/embed.go embeds web/dist (Go embed cannot reach a parent folder)
/docs                 this spec, ntfy-compat.md, specs/ (one work order per milestone), design/mockups/ (reference screens)
/test/compat          black-box tests of ntfy-compatible behaviour
LICENSE (AGPL-3.0-only), CONTRIBUTING.md
```

## 5. Configuration
- Zero required configuration. `skirl serve` with no flags starts on :8080, creates `./data` (SQLite file, attachments, generated secrets) and shows the wizard.
- Optional flags/env only: `--listen`, `--data-dir`, `--database-url` (Postgres), `--base-url` (pre-seed wizard), `--mode=selfhosted|cloud`, `--behind-proxy`, `--trusted-proxies`. From M5 the public address and the proxy settings live in the database and are set by the wizard; a flag given explicitly wins and shows as locked in the web app.
- Everything else is stored in the database and edited in the admin console.
- Docker: one image, one volume at `/data`, one port.

## 6. Data model
Every table carries `workspace_id`. Self-hosted has exactly one workspace; cloud has many. Do this from the first migration.

- `workspaces(id, name, created_at, plan)`
- `users(id, workspace_id, username, display_name, password_hash, role[admin|member], created_at, disabled_at)`
- `sessions(id, user_id, created_at, expires_at, user_agent)`, with `session_state(kind[browser|shared|installed], last_active_at)` (SEC2): a browser tab's session locks after "Lock after" without use and ends 30 days after sign-in; a shared computer's locks after 15 minutes and ends when its browser goes, or after 8 hours; the installed app's never locks or ends by itself. `device_sessions` ties each device to the session that registered it: ending the session removes the device.
- `topics(id, workspace_id, name, display_name, visibility[private|public_read|public_write|public], retention_days default 30, muted_default, created_by, created_at)` — `name` matches `[-_A-Za-z0-9]{1,64}` (ntfy rule).
- `topic_access(topic_id, user_id, can_read, can_publish)`
- `tokens(id, workspace_id, user_id nullable, name, token_hash, prefix, scope_topic_id nullable, can_read, can_publish, expires_at, last_used_at, created_at)` — shown once on creation, stored hashed.
- `messages(id char(12), workspace_id, topic_id, time, expires, sequence_id, title, body, priority 1-5, tags json, click, icon, actions json, markdown bool, attachment_id nullable, sender_token_id nullable, sender_ip, deleted_at)`
- `attachments(id, workspace_id, message_id, name, content_type, size, path, expires)`
- `subscriptions(user_id, topic_id, read_through_seq, created_at)` — puts a topic in the user's inbox; `muted_until` and `min_priority` join in M4.
- `read_marks(user_id, message_seq, read)` — exceptions to the per-topic high-water mark `read_through_seq`. A message is read when it has a mark saying so, or has no mark and sits at or below the high-water mark.
- `devices(id, user_id, kind[webpush|live|native], label, user_agent, platform, installed_pwa bool, push_endpoint, push_p256dh, push_auth, device_public_key nullable, created_at, last_seen_at, last_delivered_at, state[receiving|waiting|not_installed|failing], state_reason)`
- `deliveries(id, message_id, device_id, channel, status[sent|accepted|failed|skipped|queued], http_status, error, at)`
- `settings(workspace_id, key, value)` — base URL, VAPID keys, limits, wizard completion.
- Repeats (RC7): messages of one topic with the same priority as it counts (none is 3), the same subject (the title trimmed, or the text trimmed when there is no title) and the same sender (as a sequence's: the person, a narrowed token, or anyone without credentials) form a group while it is open: while its newest message still stored is younger than the topic's quiet time and its first younger than 4 hours. Every message stays a row of its own; three tables of their own, each row going with what it is keyed by (ON DELETE CASCADE), so deletes and the retention job need nothing new:
  - `message_groups(seq → messages, key, group_seq, began)` — a message's group: `key` is the first 32 hex characters of the SHA-256 of topic, priority, subject and sender; `group_seq` the seq of the group's first message (its name, kept after that message goes) and `began` that message's time. No row: in no group (a message with a sequence id, a clear or delete, one waiting for its time until it is delivered, one sent while its topic did not group, one stored before 1.0.0-rc.7). A message replaced by an update sent under its id is no longer one of its group.
  - `topic_grouping(topic_id → topics, repeats, quiet_minutes 5..60)` — a topic's grouping. No row: on, 15 minutes (every topic made before 1.0.0-rc.7); a topic made from then on gets a row with the admin's default for new topics (settings `topics.default_group_repeats`, `topics.default_group_quiet_minutes`).
  - `delivery_groups(delivery_id → deliveries, grouped, closed_at)` — a delivery of a grouped message: `grouped` 1 for a repeat on a device already alerted (skipped "grouped", or pushed quietly as an update of the notification there), 0 for the one that alerted it; `closed_at` when the device said the person closed its notification. No new delivery status.
  - The join decision is made in the insert's transaction, from the newest message of the same key (index `(key, seq)`); SQLite's one writer serialises it. PostgreSQL: the same tables (or the same columns on messages, topics and deliveries, as PostgreSQL has `ADD COLUMN IF NOT EXISTS`); the transaction takes `pg_advisory_xact_lock` on the key's first 8 bytes before reading the newest of its kind, so two publishes of one kind at once cannot both start a group.

Full-text search: SQLite FTS5 on title, body and tags (works in the pure-Go driver; checked 2026-11-25); Postgres `tsvector`. Same store method.

Ids are never used twice, by any table (T4, item 1). Every key the database generates (`id`, `messages.seq`) is `INTEGER PRIMARY KEY AUTOINCREMENT` in SQLite and an identity column (a sequence) in PostgreSQL, never max(id) + 1; every table added later with a generated key gets the same (a store test fails for a SQLite table without it). Moving data between engines carries each sequence's high-water mark, not the highest id left. A delete ends what it held at once: deleting a person ends their sessions, tokens, devices, pushes still on their way and every stream they hold (ntfy-compatible and the app's); deleting a topic, device or message stops its pushes.

## 7. HTTP API

### 7.1 ntfy-compatible surface (must pass /test/compat)
Publish
- `PUT|POST /{topic}` body = message; `POST|PUT /` JSON; `GET /{topic}/publish|send|trigger` with query parameters; binary PUT = attachment.
- Headers, aliases, priorities, delay rules and limits: as listed in `ntfy-compat.md`.
- `POST /{topic}/{sequence_id}` update; `PUT|GET /{topic}/{sequence_id}/clear` (alias `/read`); `DELETE /{topic}/{sequence_id}`. A sequence belongs to the sender of its first message (the token, or the person); from anyone else who may send, all three go to a sequence of the caller's own (SEC2, AUTHZ2; docs/ntfy-compat.md).
- Accept and ignore without error: `X-Firebase`, `X-UnifiedPush`, `X-Poll-ID`, `X-Email`, `X-Call`, `X-Template`.
- Response: the message JSON in ntfy's shape (`id`, `time`, `expires`, `event`, `topic`, ...).

Subscribe
- `GET /{topic}/json|sse|ws|raw`, comma-separated topics, `poll`, `since`, `scheduled`, filters.
- Events `open`, `keepalive` (45 s), `message`, `message_delete`, `message_clear`.
- `GET /v1/health` — returns healthy only if the database answers.

Auth accepted on both: Basic user:password, Bearer token, Basic with empty user and token as password, `?auth=` parameter.

Behaviour that differs from ntfy by design (document in `ntfy-compat.md`)
- Private by default. Anonymous requests work only on topics whose visibility allows it.
- An authenticated publisher with workspace-wide publish rights may create a topic by publishing to it (keeps the ntfy feel). Topic-scoped tokens cannot create topics.
- Errors use ntfy's JSON error shape and HTTP codes (401/403/429) so existing clients show sensible messages.

### 7.2 Native API (`/api/v1`, JSON, session cookie; Bearer for reads only)
- A Bearer token may call `GET /auth/me` and `GET /topics` (and `GET /topics/{name}`). Every other route except `POST /auth/login`, `POST /auth/logout` and `POST /setup/admin` needs a session cookie, including the lists `GET /users` and `GET /tokens`; a Bearer token gets 403 there, however wide its rights. Tokens are for scripts on the ntfy routes; managing accounts is a browser job.
- Auth: login, logout, current user, change password.
- Inbox: list messages across subscribed topics (filters: unread, min priority, topic, search, before/after cursor), mark read/unread, mark all read, run action.
- Repeats (RC7): a list shows a group as one row, its newest message, and counts it once (topic and inbox unread, the push badge); a search shows every match. Every message the app gets (lists, search, one message, versions, the stream's `message` event) has `group: {seq, count, first, last}` when it is in one. `GET /messages/{id}/group` (`before`, `limit`) lists a group's messages; `POST /messages/{id}/group/read` and `/group/unread` mark all of them for the caller (a `read` event with `group`); both have the access of `GET /messages/{id}`. A topic has `grouping: {repeats, quiet_minutes}` (changed with the rights of its retention) and, in its own answer, `grouping_24h: {repeats, saved}` (every device for those who run it, the caller's own for anyone else); `/admin/settings` has the default for new topics and `/admin/overview` the server's `grouping_24h`. None of it reaches the ntfy routes, which deliver and answer every message as before.
- Topics: CRUD, visibility, retention, subscribe/unsubscribe, mute.
- Tokens: create (returns secret once), list, rotate, revoke. A user holds at most 100 tokens that are neither revoked nor expired; creating another is 409 (40992), in the API and the CLI alike.
- Devices: register web push subscription, list, rename, remove, send test.
- Admin: users CRUD, settings, delivery log, diagnostics run, device table.
- Setup: wizard state and each check (section 10).
- Integration snippets: `GET /api/v1/topics/{id}/snippets?source=curl|uptime-kuma|home-assistant|grafana|apprise|python` returning ready text with the base URL and a chosen token name.

## 8. Access model
- Roles: admin, member. Admin sees the admin console.
- A request is allowed if: session/user has topic access, or token scope covers the topic and the operation, or topic visibility allows anonymous for that operation.
- Token prefix `skl_`. Tokens are opaque to clients.
- Session cookies are accepted on `/api/v1` only; the ntfy-compatible routes ignore them. That lets those routes answer any origin (`Access-Control-Allow-Origin: *`, as ntfy does) while `/api/v1` stays same-origin.
- Session cookie name: `__Host-skirl_session` (Secure) over HTTPS; `skirl_session` without Secure over plain HTTP, on any host, because a Secure cookie would never come back. The server logs a warning the first time it sends one over plain HTTP. HTTPS means TLS on the connection or, with `--behind-proxy`, `X-Forwarded-Proto: https` sent by a trusted proxy; the header is ignored otherwise.
- Open subscriptions are checked again whenever access may have been taken away, before they deliver anything more, and at every keepalive (45 s): the user must still exist and be active, the token or session still be valid (a stream opened with a password: the password not changed since), and every topic still be readable. Otherwise the stream ends. A session's stream is also checked when the session would lock or end, a token's when the token runs out. Taking access away ends a stream at once, whoever does it (SEC3, AUTHZ4): the database raises an access epoch in the same transaction as any such change (migration 0034's triggers), and the server reads it before handing out any message and whenever SQLite's `data_version` says another connection committed (four times a second), so the skirl commands' changes, made from another process, count too. Nothing published after the change reaches the stream; a stream with nothing published to it ends within a quarter of a second. A web push on its way checks again before it is sent when access changed since it was planned. A locked session's stream ends rather than waits: new messages must not arrive in a tab left alone.
- A locked session gets 40140 on every `/api/v1` route but sign-in, sign-out and unlock; only `POST /auth/activity` (sent by the app for real use) moves the lock. Every `/api/v1` and ntfy answer, and every file, is `Cache-Control: no-store`. Sign-out sends no `Clear-Site-Data` (browsers hold that answer back while they clear, and Chromium walks its whole cache: SEC3 A1); the app forgets what it keeps itself (its allowed action buttons, its notifications) and a page of the person's brought back by Back goes to the sign-in screen.
- A member allowed to create topics can learn that a topic name is taken: publishing to a free name creates the topic, while publishing to a taken one they may not use is refused. This is accepted. Everyone else gets the same answer for a topic they may not use and one that does not exist.
- Reserved topic names: `api`, `v1`, `assets`, `static`, `setup`, `m`, `app`, `fonts`, `docs`, `file`, `account`, `settings`, `login`, `signup`, `metrics`, `admin`, `inbox`, `topics`, `search`, and anything containing a dot.
- Rate limits per token, per user and per IP, on by default with generous values; honour `X-Forwarded-For` only when the wizard has confirmed a trusted proxy.

## 9. Delivery

### 9.1 Pipeline
publish → validate + store → hub fan-out to live subscribers → for each subscribed user's devices: decide (muted? below min priority? quiet hours?) → send → record a `deliveries` row for every device, including skipped and queued ones with the reason.

Repeats (1.0.0-rc.7, docs/specs/RC7.md; `internal/push/groups.go`). The store puts a message in a repeats group as it stores it (section 6). A message in no group, and the first of a group, go as above. A repeat, on each device `decide` would push it to:
- **alerts** it, as a first message would, when the device has no alert in the group (no delivery of the group's stored messages to it, not grouped, queued, sent or received): its first was skipped, the device is new, the alert's message was deleted or the alert failed;
- else is **grouped** (`delivery_groups.grouped = 1`): pushed now as a **quiet update** of the notification there when nothing of the group went to the device in its update interval and nothing is on its way; skipped with reason `grouped` otherwise, the device's **trailing update** being due one interval after its last push of the group, when the newest grouped row newer than that push is turned from skipped into queued and pushed with the count then. None goes to a device whose notification of the group was reported closed (`delivery_groups.closed_at`), until the group ends.
- The interval by engine (the push endpoint's host, else the User-Agent): Chromium 15 s (`push.UpdateEvery`); Firefox 60 s (it shows the banner again for each replacement); WebKit (iPhone, iPad, Safari on a Mac) never, as it ignores the tag and shows every push as a new notification with a banner.
- Every delivery of a message in a group has a `delivery_groups` row (written with the delivery). What each device was pushed of a group is kept in memory, read back from the store at Start for open groups (so a restart loses no trailing update) and when a repeat finds a device it does not know; an alert held there is checked against the store before a repeat relies on it.
- The worker reports a group's notification closed (`notificationclose`, or a tap) to `POST /api/v1/receipts/{token}/closed` with the token of the push it shows; rate-limited as receipts (the first report on a delivery of a group's message is not counted).

### 9.2 Live
WebSocket and SSE from the web app and from ntfy-compatible clients. A connected browser tab counts as a `live` device while connected.

### 9.3 Web push
- VAPID key pair generated on first start, stored in settings.
- One VAPID token per push service origin (its `aud`), key pair and subject (the device's origin), valid 12 hours and used for 2 hours, judged by the wall clock (`internal/push/vapid.go`): Apple asks for no new token more than once an hour, and RFC 8292 encourages reuse. A device still on the previous key pair gets that pair's token. The push library encrypts; Skirl builds the request.
- Payload is one JSON document that works both ways: a Declarative Web Push message (Push API, section 3.3) with `"web_push": 8030`, `"mutable": true` and `notification` (`title`, `body`, `navigate` — required by the spec — `tag`, `silent`, `mutable`, `data`). The Skirl fields the service worker uses are in `notification.data.skirl` (`v`, `id`, `topic`, `priority`, `time`, `receipt`, `unread`, `actions`, `withdrawn`, and `group` for a message in a repeats group: `{"seq", "count", "update"}`). The `tag` is `t<topic id>:<sequence id>` (topic ids are never reused).
  - A repeats group's push (9.1): the title starts with the count from 2 on, before a tag's emoji ("×12 …": every platform cuts a title's end, and Fit never cuts into the counter). An update has the tag of the device's alert of the group, `"silent": true`, the newest message's text, link and id; the worker shows it in place with `renotify: false` (classic path), headers `Urgency: low`, a TTL of at most 4 hours, and `Topic: skirlg<group seq>` on Mozilla's push service only (RFC 8030, 5.4: an offline device gets only the newest; not on FCM, where a topic makes a push the throttled collapsible kind). An update whose notification is no longer showing reports it closed and shows nothing where that costs nothing or next to nothing (Chromium; Firefox on Android; Firefox on a computer beside another notification or a window in view), else shows it again quietly (web/src/sw/group.ts).
  - A clear or a delete of a sequence takes its notification down (docs/specs/T4.md, item 2). A withdrawal, `{"skirl":{"v":1,"withdraw":[{"tag","time","why"}]}}` (not declarative, so no browser shows it), goes only to devices that were sent a version and whose User-Agent is Chromium-based or Firefox, not on iOS; it gets no delivery row, and a 404 or 410 marks the device failing as any push does. Every push carries `withdrawn`, the same entries for the sequences cleared or deleted in the last 3 days in the reader's topics (at most 8, dropped first when the payload does not fit), for Safari and iOS, where every push must show something. The worker closes them; where closing the last one out of view would cost the site (Chromium's budget, desktop Firefox's quota of 16), it gets one silent line in place instead (web/src/sw/withdraw.ts). The app closes the notifications of messages no longer there when it comes into view (`POST /api/v1/messages/existing`).
  - A browser that parses declarative pushes runs the service worker only for a mutable one. It then hands the worker the Notification it made (`event.notification`, with `data`) and no `event.data` (section 10.3). So the Skirl fields must sit in `notification.data`. Browsers without the declarative format hand the worker the whole document.
  - `mutable` is sent twice: at the top level, where the spec's parser reads it, and inside `notification`, in case a browser reads it there. Each parser ignores the copy it does not know. Drop the one Safari does not need once the device checklist settles it. (WebKit's parser reads the top-level one first and the inner one under a FIXME to remove it, NotificationJSONParser.cpp, per the RC7 research: the inner copy is the one to drop.)
  - When the worker gets a declared notification without Skirl fields, it shows that notification's own title, body and link: never less than the browser would have shown by itself.
- Do not send `app_badge` inside `notification`: a WebKit bug report shows a crash with the blog-post example. Re-test before using badges.
- Keep the encrypted record under 4096 bytes: truncate body, never the title; the app fetches the full message by id. (Fit cuts the title last, from its end, and never into a group's counter.)
- Map priority to the `Urgency` header; set TTL from topic retention capped at the push service maximum.
- On 404/410 from the push service mark the device `failing` and stop sending; show it in Diagnostics.
- No silent expiry of subscriptions. If a device has not confirmed receipt for N days, flag it; do not delete it.

### 9.4 Hooks reserved for release 2 (interfaces and schema only)
- `devices.device_public_key` and a registration endpoint that accepts it.
- `internal/relay` interface: `Send(ctx, deviceToken, ciphertext, meta)`; v1 ships a no-op.
- Message encryption to a device key must be possible without a schema change.

### 9.5 Device state rules (drive the Diagnostics screen)
- `receiving`: last push accepted and (for PWA) receipt beacon seen.
- `waiting`: push accepted by the push service but no receipt yet (desktop browser closed).
- `not_installed`: iPhone/iPad Safari session without a Home Screen install (`navigator.standalone` false and no push subscription).
- `failing`: push service rejected the subscription.

Each state carries a plain-language reason and, where one exists, an action (send install guide, re-enable, remove).

## 10. First-run wizard
Five steps, each a server-side or browser-side check with a pass/fail result, a plain explanation and a fix.
1. Admin account — create first user.
2. Public address — detect from the request; user confirms. Store as base URL.
3. Connection test
   - HTTPS in use at the public address. Checked from the admin's browser, not by the server fetching itself: on many home networks a server cannot reach its own public name from inside.
   - Forwarded headers present and consistent → enable trusted-proxy mode.
   - WebSocket upgrade and unbuffered streaming succeed through the public URL (the browser opens `/api/v1/setup/ws` and `/api/v1/setup/sse`).
   - On failure show the fix for the detected proxy (nginx, Caddy, Traefik; detect from `Server`/`Via` headers where possible, else let the user pick). "Continue without it" is allowed and recorded.
4. Push keys — generated automatically; show nothing to paste. Fail only if HTTPS check failed (explain that push needs public HTTPS).
5. Test notification — subscribe this browser, send, wait for the receipt beacon; offer a QR code/link to open on a phone, which lands on the install guide.

The wizard can be re-run from Admin → Diagnostics.

## 11. Web app

Screens (see mockups; wordmark `skirl`)
1. First-run wizard
2. Inbox (all topics, filters All / Unread / Urgent, mark all read)
3. Topic: Messages, Send to this topic (snippets + token; a sender already sending there is picked first, with the steps to repeat after an upgrade), Access, Settings
4. Admin: Overview, People, Topics, Tokens, Delivery log, Diagnostics, Settings
5. Phone: install guide (Safari), allow notifications, inbox with bottom tabs (Inbox, Topics, Search, Settings)
6. Settings (per user): theme, quiet hours, devices

Topic names follow the `[-_A-Za-z0-9]` rule (the mockups use `alerts-uptime`); each topic also has a free-text display name.

Design tokens
| Token | Dark | Light |
|---|---|---|
| ground | #0D0F12 | #FFFFFF |
| panel | #14171C | #F6F6F4 |
| raised | #1B1F26 | #E9E9E5 |
| line | #262B33 | #E2E2DD |
| line-soft | #1E2229 | #EEEEEA |
| outline | #3A414C | #C9C9C3 |
| control line / hover | #6B727D / #8A919C | #7D828A / #565B64 |
| text | #ECE8E1 | #15171A |
| text-2 | #C9C5BD | #3A3E45 |
| muted | #A7ADB7 | #565B64 |
| dim | #8A919C | #646972 |
| accent fill | #FFB224 | #FFB224 |
| accent text | #FFB224 | #9A5B00 |
| accent line | #FFB224 | #B06A00 |
| urgent fill | #FF6B4A | #FF6B4A |
| urgent text | #FF6B4A | #C2331A |
| ok | #7CC4FF | #0B6BCB |
| urgent tint / border | #1A1513 / #3A2A24 | #FFF4F0 / #F3CFC4 |
| urgent line (a button's edge on an urgent row) | #886B5E | #C06549 |

Text on accent and urgent fills is always the dark ink (#0D0F12 / #15171A).

Type: Space Grotesk (headings, 500/700), Inter (body, 400/500/600), JetBrains Mono (topics, times, tokens, code). Self-host the font files; no third-party font requests.
Shape: 2–6 px radii, hairline borders, no gradients, no shadows. Priority shown as a numbered square 1–5: urgent = filled, high = accent outline, others = neutral outline.
Status is never colour alone: check, triangle and cross icons accompany ok / warning / failed.
Accessibility: real buttons and links, visible focus, 4.5:1 text contrast in both themes, touch targets at least 44 px on phone layouts. Every form control's boundary (control line; a primary button's and a ticked checkbox's edge, and the focus ring, in accent line) is at least 3:1 against what is behind it in both themes (WCAG 2.2 SC 1.4.11), measured on every page by `web/e2e/layout.spec.ts`; line is for what only separates.

PWA
- Manifest with `display: standalone`, icons, theme colours for both themes.
- Service worker: precache the app shell; handle `push` (classic path), `notificationclick` (open `/m/{id}`, run actions), and post a receipt to `/api/v1/receipts/{token}` (a one-time token carried inside the encrypted push, so no cookie is needed).
- iOS: detect Safari-not-installed and route to the install guide before asking for notification permission. Wording of the Share steps must be checked on current iOS.
- Action buttons and images always render inside the app, since most browsers do not show them in the system notification.
- HTTP actions: run by the reader's browser, as in ntfy, never by the server (docs/specs/M6b.md, section 5). The page keeps `connect-src 'self'`; the service worker, served with `connect-src 'self' https: http:`, makes the request for a page's button and for a notification's, reading the action from the server by its id. Nothing is sent before the reader has seen the method and address and agreed, once or "always" for that topic and address on that device (SEC2, XSS2; kept in Cache Storage, which the worker reads); a notification's button that is not allowed opens the message in the app, which asks. CORS hides the answer from a target that does not allow Skirl's address but does not stop a simple request reaching it; an HTTPS page cannot call plain HTTP; the failure text says so.

## 12. Cloud mode (`--mode=cloud`)
Same binary. Adds: public signup with email verification, workspace creation, plan limits read from `workspaces.plan`, billing webhooks. Build after M6; keep it behind the mode flag so self-hosted builds contain no limits code paths that can trigger.

## 13. Milestones and acceptance
- M0 Skeleton — repo, licence files, CI (lint, test, cross-compile linux/amd64+arm64, darwin, windows), `skirl serve` serving an embedded placeholder page, Docker image. Accept: one command starts it; binary has no cgo.
- M1 Core messaging — store, migrations, publish and subscribe ntfy-compatible endpoints, hub, health. Accept: `/test/compat` passes for publish/subscribe; `curl -d hi host/topic` and the ntfy CLI both work against it.
- M2 Auth and access — users, sessions, tokens, topic visibility, rate limits. Accept: private by default; scoped token can publish to its topic only; all four ntfy auth forms work.
- M3 Web app shell — design tokens, both themes, login, inbox, topic view, live updates, read state sync, search. Accept: two browsers stay in sync on read state; matches mockups at 1440 and 390 widths.
- M4 Web push — VAPID, device registry, classic + declarative payload, receipts, delivery log. Accept: notification arrives with the tab closed on Chrome desktop, Android Chrome and an installed iPhone web app; each shows in the delivery log.
- M5 Wizard and diagnostics — the five steps, proxy fixes, device states, re-run. Accept: a fresh install behind a misconfigured nginx is diagnosed and the shown fix resolves it.
- M6 Admin console and topic tools — people, topics, tokens, snippets, settings, attachments, scheduled delivery, update/clear/delete by sequence id. Accept: every admin task that needs the CLI in ntfy can be done in the browser.
- M7 Cloud mode — section 12.

Each milestone is its own spec in `docs/specs/` → Claude Code session → diff review → merge. Done: M0–M5, M6a, M6b and M6c (device checklist `docs/testing/devices.md` still to be run). Next: R1, releasing self-hosted 1.0 (`docs/specs/R1.md`): published images and binaries, safe upgrades, backups, documentation. Then M7 (1.1): cloud mode and PostgreSQL.

## 14. Testing
- `/test/compat`: black-box HTTP tests written from ntfy's docs (headers, aliases, JSON publish, GET publish, since/poll, filters, auth forms, error shapes, limits). Where practical run the same suite against a real ntfy container to prove the tests describe ntfy correctly.
- Store tests run against both SQLite and Postgres.
- Web: component tests for the token/priority/status primitives; one end-to-end run of the wizard and of publish → inbox → read.
- Manual device matrix for M4: iPhone (current iOS, installed web app), Android Chrome, desktop Chrome, Firefox, Safari.

## 15. Proposed but not confirmed
- Missing-message alerts per topic ("alert me if nothing arrives by 03:00").
- Mirror mode: subscribe to topics on an existing ntfy server and copy messages in, for gradual migration.

If accepted they slot in after M6.

## 16. Unverified items to check before or during build
- Current behaviour of web push sound and badges on iPhone; exact Add to Home Screen steps on current iOS.
- Declarative Web Push outside Safari: Firefox announced it for version 162 (Nov 2026); Chromium has not implemented it. Every push carries both forms.
- Whether ntfy's Android/iOS apps work against Skirl unchanged (they use the subscribe API; iOS additionally needs ntfy.sh's relay) — nice to have, not a goal.
- Trademark and app-store availability of the name Skirl.
- On a real iPhone: whether an `https://` origin is accepted as the VAPID subject, whether the service worker still gets a push event for a declarative message (needed for receipts), and badge behaviour. See `docs/testing/devices.md`.
- The parameter tables in `ntfy-compat.md` were taken from summaries of ntfy's docs on 2026-11-22. Re-read https://docs.ntfy.sh/publish/ and https://docs.ntfy.sh/subscribe/api/ when writing the compat tests.
