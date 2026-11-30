// SPDX-License-Identifier: AGPL-3.0-only

// The parts of a sender's help page made from the senders' table (SEC3,
// A3), written there by tools/helpSenders.test.ts (npm run help-senders):
// where to do it, at the top, which the app shows as buttons
// (help/SetupHere.tsx) and GitHub as the text; and, for a sender with files
// of Skirl's own, their revisions and what to repeat for each (upgrades.ts).

import { knowable, SENDERS, type SenderId } from './senders.ts'
import { type Rendered, SNIPPETS, type SnippetParams } from './snippets.ts'
import { currentRevision, stepNumbers, stepsText, upgradesOf } from './upgrades.ts'
import { WEBHOOKS } from './webhookSnippets.ts'

/** The help pages' example values (docs/help/sending.md). */
export const EXAMPLE_PARAMS = (topic: string): SnippetParams => ({
  server: 'https://notify.example.com',
  topic,
  token: 'tk_replace_with_your_token',
  username: 'your-username',
})

/** A sender's steps as its help page shows them: with the example values. */
export function exampleSteps(id: SenderId): { intro: string; r: Rendered } {
  const plain = SNIPPETS.find((s) => s.id === id)
  if (plain) return { intro: plain.intro, r: plain.render(EXAMPLE_PARAMS(plain.suggest)) }
  const hook = WEBHOOKS.find((s) => s.id === id)
  if (!hook) throw new Error(`no sender ${id}`)
  return { intro: hook.intro, r: hook.render({ ...EXAMPLE_PARAMS(hook.suggest), events: '' }) }
}

/** The one sentence under the buttons: what the app fills in. */
export function setupLine(id: SenderId): string {
  const { r } = exampleSteps(id)
  const what =
    r.kind === 'code'
      ? r.language === 'shell'
        ? 'The command there is'
        : 'The code there is'
      : r.kind === 'steps' && r.steps.some((s) => s.code)
        ? 'The commands there are'
        : 'The values there are'
  const usesToken = SNIPPETS.find((s) => s.id === id)?.usesToken ?? true
  return `${what} filled in with this server’s address, the topic and ${usesToken ? 'the token' : 'your user name'}.`
}

/** Where to do it, as the help page's text (GitHub shows it; the app shows SetupHere instead). */
export function setupMarkdown(id: SenderId): string {
  const label = SENDERS.find((s) => s.id === id)?.label ?? id
  const where = knowable(id)
    ? `and **Open your setup** goes to the **Send to this topic** tab of each of your topics ${label} already sends to`
    : 'and each topic’s **Send to this topic** tab has the same steps for that topic'
  return `**Set this up** in the app: **Connect a system → ${label}** walks you through it, ${where}. ${setupLine(id)}\n`
}

/** The help page's "After an upgrade", for a sender with files of Skirl's own; "" for any other. */
export function upgradesMarkdown(id: SenderId): string {
  const u = upgradesOf(id)
  if (!u) return ''
  const label = SENDERS.find((s) => s.id === id)?.label ?? id
  const { r } = exampleSteps(id)
  const rows = u.revisions.map((x) => {
    const steps = stepsText(stepNumbers(r, x.repeat))
    return `| ${x.revision} | ${x.changed} | ${steps.charAt(0).toUpperCase()}${steps.slice(1)} |`
  })
  return [
    '## After an upgrade',
    '',
    `${label}’s files have a revision of their own, a number raised by one when their content changes and only then: the files above are revision ${currentRevision(u)}. An upgrade of Skirl that leaves them as they are asks nothing of the ${label} side. Each revision is listed with the steps above to repeat on files older than it; installing the current files once covers every revision since theirs.`,
    '',
    `A topic’s **Send to this topic** tab says which revision the ${label} files sending to it are and, unless they are the current one, the steps to repeat. Files say their revision from revision ${u.reports_from} on, and the setup check prints it first; older files say nothing, so the tab lists every revision for them.`,
    '',
    '| Revision | What changed | Repeat |',
    '|---|---|---|',
    ...rows,
    '',
  ].join('\n')
}
