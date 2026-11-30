# ntfy's apps and tools

ntfy is another notification server. Skirl understands the way ntfy's apps and tools send and read messages, so ntfy's Android app, its iPhone app, its command-line tool and most programs made for ntfy work with Skirl once you give them your Skirl's address, `https://notify.example.com`, instead of ntfy's.

You do not need any of them. Skirl's own app, the web app on your phone's Home Screen, gets notifications, keeps read and unread the same on all your devices and shows which device got each message: [Phones and browsers](phones.md).

## What works

| | Works with Skirl | Does not |
|---|---|---|
| ntfy's Android app | Adding Skirl's topics, signing in, instant delivery, sending from the app, pictures, buttons | UnifiedPush |
| ntfy's iPhone app | Reading while the app is open, sending | Notifications while the app is closed |
| ntfy's command-line tool | Sending and reading, with a token or a password | E-mail and phone calls; its commands for running an ntfy server |
| Programs made for ntfy | Sending and reading by changing the address | E-mail and phone calls |

## The ntfy Android app

### Adding your Skirl's topics

1. In the app, subscribe to a topic: type the topic's name, turn on **Use another server** and type your Skirl's address, `https://notify.example.com`.
2. If the topic is not public, the app asks for a user name and password: give your Skirl user name and password.

The app keeps one connection open to your Skirl for all its topics there and gets each message the moment it is sent, without going through ntfy.sh or Google. Sending from the app works too, with title, tags, priority, a delay, a link and a file; pictures show in the app, and buttons and deleted or cleared messages work as on an ntfy server.

### Signing in with a token

The app signs in with a user name and password. To use a token instead, so your password is not saved on the phone:

1. In Skirl, **Settings → Access tokens → New token**: tick **Read messages** (and **Send messages** if you send from the app), then **Create token** and copy it: [Tokens and access](tokens.md#making-a-token).
2. In the app, **Settings → Advanced → Custom headers**: add, for your Skirl's address, the header `Authorization` with the value `Bearer tk_replace_with_your_token`.
3. Leave the user name for that server empty: the app does not let you add this header for a server that has a user.

A token limited to one topic works only if the app reads no other topic from your Skirl: the app reads them all over its one connection, and Skirl refuses the whole connection when the token may not read one of them.

### When it stops working

- **A wrong saved password.** The app tries again and again, and each try counts as a failed sign-in from the phone's address. After 10 in 10 minutes Skirl refuses that user name's password from that address for the rest of the 10 minutes, the right one too, and tokens from that address as well; every device behind the same home router shares the address, but other people there still sign in with their own passwords. Correct the password in the app: [Rate limits](rate-limits.md#wrong-passwords).
- **UnifiedPush.** Skirl does not support it. If other apps on the phone use UnifiedPush through ntfy and your Skirl is the ntfy app's default server, the app adds a topic Skirl does not know to its connection, and Skirl refuses the whole connection: no topic on your Skirl gets messages any more. Keep another default server in the ntfy app, or do not use UnifiedPush with it.
- **Access taken away.** When the password or token the app uses stops working (changed, revoked, the person disabled), or the access to one of its topics is taken away, Skirl ends the app's connection at once and refuses it again until the app is given what it needs.
- **After Skirl restarts**, the app's usual connection comes back at once; a WebSocket connection (an option in the app) can take up to three minutes.
- **Every open connection counts** against the open subscriptions a person or an address may have: [Rate limits](rate-limits.md).

## The ntfy iPhone app

While the app is open it works: add your Skirl's topics with **Use another server** and your Skirl's address, sign in with your user name and password, see new messages when the list opens or you pull to refresh, and send.

While it is closed, notifications from Skirl come late or not at all. ntfy's iPhone app learns of new messages at once only through ntfy.sh, which an ntfy server tells about each message (its "upstream" setting); Skirl tells no one ([Privacy](privacy.md)). ntfy's own documentation says that without it, delivery "can take hours".

Use Skirl's own app on the Home Screen instead: <!-- device: docs/testing/devices.md#ios-version -->it gets notifications on iOS 16.4 and later ([Phones and browsers](phones.md#on-an-iphone-or-ipad)).

## The ntfy command-line tool

ntfy's tool sends and reads with a token. Put your Skirl's address and a token in its settings file, `client.yml`: on Linux `~/.config/ntfy/client.yml` (`/etc/ntfy/client.yml` for root), on macOS `~/Library/Application Support/ntfy/client.yml`, on Windows `%AppData%\ntfy\client.yml`.

```yaml
default-host: https://notify.example.com
default-token: tk_replace_with_your_token
```

The token must be allowed to send to the topic, to read it, or both: make it in **Settings → Access tokens**. Then, to send:

```sh
ntfy publish --title "Backup done" backups "Nightly backup finished"
```

To print every new message on the topic as it comes, until you stop it:

```sh
ntfy subscribe backups
```

To run a command for each message (`$m` is the message's text):

```sh
ntfy subscribe backups 'notify-send "$m"'
```

Without the settings file, give the whole address, `https://notify.example.com/backups`, in place of `backups`, and sign in on each command with the tool's token option or with your user name and password.

The tool's e-mail and phone-call options are refused ([Error messages](errors.md#sending-messages)). Its commands for running an ntfy server (serve, user, access, token) manage an ntfy server, not Skirl: in Skirl that is the app's **Admin** pages or [the skirl commands](commands.md).

## Other programs made for ntfy

A program with an ntfy option sends to Skirl when you give it your Skirl's address and the topic, and a token: how a tool signs in is in [Tokens and access](tokens.md#signing-in-from-a-tool). Tokens look like ntfy's (they start with `tk_`), so tools that check for that take them.

Many have their own page with the exact steps, which **Connect a system** shows too: [Connecting your systems](connecting.md).

## What is different from an ntfy server

- **Topics are private until you share them.** On a new ntfy server anyone may read and send to any topic. On Skirl a new topic can be used only by the person who made it and by admins, until it is shared with people or opened to anyone without signing in: [Topics](topics.md#who-can-see-a-topic).
- **Messages are kept 30 days**, not ntfy's 12 hours, and each topic can keep them longer or shorter: the inbox is your history. Files are kept 7 days, not 3 hours.
- **Topic names do not care about capitals**: `Alerts` and `alerts` are one topic, and each program sees the spelling it used.
- **Tokens can be limited** to one topic and to reading or sending. A token can never make or extend a token: that takes the password.
- **Deleting a message removes it**, with its file, instead of leaving it for apps to hide.
- **A message belongs to whoever sent it.** Only its sender (its token, or the person), the topic's managers and admins can replace, clear or delete it; anyone else who does it with the same sequence id gets one of their own and leaves the first sender's alone. On ntfy anyone who may send can. What is sent without signing in to a topic anyone may send to stays everyone's, as on ntfy: [Who may replace, clear or delete](message-features.md#who-may-replace-clear-or-delete).
- **A file of a topic not open to read needs the password or token** of someone who may read the topic at that moment, not only its link: ntfy's Android and iOS apps send the password of the account they have for your server with each download, so they keep working; another tool gets 401 ([Who can open a file](message-features.md#who-can-open-a-file)). On a topic anyone can read, the link alone works, as on ntfy.
- **An admin's token or password does not send to a topic a member made** unless the admin chose that topic ([40375](errors.md#signing-in-and-access)).
- **A web page's pictures, frames and scripts get nothing** from the topic addresses: an `<img>` pointed at `/<topic>/publish` or `/v1/account?auth=…` is refused ([40085](errors.md#signing-in-and-access)), so a message's picture cannot act in its reader's name. An ntfy server answers them. Programs, ntfy's apps, and pages that call the addresses with `fetch`, `EventSource` or a WebSocket work as with ntfy, and files (`/file/…`) still show as pictures.
- **A button that sends a request asks first** in Skirl's app, showing where it goes ([HTTP](message-features.md#http)).
- **More names are taken** by Skirl's own pages, such as `admin`, `inbox`, `help` and `connect`, and no topic name has a dot: [Error messages](errors.md#topics).
- **Not there**: e-mail and phone calls (refused, as by an ntfy server without them), UnifiedPush, passing messages on to ntfy.sh, signing up by yourself (an admin adds people), and ntfy's own web app: Skirl has its own.

## Moving from an ntfy server

Skirl starts empty: people, access, tokens and old messages do not carry over. Set them up again:

1. **People**: **Admin → People → Add person** makes each one, with an **Initial password** you type or **Generate** and hand over ([People and roles](people.md#adding-a-person)), or use [the skirl commands](commands.md).
2. **Access** (ntfy's access lists): a topic's **Access** tab gives people the right to read or send; its **Settings** tab, **Without signing in**, says what anyone may do without signing in ([Topics](topics.md#who-can-see-a-topic)).
3. **Tokens**: make new ones. On a topic's **Send to this topic** tab, **New token** makes one that may only send there and puts it in the steps shown. Then put each new token where the old one was.
4. **Old messages** are not brought over. ntfy keeps its own until they expire, so running both side by side for a day while you move each program loses nothing.

Point each program at your Skirl's address, with its new token, and check it with **Connect a system**: [Connecting your systems](connecting.md).
