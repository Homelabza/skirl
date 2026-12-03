# Admin settings

**Admin → Settings** lists the server's settings in sections, each with what it is set to now. A section opens as a page of its own with one **Save** at the foot, off until something on the page is changed and off again once it is saved; what you save applies at once, without a restart. Only admins see these pages.

Each setting below says what it does, what it is when nobody has changed it, what it may be set to, and what happens to things that are already there when you change it.

## Settings fixed when Skirl was started

Four settings can also be given when Skirl starts, as a command-line flag or an environment variable. One given that way wins over what is saved here, and its page shows it as fixed: what it is set to, as text with no field, tick box or **Save** for it, and where it was given, for example "Set on the command line (--base-url); change it there and restart Skirl." or "Set with SKIRL_BASE_URL in Skirl's environment (a .env file, or the container's or service's settings); change it there and restart Skirl."

| Setting | Flag | Environment variable |
|---|---|---|
| [Public address](#public-address) | `--base-url` | `SKIRL_BASE_URL` |
| [Skirl is behind a reverse proxy](#skirl-is-behind-a-reverse-proxy) | `--behind-proxy` | `SKIRL_BEHIND_PROXY` |
| [Trusted proxy addresses](#trusted-proxy-addresses) | `--trusted-proxies` | `SKIRL_TRUSTED_PROXIES` |
| [Rate limits](#rate-limits), turned off (all but failed sign-ins) | `--no-rate-limit` | `SKIRL_NO_RATE_LIMIT` |

A fixed setting cannot be saved here. What was saved before stays in the database and applies again once Skirl is started without the flag or variable. Every other setting on these pages is changed here only. All the flags and variables: [Configuration variables](configuration.md).

## New topics and people

What new topics and new people get unless told otherwise: how long they keep messages, who may use them without signing in, whether they group repeats, and whether new people may create topics. **Save** says "Saved. Applies from now on.": nothing that exists already changes.

### Keep messages

How many days a new topic keeps its messages. **30** unless changed; 1 to 3650.

It applies to every topic made from now on: by sending to a new name, from **Topics** or **Connect a system**, and from **Admin → Topics → New topic** when its **Keep messages** is left empty. Topics that exist keep their own number; change one on that topic's **Settings** tab ([How long messages are kept](topics.md#how-long-messages-are-kept)).

Raise it when people look back further than a month; lower it to keep the database small.

### Without signing in

Who may read and send on a new topic without signing in: **Private** unless changed, or **Anyone can read**, **Anyone can send**, **Public** ([Who can see a topic](topics.md#who-can-see-a-topic)).

It applies to topics made from now on, as above; topics that exist keep theirs. Leave it on **Private** unless nearly every topic you make should be open: anyone who knows an open topic's address can use it.

### Group repeats

Whether a new topic groups repeats: a message with the title (or, without one, the text) and priority of one the same sender sent there just before joins its notification, which counts it, instead of alerting again ([Grouping repeats](topics.md#grouping-repeats)). On unless changed.

It applies to topics made from now on, as above. Topics that exist keep what they have (one made before Skirl had this setting groups repeats, with a quiet time of 15 minutes); change one on that topic's **Settings** tab.

### Quiet time

How long after the last repeat a new topic's group stays open: a repeat later than that alerts again, with a count of its own. **15** minutes unless changed; 5 to 60. Greyed out while **Group repeats** is off.

Shorter suits a topic where a problem can recover and come back within minutes, such as a monitor going down again: within the quiet time that second "Down" joins the first and does not ring. Longer suits one sender that repeats itself for a long time, such as a scanner reporting each file it finds. A group also ends 4 hours after it began, however short the gaps.

### New people may create topics

Whether **May create topics** starts ticked when you add a person in **Admin → People**, and whether a person added with [user add](commands.md#user-add), the command on the server, may create topics (its `--can-create-topics=true` or `=false` decides instead). On unless changed.

People who already have an account keep what they have; change it for one person in their panel ([Editing a person](people.md#editing-a-person)). Admins may always create topics.

## Attachments

Files sent with messages, kept in Skirl's data directory. The sizes are in MB and GB (1 GB is 1024 MB); a part of one, such as 0.5, is fine. **Save** says "Saved. In force now." How sending a file works: [Attachments](message-features.md#attachments).

### Largest file

The biggest file one message may carry. **15 MB** unless changed; any size above 0.

A bigger upload is refused with 413 "attachment too large, or bandwidth limit reached" (the app says "The file is too large, or the server has no room for it now."). Files already stored stay, even ones bigger than a new, lower limit.

A reverse proxy may have a limit of its own. nginx refuses every upload over 1 MB unless told otherwise: its example sets `client_max_body_size 0;`, so that this limit decides ([nginx](../reverse-proxy.md#nginx)). Caddy and Traefik as set up there have none.

### Files per sender

How much one sender may keep at a time: one person signed in (all their tokens together), or one address signed out. **100 MB** unless changed; any size above 0.

Only files that have not expired count. A sender at the limit is refused, with the same 413, until enough of their files expire. Lowering it removes nothing. The files of a person who was deleted stay until they expire and count towards nobody's limit, only towards **All files on the server** ([Deleting a person](people.md#deleting-a-person)).

### All files on the server

The most all files together may take. **5 GB** unless changed; any size above 0.

When it is full, every upload is refused, with the same 413, until old files expire. Lowering it removes nothing. Keep it below the free space on the data directory's disk.

### Downloads per reader per day

How much one address may download a day, counted from midnight UTC. **500 MB** unless changed; any size above 0.

It counts every download from an address, signed in or not, pictures shown in messages included: a file of a topic anyone may read is opened without signing in, so every file is counted by the address it goes to. A part of a file (a download that resumes, a video that skips ahead) counts as the bytes it carries; a request for several parts at once gets the whole file, counted whole. At the limit Skirl answers 429 "daily bandwidth reached" (the app says "You have downloaded as much as a day allows. Try again tomorrow.") until midnight UTC. Behind a proxy Skirl does not trust, every reader seems to come from the proxy's address and they share one day's allowance: [Skirl is behind a reverse proxy](#skirl-is-behind-a-reverse-proxy).

### Keep files for

How long a file is kept after it was sent, in hours. **168** (7 days) unless changed; 1 to 87600 whole hours (3650 days). A time such as `7 days` or `36 hours` is taken too, and the field's note says the hours back as days and hours ("7 days."). A file is never kept longer than its topic keeps the message.

A file's end is fixed when it is sent, so a new number applies to files sent from now on. When a file's time is up it is removed; the message stays and shows "No longer kept" where the file was.

## Scheduled delivery

### Longest delay

How far ahead a message may be sent for later, in hours. **72** (3 days, as ntfy allows) unless changed; 1 to 720 whole hours (30 days), or a time such as `3 days`. **Save** says "Saved. In force now."

A message asked for later than this is refused (the app says "That is too far ahead for this server."). Messages already waiting keep their time when you lower it. The earliest is always 10 seconds from now. How to send for later: [Scheduled delivery](message-features.md#scheduled-delivery).

## Pictures from other sites

### Load pictures from other sites

Whether readers' browsers load the icons and pictures a publisher links to on other sites. Off unless changed.

- Off: a publisher's icon from another site is not shown (the opened message has a **Publisher icon** link instead), and a picture or Markdown image from another site is a link to open.
- On: the reader's browser loads them over HTTPS (never plain HTTP). Skirl itself never fetches them, but the site a picture names sees each reader's address and when they looked. That site can be on the reader's own network: a publisher may name a device at the reader's home or office, and every reader's browser asks it for the picture from inside that network. It can only ask for a picture, without the reader's cookies, and never sees the answer, but a device that acts on any request it gets would act on that one.
- Never, with the setting on or off: a picture at this Skirl's own address, or at an address that carries a password or token (`https://name:password@…`, or `auth=`, `authorization=` or `access_token=` in it). The app leaves those as links. Skirl also answers no picture pointed at its topic addresses under any of its names ([40085](errors.md#signing-in-and-access)), so a message cannot sign its readers in, make their browsers fail sign-ins until they are locked out, or send, clear or delete anything.

Files sent to Skirl itself always show. **Save** says "Saved. Pages show it from their next load.": a page already open keeps what it had until it is reloaded.

## Sign-in

How long a browser may go unused before Skirl asks for the password again. **The installed app never locks**: Skirl on a phone's Home Screen, or installed as an app on Android or a computer, stays signed in until the person signs out, changes their password, or you end the session or disable them. Tokens never lock.

### Lock after

How long a session in a browser tab may go without use before Skirl locks it: **Never**, **15 minutes**, **1 hour**, **8 hours**, **1 day** or **7 days**. **Never** unless changed, so nobody's sign-in changes until you choose. It is the longest anyone may have: each person may choose a shorter time in their own settings ([Lock after](your-settings.md#lock-after)).

A lock is not a sign-out. The person sees the sign-in screen and enters only their password; their browser keeps getting notifications meanwhile, and afterwards they are back where they were. Use is a click, a key or a touch in Skirl, or opening it; a tab left open, and Skirl keeping its pages up to date, do not count. The server keeps the time: a locked session is refused everything, and its open live updates stop, so nothing new arrives on a screen left alone. **Save** applies at once: a tab unused for longer than the new time locks then and shows the sign-in screen.

What no setting changes:

- A sign-in in a browser tab ends for good 30 days after it was made, however much it is used, and with it that browser's notifications. That is NIST's advice for a password alone (SP 800-63B-4: reauthenticate at least every 30 days); it then takes one sign-in.
- **This is a shared computer**, ticked on the sign-in screen, locks after 15 minutes whatever is chosen here, ends when the browser closes (or 15 minutes after it was last seen, or after 8 hours), and gets no notifications.
- Each person's sessions, with where each was made, are listed on their panel in **Admin → People**, where you can end one ([Editing a person](people.md#editing-a-person)).

## HTTPS only

Whether browsers are told to open Skirl at its name only over HTTPS (HTTP Strict Transport Security, HSTS). Then a browser that has been to Skirl over HTTPS goes on using HTTPS even when someone types `http://` or follows an old link, so nobody on the network on the way (a café's Wi-Fi, say) can show it a plain-HTTP copy of Skirl and read what is typed there.

### Browsers use only HTTPS

The tick box **Browsers use only HTTPS for** and this page's name, such as `notify.example.com`. Off unless changed, on every server, upgraded ones included.

- It can be turned on only from a page that Skirl sees over HTTPS: open Skirl at its `https://` address. Behind a proxy, Skirl must believe it ([Skirl is behind a reverse proxy](#skirl-is-behind-a-reverse-proxy)); otherwise the page says "To turn this on, open Skirl at its https:// address." and the box cannot be ticked ([40088](errors.md#settings-and-setup)). Turning it on there is how you confirm that HTTPS works.
- It is never for an IP address, which browsers do not keep it for, nor for a name only this computer or your own network knows: `localhost`, a name without a dot, or one ending in `.local`, `.lan`, `.home`, `.home.arpa`, `.internal`, `.intranet`, `.corp`, `.private` or `.localdomain` ([40089](errors.md#settings-and-setup)). No public certificate authority issues certificates for those names, so HTTPS there rests on a certificate of your own, and with HSTS a phone or computer that does not trust it could not open Skirl at all: browsers let nobody click through a certificate warning at such a name. It would also stop every other program at that name on plain HTTP (a router's page, another service on another port). If every device trusts your certificate and you want it there anyway, your proxy can send the header ([HSTS and port 80](../reverse-proxy.md#hsts-and-port-80)).
- On, every answer over HTTPS at that name says `Strict-Transport-Security: max-age=31536000`: each browser keeps it for a year from its last visit. It is for that one name only, never `includeSubDomains`, so other names under the same domain are not affected, and never `preload`. Answers over plain HTTP never carry it. **Save** says "Saved. Every answer over HTTPS says so from now on."

Before you turn it on: HTTPS must work at this name with a certificate every phone and computer trusts (Let's Encrypt's, or Caddy's or Traefik's own), and nothing else at this name may need plain HTTP, on any port: a browser that kept it turns `http://notify.example.com:8080` into `https://notify.example.com:8080` too.

To undo it, untick the box and **Save** while HTTPS still works at that name ("Saved. Each browser that kept it forgets it at its next visit over HTTPS."). For a year after that, every answer over HTTPS there says `max-age=0`, which makes each browser that visits forget it, and the page says until when. A browser that does not visit over HTTPS keeps it until its year is up, unless its owner clears it:

- Chrome and Edge: open `chrome://net-internals/#hsts` (`edge://net-internals/#hsts`), and under **Delete domain security policies** enter the name and press **Delete**.
- Firefox: in the history (Ctrl+H, or Cmd+Shift+H on a Mac), right-click a page of the name and choose **Forget About This Site**.
- Safari: **Settings → Privacy → Manage Website Data**, remove the name. On an iPhone or iPad: **Settings → Apps → Safari → Advanced → Website Data**.

Ticking it on another name moves it there: the first name's browsers keep it until their year is up.

## Rate limits

How many requests, open subscriptions, new topics and failed sign-ins each sender is allowed. What each one means, with examples: [Rate limits](rate-limits.md). **Save** says "Saved. In force now."

When you save, every sender's allowance starts full under the new numbers; subscriptions already open stay open and count against the new limits, and failed sign-ins already counted still count.

A number is a whole number, 0 or more. A time is written as people write it, such as 500 ms, 5 seconds, 10 minutes, 2 hours or 1 hour 30 minutes, and the page shows it that way; the short forms `5s`, `500ms` and `1h30m` are taken too. A time the page cannot read is marked, and **Save** waits until it is corrected. In any of them, 0 turns that limit off.

### When Skirl was started with them off

Started with `--no-rate-limit` (or `SKIRL_NO_RATE_LIMIT=true`), the list says **Off (--no-rate-limit)**, or **Off (SKIRL_NO_RATE_LIMIT)**, and the page is fixed: it shows the numbers saved here as text, with no field and no **Save**. It says "Rate limits are off. They were turned off when Skirl was started, so nothing limits requests, subscriptions or new topics. Failed sign-ins are still limited." and where that was set, such as "Set on the command line (--no-rate-limit); change it there and restart Skirl." Each group says whether it is in force now: only **Sign-in attempts** is.

To change the limits, start Skirl without that flag or variable: the numbers saved here apply again, and the page has its fields back. What turning them off does: [Turning rate limits off](rate-limits.md#turning-rate-limits-off).

### Requests in a burst, signed out

How many requests one address may make at once without signing in. **60** unless changed. [Requests](rate-limits.md#requests).

### One more request every, signed out

How fast that allowance fills up again: one request back every **5 seconds** unless changed. [Requests](rate-limits.md#requests).

### Open subscriptions, signed out

How many streams one address may hold open without signing in. **30** unless changed. [Subscriptions](rate-limits.md#subscriptions).

### Requests in a burst, signed in

How many requests one person may make at once. **600** unless changed. A person has this twice: once for what Skirl's pages read in all their browsers and tabs together, and once for everything else they do, sending, every change and every token or password, all their scripts and tools together. So a busy script of theirs never stops Skirl's pages from loading, and their open pages never hold up their scripts ([Who counts as one sender](rate-limits.md#who-counts-as-one-sender)). [Requests](rate-limits.md#requests).

### One more request every, signed in

One request back every **500 ms** unless changed, for each of the two. [Requests](rate-limits.md#requests).

### Open subscriptions, signed in

How many streams one person may hold open. **300** unless changed. [Subscriptions](rate-limits.md#subscriptions).

### New topics in a burst

How many topics one person may make at once. **100** unless changed. [New topics](rate-limits.md#new-topics).

### One more new topic every

One new topic back every **1 minute** unless changed. [New topics](rate-limits.md#new-topics).

### Failed sign-ins before a pause

How many bad tokens one address may send before its tokens are paused, and how many wrong passwords one user name may get from one address before that name's password is paused there. **10** unless changed. Bad tokens never pause a password, and one person's wrong passwords never pause another's: [Failed sign-ins](rate-limits.md#failed-sign-ins).

### Failed sign-ins counted over

How long a pause lasts, counted from the first failure of its count. **10 minutes** unless changed. [Failed sign-ins](rate-limits.md#failed-sign-ins).

### Addresses without limits

Addresses and CIDRs, separated by commas, that no rate limit applies to except failed sign-ins. Empty unless changed. [Addresses without limits](rate-limits.md#addresses-without-limits).

## The public address and the proxy

These three are on **Admin → Diagnostics**, under **Address and proxy**, next to the checks that show whether people can reach Skirl; **Admin → Settings → The public address and the proxy** goes there. The setup wizard sets them too, and **Run setup again** opens it at the address: [The setup wizard](diagnostics.md#the-setup-wizard). After you save one, the server checks run again.

### Public address

The address people use to reach Skirl, such as `https://notify.example.com`. None unless set; the setup wizard suggests the address your browser opened it at.

Skirl uses it in each sender's steps under **Connect a system** and **Send to this topic**, in the links to files that scripts and ntfy's apps get with messages (old messages too), and in the phone install link and QR code. Without one, the steps and file links use the address the page or request came to, and there is no QR code.

Write `https://` and the host name, with a port only if it is not the usual one, and no path (`http://` is taken too, for a server used only on your own network). **Save address**. Anything else is refused: "the public address must be http:// or https:// with a host, and no path, user info or query".

### Skirl is behind a reverse proxy

The tick box **Skirl is behind a reverse proxy: believe its forwarded headers**. Off unless changed.

On, Skirl believes the headers a proxy adds (X-Forwarded-For, X-Forwarded-Proto and X-Forwarded-Host), but only on connections that come from a [trusted proxy address](#trusted-proxy-addresses). Then:

- each visitor's own address counts for [rate limits](rate-limits.md), failed sign-ins and download allowances, instead of the proxy's for everyone;
- Skirl knows the visitor uses HTTPS, so sign-in cookies are secure and browsers may turn notifications on.

Turn it on when Skirl sits behind nginx, Caddy, Traefik, a Cloudflare Tunnel or any other proxy: the setup wizard's **Trust this proxy** does it for you. Leave it off when people reach Skirl directly. **Save proxy settings** says "Saved; it applies to the next request."

#### Turning it off signs people out

Over HTTPS through a trusted proxy, the sign-in cookie is a secure one with another name. Turn proxy mode off, or stop trusting the proxy's address, and Skirl no longer sees HTTPS there, looks for the other cookie, and does not find it: everyone who uses Skirl over HTTPS through the proxy is signed out, on every browser and phone, and has to sign in again. Only the browser you save in stays signed in. Turning it on, or trusting more addresses, signs nobody out.

So **Save proxy settings** asks first when the change turns proxy mode off or leaves an address no longer trusted. It says how many people are signed in now, such as "2 people are signed in now. Turning proxy mode off signs out everyone who uses Skirl over HTTPS through the proxy: they will have to sign in again, on every browser and phone. This browser stays signed in." **Sign them out and save** saves; **Cancel** leaves the settings as they were. Skirl cannot tell which of them came through the proxy, so the number is everyone signed in, you included.

### Trusted proxy addresses

The proxies whose headers Skirl believes, one address or CIDR per line, at most 64. Unless changed: this computer only (`127.0.0.0/8` and `::1`), so a proxy on the same machine works at once; the setup wizard's **Trust this proxy** adds a proxy elsewhere, as its address or its network ([Fixing the proxy from the page](diagnostics.md#fixing-the-proxy-from-the-page)). It matters only while [Skirl is behind a reverse proxy](#skirl-is-behind-a-reverse-proxy) is on.

List your proxy, not every private network (`10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`). With every private network trusted, any machine on your network or container on the proxy's Docker network can claim to be any visitor, and Diagnostics warns about it until the list is narrowed ([Only your proxy is trusted](diagnostics.md#only-your-proxy-is-trusted)).

A visitor who sends the headers themselves cannot choose the address they are counted as: the headers are believed only when the connection comes from one of these addresses. (Their failed sign-ins are kept apart by what they wrote, so they lock nobody else out, and still count against their own connection's address, so they get no more password guesses: [Behind a proxy Skirl does not trust](rate-limits.md#behind-a-proxy-skirl-does-not-trust).) Anything at a trusted address can claim to be any visitor, so trusting a public address needs a second step: the page says "… is a public address. Trust it only if it is your own proxy. Save again to confirm." and **Trust it and save** confirms. Trust a public address only for your own proxy, such as Cloudflare's. Taking an address off the list signs out everyone who comes through it over HTTPS, so that asks first too ([Turning it off signs people out](#turning-it-off-signs-people-out)).
