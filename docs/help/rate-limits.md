# Rate limits

Rate limits stop one sender from flooding Skirl. They are generous: a script or tool that sends now and then never meets them. Each sender has an allowance that fills up again by itself; a sender who uses it up gets the answer 429, with how many seconds to wait.

The numbers in force, and where to change them, are in **Admin → Settings → Rate limits**: [Admin settings](admin-settings.md#rate-limits). This page explains what they mean.

## Who counts as one sender

- **Signed out**: one address. An IPv4 address counts on its own; an IPv6 address counts with its whole /64 network, as one home or server usually has.
- **Signed in**: one person, whether with a password, a token or a browser session. A person has two allowances of requests, of the same size:
  - **Skirl's pages reading**: what a browser signed in to Skirl asks for only to show it (opening a page, the lists refreshing by themselves, the live connection), in all of that person's browsers, tabs and installed apps together.
  - **Everything else the person does**: sending messages, every change made in Skirl's pages (marking read, a new token, a setting), and every request made with a token or a password, all of that person's scripts and tools together.

So a script sending with your own token, however fast, never stops Skirl's pages from loading for you, and your open tabs refreshing never hold your scripts back. Nobody gets more from it: a request with a token or a password never counts as a page reading, a browser's or not, and signing in on more browsers, or opening more tabs, adds no allowance. Open subscriptions and new topics are counted once per person, as before ([Subscriptions](#subscriptions)).

Behind a reverse proxy Skirl trusts, a visitor's address is the one the proxy passes on. Skirl believes it only from the addresses in [Trusted proxy addresses](admin-settings.md#trusted-proxy-addresses), this machine alone unless an admin adds the proxy, so nobody else can choose the address they are counted as, and so get round these limits. If the list holds every private network, **Admin → Diagnostics** warns ([Only your proxy is trusted](diagnostics.md#only-your-proxy-is-trusted)).

Behind a reverse proxy that Skirl does not trust (proxy mode off, which it is until the setup wizard's proxy step, or the proxy not on the trusted list), every visitor seems to come from the proxy's address, and everyone signed out shares one allowance of requests: a stranger sending a lot makes signed-out requests from everyone behind the proxy wait, the sign-in page's included. Failed sign-ins are kept apart even then ([Behind a proxy Skirl does not trust](#behind-a-proxy-skirl-does-not-trust)). The setup wizard's connection test finds this state ([Visitor addresses are passed through](diagnostics.md#visitor-addresses-are-passed-through)); the fix is [Skirl is behind a reverse proxy](admin-settings.md#skirl-is-behind-a-reverse-proxy).

## Requests

Every request counts once: sending a message, reading a topic, opening a stream, and everything Skirl's own pages do in a browser. The health check and downloading a file do not ([downloads have a daily allowance](admin-settings.md#downloads-per-reader-per-day)). A request with a wrong password or token counts against its address, as a signed-out one does, so wrong credentials are no way round this limit.

When a notification arrives, the phone or browser tells Skirl so, signed out, from its own address ([Received](delivery.md#received)). That confirmation is not counted when it is for a notification Skirl sent and has not heard about yet, nor is the first report of a step that failed on one: four phones behind one router, or one phone during a burst of ten messages a second, never have their confirmations refused, and they leave the address's allowance to everyone else there. Each notification carries its own one-time code, so this gives nobody else anything: a confirmation sent again, or with a made-up code, counts as any signed-out request.

A sender has a burst: that many requests may come at once. After that, one more comes back every so often. Say the burst is 60 and one comes back every 5 seconds:

- a script that sends 60 messages in a loop gets them all through at once;
- the 61st, straight after, is refused with "Retry-After: 5";
- from then on it may send one every 5 seconds, 12 a minute;
- after 5 minutes without a request (60 × 5 seconds) it has its whole burst of 60 again.

The same with a burst of 600 and one back every 500 ms: 600 at once, then two a second, full again after 5 minutes. A person signed in has the **signed in** numbers for each of their two allowances, Skirl's pages reading and everything else they do ([Who counts as one sender](#who-counts-as-one-sender)); everyone else has the **signed out** ones.

What the refused request gets back:

```text
HTTP/1.1 429 Too Many Requests
Retry-After: 5

{"code":42901,"http":429,"error":"limit reached: too many requests"}
```

Skirl's own pages never show this refusal: they wait it out by themselves ([When Skirl's pages meet the limit](#when-skirls-pages-meet-the-limit)).

## Subscriptions

A subscription is a stream that stays open to wait for messages: a phone app listening to a topic, an ntfy client's subscribe command, a script reading a topic's stream, and each open Skirl tab, which keeps one stream for live updates. One stream counts once, however many topics it listens to.

The limit is how many may be open at the same time: per address signed out, per person signed in. One more is refused with 429 "limit reached: too many active subscriptions", without a Retry-After: a new one works as soon as another one closes.

## New topics

Only people signed in may make topics, and how many they may make has a burst and a refill like requests: say 100 at once, then one more every minute. It counts topics made by sending to a new name, from **Topics** and **Connect a system**, and from **Admin → Topics**.

One more is refused with 429 "limit reached: too many new topics, please wait" and a Retry-After; Skirl's pages say "Too many new topics. Try again in …".

## Failed sign-ins

A failed sign-in is any wrong password or bad token, wherever it is sent:

- a wrong password on the sign-in page, or as the current password under **Settings → Password**;
- a wrong user name or password from a script or app;
- a token that is unknown, revoked, expired, or belongs to a disabled person;
- a wrong [setup token](configuration.md#skirl_setup_token) in the setup wizard, which counts as a bad token.

Bad tokens and wrong passwords are counted apart, so one bad script does not lock everyone out. Say the limit is 10 counted over 10 minutes. Each count's 10 minutes start at its first failure, and once a count reaches 10, what it counts is refused, the right ones too, until its 10 minutes are up.

Each try is counted the moment it arrives, before its password or token is looked at, and taken back only if it was right. So sending many at the same moment gets no more of them checked than the limit: of 40 guesses sent at once, 10 are checked and 30 are refused.

### Bad tokens

Counted per address. After 10 bad tokens from an address, every token from that address is refused, a right one too. Passwords from that address still work, so people there can still sign in. Behind a proxy Skirl does not trust, the address is the one the proxy names ([below](#behind-a-proxy-skirl-does-not-trust)).

### Wrong passwords

Counted per address and user name. After 10 wrong passwords for one user name from an address, that user name's password is refused from that address. Everyone else there still signs in with their own password, and the same person can still sign in from another address.

Two more things count:

- A wrong password counts toward the address's tokens as well: after 10 wrong passwords from an address, its tokens are refused too. ntfy does the same.
- An address with 100 failures in those 10 minutes (ten times the limit), wrong passwords for any user names and its bad tokens together, has every password refused too, so it cannot try a few passwords on every name there is. Its bad tokens alone never get there: they stop counting at 10.

### Wrong passwords for one account

The counts above are per address. Someone with many addresses (an IPv6 network holds millions) could try a few passwords from each, so wrong passwords are counted for each account too, from every address together, so that all of them together get about what one address may try alone. This count never locks the account; it slows down only the places the account has not signed in from:

- Each account has an allowance of 20 wrong passwords (twice the limit), which fills up again by itself at the limit per window: one a minute with 10 over 10 minutes. Every password for the account takes one before it is checked; a right one gives it back.
- One address alone, a stranger's or your own forgotten script, never uses it up: its own limit stops it at 10 first, window after window.
- Once it is used up, a password from a place the account has not signed in from waits until one is back, at most a minute with the defaults, and shares what comes back with whoever else is trying. The answer is 429 with how long to wait; Skirl's sign-in page says "Too many wrong passwords for this account, from many places. Try again in …, or sign in where you signed in before."
- Places where the account signed in with its right password in the last 30 days are not held back at all: your phone and computer go on signing in as usual, however many wrong passwords come from elsewhere and for however long. A place is an address as Skirl counts senders: an IPv4 address, or an IPv6 /64. Your right passwords give back only their own share, so they never hand a stranger more guesses.

Made-up user names are counted like real ones, so the slowdown never tells anyone which names exist. A flood of them cannot fill Skirl's memory either: the counts are kept in a table of fixed size, and a flood big enough to fill it slows every account for new places for a while, still locking nobody out of the places they use.

An app that signs in with a password from an address that keeps changing (a phone on mobile data) can be slowed while someone guesses at the account; give it a [token](tokens.md) instead, which this count never touches. The places are kept while Skirl runs: after a restart, each is learnt again at its first right password.

### Behind a proxy Skirl does not trust

While proxy mode is off, or the proxy is not on the trusted list, Skirl does not believe the address the proxy passes on (X-Forwarded-For), so it does not count requests by it. Counting failed sign-ins only by the proxy's address would let one stranger lock everyone out: ten bad tokens would refuse every token, and ten wrong passwords for the admin the admin's right one. So failed sign-ins are counted by the address the proxy names as well:

- **Bad tokens** refuse only the visitor the proxy named, after 10. Everyone else's tokens go on working. A token cannot be guessed, so nothing more is needed.
- **Wrong passwords** count for the visitor the proxy named, with the limits above, and for the proxy's address, as before. When the proxy's address has reached a limit (10 wrong passwords for one user name, or 100 failures in all), a password is still checked from anyone who signed in with a right password or token from where they are in the last 30 days; someone who never did waits until the 10 minutes are up.
- A visitor who connects to Skirl directly and writes the header themselves, a new address every time, gets no more password guesses than one address: they all count against their own connection's address too.

What this state allows, then: a stranger behind the proxy cannot lock out your tokens, nor the admin where they signed in before; but they can keep someone who never signed in from where they are waiting for ten minutes at a time, and slow everyone's signed-out requests. Trusting the proxy ends all of it: each visitor is counted on their own.

### What a refused sign-in gets

The answer is the same for both, with how many seconds are left:

```text
HTTP/1.1 429 Too Many Requests
Retry-After: 600

{"code":42909,"http":429,"error":"limit reached: too many auth failures"}
```

Skirl's sign-in page says "Too many failed attempts from this address. Try again in 10 minutes." Browsers that are already signed in keep working; a request with no password or token at all is never a failure.

The usual cause is a forgotten script with an old token that retries every minute: within ten minutes every token sent from that machine is refused, and from anything else behind the same router. Signing in with a password still works. Find the script (its own log shows the 401 answers before the 429 ones), and give it a new token or stop it.

This limit applies to every address, those [without limits](#addresses-without-limits) too, and even when the other limits were [turned off](#turning-rate-limits-off). Set **Failed sign-ins before a pause** to 0 to turn it off, for tokens and passwords alike.

## Addresses without limits

Addresses and CIDRs listed in **Addresses without limits** meet no limit on requests, subscriptions or new topics. Failed sign-ins still count. List a machine of your own that sends a lot, such as a monitoring host. The address is the one Skirl sees: behind a proxy, the visitor's own address only when the proxy is trusted.

## Changing the limits

**Admin → Settings → Rate limits** holds every limit. Each is listed, with its starting value and what saving a change does to senders already counted, in [Admin settings](admin-settings.md#rate-limits).

## Turning rate limits off

Started with `--no-rate-limit` (or `SKIRL_NO_RATE_LIMIT=true` in its environment), Skirl applies no limit to requests, subscriptions or new topics, for anyone; only the failed sign-in limit stays. The server says so in its log when it starts:

```text
rate limits are off (--no-rate-limit); only the failed-login limit applies
```

**Admin → Settings** then shows **Rate limits** as **Off (--no-rate-limit)**, and its page shows the saved limits as text, with no field and no **Save**, says "Rate limits are off." and where it was set, and marks **Sign-in attempts** as the one group in force ([When Skirl was started with them off](admin-settings.md#when-skirl-was-started-with-them-off)). Start Skirl without it to use the limits again: the values saved before apply, and the page has its fields back. Use it only on a server nobody else can reach, or for a test.

## When Skirl's pages meet the limit

What Skirl's pages ask for only to show it counts against the allowance for [Skirl's pages reading](#who-counts-as-one-sender), shared by every tab you have open and the installed app on each device; what you change in them counts with everything else you do. They keep well inside it by themselves, however many messages arrive:

- The messages themselves arrive one by one as they are sent, and show at once. Everything else a page shows (counts, devices, deliveries, Overview's figures) is asked for again after a change, at most once every 2 to 3 seconds per list while changes keep coming, and once more after the last, so a page is never more than a few seconds behind. A list a page uses only for a count beside a link (the **Admin** count, the notifications card) is asked for every 10 to 30 seconds, and a tab in the background asks for nothing until it is shown again.
- If an allowance is used up anyway (a tab opened before an upgrade, still refreshing the old way until it is reloaded; or, for what you change, a script of yours sending many requests at once), a page never asks again before the server's `Retry-After`. It keeps showing what it had, and a line at its top says **Not up to date: the server is limiting requests for a moment. This page catches up by itself in 1 second.** What you open, press or save waits and goes first once the allowance is back; nothing is lost. A page opened meanwhile says **The server is limiting requests for a moment. This page loads by itself in …** and then loads.
- For a minute after that, the page asks for its lists at most every 15 seconds, so the allowance fills up again, and says **The server was limiting requests a moment ago, so for a minute this page updates every 15 seconds.**

Each tab finds out for itself: with three tabs open, each may be refused once before it waits.

## Other limits

These are fixed, not settings:

- **Send a test**: 6 test notifications a minute per person ("too many test notifications, please wait").
- **Check again** on Diagnostics: 6 runs a minute for the whole server ("too many diagnostic runs, please wait").
- Tokens: 100 per person ([How many tokens](tokens.md#how-many-tokens)).
- Files: size and download allowances ([Attachments](admin-settings.md#attachments)).
- **Search**: one search at a time per person and two at once on the server; one search looks at no more than the newest 10,000 matches and stops after 2 seconds ([When a search is cut short](inbox.md#when-a-search-is-cut-short)).

### Request bodies

What a request sends (a message, a file, the data for a template) must keep arriving: its first bytes within 30 seconds, and then at least 2 KB a second on average over the whole of it (16 kbit/s, slower than any mobile link). A body that stalls or trickles is cut off, nothing of it is sent or stored, and the sender gets 40086 ([Error messages](errors.md#sending-messages)). An upload that keeps up takes as long as it needs: a 15 MB file on a slow phone link is fine. A body whose sender stops before it has sent all it announced is not used either (40087).

Streams are not affected: a subscription, the app's live connection and the setup wizard's tests stay open as long as they are used.
