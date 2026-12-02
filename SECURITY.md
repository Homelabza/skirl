# Security

## Reporting a vulnerability

Please report it privately, not in a public issue: on this repository's
**Security** tab, choose **Report a vulnerability** (GitHub's private
vulnerability reporting). Only the project's owner sees the report, and you
can follow the fix there. No GitHub account? Write to <support@skirl.app>.

Say what you found, how to reproduce it, the Skirl version (`skirl version`)
and how it is run (container, binary, behind which proxy). If it involves a
token or password, describe it; do not send a real one.

Reports are looked at as they arrive, and fixes are released as they are
confirmed. The advisory is published with the fix, with credit to you unless
you would rather not be named.

## In scope

- The server: `skirl serve` and its HTTP API, the ntfy-compatible routes, the
  command line (`skirl user`, `token`, `topic`, `template`, `backup`,
  `restore`, `health`).
- The web app Skirl serves, its service worker and the push it sends.
- Message templates: a template that escapes its limits (time, memory,
  output) or reaches the environment, files or network.
- The release: the images on `ghcr.io/homelabza/skirl` and
  `ghcr.io/homelabza/skirl-docker` and the tags that move to them, the
  archives, their checksums, attestations and SBOM, the workflows that build
  and publish them, and the examples in `deploy/`.

Not in scope: vulnerabilities in a reverse proxy, a push service or a
browser themselves; a setup that ignores what the setup wizard reports (for
example a server on plain HTTP on the internet); denial of service by
someone who has an admin account.

## Supported versions

| Version | Security fixes |
|---|---|
| The latest 1.x release | Yes |
| Older 1.x releases | Upgrade to the latest: upgrades within 1.x keep your data (docs/help/upgrading.md) |
| Release candidates (`-rc.N`) | No, once the release they lead to is out |

## Built in

What Skirl does by default, and what CI checks on every change
(`test/posture` runs the release binary with its defaults):

- Topics are private until an admin or their creator shares them, their
  files included: a file goes to whoever may read its topic at that moment,
  and by its link alone only on a topic anyone may read. The one exception
  is a notification's picture: its push carries a signed link that works
  without signing in while the push may wait for the device, and ten
  minutes more (at most three days and ten minutes), or until Skirl
  restarts. An admin can take a topic from the member who made it. Sign-up
  is closed: only an admin adds people.
- Session cookies are `HttpOnly` and `SameSite=Lax`. Over HTTPS through a
  proxy Skirl trusts, only the `__Host-` cookie, `Secure`, is set. Until then
  (proxy mode off, as it is before the setup wizard's proxy step, or the
  proxy not trusted) Skirl cannot tell HTTPS from plain HTTP, so it sets a
  cookie without `Secure` beside it and reads that one; the wizard's
  connection test and Diagnostics say so until the proxy is trusted. Tokens
  and passwords are stored hashed (tokens SHA-256, passwords argon2id).
- The web app's Content-Security-Policy lets scripts come only from Skirl
  itself (no inline scripts, nothing from other sites, no plugins), and
  every page, file, message and error Skirl answers with forbids MIME
  sniffing, so nothing a sender wrote can run as a script of Skirl's. Its
  pages may not be framed, are cut off from the windows that open them
  (`Cross-Origin-Opener-Policy`, over HTTPS and at `localhost`: browsers
  ignore it on plain HTTP elsewhere, so Skirl does not send it there), and
  switch off the browser features they do not use (`Permissions-Policy`).
- Uploaded files take their type from their content, never from the
  sender. Pictures (PNG, JPEG, GIF, WebP), MP4, MP3 and PDF open in the
  browser; everything else is a download. Either way a file is served in
  a sandbox with no rights, never as a page of Skirl's.
- HSTS is off until an admin turns on **HTTPS only** from a page on HTTPS;
  then it is sent over HTTPS only, for that one name.
- Rate limits are on, failed sign-ins included.
- Skirl's log never holds a query string (where `?auth=` carries
  credentials), a receipt token or a file's whole link. Nor does any log
  of nginx or Caddy run with the configurations in `deploy/`, nor a
  request's headers, whatever fails (Skirl stopped, a stream cut short, a
  bad request, a TLS error). Skirl's Traefik files change none of
  Traefik's logs, which at its default level name no request. A proxy set
  up some other way, or Traefik with its access log or debug level on,
  may: see "What the proxy logs" in `docs/reverse-proxy.md`.
- No telemetry and no update check (see the README's privacy section).
- `govulncheck` and `npm audit` run on every change and weekly.
- GitHub scans the repository: CodeQL reads the Go code, the web app's
  TypeScript and the workflows on every change and weekly, and a pull
  request that adds an alert of high severity or above fails; secret
  scanning, with push protection, reads every push; Dependabot raises an
  alert for each dependency with a published vulnerability, and proposes
  updates weekly.

A backup made with `skirl backup` holds the password hashes, the hashed
tokens and the push keys (the private one in clear): keep it as safe as the
data directory. If a copy of the database or of a backup may have got out,
replace the push keys (Admin → Diagnostics, the Push card): every device
moves to the new pair with its next notification, and the old pair is
deleted once none is left on it (docs/help/diagnostics.md, "Replacing the
push keys").
