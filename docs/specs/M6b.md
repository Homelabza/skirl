# Skirl — M6b build spec (message features)

Attachments, scheduled delivery, update / clear / delete, Markdown, emoji tags, action buttons, icons and quiet hours. Message templates and the Grafana, GitHub and Alertmanager integrations that depend on them are **M6c**, not this file.

For one Claude Code session. Read `docs/SPEC.md`, `docs/ntfy-compat.md`, `docs/specs/M6a.md` and this file. Where this file and SPEC.md disagree, this file wins for M6b and the difference goes in the report.

Branch `m6b-message-features`, one PR, commits in the order of the sections below.

## Ground rules
- **ntfy v2.38.2 in the golden containers is the reference** for every wire detail in sections 1–3 and 5: status codes, error codes, header aliases, JSON field names, event names, edge cases. What I state here comes from ntfy's documentation (read 2026-11-25) and is to be confirmed against the container before it is built; where they differ, the container wins and the difference goes in the report. Every `501` row for these features in `docs/ntfy-compat.md` turns into golden tests.
- Checked for this spec on 2026-11-25:
  - `github.com/olebedev/when v1.1.0` (the library ntfy's docs name for natural-language times) builds here without cgo and parses "tomorrow, 3pm" and "Tuesday, 7am". Its test libraries appear in its `go.mod`; confirm none ends up in the binary.
  - `markdown-to-jsx@9.11.0` (no dependencies) type-checks and builds with TypeScript 7.0.2 and Vite 8.3, with raw HTML parsing switched off.
  - `gemoji@8.1.0` (MIT) carries 1,913 short codes including the ones ntfy's docs use as examples. It is a **data source for a generator**, not a runtime dependency (section 6).
- Not checked by me: that a service worker's own Content-Security-Policy governs the requests it makes (section 5 depends on it). Verify first; if it is false, stop and report instead of loosening the page's policy.
- Expected new dependencies: `olebedev/when` (Go) and `markdown-to-jsx` (web). Anything else needs a stated reason.
- No cgo. SPDX line on every new file. Secrets never in logs, answers or test output.

---

## 1. Attachments
Behaviour to match (ntfy docs): a `PUT`/`POST` with a binary body and `X-Filename` (aliases) uploads a file; a body over the text limit or one that is not valid UTF-8 becomes an attachment by itself; `X-Attach` (aliases) points at a file elsewhere and stores only the link; the message JSON carries `attachment` { `name`, `url`, `type`, `size`, `expires` }; uploaded files are served under `/file/`.

Storage and limits
- Files live in `<data-dir>/attachments/`, named by an unguessable id, never by anything the publisher sent. A row per file: message, name, detected type, size, expiry.
- Stored settings with these defaults, editable in Admin → Settings: file size 15 MB; total for the server 5 GB; total per visitor 100 MB; daily download volume per visitor 500 MB; expiry **7 days**, never longer than the topic's retention. (ntfy's default expiry is 3 hours; Skirl keeps messages for 30 days, so a 3-hour picture would be gone before most people look. This is a deliberate difference; list it under skirl-differs.)
- Uploads are streamed to disk with the size limit enforced while reading; a refused upload leaves nothing behind. Errors use ntfy's codes.
- An hourly job deletes expired files; the message stays and its attachment shows as expired.
- `skirl user`/topic deletion and message expiry remove the files they own.

Serving — uploaded files come back from Skirl's own address, so this is where the risk is:
- `GET /file/<id>.<ext>` needs no sign-in, as in ntfy: the link is the secret. Ids carry at least 128 random bits.
- The type is detected from the content, not taken from the publisher. Only `image/png`, `image/jpeg`, `image/gif`, `image/webp`, `video/mp4`, `audio/mpeg` and `application/pdf` are served inline with their type. **Everything else — HTML, SVG, XML, scripts, unknown — is served as `application/octet-stream` with `Content-Disposition: attachment`.**
- Every `/file/` response carries `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox; default-src 'none'`, `Cross-Origin-Resource-Policy: same-site` and no cookies are read or set on the route.
- Range requests work (video); downloads count against the visitor's daily volume.

Web app
- An image from Skirl's own `/file/` shows in the open message, lazily loaded, at most 360 px tall, opening full size on click. Other files show as a row with name, size, time left and Download.
- A file linked from another site (`X-Attach`) is shown as a link, never loaded automatically (see section 8).
- The composer gains "Attach a file" (also paste and drop): `POST /api/v1/messages` accepts `multipart/form-data` with the same fields plus one file, through the same publish code path.

Push: when the attachment is an image on Skirl's own address, the push carries its URL and the classic notification shows it where the browser supports notification images.

## 2. Scheduled delivery
Behaviour to match (ntfy docs): `X-Delay` and its aliases (`Delay`, `X-At`, `At`, `X-In`, `In`), JSON `delay`; a Unix time, an RFC 3339 time, a duration (`30m`, `2 days`) or natural language (`tomorrow, 3pm`); minimum 10 seconds, maximum 3 days; `X-Timezone` / `timezone` with an IANA name, an invalid one being a 400 only when a delay is set; publishing with `Cache: no` and a delay is refused.
- The message is stored at once and delivered when due: fan-out to streams, push, inbox, unread counts all happen then, not before. It survives a restart; anything that came due while the server was down goes out at start.
- Until due it is invisible to subscribers and polls, except where ntfy shows it (`scheduled` / `sched` poll parameter — confirm).
- Maximum delay is a stored setting (default 3 days). With no time zone given, use the server's local zone, as ntfy does.
- Web app: the composer gains "Send later" (date and time in the browser's zone); a topic's Messages tab gets a "Scheduled" filter for people who may publish there, each row with its due time and Cancel.

## 3. Update, clear and delete by sequence id
Behaviour to match (ntfy docs and `docs/ntfy-compat.md`): `X-Sequence-ID` on publish; `POST /<topic>/<sequence_id>` publishes an update; `PUT` or `GET /<topic>/<sequence_id>/clear` (alias `/read`) emits `message_clear`; `DELETE /<topic>/<sequence_id>` or `GET …/delete` emits `message_delete`; updating a scheduled message before it is due replaces it, and deleting one cancels it.
- All three need the right to publish to the topic.
- Skirl's meaning for its own clients:
  - **Update**: the inbox shows one row per sequence — the newest — with "updated N times" opening the earlier versions. Unread state follows the newest.
  - **Clear**: every subscriber's copy is marked read (a `read` event to each of their open tabs).
  - **Delete**: the messages of that sequence are removed for everyone, with their attachments and delivery rows; open tabs drop them at once.
- Push: the notification `tag` becomes the sequence id (which defaults to the message id), so an update replaces the earlier notification on the device instead of stacking. Clear and delete send no push; closing a notification already shown on another device stays out of scope.
- `/api/v1/events` gains `message_clear` and `message_delete`; `GET /api/v1/messages` gains `sequence_id` and `updates` (count).

## 4. Markdown
- A message flagged as Markdown renders with `markdown-to-jsx`, raw HTML parsing off. Supported: emphasis, links, code and code blocks, headings (rendered at body size steps, never larger than the message title), lists, quotes, rules.
- Links go through the M3 allow-list and open as external links do today. Images render only when they point at Skirl's own `/file/`; any other image becomes a link (section 8).
- The inbox row preview and push notifications show the text with Markdown markers left as they are sent (ntfy does the same); only the opened message renders.
- A test feeds hostile Markdown (raw HTML, `javascript:` links, image `onerror`, nested links, a 100 KB line) and asserts inert output and no CSP violation.

## 5. Action buttons
Behaviour to match (ntfy docs): up to three actions; types `view`, `http`, `broadcast`, `copy`; header and JSON forms; `clear` only after success.
- `view`: as today.
- `copy`: copies its value to the clipboard in the web app; not offered on notifications.
- `broadcast`: Android-only in ntfy; shown disabled with "Works in the Android app only".
- `http`: **run by the reader's browser, as in ntfy — never by the server.** (M3's hint text "Runs from the server in a later version" was wrong; replace it.) Method, headers and body as given; the result shows as done or failed next to the button; `clear=true` marks the message read after a 2xx.
  - The page's policy stays `connect-src 'self'`. The request is made by the service worker, whose own response headers allow `connect-src https: http:`; the page asks it by message and the same code serves notification buttons. Verify this works before building on it.
  - Where there is no service worker (plain HTTP that is not localhost), `http` buttons are disabled with "Needs HTTPS".
  - Two browser limits to say plainly in the failure text rather than a bare "failed": the target must allow requests from Skirl's address (CORS), and a page on HTTPS cannot call a plain-HTTP address.
- Push: up to two `view` or `http` actions as notification buttons where the platform allows.

## 6. Emoji tags and icons
- Tags that are emoji short codes become emoji in front of the title, the rest stay as labels — decided **on the server**, so the web app and push notifications agree and the browser ships no emoji table.
- A generator script in the repo turns `gemoji@8.1.0`'s data into a Go map; the generated file is committed with its MIT notice, and a test checks ntfy's documented examples (`warning`, `rotating_light`, `skull`, `+1`, `tada`).
- The native message JSON gains `emoji` (list) and keeps `tags` complete; ntfy's routes are unchanged (ntfy's clients map tags themselves). Push titles carry the emoji.
- `X-Icon` (JPEG or PNG URL): stored and returned as ntfy does; display follows section 8.

## 7. Quiet hours
- Per user, in Settings → Notifications: on/off, from and to (local times), days of the week, the user's time zone (taken from the browser, stored as an IANA name, editable), and "still notify me from priority" (default 5).
- During quiet hours a message below that priority gets a `skipped` delivery with the reason "quiet hours". It is in the inbox as usual; nothing is sent later.
- Works across midnight and across daylight-saving changes; tested with fixed clocks in several zones.

## 8. Pictures from other sites
One stored setting, **"Load images from other sites"**, default off, in Admin → Settings with one sentence on what it means (readers' browsers contact whatever address a publisher names).
- Off: publisher icons, externally linked image attachments and Markdown images from other sites are shown as links. The page's `img-src` stays `'self' data:`.
- On: they load, and `img-src` gains `https:`.
- Never `http:` images, and nothing is ever fetched by the server on a publisher's say-so.

## Out of scope
Message templates and the Grafana / GitHub / Alertmanager snippets (M6c); e-mail and phone-call delivery; UnifiedPush; closing notifications on other devices; a digest after quiet hours; S3 attachment storage; virus scanning; cloud mode (M7).

## Tests
- Golden suite: attachments (upload, automatic for long and non-UTF-8 bodies, external link, limits and their error codes, `/file/` fetch), every delay format and bound, time zones, update / clear / delete and their events, the four action types' parsing — each against ntfy and Skirl, with any intended difference tagged skirl-differs.
- Go: the `/file/` type table (an HTML file, an SVG with script, a polyglot image) and headers; limits under concurrent uploads; nothing left on disk after a refused upload; expiry and deletion; the scheduler across a restart and with a fake clock; sequence semantics and unread state; quiet-hours table; the emoji map.
- Web unit: Markdown hostile inputs; action result states; the "Scheduled" and "updated N times" row logic.
- End to end: upload an image from the composer and see it; a `curl -T` upload arrives with its file; an uploaded `.html` downloads instead of opening; schedule, see it listed, cancel; schedule 10 s ahead and receive it; update a message twice and see one row; delete by sequence and see it vanish from an open tab; a `copy` and an `http` action (against a local test endpoint that allows the origin); quiet hours producing a "quiet hours" delivery line.
- Screenshots: an opened message with an image, a file row, Markdown and three actions; the composer with "Send later" and an attachment; the Scheduled filter; quiet-hours settings — 1440 in both themes, and the opened message at 390.

## Acceptance
- Every row in `docs/ntfy-compat.md` that says 501 for attachments, delay or sequence ids now passes against the golden ntfy, apart from differences listed as intended.
- A file uploaded as `evil.html` or as an SVG containing script can never run in Skirl's origin.
- A message scheduled before a restart is delivered after it, once.
- Publisher-supplied content still cannot make a reader's browser contact another site unless the admin turned that setting on, and never makes the server fetch anything.
- The page's Content-Security-Policy is no looser than before, except `img-src` when the setting is on.
- All earlier suites, both golden runs and CI still pass; no cgo; report binary and bundle sizes.

## Report back
- What was built and how each acceptance line was verified.
- Every place the golden ntfy behaved differently from this spec's "behaviour to match" lines.
- The service-worker CSP finding.
- Dependencies added, with versions.
- Anything in this spec that was wrong or unclear, and anything left undone.
