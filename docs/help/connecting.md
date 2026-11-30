# Connecting your systems

Open **Connect a system** in the sidebar. Pick what is sending, pick or name the topic it sends to, follow its steps, and stay on the page until its first message arrives and the page says "It works."

## How Connect a system works

The page has four steps. Each step is part of the page's address, so a link can start at any of them, and **Connect another** starts again.

### What is sending?

Every tool Skirl has steps for, in groups, each with one line on what you will get from it. **Search** finds a tool by its name or by what it sends ("Grafana", "backups", "pull requests"): every word you type must be in the tool's name, its line or its group.

If nothing matches, or your tool is not there, see [When yours is not listed](#when-yours-is-not-listed).

### Where should it go?

- **A new topic**: the name is suggested from the tool (`grafana`, `alerts`, `github`), with a number added when that name is taken (`grafana-2`), once your topics have loaded; it moves on if a topic of that name is made meanwhile. Change it if you like: letters, digits, `-` and `_`, up to 64. A name that is a topic already, in any mix of capitals, is never offered as new: the page says so, and **use it** picks that topic under **A topic you have** when you can both send to it and read it. Only people who may make topics see this choice ([Topics](topics.md#creating-a-topic)).
- **A topic you have**: any topic you can both send to and read. If it is not in your inbox yet, it is added, so you see the first message arrive.

If you may not make topics and have no topic you can both send to and read, the page says so: ask an admin for one.

### Set it up

The tool's own steps, with your server's address and the topic filled in. The address is the server's public address (an admin sets it in **Admin → Settings → The public address and the proxy**); until one is set, it is the address in your browser, which another machine may not be able to reach.

- **Events to send** (for the tools that send several kinds of message): tick what you want. At least one stays ticked. Your choice becomes part of the address in the steps, so after changing it, copy the address into the tool again.
- **New token** makes a token called `<topic>-publish` that may send to this topic and nothing else, and fills it into the steps. Its secret is shown only until you leave the page: copy it into the tool then. **Rotate** gives an existing token a new secret. What holds the token is filled in only with a secret the page has, so a placeholder is never shown or copied: until there is one, a box stands where a command or file holding it goes and says why, a value holding it says so, and the token's box says **None yet.** A token made earlier has no secret here either, as it was shown only once: **Rotate** gives it a new one, or **New token** makes another. More in [Tokens and access](tokens.md).
- If the topic is not in your inbox, **Subscribe** puts it there, so its first message can show on this page.

When the tool is set up, press **It is set up: wait for its first message**.

### Waiting for the first message

Send something from the tool now: most have a test button. Any message that reaches the topic after the steps were shown counts (and one from up to ten seconds before). When it arrives the page says "It works." and shows it, with **Open the topic** and **Connect another**.

If nothing has come after two minutes, the page lists the three usual reasons (the address, the token, a network that cannot reach your server) and a health check to run on the machine that sends. They are explained in [When something does not work](troubleshooting.md#a-sender-gets-no-message-through).

A topic's **Send to this topic** tab shows the same steps, events and **New token** for a topic you already have, and **Send a test message**, which sends at 3 Default. Beside it: how many devices are subscribed to the topic and, when some of them are not notified at every priority now (muted, notified only from a higher priority, in quiet hours, or failing), from which priority how many are, such as "1 device subscribed. Notified now: 1 from 4 High, so a test (3 Default) reaches none."

## Setting it up again

Each sender's help page opens with **Set this up**, which opens Connect a system at that sender, and **Open your setup** for each of your topics that sender already sends to, which opens that topic's **Send to this topic** tab with the sender picked. Both have this server's address, the topic and the token filled in: copy from there rather than from the help page, whose steps are the general version with example values.

Skirl knows which topics a sender sends to by the template it posts with (`?template=` in its address): every webhook sender here, and the Wazuh and Docker integrations, name theirs. A topic gets that sender with the first message it sends there, and keeps it. curl, Shell, Python, Apprise, Uptime Kuma and Home Assistant speak plain ntfy and name none, so their pages have **Set this up** only; any topic's **Send to this topic** tab has their steps for that topic. Only people who may send to a topic see what sends to it; a token never does.

On the **Send to this topic** tab, a sender that already sends to the topic is picked first, and says so above its steps: "Wazuh already sends to this topic", with when it last sent. Its steps carry the topic's values. A step that holds the token shows once you make one with **New token** (the token the sender uses keeps working) or **Rotate** (it stops working until the sender has the new one).

For a sender with files of Skirl's own (the Wazuh integration, so far), the tab also says which revision those files are. Their revision is a number of their own, raised only when their content changes, so an upgrade of Skirl that leaves them as they were asks for nothing:

- **The current revision**: "Its files are revision 5, the current one: nothing to repeat", with the number of the files the tab's steps install. The files on the manager said so themselves.
- **An older revision**: each revision since, what it changed, and the steps that bring the files up to date. Installing the current files once covers them all.
- **No revision**: "Its files do not say which revision they are". They are older than the first files that say, so every revision is listed, with the steps that bring them up to date.

The sender's help page lists the same revisions under **After an upgrade** ([Wazuh](wazuh.md#after-an-upgrade)).

## How to choose

- **Your tool is in the list**: pick it. Its steps are made for it and run against Skirl in Skirl's own tests, and for the tools that post their own JSON there is a template made for them: a readable title, the right priority, events you can turn off, and an alert's recovery replacing the alert.
- **It is a script or a command you write**: **curl**, **Shell** or **Python**.
- **It has an ntfy option** in its notification settings: it can send to Skirl directly ([When yours is not listed](#when-yours-is-not-listed)).
- **It only posts JSON to an address you give it** (a "webhook"): **Any webhook**.

Alerts from monitoring that are resolved, and code-hosting CI runs that pass after failing, replace the message they follow, so a topic shows what is wrong now.

## The senders

| Group | Sender | What you get |
|---|---|---|
| Scripts and commands | [curl](curl.md) | A message from one command: a quick try, or a script that has curl. |
| | [Shell](shell.md) | A function your scripts and cron jobs call when something is done or broken. |
| | [Python](python.md) | A message from a Python script, with nothing to install. |
| | [Apprise](apprise.md) | Messages from any tool that sends through Apprise. |
| Monitoring | [Uptime Kuma](uptime-kuma.md) | A message when a monitor goes down, and when it is back up. |
| | [Grafana](grafana.md) | Each alert as it fires, replaced by its message when it resolves. |
| | [Alertmanager](alertmanager.md) | Each Prometheus alert as it fires, replaced when it resolves. |
| | [Wazuh](wazuh.md) | Each alert from a level you pick: sign-ins, file changes, vulnerabilities, malware. |
| | [Docker](docker.md) | A crash, an out-of-memory kill, a failing health check or a restart loop, and when it recovers. |
| Code hosting | [GitHub](github.md) | Pushes, pull requests, issues, releases and failed workflow runs. |
| | [Gitea / Forgejo](gitea.md) | Pushes, pull requests, issues, comments and releases. |
| | [GitLab](gitlab.md) | Pushes, merge requests, pipelines, issues and releases. |
| Chat-style webhooks | [Slack-compatible](slack.md) | Messages from any tool that can post to a Slack webhook. |
| | [Discord-compatible](discord.md) | Messages from any tool that can post to a Discord webhook. |
| Something else | [Home Assistant](home-assistant.md) | Notifications from your Home Assistant automations. |
| | [Any webhook](webhook.md) | Any JSON a tool posts, as a readable message, with no template written. |

## When yours is not listed

Most tools that send notifications can send to **ntfy**, and anything that can send to ntfy can send to Skirl. Look for an ntfy option in the tool's notification settings and give it:

- the server: your Skirl address, such as `https://notify.example.com`
- the topic: its name, such as `backups`
- a token: from the topic's **Send to this topic** tab (**New token**). Where the tool asks for a user name and password instead, leave the user name empty and use the token as the password.

A tool with no ntfy option but a **webhook** (it posts JSON to an address you give it) works with **Any webhook**: it reads the title, the text, the priority and the link from the usual field names, so the message reads well with nothing written. What it looks for: [Any webhook](webhook.md).

To make it better for your tool, use **Listen for a real message** under Any webhook: send one message from the tool, click its values to say which is the title, the text and the rest, and watch the message as it will arrive. An admin then saves it as a template, and the tool's address names it: [Listen for a real message](listen.md). An admin can also write a template by hand: [Templates](templates.md).

For a template built into Skirl, **Connect a system** links to an issue form on GitHub: send a sample of what the tool posts, with its secrets taken out. Without a GitHub account, send it to support@skirl.app.

A tool that can only send email, or only to one service at an address you cannot change, cannot send to Skirl directly.
