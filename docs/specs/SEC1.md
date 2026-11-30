# Skirl — SEC1 work order (independent security review before going public)

Skirl is about to become a public repository and then a public release that people will put on the internet with their alerts, tokens and devices behind it. This is a review by a session that built none of it. Its job is to find ways in, not to confirm that things are fine.

For one Claude Code session started fresh (no earlier conversation). Branch `sec1-review`, one PR that is **not** to be merged by you. Version stays as it is: this PR adds a report and tests, and changes nothing that ships.

## How to work
- **Distrust everything written about the code**, including this file, `docs/SPEC.md`, the other specs, comments and test names. They say what was intended. Establish what is true from the code and from attacking a running server.
- **Find, prove, report. Do not fix.** Fixes come in a separate round after the owner has seen the findings; a fix made during review hides how deep a problem goes. The one exception: a secret committed to the repository, which you report to the owner at once and stop.
- **Every finding is proven**: a test that fails because of it (in a file whose name ends `_sec_test.go` or `.sec.spec.ts`, guarded so normal CI does not run it), or exact steps against a local server with the request and the response. "Looks risky" without proof goes in a separate list marked unproven.
- **Attack only what you start yourself**: servers you run on this machine or in containers you create. Never send anything to the owner's live Skirl, his other servers, the CI runners' other workloads, or any third party. No scanning of anything you did not start.
- Use parallel reviewers by area if that helps, each with a fresh context; one reviewer then re-checks every finding from scratch before it goes in the report, so nothing is included on one reader's say-so.
- Research current guidance where it matters (OWASP ASVS and cheat sheets, the Web Push and VAPID RFCs, the browsers' own security notes, Go and SQLite advisories) and cite what you relied on.

## Who the attackers are
1. **Anyone on the internet**, not signed in: the sign-in page, the setup wizard, the ntfy-compatible API on a server that allows anonymous use, `/file/`, receipts and failure beacons, the health route.
2. **A sender with a publish-only token** for one topic: what it can read, change or reach beyond publishing to that topic; what its messages can do to the people who read them (their browser, their phone, their session).
3. **A member**: other people's topics, messages, files, devices, tokens, read state and settings; anything of an admin's.
4. **A topic manager** who is not an admin: other topics, templates, capture ("Listen for a real message"), people.
5. **A removed person or a revoked token**: anything still open or cached.
6. **Someone on the same network or a reverse proxy in front**: forwarded headers, the trusted-proxy rules, plain HTTP on a LAN, cookies.
7. **A third-party service**: a webhook sender, a push service, a site named in a message (click, icon, attachment by address, action buttons).
8. **Someone who can read one thing they should not**: the log, a backup file, the database file, a captured payload, the browser's storage on a shared computer.
9. **Supply chain and CI**: a dependency, a GitHub Action, a pull request from a stranger once the repository is public, the release pipeline and its signing, the published images.

## What to cover
For each, say what you checked, how, and what you found. Add anything this list misses.

**Sign-in, sessions and tokens** — password storage and its parameters; lockout and the limits added in T3 (can they be bypassed, or turned into a way to lock people out); session creation, fixation, lifetime, sign-out everywhere, the two cookie names and the switch between them; cross-site request forgery on every state-changing route of both APIs; cross-site WebSocket and event-stream hijacking (origin checks); token format, storage (hashed?), comparison in constant time, the `?auth=` parameter and where tokens can leak (logs, referrers, history, error messages); "tokens can never create or extend tokens"; the setup token and the wizard after setup is done.

**Who may do what** — build the full table: every route of both APIs × anonymous, read-only token, publish-only token, member, topic manager, admin, on a public, private and granted topic. Generate it from the router and assert it; anything a role can do that it should not is a finding, and so is any route missing from the table. Include streams, files, deliveries, devices, receipts, templates, capture, settings, people, diagnostics and the admin "send a test". Objects referenced by id: can one person name another's (the T4 audit fixed reuse; check plain guessing).

**What a message can do to its reader** — stored and reflected script injection through every field a sender controls (title, body, Markdown, tags, click, icon, attachment name and type, action labels and addresses, template output, topic names, device labels, user agents shown to admins, error text reported by a device's worker); the content security policy on every page and on `/sw.js`; `/file/` (the seven inline types, sniffing, the sandbox, names, path handling, range requests); action buttons run by the reader's browser (what a sender can make a reader's browser request, with what credentials, to which hosts, including the reader's own LAN); "Load images from other sites"; links that open.

**The server reaching out** — every place Skirl makes a request because of user input: push endpoints (the allow-list and the dial checks), attachments by address, diagnostics checks, anything in templates. Can any be pointed at loopback, the cloud metadata address, the Docker network or the LAN, including through redirects, DNS that changes between check and use, IPv6 forms and odd address spellings.

**Templates** — the vendored engine and its limits (time, memory, concurrency, output size, recursion); every function for file, network, environment or process access; what a non-admin can make the server render (preview); template names and paths; whether one sender can starve others.

**Input handling** — fuzz the parsers with Go's fuzzing for a set time each and report crashes and hangs: publish parameters and headers, `since`, the scheduling parser, Markdown, emoji tags, templates, JSON bodies, attachment names, the search query, the Wazuh and Docker payloads. SQL built from input anywhere (including the full-text search syntax). Size limits on every body and stream. Slow or never-finishing requests and open-stream exhaustion.

**The device side** — the service worker: what it trusts from a push, what it fetches, what it caches (can one signed-in person's data be served to the next on a shared browser), sign-out clearing it; receipts and failure beacons (can a stranger forge or flood them, what the stored error text can contain); the VAPID keys and their storage; subscriptions surviving sign-out or removal.

**Data at rest and in logs** — what a backup contains and its permissions; captured payloads; what the log can contain after T3's redaction (search the code for every log call that takes request data); secrets in settings; file permissions in the data directory and the image; what the database holds in clear that could be hashed.

**Deployment** — the image (user, contents, no shell), the compose examples, the reverse-proxy configurations in `deploy/` (header trust, body limits, timeouts), the systemd unit's sandboxing, the defaults a careless install ends up with (is the setup wizard reachable by a stranger before the owner finishes it), plain HTTP behaviour.

**The companions** — the Docker companion (what the socket proxy really allows, what the companion sends, a hostile container name, label or health-check output); the Wazuh script (runs as root's group on a security server: argument handling, the config rewrite, the backup file, TLS verification, a hostile alert).

**The repository and pipeline** — secrets in the working tree and in all of git history; the workflows (triggers, permissions, what a pull request from a fork could run once public, the self-hosted runner setting and what guards it, action pinning); the release pipeline, attestations and what a user can verify; dependency advisories for Go and npm; licences only where a licence is itself a risk.

## What to produce
1. `docs/security/review-2026-11.md`:
   - a summary a non-specialist can read: how many findings at each level, the three that matter most, and whether you would put this on the internet today;
   - one entry per finding: a short title, the attacker from the list above, what they can do, how you proved it, the level (critical, high, medium, low, with your reasoning in a line; critical means a stranger or a low-rights account takes over, reads other people's data, or runs code), and what a fix should achieve (not the code);
   - the unproven list;
   - the coverage table: each area above, what was done, what was not and why;
   - what you could not test (real phones, real proxies you did not start, PostgreSQL which does not exist yet).
2. The proving tests, guarded from normal CI, each named for its finding.
3. The generated who-may-do-what table as a test and as a document.
4. The fuzz targets, kept (they are worth running from now on), with how long each ran.

## Report back to the owner
The summary first. Then the findings in order of level. Then anything in the product's own documents that claims a protection the code does not give. Say plainly if you ran out of time or context for any area: a gap named is useful, a gap hidden is not.
