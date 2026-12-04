# Phones and browsers

To get notifications on a device, open Skirl there, sign in, and turn them on in **Settings → Notifications**. Each computer, phone and browser is turned on by itself. An iPhone or iPad first needs Skirl on its Home Screen. All of this needs Skirl to be reached over HTTPS (or as `localhost` on the computer it runs on).

## On an iPhone or iPad

<!-- device: docs/testing/devices.md#ios-version -->iPhones and iPads deliver notifications only to web apps on the Home Screen, not to Safari tabs, and only from iOS 16.4 on. Open Skirl in Safari: **Settings → Notifications** says "Put this on your Home Screen." with these steps:

1. Tap **Share** in Safari's toolbar.
2. Choose **Add to Home Screen** (scroll the list if you do not see it).
3. Leave **Open as Web App** on, where the iPhone shows it: it is on unless you switch it off.
4. Tap **Add**, top right of the sheet.
5. Open Skirl from your Home Screen, sign in there if it asks, and press **Allow notifications**.

To use Skirl in Safari without notifications, **Keep using it in Safari without alerts** puts the steps away; **Show how to add it** brings them back.

The same steps open on a page of their own at your server's address followed by `/install`, such as `https://notify.example.com/install`, after signing in. The setup wizard shows that address as a QR code to scan with the phone, and admins can copy it for someone with **Copy install link** in **Admin → Diagnostics**.

## On Android and computers

Chrome, Edge and Firefox, and Safari on a Mac, show notifications without installing anything. Open **Settings → Notifications**, press **Allow notifications**, and allow them when the browser asks. If the browser was allowed before, the button says **Turn on notifications** and the browser does not ask again.

Skirl does not need to be open. On a computer the browser must be running, though it can have no Skirl tab open. For a device that is off, or a browser that is closed, the push service keeps a notification for up to 3 days and delivers it when the device is back. Edge is the exception: Microsoft's push service, which it uses on a computer, may keep only the last one, or none ([Edge on a computer](delivery.md#edge-on-a-computer)).

Installing Skirl as an app is not needed. Where the browser's menu offers to install it or add it to the Home screen, the app opens in a window of its own and its icon can show your unread count ([Sound and badges](#sound-and-badges)).

## Allowing notifications

**Settings → Notifications** shows one of these, for this browser:

| It says | What it means, and what to do |
|---|---|
| **Get alerts on this device.** | Not on yet. Press **Allow notifications** (or **Turn on notifications**). A test follows straight away. |
| **This device is receiving.** | On. It says when the last notification arrived. **Send a test** sends one more; **Turn off** stops them in this browser. |
| **Notifications are blocked for this site.** | You or the browser said no earlier, and the browser remembers. The card says where to allow them again, for where Skirl runs: [Allowing them again](#allowing-them-again). |
| **This device stopped receiving.** | The browser's push service no longer takes notifications for it (its data was cleared, or the app removed). Press the button to turn them on again. |
| **Notifications need HTTPS.** | Skirl is reached over plain HTTP. Whoever runs it has to put it behind HTTPS. |
| **This browser cannot receive notifications.** | Open Skirl in Chrome, Edge, Firefox or Safari instead. |

After **Send a test** the card follows the test: "Sent → received: the test arrived on this device." is what you want. "Sent, but no receipt came within 20 seconds." means the push service took it but the device did not confirm it: on a computer the browser must be running; on a phone, notifications must be allowed for Skirl (or for the browser) in the phone's settings. The test notification says "Test notification"; tapping it opens Settings. To find out which step fails on this device, use **Check this device** under the card ([Check this device](#check-this-device)).

The foot of the sidebar shows the same at a glance ("This browser is receiving", "Notifications are off"), and opens **Settings → Notifications**. Every device you turned on is listed in **Settings → Devices** ([Devices](your-settings.md#devices)).

### Allowing them again

A browser or app that was told no remembers it and does not ask again, so **Allow notifications** cannot bring the question back: they are allowed again in its settings. The card, and **Check this device**, say where, for where Skirl runs:

<!-- generated:unblock -->
| Where Skirl runs | What to do |
|---|---|
| The Home Screen app on an iPhone or iPad | Open the Settings app, then Notifications, then Skirl, and turn on Allow Notifications. |
| Skirl in a Mac's Dock (Safari's File → Add to Dock) | This app has its own setting, apart from Safari's: open System Settings, then Notifications, then Skirl, and turn on Allow notifications. Then quit Skirl and open it again. |
| Safari on a Mac | In Safari, open Settings, then Websites, then Notifications, and set this site to Allow. Then reload this page. |
| Chrome or Edge, in a tab on a computer | Click the icon to the left of the address, open Site settings, set Notifications to Allow, then reload this page. |
| Firefox on a computer | Click the icon to the left of the address, clear the blocked notifications permission, then reload this page. |
| Chrome, installed as an app on a computer | At the top right of this window, click ⋮, then App info, then Settings, and turn on Notifications. Then close Skirl and open it again. |
| Edge, installed as an app on a computer | Open Skirl in an Edge tab, click the icon to the left of the address, open Site settings, and set Notifications to Allow. Then close Skirl and open it again. |
| Chrome on Android, in a tab | Tap ⋮, then Site controls, then Permissions, then Notifications, and turn them on. Then reload this page. |
| The installed app on Android | Open Android's Settings, then Apps, then Skirl, then Notifications, and allow them. Then close Skirl and open it again. |
| Any other browser | Allow notifications for this site in this browser's settings, then reload this page. |
<!-- end:unblock -->

<!-- device: docs/testing/devices.md#desktop-safari -->Skirl added to a Mac's Dock is an app of its own, apart from Safari: allowing Skirl in Safari's settings does not allow it in the Dock, nor the other way round. It is listed in **System Settings → Notifications** under the name it was given when it was added (`skirl`, unless another was typed then). A Home Screen app on an iPhone or iPad is apart from Safari in the same way.

## What a notification shows

- The title, with the emoji of its tags in front ([Emoji tags](message-features.md#emoji-tags)); without a title, the topic's name. For something that keeps repeating, how many times first, such as "×12 Integrity checksum changed." ([When something repeats](#when-something-repeats)).
- The text, as it was sent, cut short with "…" if it is very long.
- <!-- device: docs/testing/devices.md#pictures-in-notifications -->A picture sent with it, on browsers that show pictures in notifications. An iPhone or iPad shows none.
- <!-- device: docs/testing/devices.md#buttons-on-notifications -->Up to two of its buttons, where the browser shows buttons ([Action buttons](message-features.md#action-buttons)). Safari, iPhones and iPads show none. A button that sends a request to an address the sender chose sends it at once only if you allowed that topic and address on this device; otherwise it opens the message in Skirl and asks first, because that address can be a device on your own network ([Buttons on notifications](message-features.md#buttons-on-notifications)).

Tapping it opens the message in Skirl. A newer version of the same message replaces the notification of the one before ([Replacing a message](message-features.md#replacing-a-message)).

## When something repeats

When the same notification keeps arriving (the same topic, the same priority and the same title, or the same text when there is no title), each device is alerted once, with its sound and banner as usual. The repeats after that do not alert again: they are added to the notification already there, whose title then starts with how many there were, such as "×12 Integrity checksum changed.", and which shows the newest text. Tapping it opens the newest. Each one is still a message of its own in Skirl, and the inbox shows them together as one row.

When the repeats stop for a while (15 minutes, unless the topic's Settings say otherwise), the next one is a new notification that alerts again, counting from 1. So is one after 4 hours of repeats without a pause, so that something firing all day still alerts now and then.

What each device does with them:

| Device | What you see |
|---|---|
| Chrome and Edge, on a computer or on Android | <!-- device: docs/testing/devices.md#repeats-on-android-chrome -->The notification changes in place: no sound, no vibration, no new banner. At most every 15 seconds, and always ending with the last count within 15 seconds of the last repeat. |
| Firefox on a computer | <!-- device: docs/testing/devices.md#repeats-on-desktop-firefox -->The notification is replaced, and Firefox shows its banner again, without a sound: at most once a minute, ending with the last count. |
| Firefox on Android | The notification changes, without a sound, at most once a minute. If you swiped it away, it comes back, quietly, with the next count: Firefox on Android does not tell Skirl it was swiped away. |
| iPhone and iPad (the Home Screen app), Safari on a Mac | <!-- device: docs/testing/devices.md#repeats-on-the-iphone -->Nothing more after the first: it stays as it was, and the count is in Skirl. These show every notification as a new one, with its banner and the screen lighting up, even one meant to replace another, so Skirl sends them none for repeats. |

Closing the notification (swiping it away, clearing it, or tapping it) stops it for that device: Skirl sends nothing more of those repeats there until they stop, and the next time after a quiet spell is a new notification. <!-- device: docs/testing/devices.md#repeats-on-desktop-chrome -->Chrome on a computer may tell Skirl only some minutes later; a count that arrives in the meantime finds the notification gone, tells Skirl, and shows nothing (Firefox on a computer shows it once more, quietly, when no other notification of Skirl is showing). The message's line for that device then says **Closed on the device** ([Repeats](delivery.md#repeats)).

Messages with another title or another priority are not repeats of each other, and each alerts. Neither is a message sent with a sequence id: it replaces its own notification instead ([Replacing a message](message-features.md#replacing-a-message)). A topic whose Settings turn grouping off alerts for every message, as before.

## What “received” means

**Sent** means the browser's push service (Google's, Mozilla's or Apple's) took the notification for the device. **Received** means the notification arrived on the device and Skirl's code there told Skirl so. A device that is off, or a computer whose browser is closed, stays at sent until it next connects. An opened message lists each of your devices with how far its notification got: [Delivery and the delivery log](delivery.md).

Skirl's code on the device confirms a notification first, as soon as it arrives, before it shows it or does anything else with it. <!-- device: docs/testing/devices.md#iphone-home-screen-app -->On an iPhone or iPad from iOS 18.4, and in Safari on a Mac from Safari 18.5, the device shows the notification itself, as Skirl sent it; elsewhere Skirl's code shows it. If a step fails, such as showing its buttons or setting the app badge, Skirl's code tells Skirl which step and why, and the message's line for that device says so ([Shown, but Skirl's code on the device failed](delivery.md#shown-but-skirls-code-on-the-device-failed)).

## Check this device

**Check this device**, under the card in **Settings → Notifications**, goes through each step a notification takes on the device you are using, sends a test notification, and follows it. Each line passes, fails with what to do, or waits, with a time limit; only the line on Skirl's code can also warn:

| Line | Passes when | When it fails |
|---|---|---|
| **Notifications allowed** | The browser lets Skirl show notifications. | Blocked: the line says where to allow them again. Not allowed yet: press **Allow notifications**. |
| **Push subscription** | This browser has a push subscription, made with this server's key, and the server knows this device. | No subscription, one the server does not know, or one the push service dropped: press **Turn on notifications**. Made with another key: **Turn off**, then **Turn on notifications**. |
| **Skirl's code on this device** | It says which build it is, and that is the server's build: "Up to date (build …)." An older one is updated there and then, and the line says from which build. | Not installed: reload the page. Still older after updating, or older code that does not say its build at all: a warning, not a failure, "Older: … Open Skirl once to update it." If it stays, close Skirl completely (on an iPhone or iPad, swipe it away in the app switcher), open it again, and check again. The test is sent either way. |
| **Test notification sent** | The push service took the test for this device. | The reason, such as the push service refusing it, or too many tests in a minute. |
| **Test notification arrived** | This device confirmed it, within 60 seconds. | No confirmation within 60 seconds. If the notification showed, Skirl's code on this device could not report back: close Skirl, open it again, and check again. If nothing showed, allow notifications for Skirl (or for the browser) in the device's settings. |
| **Handled without an error** | A few seconds after the confirmation, no step of Skirl's code has reported an error. | The step and the error, such as "Shown by the phone, but Skirl's code on the device failed at setting the app badge: TypeError (…)" ([Shown, but Skirl's code on the device failed](delivery.md#shown-but-skirls-code-on-the-device-failed)). |

A line after one that failed says "Not checked" and why. Skirl's code is asked its build for up to 3 seconds; code that does not answer is older than this check. **Check this device again** runs it again; each run sends one test notification, and Skirl sends at most 6 tests a minute for each person.

## Skirl's code on each device

Each browser keeps a copy of Skirl's code that handles notifications while Skirl is closed. After the server is upgraded, <!-- device: docs/testing/devices.md#iphone-home-screen-app -->that copy updates the next time Skirl is opened on the device, or brought back after a minute away, and takes over at once; an iPhone's Home Screen app updates it only then, never because a notification arrived. When the page that is open there is older too, the bar **New version of Skirl.** offers to reload it ([New version of Skirl](inbox.md#new-version-of-skirl)).

Skirl's code tells the server its build each time it confirms a notification. When the build a device last told is not the server's, or the device was sent a notification and its code never told one (older code does not), **Settings → Devices** and **Admin → Diagnostics** say **Needs to open Skirl once to update** next to it: open Skirl there once, nothing else. Until a device's code has told its build, Diagnostics shows it as "not reported yet".

## Fewer notifications

Messages always arrive in your inbox; these only decide which of them also notify you. Nothing held back is sent later.

- **Quiet hours** silence all your devices at the times you choose, except from a priority you choose: [Quiet hours](your-settings.md#quiet-hours).
- **Mute** silences one topic for a while: [Muting](topics.md#muting).
- **Notify me from priority** lets only a topic's more important messages through: [Notify me from priority](topics.md#notify-me-from-priority).

Each of these is yours, on every device. To stop notifications to one device altogether, **Turn off** in **Settings → Notifications** on it, or **Remove** it in **Settings → Devices**. Signing out stops them in that browser too ([Locked, signed out and the installed app](#locked-signed-out-and-the-installed-app)).

## Locked, signed out and the installed app

- **Locked**: a browser tab unused for a while shows the sign-in screen and asks for the password ([Sign-in and sessions](your-settings.md#sign-in-and-sessions)). The device keeps getting notifications. Tapping one opens the sign-in screen, then the message.
- **Signed out**: notifications to that browser stop at once. That happens when you sign out there, use **Sign out everywhere**, change your password elsewhere, end the session in **Settings → Sign-in and sessions**, an admin ends it or disables you, or a browser sign-in reaches its 30 days. Sign in there again and the browser turns notifications back on by itself, without asking: it kept its permission.
- **The installed app** (Skirl from the Home Screen of an iPhone or iPad, or installed from the browser on Android or a computer) never locks and stays signed in, so its notifications keep coming until you sign out in it. On an iPhone or iPad the Home Screen app has a sign-in of its own, apart from Safari's: sign in inside it. On Android and computers the installed app shares its sign-in with the browser it was installed from; sign in from the installed app, and it stays signed in.
- **A shared computer**: a sign-in with **This is a shared computer** ticked gets no notifications, so the next person at that computer sees none of yours.

A device that had notifications on before this version of Skirl is tied to its sign-in the next time Skirl is opened on it. Until then it keeps getting notifications, and **Sign out everywhere** or a password change stops it.

## Sound and badges

Skirl's notifications are never silent, except when they update one already on the device for something that repeats: those change it without a sound ([When something repeats](#when-something-repeats)). <!-- device: docs/testing/devices.md#notification-settings -->How it sounds, whether it vibrates, and whether it shows on the lock screen is up to the device: set it in the device's notification settings for Skirl, or for the browser (on an iPhone: Settings → Notifications → Skirl).

<!-- device: docs/testing/devices.md#badges -->The app icon shows the number of your unread messages, where the system lets web apps show one: an app installed from the browser, such as Skirl on an iPhone's Home Screen (Firefox has none). The number is updated when a notification arrives and while Skirl is open.

Skirl also tells the push service how urgent each notification is, from the message's priority: `high` for 4 and 5, `low` for 1 and 2. An update of a repeated notification is `low` whatever its priority: it alerts nobody. A phone that is saving its battery may deliver the low ones later.
