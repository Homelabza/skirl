# Diagnostics

**Admin → Diagnostics** checks that Skirl works from end to end: the database, the way from your browser through any proxy, the push services that carry notifications, and every person's devices. Each problem says what was found, what it means and what to do. After a fix, **Check again**.

Most of the time the line under the title says "The server checks pass. The connection checks from this browser pass." When it says a check needs attention, it names its card: open that card with **What to do** and find the check below.

## The Diagnostics page

The line under the title sums it up in two parts:

- the server checks: "The server checks pass.", "1 server check needs attention: Devices." (it names the cards), "Checking the server…", and "1 person is not receiving notifications." when someone has no device receiving. **Admin → Overview** says exactly the same ([Overview](#overview));
- the connection checks from this browser: "The connection checks from this browser pass.", or "1 connection check from this browser needs attention: HTTPS."

Next to it: when the server last checked, and **Check again**.

Six cards follow, each the worst of the checks behind it; every check has one. A card with a problem has **What to do**, which opens those checks with their fixes (**Hide** folds them):

| Card | Says | The checks behind it |
|---|---|---|
| **Database** | **Writable**, **Readable by others** or **Not writable**, with the database file | [The database is writable](#the-database-is-writable) |
| **HTTPS** | **Valid certificate**, **Plain HTTP** or **Not passed on** | [HTTPS is in use](#https-is-in-use), [The server knows you use HTTPS](#the-server-knows-you-use-https), [This is the public address](#this-is-the-public-address) |
| **Live connection** | **Direct**, **Passing through proxy**, **Trusts every private network**, **Requests refused** or **Held back by the proxy** | [Live connection gets through](#live-connection-gets-through), [Messages stream without delay](#messages-stream-without-delay), [The proxy passes the address on](#the-proxy-passes-the-address-on), [Visitor addresses are passed through](#visitor-addresses-are-passed-through), [Only your proxy is trusted](#only-your-proxy-is-trusted), [No request was refused in the last hour](#no-request-was-refused-in-the-last-hour) |
| **Push** | **Keys in place** or **Keys not usable**, and whether Apple, Google and Mozilla are reachable, and **Replace the push keys** while the keys are in place | [Push keys are in place](#push-keys-are-in-place), [Replacing the push keys](#replacing-the-push-keys), [Push services answer](#push-services-answer), [The clocks agree](#the-clocks-agree) |
| **Devices** | **Everyone receiving**, or how many people (or devices) are not receiving, how many devices need a test, or need Skirl opened once, with how many devices are receiving, waiting and failing, and how many need to open Skirl once to update ([The devices list](#the-devices-list)); **Not checked** when the device list could not be read | [Every person has a device receiving](#every-person-has-a-device-receiving), [Every device is tied to a sign-in](#every-device-is-tied-to-a-sign-in) |
| **Deliveries** | **Getting through**, **Notifications failing**, **None sent**, **None due** or **Nothing to send**, with the last 24 hours' notifications | [Notifications are getting through](#notifications-are-getting-through) |

Below the cards: [the devices list](#the-devices-list), [Recent deliveries](#recent-deliveries), and **Address and proxy**, the public address and the proxy settings with **Run setup again** ([Admin settings](admin-settings.md#the-public-address-and-the-proxy)).

## Two kinds of check

- **Server checks** run on the server: the database, the trusted proxies, the push keys, the push services, the devices and the deliveries. Those that only read what Skirl holds (the trusted proxies, the push keys, the devices, the device sign-ins, the deliveries, the admins' tokens and the refused requests) say how it is now each time a page reads them, worked out from the same lists the page shows below the cards and Overview counts: the cards, the lists, the line under the title, Overview and the **Admin** count cannot disagree. Two are the last run's, shown to every admin: the database check, which writes to the database to test it, and the push services check, which opens connections to them.
- **Connection checks** run in your browser each time you open Diagnostics, and again with **Check again**. They test the way from this browser to Skirl, so open Diagnostics the way people reach Skirl: at the public address, through the proxy.

## When the checks run

**Check again** runs both kinds at once. The server checks also run by themselves:

- 5 seconds after Skirl starts, then every 30 minutes;
- straight after the public address or the proxy settings are saved;
- when an admin has Skirl open and the last result is more than 5 minutes old, or a device uses a push service the last run did not try.

Opening Diagnostics starts no other run. A result more than 30 minutes old is not shown as current: Overview and Diagnostics say they are checking again until the new one is in.

A run nobody asked for tries only the push services your devices use, the ones Skirl talks to anyway to send them notifications; **Check again**, here and in the setup wizard, tries Google's, Mozilla's and Apple's all ([Privacy](privacy.md)).

One run goes at a time, and at most 6 a minute: more is refused with "the checks are already running" or "too many diagnostic runs, please wait".

The **Admin** link in the sidebar, and **Diagnostics** in the admin menu, show a number when something needs attention: the server checks that failed plus the people with no device receiving.

## Overview

**Admin → Overview** shows Skirl's version, how long it has been up and the size of its database, then the Diagnostics line: "The server checks pass." or which need attention, how many people are not receiving, when it was checked, and **Open Diagnostics**. It is word for word the start of the line on Diagnostics, worked out from the same result: the two pages cannot disagree. The connection checks are not on Overview: they run in the browser that opens Diagnostics.

Below it, the figures:

- **People**, with **Manage people**; **Topics**, with **All topics**.
- **Devices**: how many, and how many are receiving, waiting or not receiving: the devices of [the devices list](#the-devices-list).
- **Messages**: how many arrived today (the last 24 hours) and in 7 days.
- **Deliveries**: how many notifications today, test notifications included, how many were received and how many were not sent or failed, and how many in 7 days ([Delivery and the delivery log](delivery.md)).
- **Grouping**: what grouping repeats saved in the last 24 hours: how many alerts devices did not make ("1496 fewer alerts in the last 24 hours") and how many repeats joined a notification already showing ([Grouping repeats](topics.md#grouping-repeats)).
- **Busiest topics**: the topics with the most messages in the last 7 days.

## The server checks

### The database is writable

Skirl writes a value to its database and reads it back. It passes with "SQLite at /data/skirl.db: a write and a read worked." (the database file's place on your server).

When it fails, the title is **The database cannot be written**: "Writing to the SQLite database at … failed." Nothing can be stored: messages, sign-ins and settings fail. Check that the disk of Skirl's data directory has free space and that Skirl may write to it, then restart Skirl.

It warns, with the title **The data folder is readable by other users**, when the database works but its folder, the database's files, `attachments` or `backups` can be read by users other than the one Skirl runs as, such as "In /data, readable by other users: . is drwxr-xr-x, owned by uid 0 (Skirl runs as uid 65532)." Anyone else on the machine, or anything that can read the volume, could then read every message, the password hashes, the push keys and the files. Skirl tightens this at each start and says in its log what it changed; this warning means it could not, because the folder belongs to another user (a bind mount made by root, a volume whose owner is mapped). Make the folder and everything in it belong to the user Skirl runs as (65532 in the image), or make it readable by its owner only yourself, then restart Skirl: [The data directory](backup.md#the-data-directory) has the command.

### Only your proxy is trusted

Whom Skirl believes when a request says which visitor it carries (the X-Forwarded-For header): only your proxy, never every machine on your network. It passes with "Proxy mode is off: every visitor counts by the address it connects from." or "Only these proxies are trusted: …", the [trusted proxy addresses](admin-settings.md#trusted-proxy-addresses).

When the list trusts every private network (`10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`), the title is **Every private network is a trusted proxy**, and the **Live connection** card says **Trusts every private network**. Any machine on your network, or any container on the proxy's Docker network, can then claim to be any visitor: it can try passwords without limit, and lock anyone out of signing in by failing in their name.

A new Skirl trusts only this machine until **Trust this proxy** adds yours. To narrow the list, open Diagnostics the way people reach Skirl, through the proxy: **What to do** on the card shows **Trust only this proxy**, with the choice between the proxy's own address and its network ([Fixing the proxy from the page](#fixing-the-proxy-from-the-page)). Opened another way, the page cannot see the proxy: change the [trusted proxy addresses](admin-settings.md#trusted-proxy-addresses) to its address yourself. When the list was given with `SKIRL_TRUSTED_PROXIES` or `--trusted-proxies`, the check says to change it there and start Skirl again.

### Push keys are in place

Skirl signs every notification with its own push keys. It makes them itself on its first start and keeps them in the database: there is nothing to paste. This check reads them and checks that the two halves belong together.

When it fails, the title is **Push keys are not usable**, with one of: "No push key pair is stored.", "The stored public key does not match the private key." or "The stored private key cannot be read." Browsers cannot turn notifications on, and devices already on get nothing.

Restart Skirl: it makes a missing pair and corrects a public key that does not match. A new pair means every device has to turn notifications on again. A private key that cannot be read stops Skirl from starting; restore the database from a backup ([Restoring](backup.md#restoring)).

After the pair was replaced, the check says how many devices are still on the old one: "It was replaced; 1 device has to move to the new one, which it does with the next notification or when Skirl is opened there."

#### Replacing the push keys

The private push key is in the database in clear, so it is in every backup too ([What a backup holds](backup.md#what-a-backup-holds)). Whoever has a copy of the database or of a backup can send notifications to your devices as Skirl, from anywhere, for as long as their registrations last. If a copy may have got out (a lost disk, a backup somewhere it should not be, a server someone else could read), replace the pair: **Replace the push keys** on the **Push** card, then **Replace them** to confirm. Only admins can.

- Skirl makes a new pair and keeps the old one only for the devices still on it. Each device moves to the new one by itself with its next notification, or when Skirl is opened on it: it makes a new registration with the new key, and stays the same device, with its name, its history and its sign-in ([Devices](your-settings.md#devices)). Notifications keep arriving meanwhile, and a locked browser moves too.
- Once every device has moved, the old pair is deleted. Old registrations are gone from the browsers, so the leaked key reaches none of them any more. A device that is off for long moves when it is back; one that never comes back keeps the old pair until it is removed in **Settings → Devices** or the pair is replaced again.
- Replacing it again before every device moved leaves those still on the first pair with no key that reaches them: they show **Not receiving** ("made with a push key this server no longer has") and turn notifications on again when Skirl is opened there.

Then make new backups, and delete the old ones you can: they hold the old pair.

### Push services answer

Skirl opens a secure connection to each push service, with a limit of 5 seconds each: Google (Chrome, Android), Mozilla (Firefox) and Apple (Safari, iPhone, iPad). Microsoft's, which Edge on a computer uses, gives each device an address of its own, so it is not tried. The check lists each with "answers", what went wrong, or "not tried, as no device uses it".

It passes with "Every push service answers: Google, Mozilla and Apple." or, for a run nobody asked for, "The push services your devices use answer. Check again to try the others too." With no device yet it is skipped: "No device uses a push service yet. Check again to try Google, Mozilla and Apple."

When it does not pass, the title is **Push services cannot be reached**:

- one or some cannot be reached ("Mozilla (Firefox) cannot be reached: no answer within 5 seconds."): the devices that use it get no notifications;
- "No push service can be reached from this server.": no phone or desktop gets notifications.

The fix shown is to allow outgoing HTTPS (TCP port 443) from the server to the hosts that failed: `fcm.googleapis.com`, `updates.push.services.mozilla.com`, `web.push.apple.com`. What went wrong says where to look:

| Problem | Likely cause |
|---|---|
| no answer within 5 seconds | A firewall drops outgoing connections, or the server has no internet. |
| the name does not resolve | The server's DNS does not answer for that name. |
| it resolves to a private address | A DNS filter on your network answers for that name with a local address, or with another that is not on the public internet. Skirl connects only to public internet addresses: never to a private, loopback or link-local one, nor to shared space (`100.64.0.0/10`, which Tailscale and carrier-grade NAT use) or any other range in IANA's lists of special addresses, nor to such an address carried inside an IPv6 one (NAT64 or 6to4). An IPv6-only server behind NAT64 reaches the push services through the well-known prefix `64:ff9b::/96`. |
| its certificate is not trusted here | Something between the server and the internet opens secure connections (a filtering proxy), or the server lacks the usual certificates. |
| the connection was refused or dropped | A firewall refuses the connection. |
| the secure connection failed | The secure connection could not be set up for another reason. |

### Every person has a device receiving

Skirl counts every active person's devices: "3 devices receiving, 1 waiting, 0 failing." A device is receiving once it has confirmed a notification, and stays so: a laptop asleep, a browser closed, or its person signing out and in again do not change that. **Waiting** is a device that has confirmed none yet. It warns, with the title **Some people are not receiving**, when someone has no device receiving ("1 person has no device receiving.") or a device is failing. They miss notifications on their phones and desktops.

It warns too when a device asks for a fresh test, and only then: "1 device needs a test: a notification failed to reach it since it last confirmed one.", "… Skirl's code on it changed since it last confirmed a notification." or "… it has confirmed nothing for 30 days." **Send a test** beside it in the list, or wait: the next notification that arrives there confirms it by itself. A device confirmed recently never makes this check warn.

It is the **Devices** card. [The devices list](#the-devices-list) below the cards shows the same, person by person, with what to do. Send them the install link, or ask them to turn notifications on again. A device whose push registration is gone (the browser or the app was reinstalled, or its data cleared) is failing even when the same person has another device receiving: its owner removes it in **Settings → Devices**, or turns notifications on again on it ([Your settings](your-settings.md#devices)).

### Every device is tied to a sign-in

A device belongs to the sign-in it was turned on in: signing out there stops its notifications. A device tied to no sign-in is tied the first time Skirl is opened on it, signed in as its owner; until then, signing out on it does not stop its notifications (**Sign out everywhere**, a password change or disabling the person does).

It passes with "Every device is tied to the sign-in it was turned on in: signing out there stops its notifications." Otherwise it warns: "2 devices need Skirl opened once: they are not tied to a sign-in yet." [The devices list](#the-devices-list) marks them **Needs Skirl opened once**. Open Skirl on each, signed in as its owner, or remove them in **Settings → Devices**. Opening it keeps the device and its history. It is on the **Devices** card.

### Notifications are getting through

Whether the notifications Skirl sent in the last 24 hours reached the devices they were sent to. A test notification (**Send a test**) counts as any other. Whether each person has a device to send to is the check above, [Every person has a device receiving](#every-person-has-a-device-receiving).

It is the **Deliveries** card, which says one of these:

| Card | What the check found | Result |
|---|---|---|
| **Nothing to send**, "Nothing published in the last 24 hours" | "Nothing was published in the last 24 hours, so there was nothing to send. Nothing to do." | Passes: a quiet server is not a problem. |
| **None due**, "3 messages in the last 24 hours, no device subscribed" | "3 messages were published in the last 24 hours, and no notification was due: nobody subscribed to their topics has a device with notifications on." | Passes. |
| **None sent**, "2 skipped in the last 24 hours, none failed" | "No notification went out in the last 24 hours: 2 were skipped (muted, quiet hours, below a topic's minimum, or a device that is failing). Nothing failed." | Passes: people chose not to get them ([Skipped](delivery.md#skipped)). |
| **Getting through**, "12 sent, 10 received in the last 24 hours" | "In the last 24 hours 12 notifications were sent, and all were received.", or "In the last 24 hours 12 notifications were sent: 10 received, 2 not confirmed yet. None failed." | Passes. "not confirmed yet" is [Sent](delivery.md#sent); "still being sent" is [Queued](delivery.md#queued). With test notifications among them, the card says how many: "12 sent, 12 received in the last 24 hours, 2 of them tests". |
| **Notifications failing**, "2 of 12 failed in the last 24 hours" | "In the last 24 hours 2 of 12 notifications failed: 1 to Pixel 8 (ann) and 1 to Firefox on Linux (bob). The push service refused them." | Warns. |

It warns, with the title **Notifications are failing**, when a notification of the last 24 hours failed at the push service or on the way to it: Skirl gave up on it after its retries, so that device never got it ("Those devices missed these notifications."). Each device is named, with whose it is and how many failed to it, the most first; past three, the rest are counted ("and 2 to 2 other devices"). A notification that failed and then turned **received** (the device confirmed late) does not count, nor does one more than 24 hours old.

A device that is off, asleep or has its browser closed is never among them: its notifications wait at the push service and stay **sent, not confirmed** ([Sent](delivery.md#sent)). The check then says where each failed ([Failed](delivery.md#failed)):

- "The push service refused them.": it would not take them for that device, did not accept Skirl's signature, or refused a header of the push. The log says its answer, and when it gave the same one each time, the check quotes it too ("The push service said each time: …"): [push service refused](delivery.md#push-service-refused) says what the common ones mean.
- "The push service was busy or down for 3 at every try, for about 45 minutes.": nothing to do on your side.
- "This server could not reach the push service for 2.": check the server's outgoing connections ([Push services answer](#push-services-answer)); **What to do** says so.
- "It was given up: Skirl was stopped for over an hour while sending.": counted, but on its own it does not warn.

A notification Skirl stopped sending because the person may no longer read the topic is not a failure: it is left out, and the check says "1 notification was stopped because the person may no longer read the topic."

Repeats of a notification already on a device ([Repeats](delivery.md#repeats)) are neither skips nor failures, and the check says what they came to, after the rest: "373 repeats were grouped with the notification already on their device instead of alerting again: as it should be." for those not sent, and "12 of them were quiet updates: the count of a repeated message, on the notification already on the device." for those sent among the notifications counted. A quiet update that was not confirmed counts as any notification sent and not confirmed yet; one never sent counts nowhere, so a device is never shown as waiting, or the check as warning, because of repeats.

**What to do** then has **Open the failed deliveries**: **Admin → Delivery log** with **Status** set to **Failed**, and with only that device when it is one, showing what the push service answered for each: [Failed](delivery.md#failed). A device whose registration is gone fails once and is then skipped ([device failing](delivery.md#device-failing)): this check warns for a day, and [Every person has a device receiving](#every-person-has-a-device-receiving) until it is fixed.

### No admin's token is refused on a member's topic

Whether, in the last 24 hours, an admin's token or password (a script, a tool, an ntfy app) was refused on a topic that a member made and runs ([40375](errors.md#signing-in-and-access)). Such a tool sends there only once the admin chose that topic, so a member who made `docker` or `grafana` before the admin's integration first sent there does not silently receive what it sends ([Who can see a topic](topics.md#who-can-see-a-topic)).

It sits on the **Deliveries** card, which then says **Refused on a member's topic** when nothing else is wrong there. It warns, with the title **An admin's token was refused on a member's topic**, naming each topic, whose token it was and how often: "An admin's token or password was refused on a topic a member runs: docker (ann's, 12 times)." **What to do**: if the topic is meant for that tool, add the admin on the topic's **Access** tab with **Send**, or give the tool a token limited to the topic; if it is not, remove the member who made it on its **Access** tab (the topic is then the admins'), or point the tool at another topic. It counts since the server started; the server's log has a line for each refusal.

### No request was refused in the last hour

Whether Skirl's [request limit](rate-limits.md#requests) refused anyone's requests in the last hour, and whose they were: Skirl's own pages reading, changes made in Skirl's pages, a person's tokens, a person's password, or visitors who are not signed in, by address. It sits on the **Live connection** card, which then says **Requests refused** and how many when nothing else is wrong there, such as "120 in the last hour, mostly Skirl's own pages".

It warns, with the title **Requests were refused**, when a signed-in person's requests were refused, and names the most refused of each kind, so you know where to look: "Requests refused: 120 in the last hour, mostly from Skirl's own pages reading (118, the most ann's pages). Also from visitors not signed in (2, the most from 203.0.113.9)." Visitors who are not signed in, refused on their own, do not make it warn: holding them back is what the limit is for. It then says "No signed-in person's request was refused in the last hour. 25 requests were refused from visitors not signed in (25, the most from 203.0.113.9), whom the limit holds back." If that address is your own network, see [Who counts as one sender](rate-limits.md#who-counts-as-one-sender).

**What to do** depends on whose they mostly were:

- **Skirl's own pages**: reload Skirl in that person's open tabs and apps. A tab opened before Skirl was upgraded shows [New version of Skirl](inbox.md#new-version-of-skirl) and refreshes the old way, much more often during a burst of messages, until it is reloaded. If it goes on, raise **Requests in a burst, signed in** ([Rate limits](admin-settings.md#rate-limits)).
- **A token**: make the script that uses it send less often (**Admin → Tokens** shows when each token was last used), or list the machine it runs on in [Addresses without limits](rate-limits.md#addresses-without-limits). Skirl's pages still load meanwhile: their reading has an allowance of its own.
- **A password**: the same for the tool that signs in with it, or give that tool a [token](tokens.md).
- **Changes made in Skirl's pages**: something else of that person's, with their tokens or password, used up the allowance they share ([Who counts as one sender](rate-limits.md#who-counts-as-one-sender)).

It counts in memory, since Skirl started and at most the last hour: after a restart it starts from nothing. It counts only the request limit's refusals (error 42901, "too many requests"). Failed sign-ins, new topics and open subscriptions have limits of their own and answer 429 too; they are not counted here ([Rate limits](rate-limits.md)). Each refused request also has its line in the server's log, with the status 429.

## The connection checks

The setup wizard's step 3 shows these one by one; Diagnostics puts them on the **HTTPS** and **Live connection** cards. Each has a title for when it passes and one for when it does not.

### HTTPS is in use

Whether this page is on HTTPS. It passes with "This page is on HTTPS.", or, with Skirl opened at `localhost`, "Plain HTTP on this computer counts as secure; phones and other computers need HTTPS."

Otherwise the title is **Not on HTTPS**: "This page is on plain HTTP." Skirl works on your network, but phones and desktops cannot get notifications. Put Skirl behind a proxy with a certificate, or a tunnel: the [installation guide](../install.md) and the [reverse proxy guide](../reverse-proxy.md) have tested setups.

### This is the public address

Whether you opened Skirl at its public address. Otherwise the title is **Opened at another address**: "You opened Skirl at … but its public address is …", or "No public address is stored yet." Links and the QR code point somewhere else. Set the [public address](admin-settings.md#public-address), or open Skirl at it to test the way people use.

### The proxy passes the address on

Whether the server sees the same address as your browser, so the proxy passes the address on unchanged. Otherwise the title is **The proxy rewrites the address**: "The server saw the address …, not …". Browsers are refused when they turn notifications on. The page shows the line to add for the proxy it found ([Fixing the proxy from the page](#fixing-the-proxy-from-the-page)).

### The server knows you use HTTPS

On an HTTPS page, whether the server knows it: it has the certificate itself, or a trusted proxy says so. On a plain HTTP page it passes with "This page is not on HTTPS, so there is nothing to pass on."

Otherwise the title is **HTTPS is not passed on**. Sign-in cookies are weaker and browsers are refused when they turn notifications on. Two cases:

- "The proxy does not tell the server that you use HTTPS.": the proxy needs a line; the page shows it.
- "The proxy says you use HTTPS, but proxy mode is off, so the server does not believe it.": **Trust this proxy** fixes it.

### Visitor addresses are passed through

Whether the server sees each visitor's own address: "The proxy passes on visitor addresses: the server sees you as …", or "The server sees your own address."

Otherwise the title is **Visitor addresses do not get through**. Everyone looks like one visitor, so one script's bad token pauses everyone's tokens, and one person's wrong passwords pause their own sign-in wherever they are, and everyone's tokens too ([Rate limits](rate-limits.md#who-counts-as-one-sender)). Two cases:

- "The proxy sends visitor addresses (X-Forwarded-For), but the server does not trust it yet.": **Trust this proxy** fixes it.
- "Every request seems to come from …: the proxy does not pass on visitor addresses.": the proxy needs a line; the page shows it.

### Live connection gets through

Your browser opens a WebSocket connection to the server, sends a word and waits up to 5 seconds for it to come back. Otherwise the title is **Live connection is blocked by the proxy**: "The WebSocket connection did not get through." Live updates in ntfy-style clients that use WebSocket fail. The proxy must allow WebSocket upgrades: the page says how for the proxy it found.

### Messages stream without delay

Your browser opens a stream on which the server sends two test events 2 seconds apart. The first must arrive within 1.5 seconds, and the two must not arrive together. Otherwise the title is **The proxy holds messages back**, with "The test stream did not come through.", "The two test events, sent 2 seconds apart, arrived together." or "The first test event took … seconds to arrive." Messages show up late, or only on reload. The proxy must not buffer responses: the page shows the line.

### The clocks agree

The server's clock and this browser's, compared. They pass within 5 minutes of each other. Otherwise the title is **The clocks differ**: "The server's clock and this browser's differ by … minutes; either may be the wrong one." Push services reject requests signed with a wrong time. Turn on automatic time on whichever is wrong, the server or this computer.

It is on the **Push** card and in the setup wizard's step 4.

## Fixing the proxy from the page

When a connection check fails that a proxy setting fixes, the page names the proxy it found (nginx, Nginx Proxy Manager, Caddy, Traefik or Cloudflare) and shows the lines to add for exactly the checks that failed, each with **Copy**; **Show full example** shows a whole working setup. If the guess is wrong, **Show for another proxy** shows them for another one; **Another proxy** lists what any proxy must do, with examples for nginx, Caddy and Traefik. Reload the proxy, then **Check again**.

**Trust this proxy** appears when the proxy sends the right headers but Skirl does not believe them yet. It turns on [Skirl is behind a reverse proxy](admin-settings.md#skirl-is-behind-a-reverse-proxy) and adds the proxy this page came through to the [trusted proxy addresses](admin-settings.md#trusted-proxy-addresses), and only that proxy: a list that trusted every private network is narrowed to it. For a proxy on a private network it offers two choices:

- **Only** its address, such as `192.168.1.2`: for a proxy whose address stays the same, a machine of its own or a container with a fixed address. If the address changes, Skirl stops believing it: everyone seems to come from the proxy's address again, and whoever uses Skirl over HTTPS through it is signed out, until you trust it again.
- **Its network**, such as `172.18.0.0/16`: for a proxy in a container, whose address can change when it restarts while its network stays. Anything else on that network can then claim to be any visitor, so keep only the proxy there. A Docker network (an address in `172.16.0.0/12`) is offered whole, as Docker makes them; another private network as its /24.

A proxy in a container on the `172.16.0.0/12` addresses Docker uses starts on the network; any other on its own address. A proxy on this machine (`127.0.0.1`) is trusted already. For a public address it asks first, with **Trust** and the address: trust it only if it is your own proxy, such as Cloudflare. When the proxy settings were fixed when Skirl was started, the page says so instead.

**Trust only this proxy** appears on the **Live connection** card when the list trusts every private network ([Only your proxy is trusted](#only-your-proxy-is-trusted)) and this page came through a proxy Skirl believes. It offers the same two choices, keeps the rest of the list, and drops the whole private networks; whoever comes over HTTPS through another proxy in them signs in again.

The tested setups for each proxy are in the [reverse proxy guide](../reverse-proxy.md).

## The devices list

Every active person's devices: **Person**, **Device**, **Skirl build**, **Last delivered** (the last notification it confirmed) and **Status**, with the reason. A person with no device receiving also gets a line saying what their browser last reported. That browser is not a device (a device is a browser or phone with notifications on), so the line beside the heading counts it apart: "0 devices, 2 people, 2 browsers without notifications".

- **Skirl build** is the build of Skirl's code on the device, as it last told the server when it confirmed a notification; "not reported yet" until it has (code from before this was added never tells it). **Needs to open Skirl once to update** under it means that build is not the server's, or the device was sent a notification and its code never told a build (older code does not): the device gets the new code the next time Skirl is opened there ([Skirl's code on each device](phones.md#skirls-code-on-each-device)).
- **Last error**, under the status, is the newest step that failed in Skirl's code on that device, with when: "Last error, 3 h ago: Skirl's code on the device failed at setting the app badge: TypeError (…)" ([Shown, but Skirl's code on the device failed](delivery.md#shown-but-skirls-code-on-the-device-failed)).
- **Needs Skirl opened once**: tied to no sign-in yet ([Every device is tied to a sign-in](#every-device-is-tied-to-a-sign-in)).
- **History** opens the device's last confirmations, failures, changes of Skirl's code and sign-ins again, with when. A device keeps it when its person signs out and in again on it.

| Status | What it means |
|---|---|
| **Receiving** | It confirmed a notification: "Receiving, last confirmed 2 minutes ago". It stays so while the device is asleep or its browser closed ("3 notifications not confirmed yet": they arrive when it is back) and when its person signs in again. |
| **Receiving**, with a reason to test | Skirl has a reason to doubt what it last confirmed, and says which, with **Send a test**: "A notification failed to reach it since it last confirmed one", "Skirl's code on it changed since it last confirmed a notification" or "Nothing confirmed for 30 days". Only these three. |
| **Waiting for browser** | It has confirmed no notification yet: "1 message is waiting. It arrives when the browser is running.", or "Notifications are on, but none has arrived yet." |
| **Not receiving** | The push service dropped the device: "The browser's push registration is gone." It has to turn notifications on again. |
| **Not installed** | An iPhone or iPad with Skirl in a Safari tab: "iPhones only get notifications from the Home Screen app, not from a Safari tab." |
| **Blocked** | "Notifications are blocked in that browser." |
| **Off** | "Notifications are not turned on in that browser." For someone who signed in but has no device, labelled **No device yet**: "Signed in, but notifications are not on in any browser yet. A sign-in on a shared computer never gets them." |
| **Not supported** | "That browser cannot receive notifications." |
| **Needs HTTPS** | "Skirl was opened in that browser over plain HTTP; notifications need HTTPS." |
| **No sign-in yet** | The person has never signed in ("No browser yet"). |

A device that is not receiving, or has a reason to test, has **Send a test**, which then follows the test as **Check this device** does on the device itself ([Check this device](phones.md#check-this-device)): "The push service took it." (or why not), "The device confirmed it …" or that it is still waiting, up to 60 seconds, then "Skirl's code on the device reported no error." or the step that failed. The list is everyone's, so its words are about the device in each row ("that browser", "the device"), not the one you are reading it on. The result stays when the device turns receiving. A line without a device has **Copy install link**: send it to that person; it opens the steps for their phone or computer ([Phones and browsers](phones.md)).

## Recent deliveries

The last 20 messages that went to devices, each in one sentence, such as "Reached 2 of 4 devices. sam's iPhone skipped (muted), priya's Firefox waiting." "waiting" means sent and not confirmed yet. Repeats of one notification are one line, by their newest message ([Repeats](delivery.md#repeats)): first how many notifications they took and what became of them, counted as the **Deliveries** card counts them, then what each device got, then what the repeats came to: "Repeated ×375: 36 notifications to 4 devices, 35 received, 1 waiting. Reached 3 of 4 devices. sam's iPhone waiting. 1120 repeats were added to the notification already on a device instead of alerting again; 32 quiet updates carried the count." A device counts as reached when it confirmed the group's notification or one of its updates; "stopped" counts those Skirl stopped because the person may no longer read the topic. A message that was not repeated reads as any other, even in a topic that groups. What each word and reason means: [Delivery and the delivery log](delivery.md). Test notifications are not messages, so they are not listed: the **Deliveries** card counts them and says how many ("2 of them tests"), and **Admin → Delivery log** lists them.

## The setup wizard

The wizard at `/setup` gets a new Skirl running in five steps; each tests itself and says what to fix. While nobody has an account, anyone who opens Skirl gets step 1. After that it is for admins: a member who opens it goes to the inbox.

The top says **Setup · step** *n* **of 5**; **Finish later** goes to the inbox, where admins see "Setup is not finished: the connection test and a test notification are still to do." with **Continue setup** and **Dismiss**. A step already done can be opened again from the list of steps. **Run setup again** under **Address and proxy** on Diagnostics opens the wizard at step 2. Skirl remembers when setup was finished and which checks you went on without: once it is, `/setup` opens at step 5, the test notification and the phone link, and the list shows every step done, with what was chosen (the account, the address, "Every check passed" or the checks you went on without, and "Setup finished today" or on which day), and **Close** in place of **Finish later**. Step 5 then offers **Connect a system** and finishes nothing again.

### Step 1: Admin account

The first admin: **Username** (lower case letters, digits, `_`, `.` and `-`), **Display name**, a **Password** of at least 8 characters, and the **Setup token**. **Create admin account** makes the account and signs you in. Everyone else is added later in **Admin → People** ([People and roles](people.md)).

The setup token proves you run this server: without it, whoever reached a new Skirl first, from anywhere, could make themselves its admin. Skirl makes one when it starts and prints it in its log, on one line with `setup_token=`; it keeps only a scrambled copy (a hash), so nobody can read it back, Skirl included. Until the admin exists, every start makes a new one and prints it, and only the newest works: use the last line. In Docker, the container named `skirl`:

```sh
docker logs skirl 2>&1 | grep setup_token | tail -n 1
```

With systemd:

```sh
sudo journalctl -u skirl -o cat | grep setup_token | tail -n 1
```

A wrong one gets "That is not the setup token. Copy it again from the log." and counts as a failed sign-in, as a bad token does ([Bad tokens](rate-limits.md#bad-tokens)). When `SKIRL_SETUP_TOKEN` is set, that value is the setup token instead, and nothing is printed ([SKIRL_SETUP_TOKEN](configuration.md#skirl_setup_token)).

Lost it, or the container was made again and its old log is gone? Restart Skirl and take the new line from its log, or make the admin on the server itself instead, as [Before the first admin exists](../install.md#before-the-first-admin-exists) shows.

Once anyone has an account, this step is closed for good: the token is forgotten, and even if every account were deleted later, the wizard would not make an admin again; only the skirl command line on the server could.

### Step 2: Public address

The address phones and browsers use to reach Skirl, filled in with the address you opened the wizard at. **Use this address** saves it ([Public address](admin-settings.md#public-address)). If you confirm another address than the one this browser is on, the step warns that the connection test checks the address this browser uses: open the wizard at the other address to test that one. A public address fixed when Skirl was started is shown with where it was set, and **Continue**.

### Step 3: Connection test

The [connection checks](#the-connection-checks), run from this browser, with the way they took ("browser → nginx → server"). Failing checks show their fix ([Fixing the proxy from the page](#fixing-the-proxy-from-the-page)) and **Check again**, which runs them again. **Continue without it** goes on and remembers which checks you skipped; **Continue** when every check passes.

### Step 4: Push keys

Nothing to paste: Skirl made its push keys itself. The step shows [Push keys are in place](#push-keys-are-in-place), [Push services answer](#push-services-answer) and [The clocks agree](#the-clocks-agree), and warns when the page is on plain HTTP. **Check again** runs the server checks again; **Continue** goes on either way.

### Step 5: Test notification

Turn notifications on in this browser and watch the test arrive. **On your phone**: scan the QR code, or open the link with **Copy link**, on the phone: it shows that phone's steps ([Phones and browsers](phones.md)). The QR code is made from the public address, so until one is saved there is none: the step says so, and **Go to step 2, Public address** goes back to set it. **Your devices** fills in as each device turns notifications on, and shows it receiving when its test arrives.

**Connect your first system** and **Finish setup** both finish setup; the first goes on to **Connect a system** ([Connecting your systems](connecting.md)).
