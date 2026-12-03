# Changelog

What changes for people who run Skirl, release by release. The upgrade notes
for every release are in [docs/help/upgrading.md](docs/help/upgrading.md).

## 1.0.0

The first release. Skirl is a self-hosted notification server: your scripts,
servers and tools send a message, Skirl keeps it in an inbox you can search,
and puts it on your phones and computers as a notification. It speaks ntfy's
publish and subscribe API, so anything that can send to ntfy can send to
Skirl by changing the address (and, since topics are private until you share
them, giving it a token). It is one container or one binary, with no config
file, and sets itself up from the browser.

How to install it is at the end of these notes: [Installing](#installing).

### Upgrading from 1.0.0-rc.6

1.0.0-rc.7 adds one feature: the same notification arriving again and
again is one notification with a counter. Senders and ntfy clients see no
difference: every message is accepted, answered and stored as before, each
with its own id, and the ntfy routes (`/json`, `/sse`, `/ws`, `/raw`,
`poll`, `since`) deliver every one of them, one by one. Upgrade as usual
([Upgrading](docs/help/upgrading.md)); nothing needs doing. Skirl adds
three tables to the database at its first start, after making a copy of
it. Once it runs, reload Skirl where it is open. What you will notice:

- **On your phone, the first time something repeats** (in one topic, the
  same title, or the same text when there is no title, at the same
  priority, from the same sender): the first one alerts as before, with
  its sound and banner. The repeats do not alert again.
  - **Chrome and Edge**, on a computer or on Android: the notification
    there changes in place, silently. Its title starts with the count,
    "×12 Integrity checksum changed.", and it shows the newest text: at
    most every 15 seconds, always ending with the last count.
  - **Firefox**: the same at most once a minute; Firefox shows its banner
    again for each, without a sound.
  - **iPhone, iPad and Safari on a Mac**: the first notification stays as
    it was, and the count is in Skirl. These show every notification as a
    new one, with a banner that lights the screen, even one meant to
    replace another, so Skirl sends them nothing for repeats.
  - Closing the notification (swiping it away, or tapping it) stops it on
    that device until the repeats stop. After 15 minutes without one, or
    4 hours after the first, the next one alerts again and counts from 1
    ([Phones and browsers](docs/help/phones.md#when-something-repeats)).
- **In the app**: the inbox and the topic show the repeats as one row,
  marked ×375, with when they were first and last seen and the newest
  text. Opening it lists every one of them, each opened, copied and
  deleted on its own, and marks all of them read; the row counts once as
  unread, and search still finds each message. Messages stored before the
  upgrade show as they did
  ([A group of repeats](docs/help/inbox.md#a-group-of-repeats)).
- **Where the switch is**: each topic's **Settings** tab has **Group
  repeats**, on for every topic (those from before the upgrade too), and
  **Quiet time**, 15 minutes (5 to 60). **Admin → Settings → New topics
  and people** sets both for topics made from then on. Turn it off where
  every message must ring. A problem that comes back within the quiet time
  after it recovered joins its first alert's group and does not ring
  again: on such a topic, shorten the quiet time
  ([Grouping repeats](docs/help/topics.md#grouping-repeats)).
- **Only the same sender's repeats group**: the same person, or the same
  token. Someone else sending the same title cannot keep your alerts from
  ringing.
- **Delivery lines**: a repeat's line says it was grouped with the
  notification already on that device and not alerted separately; an
  update's, that it was sent quietly as an update. Neither makes a device
  look as if it were not receiving. Diagnostics' Recent deliveries shows a
  group once, and **Admin → Overview** and a topic's page say what
  grouping saved in the last 24 hours
  ([Repeats](docs/help/delivery.md#repeats)).
- **Fewer pushes**: 375 repeats in two minutes to two Chrome devices, a
  Firefox and an iPhone were 1,500 pushes; they are now 22.

### Upgrading from 1.0.0-rc.5

1.0.0-rc.6 has no new features, and nothing a sender or a subscriber
relies on changes: the ntfy routes' limits and answers are as they were.
Upgrade as usual ([Upgrading](docs/help/upgrading.md)); nothing needs
doing. Once it runs, reload Skirl where it is open (each tab and
installed app shows **New version of Skirl**): one opened before the
upgrade refreshes the old way until then. What you will notice:

- **Pages stay usable during a burst of messages.** A burst of alerts used
  to make the app refuse its own person: every delivery and every
  confirmation made each open page ask for its lists again at once, until
  the person's allowance of requests was gone and pages answered "Messages
  could not be loaded". Now messages still arrive one by one and show at
  once, and everything else a page shows is asked for at most every 2 to
  3 seconds per list while changes keep coming, and once more after the
  last, so a page is a few seconds behind at most; a tab in the
  background asks for nothing until it is shown. At ten messages a second,
  an admin's Diagnostics or Overview page asked about 620 times a minute;
  it now asks about 65.
- **A clear line instead of "could not be loaded".** If the server does
  limit requests, a page keeps what it shows, with one line at its top:
  **Not up to date: the server is limiting requests for a moment. This
  page catches up by itself in …** It never asks again before the
  server's `Retry-After`, and what you open, press or save goes first. A
  page opened meanwhile says it loads by itself, and does. A list whose
  refresh failed for another reason keeps what it had, marked **Not up to
  date**, with why and **Try again**.
- **Skirl's pages have an allowance of their own.** What a signed-in
  browser asks for only to show it counts against an allowance of its
  own, the same size as the one for everything else you do: a script
  sending with your own token, however fast, no longer stops your pages
  loading, and your open tabs never hold your scripts back. A token or a
  password never counts there, and more tabs or sessions add nothing
  ([Rate limits](docs/help/rate-limits.md#who-counts-as-one-sender)).
- **Confirmations are not refused in a burst.** A phone's or browser's
  confirmation that a notification arrived is not counted against the
  request limit while Skirl waits for it. Four phones behind one router,
  or one phone during a fast burst, had theirs refused and lost, and their
  notifications stayed "not confirmed yet". A confirmation sent again, or
  with a made-up code, still counts.
- **Admin → Diagnostics says when requests are refused**: a new check on
  the Live connection card, "No request was refused in the last hour", or
  how many were, whose (Skirl's pages, a token, a password or an address)
  and what to do ([Diagnostics](docs/help/diagnostics.md)).
- **An admin's pages hear each change once**, not once as the person and
  once as an admin.
- **The log**: a request its browser cancelled (as the app does with a
  refresh it no longer needs) is logged with status 499, not 500, and
  counts against nobody's allowance.
- **Templates on a 32-bit system** (the linux/arm/v7 image and archive): a
  whole number beyond the 32-bit range written in a template, such as
  `durationRound (add 3600000000000)`, renders as on the 64-bit builds
  (`60m`); before, the publish was refused (40045).
- **Templates: `untilStep` and `seq`** with an end near the largest whole
  number (beyond 2147483647 on a 32-bit system) counted on without end
  and could take all the server's memory; they now stop there.

### Upgrading from 1.0.0-rc.4

1.0.0-rc.5 has no new features, and nothing a sender or a subscriber
relies on changes. Upgrade as usual ([Upgrading](docs/help/upgrading.md));
nothing needs doing. What changes:

- **Templates on a 32-bit system** (the linux/arm/v7 image and archive, as
  on a Raspberry Pi with a 32-bit system): a number beyond the 32-bit range
  given to `slice` or `index`, or written in a template where a whole number
  is wanted, now does what it does on the 64-bit builds: it is refused, or
  held to the largest number. Before, only its low 32 bits counted, so
  `slice .items 0 "4294967297"` gave one item.
- **Template arithmetic:** a number beyond the 64-bit range, infinity or
  NaN turned into a whole number is the largest or the smallest number
  (NaN is 0), the same on every platform; on amd64 all of them gave the
  smallest.
- **The release:** `1`, `1.0` and `latest` move to a release's images only
  once both images' attestations, the server's and the Docker companion's,
  have verified. A failed check moves neither.

### Upgrading from 1.0.0-rc.3

1.0.0-rc.4 has no new features, and nothing a sender or a subscriber
relies on changes. Upgrade as usual
([Upgrading](docs/help/upgrading.md)). The one thing to do is for the Wazuh
integration; nothing else needs doing. What you will notice:

- **The Wazuh files are revision 7.** From the day after the manager last
  started, the setup check said "Wrong: wazuh-integratord has not enabled
  custom-skirl: restart the manager" on a manager that worked, because
  Wazuh moves its log aside every night and the check read only today's.
  Do not restart the manager for it. Revision 7 finds the integrator's
  start in the logs Wazuh keeps, compressed or not, and in its JSON log
  too; when no log still records that start, it says it cannot tell and how
  to be sure (the connection check, then the test alert), and still ends
  `OK`. A topic that Wazuh sends to says so on its **Send to this topic**
  tab, with the steps to repeat: steps 1 and 2, putting the two files in
  `/var/ossec/integrations/` again and giving them their owner and mode,
  then step 5, the setup check. Keep ossec.conf's block, its token and the
  running manager: no configure step and no restart. Revision 6 goes on
  delivering alerts until then; only its setup check is wrong.
- **Every Save waits for a change**: it is off until something in its form
  changes, and off again once saved or put back. Four in Admin → Settings,
  a topic's Settings, Quiet hours, a person's details, a template and
  Rename were on with nothing changed. After **Customise** on a built-in
  template, **Save** waits until the copy differs from it.
- **Notifications blocked** say where to allow them for where Skirl runs:
  added to a Mac's Dock, that is System Settings → Notifications, apart
  from Safari's settings; installed Chrome and Edge apps and Chrome on
  Android have steps of their own ([Phones](docs/help/phones.md)). A Dock
  app turned on from now is listed as **Skirl app on Mac**.
- **Admin → Diagnostics:** the button says **Check again**, as setup does,
  and the line above the device list counts a browser that reported apart
  from the devices ("0 devices, 2 people, 2 browsers without
  notifications").
- **Setup:** the setup token's command is the same everywhere, ending
  `| tail -n 1`, so it prints only the newest token, the one that works.
  Step 5 opened before a public address is saved says the QR code needs it
  and goes to step 2, instead of a broken image.
- **Smaller things:** what a command prints in Connect and the Send tab
  wraps between words on a phone, as in Help; Help's search shows a line
  from the start of its sentence; **Dismiss** in the inbox's banners and
  **Clear** in the delivery log are outlined like the buttons beside them;
  the install guide's systemd path downloads `skirl.service` from the
  version's own tag; `skirl template show` for the built-in templates
  names Help pages, not files in Skirl's source.

### Upgrading from 1.0.0-rc.2

1.0.0-rc.3 is the polish round: no new features, and nothing a sender or a
subscriber relies on changes. Upgrade as usual
([Upgrading](docs/help/upgrading.md)). The one thing to do is for the Wazuh
integration; nothing else needs doing. What you will notice:

- **The Wazuh files are revision 6.** Only their words changed: their
  comments name Help pages instead of files in Skirl's repository, and the
  refusal of a token with dots says what the Send tab shows now. A topic
  that Wazuh sends to says so on its **Send to this topic** tab, with the
  steps to repeat: steps 1 and 2, putting the two files in
  `/var/ossec/integrations/` again and giving them their owner and mode.
  Keep ossec.conf's block, its token and the running manager: no configure
  step and no restart. Files of revision 5 go on working until then.
- **Pages that do not exist** all look the same: **Nothing here**, inside
  the app, with a link to the nearest page. A member at an admin address
  sees the same page. Signed out, such an address asks you to sign in
  first.
- **Copy buttons** are all one style, the outlined button of the code boxes,
  including **Copy install link** in Diagnostics and the field rows of a
  topic's Send tab.
- **Confirmations** all go back with **Cancel**.
- **Admin → Overview and Diagnostics** show the Devices check alike: someone
  without a receiving device is a warning on both. Diagnostics' **Save proxy
  settings** waits for a change, and a device without a name reads
  **Unnamed device**. A delivery log filtered to one device names its
  person.
- **Admin → Settings:** units stand beside their field (**Keep messages**,
  days).
- **Help on a phone:** wide tables scroll inside their own box, and names,
  error codes and printed output no longer break inside words. Search shows
  a sentence from the page, not a line of code. ✔ and three other marks are
  drawn in the text's colour, so they show in the dark theme, in the inbox
  too.
- **Setup:** steps 3 and 4 both say **Check again**, and their spinners show
  in the light theme. **Connect** numbers the Docker companion's steps 1 to
  4 and labels shell code boxes `sh`, as Help does.
- **The files in `deploy/`** that you may have copied (Compose, the
  companion, the proxy examples, `skirl.service`) changed only in their
  comments, which now point to Help. Nothing to copy again.

### What Skirl does that an ntfy server does not

- **It sets itself up from the browser.** No config file: a wizard tests
  your setup from your browser, through your proxy, and shows the exact
  lines to fix nginx, Caddy or Traefik.
- **The admin works in the browser**: people, topics, tokens, settings, the
  delivery log and diagnostics.
- **One inbox for all your topics**, with read state that follows you from
  the laptop to the phone, and search.
- **Proof of delivery**: which of your devices got each message and when,
  or why not, and **Check this device** to find the step that fails.
- **Repeats are one notification**: the same alert arriving again and
  again alerts once, and the notification and the inbox count the rest
  (×375), while every message is still kept, and delivered to ntfy clients.
- **Notifications on an iPhone or iPad without an app from a store**, from
  Skirl on the Home Screen; Android and computers need only the browser.
- **Connect a system**: ready-made setups, each tested in CI, for scripts,
  Home Assistant, Uptime Kuma, Grafana, Alertmanager, GitHub, GitLab, Gitea,
  Wazuh and anything that posts a Slack or Discord webhook; built-in
  templates turn their webhooks into readable messages, and a resolved
  alert replaces the one it follows. Any other webhook gets a readable
  message too, and you can build a template for it by clicking the parts of
  a real one.
- **Private by default**: topics are private until you share them, a token
  can be limited to one topic or one right, a message belongs to whoever
  sent it, a private topic's files go only to who may read it, and a new
  server cannot be claimed without the setup token it prints.
- **Help inside the app** for every setting, check, status, error, sender
  and command, with a "Learn more" wherever the app needs one.
- **Your Docker containers**: an optional companion sends a message when
  one crashes, runs out of memory or fails its health check.

### In detail

**Setting it up**
- No config file. Open the address, create the admin, and the five-step
  setup wizard checks the rest: the public address, HTTPS, your reverse
  proxy (with the exact lines to fix nginx, Caddy or Traefik when something
  is wrong), push keys, and a test notification to this browser.
- A new Skirl cannot be claimed by whoever reaches it first. Unless you set
  `SKIRL_SETUP_TOKEN`, it makes a new setup token at every start while no
  admin exists and prints it in its log (`docker logs skirl 2>&1 | grep
  setup_token | tail -n 1`); only the newest works, and only its hash is
  kept, so a lost one is never shown again: restart for another. The wizard
  asks for it; `skirl user add --admin` on the machine is the other way.
  Example placeholders and short values are refused. Once anyone has an
  account, the wizard's first step is closed for good.
- Skirl trusts only a proxy on its own machine unless told otherwise. "Trust
  this proxy" records the proxy it actually sees, that one address or its
  network, never every private network; Diagnostics warns while every
  private network is trusted, with **Trust only this proxy** to narrow it.
  Turning proxy mode off, or no longer trusting a proxy address, asks first
  and says how many people are signed in and will have to sign in again.
- **HTTPS only** (Admin → Settings): once you turn it on, from a page on
  HTTPS at a name on the internet, browsers use only HTTPS for that name
  (HSTS, for a year, renewed by use). It is off unless you turn it on, is
  never offered for IP addresses or local names (`.lan`, `.local`, …),
  and unticking it makes browsers forget it. The nginx, Caddy and Traefik
  examples send plain HTTP on port 80 to HTTPS.
- An installation guide with one complete path per setup (at home, a
  Cloudflare Tunnel, Traefik, Caddy, nginx, systemd), a check after every
  step, and what to do when it works on the server but not in the browser.
- Help inside the app that covers everything: the same pages as docs/help/
  on GitHub, grouped under Using Skirl, Connecting things and Running Skirl,
  with a page for each sender, every setting, every Diagnostics check, every
  delivery status, every error message, every command and every start-up
  variable. A search box finds a setting by its label, a sender by name or an
  error by its text, in the browser; every heading has a link to copy; the
  list of pages keeps the open page in view; and each setup, settings page,
  admin page, check, delivery status and error in the app has a "Learn
  more" to its entry. Help's example outputs (`skirl version`, backup,
  restore and their refusals) show this release's own version and database
  schema, written from the code. A test keeps Help complete: a
  sender, template, event, setting, command, variable or check added without
  a help entry fails it.

**The inbox and notifications**
- With no topics yet, the inbox suggests a topic you may send to, or the
  form that makes one, or says to ask an admin.
- Every field, button, checkbox and focus ring stands out at least 3:1
  from what is behind it, in both themes (WCAG 2.2, 1.4.11). On a phone a
  long button label wraps inside its button.
- Each priority has one name everywhere, ntfy's: 1 Min, 2 Low, 3 Default,
  4 High, 5 Urgent. Every link from the app into Help reads **Learn more**,
  after the sentence it explains, and a page has one for itself, under its
  title.
- The line under the inbox's title counts the topics that hold the unread
  messages: "8 unread across 5 topics".
- A topic's page counts the devices subscribed to it, whatever priority
  each is notified from. When some of them are not notified at every
  priority now (muted, from a higher priority, quiet hours, failing), its
  **Send to this topic** tab says beside **Send a test message** how many a
  message reaches at each priority.
- Whatever asks before deleting or revoking something has a way back
  (Cancel or Keep), and does nothing until you confirm: deleting a template
  too.
- An inbox for all your topics, with read state that follows you from the
  laptop to the phone, search, and filters for unread and urgent messages.
  Opening a message by any route, a notification and a message link
  included, marks it read on all your devices.
- Notifications on phones and computers through the browser's web push,
  including the iPhone and iPad as a Home Screen web app (iOS 16.4 and
  later), without an app from a store.
- Proof of delivery: for each message, which device got it and when, which
  have yet to (a device asleep or a browser closed: the push service keeps
  the notification), or why not (muted, quiet hours, the subscription gone,
  the push service refusing it). A device confirms a notification as soon as
  it arrives, before anything else, and says which build of Skirl's code it
  runs. Home Screen apps on iPhone and iPad, and Safari, confirm theirs too,
  from iOS 18.4 and Safari 18.5 as well, where the device shows the
  notification itself. When
  a step of that code fails (showing it, its buttons or picture, the badge,
  closing old notifications, a tap), the device tells your server which step
  and the error: a message's deliveries, the delivery log and Diagnostics →
  Devices show it, and the Devices check warns for 24 hours. A notification a
  browser refuses with its buttons or picture is shown without them.
- **Check this device** in Settings → Notifications goes through each step
  on the device in front of you (notifications allowed, the subscription,
  Skirl's code and its build, a test sent, arrived, handled without an
  error) and says which fails and what to do. The admin's Send a test
  follows its test the same way.
- A device whose Skirl code is older than the server says "Needs to open
  Skirl once to update"; opening Skirl there updates it at once.
- A device keeps its history when you sign out and in again: its name, its
  Skirl build, when it last confirmed a notification. Its status says what
  is known and how old it is ("Receiving, last confirmed 2 minutes ago"),
  and it asks for a test only when a notification failed since, Skirl's
  code on it changed, or nothing was confirmed for 30 days; a laptop asleep
  does not count as not receiving. Each device's last confirmations,
  failures and build changes are under **History**.
- Quiet hours, muting, and "notify me from priority" per topic.
- Repeats (in one topic, the same title, or text, at the same priority,
  from the same sender) alert each device once. Chrome and Edge then
  update the notification in place, silently, with the count ("×12 …") and
  the newest text; Firefox at most once a minute; an iPhone, an iPad and
  Safari keep the first, as they cannot replace one silently. The inbox
  and the topic show them as one row, ×N, opened to every message. A
  pause of 15 minutes (5 to 60, or off, per topic) or 4 hours ends a
  group, and the next one alerts.
- Every page updates by itself: a change made in one browser shows in the
  others within seconds, admin pages included.
- Attachments, scheduled messages, buttons (open a link, copy, call a URL),
  and updates that replace an earlier message instead of piling up.
- **Delete** in an opened message's More menu, for whoever may delete it
  (its sender, the topic's managers and admins): it asks first, then removes
  every version for everyone.
- A deleted message's notification is taken away from the devices it went
  to, and so is a message's after a clear or delete through the ntfy API:
  at once in Chrome, Edge and Firefox (where closing it would cost the
  browser's allowance for pushes, one silent line takes its place); in
  Safari and on an iPhone or iPad, when the next notification arrives or
  Skirl is opened. Opening Skirl closes the notifications of messages that
  are gone. Notifications of two topics that use the same sequence id do
  not replace each other.
- A message's button that sends a request shows what it sends and where
  (the method and the address) and sends nothing until you press **Send
  request**; **Always allow** lets that topic's buttons call that address
  from this browser without asking (Settings → Action buttons lists them).
  A notification's button that is not allowed yet opens the message in
  Skirl and asks there. Redirects are not followed.
- With **Load pictures from other sites** on, a message's picture cannot sign
  its readers in, or make their browsers fail sign-ins until they are
  locked out: pictures at Skirl's own address or carrying a password or
  token stay links, and Skirl's topic addresses answer no picture, frame or
  script of a web page (400, code 40085).
- Search costs what your own topics hold, whatever the rest of the server
  holds. A search that reaches its limits (10,000 matches, 2 seconds) says
  "Search cut short" and Load more goes on; one search at a time per person.
  A search longer than the server takes (8 words, 200 bytes) says so under
  the search box instead of sending it.

**Connecting your tools**
- Template previews show their result as soon as the page opens: Admin →
  Templates, and "As it will arrive" under Listen.
- **Connect a system**: from "what is sending?" to its first message
  arriving, step by step, with what to check when nothing comes. It never
  offers a topic that exists as a new one: it waits for your topics, the
  suggested name moves on if one of that name appears, and a name you type
  that is taken says so, with **use it**.
- Ready-made setups for curl, shell scripts, Python, Apprise, Home Assistant,
  Uptime Kuma, Grafana, Prometheus Alertmanager, GitHub, Gitea and Forgejo,
  GitLab, Wazuh, and anything that posts to a Slack or Discord webhook. Each
  is run in CI: against the real tool, or with the requests it sends,
  recorded or reproduced, where the tool cannot run there (GitHub, GitLab,
  Uptime Kuma; Home Assistant through the library its integration uses).
  Forgejo shares Gitea's setup and is not run.
- Each sender's help page starts with **Set this up** (Connect a system at
  that sender) and **Open your setup** for each of your topics it already
  sends to, where the steps carry your address, topic and token; the help
  page's own steps are marked as the general version. A topic's **Send to
  this topic** tab picks the sender that already sends there and says when
  it last sent and, for Wazuh, which revision its files are and the steps
  to repeat if they are not the current one.
- Tokens that may only publish to one topic, made from the topic's "Send to
  this topic" tab with the snippet already filled in. Every setup there
  fills in a command or file that holds the token only once there is a
  secret to put in it: until then a box stands in its place and says why,
  so a placeholder is never shown or copied.
- Message templates (ntfy's language) turn any webhook's JSON into a
  readable message; admins write their own in the browser, and `skirl
  template set` asks before replacing one (`--force` skips the question, and
  scripts need it).
- `skirl template set --file` reads a file whose last part is a `|+` block
  as YAML does. It took the end of the file for one more empty line, so that
  part ended in one line break too many, and gained another each time the
  source `skirl template show` prints was set again.
- **Any webhook**, with no template written: the generic template finds the
  title, the text, the priority and the link in what a tool sends. A title,
  priority, tags, link, text or sequence id the sender gives in a header or
  the address wins over what it works out (other templates keep their own
  parts, as in ntfy). To do better, "Listen for a real message" catches
  what your tool sends (the five most recent messages while it listens)
  and builds a template from it as you click its parts. Save as template
  and New template ask before saving over a name in use, saying whether it
  replaces a built-in, this server's copy of one or a template saved here.
- A customised `generic` takes plain text; `?template=auto` and
  `?template=forgejo` always mean generic and gitea, this server's copy
  included.
- Templates are bounded: no function outlives the render's time limit,
  copies count against its memory budget, the generic template's work grows
  with the body, not exponentially with its nesting, one sender holds at
  most one render slot while others wait, and Listen for a real message and
  the preview have the same limits. A failing saved or built-in template
  tells the sender the part and position, not its text; the admin preview
  shows why.
- Long Slack- and Discord-style posts arrive shortened instead of refused.
  Wherever Skirl shortens text it cuts at a character and ends with "…"
  (built-in templates, long file names, which keep their ending,
  notifications); saved templates have a `shorten` function.
- **Notifications about your Docker containers**, with the optional Docker
  companion (`ghcr.io/homelabza/skirl-docker`): a message when a container
  crashes, runs out of memory, fails its health check or keeps restarting,
  replaced by "resolved" when it recovers. A stop you asked for, taking a
  Compose project down, an update or Docker restarting says nothing unless
  you turn on its Activity events (stopped, started, restarted, recreated
  from a different image), which come at the lowest priority; a restart is
  one message, not a stop and a start. It only reads from Docker, and a
  socket proxy in front lets it do nothing else. It follows no redirect.
- The Wazuh integration's configure step, run as root, never follows a link
  in `/var/ossec/etc` or `/var/ossec/logs` and never writes into a file it
  did not make; it refuses, in one line, a layout that is not Wazuh's. Each
  delivery finishes within its time however slowly a server answers (Wazuh
  waits for it and holds every later alert meanwhile), follows no redirect,
  and warns when its address is plain `http://` to another machine.

**People and access**
- A message belongs to whoever sent it: the person (in the app, with their
  password, or with a token that may read and send on every topic), or a
  token limited to a topic or to one right. Only its sender, the topic's
  managers and admins can replace, clear or delete it, or cancel it while
  it waits; anyone else who uses the same sequence id gets one of their
  own, so a leaked send-only token cannot delete, clear or overwrite other
  people's alerts. On a topic anyone may send to, what is sent without
  signing in stays everyone's, as on ntfy. Someone who may send to a topic
  but not read it sees only their own scheduled messages.
- Skirl can lock after a while without use: Admin → Settings → Sign-in →
  **Lock after** (Never unless you change it; 15 minutes to 7 days), and
  each person may choose a shorter time in Settings → Sign-in and sessions.
  A lock asks only for the password and takes you back where you were;
  notifications keep arriving meanwhile. A minute before, a notice offers
  **Stay signed in**; every open tab locks and comes back together.
- The installed app (the Home Screen app on iPhone and iPad, the installed
  app on Android and computers) never locks and stays signed in until you
  sign out. A sign-in in a browser tab ends 30 days after it was made,
  however much it is used.
- **This is a shared computer** on the sign-in screen: Skirl locks after 15
  minutes, signs you out when the browser closes (or after 8 hours), and
  sends no notifications there.
- Settings → Sign-in and sessions, and each person in Admin → People, list
  every session: where it was made, when it was last used, when it ends,
  which devices it serves; each can be ended.
- Signing out, Sign out everywhere, a password change, ending a session or
  disabling someone stops notifications to that browser at once; signing in
  again there turns them back on without the browser asking. Sign out
  closes Skirl's notifications and clears the app badge.
- Sign out is immediate. Nothing of yours is ever kept in the browser's
  cache, files and pictures included; signing out also removes your
  **Always allow** choices for action buttons on that browser, and Back
  does not bring back a page of yours.
- Taking access away ends every connection that relied on it at once:
  revoking, rotating or expiring a token, disabling or deleting a person, a
  password change, an admin made a member, access to a topic removed or
  narrowed, a topic made private or deleted, signing someone out, and a
  shorter Lock after that locks a session. Nothing sent after the change
  reaches them, in the app, ntfy apps or scripts, in any stream format, and
  a web push still waiting is not sent. The `skirl` commands run on the
  server while Skirl runs (`user delete`, `user disable`, `user passwd`,
  `token revoke`, `topic revoke`, `topic set --visibility`) end what relied
  on the access they take away within a quarter of a second.
- A file sent to a topic that is not open to read goes only to someone who
  may read the topic at that moment: the app fetches it with your sign-in,
  ntfy's apps with their password. People removed from the topic, disabled
  or deleted, and revoked tokens cannot open its files with links they saw.
  On a topic anyone may read, a file's link works for anyone; a
  notification's picture uses a link that works for up to three days.
- An admin can take a topic from the member who made it: **Remove** on the
  Access tab also stops them running it, and **Runs this topic** shows who
  does. An admin's token or password does not send to a topic a member made
  and runs unless the admin chose it (Send on its Access tab, or a token
  limited to it): error 40375, and Diagnostics says where ("An admin's token
  was refused on a member's topic").
- A password change lists your tokens made before it and asks which to
  revoke; those made while signed in in a browser are ticked. Making or
  rotating a token that can read asks for your current password (40372);
  send-only tokens, which Connect a system makes, do not. Each token says
  where it was made: in a sign-in, with a password, or on the server.
  Nobody, admins included, makes a token in someone else's name or rotates
  theirs through the app or the API (40376). Sign out everywhere and Reset
  password say what they do not touch: the password and the tokens.
- Deleting a person keeps the files they sent with their messages until
  they expire, and the delete asks first, saying what goes and what stays.
  It ends at once everything they have open: the app's live updates, and
  ntfy apps and scripts using their password or tokens.
- Names of tokens, people, topics and devices refuse line breaks, tabs,
  control characters and text-direction overrides (40093).
- The Access tab limits trying user names that are nobody's (10 in 10
  minutes); Help says that whoever runs a topic can find out which names
  exist.
- A script with a bad token does not lock everyone out: bad tokens pause
  only token requests from that address, and passwords still sign in. Wrong
  passwords are counted per address and user name, so one account under
  attack does not block another person at the same address; a wrong
  password still pauses that address's tokens, as ntfy does, and 100
  failures from one address pause all its passwords.
- Guesses sent all at once do not get past the failed sign-in limit: each
  password or token is counted before it is checked, and failed ones use
  up the address's request allowance too.
- Each account has a limit on wrong passwords from all addresses together.
  Places the account signed in from are never held back, so nobody can lock
  you out of your own devices; elsewhere a sign-in waits until one is back
  (at most a minute with the default limits; error 42980).
- Behind a proxy Skirl does not trust yet, one visitor's failed sign-ins do
  not lock everyone out. Signing in takes the same time and gives the same
  answer for a name that exists and one that does not.

**Running it**
- Diagnostics, Overview and the Admin count say how things are now: the
  checks on Skirl's own data (devices, deliveries, push keys, trusted
  proxies, admins' tokens) are worked out each time, from the same lists
  the page shows; only the database and push-services checks come from the
  last run. Opening Diagnostics never tries the push services by itself:
  only **Check again** and the setup wizard do.
- After setup, `/setup` (and **Run setup again**) shows every step done,
  with what was chosen.
- Times read as people write them everywhere: "1 minute", "500 ms",
  "2 hours", "7 days", on the settings pages, in errors, in the commands'
  help and output, and in the Docker companion's notices. Every field and
  flag that takes a time takes that form as well as the short one ("1m0s",
  "12h", "30d").
- A setting fixed when Skirl was started is shown as text, saying where it
  was set and how to change it: with `--no-rate-limit` (or
  `SKIRL_NO_RATE_LIMIT=true`), **Rate limits** is read-only, with no field
  and no **Save**, and failed sign-ins are still limited.
- An admin console in the browser for people, topics, tokens, settings, the
  delivery log and diagnostics: none of them needs the command line. The
  server checks run by themselves, so what they show is never hours old.
- Pages load fast behind any proxy: the web app goes out compressed (brotli
  or gzip), about 60% fewer bytes on a first visit.
- Web push is signed with one VAPID token per push service, reused for up
  to two hours (each valid for twelve), as Apple asks; a token is never
  reused for another push key, so replacing the keys changes it at once.
- Diagnostics has a card for every server check (Devices and Deliveries
  too), and its headline, Overview's line and the Admin count come from the
  same verdict, so they cannot disagree. Deliveries counts test
  notifications, says plainly when nothing was published, and warns when
  a notification of the last 24 hours failed, naming the devices and their
  people, with a link to those deliveries (the delivery log, Status set to
  Failed, and the device when it is one); the delivery log lists test
  notifications, with "Test notification" under Topic. Filtered to one
  device, the log names it ("Old phone only"), or says it has been removed
  since. Diagnostics → Devices speaks of each person's device as that
  device ("Notifications are not turned on in that browser"), never as the
  one you are reading on.
- A device that is asleep, offline or has its browser closed never makes a
  notification fail: the push service keeps it. The Deliveries check tells
  failures apart (refused by the push service, the push service busy, the
  server unable to reach it), does not count notifications stopped because
  someone lost access, and does not warn about ones given up at a restart;
  each failed line in the delivery log says where it failed. Notifications
  are retried for about 45 minutes when the push service or the connection
  is down, and a device whose registration was made with another push key
  fails once and is then skipped.
- Priority 1 and 2 go to the push services as "low" urgency, the lowest
  every one of them takes, so the lowest-priority messages reach Chrome and
  Edge too; when a push service refuses a push's urgency anyway, Skirl sends
  it again at once without one instead of failing it.
- The delivery log, and a message's deliveries, show what the push service
  said when it refused a push, in its words ("The push service said: …");
  when every failure of the last 24 hours got the same answer, the
  Deliveries check quotes it. Help's delivery page says what the common
  answers mean.
- Admins can replace the push keys (Diagnostics, Push card), after a copy
  of the database or a backup got out: every device moves to the new keys
  with its next notification and keeps its history, and the old keys are
  deleted once all have moved.
- An address the app has no page for says which, and links to the nearest
  page that exists; under /admin/ it stays in the admin console and lists
  its sections. A test follows every link a Diagnostics check, a delivery
  status, an error message or a help page can give to a page the app has,
  with only the settings in the address that page reads.
- `skirl backup` and `skirl restore`, a copy of the database before every
  upgrade, and a refusal to start on a database a newer release has used.
  `skirl restore` takes only what `skirl backup` writes (Skirl's own schema;
  in an archive, only the files the database knows, at their sizes): a
  changed backup is refused and nothing is changed, and `skirl backup` warns
  when a backup would not restore. A database-only backup holds no file's
  download link. Help's restore in Docker gives the container the backup
  file alone, so it works from a home folder on Linux; CI runs it, and the
  backup steps in Docker.
- Deleting a message, or its expiry, removes its words from the search
  index and the database file at once, so a backup made after a delete does
  not hold it; forgotten "Listen for a real message" bodies are overwritten
  too.
- The data folder and everything in it are readable by Skirl's user only,
  in the image too; each start makes an existing folder private and logs
  what it changed, and when it cannot, the log and Diagnostics say how to
  fix it.
- An id is never given twice: a person, topic, token, device or message
  added after a delete gets a new number, so nothing recorded against the
  old one (a page still open on it, rate limits, read state, a push waiting
  to be tried again) passes to the new one. The next message after the
  newest one was deleted or expired arrives unread; ntfy apps reconnecting
  with `since=` get the delete of the newest message, and, given a deleted
  message's id, what came after it, as from ntfy.
- Every `skirl` command and subcommand takes `-h` and `--help`. `skirl user
  add` follows "New people may create topics" (`--can-create-topics`
  overrides it), and `skirl topic set --retention-days 0` is refused.
  Nothing the `skirl` commands print can act on your terminal: control
  characters and text-direction overrides in names, templates, errors and
  the log are shown escaped; other characters and emoji as they are.
- A request whose body stalls or trickles is cut off (40086), and a body
  the sender abandoned is not published as if it were complete (40087).
  Uploads that keep moving, and every stream, are not affected. A delay
  (`X-Delay`, `At`, `In`) longer than 1024 characters is refused ("unable to
  parse delay", 400) before Skirl tries to read it.
- Every answer tells browsers not to guess its type, and the app's policy
  names where scripts may come from and allows no plugins, so a message's
  text can never run as a script at Skirl's address. Skirl's pages are cut
  off from windows that open them, cannot be loaded into other sites, and
  switch off camera, microphone, location and other features they never
  use.
- Asking for several parts of a file at once does not get round the daily
  download limit: such a request gets the whole file, counted whole.
- Web push goes only to the push services' public addresses: every
  special-purpose range is refused, inside NAT64 or 6to4 too, and so are
  push hosts with empty labels.
- The nginx and Caddy examples do not write a webhook's token (`?auth=` in
  the address) to the proxy's logs (Behind a reverse proxy → What the proxy
  logs).

**Releases**
- Images for amd64, arm64 and arm/v7 (Raspberry Pi), binaries for Linux,
  macOS and Windows, with checksums, build provenance and an SBOM. The
  documented attestation check accepts only the release workflow, at that
  version's tag, built on GitHub's own machines (GitHub CLI 2.68 or newer).
- 1.0.0-rc.1 was built and never published. The release's last job checks
  what it has just published with the documented `gh attestation verify`
  command, and that command named the organisation `homelabza`, where the
  signature says `Homelabza`: the check compares that name letter for
  letter, so it failed, and the draft release stayed a draft.
  The documented command and the release's own now name `Homelabza`. If you
  copied the command before, copy it again from
  [Checking a download](docs/install.md#checking-a-download).
- Releases are reproducible: the same commit gives the same archives, the
  web app included. The release builds everything twice in the
  Dockerfile's pinned images and stops if the two differ; you can build a
  release yourself and compare (`scripts/release/build-in-images.sh`).
  Every tool that builds a release is pinned by digest or checksum, and
  Dependabot keeps the pins, base images included, up to date.
- The image tags `1.0`, `1` and `latest` move to a new release only once
  all its checks have passed and it is published, and only to the attested
  image; a fix for an older line moves only its own, and a release
  candidate moves none. The install guide shows how to pin the image by its
  digest.
- Every archive and both images carry `THIRD_PARTY_NOTICES.md`, which names
  every Go module, web package and font with its licence (in the images,
  `/usr/share/doc/skirl/`). Help's foot links the same files, which your
  server serves itself as plain text: the licences of everything Skirl is
  built from, and Skirl's own (the GNU AGPL, version 3).

### Compatible with ntfy

- The publish and subscribe API, its parameters, limits and error codes,
  checked against ntfy itself in CI. Where Skirl differs on purpose (topics
  are private until you share them, for one) it is listed in
  [docs/ntfy-compat.md](docs/ntfy-compat.md).
- A token limited to a topic or to one right learns nothing of its owner's
  role or other tokens from `/v1/account`; ntfy has no such tokens.
- ntfy's phone apps work as clients: [ntfy's apps and
  tools](docs/help/ntfy-apps.md) says what works and what does not.

### Privacy

- No telemetry and no update check. A running Skirl contacts only the push
  service of each browser you subscribe (that is how web push works). Its
  server checks, which run by themselves every 30 minutes, open a connection
  only to the push services those browsers use; when an admin runs the checks,
  they try Google's, Mozilla's and Apple's all (no data is sent). The web
  app's fonts and scripts are its own; pictures a sender links to from other
  sites load only if an admin turns on Load pictures from other sites.
- The server's log names a file by the first 6 characters of its id, never
  the whole link (on a topic anyone may read, the link alone opens it).
- No answer of Skirl's that carries anyone's messages, account, settings or
  files is stored by a browser or a proxy; signing out also removes what
  the app kept itself (its allowed action buttons, its notifications), and
  a page of yours the browser kept for Back goes to the sign-in page.
- With each receipt a device sends your server the build of Skirl's code it
  runs and, when a step fails, the step and the error; never anything from
  the message, and nothing goes anywhere else.

### Known limits

What 1.0 does not do, or does only in part, each with where it is explained.

- **Not in this release**: e-mail (sent or received), SMS and phone calls
  (ntfy's `Email` and `Call` are refused, 40001 and 40032); UnifiedPush,
  Firebase and a Matrix gateway; native phone apps (phones use the web app);
  importing people, tokens or messages from an ntfy server; clustering;
  PostgreSQL and the hosted cloud (planned for 1.1); two-factor sign-in and
  single sign-on; a translation (the app and Help are in English); an audit
  log in the app; file storage elsewhere than the data folder, and virus
  scanning; a disk-space check in Diagnostics; restarting containers from
  Skirl, or checking registries for newer images; "nothing arrived by 03:00"
  alerts and escalation; Helm charts and distribution packages. Where each
  was decided: [what Skirl is](docs/SPEC.md#1-what-skirl-is),
  [Deferred past v1](docs/ntfy-compat.md#deferred-past-v1),
  [Every header](docs/help/sending.md#every-header),
  [Moving from an ntfy server](docs/help/ntfy-apps.md#moving-from-an-ntfy-server),
  and the work orders' "Out of scope": [M2](docs/specs/M2.md#11-out-of-scope),
  [M5](docs/specs/M5.md#out-of-scope), [M6a](docs/specs/M6a.md#5-out-of-scope),
  [M6b](docs/specs/M6b.md#out-of-scope), [T1c](docs/specs/T1c.md#out-of-scope),
  [T2](docs/specs/T2.md#out-of-scope), [R1](docs/specs/R1.md#out-of-scope).
- **Notifications need HTTPS**: a browser turns them on only for a site
  reached over HTTPS, or as `localhost` on the machine itself. At home over
  plain HTTP everything else works, and HTTP buttons do not
  ([At home, no proxy](docs/install.md#at-home-no-proxy),
  [HTTPS is in use](docs/help/diagnostics.md#https-is-in-use)).
- **iPhone and iPad**: notifications come only to Skirl added to the Home
  Screen, from iOS 16.4, with no picture and no buttons; the Home Screen app
  has a sign-in of its own, apart from Safari's
  ([On an iPhone or iPad](docs/help/phones.md#on-an-iphone-or-ipad),
  [What a notification shows](docs/help/phones.md#what-a-notification-shows)).
- **Four push services only**: Google's, Mozilla's, Apple's and
  Microsoft's. A browser that uses another cannot get notifications, the
  server needs outgoing HTTPS to them at public addresses (a DNS filter that
  answers with a local address breaks push), and Diagnostics does not try
  Microsoft's, which gives each Edge on a computer an address of its own
  ([Notifications](docs/help/privacy.md#notifications),
  [Push services answer](docs/help/diagnostics.md#push-services-answer)).
- **A computer shows notifications only while its browser runs**; the push
  service keeps them up to 3 days and drops one without telling Skirl when
  its message expires first, so its line stays "sent". A device that cannot
  reach your Skirl's address at that moment (a phone on mobile data when
  Skirl answers only at home) shows the notification but cannot confirm it
  ([Sent](docs/help/delivery.md#sent),
  [How "received" is confirmed](docs/help/delivery.md#how-received-is-confirmed)).
- **Edge on a computer** may get nothing sent while the computer was off or
  Edge closed: Microsoft's push service may keep only the last
  notification, or none, and says nothing of it. When it throttles Skirl (406 with a time to
  wait), Skirl waits as asked, up to 5 minutes, and tries again, as for
  the other services' busy answers
  ([Edge on a computer](docs/help/delivery.md#edge-on-a-computer)).
- **A push holds 4 KB**: long text is cut with "…" and buttons may be left
  out; a notification shows at most two buttons (Safari, iPhones and iPads
  none) and Skirl's own icon
  ([message does not fit a push](docs/help/delivery.md#message-does-not-fit-a-push),
  [Buttons on notifications](docs/help/message-features.md#buttons-on-notifications),
  [Icons](docs/help/message-features.md#icons)).
- **Priority 1 and 2 go as low urgency**, which a phone saving its battery
  may hold back; Skirl never sends a silent notification (sound is the
  device's), and Firefox shows no app badge
  ([Sound and badges](docs/help/phones.md#sound-and-badges)).
- **What is held back is never sent later**: muted topics, quiet hours (one
  window for all devices and topics, no digest afterwards) and "notify me
  from priority" ([Quiet hours](docs/help/your-settings.md#quiet-hours),
  [Fewer notifications](docs/help/phones.md#fewer-notifications)).
- **A push is retried for about 45 minutes**, and after a restart only
  what was queued less than an hour before is sent
  ([Queued](docs/help/delivery.md#queued)).
- **Taking a notification away goes as far as each browser allows**: in
  Chrome, Edge and Firefox a lone one is replaced by a silent line; in
  Safari and on an iPhone or iPad it goes with the next notification or
  when Skirl is opened (before iOS 18.4 it may stay until swiped away).
  Reading a message does not take its notification away on your other
  devices; a delete or a clear does
  ([A notification already showing](docs/help/message-features.md#a-notification-already-showing)).
- **Repeats are told apart by their title** (or text) and priority only,
  from one sender: a sender cannot yet name what makes two messages
  repeats, so a title that changes every time (a count, a time) never
  groups, and a problem that comes back within the quiet time after it
  recovered does not ring again. On an iPhone, an iPad and Safari on a Mac
  the notification keeps the first message, without the count; Firefox
  shows its banner again for each update, without a sound; Firefox on
  Android brings a swiped-away one back, quietly, with the next count
  ([When something repeats](docs/help/phones.md#when-something-repeats)).
- **Tapping a notification opens the message in Skirl**, not its `Click`
  address as ntfy's apps do
  ([Links and Click](docs/help/message-features.md#links-and-click)).
- **Search** reads plain words (no operators; only the last word may be
  cut short), at most 8 words and 200 bytes, the newest 10,000 matches or 2
  seconds, one search at a time per person; it does not look in topic
  names, topics you do not subscribe to, earlier versions of a replaced
  message or messages scheduled for later
  ([How search reads what you type](docs/help/inbox.md#how-search-reads-what-you-type),
  [When a search is cut short](docs/help/inbox.md#when-a-search-is-cut-short)).
- **The app's form sends plain text** (a title, up to 4096 bytes of text, a
  priority and a file): tags, Markdown and buttons come from scripts and
  tools. A body of 4096 bytes or more arrives as a file. Markdown shows only
  in an opened message, HTML in it stays text
  ([From the app](docs/help/sending.md#from-the-app),
  [Markdown](docs/help/message-features.md#markdown)).
- **HTTP buttons run in the reader's browser**, after asking: the address
  must be reachable from that device, the button cannot tell whether a
  request worked when the address does not allow Skirl's (CORS), a Skirl on
  HTTPS cannot call a plain `http://` address, and everyone who may read the
  topic sees the button's address, headers and body; `broadcast` works only
  in ntfy's Android app ([HTTP](docs/help/message-features.md#http),
  [Broadcast](docs/help/message-features.md#broadcast)).
- **Scheduled messages**: at least 10 seconds and at most 3 days ahead
  unless an admin allows up to 30 days; times in words (`At: tomorrow
  10am`) are English, in the server's time zone
  ([Scheduled delivery](docs/help/message-features.md#scheduled-delivery),
  [Longest delay](docs/help/admin-settings.md#longest-delay)).
- **Files**: 15 MB a file, 100 MB per sender, 5 GB in all and 500 MB of
  downloads per reader a day unless an admin changes them; kept 7 days and
  never longer than their message; attachments cannot be turned off. On a
  topic anyone may read, a file's link is its only key, and a copied link
  cannot be taken back; a notification's picture link lasts at most three
  days and ten minutes, and not past a restart
  ([Limits](docs/help/message-features.md#limits),
  [Who can open a file](docs/help/message-features.md#who-can-open-a-file),
  [Attachments](docs/ntfy-compat.md#attachments-m6b)).
- **Where Skirl differs from ntfy on purpose**: topics are private until
  shared, topic names ignore capitals and have no dot, more names are
  reserved, only a message's sender (and the topic's managers and admins)
  may replace, clear or delete it, an admin's token does not send to a
  member's topic, files of private topics need a password or token, and
  there is no ntfy web app, sign-up, topic reservation, wildcard access
  rule or `RateLimit` header
  ([What is different from an ntfy server](docs/help/ntfy-apps.md#what-is-different-from-an-ntfy-server),
  [Where Skirl differs on purpose](docs/ntfy-compat.md#where-skirl-differs-on-purpose),
  [Account API](docs/ntfy-compat.md#account-api-m6a)).
- **ntfy's Android app**: UnifiedPush does not work, and with Skirl as its
  default UnifiedPush server the whole connection is refused; a token needs
  a header and an empty user name, and a token limited to one topic works
  only if the app reads no other topic on that Skirl; after a restart its
  WebSocket can take three minutes to come back
  ([Signing in with a token](docs/help/ntfy-apps.md#signing-in-with-a-token),
  [When it stops working](docs/help/ntfy-apps.md#when-it-stops-working)).
- **ntfy's iPhone app**: Skirl passes nothing on to ntfy.sh, so while the
  app is closed notifications come late or not at all; use Skirl on the
  Home Screen ([The ntfy iPhone app](docs/help/ntfy-apps.md#the-ntfy-iphone-app)).
  ntfy's apps were checked by replaying their requests, not run on a phone
  ([Tools CI runs against Skirl](docs/ntfy-compat.md#tools-ci-runs-against-skirl)).
- **Tools that cannot send a header carry the token in the address**
  (GitHub, Slack- and Discord-style webhooks): a proxy of your own may log
  it. A tool that only takes slack.com or discord.com addresses cannot be
  pointed at Skirl, Slack's `payload=` form and Discord posts with files are
  refused, and each post is a new message
  ([Slack](docs/help/slack.md#setting-it-up),
  [Discord](docs/help/discord.md#setting-it-up),
  [What the proxy logs](docs/reverse-proxy.md#what-the-proxy-logs)).
- **Senders that are not run in the tests**: GitHub, GitLab and Uptime Kuma
  are tested with their requests, Home Assistant through its library, and
  Forgejo not at all; Uptime Kuma's Up message does not replace its Down
  one ([GitHub](docs/help/github.md#setting-it-up),
  [Gitea and Forgejo](docs/help/gitea.md#setting-it-up),
  [Uptime Kuma](docs/help/uptime-kuma.md#setting-it-up)).
- **Home Assistant** signs in with a password and makes its own token, with
  that person's rights and no expiry; it cannot be given a token limited to
  one topic ([Home Assistant](docs/help/home-assistant.md#setting-it-up)).
- **Templates** are one set for the whole server, saved by admins only
  (none per topic or per person, and no template folder on disk); four
  render at a time for the whole server, each within 100 ms and 4 MB; only
  `generic` takes a body that is not JSON
  ([Limits](docs/help/templates.md#limits),
  [Message templates](docs/ntfy-compat.md#message-templates-m6c)).
- **The Docker companion** needs Docker Engine 20.10 or later; Podman, Swarm
  and Kubernetes are not supported, Docker Desktop on Windows and rootless
  Docker are not tested; it cannot tell a newer image from a different one,
  and keeps only the last 100 messages while Skirl cannot be reached
  ([What is known to work](docs/help/docker.md#what-is-known-to-work),
  [Activity](docs/help/docker.md#activity)).
- **The Wazuh integration** runs on the manager only, and upgrading Skirl
  does not update its files there. The files have a revision of their own,
  raised only when their content changes: the topic's Send tab says which
  revision is installed and what to repeat if it is not the current one
  ([After an upgrade](docs/help/wazuh.md#after-an-upgrade)). An upgrade
  that leaves them unchanged asks nothing.
- **People**: no sign-up and no e-mail, so an admin adds each person and
  hands over the password, and sets a new one when it is forgotten; two
  roles, admin and member, and admins read every topic; a user name cannot
  be changed ([Adding a person](docs/help/people.md#adding-a-person),
  [What each role can do](docs/help/people.md#what-each-role-can-do),
  [Signing in](docs/help/your-settings.md#signing-in)).
- **Whoever runs a topic can find out which user names exist** (10 names
  that are nobody's in 10 minutes), and someone who may make topics can
  tell that a topic name is taken
  ([What each role can do](docs/help/people.md#what-each-role-can-do),
  [A topic's page](docs/help/topics.md#a-topics-page)).
- **Tokens** never manage anything (people, tokens, access, settings): that
  takes a sign-in in the browser or the command line. A token is limited to
  one topic or to none, not to a set of them; at most 100 working tokens
  per person ([What a token can do](docs/help/tokens.md#what-a-token-can-do),
  [Making a token](docs/help/tokens.md#making-a-token)).
- **Failed sign-ins are counted per address**: every device behind one home
  router shares one, a forgotten script with an old token can pause every
  token from it, and behind a proxy Skirl does not trust, every visitor
  shares one allowance
  ([What a refused sign-in gets](docs/help/rate-limits.md#what-a-refused-sign-in-gets),
  [Behind a proxy Skirl does not trust](docs/help/rate-limits.md#behind-a-proxy-skirl-does-not-trust)).
- **Turning proxy mode off, or no longer trusting a proxy's address**, signs
  out everyone who uses Skirl over HTTPS through it
  ([Turning it off signs people out](docs/help/admin-settings.md#turning-it-off-signs-people-out)).
- **One server, one SQLite database, one port of plain HTTP**: HTTPS comes
  from a proxy or a tunnel, Skirl needs a name of its own (no path in its
  address), and settings given at start cannot be changed in the app
  ([SKIRL_LISTEN](docs/help/configuration.md#skirl_listen),
  [SKIRL_DATABASE_URL](docs/help/configuration.md#skirl_database_url),
  [Public address](docs/help/admin-settings.md#public-address),
  [Settings fixed when Skirl was started](docs/help/admin-settings.md#settings-fixed-when-skirl-was-started)).
- **Tested proxies**: nginx, Caddy and Traefik are run in CI; Nginx Proxy
  Manager and Cloudflare's proxy have notes, Apache and HAProxy nothing; the
  Cloudflare Tunnel path was run by hand, not in CI. Nginx Proxy Manager
  logs every address, `?auth=` tokens included
  ([Behind a reverse proxy](docs/reverse-proxy.md),
  [Cloudflare Tunnel](docs/install.md#cloudflare-tunnel)).
- **No installer** on macOS or Windows (run `skirl serve`), no Helm chart or
  distribution package; on Windows Skirl leaves the data folder's
  permissions to Windows
  ([The binary with systemd](docs/install.md#the-binary-with-systemd),
  [The data directory](docs/help/backup.md#the-data-directory)).
- **Upgrades go one way**: a database a newer Skirl has changed is refused,
  and going back means restoring the copy made before the upgrade and
  losing what came since; the last three copies are kept
  ([Going back](docs/help/upgrading.md#going-back),
  [What happens to the database](docs/help/upgrading.md#what-happens-to-the-database)).
- **Backups**: `skirl backup` has no schedule of its own; restore needs the
  server stopped; a backup holds the password hashes, the hashed tokens and
  the private push key in clear, and one made before a delete still holds
  what was deleted
  ([What a backup holds](docs/help/backup.md#what-a-backup-holds),
  [Restoring](docs/help/backup.md#restoring),
  [What a backup taken before a delete holds](docs/help/backup.md#what-a-backup-taken-before-a-delete-holds)).
- **No update check**, so Skirl never tells you a new release is out: watch
  the repository's releases
  ([Nothing else](docs/help/privacy.md#nothing-else)).

### Installing

- **With Docker**: the image is `ghcr.io/homelabza/skirl`, for amd64, arm64
  and arm/v7. The README's quick start is one `docker run`;
  [the installation guide](docs/install.md) has one complete path for each
  setup: at home with no proxy, a Cloudflare Tunnel, a Traefik you already
  run, Caddy, nginx. Which tags exist, and how to pin the image by its
  digest: [Images and tags](docs/install.md#images-and-tags).
- **Without Docker**: the archive for your machine from the release (Linux,
  macOS, Windows), checked against `SHA256SUMS`, and on Linux the systemd
  unit in `deploy/`: [The binary with
  systemd](docs/install.md#the-binary-with-systemd),
  [Checking a download](docs/install.md#checking-a-download).
- Then open the address: the setup wizard asks for the setup token Skirl
  printed in its log, creates your admin and checks the rest
  ([Before the first admin exists](docs/install.md#before-the-first-admin-exists)).
  Phones and browsers allow notifications only over HTTPS, so for real use
  put Skirl behind a proxy with a certificate, or a tunnel
  ([Behind a reverse proxy](docs/reverse-proxy.md)).
- Coming from ntfy: change the address in your tools and give them a token
  ([ntfy's apps and tools](docs/help/ntfy-apps.md)).
- Every path but the Cloudflare Tunnel is followed in CI on Ubuntu 26.04
  LTS, with Ubuntu's Docker, Caddy and nginx. The nginx and Caddy examples
  log no query string, receipt code, file link or request header, and the
  nginx one leaves the file size to Skirl
  ([What the proxy logs](docs/reverse-proxy.md#what-the-proxy-logs)).
- Questions and bug reports: GitHub issues, or support@skirl.app without a
  GitHub account ([Getting help](README.md#getting-help)).
