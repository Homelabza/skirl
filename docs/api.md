# The native API (`/api/v1`)

The web app talks to Skirl through `/api/v1`, and so can you. Scripts that only
publish and subscribe should use the ntfy-compatible routes instead (`POST
/<topic>`, `GET /<topic>/json` and the rest, in
[ntfy-compat.md](ntfy-compat.md)): they take tokens and work with every ntfy
client. `/api/v1` is for what ntfy has no API for: the inbox and its read
state, devices, deliveries, and running the server.

The route table below is generated from the code: a test fails if a route is
added, removed or changes who may call it without this page changing too.

## Signing in

- **Session**: `POST /api/v1/auth/login` with `{"username": "…", "password":
  "…"}` sets an `HttpOnly` cookie: `__Host-skirl_session` over HTTPS (with the
  `Secure` flag), `skirl_session` over plain HTTP. Every request after that
  sends it back. `POST /api/v1/auth/logout` ends the session.
- **Token**: `Authorization: Bearer tk_…` (a token from **Settings → Access
  tokens** or `skirl token create`) is accepted only by the routes marked
  "signed in" below: `GET /api/v1/auth/me`, `GET /api/v1/topics`,
  `GET /api/v1/topics/{name}`, `GET /api/v1/topics/{name}/scheduled` and
  `GET /api/v1/templates`. Everything else needs a session, however wide the
  token's rights: managing accounts is a browser's job, and a leaked script
  token cannot change them.
- **Cross-origin requests** are refused on every route that changes something
  (403, code 40390): a page on another site cannot act with your cookie.
  `/api/v1` sends no CORS headers. Clients that are not browsers are not
  affected.

## Requests and answers

JSON in, JSON out (`Content-Type: application/json`). Unknown fields in a
request body are an error rather than ignored, so a typo does not pass
silently. Times are Unix seconds. Lists that can grow (the inbox, the delivery
log) come in pages: the answer's `next` is the cursor for the following page,
empty at the end.

## Errors

Every error has ntfy's shape, with the HTTP status repeated:

```json
{"code": 40301, "http": 403, "error": "forbidden", "link": "https://ntfy.sh/docs/publish/"}
```

| Status | When |
|---|---|
| 400 | The request is malformed: a field missing or out of range (`error` says which) |
| 401 | Not signed in, or the session or token is not valid (code 40101) |
| 403 | Signed in, but not allowed: not an admin, no access to the topic, a token where a session is needed, a cross-origin request |
| 404 | No such user, topic, token, message or device, or one you may not see (code 40401) |
| 409 | It already exists, or a limit is reached: a taken name, the 100-token limit (40992) |
| 413 | The body is too large |
| 429 | A rate limit: `Retry-After` says how many seconds to wait |

## Objects

**User** (`GET /api/v1/auth/me`, `GET /api/v1/users/{id}`)

```json
{"id": 1, "username": "ann", "display_name": "Ann", "role": "admin", "can_create_topics": true,
 "created_at": 1795660000, "disabled": false}
```

**Topic** (`GET /api/v1/topics`, `GET /api/v1/topics/{name}`): yours, with your
access and inbox state.

```json
{"name": "backups", "display_name": "Backups", "visibility": "private", "retention_days": 30,
 "created_at": 1795660000, "created_by": "ann", "can_read": true, "can_publish": true,
 "subscribed": true, "unread": 2, "unread_urgent": 0, "last_message_time": 1795669999,
 "muted_until": 0, "min_priority": 1, "can_manage": true, "devices": 2, "notified": [1, 1, 1, 2, 2]}
```

`visibility` is `private`, `public_read`, `public_write` or `public`.
`muted_until` is 0 (not muted), a Unix time, or 253402300799 (until switched
back on). `GET /api/v1/topics/{name}` adds, when push is on, `devices`: the
devices subscribed to the topic (every device of everyone who has it in their
inbox and may read it, each of which gets a line in the delivery log for
every message), and `notified`: how many of them a message sent now would be
pushed to at priority 1 to 5, a mute, a minimum priority, quiet hours, a
failing device and a disabled person left out. For a session that may send to the topic (never a token), `senders`
lists the templates that post to it, the most recent first: `{"template":
"wazuh", "files_revision": 5, "first_at": 1795660000, "last_at":
1795669999}`, where `files_revision` is the revision the sender's own files
report (a number of the files' own: only Skirl's Wazuh integration says one,
and it is left out when they say none) and the times are to within five
minutes. A topic no template posts to has none.

Whoever may read the topic, or runs it, also sees `grouping`: `{"repeats":
true, "quiet_minutes": 15}`, whether it groups repeats and how long a group
stays open after its last message (5 to 60 minutes). `PATCH
/api/v1/topics/{name}` takes it, either field alone, with the rights of
`retention_days`; a quiet time outside 5 to 60 is 400 (40099). `GET
/api/v1/topics/{name}` adds `grouping_24h`: `{"repeats": 374, "saved":
1496}`: how many messages of the last 24 hours joined a group, and how
many alerts on devices that spared, counted on every device for those who
run the topic and on your own for anyone else. `GET /api/v1/admin/overview` has the same for
the whole server, and the defaults of `/api/v1/admin/settings` a
`grouping` for new topics.

**Message** (`GET /api/v1/messages`, `GET /api/v1/messages/{id}`): ntfy's
message, plus `seq` (the inbox's order and cursor), `read`, and `updates`
(how many earlier versions an updated message has). `GET
/api/v1/messages/{id}` and the scheduled list add `can_delete`: whether you
may delete (or cancel) it, which only its sender (the token or person that
sent it), the topic's managers and admins may. A message in a group of
repeats (the same title, or the same text without one, at the same
priority from the same sender, while the group is open) has `group`:
`{"seq": 4100, "count": 375, "first": 1795660000, "last": 1795662250}`, the
group's name (the seq of its first message), how many of its messages are
still stored and the times of the oldest and newest. Only this API sends
it: the ntfy routes deliver every message as ntfy does.

```json
{"id": "hL8eRu7zKp2Q", "time": 1795669999, "expires": 1798261999, "event": "message",
 "topic": "backups", "title": "Nightly backup finished", "message": "pve-01 → offsite. 14 VMs, no errors.",
 "priority": 3, "tags": ["white_check_mark"], "sequence_id": "hL8eRu7zKp2Q",
 "seq": 4127, "read": false, "updates": 0}
```

Optional fields as in ntfy: `click`, `icon`, `actions` (buttons:
`{"action": "view", "label": "Open", "url": "…"}`), `attachment` (`{"name",
"type", "size", "expires", "url"}`), `content_type` (`text/markdown`).

`GET /api/v1/messages` takes `topic` (one topic instead of the whole inbox),
`unread=1`, `min_priority` (1 to 5), `q` (search words: title, message and
tags; the last word may be a prefix), `limit` (1 to 100) and `before` (a `seq`
cursor). It answers `{"messages": […], "next": "…"}`. A search looks at no
more than the newest 10,000 matches in your topics and stops after 2 seconds;
when it stops there, the answer also has `"cut_short": true`, and `next` (if
set) goes on where it stopped. One person runs one search at a time and the
server two at once; a search that cannot start within 2 seconds is refused
(429, code 42991). A list shows a group of repeats as one row, its newest
message, and counts it once in `unread`; a search shows every match.
`GET /api/v1/messages/{id}/group` lists every message of the message's
group, newest first, with `limit` and `before` as above (the message alone
if it is in none); `POST /api/v1/messages/{id}/group/read` and
`/group/unread` mark all of them for you. They answer as `GET
/api/v1/messages/{id}` does when you may not read the topic.

**Token** (`GET /api/v1/tokens`): masked. The secret is `token`, present only
in the answer to `POST /api/v1/tokens` and `POST /api/v1/tokens/{id}/rotate`.

```json
{"id": 7, "user": "ann", "name": "publish backups", "prefix": "tk_••••••••4f2a", "topic": "backups",
 "can_read": false, "can_publish": true, "created_at": 1795660000}
```

Create one with `{"name": "…", "topic": "backups", "can_read": false,
"can_publish": true, "expires_in": "30d"}` (`topic` and `expires_in`
optional).

**Device** (`GET /api/v1/devices`): a browser that receives pushes. Its push
endpoint is never sent back.

```json
{"id": 3, "label": "Pixel 9", "platform": "android", "installed": true, "origin": "https://notify.example.com",
 "state": "receiving", "created_at": 1795660000, "last_seen_at": 1795669000, "last_received_at": 1795669999,
 "endpoint_hash": "…"}
```

`state` is `receiving`, `waiting` or `failing`, with `state_reason` in plain
words when it is not `receiving`.

**Delivery** (`GET /api/v1/messages/{id}/deliveries`): one per device.

```json
{"id": 9912, "device_id": 3, "device_label": "Pixel 9", "status": "received", "attempts": 1,
 "created_at": 1795669999, "sent_at": 1795669999, "received_at": 1795670000}
```

`status` is `queued`, `sent`, `received`, `skipped` or `failed`; `reason` says
why for the last two (muted, quiet hours, below the topic's priority, the
subscription gone).

**Events** (`GET /api/v1/events`): server-sent events for the signed-in user:
`hello` first, then `message` (a new or updated message), `read` (read state
changed, here or in another tab: one message's `id`, a group's `group`, or
a topic's `through`), `topics` (the topic list changed),
`message_clear` and `message_delete`, each with its object as `data`; and
`changed`, `{"what": "tokens"}` (with `"topic"` for a topic's own lists), which
says that something shown elsewhere changed, never what: `people`, `tokens`,
`devices`, `deliveries`, `topics`, `access`, `scheduled`, `messages`,
`templates`, `settings`, `quiet` or `diagnostics`. Admin-only changes reach
admins' streams only, a topic's only streams that may read it
(internal/api/live.go). The web app keeps one open per tab.

**Diagnostics** (`GET /api/v1/admin/diagnostics`): `{"last": <run or null>,
"running": bool}`. The run is the last one stored, with every check but two
worked out again for the answer, from the lists the admin's pages show (the
devices of `/api/v1/admin/devices`, the delivery counts of
`/api/v1/admin/overview`); the database check, which writes to test, and
`push-reach`, which opens connections to the push services, are the stored
run's, of its time `at`. Asking when that run is older than five minutes, or
did not try a push service a device now uses, starts a new one in the
background (`running: true`); its end is a `changed` event, `diagnostics`.
The checks also run by themselves after the start, every 30 minutes, and
after the address or the proxy settings change.

**Compression**: the web app's files go out brotli- or gzip-compressed by
`Accept-Encoding`. Of `/api/v1`, only answers without message text or
secrets are gzipped (over 1 KB): the topic, people, device and template lists
and the admin figures (internal/api/compress.go says why no others).

## Routes

<!-- generated:routes -->
| Method | Path | Who | |
|---|---|---|---|
| GET | `/api/v1/setup/state` | anyone | Whether an admin exists, a setup token is needed, and setup is finished |
| POST | `/api/v1/setup/admin` | anyone | Create the first admin with the setup token (X-Setup-Token), only while nobody has ever had an account; signs them in |
| GET | `/api/v1/setup/probe` | admin session | What the server sees of this request (address, scheme, forwarded headers), for the connection test |
| GET | `/api/v1/setup/sse` | admin session | A test event stream, for the connection test |
| GET | `/api/v1/setup/ws` | admin session | A test WebSocket, for the connection test |
| PUT | `/api/v1/setup/address` | admin session | Store the public address |
| PUT | `/api/v1/setup/proxy` | admin session | Turn reverse-proxy mode on or off and set the trusted proxies |
| POST | `/api/v1/setup/skip` | admin session | Record a check the admin continues without |
| POST | `/api/v1/setup/complete` | admin session | Mark setup as finished |
| GET | `/api/v1/setup/qr.svg` | admin session | A QR code of the public address, to open on a phone |
| POST | `/api/v1/auth/login` | anyone | Sign in with a user name and password; sets the session cookie |
| POST | `/api/v1/auth/logout` | anyone | Sign out; clears the session cookie |
| GET | `/api/v1/auth/me` | signed in (session or token) | The signed-in user |
| POST | `/api/v1/auth/password` | session | Change your password (the current one is required); other sessions end, and the answer lists the tokens made before it |
| POST | `/api/v1/auth/activity` | session | The person used the app: the lock counts from now (sent by the app, at most once a minute while in use) |
| POST | `/api/v1/auth/unlock` | anyone | Enter the password again to unlock this browser's locked session |
| GET | `/api/v1/auth/sessions` | session | Your sessions: where each was made, when used, when it ends |
| DELETE | `/api/v1/auth/sessions/{id}` | session | End one of your sessions, with the devices it set up |
| PUT | `/api/v1/auth/lock` | session | Your own "Lock after", shorter than the server's |
| GET | `/api/v1/users` | admin session | List people |
| POST | `/api/v1/users` | admin session | Add a person |
| GET | `/api/v1/users/{id}` | admin session | One person |
| PATCH | `/api/v1/users/{id}` | admin session | Change a person: display name, role, password, may create topics, disabled |
| DELETE | `/api/v1/users/{id}` | admin session | Delete a person, with their tokens, sessions and devices |
| POST | `/api/v1/users/{id}/sessions/revoke` | admin session | Sign a person out everywhere |
| GET | `/api/v1/users/{id}/sessions` | admin session | A person's sessions |
| DELETE | `/api/v1/users/{id}/sessions/{sid}` | admin session | End one of a person's sessions, with the devices it set up |
| GET | `/api/v1/topics` | signed in (session or token) | The topics you may read or publish to, with your access |
| POST | `/api/v1/topics` | session | Create a topic |
| GET | `/api/v1/topics/{name}` | signed in (session or token) | One topic |
| PATCH | `/api/v1/topics/{name}` | session | Change a topic: display name, visibility, retention |
| DELETE | `/api/v1/topics/{name}` | session | Delete a topic and its messages |
| GET | `/api/v1/topics/{name}/access` | session | Who may read and publish to a topic |
| GET | `/api/v1/topics/{name}/scheduled` | signed in (session or token) | Messages waiting for their time: every one for those who may read the topic, else the caller's own |
| DELETE | `/api/v1/topics/{name}/scheduled/{id}` | session | Cancel a scheduled message: its sender, the topic's managers, admins |
| PUT | `/api/v1/topics/{name}/access/{username}` | session | Give a person access to a topic |
| DELETE | `/api/v1/topics/{name}/access/{username}` | session | Take a person's access away |
| PUT | `/api/v1/topics/{name}/subscription` | session | Put a topic in your inbox |
| DELETE | `/api/v1/topics/{name}/subscription` | session | Take a topic out of your inbox |
| GET | `/api/v1/tokens` | session | Your tokens (masked) |
| POST | `/api/v1/tokens` | session | Create a token; the secret is in this answer only |
| PATCH | `/api/v1/tokens/{id}` | session | Rename a token |
| DELETE | `/api/v1/tokens/{id}` | session | Revoke a token |
| POST | `/api/v1/tokens/{id}/rotate` | session | Replace a token's secret; the new one is in this answer only |
| GET | `/api/v1/admin/tokens` | admin session | Everyone's tokens (masked) |
| DELETE | `/api/v1/admin/tokens/{id}` | admin session | Revoke anyone's token |
| GET | `/api/v1/messages` | session | Your inbox: messages of your subscribed topics, newest first, with filters and a cursor |
| POST | `/api/v1/messages` | session | Publish from the web app |
| POST | `/api/v1/messages/read-all` | session | Mark everything read, in one topic or in all of yours |
| GET | `/api/v1/messages/{id}` | session | One message |
| GET | `/api/v1/messages/{id}/versions` | session | The earlier versions of a message that was updated |
| POST | `/api/v1/messages/{id}/read` | session | Mark a message read |
| POST | `/api/v1/messages/{id}/unread` | session | Mark a message unread |
| DELETE | `/api/v1/messages/{id}` | session | Delete a message, every version, for everyone: as DELETE /{topic}/{sequence id}, for its sender, the topic's managers and admins |
| POST | `/api/v1/messages/existing` | session | Which of the given message ids (at most 100) are still there for you: the app closes the notifications of the others |
| GET | `/api/v1/files/{file}` | session | A message's file, if you may read its topic now |
| GET | `/api/v1/messages/{id}/group` | session | Every message of a message's group of repeats, newest first, with a cursor (the message alone if it is in none) |
| POST | `/api/v1/messages/{id}/group/read` | session | Mark every message of a message's group of repeats read |
| POST | `/api/v1/messages/{id}/group/unread` | session | Mark every message of a message's group of repeats unread |
| GET | `/api/v1/events` | session | A server-sent event stream of your inbox: new messages, read state, updates and deletions |
| GET | `/api/v1/push/key` | session | The server's web push (VAPID) public key |
| GET | `/api/v1/push/quiet-hours` | session | Your quiet hours |
| PUT | `/api/v1/push/quiet-hours` | session | Set your quiet hours |
| GET | `/api/v1/devices` | session | Your devices |
| POST | `/api/v1/devices` | session | Register this browser's push subscription |
| PATCH | `/api/v1/devices/{id}` | session | Rename a device |
| DELETE | `/api/v1/devices/{id}` | session | Remove a device |
| POST | `/api/v1/devices/{id}/test` | session | Send a test notification to a device |
| GET | `/api/v1/messages/{id}/deliveries` | session | Which of your devices got a message, and when or why not |
| GET | `/api/v1/deliveries/{id}` | session | One delivery, for its device's owner or an admin |
| PATCH | `/api/v1/topics/{name}/subscription` | session | Mute a topic, or notify only from a priority |
| GET | `/api/v1/topics/{name}/capture` | session | What the topic caught while listening for a real message (its managers) |
| POST | `/api/v1/topics/{name}/capture` | session | Listen for a real message for 15 minutes |
| DELETE | `/api/v1/topics/{name}/capture` | session | Stop listening and forget what was caught |
| POST | `/api/v1/topics/{name}/capture/preview` | session | A template rendered against a body, for the topic's managers |
| POST | `/api/v1/receipts/{token}` | anyone | A device confirms a push arrived (the one-time token comes inside the push); the body may name its service worker's build |
| POST | `/api/v1/receipts/{token}/failure` | anyone | A device's service worker reports a step of its push handler that failed: the step, the error's name and a short message |
| POST | `/api/v1/receipts/{token}/closed` | anyone | A device's service worker reports that the person closed a repeats group's notification: no more of the group goes to that device until it ends |
| POST | `/api/v1/receipts/{token}/key` | anyone | After the push keys were replaced, a device's service worker asks for the new public key, with the token of a push that asked it to move |
| POST | `/api/v1/receipts/{token}/move` | anyone | A device's service worker sends its new subscription, made with the new push key, with the same token: the same device, its history kept |
| POST | `/api/v1/admin/push/rotate-key` | admin session | Replace the push key pair (after a leak of the database or a backup); devices move to the new one with their next notification |
| POST | `/api/v1/clients/seen` | session | This browser reports its platform and push state, for Diagnostics |
| POST | `/api/v1/admin/diagnostics/run` | admin session | Run the diagnostics now |
| GET | `/api/v1/admin/diagnostics` | admin session | The last diagnostics run |
| GET | `/api/v1/admin/devices` | admin session | Every device, with its state |
| POST | `/api/v1/admin/devices/{id}/test` | admin session | Send a test notification to anyone's device |
| GET | `/api/v1/admin/deliveries/recent` | admin session | The latest deliveries, for the overview |
| GET | `/api/v1/admin/deliveries` | admin session | The delivery log, with filters |
| GET | `/api/v1/admin/overview` | admin session | Counts and problems for the admin overview, and how many people are signed in |
| GET | `/api/v1/admin/topics` | admin session | Every topic, with message and subscriber counts |
| GET | `/api/v1/templates` | signed in (session or token) | Template names and their events, for "Send to this topic" |
| GET | `/api/v1/admin/templates` | admin session | Every template, built-in and custom, with its parts, and those the upgrade renamed |
| POST | `/api/v1/admin/templates/preview` | admin session | Render a template against a sample (30 a minute) |
| PUT | `/api/v1/admin/templates/{name}` | admin session | Create or replace a custom template |
| DELETE | `/api/v1/admin/templates/{name}` | admin session | Delete a custom template (a built-in of that name comes back) |
| POST | `/api/v1/admin/templates/renamed/dismiss` | admin session | Take the note of the templates the upgrade renamed away, for every admin |
| GET | `/api/v1/admin/settings` | admin session | The server's settings |
| PATCH | `/api/v1/admin/settings` | admin session | Change settings |
<!-- end:routes -->
