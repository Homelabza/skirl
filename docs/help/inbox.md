# The inbox

The inbox holds every message from the topics you subscribe to, newest first, grouped by day. A message stays unread until you open it, and the number next to **Inbox** in the sidebar is how many are waiting. Open a message by clicking or tapping it. Older messages load as you scroll down; **Load more** at the end does the same.

## Unread and read

An unread message says **Unread** above its title; read ones are dimmer. Unread messages are counted next to **Inbox** and next to each topic in the sidebar, at the top of the inbox ("4 unread across 3 topics", the topics that hold them; a phone shows the count alone), <!-- device: docs/testing/devices.md#badges -->and on the app's icon where the device shows a count ([Sound and badges](phones.md#sound-and-badges)).

A message becomes read when you:

- **open it** in the list (click or tap the row);
- open it from a notification or a message link: it opens in its topic, already open ([Message links](#message-links));
- open its link: the title, when the message has one, or **Open link** ([Links and Click](message-features.md#links-and-click));
- press one of its buttons that is set to mark it read ([Action buttons](message-features.md#action-buttons));
- press **Mark all read**;
- choose **More → Mark read** in the opened message.

**More → Mark unread** makes it unread again. A sender can also mark a message read for everyone who follows the topic ([Clearing and deleting](message-features.md#clearing-and-deleting)).

Scrolling past a message does not mark it read, and neither does a notification arriving. Read is the same on all your devices: a message you open on your phone shows as read on your computer straight away.

When you subscribe to a topic that already has messages, those count as read: only what arrives afterwards is unread. A topic you make yourself starts with its first message unread. A message that is replaced by a newer version ([Replacing a message](message-features.md#replacing-a-message)) is unread again.

A group of repeats counts once, however many messages it holds: it is unread while its newest message is, opening it marks every message of it read, and a repeat that arrives afterwards makes it unread again ([A group of repeats](#a-group-of-repeats)).

### Mark all read

**Mark all read**, next to the filters, marks everything up to the newest message in the list as read: in the inbox, in every topic you subscribe to; on a topic's page, in that topic only. Messages that arrive afterwards stay unread. It is greyed out when nothing is unread.

## Urgent

**Urgent** in the sidebar (or the **Urgent** filter) shows the messages of priority 4 and 5, read or not. The number next to it counts the unread ones.

Every message shows its priority as a numbered square on the left: 5 is filled in, 4 is outlined, 1 to 3 are plain. Priority 5 messages are also marked **Urgent** above the title and stand out in the list, priority 4 ones say **High**. A message sent without a priority counts as 3. Sending with a priority: [Sending messages](sending.md#title-priority-and-tags).

## Filters

The buttons above the list choose what it shows:

| Filter | Shows |
|---|---|
| **All** | Every message |
| **Unread** | Messages you have not opened |
| **Urgent** | Priority 4 and 5, read or not |
| **Scheduled** | On a topic's page only, for people who may send there: messages waiting to be sent later; only your own if you may not read the topic ([Scheduled delivery](message-features.md#scheduled-delivery)) |

The filter is part of the page's address (`/inbox?filter=unread`), so a bookmark or a reload keeps it.

## Search

Type in **Search** at the top of the sidebar (on a phone, the **Search** tab). The results show as you type, newest first, with the words found marked. Search looks in the titles, texts and tags of the messages in your inbox, that is, in the topics you subscribe to.

### How search reads what you type

| You type | It finds |
|---|---|
| `disk full` | Messages with both words, in any order, anywhere in the title, text or tags |
| `disk ful` | The same: the last word may be the start of a word |
| `dis full` | Nothing: only the last word may be cut short; the others must be whole words |
| `cafe` | "Café" too: capitals and accents do not matter |
| `pve-01` | "pve-01", "pve 01" and "pve_01": punctuation separates words |
| `disk OR banana` | Only messages with all three words: there are no operators |

Every word you type must be in the message. Quotes, `OR`, `NOT`, `*` and the like are searched for as words, not read as instructions, and a word with no letter or digit in it (such as `!!`) is left out.

Search does not look in topic names, in topics you do not subscribe to, in the earlier versions of a replaced message, or in messages scheduled for later. It does look in every message of a group of repeats: each one that matches is a result of its own, which says **One of 375 in its group**, and opened, **The other 374 in its group** shows the rest ([A group of repeats](#a-group-of-repeats)).

A search is at most 8 words and 200 bytes (200 letters of plain text, fewer with accents or emoji). A longer one is not sent: under the search box it says **Search for up to 8 words.** or **Search for up to 200 bytes of text.**, and the list **Shorten the search to see what matches.**

The search is in the page's address too (`/search?q=disk`), so a link to it opens the same results.

### When a search is cut short

One search looks at the newest 10,000 messages that match, in your topics, and stops after 2 seconds, so a search costs the server what your topics hold and never holds up everyone else. When it stops there before it has seen every match, the list ends with **Search cut short**:

- **… Load more looks further back.** Older matches may be left: **Load more** (or scrolling to the end) goes on from where it stopped.
- **… Add a word, or search in one topic, to narrow it.** It ran out of time. A word more, or a search from a topic's page, finds fewer matches and finishes.

The words a search must look through grow with every message: a word in almost every message (`alert`, the name of a host) makes for a slow search, a rarer one for a quick one. Each person runs one search at a time, and the server two at once; one that cannot start within 2 seconds says **The server is busy with other searches.** with **Search again**.

## An opened message

Opening a message shows its whole text and, where it has them, its file or picture, its buttons and its earlier versions ([Message features](message-features.md)). Below them:

- one line per device of yours, saying whether the notification reached it ([Delivery and the delivery log](delivery.md));
- the full date and time;
- **More**, with **Mark read** (or **Mark unread**), **Copy link to message** and, if you may delete it, **Delete** ([Deleting a message](#deleting-a-message)).

The topic's name above the title opens the topic.

### Message links

**More → Copy link to message** copies the message's own address, such as `https://notify.example.com/m/Vm2JRh3N4vOm`. Opening it (after signing in, if needed) shows the message open in its topic, under **Linked message** when it is older than the list shows at first, and marks it read. Tapping a notification opens the same address.

Someone who may not read the topic, or a message that no longer exists (deleted, or older than the topic keeps messages), shows "This message does not exist any more, or you cannot read it."

### Deleting a message

**More → Delete** removes the message for everyone who follows the topic, not just for you. It asks first: **Delete this message?** with what goes. **Delete** removes it; **Cancel** leaves it.

- Every version of it goes, and its file ([Replacing a message](message-features.md#replacing-a-message)).
- It disappears from everyone's open inbox and topic page straight away. Apps and scripts that subscribe to the topic the ntfy way get a `message_delete` event, as from a delete sent with curl ([Clearing and deleting](message-features.md#clearing-and-deleting)).
- Its notification goes from the phones and computers it went to: straight away in Chrome, Edge and Firefox; in Safari and on an iPhone or iPad, when the next notification arrives or Skirl is opened there ([A notification already showing](message-features.md#a-notification-already-showing)).
- It cannot be brought back.

**Delete** is there for the message's sender (you, or one of your tokens), the topic's managers (the person who made it) and admins, as long as they may send to the topic. Someone who may only read it, or who may send but did not send it, does not get it ([Who may replace, clear or delete](message-features.md#who-may-replace-clear-or-delete)). A message sent without signing in to a topic anyone may send to can be deleted by anyone who may send there.

## A group of repeats

When the same notification keeps arriving in a topic, the list shows it as one row: its newest message, with **×375** (how many there are) before the title, the newest text, and when the first and the last of them arrived: "First seen 14:02 · last seen 14:44". One message on its own has no count. When repeats are grouped, and when they start a new group: [Grouping repeats](topics.md#grouping-repeats).

- **Opening it** opens the newest message as any message opens, and under it **The other 374 in this group**: every other message of the group, newest first, each with its time to the second and its text. Open one to see the rest of it: its file and buttons, its delivery lines, and **More**, with **Copy link to message** and **Delete** for that message alone. **Load more of this group** shows older ones.
- **Unread**: the group counts once, and opening it marks all of it read; **More → Mark unread** on the row makes the whole group unread again.
- **While it repeats**, the count, the last time and the text change as each repeat arrives, and an open group stays on the message you opened, with the new ones added at the top of the list under it.
- **Deleting** one message takes only that one: the count goes down, and if it was the newest the next newest takes the row.
- **A notification of the group** opens its newest message, with the group under it. If more repeats arrived after the notification was last updated, the message it shows is under **Linked message**, with **One of 375 in its group** and **The other 374 in its group**, and the group's row, with its count as it is now, is below.

## What follows you between devices

Sign in on another computer or phone and most of Skirl is as you left it. Changes show on your other open devices straight away.

| Kept for you on the server: the same on every device | Kept in this browser only |
|---|---|
| Which topics you subscribe to | Whether notifications are on: each browser and phone turns them on for itself |
| What is read and unread | The theme (Dark, Light or System) |
| Mute and **Notify me from priority**, per topic | A banner you dismissed |
| Quiet hours | On an iPhone, **Keep using it in Safari without alerts** |
| Your access tokens and your password | |
| The list of your devices | |

Filters and searches are not saved: they are in the page's address, and last as long as the page or the bookmark.

## Banners and prompts

These appear at the top of the inbox until you act on them or press **Dismiss**. A dismissed banner stays away in this browser only.

- **Get alerts on this device, even when Skirl is closed.** Notifications are not on in this browser yet. **Set up** opens **Settings → Notifications** ([Phones and browsers](phones.md)). On an iPhone or iPad in Safari it says **Add Skirl to your Home Screen to get alerts on this iPhone.** instead.
- **Notifications need HTTPS; this server is on plain HTTP.** Browsers send notifications only to sites reached over HTTPS. **Why** explains; whoever runs the server has to put it behind HTTPS.
- **Setup is not finished** (admins only): the connection test and a test notification are still to do. **Continue setup** goes back to where the setup was left.

### New version of Skirl

After the server is upgraded, a bar says **New version of Skirl.** with **Reload**. Press it to switch the open page to the new version now. If you leave it, the new version starts the next time Skirl is opened after all its tabs and windows were closed. Skirl's code that handles notifications updates by itself when Skirl is opened, without waiting for the bar ([Skirl's code on each device](phones.md#skirls-code-on-each-device)). The bar appears only where Skirl is reached over HTTPS (or on `localhost`).

## An empty or failed list

- **No messages yet.**: the topics you subscribe to have no messages. **Connect a system** sets up the first thing that sends ([Connecting your systems](connecting.md)).
- **No topics yet**: you subscribe to no topic. The page shows how to send a first message only where you may: with curl, to a topic you may send to and read (subscribe to it there to have its messages here). With none, whoever may make topics is shown the form that makes one ([Topics](topics.md#creating-a-topic)), and an admin also a curl to a free name, which makes it; anyone else is told to ask an admin for a topic, and is not offered **Connect a system**, which needs one. Whoever may make topics has the form either way. Topics you may read but do not follow are listed on the **Topics** page.
- **Nothing unread. You are all caught up.** and **Nothing urgent.**: the filter shows nothing; **All** shows everything again.
- **Messages could not be loaded.** and why: **The server did not answer.** (this device is offline, Skirl is stopped or restarting, or the proxy in front of it is down), or what the server refused. **Try again** asks once more. A list that has loaded is never replaced by it: if a later update fails, the messages stay and a line above them says **Not up to date.**, why, and **Try again** ([When the app cannot reach the server](errors.md#when-the-app-cannot-reach-the-server)).
- **Not up to date: the server is limiting requests for a moment.**: your requests reached your allowance (a script of yours using it, say). The messages stay, new ones still arrive, and the page catches up by itself in the time it says ([When Skirl's pages meet the limit](rate-limits.md#when-skirls-pages-meet-the-limit)).
