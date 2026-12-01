// SPDX-License-Identifier: AGPL-3.0-only

// "Send to this topic": one table, one entry per tool (docs/specs/M6a.md,
// section 3). Every entry is run for real by web/e2e/integrations.spec.ts,
// which reads this table, fills it in and checks that the message arrives
// with this title and text. Nothing is shown that the test does not run.

export type SnippetParams = {
  /** The server's public address, no trailing slash: https://notify.example.com */
  server: string
  topic: string
  /** The token's secret, or its masked form until there is a secret. */
  token: string
  /** The signed-in user's name (Home Assistant signs in with it). */
  username: string
}

export type Field = { label: string; value: string; mono?: boolean }

/** held: the code holds the token and is left out until there is one (withoutPlaceholder); its text is then empty. */
export type Rendered =
  | { kind: 'code'; language: string; text: string; held?: true }
  | { kind: 'fields'; fields: Field[] }
  | { kind: 'steps'; steps: Step[] }

/**
 * A step: what to do, and the values or the commands it takes (copied
 * whole). A command is never in the text, only in code, and what it prints
 * is in prints, shown apart with nothing to copy (tools/copyBoxes.test.ts).
 */
export type Step = {
  text: string
  fields?: Field[]
  code?: { language: string; text: string }
  prints?: string
  /** The step's name, for what to repeat after an upgrade (upgrades.ts); kept when the steps change. */
  id?: string
  /**
   * The language of the step's command or file when it holds the token and
   * is left out until there is one: a box in its place says so, so the
   * step's words still point at something drawn (RC1, item 3).
   */
  held?: string
  /** Another way to do the step before it ("Or the simple form"): drawn under that step, with no number of its own. */
  alternative?: true
}

/** The steps as they are numbered: each with the alternatives drawn under it. */
export function numberedSteps(steps: Step[]): { n: number; step: Step; alternatives: Step[] }[] {
  const out: { n: number; step: Step; alternatives: Step[] }[] = []
  for (const s of steps) {
    const last = out.at(-1)
    if (s.alternative && last) last.alternatives.push(s)
    else out.push({ n: out.length + 1, step: s, alternatives: [] })
  }
  return out
}

export type SnippetId = 'curl' | 'shell' | 'python' | 'apprise' | 'uptime-kuma' | 'home-assistant'

/** The groups of "Connect a system" (docs/specs/T1a.md, section 5). */
export type SenderGroup = 'scripts' | 'monitoring' | 'code' | 'chat' | 'other'

/** What "Connect a system" shows of an entry of this table or of WEBHOOKS. */
export type SenderTile = {
  group: SenderGroup
  /** One line: what you will get. */
  gets: string
  /** A topic name to suggest for it. */
  suggest: string
}

export type Snippet = SenderTile & {
  id: SnippetId
  label: string
  /** A sentence above the snippet. */
  intro: string
  /** Whether it uses the access token (Home Assistant makes its own). */
  usesToken: boolean
  render: (p: SnippetParams) => Rendered
  /** What arrives, so the test can check it. */
  arrives: (p: SnippetParams) => { title: string; message: string }
}

/** The example message the code snippets send. */
export const EXAMPLE = { title: 'Nightly backup finished', message: 'pve-01 → offsite. 14 VMs, no errors.' }

/** Shown in place of a token until "New token" makes one. */
export const NO_TOKEN = 'tk_••••••••••••'

/** Whether the token is a secret rather than a placeholder or its masked form (every one has dots). */
export const hasSecret = (token: string) => token !== '' && !token.includes('•')

/**
 * Why there is no secret to fill in: none, no token yet; gone, a token
 * whose secret was shown only once, when it was made.
 */
export type NoSecret = 'none' | 'gone'

/** In the box drawn in place of a command or file that holds the token, until there is a secret to fill in. */
export const HELD: Record<NoSecret, string> = {
  none: 'It holds the token, so it shows here once there is one: make it with New token below.',
  gone: 'It holds the token, whose secret was shown only once, when it was made: it shows here once Rotate below gives the token a new one, or New token makes another.',
}

/** In place of a value that holds the token, until there is a secret to fill in. */
export const HELD_VALUE: Record<NoSecret, string> = {
  none: 'shown once there is a token',
  gone: 'shown once Rotate or New token below gives a secret',
}

/**
 * A sender's steps without a secret to fill in (RC1, item 3): everything
 * that holds the token is left out, so no placeholder or masked token can
 * be copied, or selected. A snippet or a step's command or file is marked
 * held (its box then says why, HELD), a value says why in its place
 * (HELD_VALUE), and the steps' words stay as they are with a token. With a
 * real token nothing holds dots, and nothing changes.
 */
export function withoutPlaceholder(r: Rendered, why: NoSecret = 'none'): Rendered {
  const holds = (s: string) => s.includes('•')
  const fields = (fs: Field[]) => fs.map((f) => (holds(f.value) ? { label: f.label, value: HELD_VALUE[why] } : f))
  if (r.kind === 'code') return holds(r.text) ? { kind: 'code', language: r.language, text: '', held: true } : r
  if (r.kind === 'fields') return { kind: 'fields', fields: fields(r.fields) }
  return {
    kind: 'steps',
    steps: r.steps.map((s) => {
      const fs = s.fields ? { fields: fields(s.fields) } : {}
      if (!s.code || !holds(s.code.text)) return { ...s, ...fs }
      // What it prints is the command's, which is not shown.
      const { code, prints: _, ...rest } = s
      return { ...rest, ...fs, held: code.language }
    }),
  }
}

/** A string in double quotes for sh, Python and HTTP headers alike (none of ours holds a quote or backslash). */
const q = (s: string) => `"${s}"`

/** host[:port] of the server address. */
export function hostOf(server: string): string {
  try {
    return new URL(server).host
  } catch {
    return server.replace(/^[a-z]+:\/\//i, '')
  }
}

function topicURL(p: SnippetParams): string {
  return `${p.server}/${p.topic}`
}

export const SNIPPETS: Snippet[] = [
  {
    id: 'curl',
    label: 'curl',
    group: 'scripts',
    gets: 'A message from one command: a quick try, or a script that has curl.',
    suggest: 'backups',
    intro: 'One command, for a quick try or a script that already has curl.',
    usesToken: true,
    render: (p) => ({
      kind: 'code',
      language: 'sh',
      text: [
        `curl ${topicURL(p)} \\`,
        `  -H ${q(`Authorization: Bearer ${p.token}`)} \\`,
        `  -H ${q(`Title: ${EXAMPLE.title}`)} \\`,
        `  -d ${q(EXAMPLE.message)}`,
      ].join('\n'),
    }),
    arrives: () => EXAMPLE,
  },
  {
    id: 'shell',
    label: 'Shell',
    group: 'scripts',
    gets: 'A function your scripts and cron jobs call when something is done or broken.',
    suggest: 'backups',
    intro: 'A function for scripts and cron jobs. It works as copied; a SKIRL_TOKEN set in the environment is used instead of the token on its first line.',
    usesToken: true,
    render: (p) => ({
      kind: 'code',
      language: 'sh',
      text: [
        `# The token. A SKIRL_TOKEN set in the environment (crontab, systemd unit, .env) wins; then the next line can go.`,
        `SKIRL_TOKEN="\${SKIRL_TOKEN:-${p.token}}"`,
        `notify() {`,
        `  curl -fsS ${q(topicURL(p))} \\`,
        `    -H "Authorization: Bearer $SKIRL_TOKEN" \\`,
        `    -H "Title: $1" \\`,
        `    -d "$2" >/dev/null`,
        `}`,
        ``,
        `notify ${q(EXAMPLE.title)} ${q(EXAMPLE.message)}`,
      ].join('\n'),
    }),
    arrives: () => EXAMPLE,
  },
  {
    id: 'python',
    label: 'Python',
    group: 'scripts',
    gets: 'A message from a Python script, with nothing to install.',
    suggest: 'scripts',
    intro: 'Standard library only: nothing to install.',
    usesToken: true,
    render: (p) => ({
      kind: 'code',
      language: 'python',
      text: [
        `import urllib.request`,
        ``,
        `request = urllib.request.Request(`,
        `    ${q(topicURL(p))},`,
        `    data=${q(EXAMPLE.message)}.encode(),`,
        `    headers={`,
        `        "Authorization": ${q(`Bearer ${p.token}`)},`,
        `        "Title": ${q(EXAMPLE.title)},`,
        `    },`,
        `)`,
        `urllib.request.urlopen(request, timeout=10)`,
      ].join('\n'),
    }),
    arrives: () => EXAMPLE,
  },
  {
    id: 'apprise',
    label: 'Apprise',
    group: 'scripts',
    gets: 'Messages from any tool that sends through Apprise.',
    suggest: 'apprise',
    intro: 'The URL works anywhere Apprise takes one; Apprise sees the token by its tk_ prefix.',
    usesToken: true,
    render: (p) => ({
      kind: 'code',
      language: 'sh',
      text: `apprise -t ${q(EXAMPLE.title)} -b ${q(EXAMPLE.message)} \\\n  ${q(appriseURL(p))}`,
    }),
    arrives: () => EXAMPLE,
  },
  {
    id: 'uptime-kuma',
    label: 'Uptime Kuma',
    group: 'monitoring',
    gets: 'A message when a monitor goes down, and when it is back up.',
    suggest: 'uptime',
    intro: 'Settings → Notifications → Set Up Notification, then these values. Its Test button sends "Skirl Testing".',
    usesToken: true,
    // Uptime Kuma 2.5.12 sends Up and Test messages at Priority, and Down
    // messages at Priority for DOWN-events (server/notification-providers/ntfy.js):
    // down is high, the rest default (docs/specs/T3.md, item 18).
    render: (p) => ({
      kind: 'fields',
      fields: [
        { label: 'Notification Type', value: 'ntfy' },
        { label: 'Friendly Name', value: 'Skirl' },
        { label: 'ntfy Topic', value: p.topic, mono: true },
        { label: 'Server URL', value: p.server, mono: true },
        { label: 'Priority', value: '3' },
        { label: 'Priority for DOWN-events', value: '4' },
        { label: 'Authentication Method', value: 'Access Token' },
        { label: 'Access Token', value: p.token, mono: true },
      ],
    }),
    // Uptime Kuma 2.5.12's Test button: the text is the Friendly Name plus
    // " Testing" (server/server.js), the title the topic plus
    // " [Uptime-Kuma]" (server/notification-providers/ntfy.js).
    arrives: (p) => ({ title: `${p.topic} [Uptime-Kuma]`, message: 'Skirl Testing' }),
  },
  {
    id: 'home-assistant',
    label: 'Home Assistant',
    group: 'other',
    gets: 'Notifications from your Home Assistant automations.',
    suggest: 'home',
    intro: 'The built-in ntfy integration signs in with your user name and password and makes its own token, "Home Assistant".',
    usesToken: false,
    render: (p) => ({
      kind: 'steps',
      steps: [
        { text: 'Settings → Devices & services → Add integration → ntfy.' },
        { text: 'Fill in, and leave "Verify SSL certificate" on:', fields: [{ label: 'Service URL', value: p.server, mono: true }] },
        {
          text: 'Under Authentication, your Skirl sign-in. The token it makes shows in Settings → Access tokens.',
          fields: [
            { label: 'Username', value: p.username, mono: true },
            { label: 'Password', value: 'your Skirl password' },
          ],
        },
        { text: 'Add topic:', fields: [{ label: 'Topic', value: p.topic, mono: true }] },
      ],
    }),
    arrives: () => EXAMPLE,
  },
]

/** ntfys:// for an https server, ntfy:// for plain http. */
export function appriseURL(p: SnippetParams): string {
  const scheme = p.server.startsWith('https:') ? 'ntfys' : 'ntfy'
  return `${scheme}://${p.token}@${hostOf(p.server)}/${p.topic}`
}

/** The text a Copy button copies. */
export function copyText(r: Rendered): string {
  if (r.kind === 'code') return r.text
  if (r.kind === 'steps') return r.steps.flatMap((s) => [...(s.fields ?? []).map((f) => `${f.label}: ${f.value}`), ...(s.code ? [s.code.text] : [])]).join('\n')
  return r.fields.map((f) => `${f.label}: ${f.value}`).join('\n')
}
