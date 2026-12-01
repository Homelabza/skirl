# Home Assistant

<!-- generated:setup -->
**Set this up** in the app: **Connect a system → Home Assistant** walks you through it, and each topic’s **Send to this topic** tab has the same steps for that topic. The values there are filled in with this server’s address, the topic and your user name.
<!-- end:setup -->

Home Assistant's built-in ntfy integration sends your automations' notifications to a topic. It also follows the topic, so Home Assistant sees the messages sent to it.

## Setting it up

**The general version**, with example values (the address `https://notify.example.com`, the topic `home` and the user name `your-username`): the app's, from the top of this page, have yours. There is no token to make: the integration signs in with a user name and password and makes its own.

<!-- generated:steps -->
The built-in ntfy integration signs in with your user name and password and makes its own token, "Home Assistant".

1. Settings → Devices & services → Add integration → ntfy.

2. Fill in, and leave "Verify SSL certificate" on:

   - **Service URL**: `https://notify.example.com`

3. Under Authentication, your Skirl sign-in. The token it makes shows in Settings → Access tokens.

   - **Username**: `your-username`
   - **Password**: your Skirl password

4. Add topic:

   - **Topic**: `home`
<!-- end:steps -->

Skirl's tests make the calls Home Assistant 2026.11.3's integration makes, through aiontfy 0.8.6, the library it uses: sign in, make the token, follow the topic, send. What that means for you:

- **The token it makes has the rights of the person it signs in as**: every topic they may read or send to, not only this one. It is named "Home Assistant", never expires, and is listed in that person's **Settings → Access tokens**; **Revoke** there cuts Home Assistant off. Once it has the token, the integration uses it rather than the password.
- **So sign it in as a person made for it** rather than as yourself, above all if you are an admin. An admin adds one in **Admin → People** → **Add person** ([Adding a person](people.md#adding-a-person)), then on the topic's **Access** tab adds that user name with **Can read** and **Can send**. It needs both: Home Assistant follows the topic as well as sending to it, and without read access following it is refused.
- **The server version** shows in Home Assistant only when the person is an admin: Skirl tells its version to admins only. Nothing else depends on it.

## What a message looks like

A notification has the title and message the automation gives it. As Skirl's tests send it, with no priority set:

> **Nightly backup finished**\
> pve-01 → offsite. 14 VMs, no errors.
>
> Priority 3 Default

## When nothing arrives

- **Adding the integration fails at the sign-in**: the user name or password is wrong (Skirl answers 401), or the person is disabled. Sign in to Skirl with the same two to check them. Too many wrong tries from Home Assistant's address make Skirl refuse that user name's password from it for a while, the right one too; other people still sign in: [Failed sign-ins](rate-limits.md#wrong-passwords).
- **It cannot connect**: the **Service URL** must be reachable from the machine Home Assistant runs on, and with **Verify SSL certificate** on, its certificate must be one Home Assistant trusts.
- **The topic is refused (403)**: the person has no read or no send access to it, or the topic name is misspelled. Check the topic's **Access** tab.
- **It worked, then stopped**: its token was revoked (401), the person was disabled, or their access to the topic was taken away (403). Add the integration again after fixing it: it makes a new token.

The general checks: [A sender gets no message through](troubleshooting.md#a-sender-gets-no-message-through). Every error code: [Error messages](errors.md).
