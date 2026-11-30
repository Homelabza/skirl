# Start here

Skirl takes messages from your scripts, servers and tools, keeps them in an inbox you can search, and puts them on your phone and your computer as notifications. Three things to do first, in this order.

## Turn notifications on

On this computer, open **Settings → Notifications**, press **Allow notifications**, and say yes when the browser asks. Skirl sends a test straight away, so you see one arrive.

Then do the same on your phone, at the same address. An iPhone or iPad first needs Skirl on its Home Screen: on the phone, **Settings → Notifications** shows the steps. Everything about this, including what to do when the browser says notifications are blocked: [Phones and browsers](phones.md).

## Connect the first thing that should notify you

Open **Connect a system** in the sidebar (on a phone: **Topics → Connect a system**). Pick what is sending, such as a script, Grafana, Uptime Kuma or GitHub, pick or name the topic it sends to, and follow its steps: your server's address is filled in, and **New token** makes the token it needs. The page waits until the first message arrives and says "It works." More in [Connecting your systems](connecting.md).

To see a message arrive without connecting anything, send one yourself: [Sending messages](sending.md).

## Make a topic for each kind of news

Give each kind of news its own topic: `backups` for the nightly jobs, `grafana` for alerts, `github` for builds. Subscribe to the ones you want on your devices, mute the chatty ones, or let only the urgent messages of a topic through. How: [Topics](topics.md).

Everything from the topics you subscribe to is in the **Inbox**, newest first; opening a message marks it read on all your devices. **Urgent** shows priority 4 and 5. [The inbox](inbox.md) explains the rest, search included.

## The four words to know

A **topic** is a named list of messages, such as `backups` or `grafana`; everything sent to it lands in the same place. A **message** is one thing that happened, with a title, a text and a priority from **1 Min** to **5 Urgent**. A **subscription** puts a topic in your inbox and sends its messages to your devices as notifications. A **token** is a password for scripts and tools: it can be limited to sending to one topic, so a leaked one does little harm. Your own password is for signing in here, never for a script.

## Finding things in Help

**Help** in the sidebar (on a phone: **Settings → Help**) lists every page, in three groups: Using Skirl, Connecting things and Running Skirl; the page open is marked in it, and the list scrolls to show it. **Search help** above the list looks through every page as you type, and finds a setting by its name on screen, a sender by its name, or an error by its text; a result opens the page at that heading. **Learn more** next to a setting or a step in the app opens the help for it.

Every heading has a **#** beside it: press it to copy a link straight to that heading, to send to someone.

At the foot of every Help page, **Licences** opens the licences of everything Skirl is built from ([THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md)), and the link beside it Skirl's own, the GNU Affero General Public License, version 3 ([LICENSE](../../LICENSE)). Your server serves both as plain text, the same files the release archives and the images carry.
