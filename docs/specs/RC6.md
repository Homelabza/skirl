# Skirl — RC6 build spec (the app starves itself under a burst of messages)

`1.0.0-rc.5` is published and runs on the owner's server. On 2026-12-03 a burst of Wazuh alerts made the web app unusable: pages answered "Messages could not be loaded" and Admin pages stopped updating. The server was idle the whole time. This work order fixes that and two small 32-bit items. It ships `1.0.0-rc.6`.

For one Claude Code session. Read `docs/SPEC.md`, `docs/help/rate-limits.md`, `web/src/api/live.ts`, `web/src/api/events.ts`, `web/src/api/queries.ts`, `internal/ratelimit/ratelimit.go`, `internal/api/access.go` and this file. Branch `rc6`, one PR. It does not merge, tag or publish. Work only in this repository: no requests to any other repository of the organisation.

## Ground rules
Research before code. Golden runs, Help coverage, link, layout and walk-through tests pass. Upgrade from `1.0.0-rc.5` with real data loses nothing. No behaviour a sender relies on changes: the ntfy routes' limits and answers stay as they are.

---

## 0. First
Add `1.0.0-rc.5` to `scripts/release/published.json` (published).

## 1. What happened, as measured
- Wazuh sent 388 alerts in 42 minutes, about nine a minute, to one topic with 4 subscribed devices. (375 were one file-integrity rule firing during a package update on four machines.)
- The server at that moment: 3% CPU, 35 MB, `/v1/health` in 0.1 s, a 5 MB database, no errors in its log.
- Its request log for the same minutes: every native-API line that was not a 2xx was a **429** on `GET /api/v1/admin/devices`, `/api/v1/admin/diagnostics` and `/api/v1/devices`, in clusters of five to ten within 20 to 60 ms, repeating every second or two, from several connections. For the topic's own requests: 308 answered 200, 120 answered 429.
- So the app's own background refetching used up the signed-in person's request allowance (600, refilled at two a second, counted per person across all their devices and tabs), and the requests a person was actually waiting for, the topic's messages among them, were refused with the rest.

What the code does today (read before changing; confirm each point):
- `web/src/api/live.ts`, `applyChange`: every change event invalidates its whole list of query keys at once, with no spacing. A `deliveries` event invalidates eight keys, a `messages` event five, a `devices` event four. Every delivery to every device and every receipt is such an event.
- `web/src/main.tsx`: queries retry once on any failure, a 429 included, so a refused request is asked again while the allowance is still empty.
- `internal/api/access.go`: the allowance is one bucket per person (`Visitor{UserID, Addr}`), shared by every tab, installed app and phone that person is signed in on, and by the reads the app makes on its own.

## 2. The fix
The claim to make true: **a burst of messages cannot make the app refuse its own person.** With any number of messages arriving, a page the person opens loads, and what is on screen is at most a few seconds old.

1. **The app spaces its own refetching.** Per query key, a change event leads to at most one refetch in a set interval (measure; start from two seconds for what is on screen), with one trailing refetch so the last change is never lost. Keys nobody is looking at are marked stale, not fetched. The interval grows while events keep coming and returns when they stop. Decide per list whether an event should refetch at all or can be applied to the cache as the message lists already are (`ingestMessage`): a device's "last received" changing does not need three requests.
2. **A 429 is never retried at once.** The app waits what `Retry-After` says (the server sends it; confirm) and shows the page as it was meanwhile. Automatic refetches stop entirely while the allowance is empty; a request the person asked for (opening a page, pressing Try again) goes first when it returns.
3. **What the person sees.** "Messages could not be loaded" told the owner nothing and he took it for a failing server. A list that cannot be refreshed keeps showing what it had, with one quiet line saying it is behind and when it will catch up. A first load that is refused says the server is limiting requests and retries by itself. No raw 429 reaches a person.
4. **The server's side.** Research and decide, with numbers:
   - whether change events should be coalesced where they are sent (one "deliveries changed" per topic per second, not one per receipt), so every client, the ntfy apps' streams excluded, has less to do;
   - whether the app's own background reads should count against the same allowance as a person's sends and a script's calls. Options: a separate, larger allowance for session-cookie reads; a per-session rather than per-person bucket; or leaving it and relying on 1 to 3. Do not simply raise the number: say why the choice cannot be used to get round the limits the security review (SEC2, AUTH1) put there.
   - what Admin → Diagnostics should show when the server refuses requests: a person looking for the cause should find "requests refused: N in the last hour, mostly from the app itself" there, not have to read the container's log.
5. **Proof, as a test that runs in CI.** A server with one topic and four subscribed devices that all confirm receipt; three signed-in browser contexts of the same person, one on the topic, one on Admin → Diagnostics, one on Admin → Overview; a sender publishing at 10 messages a second for 60 seconds (well beyond the incident). Throughout and afterwards: the request log holds no 429 for that person; a fourth context opening the topic loads its messages within two seconds; each open page shows the newest message within five seconds of the burst ending; requests per client stay under a bound you set and justify. The test fails on rc.5. Add a second, slower run at the incident's own rate (nine a minute for ten minutes of simulated time, if the clock can be driven) to show the allowance never drains.
6. **Look for the same fault elsewhere**: any other place the app fetches in response to something that can arrive at an unbounded rate (the stream's reconnect path `refetchLists`, the poll while the stream is down across several tabs, the service worker on each push). Report what you find.

## 3. Notifications during a burst
Not in this round. Each of the 388 alerts was also a separate notification on every device; the owner has decided that repeats are grouped under one notification with a counter. That is `docs/specs/RC7.md`, built after this pull request has merged. Build nothing of it here, but make no choice in section 2 that RC7 would have to undo: read RC7 before deciding how change events are coalesced.

## 4. Two 32-bit items left by SEC4
1. As a 32-bit binary (linux/arm/v7), a whole number beyond the 32-bit range written in a template (`{{ durationRound (add 3600000000000) }}`) is refused with 40045, where 64-bit builds answer `60m`. Make them agree, without reintroducing the wrap SEC4 removed.
2. `TestChargeCountsCopies` assumes 64-bit sizes and fails as a 32-bit binary. Fix the test.
3. CI runs the whole `./internal/tmpl/...` test set as a 32-bit binary, not only the `TestSEC4_` tests.

## 5. The version
`VERSION` is `1.0.0-rc.6`, with a changelog entry for a person upgrading from rc.5: what they will notice (pages stay usable during a burst; a clear line instead of "could not be loaded"), and that nothing needs doing.

## Report
For section 2: the measurements before and after (requests per client per minute at the incident's rate and at 10 a second; the allowance's level over time), each decision in item 4 with its reasoning, and the proof test's result on rc.5 and on this branch. Then section 4, and item 6 of section 2. CI times per job.
