# Topics

A topic is a named list of messages, such as `backups` or `grafana`. Its name is part of the address everything sends to: `https://notify.example.com/backups`. Subscribe to a topic to have its messages in your inbox and its notifications on your devices.

The **Topics** page lists every topic you can use, subscribed or not, with **Subscribe** or **Unsubscribe** beside each. A topic marked **Send only** is one you may send to but not read.

## A topic's page

The top of a topic's page says what it is: its name, its **Name shown**, who can see it without signing in, how many devices are subscribed to it (every device of everyone who has it in their inbox and may read it, whatever priority each is notified from), how long it keeps messages, **Send only** if you may send but not read, and for admins **Run by** and the member who made and runs it, whom an admin's tokens do not send to unless chosen ([Who can see a topic](#who-can-see-a-topic)). Next to that are **Subscribe** or **Unsubscribe** and, once you subscribe, **Mute** and **Notify me from priority**.

Below are tabs, each for the people who may use it:

| Tab | Who has it | What it is for |
|---|---|---|
| **Messages** | Everyone who may read the topic | Its messages, the filters and **Mark all read** ([The inbox](inbox.md#filters)), and a form to send one if you may send ([Sending messages](sending.md#from-the-app)) |
| **Send to this topic** | Everyone who may send to it | The steps to connect a tool or script to this topic, with a token: [Connecting your systems](connecting.md). A sender that already sends here is picked first, with what to repeat after an upgrade: [Setting it up again](connecting.md#setting-it-up-again) |
| **Access** | Admins and the person who made it, until an admin removes them | [The Access tab](#the-access-tab) |
| **Settings** | Admins and the person who made it, until an admin removes them | [The Settings tab](#the-settings-tab) |

"This topic does not exist, or you cannot use it." means what it says: the two look the same to anyone who is not an admin. Someone who may make topics can still tell that a name is taken: sending to a free name makes the topic, and sending to one that is taken is refused.

## Creating a topic

- **From the Topics page**: the **New topic** form (also behind **+ New topic** in the sidebar). Type a name in **Topic**, write a first message and press **Send**. The message makes the topic, you are subscribed to it, and its page opens.
- **From Connect a system**: pick what is sending, then **A new topic**, and change the suggested **Topic name** if you like. This makes the topic without a message: [Connecting your systems](connecting.md).
- **From a script**: send to a name that does not exist yet, with a token that may send to every topic. A token limited to one topic cannot make topics.

Admins can always make topics. Everyone else can when allowed: new people are, unless an admin changed that in **Admin → Settings → New topics and people**, and an admin can allow or stop each person in **Admin → People** ([People and roles](people.md)). Someone who may not make topics does not see **+ New topic**, and a message to a new name is refused with 403.

A new topic is **Private** and keeps messages for 30 days, unless an admin changed those defaults in **Admin → Settings → New topics and people** ([Admin settings](admin-settings.md)). The person who made it may read and send there.

## Topic names

A name is 1 to 64 letters, digits, `-` and `_`, such as `backups`, `pve-01` or `alerts_uptime`. Capitals do not make a different topic: `Backups` and `backups` are the same one, and it keeps the spelling it was made with.

These names belong to Skirl and are refused: `api`, `v1`, `app`, `assets`, `static`, `fonts`, `setup`, `m`, `docs`, `file`, `account`, `settings`, `login`, `signup`, `metrics`, `admin`, `inbox`, `topics`, `search`, `install`, `connect` and `help`. The app says "That topic name is reserved. Pick another."; a script gets 400 with "topic name is not allowed". A name with other characters gets "topic invalid".

A topic can also have a **Name shown**, such as "Nightly backups", next to its name in lists: set it on the topic's **Settings** tab.

## Who can see a topic

New topics are private: only the people given access, and admins, can read or send. **Without signing in**, on the topic's **Access** tab or its **Settings** tab, can open it up:

| Without signing in | What it means |
|---|---|
| **Private** | Only the people listed, and admins, can read or send. |
| **Anyone can read** | Anyone can read without signing in; only the people listed can send. |
| **Anyone can send** | Anyone can send without signing in; only the people listed can read. What is sent without signing in is everyone's: anyone who can send can delete it. |
| **Public** | Anyone can read and send without signing in. What is sent without signing in is everyone's, as with **Anyone can send**. |

"Anyone" means anyone who can reach your server and knows the topic's name: no password or token is needed. Open a topic only when that is what you want. The files sent with its messages go to the same people: on a topic anyone can read, to anyone with a file's link; on the others, only to someone who may read the topic at that moment ([Who can open a file](message-features.md#who-can-open-a-file)). A message sent there with a token or by a person still belongs to its sender: only they, the topic's managers and admins can replace, clear or delete it ([Who may replace, clear or delete](message-features.md#who-may-replace-clear-or-delete)). People with an account see the open topics on their **Topics** page and can subscribe to them.

Admins can always read everywhere, and send from the app. An admin's token or password (a script, a tool, an ntfy app) sends to a topic that someone else made and runs only once the admin chose that topic: by being on its **Access** tab with **Send**, or with a token limited to it. Otherwise it is refused with [40375](errors.md#signing-in-and-access), so a member who made `docker` or `grafana` before the admin's integration first sent there does not silently receive what it sends. Tokens never have more rights than the person they belong to: [Tokens and access](tokens.md).

## The Access tab

Admins and the person who made the topic have this tab and **Settings**. The person who made it is marked **Runs this topic**.

**People** lists who may read and send when signed in. Tick or untick **Read** and **Send** to change it, or press **Remove**. To add someone, type their user name in **Add a person**, choose **Can read**, **Can send** or both, and press **Add**. "No one has that user name." means the name is wrong (admins get a list to pick from).

- Giving someone **Read** puts the topic in their inbox, with the messages already there counted as read.
- Taking **Read** away takes it out of their inbox, unless the topic is open to read without signing in. It applies at once to what they have open too: their app's live updates, and an ntfy app or script reading the topic as them, get nothing more from it. Making the topic less open (**Private** from **Anyone can read**, say) does the same for those reading it without signing in.
- An admin's **Remove** on the person who made the topic also takes the topic from them: from then on only admins have its **Access** and **Settings** tabs and **Listen for a real message**, and what that caught is forgotten. Adding them back gives them only what you tick, never the topic again. The person who made a topic removing themselves keeps running it.

**Without signing in** is the choice from [Who can see a topic](#who-can-see-a-topic). A change here applies as soon as you pick it.

## The Settings tab

- **Name shown**: shown next to the topic's name in lists. Optional, one line of up to 128 bytes, without control characters.
- **Keep messages (days)**: 1 to 3650. It applies to messages sent from now on; those already there keep the time they were given ([How long messages are kept](#how-long-messages-are-kept)).
- **Without signing in**: the same choice as on the **Access** tab.

Press **Save**: the form says "Saved." **Delete topic** is below: [Deleting a topic](#deleting-a-topic).

## Subscribing

Subscribing puts a topic in your inbox and in the sidebar, counts its unread messages and sends its notifications to your devices. Press **Subscribe** on the **Topics** page or on the topic's page. Messages already in the topic count as read; only new ones are unread.

**Unsubscribe** takes it out of your inbox and stops its notifications. The topic and its messages stay, and you can still open it from the **Topics** page.

You are subscribed by yourself to a topic you make, to one you are given **Read** on, and to one you pick in **Connect a system**.

## Muting

On the page of a topic you subscribe to, **Mute** stops its notifications:

- **For 1 hour**
- **For 8 hours**
- **Until I turn it back on**

The page then says "Muted until 14:00" (or the day and time) with **Unmute**. Its messages still arrive in your inbox and count as unread; nothing is sent later. Muting is yours alone, and applies to all your devices.

On a phone these controls are behind the **Notifications** button at the top of the topic's page, which says how the topic is set ("Every message", "From priority 4 High", "Muted until 14:00"). It opens a sheet with **Mute**, **Notify me from priority** and **Unsubscribe**; **Done** closes it.

## Notify me from priority

**Notify me from priority**, next to **Mute**, sends you notifications only for messages at or above a priority:

| Choice | Notifies you of |
|---|---|
| **1 Min** | Every message |
| **2 Low** | Priority 2 to 5 |
| **3 Default** | Priority 3 to 5 |
| **4 High** | Priority 4 and 5 |
| **5 Urgent** | Priority 5 |

A message sent without a priority counts as 3. The others still arrive in your inbox. Like muting it is yours alone, for all your devices. To silence everything at night instead, use quiet hours: [Your settings](your-settings.md#quiet-hours).

An opened message's delivery lines say when a notification to one of your devices was skipped, and why: [Delivery and the delivery log](delivery.md).

## How long messages are kept

Each topic keeps its messages for a number of days: 30, unless an admin changed the default for new topics or someone changed it on the topic's **Settings** tab. The topic's header says it: "Keeps messages 30 days". After that a message is gone, from the inbox and from search.

A change applies to messages sent from then on. Files sent with messages are kept for 7 days unless an admin changes it, and never longer than their message: [Attachments](message-features.md#attachments).

## Deleting a topic

The topic's **Settings** tab ends with **Delete topic**. Type the topic's name in **Type backups to confirm** (with the topic's own name) and press **Delete topic**.

It removes the topic for everyone, with its messages and files, everyone's access to it, their subscriptions and the tokens limited to it, and cannot be undone. Notifications still on their way for its messages are not sent. Anything still sending to it gets an error, or makes a new, empty topic of that name if its token may make topics. A topic made again under the same name starts with nothing of the old one: no access, subscriptions, read state, mutes, scheduled messages or messages caught by [**Listen for a real message**](listen.md).

Admins, and the person who made the topic (until an admin removes them from it), may change or delete it.
