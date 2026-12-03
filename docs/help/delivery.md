# Delivery and the delivery log

Open a message to see what happened to it on each of your devices: under it, one line per device says **received**, **sent, not confirmed yet**, **sending**, **skipped** or **failed**, with the reason, or, for a repeat of a notification already on the device, that it was grouped with it or sent quietly as an update ([Repeats](#repeats)). Admins see every person's lines in **Admin → Delivery log**. This page says what each one means and what to do about it.

## Who gets a notification

When a message arrives on a topic, Skirl sends it as a notification to every device of every person who is subscribed to the topic and may read it, and writes down one line for each device. Nobody else gets one: a person who only reads the topic in the app, without subscribing, gets no notification and no line.

There are no lines at all when:

- you have no device with notifications on ([Phones and browsers](phones.md));
- the message was sent for later and its time has not come: it is sent when it comes due;
- the sender asked Skirl not to keep it (ntfy's `Cache: no`): a message that is not kept is shown to whoever is reading at that moment, but not pushed, as there would be nothing to open.

The message itself is always in the inbox, whatever its lines say.

## How “received” is confirmed

A notification carries a one-time code, sealed inside the push so that only the device can read it. When the notification reaches the device, Skirl's code there sends the code back to Skirl first, before anything else it does with it. Only then does the line turn **received**, and the device turns **Receiving** in **Settings → Devices**. If a step after that fails, the line says so too: [Shown, but Skirl's code on the device failed](#shown-but-skirls-code-on-the-device-failed).

So **received** means the notification arrived on that device, not that someone read it: it is shown at that moment, unless a step reported that it could not be. A device that showed the notification but could not reach Skirl at that moment (a phone on mobile data when Skirl's address only works at home) cannot send the code back, and its line stays **sent**. A code that comes late still counts: even a line that said **failed** turns **received** if the device confirms after all.

What each device's state means: [Devices](your-settings.md#devices).

## Received

The line says **received** and the time; the log says **Received**. The notification arrived and the device confirmed it. Nothing to do, unless the line also says a step of Skirl's code failed ([Shown, but Skirl's code on the device failed](#shown-but-skirls-code-on-the-device-failed)).

## Sent

The line says **sent, not confirmed yet**; the log says **Sent**. The push service (Google's, Mozilla's, Apple's or Microsoft's, whichever the device uses) took the notification, and the device has not confirmed it yet.

Usually the device is off, asleep or offline, or on a computer the browser is closed: browsers on computers show notifications only while they run. The push service keeps the notification until the message expires, at most 3 days, and hands it over when the device is back; the line then turns **received**. Edge on a computer may not get it: [Edge on a computer](#edge-on-a-computer). If the message expires first, the push service drops the notification without telling Skirl, and the line stays **sent**. So a laptop asleep or a browser closed never makes a line **failed**, and never makes Diagnostics warn: only a push service refusing a notification, or Skirl not reaching it, does ([Failed](#failed)).

A device that is on and stays **sent** most likely showed the notification but cannot reach Skirl's address to confirm it, or runs Skirl's code from before the server was upgraded. Check that the device can open Skirl's address on the network it is on, open Skirl there once, then use **Check this device** in **Settings → Notifications** on it: it says which step fails ([Check this device](phones.md#check-this-device)).

### Edge on a computer

Edge gets its notifications through Microsoft's push service, and Microsoft does not say how long that keeps one for a computer that is off or asleep, or whose Edge is closed. For Windows apps, which use the same service, Microsoft says it keeps at most one notification of each kind per app while the device is offline, and drops it "after a reasonable period of time". One report says that for Edge it keeps none at all. <!-- device: docs/testing/devices.md#desktop-edge -->So a notification sent to Edge while the computer is off may never arrive, or only the last of several may.

Its line then stays **sent**: Microsoft took it, and does not tell Skirl what became of it. The message is in the inbox either way. Skirl asks Microsoft to keep each notification as long as it asks the others, until the message expires and at most 3 days, and Microsoft documents no way to ask for more. Where a computer that is often off must not miss a notification, use Chrome or Firefox there, or a phone as well.

## Queued

The line says **sending** while the first try is under way, then **retrying (attempt 2)** and so on; the log says **Queued**, with how many attempts. Skirl is still trying.

When the push service is busy or down (it answers 429, an error from 500 up, or Microsoft's 406) or cannot be reached, Skirl tries again after 5 seconds, 30 seconds, 2 minutes, 10 minutes and 30 minutes, or after the wait the push service asks for, up to 5 minutes. That is about 45 minutes in all: an outage of a few minutes, of the server's connection or of the push service, delays a notification but does not lose it. After the sixth try Skirl gives up and the line says **failed**, with the last reason.

If Skirl is restarted meanwhile, it sends what was queued less than an hour before; anything older fails with **server restarted**.

## Skipped

The line says **skipped:** and the reason; the log says **Not sent**. Skirl chose not to send it to that device. Nothing is sent later: the message waits in the inbox. When more than one reason applies, the first in this list is the one shown. A repeat that was not sent because the notification already on the device stands for it is not a skip: [Repeats](#repeats).

### user disabled

The person is disabled: none of their devices gets anything until an admin enables them ([Disabling a person](people.md#disabling-a-person)).

### muted

The person muted the topic, for an hour, 8 hours or until they turn it back on. Turn **Mute** off on the topic: [Muting](topics.md#muting).

### below topic minimum

The topic's **Notify me from priority** is set above this message's priority. A message sent without a priority counts as 3. Lower it on the topic: [Notify me from priority](topics.md#notify-me-from-priority).

### quiet hours

The message came during the person's quiet hours, below the priority that still comes through then: [Quiet hours](your-settings.md#quiet-hours).

### device failing

The device's push registration is gone, so Skirl no longer sends to it. It happens after a push service answered 404 or 410 (see [push service refused](#push-service-refused)): the device then shows **Not receiving**, with "The browser's push registration is gone." in **Settings → Devices** and on Diagnostics. It happens too when the device's registration was made with a push key this server does not have ([made with a push key this server no longer has](#made-with-a-push-key-this-server-no-longer-has)).

On that device, turn notifications on again (**Settings → Notifications**): it registers again and gets notifications from the next message. Or remove it in **Settings → Devices** if it is gone for good. Until then it stays **Not receiving**, even when a notification sent before the refusal is confirmed afterwards: that confirmation is older news than the refusal.

## Repeats

When the same notification keeps arriving (the same topic, the same priority and the same title, or the same text when there is no title), each device is alerted once, by the first of them it gets. The others are added to the notification already there, which shows how many there were and the newest text ([When something repeats](phones.md#when-something-repeats)). Every message is still in the inbox, with a line for each device. A repeat's line says one of these:

- **grouped with the notification already on this device, not alerted separately** (the log: **Grouped**, "Not alerted separately: added to the notification already on this device."). Nothing was sent to that device for this message: the notification there stands for it, and its count includes it. With nothing sent, there is nothing to confirm, so the line is never **sent** or **failed**, and the device is not waiting for it.
- **sent quietly as an update of the notification already there**, then **updated the notification already there quietly, received** and the time (the log: **Sent** or **Received**, "A quiet update of the notification already on this device."). Skirl sent this one to replace the notification on the device with the newest text and the count, without a sound and, where the device can, without showing it again. **received** means the device showed the update. Skirl sends one at most every 15 seconds to a device, one a minute to Firefox, and none to an iPhone, an iPad or Safari on a Mac; while repeats keep coming the rest are grouped, and the newest always follows within that time, so the count ends right. An update not confirmed is not a failure: a later update, or the notification already there, stands for it.

What the device confirmed is on two lines: the line of the message that alerted it (usually the first of the repeats) turns **received** when the notification arrived, and each update's line when the device showed that update. A device whose first one was skipped (muted, quiet hours, a new device) is alerted by the first repeat it gets after that, so that repeat's line is an ordinary one.

A line that also says **Closed on the device** and when: the person closed that notification there, by swiping it away or tapping it, and the device said so. Nothing more of these repeats is sent to that device until they stop; the next time it happens after a quiet spell is a new notification. Not every device can say so: [When something repeats](phones.md#when-something-repeats).

## Failed

The line says **failed:** and the reason; the log says **Failed**. Skirl gave up on this device for this message. The message is still in the inbox.

A device that is off, asleep, or a computer with its browser closed is never the reason: its notifications wait at the push service and the line says **sent** ([Sent](#sent)). A line fails where the notification was stopped, and Diagnostics ([Notifications are getting through](diagnostics.md#notifications-are-getting-through)) tells these apart:

| Where | Reasons | On Diagnostics |
|---|---|---|
| The push service refused it | [push service refused](#push-service-refused) with 400, 401, 403, 404, 410 or 413; [made with a push key this server no longer has](#made-with-a-push-key-this-server-no-longer-has); [message does not fit a push](#message-does-not-fit-a-push); [endpoint not allowed](#endpoint-not-allowed); [push keys invalid](#push-keys-invalid) | Warns. The device asks for a fresh test until it confirms a notification again ([Devices](your-settings.md#devices)). |
| The push service was busy or down at every try | [push service refused](#push-service-refused) with 429, 406, or 500 and up | Warns. The device asks for a fresh test too. |
| Skirl could not reach the push service | [network error](#network-error) | Warns. Nothing about the device: the server's connection. |
| Skirl was stopped too long | [server restarted](#server-restarted) | Counted and said, without a warning. |
| Not a failure | [no access to the topic](#no-access-to-the-topic) | Left out of the failures. |

### push service refused

The push service answered with an error; its number is in the reason, such as "push service refused: 410".

| Answer | What it means | What to do |
|---|---|---|
| 404, 410 | The browser's registration is gone: its data was cleared, the Home Screen app removed, notifications turned off for Skirl, or the browser dropped it. The device turns **Not receiving** and later messages are skipped with [device failing](#device-failing). | Turn notifications on again on that device. |
| 400, 401, 403 | The push service did not accept Skirl's signature or a header of the push. Most often the server's clock is wrong; what the push service said, under the reason, tells which (below). When the push service says the registration was made with another push key, the line says [made with a push key this server no longer has](#made-with-a-push-key-this-server-no-longer-has) instead. | Check **Admin → Diagnostics → Push** ([The clocks agree](diagnostics.md#the-clocks-agree), [Push keys are in place](diagnostics.md#push-keys-are-in-place)), then send a test to that device. |
| 429, 500 and up | The push service was busy or down, and still was after Skirl's retries, about 45 minutes ([Queued](#queued)). | Nothing on your side; the next message usually gets through. |
| 406 | Microsoft's push service (Edge on a computer) was throttling this server, which had sent it more than it takes in a while, and still was after Skirl's retries. As for 429, Skirl waits as long as Microsoft asks before each try, up to 5 minutes. | Nothing on your side; the next message usually gets through. |
| 413 | The push was too large. Skirl makes every push small enough, so this should not happen. | Report it, with the message. |

Under the reason, the line says what the push service said, in its own words: "The push service said: “…”". Skirl keeps the first 300 characters of the push service's answer, as plain text. It takes out control characters and the address of the browser's subscription, which an answer may quote. When every failure of the last 24 hours has the same reason and the same words, the Deliveries check on Diagnostics quotes them too. The answers seen most:

| The push service said | What it means |
|---|---|
| "invalid urgency header defined. Valid options are: high, normal and low." | Chrome's push service (Google's) refused how urgent the push was marked. Skirl marks a push only with the urgencies every push service takes ("low" for **1 Min** and **2 Low**), and when a push service refuses the urgency anyway, it sends the push again at once without one: nothing for you to do. |
| `BadUrgency` | The same, from Apple's push service (Safari, iPhone, iPad). |
| `BadJwtToken`, "invalid JWT provided", or errno 109 | The push service did not accept the signature on the push. The usual cause is the server's clock: correct it ([The clocks agree](diagnostics.md#the-clocks-agree)). |
| "the key in the authorization header does not correspond to the sender ID…", `VapidPkHashMismatch` | The browser's registration was made with another push key. Skirl reads this as [made with a push key this server no longer has](#made-with-a-push-key-this-server-no-longer-has), not as this reason. |
| `BadTtl`, "Invalid TTL" | The push service refused how long it may keep the push. Skirl always asks for between 1 second and 3 days, so report it if you see this. |
| `PayloadTooLarge` | The push was larger than the push service takes (4 KB). Skirl fits every push into one, so report it if you see this. |
| `ExpiredSubscription`, `Unregistered` | The browser's registration is gone, as with 404 and 410 above. |
| Any words, with 406 | Microsoft's push service throttled this server at every try ("The cloud service exceeded its throttle limit."): the 406 above. |

A 400 with no words, or with a web page instead (Google answers some refusals with an "Error 400 (Bad Request)" page), means the push service refused the push without saying why. A 400 is never taken to mean the device's registration is wrong: only that push fails, and the device stays as it was.

### made with a push key this server no longer has

The device turned notifications on with a push key this server does not have: one replaced since and gone ([Replacing the push keys](diagnostics.md#replacing-the-push-keys)), or one of another server at the same address (a server set up again from scratch). The push service takes no notification for it that this server signs, so the device turns **Not receiving** at the first one and later messages are skipped with [device failing](#device-failing), instead of each failing again. Open Skirl on that device: it turns notifications on again with the current key by itself, keeping its history. If it does not, turn notifications on again there (**Settings → Notifications**).

### network error

Skirl could not reach the push service at all, even after retrying for about 45 minutes: the server may not open outgoing HTTPS connections, a firewall blocks them, the push service's name does not resolve on the server, or it resolves to an address that is not on the public internet (Skirl connects only to public addresses). [Push services answer](diagnostics.md#push-services-answer) on Diagnostics tests exactly this, and says which addresses Skirl refuses. It says nothing about the device, which does not ask for a test because of it.

### no access to the topic

Before each retry, and when a restart left the notification waiting, Skirl checks again that the person may still read the topic. They could not any more: their access was taken away, the topic was closed to them, or they were disabled. This is as it should be, and Diagnostics does not count it as a failure.

### server restarted

The notification was still waiting when Skirl stopped, and Skirl was back more than an hour after it was queued, too late to be worth sending. Nothing to do: Diagnostics counts it but does not warn.

### message does not fit a push

A push holds only so much. Skirl shortens a long notification (its text ends with "…", and buttons may be left out) until it fits; this message could not be made to fit even so. Open it in the inbox. Report it if it happens with an ordinary message.

### endpoint not allowed

The device's registration does not point at a push service Skirl knows. Remove the device in **Settings → Devices** and turn notifications on again there.

### push keys invalid

The device's registration came with keys Skirl cannot use. Remove the device in **Settings → Devices** and turn notifications on again there.

## Shown, but Skirl's code on the device failed

Under a line, Skirl's code on the device can add what went wrong while it handled the notification: the step it was at and the error, as the browser named it. It tells Skirl only the step, the error's name and its message, never anything of the message itself.

- "Shown by the phone, but Skirl's code on the device failed at setting the app badge: TypeError (…)": the notification showed; a step around it failed. The steps are confirming it arrived, reading the notification, setting the app badge, closing the notifications of deleted messages, and opening it when tapped.
- "Shown without its buttons: TypeError (…)", "Shown without its picture: TypeError (…)": it showed, plainly, without its buttons or its picture.
- "Arrived, but Skirl's code on the device could not show it: TypeError (…)": it arrived, but Skirl's code could not show it, or showed only its title. Chrome and Edge may show a note of their own instead, such as "This site has been updated in the background". A device that shows the notification itself (an iPhone or iPad from iOS 18.4, Safari on a Mac from Safari 18.5) never says this: it showed it.

The line keeps its status, **received** or **sent**, with a warning sign instead of the tick. The report can come before the confirmation, or without one, so a line can say **sent, not confirmed yet** and what failed. Open Skirl once on that device, so its code updates, and send a test from **Settings → Notifications** there, or use **Check this device** ([Check this device](phones.md#check-this-device)). If the same step fails again, the step and the error say where; **Admin → Diagnostics → Devices** shows each device's last error, with when ([The devices list](diagnostics.md#the-devices-list)).

## The delivery log

**Admin → Delivery log** lists every push to every device, newest first, 50 at a time; **Older** shows more. Test notifications (**Send a test**) are listed too, as **Test notification**: they belong to no topic.

| Column | What it shows |
|---|---|
| **Time** | When the message was handed out for sending. |
| **Message** | Its title, or its text. It opens the message. A test notification says **Test notification**. |
| **Topic** | The topic it was sent to; **Test notification** for a test. |
| **Person** | Whose device it was. |
| **Device** | The device's name. It shows only this device's lines. |
| **Status** | **Received**, **Sent**, **Queued**, **Not sent** or **Failed**, with the reason, what the push service said when it refused it ([push service refused](#push-service-refused)), and, after more than one try, how many there were. A failed line also says where it failed ("The push service refused it for this device.", "The push service was busy or down at every try.", "This server could not reach the push service.", "Skirl was stopped for over an hour while sending it." or "Not a failure: the person may no longer read the topic."), with **Learn more** for its reason ([Failed](#failed)). When Skirl's code on the device reported a step that failed, that too ([Shown, but Skirl's code on the device failed](#shown-but-skirls-code-on-the-device-failed)). |

The filters at the top:

- **Status** (**Any** or one of the five) applies at once.
- **Person** (a user name) and **Topic** (a topic name) apply with **Filter**. A name nobody has shows "Nothing matches these filters." A topic leaves test notifications out.
- A device picked from the **Device** column shows by whose it is and its name, as **ann's Old phone only ✕** (the user name the **Person** column shows); click it to show every device again. A device removed since shows as **A removed device only ✕**, and the log says "That device was removed, and its lines with it."
- **Clear** takes every filter off.

The filters are part of the page's address, so a filtered view can be bookmarked or sent to another admin.

A line is kept as long as its message (the topic's **Keep messages**), a test notification's for 7 days, and goes when its device is removed. **Open the failed deliveries** on Diagnostics opens the log with **Status** set to **Failed** ([Notifications are getting through](diagnostics.md#notifications-are-getting-through)).

**Admin → Diagnostics → Recent deliveries** sums up the last messages in a sentence each, such as "Reached 2 of 4 devices. sam's iPhone skipped (muted), priya's Firefox waiting.", and repeats once for all of them: [Diagnostics](diagnostics.md#recent-deliveries). **Admin → Overview** counts the day's deliveries.
