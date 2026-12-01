# Skirl — RC4 build spec (the last candidate before 1.0.0)

`1.0.0-rc.3` is published and the owner's server runs it. Upgrading his Wazuh manager's files turned up a wrong answer from Skirl's own setup check. This work order fixes that, clears what the polish round reported and left, and prepares the day 1.0.0 is published. It adds no features.

For one Claude Code session. Read `docs/SPEC.md`, `docs/specs/P1.md`, `docs/help/wazuh.md`, `docs/security/going-public.md`, `CHANGELOG.md` and this file. Branch `rc4`, one PR. This PR ships `1.0.0-rc.4`. It does not merge, tag or publish.

## Ground rules
Research before code. Golden runs, Help coverage, link, layout and walk-through tests pass. Upgrade from `1.0.0-rc.3` with real data loses nothing. Anything that turns out bigger than its line is reported, not squeezed in.

---

## 0. First
Add `1.0.0-rc.3` to `scripts/release/published.json` (it is published; every dry run fails until it is listed).

## 1. The Wazuh setup check says "Wrong" on a working setup
On the owner's manager, a day after its last restart, `custom-skirl --check-setup` ended with:

```
Wrong: wazuh-integratord has not enabled custom-skirl: restart the manager, and look for ERROR lines in /var/ossec/logs/ossec.log
Not ready: fix what is wrong above.
```

Nothing was wrong. `enabled()` in `deploy/wazuh/custom-skirl.py` reads only `/var/ossec/logs/ossec.log`. Wazuh starts a new `ossec.log` each day and moves the old one to `/var/ossec/logs/wazuh/<year>/<Mon>/ossec-<dd>.log.gz`, so the line `Enabling integration for: 'custom-skirl'` is gone from the current file once a day has passed since the manager started. On his manager the current log had 0 such lines and the archives of 27 and 29 November had them; alerts were arriving all along. The advice the check gave, restart the manager, is wrong and would have "fixed" it, which makes it worse: people will learn to restart Wazuh daily.

1. **Research on a real Wazuh manager** (the version the Wazuh end-to-end test uses, and the current release if it differs): when and how `ossec.log` is rotated and compressed, where the archives go, whether rotation can be turned off or changed (`ossec.conf`, `internal_options.conf`, plain-text against JSON logging), what `wazuh-integratord` writes at start and whether it writes anything later, where its pid file is, and how to tell when it started.
2. **Make the check say what is true, in three states:**
   - **Enabled**: the integrator is running, and its last start (found in the current log or, going back, in the archives, compressed or not) enabled `custom-skirl`, and `ossec.conf` has not changed since that start.
   - **Wrong**: the integrator is not running; or its last start is found and did not enable `custom-skirl`; or `ossec.conf` changed after it started. Each with its own sentence and the one thing to do.
   - **Cannot tell**: the integrator is running but no log that still exists records its start. Say exactly that, name `--check-connection` and the test alert as the way to be sure, and do not count it as wrong: the check ends `OK` with that line in it.
   Use the process's own start time rather than a log line wherever the system gives it. Keep every protection the file has: never follow a link, never read a pipe, bounded reading of large or many archives (say how far back it looks and why that is enough).
3. **Prove it against real Wazuh** in the Wazuh end-to-end test: after a real rotation (or one made the way Wazuh makes it), the check on a working setup says enabled; with the integrator stopped it says Wrong; with the block edited after start it says restart; with the archives removed it says it cannot tell and ends OK. The test fails on revision 6.
4. This is **files revision 7**. The upgrade table, the Send tab's notice and Help's "What the checks say" are updated; the row says what to repeat (expected: steps 1 and 2, then run the setup check). Look at every other line the two checks print and ask the same question of each: can it say Wrong on a working setup a day, a week or a reboot later? Report what you find.
5. **The same question for the Docker companion's `check`** and for Admin → Diagnostics' cards: does any of them read something that rotates, expires or resets, and report a fault because of it?

## 2. Reported by the polish round and left
From the "Found, not changed" list of the P1 pull request:
1. Admin → Settings: the four Saves that are enabled with nothing changed (New topics and people, Attachments, Scheduled delivery, Pictures) wait for a change like the others. One rule for every Save in the app, held by a test.
2. Connect and the Send tab's "prints" box breaks inside words. Same treatment as Help's.
3. "Dismiss" in the inbox's banners and "Clear" beside "Filter" in the delivery log are outlined like the buttons beside them.
4. Setup step 5 opened before a public address is saved shows a broken QR image: it says what is missing and links to the step that sets it.
5. Diagnostics' "Run checks again" becomes "Check again".
6. The built-in templates' header comments cite repository paths; word them like the files in `deploy/`.
7. `TestDeadlineStopsTheRender` has a 150 ms wall-clock bound that failed once at 190 ms on a loaded machine. Treat it like TMPL1: find what it measures and prove the claim without a bound a busy machine can break; add it to the repeated tests if it is about ordering.
8. Help search: an excerpt never starts mid-sentence ("and restart Skirl…").
9. The 19 dark-theme emoji under 3:1: report only, with the smallest change that would fix all of them and what it would cost. No change in this round.

## 3. Reported by the stranger's look and left
1. The systemd install path downloads `deploy/skirl.service` from `main`. It downloads from the version's tag, written by `install-docs` like every other version in the guide, and the install-paths job proves it for a release candidate and for a release.
2. The setup-token command is written two ways (the wizard's, and the README's with `| tail -n 1`). One form everywhere, held by the test that compares commands across the README, the guide and the app.
3. Template files with `key:value` and no space load in Skirl and are refused by ntfy (400, 40048). Decision: Skirl stays lenient. Say so in `docs/ntfy-compat.md` as an intended difference, tag the case `skirl-differs` in the golden tests, and add the unit test.

## 4. Admin → Diagnostics → Devices, the count
The P1 screenshot `docs/design/screenshots/p1/after/admin-diagnostics-1440-dark.png` shows "0 devices, 2 people" above a table with two rows, each a "Chrome on macOS" marked Blocked. Find out what the count counts. If a blocked browser is a row but not a device, the line should say so in words a person understands; if it is a miscount, fix it.

## 5. The day 1.0.0 is published
No release has yet been a final one: every tag so far was a pre-release, so `promote.yml` has never moved `1`, `1.0` or `latest`, GitHub has never marked a release "Latest", and the docs have never named a version without a suffix.
1. Prove in tests, as far as it can be proven without publishing, what a final release does differently from a candidate at every step of `release.yml` and `promote.yml`: which tags are moved and when (only on publishing the draft), that each moved tag points at the same digests as `1.0.0` for all three platforms and both images, that the attestation verify commands in the guide work against a moved tag as well as the exact one, and what `install-docs` writes for `1.0.0` (which tag the guide's examples name; what "previous version" is when the only earlier versions are candidates).
2. Run the release dry run for `v1.0.0` on a throwaway branch with `VERSION` set to `1.0.0` and report everything that differs from the candidate's dry run. Do not merge that branch.
3. Write `docs/testing/release-1.0.0.md`: the owner's steps for that day, in order, each with its command and what to expect. The version pull request (what it changes and nothing else), the tag, the draft, upgrading his server from the last candidate, publishing, checking the moved tags and "Latest", `published.json` afterwards, and the website (`skirl-site`: `tag` to `1.0.0`, `released` to `true`, `npm run docs:sync`, `npm run deploy`). Say what cannot be undone once published, since releases are immutable.

## 6. The version
`VERSION` is `1.0.0-rc.4`, with a changelog entry for a person upgrading from rc.3: the Wazuh files are revision 7 and why it matters to them, and nothing else needs doing. The release dry run passes for `v1.0.0-rc.4`.

## 7. Notifications blocked in a Dock web app
Skirl run from the macOS Dock (Safari's File → Add to Dock) with notifications blocked shows: "In Safari, open Settings, then Websites, then Notifications, and set this site to Allow. Then reload this page." (`web/src/push/state.ts`). That is wrong there: a Dock web app is separate from Safari and does not use Safari's website settings. The owner followed it, the site was already allowed in Safari, and the Dock app still said blocked.
1. Research on a real Mac if you can, otherwise from Apple's documentation (support.apple.com/104996 and the Safari User Guide's "Change Privacy settings for a web app"): where a Dock web app's notification permission lives (System Settings → Notifications → the app's name), what `Notification.permission` reads in each state (never asked, allowed, declined in the app, turned off in System Settings), whether a declined prompt can be asked again, and from which macOS version.
2. Make the blocked message right for where Skirl is running: Safari in a tab, a Dock app on macOS, a Home Screen app on iPhone and iPad, and check the other browsers' wording the same way (Chrome and Edge installed as apps on macOS also have a system-level permission). One table of environment → instruction, held by a test.
3. Help → Phones and the device checklist's Safari section say the same thing as the app.

## Report
For each numbered item: what was done, how it was proven, and anything left. For section 1, the research findings in full. The list of files under `deploy/` whose content changed. CI times per job.
