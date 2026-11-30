# Skirl — SEC3 build spec (the low findings, the documents that overclaim, and the owner's test of test.12)

The owner upgraded his server to `1.0.0-test.12` on 2026-11-29. SEC2's fixes work there. He reported three things; SEC2's report left six questions; the review's 30 low findings and its list of documents that claim more than the code gives are still open. This work order closes all of it.

For one Claude Code session. Read `docs/security/review-2026-11.md`, SEC2's report in its pull request, `docs/SPEC.md` and this file. Branch `sec3-lows`, one PR. This PR ships `1.0.0-test.13`.

## Ground rules
Same as SEC2: reproduce, fix the cause, move the proving test out from behind the `sec1` tag, try to get round your own fix and write down how. Golden runs pass with only the declared differences. Help, changelog and test-build entry updated; coverage, link and layout tests pass. Upgrade from `1.0.0-test.12` with real data loses nothing. If an item needs a decision this file does not make, stop on that item and ask in the report.

---

## A. What the owner found on test.12

### A1. Signing out takes about two minutes
He pressed Sign out and the app reacted roughly two minutes later. SEC2 added `Clear-Site-Data: "cache"` to the sign-out response (`internal/api/native_auth.go`, `native_sessions.go`). My suspicion, to confirm before changing anything: Chromium does not finish that response until it has cleared the cache, and that is slow. Measure sign-out in Chrome, Firefox and Safari with and without the header.
- Sign-out must feel instant: the screen changes at once and the server call completes in well under a second on every browser.
- DEV2 must stay fixed: after sign-out nothing of the person's is readable from that browser. Every response is already `no-store`, so find what, if anything, the header still protects, and protect that another way (the app clearing its own caches and its worker's, which it controls) rather than a header that blocks.
- Test: sign-out completes within one second in the browser tests, and the DEV2 proving test still passes.

### A2. A device loses its history when you sign in again
He confirmed his Mac was receiving, signed out and in to test sign-out, and Diagnostics → Devices then showed that Mac as "Waiting for browser — No notification has arrived yet", build "not reported yet", last delivered "never" (SEC2 made a device end with its session, so signing in made a new, empty one). His words: "we need to have a history of some sort here, as the user should not test it every time he logs in again. Maybe yes when the version changes or every 30 days or so."
- The same browser signing in again as the same person is the same device: recognise it (its push subscription is the same one) and give it back its history: last delivered, last confirmed, its build, its label. DEV1 stays as fixed: between sign-out and sign-in it receives nothing.
- A device's status says what is known and how old that is: "Receiving, last confirmed 2 minutes ago". It never falls back to "waiting" just because of a new sign-in.
- It asks for a fresh confirmation only when there is a reason: nothing has been confirmed for 30 days, or the device's Skirl build changed since the last confirmation, or a delivery to it failed since. Then it says so in those words with "Send a test" beside it. The Devices check on Diagnostics and Overview follows the same rule and does not warn about a device that was confirmed recently.
- Keep a short history per device (the last few confirmations, failures and build changes with their times), shown when the row is opened.
- A different person signing in on the same browser is a different device with no access to the first one's history.

### A3. Help for a sender is less useful than the setup screen
He redid the Wazuh setup from the Help page: "informative, but the explanation from Connect a system and looking at my current topic's setup was better, as it had the tokens in it."
- Every sender's Help page opens with where to do it: a button "Set this up" that opens Connect a system at that sender, and, when the person already has topics using that sender, "Open your setup" for each, going straight to that topic's Send tab at that sender. The page says in one sentence that the commands there are filled in with this server's address, the topic and the token.
- The steps on the Help page stay (for reading and for GitHub), clearly marked as the general version.
- "Redo the setup" is a first-class case: on a topic's Send tab, a sender already connected shows its steps with the current values, and says which steps to repeat after an upgrade when a release changed that sender's files (the Wazuh script in test.12 is the example; drive it from data, not from a hard-coded note).

## B. The six answers to SEC2's questions
1. Keep the second difference from ntfy (the ntfy routes refuse page sub-resource loads, error 40085). Tag it `skirl-differs`, document it.
2. A full-rights token counts as its person for owning a sequence, so a tool that replaces its token can still update or clear what it sent. Publish-only and read-only tokens stay senders of their own.
3. While no admin exists, every start makes a fresh setup token and prints it (only the hash is kept, so the old one cannot be shown again). `SKIRL_SETUP_TOKEN`, when set, still wins and nothing is printed.
4. Traefik access logs: documentation only. Skirl ships no change to anyone's Traefik configuration.
5. Template fairness stays as built: by person, then token, anonymous senders as one group.
6. Diagnostics gets a line for devices not yet tied to a sign-in ("2 devices need Skirl opened once"), consistent with A2.

## C. The 30 low findings
Fix every low finding in the review's table. For each, follow the entry's "what a fix should achieve"; where the right fix is a judgment call, make it, and say what you chose. The nine proving tests still behind the tag all run in normal CI when you are done, and the tag is gone from the repository. AUTHZ4's remaining five cases are included. Decisions already made:
- Sessions made by a password and tokens made from a session: a password change ends other sessions (done in SEC2) and asks whether to revoke tokens made before it, listing them; "Sign out everywhere" says what it does not touch.
- Streams end at once on revocation, not within 45 seconds, including after `skirl user delete` and `skirl token revoke` on a running server.
- A file link stops working when the person using it loses access to the message it belongs to, where that is knowable (signed-in readers); say in Help what cannot be withdrawn (a link already copied out of Skirl on a public topic).
- Sign-in gives the same answer and takes the same time for a name that exists and one that does not.
- HSTS and the cross-origin isolation headers are sent where they are safe (never HSTS on plain HTTP or before the admin has confirmed HTTPS works; research the risk of locking a LAN install out and choose defaults accordingly).
- Anything printed to a terminal by the `skirl` commands is cleaned of control characters.
- `skirl restore` refuses a file that carries anything Skirl's own backup would not.
- Release hygiene items: do what can be done inside the repository; anything that needs the owner's GitHub settings goes into `docs/security/going-public.md` and the check script.

## D. Documents that claim more than the code gives
The review's table lists them. For each: either the code now makes the claim true (SEC2 or this PR), or the sentence is changed to what is true. No third option. Add a test for each claim that can be tested, and for the rest a line in a new `docs/security/claims.md` saying where the claim is made and what backs it. `SECURITY.md`, the README, Help's Privacy page and Tokens page are read line by line for anything else of the kind.

## E. Left over from earlier rounds
- The link test (the link-fix round, 1.0.0-test.11) also covers the address a notification opens when tapped.
- `skirl template set` asks before replacing an existing template unless `--force` is given, and says so in its help.
- The Deliveries check told the owner "61 of 1008 notifications failed to Chrome on macOS" in 24 hours. Nobody has looked at why. From the code and a local run, work out which push-service answers count as "failed", whether a browser being closed or asleep produces them, and whether Skirl retries sensibly; if a sleeping laptop makes the check cry wolf, change what counts as a failure worth warning about (a notification that expired because the device was offline is not the same as one the push service refused) and say what each reason means in the delivery log and in Help.

## Acceptance
- Sign-out completes within a second in every tested browser and DEV2 holds.
- A device keeps its history across sign-out and sign-in; its status never asks for a test without one of the three reasons.
- Every sender's Help page leads to its filled-in setup.
- No test is behind the `sec1` tag; every low finding's test passes; every overclaiming sentence is true or gone.
- VERSION is `1.0.0-test.13`.

## Report back
A1: what you measured, per browser, and the cause. A2: how a returning device is recognised and what a stranger could gain by imitating one. Per low finding: the change and how you tried to get round it. The claims table. What the 61 failures most likely were. Any item you stopped on. What the owner should test on his server and phone.
