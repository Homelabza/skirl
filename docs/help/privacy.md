# Privacy

Skirl sends nothing to anyone except the push services that deliver your notifications, and those cannot read them. There is no telemetry, no usage count, no update check and no account with anyone. Everything else stays on your server, and this page lists what that is and how long it is kept.

## What leaves the server

### Notifications

Each phone and browser that has notifications on gets them through its maker's push service: Google's for Chrome and Android, Microsoft's for Edge on a computer, Mozilla's for Firefox, Apple's for Safari, iPhones and iPads. The browser chooses the service when notifications are turned on; Skirl sends only to the push services of Google, Mozilla, Apple and Microsoft, and refuses any other address.

Skirl sends one push per device:

- when a message arrives in a topic in the inbox of the person the device belongs to (and who may still read it), unless that person muted the topic, the message is below their **Notify me from priority**, or it comes in their quiet hours below the priority they let through (then nothing is sent at all: [Delivery and the delivery log](delivery.md));
- when someone presses **Send a test** for that device.

What is inside a push is encrypted for that one device, and only the device can read it: the title (or the topic's name), the text (shortened to fit 4 KB), its emoji, the topic, the priority, a link to the message on your server, the address of an attached picture on your server (a signed link that works for at most three days and ten minutes, and not after Skirl restarts), up to two buttons, your unread count, and a one-time code with which the device confirms it arrived. A button that calls an address (an http action) goes by an id only: its address, headers and body stay on your server, and the device reads them from there when the button is pressed.

What the device sends back to your server, and nowhere else: the one-time code when the notification arrives, with the build of Skirl's code on the device; and when a step of that code fails, the step, the error's name and a short message from the browser (at most 200 characters), with the same code; and after an admin replaced the push keys, its new push registration, with the same code ([Replacing the push keys](diagnostics.md#replacing-the-push-keys)). Never the message's title, text or topic.

What the push service sees: the internet address of your server, the address of your Skirl that the device was set up at, which each push is signed with (such as `https://notify.example.com`), the device's push address, when, how large the push is, how long to keep trying (until the message expires, at most 3 days) and how urgent it is (`high` for priority 4 and 5, `normal` for 3, `low` for 2 and 1).

A message sent with `Cache: no` is never stored and sends no push: it reaches only the connections open at that moment. A file sent with it is stored all the same, as any file is, for **Keep files for**.

### The push check in Diagnostics

The check that the push services answer (on the **Push** card of **Admin → Diagnostics**) opens a secure connection to `fcm.googleapis.com`, `updates.push.services.mozilla.com` and `web.push.apple.com` on port 443 and closes it again, without sending a request: nothing goes to them but what opening a secure connection takes. It only proves the server can reach them. The checks run by themselves shortly after Skirl starts, every 30 minutes and after the public address or the proxy settings change; those runs try only the push services your devices use. **Run checks again** tries all three. [Diagnostics](diagnostics.md#push-services-answer) explains the check.

Finding these services' addresses uses the server's own DNS, like any other program on it.

### Nothing else

- No telemetry, statistics, crash reports or update checks: Skirl never contacts its makers or anyone else on its own.
- Skirl never fetches what a message points to: a publisher's icon, a linked file, the address a message opens, a button's address. Readers' browsers may, as below.
- No e-mail and no phone calls: Skirl has neither ([Error messages](errors.md#sending-messages)).
- Nothing goes to ntfy.sh. ntfy servers can pass each message on to ntfy.sh for ntfy's iPhone app; Skirl does not ([ntfy's apps and tools](ntfy-apps.md#the-ntfy-iphone-app)).
- Senders reach Skirl; Skirl never calls them back. Its only answer is the answer to their request.
- The Docker companion, a separate program, talks only to Docker on its own machine and to your Skirl: [Docker containers](docker.md).

## What your browser loads from other sites

- **The app itself**: nothing. Its scripts, fonts and icons come from your server, and the page's own rules forbid loading anything from elsewhere.
- **Notifications**: when you turn them on, your browser signs up with its own push service. That is between the browser and its maker.
- **Pictures from other sites**: off unless an admin turns on **Load pictures from other sites** (**Admin → Settings → Pictures from other sites**). Then readers' browsers load publishers' icons and linked pictures from the sites they name, over HTTPS, and those sites see each reader's address and when they looked. A site can be a device on the reader's own network, asked from inside it. Never Skirl's own address, and never an address with a password or token in it: [Admin settings](admin-settings.md#load-pictures-from-other-sites). Off, they are links.
- **Links and buttons**: another site opens only when you click a message's link, a link in its text or a button that opens an address. Pressing a button that calls an address shows the address first; once you agree, your browser sends that request, as the publisher wrote it, without your cookies: [Message features](message-features.md#http).
- **Help**: links to Skirl's documentation, and **open an issue on GitHub** on **Connect a system**, open GitHub when you click them.

## What Skirl stores

### The data directory

Everything is in one folder, the data directory: `/data` in the container, `/var/lib/skirl` with the systemd unit, and otherwise `./data` in the folder Skirl was started in, unless you give another one ([The data directory](backup.md#the-data-directory)):

| What | Holds |
|---|---|
| `skirl.db`, with `skirl.db-wal` and `skirl.db-shm` beside it while Skirl runs | The database: everything below |
| `attachments` | The files sent with messages, each named by its link: the random part of its address (`/file/…`) |
| `backups` | Copies of the database taken before an upgrade changed it; the newest three are kept ([Upgrading](upgrading.md)) |
| `skirl.lock` | Empty: says a Skirl is using the folder |

On Linux, macOS and in the Docker image, the folder and everything in it are readable only by the user Skirl runs as (and the system's administrator, root): Skirl creates them that way, and at each start puts right a folder or file others could read, or says in its log and in **Admin → Diagnostics** that it cannot ([The data directory](backup.md#the-data-directory)). On Windows Skirl leaves the folder's permissions to Windows: keep it in a folder only you may open, such as one in your user folder. The database holds every message, the password hashes and the server's push keys, so treat the folder and its backups as secret: [Backup and restore](backup.md).

### In the database

| What | What is kept | How long |
|---|---|---|
| People | User name, name shown, role, whether they may create topics, when they were added, disabled and last signed in, and the password as an Argon2id hash (never the password) | Until deleted in **Admin → People** |
| Sessions (signed-in browsers) | A hash of the session code (the code itself is only in the browser's cookie), the browser's user agent and address, when it started and was last used | Until it ends: in a browser tab 30 days after signing in, on a shared computer within 8 hours, in the installed app only when it is signed out or ended ([How long a sign-in lasts](your-settings.md#how-long-a-sign-in-lasts)); signing out, a password change, **Sign out everywhere**, disabling or deleting the person end it at once |
| Tokens | A hash of the token (the token itself is shown once, when it is made), its name and last four characters, its limits, how it was made (in a sign-in, with a password, or with a skirl command), when it was made, last used (to the minute), expires and was revoked | Revoked and expired ones stay listed until their owner is deleted |
| Topics and access | Each topic's name, settings, who made it and who runs it now, and who may read or send | Until the topic is deleted |
| What sends to a topic | Each template that posts to a topic (`wazuh`, `grafana`, `generic`), when it first and last did (to within five minutes), and the release the Wazuh integration's files say they are from: for **Open your setup** and what to repeat after an upgrade ([Setting it up again](connecting.md#setting-it-up-again)). Shown only to people who may send to the topic | Until the topic is deleted |
| Messages | Everything the sender sent (title, text, tags, priority, links, icon address, buttons with their headers and body, the file's details), when, and the internet address it came from (never shown in the app). Search uses an index of the title, text and tags | The topic's **Keep messages (days)**, 30 unless changed; removed within 10 minutes after, and at once when the message is deleted or its topic is. Removed means gone from the database file and its search index, overwritten, not only hidden; a backup made before still holds it ([What a backup taken before a delete holds](backup.md#what-a-backup-taken-before-a-delete-holds)) |
| Files | The file (in `attachments`), its name, type and size, who sent it, the topic it was sent to, and a fingerprint of its link, never the link itself, so the database alone cannot download it | **Keep files for** (7 days unless an admin changed it), never longer than the message; removed within 10 minutes after. Deleting a person keeps the files they sent until then ([Deleting a person](people.md#deleting-a-person)) |
| Your inbox | Which topics you subscribe to, what you read, mute and **Notify me from priority** per topic, your quiet hours | Until you change them, or the person is deleted |
| Devices | Each device's name, the browser's user agent, platform (such as "Safari on iOS"), whether it is installed, the Skirl address it was set up at, its push address and keys, the push key it was set up with, its state, and when it was set up, last seen, last sent to and last confirmed a push; the build of Skirl's code on it, and the last step of that code that failed, with the error's name, its short message and when | Until removed in **Settings → Devices**, its sign-in ends, or the person is deleted |
| Device histories | For each browser a person turned notifications on in: a fingerprint (hash) of its push registration, never the address or keys, its name, when it was set up, last sent to and last confirmed a push, its Skirl build, its last failure, and its last few confirmations, failures, build changes and sign-ins again. It is what a device gets back when its person signs in there again ([Devices](your-settings.md#devices)) | Until the device is removed in **Settings → Devices**, or the person is deleted |
| Delivery records | For each message and device: what happened (received, sent, queued, skipped, failed), why, the attempts and times, a hash of the one-time receipt code, what the push service said when it refused the push (its first 300 characters, without the address of the browser's subscription), and a step of Skirl's code on the device that failed, with the error's name, its short message and when | With the message; for test notifications, 7 days |
| Browsers seen | For each person, each browser's platform, whether it was installed and whether notifications were on, and when: for Diagnostics' list of who is not receiving | Until the person is deleted |
| Listen for a real message | At most five bodies a sender sent while the topic was listening, 64 KB each, with their content type only: no headers, no address | Until a template is made from them or they are forgotten, at most 24 hours |
| Templates, settings | Your templates, the admin settings, the server's push key pair (made at the first start; the private key in clear), the last Diagnostics result | Until changed. A replaced push key pair is kept until every device has moved to the new one ([Replacing the push keys](diagnostics.md#replacing-the-push-keys)) |

A file of a topic anyone can read goes to anyone who has its link, without signing in, until the file expires: there the link's 32 random characters are its only protection. A file of any other topic needs, besides the link, the sign-in, password or token of someone who may read the topic at that moment, or the short-lived link of a notification's picture ([Who can open a file](message-features.md#who-can-open-a-file)). The link is in the messages Skirl sends and in the `attachments` folder's file names, not in the database. Everything else needs a session, a password or a token.

### In your browser

The session cookie (`__Host-skirl_session` over HTTPS through a proxy Skirl trusts, `skirl_session` over plain HTTP, and both until Skirl trusts the proxy), which scripts on the page cannot read and which lasts as long as the sign-in: 30 days in a browser tab, until the browser closes with **This is a shared computer**, and in the installed app 400 days, renewed each day it is used ([Sign-in and sessions](your-settings.md#sign-in-and-sessions)). The app's own files, so it opens quickly and offline. Your theme and the banners you dismissed. Where notifications are on, what the browser needs to renew them, and whose they are, so that signing in again turns them back on for the same person only. The [action buttons](your-settings.md#action-buttons) you allowed to call an address without asking. Messages are not kept in the browser: the app asks the server each time, and every answer that carries anything of anyone's, files and pictures included, tells the browser and any proxy on the way not to store it. **Sign out** also closes Skirl's notifications, clears the app badge, removes the allowed action buttons, and a page of yours the browser kept for its Back button goes to the sign-in page instead of coming back. What Sign out cannot remove: pictures from other sites, when an admin lets messages show them ([Load pictures from other sites](admin-settings.md#load-pictures-from-other-sites)), stay in the browser's cache as any site's pictures do, under that site's address.

## What the server logs

Skirl writes its log to standard error, as text or JSON (`--log-format`): in Docker that is the container's log, with systemd the journal. How long it is kept is up to them; Skirl writes no log files.

- **Every request**: one line with the method, the path (never the part after `?`, which can hold a password or a token), the status, the size, the time it took, and the address of the connection. Behind a proxy that is the proxy's address, not the visitor's. A path can hold a topic's name, a user name or a message's id. A file's link is cut short to the first 6 characters of the file's id and "…", such as `/file/k3xq7d…`, because the whole link is all anyone needs to download the file; so is a file named in a warning, such as one that could not be removed.
- **Changes**: who added, changed, disabled or deleted a person, made, renamed, rotated or revoked a token (by its number, owner and name), made, changed or deleted a topic or gave access to it, changed a setting (the public address and the trusted proxies included), saved or deleted a template, cancelled a scheduled message.
- **The server's own work**: starting (address, data directory, version) and stopping, how many expired messages and files it removed, warnings such as a push service refusing a push (with its status, the device's number, the push service's name and your server's public address).
- **The setup token Skirl makes**: while nobody has an account and `SKIRL_SETUP_TOKEN` is not set, every start prints a new token, so that whoever runs the server can read it there ([Step 1: Admin account](diagnostics.md#step-1-admin-account)). Only the newest works, and only until the first admin exists.

Never in the log: passwords, tokens (only their number), session cookies, a setup token given in `SKIRL_SETUP_TOKEN`, receipt codes, a file's whole link, the title or text of a message, and the webhook bodies **Listen for a real message** keeps.
