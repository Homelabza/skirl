# Your settings

Open **Settings** from the account menu (your name, at the foot of the sidebar), or with the **Settings** tab on a phone. The page lists seven sections, each with what it is set to now, and each opens on a page of its own: **Notifications**, **Quiet hours**, **Devices**, **Access tokens**, **Action buttons**, **Password** and **Sign-in and sessions**. **Theme** and **Sign out** are on the list itself, and admins also have **Admin** there.

Everything here is yours alone. All of it but the theme, the notifications of this browser and its action buttons is kept on the server, so it is the same on every device you sign in on ([What follows you between devices](inbox.md#what-follows-you-between-devices)). A page with changes you have not saved asks "Leave without saving?" before you go elsewhere.

## Notifications

Notifications on this device: whether this browser gets them, a test, and turning them off. The list says how it stands: "On in this browser", "Off in this browser", "Blocked for this site", "Need HTTPS", "Add Skirl to the Home Screen first" or "Not in this browser".

- **Allow notifications** (or **Turn on notifications**) turns them on here, then sends a test.
- **Send a test** sends one to this device and follows it until the device confirms it.
- **Check this device** goes through each step a notification takes here, sends a test, and says which step fails and what to do ([Check this device](phones.md#check-this-device)).
- **Turn off** stops them in this browser only, and takes it off your **Devices**.
- **Check again**, after you allowed notifications in the browser's settings.
- On an iPhone or iPad in Safari: the steps to put Skirl on the Home Screen, **Keep using it in Safari without alerts** and **Show how to add it**.

What each state means, and the steps for each kind of phone and browser: [Phones and browsers](phones.md#allowing-notifications).

## Quiet hours

Times when your devices stay silent, except for messages from a priority you choose. Messages still arrive in your inbox; nothing is sent later.

- **Quiet hours on**: tick to use them.
- **From** and **To**: the times, such as 22:00 to 07:00. The same time in both is the whole day.
- **Days**: the days a quiet period begins. Friday with 22:00 to 07:00 covers Friday night into Saturday morning. Pick at least one.
- **Time zone**: taken from this browser at first, such as `Europe/Berlin`; change it if your devices are elsewhere.
- **Still notify me from priority**: messages of this priority and above notify you anyway. **5 Urgent** lets only urgent ones through; **1 Min** lets everything through, which is the same as no quiet hours.

Press **Save**: the page says "Saved." At first quiet hours are off, set to 22:00 to 07:00 every day, still notifying from priority 5. The list then shows "22:00 to 07:00, every day" (or how many days a week), or "Off".

Quiet hours apply to all your devices and every topic. A notification held back by them shows as "skipped: quiet hours" in the message's delivery lines ([Delivery and the delivery log](delivery.md)). For one topic only, use [Muting](topics.md#muting) or [Notify me from priority](topics.md#notify-me-from-priority).

## Devices

Every browser and phone where you turned notifications on, and so where your notifications go. Each shows:

- its name, such as "Chrome on macOS" or "Skirl app on iPhone", and **This device** for the one you are using;
- its system, "installed app" when it runs from the Home Screen or as an app, and when its last notification arrived;
- its state, with what is known and how old it is: **Receiving, last confirmed 2 minutes ago** once it has confirmed a notification; **Waiting for its first notification** until it has; or **Not receiving** with the reason (the push service no longer takes notifications for it);
- **Needs to open Skirl once to update**, when Skirl's code on it is older than the server's: open Skirl on that device once ([Skirl's code on each device](phones.md#skirls-code-on-each-device)).

A device that is receiving stays so while it is asleep or its browser is closed (its notifications wait for it), and when you sign out and in again there. It asks for a fresh test only when Skirl has a reason to doubt it, and says which, with **Send a test** beside it:

- **A notification failed to reach it since it last confirmed one**, with the reason ([Failed](delivery.md#failed));
- **Skirl's code on it changed since it last confirmed a notification** (a new Skirl, once the device runs its code);
- **Nothing confirmed for 30 days**.

**Send a test** sends a test notification to it; when it arrives the reason goes. Any notification that arrives there does the same. **History** shows its last confirmations, failures, changes of Skirl's code and sign-ins again, with when.

**Rename** gives it a name you will recognise; **Save** keeps it, also when the browser registers again. **Remove** stops notifications to it and forgets its history; for this device it also turns them off here. A device that is **Not receiving** gets them again once notifications are turned on again on it (**Settings → Notifications** there); otherwise remove it.

A device belongs to the sign-in it was turned on in. When that sign-in ends (you sign out there, **Sign out everywhere**, a password change, the session ended in [Sign-in and sessions](#sign-in-and-sessions) or by an admin, or its time is up), the device goes from this list and its notifications stop at once. Sign in there again as the same person and they come back by themselves, without the browser asking again, and the device comes back as it was: its name, when it last confirmed a notification, its Skirl build and its history. Skirl knows the browser again by its push registration, which only that browser has. A lock is not an end: a locked browser keeps getting notifications.

You can have 20 devices. If someone else turns notifications on in a browser you used, the device moves to them, as a device of their own: they get none of your device's history, and you get it back if you turn notifications on there again. "No device receives your notifications yet." means notifications are not on anywhere: [Phones and browsers](phones.md).

## Access tokens

Tokens for scripts and apps that send or read without your password. The list shows each token in use: the topic it is limited to, what it may do, when it expires, when it was last used and where it was made (**made in the app**, **made with a password** for one an app made through ntfy's account API, **made on the server** for the skirl command), with **Rename**, **Rotate** and **Revoke**. **New token** makes one: a **Name**, **Limit to one topic** (or empty for every topic you can use), **It may**: **Send messages** and **Read messages**, and when it **Expires**: **Never**, **In 7 days**, **In 30 days**, **In 90 days** or **In a year**. A token that may read also needs **Your current password**, and so does rotating one: whoever found your browser signed in could otherwise make one and go on reading after you change your password. **Create token** shows its secret once: **Copy** it, then **I have copied it**.

What each choice means, and when to rotate or revoke: [Tokens and access](tokens.md).

## Action buttons

The addresses your messages' buttons may call from this browser without asking first. A button that sends a request (an `http` action) goes to an address its sender chose, which can be a device on your own network, so Skirl shows you what it sends and where (**Acknowledge** sends a `POST` request to `http://192.168.1.20:8080`) and sends nothing until you press **Send request**. Tick **Always allow for** the topic **and** the address **on this device** before sending, and that topic's buttons call that address here without asking from then on: [Buttons](message-features.md#http).

Each one allowed shows its address, the topic and when you allowed it, with **Remove**: after it, those buttons ask again. "None: every button asks before it sends." means there are none. They are kept in this browser only, for you only: on your other devices, and for anyone else who signs in here, every button asks. [Signing out](#sign-out) removes them, as does clearing the browser's data for Skirl.

## Password

The password you sign in with. Type the **Current password**, the **New password** (at least 8 characters) and the **New password again**, then press **Change password**: the page says "Password changed."

Your other sessions are signed out, and the browsers and apps they were in stop getting notifications at once: open Skirl there and sign in with the new password, and notifications come back by themselves. This browser stays signed in and keeps its notifications. "The new passwords differ." means the two new ones are not the same; "Wrong username or password." means the current one is wrong.

Your tokens keep working, so the page then asks **Revoke tokens made before?** and lists each one that still works: its name, its last four characters, when it was made, where (**made in the app**, or not), what topic and rights it has. Someone who had your session could have made one, so those made in the app are ticked. Untick any you use, then **Revoke these** (they stop working at once), or **Cancel** to keep them all.

Forgot your password? Ask an admin to set a new one: [People and roles](people.md).

## Sign-in and sessions

When Skirl locks after a while without use, and every browser and app you are signed in on.

### Locked or signed out

- **Locked**: after the time chosen without use, Skirl shows the sign-in screen and asks only for your password. Nothing is lost: this browser keeps getting notifications, and after the password you are back on the page you were on. Tapping a notification while Skirl is locked opens the sign-in screen, then that message. All the tabs of Skirl open in this browser lock together and come back together. **Sign out and sign in as someone else** ends the locked session instead.
- **Signed out**: the session is over. This browser stops getting notifications at once, the notifications it shows are closed, and what Skirl showed is cleared from it. Sign in again here as the same person and notifications come back by themselves, without the browser asking again.

Use is a click, a key or a touch in Skirl, or opening it. A tab left open, and Skirl keeping its pages up to date by itself, do not count. A minute before the lock a notice says "Skirl locks in a minute without use." with **Stay signed in**. The server keeps the time, not the browser: a locked session gets nothing from Skirl until the password is entered.

### Lock after

How long a browser tab of yours may go unused before Skirl locks: the server's time, which an admin sets in [Admin settings](admin-settings.md#lock-after) (at first **Never**), or a shorter one of **15 minutes**, **1 hour**, **8 hours**, **1 day** or **7 days**. Only times shorter than the server's are offered; it applies to every browser tab you are signed in on, at once. The installed app never locks, whatever is chosen here.

### Where you are signed in

Each session you have: where it was made (**Browser tab**, **Shared computer**, **Installed app**, or **Signed in before this version** until Skirl is next opened there), the browser, when you signed in and last used it and from which address, when it ends, and which of your devices get notifications through it. **End** signs that browser out and stops its notifications at once; on this browser's line it is **Sign out here**.

### How long a sign-in lasts

| Signed in | Locks | Ends by itself |
|---|---|---|
| In a browser tab | After **Lock after** without use | 30 days after you signed in, however much you use it |
| With **This is a shared computer** ticked | After 15 minutes without use, whatever **Lock after** says | When the browser closes, 15 minutes after the browser was last open on Skirl, or 8 hours after you signed in. It gets no notifications. |
| In the installed app | Never | Never: only when you sign out, change your password, end it here, or an admin ends it or disables you |

The installed app is Skirl opened from the Home Screen of an iPhone or iPad, or installed from the browser on Android or a computer. It tells the server so when you sign in in it, and that sign-in stays. On an iPhone or iPad the Home Screen app has its own sign-in, apart from Safari's. On Android and computers the installed app shares its sign-in with the browser it was installed from: whichever you signed in with decides, so sign in from the installed app to keep it signed in ([Phones and browsers](phones.md#locked-signed-out-and-the-installed-app)).

Tokens for scripts never lock ([Tokens and access](tokens.md)).

## Theme

**Dark**, **Light** or **System**. System follows the device's own setting, and changes with it. The choice is kept in this browser only, so each device has its own. The same switch is at the foot of the sidebar and on the sign-in page.

## Sign out

**Sign out** ends this session at once: this browser stops getting notifications, the notifications it shows are closed, the app badge is cleared, and the sign-in page opens. Nothing of yours is left in the browser for the next person: Skirl's answers are never kept in its cache, files included, your **Always allow** choices for [action buttons](#action-buttons) are removed, and a page of yours the browser kept for its Back button goes to the sign-in page instead of coming back. Your other devices stay signed in, and so do your tokens. Sign in again here and notifications come back without the browser asking. It is also in the account menu.

## The account menu

At the foot of the sidebar, your name (the name shown, or your user name) and your role, **Admin** or **Member**. Clicking it opens a menu with **Settings** and **Sign out**. On a phone, the **Settings** tab takes its place. What each role may do: [People and roles](people.md).

## Signing in

Sign in with your **Username** and **Password**, then **Sign in**; you land on the page you were going to. On a computer others use too, tick **This is a shared computer**: Skirl then locks after 15 minutes without use, signs you out when the browser closes, and sends no notifications there. How long a sign-in lasts, and the lock: [Sign-in and sessions](#sign-in-and-sessions).

There is no way to sign up: an admin adds people, and can set a new password for you ([People and roles](people.md)). "Wrong username or password." means one of them is wrong; after many wrong tries from one address Skirl makes that address wait ([Rate limits](rate-limits.md)). On a page reached over plain HTTP the form warns "This connection is not encrypted: the password can be read on the way to the server.": ask whoever runs Skirl to put it behind HTTPS.
