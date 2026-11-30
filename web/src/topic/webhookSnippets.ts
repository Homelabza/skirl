// SPDX-License-Identifier: AGPL-3.0-only

// "Send to this topic" for tools that send their own JSON: a built-in
// template turns it into a message (docs/specs/M6c.md, sections 4 and 5).
// Like snippets.ts, every entry is run for real: e2e/webhooks.spec.ts
// configures each tool with exactly these values (Grafana, Alertmanager and
// Gitea in containers; GitHub and GitLab by replaying their requests) and
// fails for an entry it has no runner for.
import { hasSecret, type Rendered, type SenderTile, type SnippetParams, type Step } from './snippets.ts'
import { DOCKER_SENDER } from './dockerCompanion.ts'
import { WAZUH_SCRIPT, WAZUH_WRAPPER } from './wazuhScript.ts'

/** The revision of the Wazuh files shown to install, as custom-skirl.py says it (upgrades/wazuh.json: the newest; tools/senderSetup.test.ts). */
export const WAZUH_REVISION = Number(/^REVISION = (\d+)$/m.exec(WAZUH_SCRIPT)?.[1])

export type WebhookId = 'grafana' | 'alertmanager' | 'wazuh' | 'docker' | 'github' | 'gitea' | 'gitlab' | 'slack' | 'discord' | 'webhook'

export type WebhookParams = SnippetParams & {
  /** The ?events= value: the sender's choice, or '' for the template's defaults. */
  events: string
  /** For Any webhook: a template saved from a real message (CaptureBuilder.tsx); else generic. */
  template?: string
  /** For Wazuh: the lowest rule level sent (<level>). */
  level?: number
}

/** Wazuh's rule levels the sender may start from, and the one it starts at. */
export const WAZUH_LEVELS = [3, 5, 7, 10, 12] as const
export const WAZUH_LEVEL = 7

/**
 * The test alert the Wazuh steps end with (docs/specs/T1b.md, section 3): a
 * line the manager reads by default (its active-responses.log) that its
 * rules take for a new user, rule 5902 at level 8. It adds no user. The
 * host is uname -n: Wazuh's own image has no hostname command, and a line
 * without a host is not read as syslog.
 */
export const WAZUH_TEST =
  'echo "$(date \'+%b %e %T\') $(uname -n) useradd[1]: new user: name=skirl-test, UID=9999, GID=9999, home=/nonexistent, shell=/usr/sbin/nologin" >> /var/ossec/logs/active-responses.log'
export const WAZUH_TEST_LEVEL = 8

const heredoc = (path: string, text: string) => `cat > ${path} <<'SKIRL_EOF'\n${text.replace(/\n$/, '')}\nSKIRL_EOF`

/** The integration, as the steps run it on the manager. */
const WAZUH_BIN = '/var/ossec/integrations/custom-skirl'
const OSSEC_CONF = '/var/ossec/etc/ossec.conf'

/** An address as custom-skirl.py prints it: without its query. */
const withoutQuery = (url: string) => url.replace(/[?#].*$/, '')

/** A host without the brackets of an IPv6 address, as Python's urlsplit gives it. */
const bare = (host: string) => host.replace(/^\[|\]$/g, '')

/** Whether a host is this machine, as custom-skirl.py's loopback() judges it (the URL parser has already made 127.1 127.0.0.1). */
function isLoopback(host: string): boolean {
  const h = bare(host.toLowerCase()).replace(/\.$/, '')
  if (h === 'localhost' || h.endsWith('.localhost')) return true
  return /^127\.\d+\.\d+\.\d+$/.test(h) || h === '::1' || /^::ffff:7f[0-9a-f]{2}:[0-9a-f]{1,4}$/.test(h)
}

/**
 * What custom-skirl.py's configure step and setup check say about a plain
 * http:// address to another machine (COMP3: it works, but the token and
 * every alert cross the network unencrypted); '' for any other address.
 */
export function wazuhPlainWarning(url: string): string {
  let u: URL
  try {
    u = new URL(url)
  } catch {
    return ''
  }
  if (u.protocol !== 'http:' || isLoopback(u.hostname)) return ''
  return `Warning: the address is plain http:// to ${bare(u.hostname)}, so the token and every alert cross the network unencrypted, and anyone on the way can read them and send with the token; use Skirl's https:// address if it has one`
}

/**
 * The Wazuh steps after the files are in place (docs/specs/T1b.md, section
 * 3, and the fixes from the first real server): the block goes in with
 * custom-skirl --configure, which replaces any custom-skirl block already
 * in ossec.conf, so a second run never adds a second one; it is shown only
 * once the token is real, so a placeholder never ends up there; and two
 * checks print OK or exactly what is wrong.
 */
function wazuhSetup(p: WebhookParams): Step[] {
  const url = webhookURL(p, 'wazuh', 'header')
  const level = p.level ?? WAZUH_LEVEL
  const plain = wazuhPlainWarning(url)
  const configure: Step = hasSecret(p.token)
    ? {
        id: 'configure',
        text: 'Have the manager send its alerts here, from the level picked above. This puts Skirl’s block in ossec.conf in place of any custom-skirl block already there, so running it again changes the block rather than adding a second. It says Added the first time, Replaced after that:',
        code: {
          language: 'sh',
          text: [
            `${WAZUH_BIN} --configure <<'SKIRL_EOF'`,
            '<integration>',
            '  <name>custom-skirl</name>',
            // As it is: Wazuh's integrator reads &amp; as those five characters.
            `  <hook_url>${url}</hook_url>`,
            `  <api_key>${p.token}</api_key>`,
            `  <level>${level}</level>`,
            '  <alert_format>json</alert_format>',
            '</integration>',
            'SKIRL_EOF',
          ].join('\n'),
        },
        prints: [`Added Skirl's block to ${OSSEC_CONF} (as it was: ${OSSEC_CONF}.skirl-backup).`, ...(plain ? [`${plain}.`] : [])].join('\n'),
      }
    : // Its box says why (SenderSetup.tsx): never a command with a placeholder.
      { id: 'configure', text: 'Have the manager send its alerts here, from the level picked above:', held: 'sh' }
  const setup = [
    `files: revision ${WAZUH_REVISION}`,
    'ossec.conf: one custom-skirl block',
    `address: ${withoutQuery(url)}`,
    ...(plain ? [plain] : []),
    'token: a Skirl token',
    ...(url.startsWith('https:') ? ['certificates: /etc/ssl/certs/ca-certificates.crt'] : []),
    "wazuh-integratord: Enabling integration for: 'custom-skirl'",
    'OK',
  ]
  return [
    configure,
    { id: 'restart', text: 'Restart the manager:', code: { language: 'sh', text: 'systemctl restart wazuh-manager' } },
    {
      id: 'check-setup',
      text: 'Check the setup: the files’ revision, one block, its address and token, the certificates Skirl’s is checked against, and the integration enabled. Each line says what it checked, or Wrong and what to do. The certificates line names this system’s file: /etc/pki/tls/certs/ca-bundle.crt on Red Hat, CentOS, Rocky, Alma, Oracle and Amazon Linux 2, /etc/ssl/ca-bundle.pem on SUSE:',
      code: { language: 'sh', text: `${WAZUH_BIN} --check-setup` },
      prints: setup.join('\n'),
    },
    {
      id: 'check-connection',
      text: 'Check the connection: this sends a sample alert with ossec.conf’s address and token, as the manager will, and says OK or exactly what is wrong (the certificate, the token, the address):',
      code: { language: 'sh', text: `${WAZUH_BIN} --check-connection` },
      prints: `OK: Skirl took the sample alert (${withoutQuery(url)}). It is in the topic, as "Skirl's connection check", unless Everything else is unticked.`,
    },
    {
      id: 'test-alert',
      text:
        level > WAZUH_TEST_LEVEL
          ? `Send a test alert through Wazuh: a line it takes for a new user added (it adds none), at level ${WAZUH_TEST_LEVEL}, under the ${level} picked above, so pick ${Math.max(...WAZUH_LEVELS.filter((l) => l <= WAZUH_TEST_LEVEL))} or lower while you test:`
          : `Send a test alert through Wazuh: a line it takes for a new user added (it adds none), at level ${WAZUH_TEST_LEVEL}. It arrives in this topic within a minute:`,
      code: { language: 'sh', text: WAZUH_TEST },
    },
  ]
}

export type WebhookSnippet = SenderTile & {
  id: WebhookId
  label: string
  /** The template it sends to (Any webhook: generic, or one built from a real message). */
  template: string
  intro: string
  /** The token travels in a header, or in the URL for senders that cannot send one. */
  auth: 'header' | 'url'
  /** The template's events as labelled groups of tick boxes (Docker: Problems and Activity); else one list. */
  eventGroups?: EventGroup[]
  render: (p: WebhookParams) => Rendered
}

/** A labelled group of a template's events, with a line under its label. */
export type EventGroup = { label: string; note?: string; events: string[] }

/**
 * A template's events as the sender groups them; one unlabelled group
 * without groups. An event no group names is shown last, on its own, so a
 * template that gains one never hides it.
 */
export function groupsOf<E extends { id: string }>(events: E[], groups: EventGroup[] | undefined): { label: string; note?: string; events: E[] }[] {
  if (!groups) return [{ label: '', events }]
  const named = new Set(groups.flatMap((g) => g.events))
  const out = groups.map((g) => ({ label: g.label, note: g.note, events: g.events.flatMap((id) => events.filter((e) => e.id === id)) }))
  const rest = events.filter((e) => !named.has(e.id))
  return [...out.filter((g) => g.events.length > 0), ...(rest.length ? [{ label: '', events: rest }] : [])]
}

export { hasSecret } from './snippets.ts'

/** ntfy's ?auth=: the unpadded URL-safe base64 of a whole Authorization header value. */
export function authParam(token: string): string {
  if (!hasSecret(token)) return '••••••••••••••••'
  return btoa(`Bearer ${token}`).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

/** The topic's address with ?template=, the sender's events and, for senders without headers, the token. */
export function webhookURL(p: WebhookParams, template: string, auth: 'header' | 'url'): string {
  let url = `${p.server}/${p.topic}?template=${template}`
  if (p.events) url += `&events=${p.events.split(',').map(encodeURIComponent).join(',')}`
  if (auth === 'url') url += `&auth=${authParam(p.token)}`
  return url
}

/** The ?events= value for a choice: '' when it is the template's defaults. */
export function eventsParam(events: { id: string; default: boolean }[], on: ReadonlySet<string>): string {
  const same = events.every((e) => e.default === on.has(e.id))
  return same ? '' : events.filter((e) => on.has(e.id)).map((e) => e.id).join(',')
}

const URL_NOTE = 'It cannot send a token header, so the token is in the URL: keep the URL as secret as the token.'

/**
 * A box to tick in a code host's own webhook form, and the template's events
 * it brings. off: the label of Skirl's tick box (Events to send) when those
 * events are all off by default; such a box is Optional in the steps.
 * webhookSnippets.test.ts checks these against the templates' events.
 */
export type ToolEvent = { box: string; events: string[]; off?: string }

export const TOOL_EVENTS: Record<'github' | 'gitea' | 'gitlab', ToolEvent[]> = {
  github: [
    { box: 'Pushes', events: ['push'] },
    { box: 'Pull requests', events: ['pr_opened', 'pr_ready', 'pr_merged', 'pr_closed'] },
    { box: 'Issues', events: ['issue_opened', 'issue_closed'] },
    { box: 'Issue comments', events: ['comment'] },
    { box: 'Releases', events: ['release'] },
    { box: 'Workflow runs', events: ['ci_failed', 'ci_passed', 'ci_cancelled'] },
    { box: 'Stars', events: ['star'], off: 'New star' },
  ],
  gitea: [
    { box: 'Push', events: ['push'] },
    { box: 'Pull Request', events: ['pr_opened', 'pr_merged', 'pr_closed'] },
    { box: 'Issues', events: ['issue_opened', 'issue_closed'] },
    { box: 'Issue Comment', events: ['comment'] },
    { box: 'Pull Request Comment', events: ['comment'] },
    { box: 'Release', events: ['release'] },
  ],
  gitlab: [
    { box: 'Push events', events: ['push'] },
    { box: 'Tag push events', events: ['tag'] },
    { box: 'Comments', events: ['comment'] },
    { box: 'Work item events', events: ['issue_opened', 'issue_closed'] },
    { box: 'Merge request events', events: ['mr_opened', 'mr_merged', 'mr_closed'] },
    { box: 'Pipeline events', events: ['pipeline_failed', 'pipeline_passed'] },
    { box: 'Releases events', events: ['release'] },
  ],
}

/**
 * The boxes to tick for the events the sender chose ('' for the template's
 * defaults), and the Optional step for boxes whose events are off.
 */
function toolEvents(tool: keyof typeof TOOL_EVENTS, events: string): { tick: string; optional: Step[] } {
  const chosen = events ? new Set(events.split(',')) : null
  const on = (b: ToolEvent) => (chosen ? b.events.some((e) => chosen.has(e)) : !b.off)
  const boxes = TOOL_EVENTS[tool]
  const optional = boxes.filter((b) => b.off && !on(b))
  return {
    tick: boxes.filter(on).map((b) => b.box).join(', '),
    optional: optional.map((b) => ({
      text: `Optional: tick ${b.box} too, after ticking ${b.off} under Events to send above. Without ${b.off}, Skirl drops them.`,
    })),
  }
}

export const WEBHOOKS: WebhookSnippet[] = [
  {
    id: 'grafana',
    label: 'Grafana',
    group: 'monitoring',
    gets: 'Each alert as it fires, replaced by its message when it resolves.',
    suggest: 'grafana',
    template: 'grafana',
    intro: 'A webhook contact point. A resolved alert replaces the message it fired with.',
    auth: 'header',
    render: (p) => ({
      kind: 'steps',
      steps: [
        { text: 'Alerts & IRM → Alerting → Notification configuration → Contact points → + Add contact point. Name it, and pick the integration Webhook.', fields: [{ label: 'URL', value: webhookURL(p, 'grafana', 'header'), mono: true }] },
        {
          text: 'Under Optional Webhook settings:',
          fields: [
            { label: 'HTTP Method', value: 'POST' },
            { label: 'Authorization Header - Scheme', value: 'Bearer', mono: true },
            { label: 'Authorization Header - Credentials', value: p.token, mono: true },
          ],
        },
        { text: 'Test, then Save contact point, and choose it in a notification policy.' },
      ],
    }),
  },
  {
    id: 'alertmanager',
    label: 'Alertmanager',
    group: 'monitoring',
    gets: 'Each Prometheus alert as it fires, replaced when it resolves.',
    suggest: 'alerts',
    template: 'alertmanager',
    intro: 'A receiver for alertmanager.yml; route the alerts you want to it. A resolved alert replaces the message it fired with.',
    auth: 'header',
    render: (p) => ({
      kind: 'code',
      language: 'yaml',
      text: [
        `receivers:`,
        `  - name: skirl`,
        `    webhook_configs:`,
        `      - url: '${webhookURL(p, 'alertmanager', 'header')}'`,
        `        send_resolved: true`,
        `        http_config:`,
        `          authorization:`,
        `            type: Bearer`,
        `            credentials: '${p.token}'`,
      ].join('\n'),
    }),
  },
  {
    id: 'wazuh',
    label: 'Wazuh',
    group: 'monitoring',
    gets: 'Each alert from a level you pick: sign-ins, file changes, vulnerabilities, malware.',
    suggest: 'wazuh',
    template: 'wazuh',
    intro:
      'A custom integration on the Wazuh manager posts each alert from the level you pick, as Wazuh wrote it, and the wazuh template makes it readable. Run these on the manager, as root.',
    auth: 'header',
    render: (p) => ({
      kind: 'steps',
      steps: [
        {
          id: 'install',
          text: 'Put Skirl’s integration in /var/ossec/integrations/; it runs with the Python Wazuh comes with. Running it again replaces both files:',
          code: {
            language: 'sh',
            text: `${heredoc('/var/ossec/integrations/custom-skirl', WAZUH_WRAPPER)}\n${heredoc('/var/ossec/integrations/custom-skirl.py', WAZUH_SCRIPT)}`,
          },
        },
        {
          id: 'owner',
          text: 'Give both files the owner and mode Wazuh requires:',
          code: {
            language: 'sh',
            text: 'chown root:wazuh /var/ossec/integrations/custom-skirl /var/ossec/integrations/custom-skirl.py\nchmod 750 /var/ossec/integrations/custom-skirl /var/ossec/integrations/custom-skirl.py',
          },
        },
        ...wazuhSetup(p),
      ],
    }),
  },
  DOCKER_SENDER,
  {
    id: 'github',
    label: 'GitHub',
    group: 'code',
    gets: 'Pushes, pull requests, issues, releases and failed workflow runs.',
    suggest: 'github',
    template: 'github',
    intro: `A repository (or organisation) webhook. ${URL_NOTE}`,
    auth: 'url',
    render: (p) => {
      const ev = toolEvents('github', p.events)
      return {
        kind: 'steps',
        steps: [
          {
            text: 'Settings → Webhooks → Add webhook:',
            fields: [
              { label: 'Payload URL', value: webhookURL(p, 'github', 'url'), mono: true },
              { label: 'Content type', value: 'application/json', mono: true },
              { label: 'Secret', value: 'leave empty' },
            ],
          },
          {
            text: 'Which events would you like to trigger this webhook? Let me select individual events, then tick:',
            fields: [{ label: 'Events', value: ev.tick }],
          },
          ...ev.optional,
          { text: 'Add webhook. GitHub sends a ping, which arrives as "GitHub webhook connected".' },
        ],
      }
    },
  },
  {
    id: 'gitea',
    label: 'Gitea / Forgejo',
    group: 'code',
    gets: 'Pushes, pull requests, issues, comments and releases.',
    suggest: 'gitea',
    template: 'gitea',
    intro: 'A repository (or organisation) webhook. Events the template does not cover, or you switch off below, answer normally and store nothing.',
    auth: 'header',
    render: (p) => ({
      kind: 'steps',
      steps: [
        {
          text: 'Settings → Webhooks → Add webhook → Gitea (on Forgejo: Forgejo):',
          fields: [
            { label: 'Target URL', value: webhookURL(p, 'gitea', 'header'), mono: true },
            { label: 'HTTP Method', value: 'POST' },
            { label: 'POST Content Type', value: 'application/json', mono: true },
            { label: 'Secret', value: 'leave empty' },
            { label: 'Trigger On', value: 'Custom Events…' },
            { label: 'Events', value: toolEvents('gitea', p.events).tick },
            { label: 'Authorization Header', value: `Bearer ${p.token}`, mono: true },
          ],
        },
        { text: 'Add Webhook. On the webhook’s page, Test Push Event sends the last push. (Forgejo’s labels are the same in sentence case.)' },
      ],
    }),
  },
  {
    id: 'gitlab',
    label: 'GitLab',
    group: 'code',
    gets: 'Pushes, merge requests, pipelines, issues and releases.',
    suggest: 'gitlab',
    template: 'gitlab',
    intro: 'A project (or group) webhook. A passed pipeline replaces the failed one on the same branch.',
    auth: 'header',
    render: (p) => ({
      kind: 'steps',
      steps: [
        {
          text: 'Settings → Webhooks → Add new webhook:',
          fields: [{ label: 'URL', value: webhookURL(p, 'gitlab', 'header'), mono: true }],
        },
        {
          text: 'Custom headers → Add custom header:',
          fields: [
            { label: 'Header name', value: 'Authorization', mono: true },
            { label: 'Header value', value: `Bearer ${p.token}`, mono: true },
          ],
        },
        {
          text: 'Trigger:',
          fields: [{ label: 'Events', value: toolEvents('gitlab', p.events).tick }],
        },
        { text: 'Add webhook, then Test → Push events.' },
      ],
    }),
  },
  {
    id: 'slack',
    label: 'Slack-compatible',
    group: 'chat',
    gets: 'Messages from any tool that can post to a Slack webhook.',
    suggest: 'chat',
    template: 'slack',
    intro: `For anything that posts to a Slack incoming webhook, such as Alertmanager's slack_configs: use this as the webhook URL. It answers "ok", as Slack does. ${URL_NOTE}`,
    auth: 'url',
    render: (p) => ({ kind: 'fields', fields: [{ label: 'Webhook URL', value: webhookURL(p, 'slack', 'url'), mono: true }] }),
  },
  {
    id: 'discord',
    label: 'Discord-compatible',
    group: 'chat',
    gets: 'Messages from any tool that can post to a Discord webhook.',
    suggest: 'chat',
    template: 'discord',
    intro: `For anything that posts to a Discord webhook, such as Alertmanager's discord_configs: use this as the webhook URL. It answers 204, as Discord does. ${URL_NOTE}`,
    auth: 'url',
    render: (p) => ({ kind: 'fields', fields: [{ label: 'Webhook URL', value: webhookURL(p, 'discord', 'url'), mono: true }] }),
  },
  {
    id: 'webhook',
    label: 'Any webhook',
    group: 'other',
    gets: 'Any JSON a tool posts, as a readable message, with no template written.',
    suggest: 'webhooks',
    template: 'generic',
    intro:
      'Any tool that posts JSON: the generic template finds the title, the text, the priority and the link among the usual field names, so it reads as a message with no template written. Send the token as a Bearer header, or add &auth= as in the Slack-compatible URL when the tool cannot send headers.',
    auth: 'header',
    render: (p) => ({
      kind: 'fields',
      fields: [
        { label: 'URL', value: webhookURL(p, p.template || 'generic', 'header'), mono: true },
        { label: 'Header name', value: 'Authorization', mono: true },
        { label: 'Header value', value: `Bearer ${p.token}`, mono: true },
      ],
    }),
  },
]
