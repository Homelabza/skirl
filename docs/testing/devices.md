# Device checklist: notifications on real devices

For the owner to run on each device (docs/specs/T5.md, section 4). It replaces the M4 device checklist and the T3 iPhone checklist, with every case they had. CI cannot do these: each needs a real browser or phone and a real push service. The end-to-end tests run only Chromium, with a stand-in push service (`web/e2e/push.spec.ts`); WebKit in Playwright does not run push at all, so nothing of Safari or the iPhone is tested automatically.

A sentence in Help that only a real device can confirm is marked there with `<!-- device: docs/testing/devices.md#… -->`, naming its section below. When a result differs from what Help says, change Help (and the mark's sentence) to what the device did.

## Before you start

- Run Skirl on a **public HTTPS address** (`https://notify.example.com` stands for yours) with a valid certificate. iPhones and most browsers refuse push on plain HTTP; localhost works only on the same computer.
- Behind a proxy, run the setup wizard's connection test first (**Admin → Diagnostics → Run setup again**) and fix what it reports, then press "Trust this proxy" (or start Skirl with `--behind-proxy`, the proxy in `--trusted-proxies`). The proxy must pass `X-Forwarded-Proto: https` and the original `Host` (or `X-Forwarded-Host`). Otherwise device registration fails with "the Origin header must be …".
- Create a test user and a topic they are subscribed to: sign in as that user and publish once from the composer to create the topic (`checklist`), or grant them read on an existing one.
- Have a token for publishing from a terminal, in `$TOKEN`: `skirl token create <user> --name checklist --topic checklist --publish`.
- After upgrading the server, open Skirl once on each device before you start: a device's Skirl code updates only when Skirl is opened there. **Admin → Diagnostics → Devices** shows each device's **Skirl build**, "Needs to open Skirl once to update" until it has, and the last error its Skirl code reported, with when.
- For each device, after the steps, check **Settings → Devices** and the delivery lines of the message (open it in the inbox).
- On a phone, lock it or leave Skirl before each send, so the notification shows as a banner.

Muting: on the topic page, **Mute → For 1 hour**; unmute with **Unmute**. The minimum priority is **Notify me from priority**.

Results: ✅ works (as Help says), ❌ fails (note what happened), — not applicable.

## The messages to send

A priority-5 message:

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: Checklist P5" -H "Priority: 5" -d "Urgent test from the checklist" https://notify.example.com/checklist
```

Two buttons:

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: Two buttons" -H "Actions: view, Open Skirl, https://notify.example.com; view, Open example, https://example.com" -d "Long-press this notification" https://notify.example.com/checklist
```

A picture (any small PNG as `picture.png`):

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: A picture" -H "Filename: picture.png" -T picture.png https://notify.example.com/checklist
```

A message to delete, sent to its own name so it can be deleted with curl:

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: Delete me" -d "This text should not stay on the lock screen" https://notify.example.com/checklist/deleteme
```

Its delete:

```sh
curl -X DELETE -H "Authorization: Bearer $TOKEN" https://notify.example.com/checklist/deleteme
```

A message to clear, and its clear:

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: Clear me" -d "Backup running" https://notify.example.com/checklist/clearme
```

```sh
curl -X PUT -H "Authorization: Bearer $TOKEN" https://notify.example.com/checklist/clearme/clear
```

A message that comes after:

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: Next one" -d "Arrives after the delete" https://notify.example.com/checklist
```

## What every device is checked for

Each device's table starts with the same six checks, then has that device's own:

- **Test notification received**: **Send a test** arrives with the tab or app closed, and its line in **Admin → Delivery log** says **Received**.
- **Ordinary message received**: the priority-5 message arrives, and its line for this device says "received" with a time.
- **Badge**: the app icon shows the unread count, where the device has one.
- **Action buttons**: the two-button message shows its buttons where the browser shows buttons on notifications, and they work.
- **Delete closes or replaces**: deleting a message takes its notification away, or replaces it with one line, as Help says for that browser ([A notification already showing](../help/message-features.md#a-notification-already-showing)).
- **"Check this device" all green**: **Settings → Notifications → Check this device** on the device itself: all six lines pass. When one fails, copy its words into Notes.

## iPhone Home Screen app

On the current iOS, Skirl installed on the Home Screen. On iOS 18.4 and later the iPhone shows the notification Skirl declares in the push itself, whatever Skirl's code on the phone does; that code still has to confirm it ("received") and set the badge.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Install | In Safari, open the address: Settings shows "Put this on your Home Screen". Follow it: **Share → Add to Home Screen → leave "Open as Web App" on → Add**, then open Skirl from the Home Screen. Note whether you had to sign in again | | |
| Enable | In the Home Screen app: Settings → **Allow notifications**, accept the prompt. A test is sent at once | | |
| Test notification received | Swipe the app away; press **Send a test** for this device from a computer (**Admin → Diagnostics → Devices**): it arrives, and the admin's result says "The device confirmed it" and "Skirl's code on the device reported no error." | | |
| Ordinary message received | Run the priority-5 curl: it arrives; open the message: its line for this device says "received" | | |
| Badge | The Home Screen icon shows the unread count after a push and after reading messages in the app (more in [Badges](#badges)) | | |
| Action buttons | Send the two-button message and long-press it: expect no buttons (iOS shows none on web notifications). Tapping the notification opens the message | | |
| Delete closes or replaces | As in [Deleted and cleared messages](#deleted-and-cleared-messages): it goes at the next notification or when Skirl is opened | | |
| "Check this device" all green | In the Home Screen app: **Settings → Notifications → Check this device**: all six lines pass. If "Skirl's code on this device" says it updated, note from which build; if it says "Older", swipe Skirl away, open it again and check again | | |
| Tapping opens the message | Tap the notification: the app opens on that message | | |
| Delivery log shows `received` | Open the message. Every push carries `"mutable": true` twice: at the top level, where the Push API's parser reads it, and inside `notification`. "received" means Safari honours at least one copy and ran the service worker; "sent" means it honours neither. To settle which copy Safari honours, repeat this row with a build that sends only the top-level one, then remove the copy it does not need (docs/SPEC.md 9.3). If it stays "sent", **Check this device** and the delivery log say which step failed | | |
| Mute stops it | Mute, publish: no notification; "skipped: muted" | | |
| Locked screen | Lock the phone, publish: what the lock screen shows | | |
| VAPID check | If nothing arrives: the server log shows "push service refused a push" with status 400/403 (the subject must be the https address) | | |

### iOS version

Help: notifications reach Home Screen web apps "only from iOS 16.4 on" (phones.md, ntfy-apps.md).

| Check | Steps | Result | Notes |
|---|---|---|---|
| The version | Settings → General → About → iOS Version: note it | | |
| It works on it | **Settings → Notifications → Send a test** in Skirl on the Home Screen: the test arrives | | |
| Older iOS, if one is at hand | On an iPhone or iPad before 16.4, Skirl on its Home Screen: **Settings → Notifications** cannot turn notifications on (note what it says) | | |

### Notification settings

Help: sound, vibration and the lock screen are set "on an iPhone: Settings → Notifications → Skirl" (phones.md).

| Check | Steps | Result | Notes |
|---|---|---|---|
| The place | iPhone Settings → Notifications: Skirl is listed by that name, with Sounds, Badges and Lock Screen | | |

### Buttons on notifications

Help: a notification carries "up to two of the view and http buttons … where the browser shows buttons on notifications (some show fewer, or none)", and an iPhone or iPad shows none (message-features.md, phones.md). Send the two-button message.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Buttons shown | Long-press (or pull down) the notification: how many buttons, if any, and their labels (none expected) | | |
| A button works | If there are buttons: tap **Open example**; example.com opens | | |
| Tapping the notification | Tap the notification itself: Skirl opens on the message | | |

### Pictures in notifications

Help: a notification shows "a picture sent with it, on browsers that show pictures in notifications", and an iPhone or iPad shows none (phones.md). Send the picture.

| Check | Steps | Result | Notes |
|---|---|---|---|
| In the notification | The banner, and the notification long-pressed: is the picture shown? (Not expected) | | |
| In Skirl | Tap it: the message shows the picture | | |

### Badges

Help: "The app icon shows the number of your unread messages … such as Skirl on an iPhone's Home Screen", "updated when a notification arrives and while Skirl is open" (phones.md, inbox.md).

| Check | Steps | Result | Notes |
|---|---|---|---|
| A count arrives | Read everything in Skirl, close it, send two messages: the Home Screen icon shows 2 | | |
| It goes down | Open Skirl, read one: back on the Home Screen the icon shows 1 | | |
| Badges off | iPhone Settings → Notifications → Skirl → Badges off: no number on the icon | | |

### Deleted and cleared messages

Help: a clear or a delete takes a notification already showing away "until the next Skirl notification arrives … or until Skirl is opened there"; "on iOS and iPadOS before 18.4 it may stay until you swipe it away"; none of it "makes a sound, raises the number on the app's icon, or shows anything on a device that was not showing the notification" (message-features.md, A notification already showing; inbox.md, Deleting a message). Note the iOS version from [iOS version](#ios-version) with each result.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Delete, notification showing | Lock the iPhone. Send **Delete me**; it shows on the lock screen. Delete it with curl (or **More → Delete** in Skirl on a computer). Wait a minute: Help says it stays (nothing new appears, no sound) | | |
| Delete, then a new message | Then send **Next one**: it arrives, and **Delete me** goes from the lock screen and from Notification Centre | | |
| The 30-second case | Send **Delete me** again, delete it, and send **Next one** within 30 seconds of **Delete me** arriving: note whether **Delete me** goes (newer iOS may refuse to close a notification that young) | | |
| Clear through the ntfy API | Send **Clear me**, clear it with curl, then send **Next one**: **Clear me** goes when **Next one** arrives | | |
| Opening the app after a delete | Send **Delete me**, delete it, open Skirl from the Home Screen (not from the notification), go back to the lock screen: **Delete me** is gone | | |
| No new notification | Swipe every Skirl notification away. Send **Delete me** and swipe it away too; delete it with curl: nothing appears, no sound | | |
| The badge | With two unread messages and the icon showing 2, delete one with curl: the icon does not go up (it may stay at 2 until Skirl is opened or the next notification arrives) | | |

## Android Chrome

Not yet run.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Enable | Open the address in Chrome, sign in, Settings card → **Allow notifications**, accept. Optionally ⋮ → **Add to Home screen → Install** | | |
| Test notification received | Swipe Chrome (or the installed app) away; press **Send a test** for this device from a computer: it arrives, and the admin's result says "The device confirmed it" | | |
| Ordinary message received | Run the priority-5 curl; note whether it makes a sound and shows as a heads-up notification. Open the message: its line for this device says "received" | | |
| Badge | Installed app: a dot or count on the icon (depends on the launcher) | | |
| Action buttons | Send the two-button message, expand the notification: **Open Skirl** and **Open example**; tap **Open example**: example.com opens | | |
| Delete closes or replaces | Send **Delete me**, delete it with curl: the notification goes at once, or turns into "This message was deleted." when it was the only one and no Skirl window was in view. Clear **Clear me** the same way: it goes, or turns into "This message was marked read." | | |
| "Check this device" all green | **Settings → Notifications → Check this device**: all six lines pass | | |
| Tapping opens the message | Tap the notification: Skirl opens on that message | | |
| Mute stops it | Mute, publish: no notification; "skipped: muted" | | |
| Locked screen | Lock the phone, publish: what the lock screen shows (title, text, the monochrome badge icon) | | |

## Desktop Chrome

On macOS, Windows or Linux.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Enable | Open the address, sign in, **Settings → Notifications on this device → Allow notifications**, accept the browser prompt | | |
| Test notification received | Close the Skirl tab (keep Chrome running), then from another device or tab press **Send a test** for this device; or press it first, then close the tab within a second. It arrives; **Admin → Delivery log** shows the test **Received** | | |
| Ordinary message received | Close the tab, run the priority-5 curl: it arrives. Open the message: its line for this device says "received" with a time | | |
| Badge | Installed app (⋮ → Cast, save and share → Install page as app): the Dock or taskbar icon shows the unread count | | |
| Action buttons | Send the two-button message: both buttons show on the notification (on macOS they may be under **Options**); **Open example** opens example.com | | |
| Delete closes or replaces | Send **Delete me**, delete it with curl: the notification goes at once, or turns into "This message was deleted." when it was the only one and no Skirl window was in view | | |
| "Check this device" all green | **Settings → Notifications → Check this device**: all six lines pass | | |
| Tapping opens the message | Click the notification: Skirl opens on that message, expanded | | |
| Mute stops it | Mute the topic, publish again: no notification; the message's line says "skipped: muted" | | |
| Locked screen | Lock the computer, publish: what the notification looks like on unlock | | |

## Desktop Edge

On Windows, and on a Mac if you have Edge there. Edge's push service is Microsoft's (its devices' push addresses end in `notify.windows.com`), which does not document how long it keeps a notification for a computer that is off; one report says it keeps none (RC1, item 1.5). Help says it may keep only the last one, or none ([Edge on a computer](../help/delivery.md#edge-on-a-computer)); these checks say which. Run them with Chrome on the same computer as well, for comparison.

| Check | Steps | Result | Notes |
|---|---|---|---|
| The six checks | As for Chrome: enable, test notification, ordinary message, badge (installed app), action buttons, delete, "Check this device" | | |
| Edge closed | Quit Edge (and its background apps: **Settings → System and performance → Continue running background extensions and apps** off). Publish the priority-5 message, wait 10 minutes, start Edge: does it arrive? The message's line for this device: "received", or still "sent" | | |
| Asleep | Put the computer to sleep, publish, wake it after 10 minutes: does it arrive? | | |
| Three while asleep | Asleep again, publish three messages a minute apart (titles **One**, **Two**, **Three**), wake it after 10 minutes: which arrive? | | |
| Off overnight | Shut the computer down in the evening, publish, start it the next morning: does it arrive? | | |

## Desktop Firefox

Not yet run.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Enable | Settings card → **Allow notifications**, accept the prompt | | |
| Test notification received | As for Chrome (Firefox must keep running): it arrives, and the test shows **Received** in the delivery log | | |
| Ordinary message received | Close the tab, run the priority-5 curl: it arrives; open the message: "received" | | |
| Badge | — (Firefox has no Badging API) | | |
| Action buttons | Send the two-button message: note how many buttons show (Firefox may show none); if any, **Open example** opens example.com | | |
| Delete closes or replaces | As for Chrome: it goes at once, or turns into one line | | |
| "Check this device" all green | **Settings → Notifications → Check this device**: all six lines pass | | |
| Tapping opens the message | Click the notification | | |
| Mute stops it | Mute, publish: no notification; "skipped: muted" | | |
| Locked screen | Lock, publish: what shows on unlock | | |

## Desktop Safari

On macOS. Safari 18.5 and later shows the notification Skirl declares in the push itself, as the iPhone does.

Run by the owner: every row below with a result passed.

| Date | Skirl | macOS | Safari |
|---|---|---|---|
| 2026-12-01 | 1.0.0-rc.2 | | |

| Check | Steps | Result | Notes |
|---|---|---|---|
| Enable | Settings card → **Allow notifications**, accept the prompt. Also try **File → Add to Dock** and enable it in the Dock app | ✅ | |
| Test notification received | Close the tab (or the Dock app); press **Send a test** from another device: it arrives, and the admin's result says "The device confirmed it" | ✅ | |
| Ordinary message received | Run the priority-5 curl. Open the message: "received" means Safari ran the service worker for the mutable push. If it stays "sent", Safari showed the push itself without running it: note it, see the iPhone row on `mutable`, and run **Check this device** | ✅ | |
| Badge | Dock app: the Dock icon shows the unread count | ✅ | |
| Action buttons | Send the two-button message: expect no buttons (Safari shows none on web notifications) | ✅ | |
| Delete closes or replaces | Send **Delete me**, delete it: it stays until **Next one** arrives or Skirl is opened, then goes | ✅ | |
| "Check this device" all green | **Settings → Notifications → Check this device**: all six lines pass | ✅ | |
| Tapping opens the message | Click the notification | ✅ | |
| Mute stops it | Mute, publish: no notification; "skipped: muted" | ✅ | |
| Locked screen | Lock, publish: what shows on the lock screen or after unlock | ✅ | |
| The iPhone's delete checks | Skirl in Safari with notifications on: the first, second and fifth checks of [Deleted and cleared messages](#deleted-and-cleared-messages) | ✅ | |
| Blocked, in a tab | In Safari, **Settings → Websites → Notifications**, set the site to **Deny**, then open **Settings → Notifications** in Skirl's tab (if it says **Get alerts on this device.**, press **Allow notifications**: Safari may not tell the page about a Deny before it asks). The card says **Notifications are blocked for this site.** and "In Safari, open Settings, then Websites, then Notifications, and set this site to Allow. Then reload this page." Do that: the card is no longer blocked (**This device is receiving.**, or **Turn on notifications** if the subscription went with the Deny) | | |
| Blocked, in the Dock app | In **System Settings → Notifications**, choose the Dock app (`skirl`, or the name it was given) and turn off **Allow notifications**. Open Skirl from the Dock, **Settings → Notifications**: the card says **Notifications are blocked for this site.** and "This app has its own setting, apart from Safari's: open System Settings, then Notifications, then Skirl, and turn on Allow notifications. Then quit Skirl and open it again." Do that: the card is no longer blocked (**This device is receiving.**, or **Turn on notifications**). Safari's own setting for the site plays no part: note what it was | | |

## Repeats

From 1.0.0-rc.7: when the same notification keeps arriving (one topic, one priority, one title), each device is alerted once and the rest are added to that notification, whose title starts with the count ("×12 …"); see [When something repeats](../help/phones.md#when-something-repeats). What each platform does with an update comes from its source code and bug trackers; the rows below settle what only a device can. Run them after the six checks of each device, on the `checklist` topic (its grouping is on unless its Settings say otherwise; the quiet time is 15 minutes).

A burst of 30 repeats, one every 2 seconds, same title, different text:

```sh
for i in $(seq 1 30); do curl -s -o /dev/null -H "Authorization: Bearer $TOKEN" -H "Title: Integrity checksum changed." -d "File /etc/file$i changed" https://notify.example.com/checklist; sleep 2; done
```

The same subject at another priority, which is not a repeat and alerts:

```sh
curl -H "Authorization: Bearer $TOKEN" -H "Title: Integrity checksum changed." -H "Priority: 5" -d "At priority 5" https://notify.example.com/checklist
```

A long title, five times, to see what is left of it with the counter in front:

```sh
for i in $(seq 1 5); do curl -s -o /dev/null -H "Authorization: Bearer $TOKEN" -H "Title: Integrity checksum changed on the monitored file system of web-01 in rack 3" -d "File $i" https://notify.example.com/checklist; sleep 20; done
```

After any of them, wait 16 minutes (longer than the quiet time) before the next, or the next joins the last one's count. In Skirl the inbox shows each burst as one row with its count; open it: every message is there, each with its delivery lines ("grouped with the notification already on this device, not alerted separately", "sent quietly as an update…").

What the code expects, per device (from research in the RC7 round): Chromium replaces a notification in place without a sound or a banner while it is still showing; Firefox replaces it but shows the banner again; WebKit (iPhone, iPad, Safari on a Mac) ignores the tag and shows every push as a new notification with a banner, so Skirl sends it no updates at all.

### Repeats on the iPhone

The Home Screen app. Note the iOS version and **Settings → Notifications → Show Previews** (with "When Unlocked" the lock screen shows no title at all, so no count).

| Check | Steps | Result | Notes |
|---|---|---|---|
| One alert | Lock the phone, run the burst: one notification, with its sound and banner; nothing more for the other 29 (no banner, no sound, the screen does not light up) | | |
| The count is in Skirl | Open Skirl: one row, ×30, with the newest text; the badge counts it once | | |
| An alert with a count | Mute the topic, run the burst for 10 seconds (Ctrl-C), unmute, send one more of the same: it alerts, titled "×6 Integrity checksum changed." (or whatever count); note how the title shows on the lock screen and in Notification Centre | | |
| The long title | Mute, run the long-title loop for two, unmute, send one more: what the lock screen, the banner and Notification Centre keep of "×3 Integrity checksum changed on the monitored…": does the counter show? | | |
| Swiped away | Swipe the alert away during a burst: nothing comes back (no updates go to an iPhone) | | |
| Another priority | Run the priority-5 curl during a burst: it alerts on its own | | |
| A tag does not replace (settles research) | Send `curl -H "Authorization: Bearer $TOKEN" -H "Title: Same tag" -d "one" https://notify.example.com/checklist/same`, then 60 seconds later the same with `-d "two"` (the same sequence id, so the same tag): one entry or two in Notification Centre? Did the second light the screen, make a sound? Expected from WebKit's source: two entries, a banner and a sound (WebKit bug 319860). If it replaced the first silently, iPhones could get quiet updates: tell the developer | | |

### Repeats on Android Chrome

| Check | Steps | Result | Notes |
|---|---|---|---|
| One alert, then quiet | Lock the phone, run the burst: one notification with sound, vibration and heads-up; then its title changes to ×2, ×9 … in place, without sound, vibration or heads-up, at most every 15 seconds | | |
| The last count | Within 15 seconds of the burst's end the notification says ×30 and "File /etc/file30 changed" | | |
| The lock screen | What the lock screen shows of it (title with the count, text) | | |
| Swiped away | Run the burst again (after 16 minutes); swipe the notification away after the first update: nothing comes back for the rest of the burst. In Skirl, the message the notification last showed (its newest text then) has a line for this phone saying **Closed on the device**, with a time a moment after the swipe (Chrome tells Skirl at once) | | |
| No line of Chrome's own | At no point does a notification "This site has been updated in the background." appear | | |
| The long title | Run the long-title loop: how much of "×5 Integrity checksum changed on the monitored…" shows collapsed, expanded and on the lock screen; the counter must show in each | | |
| Tapped | Tap the notification during a burst: the newest message opens; the rest of the burst sends nothing more to this phone | | |

### Repeats on desktop Chrome

On macOS (and Windows if at hand).

| Check | Steps | Result | Notes |
|---|---|---|---|
| In place | Run the burst with the tab closed: one banner with sound, then the notification changes in Notification Centre (Action Centre on Windows) without a new banner | | |
| A banner that slid away | On macOS let the first banner slide away by itself (do not close it): the updates still change it silently, and nothing says it was closed | | |
| Cleared from Notification Centre | Run the burst again (after 16 minutes); clear the notification from Notification Centre after the first update: does anything come back for the rest of the burst? How long until the newest message's lines say **Closed on the device**: at once, or only after up to 10 minutes (Chrome's check)? | | |
| The close button | The same, closing it with its X on the banner: Chrome reports it at once | | |

### Repeats on desktop Firefox

On macOS (and Windows if at hand).

| Check | Steps | Result | Notes |
|---|---|---|---|
| A banner a minute | Run the burst: one banner with sound; then at most one more banner a minute, without a sound, one entry in Notification Centre; the last says ×30 within a minute of the burst's end | | |
| Cleared | Run the burst again (after 16 minutes); clear the notification from Notification Centre after the first update: does it come back? Do the lines say **Closed on the device**? (Firefox relies on an undocumented macOS callback for this) | | |

### Repeats on desktop Safari

| Check | Steps | Result | Notes |
|---|---|---|---|
| One alert | Run the burst: one notification; nothing more during the burst (no updates go to Safari) | | |
| A tag replaces or stacks (settles research) | Send the two "Same tag" messages of the iPhone's last row: one entry or two in Notification Centre, a banner again, a sound? Sources disagree (WebKit bug 258922). If it replaces silently, Safari on a Mac could get quiet updates: tell the developer | | |
| The close report (settles research) | Run the burst, clear its notification from Notification Centre: do the first message's lines say **Closed on the device**? (WebKit bug 247978 says Safari fires no close event; nothing else depends on it, as no updates go there) | | |

### Repeats on Firefox for Android

If one is at hand.

| Check | Steps | Result | Notes |
|---|---|---|---|
| Quiet updates | Run the burst: one alert, then at most one quiet change a minute, without sound or heads-up | | |
| Swiped away | Swipe it away during a burst: it comes back quietly at the next update (expected: Firefox for Android does not report a swipe) | | |

## When a check fails

- **Settings → Notifications → Check this device** on the device says which step failed and what to do; note its words.
- **Settings → Devices** shows the device's state and reason. "Not receiving: the browser's push registration is gone" means the push service answered 404 or 410: turn notifications off and on again in that browser.
- The message's delivery lines show what happened per device: sent, received, skipped (with why) or failed (with the push service's status); for a repeat, grouped or sent quietly as an update ([Repeats](../help/delivery.md#repeats)). "Shown by the phone, but Skirl's code on the device failed at …" names the step of Skirl's code that failed and its error.
- **Admin → Diagnostics → Devices** shows the device's Skirl build, "Needs to open Skirl once to update", and its last error with when.
- A notification titled "New notification" means the service worker ran but found nothing it could read: no Skirl payload in `event.data` and no notification with a title in `event.notification`. Note the browser and version.
- The server log has one warning per device per hour for refusals (400, 401, 403), naming the push service host and the device's origin.
