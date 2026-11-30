# Skirl — M6a build spec (admin console, topic tools, tokens, integration snippets)

M6 is split in two. **M6a** (this file) is everything an admin or topic owner does in the browser. **M6b** (next) is message features: attachments, scheduled delivery, update/clear/delete, Markdown, emoji tags, action buttons, icons, quiet hours.

For one Claude Code session. Read `docs/SPEC.md`, `docs/ntfy-compat.md`, `docs/specs/M5.md` and this file, and open `docs/design/mockups/topic-*.html` and `admin-diagnostics-*.html`. Where this file and SPEC.md disagree, this file wins for M6a and the difference goes in the report.

Branch `m6a-admin-console`, one PR: carried-over fix, compatibility work (section 1), server, web app, integration tests.

## Ground rules
- Research before code. What I checked on 2026-11-25, and what it means:
  - **Apprise** recognises an ntfy access token by its `tk_` prefix; any other token needs `?auth=token` added to the URL (seen in Apprise's own tests). Skirl's `skl_` tokens therefore do not work as a drop-in. → section 1.1.
  - **Home Assistant's built-in ntfy integration** (since 2025.5) takes a server URL plus username and password and then creates an access token for itself through ntfy's account API. Skirl has no account API, so that integration cannot sign in today. → section 1.2.
  - **Grafana** has no ntfy contact point; the usual route is a webhook plus ntfy's message templates, which Skirl does not have. The mockup's Grafana tab is **not built** in M6a; M6b decides on templates.
  - Skirl already accepts a token as the password of Basic auth with an empty user name, which is what shoutrrr-style URLs (`ntfy://:TOKEN@host/topic`) send.
- Not checked by me: the exact shapes of ntfy's account API, the exact request Uptime Kuma's ntfy provider sends, and the exact format of ntfy's tokens. Establish each from the source or from the golden ntfy container before building, and report what you found.
- The M5 rule applies to snippets: they are data in one table, and **no snippet ships unless a test in section 6 ran it**.
- No cgo. No new Go or web runtime dependency is expected; test-only tools (Python packages in a CI job) are fine. SPDX line on every new file. Secrets never in logs, answers or test output.

## Carried over from the M5 review (do this first)
When a request is authenticated by the `__Host-skirl_session` cookie and also carries a `skirl_session` cookie, the response clears the plain one. The plain cookie is set alongside the secure one when sign-in looks like plain HTTP; once the proxy is fixed it must not linger for 30 days holding a valid session. Test: sign in behind a proxy that hides HTTPS, fix the proxy, make one request, the plain cookie is gone and the session still works.

---

## 1. Compatibility for the tools people already use

### 1.1 Token format
- Find the exact format of tokens the golden ntfy container issues (prefix, length, alphabet) and what Apprise's ntfy plugin matches.
- New Skirl tokens use that format (expected: `tk_` followed by 29 characters). Existing `skl_` tokens keep working; nothing is migrated.
- If ntfy's format carries fewer than 128 bits of randomness, stop and report instead of adopting it.
- Update the CLI, API, docs, the masked display (`tk_••••••••4f2a`) and the tests.

### 1.2 The part of ntfy's account API that integrations call
- Read what Home Assistant's integration (through its `aiontfy` library) calls to sign in and create its token, and what the ntfy command-line client and Android app call when a user adds a server with a user name. Capture the real answers from the golden ntfy container with auth on.
- Implement only those calls, on ntfy's paths (expected: `GET /v1/account`, `POST /v1/account/token`, possibly `PATCH`/`DELETE /v1/account/token`), authenticated like the other ntfy routes (Basic or Bearer, never cookies), with ntfy's JSON shapes. Fields Skirl has no meaning for (billing, tiers, reservations) get ntfy's values for a self-hosted server without them.
- Tokens created this way belong to the signed-in user, are unscoped (that is what the caller expects), carry the label the caller sent or "Created by an ntfy client", count against the 100-token cap, and show in that user's token list like any other.
- Add each implemented call to the golden suite and to `docs/ntfy-compat.md`; list every account call you saw and chose not to implement, with the reason.

## 2. Native API additions (`/api/v1`, session cookie, M2 rules; admin unless marked)
Topics
- `POST /topics` — `{"name","display_name","visibility","retention_days"}`. Admins, and members with the create-topics right (who get a private topic they own).
- `DELETE /topics/{name}` — admin or the topic's creator. Removes the topic with its messages, grants, subscriptions and deliveries; open streams on it end.
- `GET /topics/{name}/access` — grants with user, read, publish; admin or creator. The existing `PUT`/`DELETE …/access/{username}` open up to the creator too.
- `PATCH /topics/{name}` opens up to the creator for `display_name`, `visibility` and `retention_days`.
- A creator who is demoted from the create-topics right keeps managing the topics they already own.

Tokens
- `GET /tokens?topic=<name>` filter; `PATCH /tokens/{id}` (`name`); `POST /tokens/{id}/rotate` — makes a replacement with the same name, scope and rights, returns its secret once, and revokes the old one in the same transaction.
- `GET /admin/tokens` — every user's tokens (never secrets): owner, name, scope, rights, created, last used, expires. `DELETE /admin/tokens/{id}`.

People
- Existing user routes, plus `POST /users/{id}/sessions/revoke` (sign out everywhere) and, on `GET /users`, per user: last sign-in, device count by state, token count.

Console
- `GET /admin/overview` — version and build, uptime, database size, counts (users, topics, devices by state), messages and deliveries for the last 24 hours and 7 days by status, the five busiest topics.
- `GET /admin/deliveries` — the delivery log, newest first, paged with a cursor; filters `status`, `user`, `topic`, `device`. One row per delivery with message title, topic, user, device, status, reason, times.
- `GET /admin/settings`, `PATCH /admin/settings` — default retention for new topics, default visibility for new topics, whether members may create topics by default, and the rate limits that are already stored settings. Locked (flag-set) values are marked as in M5. The public address and proxy settings stay on the Diagnostics page.

Every change made through these routes is logged at info level with who made it and what changed (never secrets).

## 3. Integration snippets ("Send to this topic")
One table, as with the M5 fixes: an entry per tool with a title, the fields or text to copy, and placeholders for server address, topic and token.

| Tool | What is shown |
|---|---|
| curl | one command with `Authorization: Bearer`, a title header and a body |
| Shell | a small `notify()` function for scripts and cron, reading the token from an environment variable |
| Python | standard library only (`urllib.request`), no third-party package |
| Apprise | the `ntfys://` URL form that works with the token format from 1.1 |
| Uptime Kuma | the values for its ntfy notification form (server URL, topic, priority, authentication method and token) |
| Home Assistant | the steps for the built-in ntfy integration (server URL, user name and password), relying on 1.2 |

- The server address is the stored public address, else the browser's origin.
- A token's secret exists only at creation. The snippet shows the masked token until the user presses "New token": that creates a token limited to this topic and to publishing, named `<topic>-publish`, and fills the snippet in the page until the user leaves it. Say so next to the button.
- "Send a test message" publishes through the app's own composer route and shows how many subscribed devices it goes to.

## 4. Web app
There are no mockups for the new admin sections. Build them in the visual language of `admin-diagnostics-*.html` (same side list, headers, tables, status icons, spacing) and attach screenshots; the review is done on those.

Topic page — tabs as in `topic-*.html`: **Messages**, **Send to this topic** (section 3), **Access**, **Settings**.
- Access: who can read and publish; add a person; change or remove a grant; the visibility setting with one sentence on what each choice means. Shown to admins and the topic's creator.
- Settings: display name, retention, visibility, delete topic (type the name to confirm; says how many messages go with it).

Settings (every user) gains **Access tokens**: list, create (name, optional topic limit, read and/or publish, optional expiry), rename, rotate, revoke. The secret is shown once with a Copy button and a warning that it will not be shown again.

Admin — the side list from the mockup, all sections now real:
- **Overview**: the figures from `/admin/overview`, plus the Diagnostics summary line linking there.
- **People**: table (name, role, state, last sign-in, devices, tokens); add person (user name, display name, role, create-topics right, initial password with a "generate" button); edit; reset password; sign out everywhere; disable or enable; delete (says what goes with them: tokens, devices, subscriptions). The last active admin cannot be demoted, disabled or deleted, and the page says why.
- **Topics**: table (name, visibility, retention, messages, subscribers, last message); new topic; links to each topic's Access and Settings tabs.
- **Tokens**: everyone's tokens with owner and last use; revoke.
- **Delivery log**: filterable table from `/admin/deliveries`; a row opens the message.
- **Diagnostics**: unchanged.
- **Settings**: the values from `/admin/settings`.

All of it works at 390 wide (tables become stacked cards) and passes the axe check in both themes.

## 5. Out of scope
M6b's list above; an audit log screen; e-mail invitations; importing users or topics from an existing ntfy server; ntfy account calls that integrations do not use; Grafana and other snippets beyond section 3; cloud mode (M7).

## 6. Tests
- Go: every new route (admin, creator, other member, token, signed out); topic deletion ending streams and removing rows; rotate being atomic; the token format; the account API subset against captured ntfy answers; the cookie clean-up.
- Golden suite: the implemented account calls and a token in the new format, against the auth-enabled ntfy container.
- End to end in the browser: an admin adds a person, makes a private topic, grants them read access, the person signs in and sees it; a creator manages their own topic and cannot touch another; create, rotate and revoke a token from Settings; delete a topic; the delivery log filters.
- **Integration job in CI** — each snippet's text is read from the app's snippet table, filled in, and run for real against a Skirl server; the message must arrive with the right title and body:
  1. curl, the shell function, and the Python snippet.
  2. Apprise: `pip install apprise`, the CLI with the snippet's URL.
  3. Home Assistant's path: `pip install aiontfy`, then the same calls its integration makes — sign in with user name and password, create a token, publish with it, subscribe.
  4. Uptime Kuma: the exact request its ntfy provider sends for the form values the snippet shows, reproduced from its source at a pinned version (cite the file and version in the test).
- Screenshots of every admin section and the four topic tabs at 1440 in both themes, and of People and a topic's Access tab at 390.

## Acceptance
- Everything that needs the `ntfy user`, `ntfy access` and `ntfy token` commands in ntfy can be done in the browser: add, change, disable and remove people; reset passwords; grant and revoke topic access; set who may read or publish without signing in; create, rotate and revoke tokens.
- Apprise with a plain `ntfys://<token>@host/topic` URL delivers a message, with no extra parameter.
- The calls Home Assistant's integration makes succeed against Skirl (test 3).
- A topic's creator can run that topic without being an admin, and cannot see or change anyone else's.
- No snippet is shown that no test ran.
- All earlier suites, both golden runs and CI still pass; no cgo; report binary and bundle sizes.

## Report back
- What was built and how each acceptance line was verified.
- What you found for ntfy's token format, the account calls each client makes, and Uptime Kuma's request — with sources.
- Account calls seen and not implemented, with reasons.
- Anything in this spec that was wrong or unclear, and anything left undone.
