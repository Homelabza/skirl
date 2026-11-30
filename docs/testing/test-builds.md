# Test builds

Every build the owner tested on his own server while the repository was
private: one entry per merged pull request that changed what ships, newest
first (CONTRIBUTING.md, "Versions"). Test builds were never tagged or
published, and the commits they were built from are in the private
repository's history, not in this one: this page is their record, and it
is closed. The first release candidate, 1.0.0-rc.1, follows 1.0.0-test.14;
[release-candidate.md](release-candidate.md) is how the owner installs it.
Dates are in UTC. The release notes being written are
[CHANGELOG.md](../../CHANGELOG.md)'s 1.0.0 section.

## Upgrade notes from the test builds

What an install that ran a test build meets when it upgrades, which Help,
written for 1.0 itself, no longer says:

- **From before test.12:**
  - The first start rebuilds the search index once (about 7 seconds for
    500,000 messages, with the copy taken before migrating).
  - That copy in `backups/` still holds deleted messages' words and the
    files' links: delete it once the upgrade has settled.
  - A database-only backup made before test.12 holds the files' addresses,
    which can still fetch the files of topics anyone may read.
  - Messages deleted before test.12 stay in older backups, and fragments
    stay in the database's free space until a backup and
    `skirl restore --force` of it.
  - Messages sent before test.12 have no recorded sender: until they
    expire only the topic's managers and admins replace, clear or delete
    them, and anyone else using their sequence id gets a sequence of their
    own.
  - The old default trusted-proxy list (10/8, 172.16/12, 192.168/16 and
    fc00::/7) is kept by the upgrade; Diagnostics warns until it is
    narrowed.
- **From before test.13:**
  - Names with control or text-direction characters are refused from then
    on (40093); older ones keep working and are shown escaped.
  - Tokens made before test.13 show no origin ("made in the app", "with a
    password", "on the server").
  - The upgrade gave an admin Send on members' topics their tools had sent
    to, as far as test.12 recorded them.
  - A topic gets its sender (Send tab, Help's Open your setup) with its
    first templated message after the upgrade.
  - The Wazuh files test.13 installed are revision 5, the current one:
    nothing to reinstall. Their `--check-setup` prints no "files: revision
    5" line; reinstalling (steps 1 and 2) adds it and is optional.
- **From before test.9:** a template renamed by the upgrade gets `-2`, `-3`
  when the name is taken.

## 1.0.0-test.14

- **Date, commit:** 2026-11-29, the merge of the T6 pull request (branch
  `t6-push-urgency`): two bugs the owner found on 1.0.0-test.13.
- **What changed:**
  - Priority-1 messages are sent with Urgency "low", not "very-low", which
    Chrome's push service (FCM) refuses with 400 "invalid urgency header
    defined. Valid options are: high, normal and low.": every priority-1
    message to Chrome failed. A 400 that names the Urgency header is sent
    again at once, once, without one. A push's TTL is at least 1 second
    (Apple refuses 0).
  - What a push service says when it refuses a push is kept with the
    delivery (migration 0035), cleaned and cut at 300 characters, and shown
    in the delivery log, on a message's deliveries and, when all failures
    share it, in the Deliveries check.
  - Admin → Tokens shows one "Learn more"; the layout test fails a page
    with two links of the same text in one block.
  - The fake push service in the tests refuses what Google's, Apple's and
    Mozilla's do, so a header they refuse fails in CI.
  - SEC3's explanation of the 61 failures (pushes signed with another key)
    was wrong; a 400 never marks a device or asks it to register again.
- **What to test:**
  1. **Priority 1 on Chrome.** Send a priority-1 message to a topic the
     Mac's Chrome gets, for example `curl -H "Priority: 1" -H "Authorization:
     Bearer <token>" -d "low priority test" https://<server>/<topic>`. It
     arrives (quietly, as low priority does), and the message's deliveries
     say "received". A Docker Activity event or a Wazuh level-3 alert
     arrives the same way.
  2. **The delivery log.** Admin → Delivery log, Status Failed: the failed
     lines from test.13 still say only "push service refused: 400" (their
     words were not kept then). A new failure shows "The push service said:
     …" under its reason.
  3. **Diagnostics.** Deliveries goes back to green once a day has passed
     without the old failures. The Mac's device line may ask for a test
     until its next notification is confirmed (a failure since its last
     confirmation): send one, or wait for the next message.
  4. **Admin → Tokens** shows one "Learn more", to Everyone's tokens.

## 1.0.0-test.13

- **Date, commit:** 2026-11-29, the merge of the SEC3 pull request
  (docs/specs/SEC3.md, branch `sec3-lows`): what the owner found on
  test.12, the answers to SEC2's six questions, the 30 low findings of the
  security review, and the documents that claimed more than the code gives
  (docs/security/claims.md).
- **What changed:**
  - Sign-out sends no `Clear-Site-Data` (Chrome held the sign-out until it
    had looked through its whole cache); nothing of a person's is kept in
    the browser's cache, files included; sign-out removes Always allow
    choices, and Back after sign-out goes to the sign-in page.
  - A device keeps its history across sign-out and sign-in (recognised by
    its push subscription, for the same person); it asks for a test only
    after a failure, a build change or 30 days without a confirmation. A
    check names devices not tied to a sign-in yet. Admins can replace the
    push keys. Deliveries tells failures apart; retries last about 45
    minutes; a sleeping device never makes a notification fail.
  - Each sender's Help page leads to its filled-in setup (Set this up, Open
    your setup); the Send tab picks the sender already sending there and,
    for Wazuh, says which steps to repeat after an upgrade.
  - Taking access away ends open streams at once, the `skirl` commands' on
    a running server included (migration 0034's access epoch).
  - Files of topics not open to read go only to their readers; an admin
    can take a topic from its maker; an admin's token sends to a member's
    topic only once chosen (40375); a limited token learns nothing of its
    owner from `/v1/account`; a full-rights token counts as its person for
    sequences; nobody makes or rotates another person's token (40376).
  - Reading tokens need the current password (40372); a password change
    asks which older tokens to revoke; tokens say where they were made.
    Behind an untrusted proxy, failed sign-ins are kept apart; sign-in
    takes the same time for any name; a new setup token at every start
    until an admin exists.
  - nosniff on every answer, `script-src` and `object-src 'none'`, COOP,
    CORP and Permissions-Policy; Admin → Settings → HTTPS only (HSTS);
    port 80 redirects in the proxy examples; one Range or the whole file,
    counted as sent.
  - `skirl` output is escaped; `skirl restore` takes only what `skirl
    backup` writes; push goes only to public addresses; a saved template's
    error names the part, not its text; delays over 1024 characters are
    refused; `skirl template set` asks unless `--force`.
  - The Wazuh post is bounded in time and follows no redirect; the Docker
    companion follows none either.
  - Releases are reproducible and pinned; moving image tags wait for the
    owner's publish (promote.yml); every artefact carries the notices;
    going-public.md has five more settings and three more checks.
  - An upgrade from test.12 is tested against a test.12 database with data
    in every table, and the release binary was run on the whole data dir.
- **What to test:**
  1. **Upgrade.** The first start's log says "migrating database" (25 to
     34). Diagnostics → Devices shows the Mac as "Receiving, last confirmed
     …" with its build and Last delivered, and no **Send a test**.
  2. **Sign out.** On the Mac in Chrome, signed in for a while: Settings →
     Sign out. The sign-in screen appears at once. The same in Safari and
     on the phone. Sign in, open a message with a picture, sign out, press
     Back: the sign-in page.
  3. **A device's history.** On the Mac: sign out, publish (nothing
     arrives), sign in. Settings → Devices shows the same device,
     "Receiving, last confirmed …", and its **History** says "Signed in
     again here: the same device". Quit Chrome or sleep the Mac and publish
     a few: Deliveries and Devices stay green ("sent, not confirmed");
     reopen Chrome and they arrive. Open Skirl once on any device marked
     "Needs Skirl opened once".
  4. **Failed deliveries.** If Deliveries still shows failures, open the
     failed deliveries: each line now says where it failed. Send the
     reasons back.
  5. **Replace the push keys** once (Diagnostics, Push card): the next
     notifications still arrive on the Mac and the iPhone, the Push line
     counts down the devices still to move, and History says "Moved to the
     new push key".
  6. **Wazuh.** After the next alert, Help → Wazuh shows **Open your setup**
     for its topic; it opens the Send tab with Wazuh picked. Repeat steps 1
     and 2 on the manager, then check setup and check connection: both OK.
     After the next alert the note says the files are from test.13 and
     there is nothing to repeat. Help → curl shows **Set this up** only.
  7. **Tokens.** A new token with "Read messages" asks for your password;
     a send-only token from Connect a system does not. Change your
     password: the page asks "Revoke tokens made before?"; untick what your
     phone and scripts use and revoke the rest. With the ntfy app
     subscribed with a token, revoke it and send: nothing arrives.
  8. **Access.** Remove a member from a topic while they have Skirl open:
     it leaves their lists within a second, and its pictures no longer
     open for them. On the server, `skirl user disable <member>` while they
     have a tab open sends it to sign-in within a second; `skirl user
     enable` afterwards. Set Lock after to 15 minutes while another browser
     has a tab unused for longer: it locks at once.
  9. **Files.** Send a picture with a token to a private topic: it shows in
     the app and in the phone's notification; its `/file/…` link in a
     private window gets 401; the ntfy Android app, signed in with your
     password, still downloads it.
  10. **Admin tokens on members' topics.** Look at Diagnostics: if "An
      admin's token was refused on a member's topic" appears, do what it
      says. As a member make `test-squat`; the admin token's `curl` to it
      gets 403 40375; adding yourself with Send on its Access tab makes it
      work; **Remove** on the member (marked **Runs this topic**) takes
      their Access and Settings tabs.
  11. **HTTPS only.** Admin → Settings → HTTPS only: tick and save; `curl
      -sI https://<name>/v1/health` shows `strict-transport-security:
      max-age=31536000`, and `http://` gets the redirect without it.
      Untick: `max-age=0`. At the LAN IP the page says why it cannot be
      ticked. `curl -sI https://<name>/inbox` shows
      `cross-origin-opener-policy`, `cross-origin-resource-policy` and
      `permissions-policy`. Files still open in a tab; video and PDF seek;
      copy buttons work.
  12. **Commands.** `skirl token list` and `skirl user list` look normal;
      `skirl template set <existing>` asks, and with `< /dev/null` is
      refused without `--force`. Back up, then `skirl restore --data-dir
      /tmp/skirl-check <file>` with tonight's backup and a test.12 one: both
      restore.
  13. **Sending.** A token name with a pasted tab is refused, emoji work. A
      webhook body that breaks a saved template gets a 400 naming only the
      part, line and column. An `X-Delay` of more than 1024 characters gets
      40004; "tomorrow, 9am" still schedules. Home Assistant still reads its
      sensors; a script that switched to a new full token still updates the
      same notification.
  14. **Phone.** Tap a notification: it opens the message; a test
      notification opens Settings.

## 1.0.0-test.12

- **Date, commit:** 2026-11-29, the merge of the SEC2 pull request
  (docs/specs/SEC2.md, branch `sec2-high-medium`): the 6 high and 17 medium
  findings of the security review (docs/security/review-2026-11.md), and
  the lock after inactivity.
- **What changed:**
  - A fresh server makes a setup token, prints it once in its log, and the
    wizard asks for it; the first account closes setup for good.
  - Guesses sent at once are counted before they are checked; each account
    has a limit on wrong passwords from all addresses, which never holds
    back the places it signed in from.
  - Trusted proxies default to this machine only; "Trust this proxy"
    records the one it sees; an upgraded install keeps its list and
    Diagnostics warns while it trusts every private network.
  - Templates: no function outlives the deadline, copies count against the
    memory budget, the generic template is linear in the body, one sender
    holds at most one render slot while others wait, and preview and Listen
    have the same limits.
  - A message belongs to its sender (token or person): another sender's
    update, clear or delete under its sequence id gets a sequence of its
    own; send-only callers see only their own scheduled messages.
  - Lock after inactivity (Admin → Settings → Sign-in, default Never), a
    person's own shorter time, "This is a shared computer", sessions lists,
    30 days at most for a browser tab, never for the installed app.
  - Ending a session ends the notifications it set up; nothing of anyone's
    is kept in the browser's or a proxy's cache.
  - Action buttons that send a request ask first (method and address), with
    Always allow per topic and address; outside pictures can never sign in
    or fail a sign-in (40085).
  - Deleting a message removes its words from the index and the file; a
    database-only backup holds no file links; the data folder is 0700/0600.
  - Search is bounded by your own topics, 10,000 matches and 2 seconds;
    stalled or trickled request bodies are cut (40086, 40087).
  - The nginx and Caddy examples log no query string; the Wazuh configure
    step never follows a link; the attestation check pins the release
    workflow and tag; docs/security/going-public.md and
    scripts/check-going-public.sh list what must be true on GitHub first.
- **What to test:**
  1. **Upgrade.** The first start's log says "migrating database" (17 to 25)
     and, if the data folder was open, that it was made private. Your file
     links from before still open, your phone's notifications keep coming,
     and you are still signed in.
  2. **Trusted proxies.** Open Admin → Diagnostics at your public address.
     If the Live connection card says "Trusts every private network", What
     to do → **Trust only this proxy** (for a container proxy, pick its
     network), then Live connection and HTTPS still pass and you are still
     signed in. If `SKIRL_TRUSTED_PROXIES` is set, change it there instead.
  3. **Setup token.** On a fresh container, `docker logs skirl 2>&1 | grep
     setup_token` shows the token once; the wizard refuses a wrong token and
     takes this one.
  4. **Wrong passwords.** After about 20 wrong passwords for your account
     from other addresses, your own phone and browser still sign in.
  5. **Lock.** Set Admin → Settings → Sign-in → Lock after to 15 minutes.
     Leave a laptop tab unused for 14 minutes: the notice shows; Stay signed
     in. Leave it 15 more: "Locked."; a notification still arrives, and
     tapping it opens sign-in, then the message. Two tabs lock and come back
     together. The phone's Home Screen app is still signed in the next day
     (Settings → Sign-in and sessions says "Installed app").
  6. **Shared computer and sessions.** Sign in in a second browser with
     "This is a shared computer": notifications are not offered; closing the
     browser signs you out. End a session from Settings → Sign-in and
     sessions: that browser goes to sign-in and its notifications stop. Sign
     out on the laptop and in again: notifications come back with no prompt.
  7. **Sequences.** With a send-only token, `curl -X DELETE` an alert the
     admin's token sent with `X-Sequence-ID`: the answer names a sequence
     of its own (`<id>-…`) and the alert stays. Sent from the same token, an
     update still replaces it.
  8. **Action buttons.** Over HTTPS, a message with an http button: the
     question names the method and the address; Cancel says "Not sent";
     Send request sends it; Always allow sends the next one at once;
     Settings → Action buttons lists it, and Remove makes it ask again. On a
     phone, a notification's http button opens Skirl on the message first.
  9. **Templates.** A webhook through the generic template still renders
     as before; Admin → Templates' preview answers quickly.
  10. **Backups and search.** Delete a message with a unique word, `skirl
      backup`, and `grep` the backup for the word: nothing. Search a word
      and a one-letter prefix: fast.
  11. **Proxy logs and Wazuh.** Add the new nginx or Caddy lines, stop
      Skirl, send a Slack-style webhook: the token is not in the proxy's
      logs. On the Wazuh manager, re-run steps 1 and 2 of the Wazuh help,
      then configure, check setup and check connection: all OK.
  12. **Devices.** Open Skirl once on every device so its code updates
      (Devices → "Needs to open Skirl once to update" shows which).

## 1.0.0-test.11

- **Date, commit:** 2026-11-28, the merge of the link fix's pull request
  (branch `t5-link-fix`; the bug the owner found on 1.0.0-test.10).
- **What changed:**
  - Diagnostics → Deliveries, **Open the failed deliveries**, went to
    `/admin/deliveries?status=failed`, an API path, and the app said
    "Nothing here". It now opens the delivery log (`/admin/log`) with
    **Status** set to **Failed**, and only the failing device when it is
    one.
  - An address with no page says which, and links to the nearest page
    that exists; under `/admin/` it stays in the admin console and lists
    its sections.
  - A test follows every link a server check, a delivery status, an error
    message or a help page can give, to a page of the app that reads the
    query parameters it carries.
- **What to test:**
  1. Make a notification fail (a device whose registration is gone, or a
     push service that refuses it), then Admin → Diagnostics → **Run checks
     again**. On the **Deliveries** card, **What to do** → **Open the failed
     deliveries**: the delivery log opens with **Status: Failed**, and
     "Device … only" when one device is failing.
  2. Open `/admin/deliveries` as the admin: "Nothing here" names the
     address, inside the console, with its sections listed.
  3. Open `/topics/<a topic>/x`: it names the address and links to the
     topic's page. Open `/nowhere`: it offers the inbox.

## 1.0.0-test.10

- **Date, commit:** 2026-11-28, the merge of the T5 pull request
  (docs/specs/T5.md, branch `t5-iphone-receipts`).
- **What changed:** "received" never arrived from the iPhone.
  - Skirl's code on the device no longer asks an iPhone, iPad or Safari to
    show a notification it shows by itself (iOS refused that, and the code
    failed before confirming). It confirms first, on its own, and isolates
    every other step.
  - A failing step is reported to the server and shown in the delivery
    log, a message's deliveries and Diagnostics → Devices, with each
    device's build and "Needs to open Skirl once to update".
  - Settings → Notifications → Check this device; the admin's Send a test
    follows its test until it arrives.
  - docs/testing/devices.md replaces the M4 and T3 device checklists.
- **What to test:**
  1. On the iPhone, swipe Skirl away in the app switcher and open it from
     the Home Screen once (that installs the new code; a "New version"
     bar may ask to reload).
  2. On the iPhone, Settings → Notifications → **Check this device**: all
     six lines green. If one is not, it says which step and why.
  3. On the Mac, Admin → Diagnostics → Devices: the iPhone shows a build
     and no update note; **Send a test** there ends with "This device
     confirmed it" and "reported no error".
  4. With Skirl closed on the iPhone, publish a message: it shows,
     the badge counts it, and the message's line says **received**.
  5. Run docs/testing/devices.md on the iPhone, the Mac (Safari, Chrome,
     Firefox) and an Android phone if you have one.

## 1.0.0-test.9

- **Date, commit:** 2026-11-28, the merge of the T4 pull request
  (docs/specs/T4.md, branch `t4-ids-and-deletes`).
- **What changed:** the four things T3 found while fixing.
  - An id is never given twice: the upgrade rebuilds eight tables in place
    (AUTOINCREMENT), keeping every row and id. Deleting a person ends what
    they have open at once. A stream's replay is fixed before it says
    "open", and `since=` a deleted message's id replays what came after it,
    as ntfy does.
  - Deleting or clearing a message takes its notification away: at once in
    Chrome, Edge and Firefox; in Safari and on the iPhone at the next
    notification or when Skirl is opened.
  - New template asks before saving over a name in use.
  - Templates saved as `auto` or `forgejo` are renamed on upgrade, with a
    note on Admin → Templates until dismissed.
  - Diagnostics → Deliveries counts test notifications, says so when
    nothing was published, and warns when notifications failed.
- **What to test:**
  1. Upgrade your server: people, topics, tokens and devices are all there,
     search finds old messages, notifications arrive, and a scheduled
     message goes out on time. If you ever saved a template as `auto` or
     `forgejo`, the log says it was renamed once, and Admin → Templates
     shows a note until you dismiss it.
  2. Sign a test person in on a second browser and subscribe an ntfy app
     with their token, then delete them in Admin → People: both disconnect
     within seconds and nothing published afterwards reaches them. Add a
     person: they get a new number, and a tab still open on the deleted one
     finds nobody.
  3. Mark a topic read, delete its newest message, then send a new one: the
     new one is unread.
  4. With a notification showing on the Mac, delete its message in the app:
     in Chrome or Firefox it goes at once (or turns into "This message was
     deleted." when it was the only one and no Skirl window was in view);
     in Safari it goes at the next notification or when Skirl is opened.
  5. Run the new "Deleted and cleared messages" section of
     docs/testing/devices.md on the iPhone.
  6. Admin → Templates → New template under a name you already have: it
     asks; Keep leaves it, Replace saves over it.
  7. On your quiet server, Diagnostics → Deliveries says "Nothing to send".
     Send a test to a working device and run the checks: "Getting through".
  8. Delete a topic while Listen for a real message is on, and make it again
     under the same name: Listen is off and no access carried over.

## 1.0.0-test.8

- **Date, commit:** 2026-11-28, the merge of the T3 pull request
  (docs/specs/T3.md, branch `t3-findings`).
- **What changed:** the fixes for what writing Help turned up.
  - Sign-in: bad tokens and wrong passwords are counted apart; a script
    with a bad token no longer locks your password out, and wrong
    passwords for one name do not block another.
  - The log names a file by the first 6 characters of its id.
  - Turning proxy mode off asks first, with how many people are signed in.
  - Diagnostics has Devices and Deliveries cards, and agrees with Overview.
  - Opening a message from a notification or a link marks it read;
    **Delete** in a message's More menu; a too-long search says so.
  - Any webhook: what the sender states in headers wins over the generic
    template's guesses; aliases follow a customised template; a customised
    generic takes plain text; Listen keeps the newest five and asks before
    replacing a template; long Slack and Discord posts are shortened.
  - Deleting a person keeps their files; `-h` on every command; `skirl user
    add` follows New people may create topics; `--retention-days 0` is
    refused.
  - GitHub's, Uptime Kuma's and the Shell sender's steps work as given with
    the defaults.
- **What to test:**
  1. From one machine, send a message with a wrong token 11 times (the 11th
     gets "Too many failed attempts"), then sign in with your password from
     the same machine: it works.
  2. Download a file, then read the server's log: the line shows
     `/file/` and 6 characters, then "…".
  3. Admin → Diagnostics → Address and proxy: untick proxy mode and Save:
     it says how many people are signed in. Cancel (unless you want to sign
     in again everywhere).
  4. Compare Overview's line with Diagnostics' headline, with your iPhone
     and Mac listed: they say the same.
  5. Tap a notification on the iPhone and on the Mac: the message opens
     read, and shows read on the other.
  6. Delete a message from its More menu: it goes from the other open
     device; a notification already on the phone stays.
  7. Type 9 words into the search box: it says "Search for up to 8 words."
  8. Admin → People → Delete on a test person who sent a file: read the
     confirmation; the file still opens afterwards.
  9. Run docs/testing/devices.md#iphone-home-screen-app on the iPhone.
  10. In Uptime Kuma, set up the notification as the steps now say: Test,
      then a monitor down and up, arrive at priorities 3, 4 and 3.

## 1.0.0-test.7

- **Date, commit:** 2026-11-28, the merge of the T2 pull request
  (docs/specs/T2.md, branch `t2-help`).
- **What changed:**
  - Help covers everything: 41 pages under Using Skirl, Connecting things
    and Running Skirl, with a page per sender, every admin setting, every
    Diagnostics check, every delivery status, every error message, every
    command and every start-up variable. Search in Help (in the browser),
    a link to copy on every heading, and "Learn more" from each sender's
    steps, settings page, admin page, Diagnostics check, delivery line and
    error message. docs/backup.md, docs/upgrading.md and
    docs/configuration.md are now help pages.
  - Docker companion: a **Restarted** event (a stop on purpose and a start
    within 30 seconds is one message), the tick boxes in two groups,
    Problems (on) and Activity (off), and Activity sent at priority 1. The
    defaults do not change.
  - Docker companion fix: a container removed together with others (one
    `docker rm -f` or `docker compose down` of several) could be reported
    as crashed, when Docker sent its events slightly out of time order.
  - The image sets `SKIRL_DATA_DIR=/data`, so the other commands run with
    `docker exec` find the database without `--data-dir /data`.
  - Settings has a **Help** row (a phone's tab bar has no Help).
- **What to test:**
  1. Open **Help**: the index lists every page under three headings. Search
     for "restart", "quiet hours" and an error you have seen; each result
     opens at its heading.
  2. On your Docker host, build the companion again (`make docker-companion`
     from this build's source) and recreate it with the compose file as it is: a
     `docker restart` of one of your containers still sends nothing.
  3. On **Connect a system → Docker**, tick **Restarted** under Activity and
     use the compose file it then shows: a `docker restart` sends one
     "… restarted" message at priority 1, and no "stopped" or "started".
  4. Click a "Learn more" on a Settings page, on Diagnostics and on a
     message's delivery line: each opens the help entry for it.
  5. On the phone: **Settings → Help** opens Help.
  6. `docker exec skirl /skirl user list` lists your people.

## 1.0.0-test.6

- **Date, commit:** 2026-11-27, the merge of the T1c pull request
  (docs/specs/T1c.md, branch `t1c-docker-companion`).
- **What changed:**
  - The Docker companion, `skirl-docker`: an optional container that sends a
    topic a message when a container crashes, runs out of memory, fails its
    health check or keeps restarting, and when it recovers; a stop you ask
    for, `compose down`, an update or the daemon restarting says nothing. A
    Docker entry on Connect a system and the Send tab shows its compose file
    (with a socket proxy, or the simple form), the check and a test; the help
    page is Help → Docker containers. Its image is built by `make
    docker-companion` until a release publishes it.
  - Every sender's steps show a command, a snippet or a value that holds the
    token only once there is a real token: no placeholder can be copied.
  - Wazuh: running the configure step again keeps the first copy of
    `ossec.conf` (`ossec.conf.skirl-backup`), the one from before Skirl.
  - Versions: the `VERSION` file, shown at the foot of Help for admins.
- **What to test:**
  1. Build the companion's image (`make docker-companion` from this build's source),
     then follow Help → Docker containers on the server, beside the
     containers already running there, with the safer form; use the image's
     name in place of `ghcr.io/homelabza/skirl-docker:1`.
  2. The check (`docker compose exec skirl-docker /skirl-docker check`)
     ends in `OK` and lists your containers.
  3. Stop one of your containers with `docker stop` and start it again: no
     message.
  4. Crash one: the page's test container, or one of your own killed from
     inside; a message "… crashed", at high priority.
  5. Take a Compose project down and up, and pull and recreate one: no
     message.
  6. On the Send tab of a topic with no token yet, no sender shows a
     command or a value with dots in it.
  7. Admin → Overview and the foot of Help say 1.0.0-test.6.

## 1.0.0-test.5

- **Date, commit:** 2026-11-27, the merge of the pull request "Wazuh: fixes
  from the first real server".
- **What changed:** Wazuh's integration trusts the system's certificates
  (and `SSL_CERT_FILE`, then certifi), so a Skirl with a public certificate
  works; the address and the token are checked apart and named when wrong;
  `custom-skirl --configure` replaces Skirl's block in `ossec.conf` instead
  of adding another, and the step shows only once the token is real; two
  checks (`--check-setup`, `--check-connection`) print OK or the reason;
  every command in the app and the help is alone in its own copy box.
- **What to test:** reinstall the integration from the Wazuh steps; the
  configure step says it replaced the 2 blocks; both checks say OK; the test
  alert arrives once.

## 1.0.0-test.4

- **Date, commit:** 2026-11-27, the merge of the T1b pull request ("any
  webhook without writing a template; Wazuh").
- **What changed:** the generic template for Any webhook; "Listen for a real
  message" to build a template from what a tool sends; the Wazuh entry, its
  integration and the wazuh template; "Is yours missing?" on Connect a
  system.
- **What to test:** Any webhook with a tool of your own; Listen, then save a
  template from a real message; Wazuh on the Wazuh server, with the steps as
  they were (test.5 fixed what this one got wrong).

## 1.0.0-test.3

- **Date, commit:** 2026-11-27, the merge of the T1a-ui pull request
  ("settings and templates as pages, one sidebar rhythm, page margins").
- **What changed:** Admin → Settings and your own Settings as a list of
  sections, each a page of its own; each template on a page of its own,
  with the help and preview beside the fields; one height and indent for
  every sidebar row; page margins on Connect and Help.
- **What to test:** each settings section saves, and asks before you leave
  with unsaved changes; a template opened, edited and saved; the sidebar and
  the pages on a phone.

## 1.0.0-test.2

- **Date, commit:** 2026-11-27, the merge of the T1a pull request ("fixes
  from the first real-world test").
- **What changed:** compressed pages and a smaller first load; server checks
  that are never stale; pages that update by themselves; Connect a system;
  help inside the app; templates you can learn from a worked example; the
  install guide, one path per setup with a check after every step.
- **What to test:** a first visit on the phone loads fast; a change in one
  browser shows in another; Connect a system from start to the first
  message; the install guide's path for the server's own setup.

## 1.0.0-test.1

- **Date, commit:** 2026-11-26, the first private build (called
  `1.0.0-test1` then).
- **What changed:** everything up to the self-hosted 1.0 work order
  (docs/specs/R1.md).
- **What was tested:** the server, the wizard, the test notification and the
  phone worked; what did not became docs/specs/T1a.md.
