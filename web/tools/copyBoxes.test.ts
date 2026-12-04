// SPDX-License-Identifier: AGPL-3.0-only

// A command is always alone in its own copy box, and what it prints is shown
// apart from it: someone pasted "run curl -sS https://…/v1/health: it
// answers {"healthy":true}" into a shell. This fails for a shell command in
// prose: in a sender's steps and intro (snippets.ts, webhookSnippets.ts), in
// a help page outside its code blocks (docs/help/), and in the app's own
// text (inline <code> or plain JSX text in web/src). A copy box holds
// commands only: no "$ " prompt and no output.
//
// And every Copy is the one CopyButton, drawn as the code boxes draw it
// (docs/specs/P1.md, section 1: it was drawn four ways): no class of its own,
// and no copy control made by hand but the three listed below, each drawn
// as what it stands among. e2e/copyButtons.ts measures the same on every
// page.

import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { parseAst } from 'vite'
import { describe, expect, it } from 'vitest'
import { type Rendered, SNIPPETS, type SnippetParams } from '../src/topic/snippets.ts'
import { WAZUH_LEVELS, WEBHOOKS } from '../src/topic/webhookSnippets.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const SRC = join(ROOT, 'web/src')

/** Programs someone would type: in inline code, any of them with an argument is a command. */
const PROGRAMS = [
  'apt', 'apt-get', 'base64', 'bash', 'brew', 'caddy', 'cat', 'chmod', 'chown', 'cloudflared', 'cp', 'curl', 'dig', 'dnf', 'docker',
  'dscacheutil', 'echo', 'env', 'export', 'git', 'go', 'grep', 'head', 'helm', 'ipconfig', 'iptables', 'jq', 'journalctl', 'kill',
  'killall', 'kubectl', 'launchctl', 'ls', 'lsof', 'make', 'mkdir', 'mv', 'nc', 'netstat', 'nft', 'nginx', 'nslookup', 'npm', 'npx',
  'openssl', 'ping', 'pip', 'podman', 'powershell', 'ps', 'python', 'python3', 'resolvectl', 'rm', 'scp', 'service', 'sh', 'skirl',
  'sqlite3', 'ss', 'ssh', 'sudo', 'systemctl', 'tail', 'tailscale', 'tar', 'traceroute', 'ufw', 'unzip', 'update-ca-certificates',
  'update-ca-trust', 'wazuh-control', 'wget', 'zypper',
]
/** Programs whose name followed by an option, a path or an address is a command even in plain prose. */
const UNMISTAKABLE = ['chmod', 'chown', 'curl', 'openssl', 'resolvectl', 'update-ca-certificates', 'update-ca-trust', 'wget']
/** …and these with a subcommand too ("systemctl restart wazuh-manager"). */
const WITH_SUBCOMMANDS = ['apt-get', 'cloudflared', 'dnf', 'docker', 'journalctl', 'kubectl', 'npx', 'podman', 'sudo', 'systemctl', 'wazuh-control', 'zypper']
const alt = (words: string[]) => words.map((w) => w.replace(/[-.]/g, '\\$&')).join('|')
const INLINE_COMMAND = new RegExp(`^(?:sudo\\s+)?(?:(?:${alt(PROGRAMS)})\\s+\\S|(?:\\.?/[\\w.-]+)+/(?:bin|sbin|integrations)/[\\w.-]+(?:\\s|$))`)
const PROSE_COMMAND = new RegExp(
  `(?<![\\w/.-])(?:(?:${alt([...UNMISTAKABLE, ...WITH_SUBCOMMANDS])})\\s+(?:-{1,2}[a-zA-Z]|/|https?:)|(?:${alt(WITH_SUBCOMMANDS)})\\s+[a-z][\\w-]*\\s+\\S)`,
)

type Found = { where: string; text: string }

/** A command in prose: inline code that is one, or plain text holding one. */
function inProse(where: string, prose: string, inline: string[]): Found[] {
  const found: Found[] = []
  for (const code of inline) if (INLINE_COMMAND.test(code.trim())) found.push({ where, text: code.trim() })
  const m = PROSE_COMMAND.exec(prose)
  if (m) found.push({ where, text: prose.slice(Math.max(0, m.index - 20), m.index + 60).replace(/\s+/g, ' ') })
  return found
}

/** A copy box's text: commands only, never a prompt ("$ ") before them. */
function inBox(where: string, text: string): Found[] {
  return text
    .split('\n')
    .filter((l) => /^\s*\$ /.test(l))
    .map((l) => ({ where: `${where} (a prompt in a copy box)`, text: l }))
}

// --- Senders' steps -------------------------------------------------------

const TOKEN = 'tk_exampleexampleexampleexample1'
const P: SnippetParams = { server: 'https://notify.example.com', topic: 'alerts', token: TOKEN, username: 'ops' }

function senderText(where: string, r: Rendered): Found[] {
  if (r.kind === 'code') return inBox(where, r.text)
  if (r.kind === 'fields') return []
  return r.steps.flatMap((s, i) => [
    ...inProse(`${where}, step ${i + 1}`, s.text, []),
    ...(s.code ? inBox(`${where}, step ${i + 1}`, s.code.text) : []),
  ])
}

function senders(): Found[] {
  const found: Found[] = []
  for (const s of SNIPPETS) {
    found.push(...inProse(`sender ${s.id}: intro`, s.intro, []), ...senderText(`sender ${s.id}`, s.render(P)))
  }
  for (const h of WEBHOOKS) {
    found.push(...inProse(`sender ${h.id}: intro`, h.intro, []))
    for (const level of WAZUH_LEVELS) found.push(...senderText(`sender ${h.id}`, h.render({ ...P, events: '', level })))
  }
  return found
}

// --- Help pages -----------------------------------------------------------

function helpPages(): Found[] {
  const found: Found[] = []
  for (const name of readdirSync(HELP).filter((f) => f.endsWith('.md'))) {
    const md = readFileSync(join(HELP, name), 'utf8')
    const fences = [...md.matchAll(/^[ \t]*```(\w*)\n([\s\S]*?)^[ \t]*```$/gm)]
    for (const f of fences) found.push(...inBox(`docs/help/${name}`, f[2]))
    const prose = md.replace(/^[ \t]*```\w*\n[\s\S]*?^[ \t]*```$/gm, '').replace(/<!--[\s\S]*?-->/g, '')
    for (const para of prose.split(/\n\s*\n/)) {
      const inline = [...para.matchAll(/`([^`\n]+)`/g)].map((m) => m[1])
      const plain = para.replace(/`[^`\n]+`/g, '').replace(/\]\([^)]*\)/g, ']')
      found.push(...inProse(`docs/help/${name}`, plain, inline))
    }
  }
  return found
}

// --- The app's own text ---------------------------------------------------

type Node = { type: string; [key: string]: unknown }

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) return sources(p)
    return /\.tsx$/.test(name) && !/\.test\.tsx$/.test(name) ? [p] : []
  })
}

const tagName = (n: Node) => {
  const name = (n.openingElement as Node | undefined)?.name as Node | undefined
  return name?.type === 'JSXIdentifier' ? String(name.name) : ''
}

/** The text a JSX element's children show: literals as they are, expressions as X. */
function textOf(children: Node[]): string {
  return children
    .map((c) => {
      if (c.type === 'JSXText') return String(c.value)
      if (c.type !== 'JSXExpressionContainer') return 'X'
      const e = c.expression as Node
      if (e.type === 'Literal' && typeof e.value === 'string') return e.value
      if (e.type === 'TemplateLiteral') return (e.quasis as Node[]).map((q) => String((q.value as { cooked: string }).cooked)).join('X')
      return e.type === 'JSXEmptyExpression' ? '' : 'X'
    })
    .join('')
}

function appText(): Found[] {
  const found: Found[] = []
  for (const file of sources(SRC)) {
    const where = relative(ROOT, file)
    const ast = parseAst(readFileSync(file, 'utf8'), { lang: 'tsx' }) as unknown as Node
    const walk = (n: unknown, inPre: boolean) => {
      if (!n || typeof n !== 'object') return
      if (Array.isArray(n)) return n.forEach((c) => walk(c, inPre))
      const node = n as Node
      if (node.type === 'JSXElement') {
        const tag = tagName(node)
        const kids = (node.children as Node[]) ?? []
        if (tag === 'code' && !inPre) found.push(...inProse(where, '', [textOf(kids)]))
        else if (tag !== 'pre' && tag !== 'code') {
          const plain = kids.filter((k) => k.type === 'JSXText' || k.type === 'JSXExpressionContainer')
          if (plain.length) found.push(...inProse(where, textOf(plain), []))
        }
        walk(node.openingElement, inPre)
        return kids.forEach((c) => walk(c, inPre || tag === 'pre'))
      }
      for (const [k, v] of Object.entries(node)) if (k !== 'type' && k !== 'start' && k !== 'end') walk(v, inPre)
    }
    walk(ast, false)
  }
  return found
}

describe('a command is always alone in its own copy box', () => {
  it('in every sender’s steps', () => expect(senders()).toEqual([]))
  it('in every help page', () => expect(helpPages()).toEqual([]))
  it('in the app’s own text', () => expect(appText()).toEqual([]))
  it('catches the sentence that was pasted', () => {
    expect(inProse('x', 'From the machine that sends, run : it answers .', ['curl -sS https://notify.example.com/v1/health'])).toHaveLength(1)
    expect(inProse('x', 'run curl -sS https://notify.example.com/v1/health: it answers', [])).toHaveLength(1)
    expect(inProse('x', 'Restart the manager:', [])).toEqual([])
    expect(inProse('x', 'the curl command, and Docker’s logs', ['curl'])).toEqual([])
    expect(inProse('x', ' makes curl fail when Skirl refuses the message', ['-f'])).toEqual([])
    expect(inProse('x', 'then systemctl restart wazuh-manager, and', [])).toHaveLength(1)
  })
})

// --- Copy buttons ---------------------------------------------------------

/** What copies without CopyButton, and why it is drawn otherwise. */
const COPIES_OTHERWISE: Record<string, string> = {
  'web/src/components/MessageDetails.tsx': 'Copy link to message, an item of the message’s menu, drawn as its other items',
  'web/src/components/MessageActions.tsx': 'a sender’s own copy button on a message, labelled and drawn as the sender’s other buttons',
  'web/src/help/HelpMarkdown.tsx': 'the # beside a heading, which copies the link to it',
}
const OWN_COPY = ['web/src/components/CopyButton.tsx', 'web/src/lib/clipboard.ts']

/** An element's name as written: button, Link, Menu.Item. */
const jsxName = (n: Node): string => {
  const name = (n.openingElement as Node | undefined)?.name as Node | undefined
  if (name?.type === 'JSXIdentifier') return String(name.name)
  if (name?.type === 'JSXMemberExpression') return `${String((name.object as Node).name)}.${String((name.property as Node).name)}`
  return ''
}

function copyControls(): string[] {
  const found: string[] = []
  const all = (dir: string): string[] =>
    readdirSync(dir).flatMap((name) => {
      const p = join(dir, name)
      if (statSync(p).isDirectory()) return all(p)
      return /\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name) ? [p] : []
    })
  for (const file of all(SRC)) {
    const where = relative(ROOT, file)
    const src = readFileSync(file, 'utf8')
    if (!OWN_COPY.includes(where) && !COPIES_OTHERWISE[where] && /navigator\.clipboard|lib\/clipboard/.test(src)) found.push(`${where}: copies without CopyButton`)
    if (!file.endsWith('.tsx')) continue
    const walk = (n: unknown) => {
      if (!n || typeof n !== 'object') return
      if (Array.isArray(n)) return n.forEach(walk)
      const node = n as Node
      if (node.type === 'JSXElement') {
        const name = jsxName(node)
        const attrs = ((node.openingElement as Node).attributes as Node[]) ?? []
        if (name === 'CopyButton' && attrs.some((a) => a.type !== 'JSXAttribute' || (a.name as Node).name === 'className')) found.push(`${where}: a CopyButton given a class or props spread: it is drawn one way`)
        const text = textOf((node.children as Node[]) ?? []).trim()
        if (['button', 'a', 'Link', 'Menu.Item'].includes(name) && /^(Copy|Copied)\b/.test(text) && !COPIES_OTHERWISE[where]) found.push(`${where}: a <${name}> "${text}" made by hand: use CopyButton`)
      }
      for (const [k, v] of Object.entries(node)) if (k !== 'type' && k !== 'start' && k !== 'end') walk(v)
    }
    walk(parseAst(src, { lang: 'tsx' }))
  }
  return found
}

/** The classes of CopyButton's button, as written, and whether it takes a class from outside. */
function copyButtonClass(): { classes: string[]; takesClass: boolean } {
  const src = readFileSync(join(SRC, 'components/CopyButton.tsx'), 'utf8')
  const classes: string[] = []
  const walk = (n: unknown) => {
    if (!n || typeof n !== 'object') return
    if (Array.isArray(n)) return n.forEach(walk)
    const node = n as Node
    if (node.type === 'JSXElement' && jsxName(node) === 'button') {
      for (const a of ((node.openingElement as Node).attributes as Node[]) ?? []) {
        const v = a.value as Node | undefined
        if (a.type === 'JSXAttribute' && (a.name as Node).name === 'className') classes.push(v?.type === 'Literal' ? String(v.value) : '(an expression)')
      }
    }
    for (const [k, v] of Object.entries(node)) if (k !== 'type' && k !== 'start' && k !== 'end') walk(v)
  }
  walk(parseAst(src, { lang: 'tsx' }))
  const at = src.indexOf('export function CopyButton(')
  return { classes, takesClass: at < 0 || /className/.test(src.slice(at, src.indexOf(') {', at))) }
}

describe('every Copy', () => {
  it('is drawn as the code boxes draw it, whatever its label', () => {
    expect(copyButtonClass()).toEqual({ classes: ['btn btn-outline btn-small'], takesClass: false })
  })

  it('is the CopyButton, with no class of its own, but where it stands among other things', () => expect(copyControls()).toEqual([]))
})
