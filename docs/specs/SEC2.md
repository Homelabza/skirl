# Skirl — SEC2 build spec (fix the high and medium findings of the security review)

The independent review (SEC1, `docs/security/review-2026-11.md`) proved 53 findings: none critical, 6 high, 17 medium, 30 low. The reviewer of this spec re-ran the proving tests for TMPL1–3, AUTH1, AUTH4 (as DEPLOY1), DATA3 and INPUT4 on the review branch and each fails for the reason the report gives. This work order fixes the 6 high and 17 medium. The 30 low and the documents that claim too much are SEC3.

For one Claude Code session, after the SEC1 pull request is merged (the repository is private; the proving tests are needed on main). Read `docs/security/review-2026-11.md` in full, `docs/security/who-may-do-what.md`, `docs/SPEC.md` and this file. Branch `sec2-high-medium`, one PR. This PR ships `1.0.0-test.12`.

## Ground rules
- For each finding: read its entry and its proving test, reproduce it, fix the cause (not the test's exact input), and move the test out from behind the `sec1` build tag so it runs in normal CI from now on. A fix is done when its proving test passes **and** you have tried to get round your own fix at least three other ways and written those attempts down.
- Research before code where a decision below says so; cite what you relied on.
- The ntfy golden runs pass untouched unless an item below says a difference is intended; an intended difference is tagged `skirl-differs` and written in `docs/ntfy-compat.md` and Help.
- Every behaviour change updates Help (coverage, link and layout tests pass), the changelog and `docs/testing/test-builds.md`.
- An upgrade from `1.0.0-test.11` with real data loses nothing. Where a safer default would break a working install, the install keeps working and Diagnostics tells the admin what to change and why.
- If a fix turns out to need a design decision this file does not make, stop on that item, do the others, and put the question in the report.

## The decisions

### High
- **AUTH4 — a fresh server belongs to whoever reaches it first.** There is no way to create the first admin without proving you run the server. If `SKIRL_SETUP_TOKEN` is not set, the server makes one at first start, prints it once to its log with one line saying what it is for, and keeps only its hash; the wizard asks for it; `skirl user add --admin` on the machine is the other way. The README quick start, every compose file, every install path and Help say where to find it. The wizard is closed for good once an admin exists. Test: a stranger cannot create an admin on any shipped configuration.
- **AUTH1 — concurrent guesses pass the limit.** Counting and checking are one atomic step: an attempt is counted before its password or token is verified, so N simultaneous guesses see N counted attempts. Same for every other limiter in the code (review each; list them).
- **TMPL1, TMPL2, TMPL3 — a sender can take the server down with a template.** The engine's promises become true for every function, not for most:
  - time: no single function call can run past the deadline; bound each function's input sizes so its worst case is bounded, and check the deadline inside any loop over user data (research which of the 173 functions are worse than linear and list them);
  - memory: copies count against the budget;
  - the `generic` template's field search is linear in the size of the body, at any nesting depth;
  - fairness: one sender (token, user or address) cannot hold more than one render slot while others wait, and a waiting render gives up with a clear error instead of queueing for ever;
  - the same limits apply to preview and to "Listen for a real message".
  Fuzz the engine against these three promises for at least 30 minutes and keep the fuzz targets in CI's scheduled run.
- **COMP1 — the Wazuh script's `--configure`, run as root, follows a symlink.** Research how root may safely rewrite a file in a directory another user can write to (the review names the directory's ownership; check it on a real manager). Never follow a link, never write through a path a non-root user can swap, create the backup the same way, and refuse with one clear line if the layout is not what is expected. Run the real-manager job with a hostile `wazuh` user planting links at every path the script touches.

### Medium
- **AUTH3 — no per-account limit.** Add one that slows guesses at an account from anywhere, without letting a stranger lock a known user out: throttle, do not lock (research OWASP's current advice and say what you chose). Count IPv6 addresses by network, not by single address.
- **AUTH2 — every private network is a trusted proxy by default.** The default is loopback only. The wizard's "Trust this proxy" records the proxy it actually saw and explains the choice between that one address and its network (container addresses change on restart). An existing install keeps what it has, and Diagnostics warns when the list still covers every private network, with the one-click narrower setting.
- **AUTH6 — the shipped nginx config logs `?auth=` tokens.** No shipped proxy configuration logs a query string; a test reads each file in `deploy/` for it.
- **AUTHZ1 — a send-only token reads scheduled messages.** It cannot. Re-run the who-may-do-what table and fix every other cell the review marked.
- **AUTHZ2 — a sender can delete, clear or replace another sender's alerts by sequence id.** A sequence id belongs to the sender that created it (the token or the person): another token's update, clear or delete under the same id does not touch it. Topic managers and admins may act on any. Topics that allow anonymous sending keep ntfy's behaviour, and Help says so where "Anyone can send" is chosen. This is an intended difference from ntfy: check exactly what the golden runs assert, tag and document it.
- **DEV1 — pushes continue after "Sign out everywhere" or a password change.** A device's push subscription lives and dies with the session that made it: ending the session (sign out, sign out everywhere, password change, removal, an admin disabling the person) ends the subscription on the server at once and the device stops receiving. Signing in again re-subscribes without asking for permission again.
- **DEV2 — the inbox stays in the browser's cache after sign-out.** Responses carrying anyone's data are never stored by the browser or a proxy; sign-out clears what the app and its worker hold (research `Clear-Site-Data` support and what else is needed per browser).
- **XSS2 — an action button sends a sender-chosen request into the reader's network.** Before a button's request is sent, the reader sees what it will do (method and host) and confirms; "always allow for this topic and host" remembers it on that device. No request leaves without that. Say in Help why.
- **XSS3 — with outside images on, a message locks its readers out.** Fix the cause the report gives; outside images can never cause a request that carries the reader's credentials or changes state.
- **DATA1 — deleted messages' words stay in the search index and in backups.** Deleting or expiring a message removes it from the index in the same transaction. On upgrade, rebuild the index once. Say in Help what a backup taken before a delete still holds.
- **DATA3 — database files are world-readable.** The data directory is `0700` and everything in it `0600`, created that way and corrected at start, in the image, with systemd and from the command line.
- **DATA4 — a database-only backup is enough to download every attachment.** Research whether file links can be made useless to someone who holds only the database while clients keep working. If it is cheap and safe, do it; if not, do not force it: correct every document that says otherwise and make Help's backup page plain that a backup is as sensitive as the data. Say which you chose and why.
- **INPUT3 — a member's search costs whatever the server holds.** Bound the work of one search by time and rows, per person, and say so when a search is cut short.
- **INPUT4 — no body-read timeout.** Add one that cuts off a stalled or trickled body without breaking long uploads on slow links or any stream; test both directions.
- **CI1, CI2 — a fork's pull request could choose `runs-on`; the runners are permanent, shared and privileged.** The workflows cannot fix this from inside. Write `docs/security/going-public.md`: the exact GitHub settings that must be true before the repository is public (the runner group refusing public repositories, approval required for outside pull requests, pull requests limited to collaborators, Actions permissions, `RUNS_ON` deleted), each with the `gh api` command that proves it, and a script `scripts/check-going-public.sh` that runs them all and prints pass or fail per line. Do not change any setting yourself.
- **CI3 — the documented attestation check pins neither the workflow nor the tag.** The documented command verifies the exact workflow and the tag; the release's own verify job uses the same command.

### Added by the owner, 2026-11-28: lock after inactivity
His words: "provide the user, if they are not using the web app so much, a timeout that goes back to the login screen." It belongs here because it meets DEV1 and the review's AUTH5 (sessions slide for ever, no absolute lifetime) in the same code.

- **Lock, not sign out.** After the chosen time without use, the app goes to the sign-in screen and the server refuses that session until the password is entered again. Nothing is lost: the device keeps its push subscription and goes on receiving notifications (a lock is not one of the endings in DEV1), and after signing in the person is back where they were. Tapping a notification while locked opens the sign-in screen, then the message.
- **What counts as use**: the person doing something in the app (a click, a key, a touch, opening it), not the app's own background requests or its open stream. The server enforces the limit; the browser only shows the screen. An open stream of a locked session is closed.
- **Who sets it**: Admin → Settings → a new "Sign-in" section: "Lock after" Never, 15 minutes, 1 hour, 8 hours, 1 day, 7 days (default Never, so nobody's working install changes), which is the longest anyone may have. Each person may choose a shorter time for themselves in Settings. On the sign-in screen, "This is a shared computer" locks after 15 minutes and ends the session when the browser closes, whatever the other settings say.
- **A warning first**: one minute before locking, a small notice with "Stay signed in"; several open tabs of one session behave as one (use in any counts for all, locking locks all).
- **An absolute limit too (AUTH5)**: a session ends for good a fixed time after it was made, however much it is used (research current advice for the length; say what you chose), and the admin section shows it. Ending this way is a real sign-out and follows DEV1.
- **The installed phone app is always signed in** (the owner, same day: "phone app should always be signed-in"). A session made in the installed app (the Home Screen app on iPhone and iPad, the installed app on Android and desktop) never locks for inactivity and has no absolute limit: it lasts until the person signs out, changes their password, is removed or disabled, or an admin ends it. Everything in this section applies to sessions in an ordinary browser tab only. Work out how the server can tell the two apart reliably (the app reports that it runs installed when the session is made; say what a person could gain by lying about it, which should be nothing beyond their own session's convenience) and show the kind on each session in Settings and to admins. Admin → Settings says plainly that the lock does not apply to installed apps.
- **Tokens are not sessions**: a token used by a script never locks.
- Help: Your settings, Admin settings, People and roles and Phones and browsers explain lock versus sign out and what happens to notifications in each. Tests: locked session refused on both APIs and on streams; push still delivered while locked; shared-computer sign-in; the limit cannot be extended by background requests; two tabs; an installed-app session is still signed in after any idle time and past the absolute limit.

## Also
- Every proving test for these 23 findings runs in normal CI when you are done; none stays behind the tag.
- The low findings' tests stay behind the tag for SEC3. Do not fix lows here, except where the same change fixes one for free (list those).
- Anything your attempts to get round your own fixes turn up is reported, not hidden.

## Acceptance
- All 23 proving tests pass in normal CI; the golden runs pass with only the AUTHZ2 difference declared.
- A fresh server on every shipped configuration cannot be claimed by a stranger.
- The template fuzz run finds nothing that breaks the three promises.
- Upgrade from `1.0.0-test.11` with real data: nothing lost, the owner's working install keeps working, Diagnostics lists what to tighten.
- VERSION is `1.0.0-test.12`.

## Report back
Per finding: what the cause was, what changed, the ways you tried to get round it. The list of limiters reviewed for AUTH1. The functions that were worse than linear. What you chose for AUTH3, DATA4 and DEV2 and why. Lows fixed for free. Any item you stopped on and its question. What the owner must do on his server after upgrading (the setup token, the trusted-proxy warning, re-running the Wazuh steps, devices signing in again).
