# Skirl — RC7 build spec (repeats are one notification with a counter)

On 2026-12-03 one Wazuh rule fired 375 times in 42 minutes and every device got 375 notifications. The owner's decision: when the same notification at the same level keeps arriving, people are not alerted again each time; the one they already have carries a counter. If it stops for a while and then comes back, that is a new notification with its own counter.

For one Claude Code session, started from `main` after the RC6 pull request has merged. Read `docs/SPEC.md`, `docs/specs/RC6.md`, `docs/ntfy-compat.md`, `docs/help/message-features.md`, `docs/help/delivery.md` and this file. Branch `rc7`, one PR. It ships `1.0.0-rc.7`. It does not merge, tag or publish. Work only in this repository.

## Ground rules
Research before code. Nothing a sender or an ntfy client relies on changes: every publish is accepted, stored and answered exactly as today, every message keeps its own id, and the ntfy subscribe routes (`/json`, `/sse`, `/ws`, `/raw`, `poll`, `since`) deliver every message as they do now. Grouping is something Skirl's own app and Skirl's own notifications do with messages that are all still there. Golden runs pass unchanged; add none tagged `skirl-differs` for this. Upgrade from `1.0.0-rc.6` with real data loses nothing, and messages stored before the upgrade are shown as they were.

---

## 1. The behaviour

### What counts as the same
Two messages are repeats of each other when they are in the same topic and have the same priority and the same **subject**: the title if the message has one, otherwise the message text. The text below a title may differ (375 "Integrity checksum changed." alerts name 375 different files, and they are one thing to the person reading). Tags, click address, actions and attachment do not take part.

Never grouped: a message with a sequence id (it already replaces its predecessor), a scheduled message until it is delivered, and a test notification.

Research and report before fixing this: what Alertmanager, Grafana, PagerDuty and Opsgenie call the same alert (they use a sender-chosen key), and how the built-in senders' titles look in practice (Wazuh, Docker, Uptime Kuma, GitHub, Grafana, Alertmanager: take real examples from the tests and the captured samples). If a built-in sender puts something that changes every time into its title (a counter, a time, an id), grouping will never happen for it: say so and propose the change to that template. A sender-chosen key (a header) is a good later addition; say what it would look like, do not build it.

### The group
- The first message of its kind starts a group and is delivered and notified exactly as today.
- A repeat that arrives while the group is open joins it: the group's counter goes up, its "last seen" time moves, and the newest message's text becomes the text shown.
- A group closes when no repeat has arrived for the **quiet time**. Default 15 minutes (the owner said "10 or 20"). The next message of that kind then starts a new group, notified afresh, counter from 1.
- A group also closes after a longest life, so something that fires all day is not silent all day. Propose the number (start from 4 hours) and say why.
- Per topic, in the topic's Settings: grouping on or off (default on), and the quiet time (5 to 60 minutes). An admin sets the default for new topics. Help says what it does in three sentences and one example.

### Notifications
- The first message notifies as today: sound, banner, badge.
- A repeat does not alert again. The notification already on the device is replaced in place and shows the counter: the title carries "×N" (decide the exact form; it must read well on a lock screen and survive truncation) and the body is the newest message's text.
- Research what each platform allows and build to it: replacing a notification silently (`tag` with `renotify: false`) in Chrome, Firefox and desktop Safari; what an installed web app on iPhone and iPad does with Declarative Web Push and with a second push carrying the same tag (does it replace, stack or alert again; can it be silent at all, given that WebKit requires every push to show a notification); Android Chrome. Where a platform cannot replace silently, choose the least bad behaviour and say what it is in Help → Phones. Test on what CI can run and list what needs the owner's devices.
- Update pushes are themselves limited: at most one per group per device every so many seconds (propose; start from 15), always ending with the final count. A burst of 375 becomes one alert and a handful of quiet updates per device, not 375 pushes. This also keeps Skirl inside the push services' own limits.
- If the person has dismissed the notification, a repeat does not bring it back until the group has closed. Research whether the app can know; if not, say what happens.
- Muting, quiet hours and the minimum priority apply to the group's first message exactly as they do to a message today.

### In the app
- The inbox and a topic's list show a group as one row: the subject, "×N", first seen and last seen. Opening it shows every message in it, each with its own text, time and delivery details. Nothing is hidden: search finds each message, and each can be opened, copied and deleted on its own.
- Unread: a group counts once. Opening it marks all of it read.
- The counter updates live through the stream, within RC6's spacing rules.
- Delivery and receipts: decide what a repeat's delivery line says ("grouped with … , not alerted separately") so that Diagnostics and the delivery log explain why no notification was sent, and so that "the device confirmed it" still means something for a group. A device must not be marked failing because repeats were not individually confirmed.
- Admin → Overview and the topic page show how many notifications grouping saved in the last day, so its effect is visible.

## 2. What must not happen
- A repeat is never lost, delayed or answered differently to its sender.
- A different priority is never swallowed: the same subject arriving at priority 5 after a run at priority 3 is a new group and alerts.
- Two people's settings do not affect each other, and a member cannot see a group's messages from a topic they cannot read.
- Grouping cannot be used to hide something: a sender who floods a subject does not silence other subjects in the same topic, and the longest life guarantees a fresh alert.
- Stored size and the retention job are unchanged in kind: say how the group is recorded (a column on messages, a groups table) and that the choice works for PostgreSQL later.

## 3. Proof
1. Unit and API tests for every rule above, each failing on rc.6.
2. An end-to-end test with real web push to a test push service: 375 messages with one title and different bodies in two minutes, four devices. Each device receives one alert and no more than the update limit allows; the app shows one row marked ×375; every message is reachable. Then 16 minutes of quiet (drive the clock), one more message: a new alert, a new row marked ×1.
3. The ntfy golden runs, unchanged, and a new compat test that a `/json` subscriber and a `poll` during the burst receive all 375 messages one by one.
4. The RC6 burst test still passes with grouping on.
5. A list for the owner's devices (iPhone installed app, Android Chrome, desktop Chrome, Safari, Firefox): what to send and what he should see, added to `docs/testing/devices.md`.

## 4. The version
`VERSION` is `1.0.0-rc.7`; `published.json` lists `1.0.0-rc.6` if it has been published by then. The changelog entry for a person upgrading from rc.6 says what changes on their phone the first time something repeats, where the switch is, and that senders and ntfy clients see no difference.

## Report
The research findings first (what "the same" means elsewhere; each platform's behaviour with its source or test). Then each rule in section 1 with how it is proven, every number you chose and why, what could not be made silent and on which platform, and the device list. CI times per job.
