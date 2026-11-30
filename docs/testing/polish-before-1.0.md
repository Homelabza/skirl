# Polish before 1.0.0

The round before 1.0.0 starts from this list. It holds what the two walk-throughs of the first release candidate (the RC1 round) found and left open. The owner's last pass in that round fixed the findings that gave wrong information. These lines were kept back on purpose. They are small, cosmetic or wording only, and none of them makes Skirl say something untrue.

Each line names its page first. Where the walk-through found the cause, it follows in brackets.

## Connect and a topic's Send tab
- **/connect?sender=curl, the "Set up curl" card while waiting and once it works:** about 190 px of empty space (`.send { flex: 3 1 520px }` in `console.css` becomes a height inside Connect's column-flex step).
- **/connect?sender=docker:** the two alternative forms are numbered as steps 1 and 2.
- **Connect and a topic's Send tab, code boxes:** the label says "shell", where Help, Docker's steps and the inbox say "sh" (`web/src/topic/snippets.ts`).
- **A topic's Send tab → Any webhook, the capture panel:** "For 15 minutes Skirl keeps the webhook bodies … or after 24 hours." reads as two keeping times (`web/src/topic/CaptureBuilder.tsx`).
- **A topic's Send tab, field rows:** Copy is plain text, and the address row's Copy wraps under the address. See also "Copy is styled four ways" below.

## Inbox and topics
- **/inbox, the composer:** the Topic placeholder "alerts-uptime" names an existing topic, which the person may only be able to read (`web/src/components/Composer.tsx`).
- **/inbox, the empty state's example:** it always sends "Backup finished", whatever the topic (`web/src/routes/Inbox.tsx`).
- **/inbox:** "Mark all read" is grey text beside the bordered filter chips.
- **A topic's page on a phone:** the header is drawn without the Notifications button, then shifts when that button's code arrives (`web/src/routes/TopicPage.tsx`, `lazy()` with `Suspense fallback={null}`).
- **A topic's page on a phone:** the tab underline runs about 8 px past the content edge.

## Settings
- **Settings → Notifications:** "Get alerts on this device." is larger than the page title.
- **Settings → Notifications, and Help → Phones' table:** "This device is receiving" has no full stop, unlike the other states.
- **Settings → Access tokens:** "Rename" is grey text beside the bordered Rotate and Revoke.
- **Settings → Access tokens:** the group label "IT MAY" sits 2 px right of the other labels.

## Admin
- **Admin → Overview against Admin → Diagnostics:** the same Devices check is a red ⊗ on one and an amber ⚠ on the other.
- **Admin → Diagnostics, the cards:** some second lines start in lower case ("nothing published in the last 24 hours", "the device list could not be read"), others with a capital (`web/src/setup/diagnosticsCards.ts`).
- **Admin → Diagnostics:** "Save proxy settings" stays enabled while nothing has changed, where "Save address" is disabled (`web/src/setup/ServerSettings.tsx`).
- **Admin → Diagnostics:** "Copy install link" is a primary button.
- **Admin → Settings:** units are written two ways. "Keep messages (days)" puts the unit in the label, while Attachments and Scheduled delivery put "hours" beside the field.
- **Admin → Templates → a template, on a phone:** the group labels "BUTTONS (UP TO 3)" and "EVENTS A SENDER CAN CHOOSE" sit 2 px right of the other labels.

## Setup
- **/setup:** step 3's button reads "Test again" and step 4's "Check again" (`web/src/setup/StepConnection.tsx`, `StepPush.tsx`).
- **/setup, light theme, on a phone:** the step spinners nearly vanish, a pale amber ring on near-white.
- **/setup:** "Copy link" is an outlined button.

## Help
- **Help on a phone (errors, configuration, admin-settings, diagnostics, alertmanager, gitea, github, gitlab, grafana, inbox, message-features, ntfy-apps, people, phones):** table cells break words into fragments. Error codes stand one digit to a line, and names split, as in "--bas e-url" and "Envir onm ent" (the phone block of `web/src/styles/help.css`, `overflow-wrap: anywhere`).
- **Help, "It prints" boxes (sending, backup):** output breaks inside words, as in "backu / ps" and "skirl-2026-12- / 01.tar.gz" (`.help-md .code-output .code { overflow-wrap: anywhere }` in `help.css`).
- **Help on a phone, a heading that wraps:** its "#" floats at the right edge. One-line headings are fine.
- **Help search (/help?q=restart):** excerpts quote code lines ("restart: unless-stopped", a curl `-H` line) and flattened table rows. "Delivery and the delivery log › server restarted" has no excerpt.
- **Help → Delivery and Help → Phones, headings:** the heading font draws straight quotes as two closing quotes, as in 'How ”received” is confirmed'. Changing a heading must keep its anchor working.
- **Help → Message features, dark theme:** the `heavy_check_mark` ✔ is nearly invisible. A message tagged with it would look the same in the inbox.
- **Help → Python:** the 413 and 429 answers run into one bullet, and 413 has no name (`docs/help/python.md`).
- **Help → Python:** "standard library only: nothing to install." is said twice.
- **Help → Home Assistant:** a sentence ends "…is refused. Adding a person" with no closing bracket or full stop (`docs/help/home-assistant.md`).

## Across the app
- **Copy is styled four ways:**
  - outlined in code boxes;
  - plain text in field rows (a topic's Send tab);
  - primary on Admin → Diagnostics ("Copy install link");
  - outlined "Copy link" in /setup.
- **Not-found pages (/no-such-page, /topics/<name>/no-such-page, /admin/no-such-page, and a member's "Admins only" at /admin/overview):** four different layouts. The member's has no app frame.

## Shipped files
- **The Wazuh files (a topic's Send tab for Wazuh, and the files it gives) and the Docker companion's compose files (Help → Docker):** comments cite repository paths.
  - `deploy/wazuh/custom-skirl` and `custom-skirl.py` cite "(docs/specs/T1b.md, section 3)".
  - `custom-skirl.py` cites "(web/src/topic/upgrades/wazuh.json)".
  - `deploy/docker-companion/compose.yml` and `compose.safer.yml` cite "(docs/help/docker.md)".
  - Changing the Wazuh files means revision 6, which asks everyone to repeat the install steps. So do it together with a real change to those files.

## Found in the last pass, not on a walk-through
- **The Wazuh script's refusal of a dotted key (`deploy/wazuh/custom-skirl.py`):** it says "<api_key> is the placeholder Skirl shows before a token is made". The app no longer shows a placeholder: until there is a token, a box stands where the token goes. This needs files revision 6, as above.
- **Admin → Diagnostics → Devices:** an unnamed device's cell is blank, where the delivery log and Settings → Devices say "Unnamed device".
- **Admin → Delivery log, filtered to one device:** the chip names the device but not its person, so two people's "Chrome on macOS" read alike. The rows do show the person.
- **Confirmations across the app:** the way back has five names: Cancel, Keep, Keep it, "Keep it, pick another name" and Keep them all.
- **`docs/design/mockups/inbox-*.html`:** they still say "3 unread across 6 topics". The inbox now counts the topics that hold unread messages. The mockups do not ship.
