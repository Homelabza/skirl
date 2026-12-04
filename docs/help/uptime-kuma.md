# Uptime Kuma

<!-- generated:setup -->
**Set this up** in the app: **Connect a system → Uptime Kuma** walks you through it, and each topic’s **Send to this topic** tab has the same steps for that topic. The values there are filled in with this server’s address, the topic and the token.
<!-- end:setup -->

Uptime Kuma sends a message to the topic when a monitor goes down, and another when it is back up, through the ntfy notification it has built in.

## Setting it up

**The general version**, with example values (the address `https://notify.example.com`, the topic `uptime` and the token `tk_replace_with_your_token`): the app's, from the top of this page, have yours, and **New token** there makes the token.

<!-- generated:steps -->
Settings → Notifications → Set Up Notification, then these values. Its Test button sends "Skirl Testing".

- **Notification Type**: ntfy
- **Friendly Name**: Skirl
- **ntfy Topic**: `uptime`
- **Server URL**: `https://notify.example.com`
- **Priority**: 3
- **Priority for DOWN-events**: 4
- **Authentication Method**: Access Token
- **Access Token**: `tk_replace_with_your_token`
<!-- end:steps -->

Skirl's tests send exactly what Uptime Kuma 2.5.12 sends with these values: its **Test** message, a monitor going down and coming back up. In Uptime Kuma's form:

- **Server URL** is your server's address alone. Uptime Kuma's own note under it says the same: "Server URL should not contain the nfty topic". With the topic in it, each message arrives as a line of raw JSON.
- **Priority** is for the **Test** message and for Up messages; **Priority for DOWN-events**, below it, is for Down messages. Both start at **5 Urgent**. As above, a monitor going down is **4 High** and the rest **3 Default**: Down messages show under **Urgent** in the inbox, Up and Test ones do not ([Title, priority and tags](sending.md#title-priority-and-tags)). Set **Priority for DOWN-events** to 5 for the highest.
- **Test** sends "Skirl Testing" (the **Friendly Name** and "Testing") and shows "Sent Successfully." when Skirl takes it.
- A notification sends nothing for a monitor until the monitor uses it. Tick **Default enabled** for monitors you add from now on and **Apply on all existing monitors** for the ones you have, then **Save**; or tick it under **Notifications** on a monitor's edit page.

An Up message is a message of its own: it does not replace the Down one. Uptime Kuma 2.5.12's ntfy notification sends no sequence ID, and has no setting for one. A monitor's tags arrive as the message's tags, and a monitor with an address gets a button that opens it ([Action buttons](message-features.md#action-buttons)).

With the topic grouping repeats, as it does unless changed ([Grouping repeats](topics.md#grouping-repeats)):

- Uptime Kuma's **Resend Notification if Down X times consecutively** reminders ring only when they are further apart than the topic's **Quiet time** (15 minutes unless changed). Sent more often, each joins the first Down's notification, which counts it, instead of ringing.
- A monitor that goes down again within the quiet time after it came back up does not ring: its second Down joins the first one's group. For monitors that do that, shorten **Quiet time** on the topic's **Settings** tab, or turn **Group repeats** off.

## What a message looks like

A monitor called NAS going down, as Skirl's tests send it:

> **🔴 NAS Down [Uptime-Kuma]**\
> connect ECONNREFUSED 10.0.0.5:5000
>
> Priority 4 High · Tags: home · Button: Open NAS

Coming back up:

> **🟢 NAS Up [Uptime-Kuma]**\
> 200 - OK
>
> Priority 3 Default · Tags: home · Button: Open NAS

The **Test** button's message, for a topic called `uptime`:

> **🧪 uptime [Uptime-Kuma]**\
> Skirl Testing
>
> Priority 3 Default

The circles and the test tube are Uptime Kuma's tags `red_circle`, `green_circle` and `test_tube`, shown as emoji.

## When nothing arrives

Press **Test** first. When sending fails, Uptime Kuma shows the error, and its end is Skirl's answer:

```text
(HTTP 401 Unauthorized) {"code":40101,"http":401,"error":"unauthorized"}
```

- **HTTP 401**: the **Access Token** is wrong, revoked or expired. Make a new one with **New token**, or **Rotate**, and paste it in again.
- **HTTP 403**: the token may not send to this topic (it is limited to another one, or **ntfy Topic** is misspelled), or **Authentication Method** is **None**, so no token is sent.
- **HTTP 429**: too many messages too fast, or too many failed sign-ins from Uptime Kuma's address: [Rate limits](rate-limits.md#failed-sign-ins). A wrong token that Uptime Kuma keeps sending counts as failed sign-ins.
- An error with no HTTP status (a name it cannot find, a refused connection, a timeout, a certificate it does not trust): Uptime Kuma cannot reach the **Server URL** from where it runs.

**Test** works but a monitor sends nothing: the notification is not ticked on that monitor. Messages arrive as raw JSON: the topic is in **Server URL**.

The general checks: [A sender gets no message through](troubleshooting.md#a-sender-gets-no-message-through). Every error code: [Error messages](errors.md).
