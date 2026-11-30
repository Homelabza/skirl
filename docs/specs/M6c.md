# Skirl — M6c build spec (message templates and the integrations built on them)

Tools that can only send their own JSON to a webhook — Grafana, Alertmanager, GitHub and many others — need the server to turn that JSON into a readable message. ntfy does this with message templates; this milestone adds them. The template **language and functions** are compatible with ntfy's, so a template someone already wrote keeps working. The **built-in templates are Skirl's own** and do more than ntfy's (section 3).

For one Claude Code session. Read `docs/SPEC.md`, `docs/ntfy-compat.md`, `docs/specs/M6b.md` and this file. Where this file and SPEC.md disagree, this file wins for M6c and the difference goes in the report.

Branch `m6c-templates`, one PR: carried-over items, the template engine, presets and custom templates, the web app, the integration tests.

## Ground rules
- **ntfy v2.38.2 in the golden containers is the reference for the engine**: it renders templates itself, so every function and the inline and custom forms can be compared output-for-output. Build those golden tests that way. The built-in templates are **not** compared with ntfy's; they are deliberately different.
- What I read in ntfy's documentation on 2026-11-25 (to be confirmed against the container and ntfy's source before building):
  - Switched on by `X-Template` (aliases `Template`, `Tpl`) or `?template=` / `?tpl=`; `yes` or `1` means inline, any other value names a preset or custom template.
  - Inline: the `message`, `title` and `priority` given with the request are themselves templates, applied to the JSON body.
  - Presets: `github`, `grafana`, `alertmanager`. Custom templates have `title`, `message` and `priority` parts and may replace a preset of the same name.
  - Language: Go `text/template` with a set of helper functions "originally copied from Sprig" (string, list, math, date, default/JSON, encoding, dict, type conversion, path, reflection, `sha256sum`, URL, `fail`).
  - Limits: templates up to 32 KB; a short execution time limit, exceeded → HTTP 400; `define`, `template`, `block`, `call`, `html`, `js`, `urlquery` are not allowed; `printf` widths and precisions below 1000 with several verb forms refused; `indent`/`nindent` capped at 100.
- Not checked by me, establish before building and report: the exact list of functions in ntfy v2.38.2 (from its source), the body size limit and error codes for template failures and non-JSON bodies, and the fields Grafana's and Alertmanager's webhook settings actually offer for a URL and credentials.
- **Licences.** Skirl is AGPL-3.0-only. Sprig is MIT: functions may be ported from Sprig with its notice, recorded in a `THIRD_PARTY_NOTICES.md` at the repo root. **Nothing is copied from ntfy** — not its template files, not its function code. Read ntfy's source to learn names, argument orders and limits; write the code fresh or from Sprig.
- No new dependency: no Sprig module (it brings many packages and functions that read the environment or the network). The functions live in `internal/tmpl`, written or ported one by one.
- No cgo. SPDX line on every new file. Secrets never in logs, answers or test output.

## Carried over (do these first)
1. The M4 end-to-end test "push … clicking it opens the message" failed once in CI on its 5-second wait for the notification. Find why it can take longer than that and fix the cause if there is one; otherwise wait on the event with a longer limit. Run the e2e job 10 times and report the results.
2. Phone layout of the topic header: Mute, "Notify me from priority" and Unsubscribe take four rows before the first message. Put them behind one "Notifications" button that opens a sheet, at widths below 720 px only. Desktop is unchanged.

---

## 1. Template engine (`internal/tmpl`)
This runs text supplied by anyone who may publish. Treat every template as hostile.
- Parse with `text/template`; refuse the disallowed constructs and functions exactly as ntfy does (same error codes).
- Functions: the same set as ntfy v2.38.2, same names and argument orders, each a pure function of its arguments — nothing that reads the environment, files, the network or the clock other than `now`/`date`. Port from Sprig where ntfy did.
- Bounds, all enforced and all tested:
  - template source ≤ 32 KB; JSON body ≤ ntfy's limit (confirm);
  - wall time per render ≤ ntfy's limit (confirm; if unknown use 100 ms) — the render must actually stop, not merely be abandoned in the background;
  - every function that can build a large value (`repeat`, `until`, `untilStep`, `indent`, `printf`, list and dict builders, `toPrettyJSON`, joins) has a size cap, and total output is capped at the message and title limits;
  - memory: a hostile template must not be able to allocate more than a few megabytes. Prove it with a test that measures allocation.

    > Note (SEC3, 2026-11-29): the SEC1 review found these three bounds broken until 1.0.0-test.12 (TMPL1-3: renders ran for seconds and used hundreds of MB). Since SEC2 they hold, and these are the numbers: a publish's renders share one 100 ms deadline that every function checks as it goes, and end within 150 ms (`TestHostileTemplatesAreBounded`, `TestSEC1_TMPL1_OneCallOutlivesTheDeadline`); the functions may make 4 MB for one publish, copies included (`tmpl.Budget`, `TestSEC1_TMPL2_CopiesEscapeTheBudget`), and the heap grows by at most 12 MB for the most hostile templates known (`TestHostileTemplatesAreBounded`), four at once fitting a small host (`TestSEC2_FourRendersAtOnceFitASmallHost`); the weekly fuzz targets hold every render to these promises (`internal/tmpl/templates_fuzz_test.go`).
- A render that fails or hits a bound answers 400 with ntfy's code; nothing is stored or sent.
- At most 4 renders run at once per server; excess requests wait up to 2 s, then 429. Rendering counts against the normal request limit.
- `go test -fuzz` targets for the parser guard and for rendering with arbitrary templates and bodies, run for 60 s in CI's test job; any crash, hang or bound violation fails it.

## 2. Publishing with a template
- Inline (`yes`/`1`) and named, on every publish form ntfy accepts them on (header, query, the `tpl`/`t`/`m`/`p` short parameters — confirm).
- The rendered title, message and priority then go through the ordinary publish path: same limits, same validation, same storage, fan-out, push, scheduling and attachments rules. A rendered priority that is not 1–5 is handled as ntfy handles it.
- Whitespace handling of the rendered title and message matches ntfy exactly, for every kind of template, so a template written for ntfy gives ntfy's output.
- Templates do not apply to `POST /api/v1/messages` (the web composer); that is a person typing.

## 3. Built-in and custom templates

### What a Skirl template can set
ntfy's templates set a title, a message and a priority. A Skirl template file may also set `tags`, `click`, `sequence_id` and up to three `actions` (label and URL), each a template. A file with only ntfy's three parts stays valid, so ntfy custom templates can be pasted in unchanged. Inline mode (`yes`/`1`) stays exactly ntfy's.

**Choosing which events arrive.** A template may declare the kinds of event it knows:
- `events:` — a list of `{id, label, default}`.
- `event:` — a template rendered first; its result is the id of what happened, or empty.
- An empty result, or an id that is switched off, is accepted with 200 and dropped: nothing stored, nothing sent.
- Which ids are on: the template's defaults, unless the sender's URL carries `?events=push,ci_failed,…`, which then lists exactly the ones wanted. Unknown ids in the list are a 400 naming the valid ones.
- The other parts read the result with the `event` function.
- The web app turns `events` into checkboxes next to the snippet and writes the `events=` parameter into the URL when the choice differs from the defaults. This is per sender (one webhook URL), not per reader; each reader still has the topic's "notify me from priority" and mute.

`reply:` — what the sender gets back: `json` (the message, default), `ok` (the text `ok`, which Slack-style senders expect) or `empty` (204, which Discord-style senders expect). A dropped event gets the same reply as a delivered one.

Three functions beyond ntfy's set (`event`, above, and):
- `header "<Name>"` — a request header of the publish request (GitHub puts the event type in `X-GitHub-Event`, not in the body). `Authorization`, `Cookie` and proxy headers always read as empty.
- `skip` — ends the render and answers 200 without storing or sending anything. For events that are noise; the sender never sees a failed delivery.

Rendering rules: title and message follow ntfy's whitespace handling (section 2) — the prototype trimmed every line and dropped empty ones, so adjust the drafts' whitespace control until the real engine gives the expected output; the other fields are trimmed to one line; an empty `click`, `sequence_id`, tag or action URL means "not set"; a rendered action URL must pass the M3 URL allow-list or the action is dropped; a rendered `sequence_id` must be a valid sequence id or the publish is a 400. A field missing from the JSON renders as empty, never as `<no value>`; reaching into a missing object is an error unless the template uses `dig`.

### The built-in templates
ntfy's built-ins were reviewed for this spec (v2.38.2). They produce a title and a text dump: no priority, no tags, no link, no buttons; a resolved alert arrives as a second unrelated message; and the GitHub one answers 400 to pushes, releases, workflow runs and GitHub's own "ping", so GitHub shows the webhook as failing.

Skirl's own are drafted in `docs/specs/m6c-presets/` — seven templates, sample inputs (`cases.json`, 32 cases) and the output they produced in a prototype (`expected.txt`, no errors). They were run against a minimal stand-in for the function set, with payloads written from knowledge of each format, not against Skirl or the real tools; **make them pass on the real engine with the same output, fixing the templates where a real function or a real payload differs, and report every change.**

| Template | For | What it does |
|---|---|---|
| `alertmanager` | Prometheus Alertmanager | Priority from the `severity` label (critical/page → 5 …), resolved → 2. Title is the alert name plus instance, or the count for a group; text is the summary, or one line per alert (first 8, then "…and N more"). Link to the source, "Open in Alertmanager" button. Events: firing, resolved. |
| `grafana` | Grafana alerting | The same, plus "Open in Grafana" (panel, else dashboard) and "Silence" buttons and Grafana's value line. |
| `github` | GitHub | By `X-GitHub-Event`: ping ("webhook connected"), pushes, pull requests (opened, ready, merged, closed), issues, comments, releases, **CI failed (priority 4), CI passed (priority 2)**, CI cancelled and stars (both off by default). |
| `gitea` (also answers to `forgejo`) | Gitea, Forgejo | By `X-Gitea-Event` / `X-Forgejo-Event`: pushes, pull requests, issues, comments, releases. |
| `gitlab` | GitLab | By `object_kind`: pushes, tags, merge requests, issues, comments, releases, **pipeline failed (4) and passed (2)**. |
| `slack` | anything that can post to a Slack incoming webhook | Text, the first attachment (title, text, link, fields) and section blocks; a red attachment → priority 4, green → 2. Replies `ok`. |
| `discord` | anything that can post to a Discord webhook | Content and the first embed (title, description, link, fields, footer); red → 4, green → 2. Replies 204. |

Two behaviours matter most:
- **A later result replaces the earlier one.** A resolved alert carries the same `sequence_id` as the firing one (a hash of the group key); a CI or pipeline result carries one per workflow and branch. So "resolved" and "CI passed" update the same inbox row and replace the notification on the phone, instead of piling up.
- **Nothing a sender does shows up as a failure on its side** just because the template has no use for it: uncovered events and noisy actions (PR `synchronize`, branch deletions, running pipelines) are dropped with a normal answer.

The `slack` and `discord` templates are there for reach: hundreds of tools can post in one of those two formats and have no ntfy support. Some tools refuse a webhook URL that is not on slack.com or discord.com; that is theirs to allow, and the snippet says so.

Before finalising them, check each against **real** payloads: Alertmanager's, Grafana's and Gitea's from the containers of section 5; GitHub's and GitLab's from their documented webhook payloads; the Slack and Discord formats from what Alertmanager's own Slack and Discord receivers send. Extend `cases.json` with those and keep it as the test table (input, headers, exact expected title, message, priority, tags, click, sequence id, actions).

- Custom templates are stored in the database, not in a directory: migration adds `templates(workspace_id, name, title, message, priority, tags, click, sequence_id, actions, updated_at, updated_by)`; names `[a-z0-9][a-z0-9_-]{0,63}`; a custom template named like a built-in replaces it, as in ntfy; `yes`, `1`, `no`, `0`, `true`, `false` are not valid names.
- API (admin session): `GET /admin/templates` (presets marked as built in, with their text), `PUT /admin/templates/{name}`, `DELETE /admin/templates/{name}` (deleting an override brings the preset back), `POST /admin/templates/preview` — the template parts, a sample `body` and sample `headers` → the rendered result or the error with its position; same bounds as publishing, 30 per minute.
- CLI: `skirl template list|show|set|delete`, `set` reading the three parts from files, so templates can be kept in a repo.

## 4. Web app
- **Admin → Templates**: list (built-in and custom), an editor with every part a template can set, a sample-JSON box (and sample headers) and a live preview that shows the rendered message as it will look in the inbox, or "skipped", or the error; "Start from" a preset; one sample payload per preset built in. Follows the existing admin pages; screenshots at 1440 in both themes and 390.
- **Send to this topic** gains Grafana, Alertmanager, GitHub, Gitea / Forgejo, GitLab, "Slack-compatible" and "Discord-compatible" (section 5), each with its event checkboxes where the template declares events, and a short "Any webhook" entry: the URL form with `?template=<name>` and a link to Templates for admins.
- A message produced by a template shows nothing special; it is an ordinary message.

## 5. Integrations
Snippets go in the M6a table and follow its rule: **nothing ships that a test did not run.** For each, establish the real fields from the tool's documentation at the pinned version first.

| Tool | Snippet | Test in CI's integration job |
|---|---|---|
| Grafana | values for a webhook contact point: URL with `?template=grafana`, and how to send the token | a real Grafana container with that contact point provisioned; fire its contact-point test and a real alert rule; the message arrives with the expected title |
| Alertmanager | a `receivers:` block with `webhook_configs`, URL with `?template=alertmanager`, credentials | a real Alertmanager container with that config; `amtool alert add` firing then resolving; both messages arrive |
| Gitea / Forgejo | repository webhook of type Gitea: target URL with `?template=gitea`, POST, JSON, and the authorization header field | a real Gitea container: create a repository and the webhook through its API, push a commit, open and merge a pull request; the messages arrive |
| GitLab | project webhook: URL with `?template=gitlab`, and the token as a custom header if the version offers it, else in the URL | replay GitLab's documented example payloads (a GitLab container is too heavy for CI); say in the test note that this is a replay |
| Slack-compatible | "use this as the Slack webhook URL": `…/<topic>?template=slack&auth=…` | the Alertmanager container with a `slack_configs` receiver pointed at Skirl; firing and resolved arrive readable, and Alertmanager logs no delivery error |
| Discord-compatible | the same with `?template=discord` | the Alertmanager container with a `discord_configs` receiver pointed at Skirl; the same checks |
| GitHub | repository webhook settings: payload URL with `?template=github`, content type JSON | GitHub cannot be driven from CI; replay recorded webhook requests (real headers and bodies for the events the template handles and two it skips) and state in the snippet's test note that this is a replay |

- GitHub webhooks, and Slack- or Discord-style senders, cannot send an `Authorization` header, so the token has to ride in the URL (`?auth=`, already supported). The snippet says so plainly and creates a token limited to that topic and to publishing; the log redaction for `auth` in URLs is checked by a test.
- Pin the container images by digest, as the proxy job does.

## Out of scope
A template-dir on disk; per-topic or per-user templates; choosing event types per reader; more built-ins (candidates for later, each needing its own research and a real test: Sentry, Stripe, Tailscale, Docker Hub, Microsoft Teams format); templates for anything other than incoming publishes; e-mail and phone delivery; UnifiedPush; cloud mode and PostgreSQL (M7).

## Tests
- Golden: every function (at least one case each, plus the documented edge limits), the disallowed constructs, the inline form and a three-part custom template, and the error codes — identical results on ntfy and Skirl. `header`, `skip` and the extra template fields are Skirl-only and tested in Go.
- The built-in templates against every row of `cases.json`, exact output.
- Go: each bound in section 1 with a hostile template (deep `range` nesting, `repeat` chains, huge `printf` widths, recursion through data, a 10 MB JSON body); the concurrency cap; custom templates overriding and restoring presets; preview; CLI.
- Fuzz targets as in section 1.
- End to end: an admin writes a custom template, previews it, publishes JSON with `curl` and sees the rendered message; the phone topic header sheet.
- The integration job of section 5.

## Acceptance
- A Grafana alert, an Alertmanager alert, a Gitea push, a GitLab pipeline and a GitHub push each arrive as a readable message using only the values the snippet shows.
- For every golden engine case, Skirl's result equals ntfy's; a three-part template written for ntfy works unchanged.
- A resolved Alertmanager or Grafana alert updates the message it fired with — one inbox row, one notification.
- GitHub's `ping` and every event a template does not cover or the sender switched off answer normally and store nothing.
- CI failed followed by CI passed on the same branch leaves one row saying passed; with `events=ci_failed` in the URL the pass is dropped and the failure stays.
- Alertmanager's Slack and Discord receivers, pointed at Skirl, deliver readable messages and report success.
- No template can make a publish request take longer than the time limit plus 50 ms, use more than a few megabytes, or reach the environment, the file system or the network.

  > Note (SEC3, 2026-11-29): not true until 1.0.0-test.12 (SEC1 TMPL1-3); true since SEC2, with the numbers in the note under "memory" above.
- An admin can create, preview, change and delete a template in the browser without touching the server.
- `THIRD_PARTY_NOTICES.md` lists everything ported from Sprig; nothing is copied from ntfy.
- All earlier suites, both golden runs and CI still pass; the e2e job passed 10 times in a row; no cgo; report binary and bundle sizes.

## Report back
- What was built and how each acceptance line was verified.
- ntfy's exact function list, limits and error codes as found, and every difference from this spec's reading of the docs.
- What was ported from Sprig and what was written fresh; every change made to the drafted built-in templates and why.
- The cause of the flaky push test.
- Anything in this spec that was wrong or unclear, and anything left undone.
