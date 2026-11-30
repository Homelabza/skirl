# Skirl — T1b build spec (any webhook without writing a template; Wazuh)

From the first real-world test (2026-11-26, see `T1a.md`). The owner's request, in his words: "we need to be able to create a generic type webhook that multiple apps can use to connect, until the user requests a certain app that we need to create templates for." Today "Any webhook" accepts any JSON but only shows something useful after an admin writes a template by hand.

This work order makes three things true:
1. Any JSON a tool posts becomes a readable message with no template written.
2. Someone who wants it better can build a template by clicking on a real message, without learning the template language.
3. Wazuh works out of the box (the first template made on request).

For one Claude Code session, after T1a is merged. Read `docs/SPEC.md`, `docs/specs/M6c.md`, `internal/tmpl/`, `web/src/topic/webhookSnippets.ts` and this file. Branch `t1b-any-webhook`, one PR.

## Ground rules
- Research before code. Items marked "I have not checked" are to be checked from the source named.
- Nothing is copied from ntfy or from any tool's own notification code. Sample payloads come from each tool's public documentation or from running the tool; note the source of each beside it.
- ntfy compatibility does not move: a request **without** `?template=` behaves exactly as it does now (a JSON body is the message text). The golden runs must still pass untouched.
- A template can never make a request fail because a field is missing.

---

## 1. The `generic` template
A built-in template, `generic` (alias `auto`), used when the sender's URL says `?template=generic`. "Any webhook" on the Send tab and in `/connect` uses it by default.

It works out, from whatever JSON arrives:
- **Title**: the first non-empty of the usual names, at the top level and one level down inside the usual wrappers (`data`, `event`, `alert`, `payload`, `attributes`, `object_attributes`): `title`, `subject`, `summary`, `name`, `alertname`, `event`, `eventType`, `event_type`, `type`, `action`. Extend the list from the corpus below; keep it in one place.
- **Message**: likewise `message`, `text`, `body`, `description`, `content`, `msg`, `details`, `reason`, `output`, `log`. If none: the top-level fields that hold plain values, one per line as `name: value`, at most 12 lines, long values cut. Never empty, never raw JSON on one line.
- **Priority**: from `priority`, `severity`, `level`, `status`, `state`, `urgency` — numbers and the usual words (critical, error, failed, down, warning, info, ok, resolved, up, success, recovered) mapped to 1–5. Unknown: default.
- **Tags**: a warning sign, a tick or nothing, from the same words.
- **Link**: `url`, `link`, `html_url`, `href`, `web_url`, `permalink`, `dashboardURL`, when it is an `http(s)` address.
- **Replacing**: when the payload has an obvious id and an obvious "resolved" state, the recovery replaces the alert (sequence id). Only when both are unambiguous; otherwise two messages.

Arrays at the top level: the first 5 items, each treated as above, in one message. A body that is not JSON: the text itself.

**Corpus.** Collect at least 15 real payloads from tools homelab and small-team users run, each from its own documentation: aim for Uptime Kuma (webhook), Proxmox VE (webhook target), Home Assistant, Portainer, Sonarr or Radarr, Jellyfin or Jellyseerr, Synology DSM, TrueNAS, Healthchecks, Netdata, Zabbix, Sentry, Stripe, Tailscale, Docker Hub, plus any Skirl already has a template for (to compare). Store them under `internal/tmpl/testdata/generic/` with the source noted. The test renders each through `generic` and snapshots title, message, priority and link; review every snapshot by eye and put the 15 in the report as a table. A payload that renders badly is a reason to improve the rules, not to drop the payload.

## 2. Build a template from a real message
On the Send tab and in `/connect`, under "Any webhook": **"Listen for a real message"**.

- Pressing it turns on capture for that topic for 15 minutes. While on, the next webhook bodies sent to that topic (any template, or none) are kept: at most 5, at most 64 KB each, body and content type only — no headers, no address. They are deleted when a template is saved from them, when the manager presses "Forget these", or after 24 hours, whichever comes first. Only people who manage the topic can turn capture on or read what it caught. The page says all of this in two sentences before the button. Payloads can hold secrets: they are never logged and never shown to anyone else, and `docs/backup.md` says that a backup taken while capture holds payloads contains them.
- When one arrives the page shows it as a tree. Click a value, then choose what it is: Title, Message, Priority, Tag, Link. Several values can go into the message, in the order chosen, each with an optional label. A live preview underneath (the existing preview endpoint) shows the message exactly as it will arrive, starting from what `generic` made of it.
- For priority, the page lists the distinct values it has seen and lets the user map each to a level.
- "Save as template" asks for a name and writes an ordinary custom template (the same kind Admin → Templates edits), with every field read safely so a payload missing one still renders. The sender's URL on the page changes to `?template=<name>`.
- Saving a template is admin-only today (`PUT /api/v1/admin/templates/{name}`). Keep that: a topic manager who is not an admin can listen and preview, and is told an admin has to save it. Say in the report whether per-topic templates would be a clean later addition.
- The generated template is readable and commented, so it doubles as a worked example for the guide written in T1a.

Tests: for five payloads from the corpus, drive the page in a browser, pick fields, save, send the payload again, and check the message. Capture off: nothing is stored (assert on the database).

## 3. Wazuh
I have checked Wazuh's documentation for this much: the Integrator accepts only its built-in names or a custom script whose name starts with `custom-`; the script lives in `/var/ossec/integrations/`, is owned `root:wazuh` with mode `750`, and is run with the alert file path as its first argument, the `<api_key>` value as its second and the `<hook_url>` value as its third; the alert file is the alert as JSON; `<level>`, `<group>`, `<rule_id>` and `<event_location>` filter what is sent; `<alert_format>json</alert_format>` is required; the manager is restarted with `systemctl restart wazuh-manager`.

I have **not** checked, and you must, from the Wazuh source (`wazuh/wazuh`, `integrations/`): whether a custom integration should be a shell wrapper plus a `.py` file like the built-in ones; which Python the manager provides and its path; where an integration should log; whether `<options>` reaches the script and as which argument; the exact alert fields for the common alert kinds; the real range of rule levels.

Build:
- **`deploy/wazuh/custom-skirl`** (plus a `.py` if that is the convention): reads the alert, posts it unchanged as JSON to the hook URL with `Authorization: Bearer <api_key>`, standard library only, a 10 s timeout, exits non-zero and logs one line on failure. Never logs the token.
- **A built-in `wazuh` template**: title from the rule description; message with the agent (name, address), the rule (id, level, groups), where it happened, and the most useful extra fields by alert kind — sign-in failures (user, source address), file changes (path, what changed), vulnerability findings (package, CVE, severity), and the log line, cut to a sensible length; a link to nothing unless the alert carries one. Priority from the rule level in five bands; put the bands in the report. Offer `?events=` choices by alert kind (sign-ins, file changes, vulnerabilities, malware and rootkits, everything else) so a user can leave kinds out on Skirl's side as well.
- **A "Wazuh" entry** in the sender tables (Monitoring group): steps that show the script whole to paste (a heredoc, so it works before the repository is public), the two permission commands, the `ossec.conf` block with the topic address, the token and a level picker that writes `<level>`, the restart command, and how to trigger a test alert. I have not checked the simplest reliable way to trigger one; find it.
- **Tests**: at least 8 real alert samples of different kinds under `internal/tmpl/testdata/wazuh/` (from a running manager, see below), rendered and snapshotted; the script run for real against a Skirl in CI with those samples as the alert file. A separate job, not on every push (manual and weekly), starts a real `wazuh-manager` container, installs the script the way the steps say, triggers an alert and checks the message arrives. If the manager image cannot run in CI, say why and what you did instead.

## 4. Requests for the next template
At the foot of the sender grid: "Is yours missing? It probably works with Any webhook" and a line saying how to ask for a built-in template (a GitHub issue with a sample payload; the issue template goes in `.github/ISSUE_TEMPLATE/`, reminding people to remove secrets from the sample).

## Out of scope
The Docker companion (T1c). Per-topic templates. Any change to requests without `?template=`.

## Acceptance
- A payload from each of the 15 tools, posted to `…/<topic>?template=generic`, arrives with a sensible title, message and priority; the table is in the report.
- Listen → click → save → the next real payload arrives formatted, done in a browser test without typing any template text.
- With capture off, no webhook body is stored anywhere.
- A Wazuh manager set up by following the on-screen steps and nothing else delivers an alert.
- The ntfy golden runs and all M6c template tests pass unchanged.

## Report back
The 15-payload table; the Wazuh items you checked and what you found; the level bands; what capture stores and where; anything in this spec that turned out wrong; what the owner should test on his own Wazuh server.
