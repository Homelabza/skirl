// SPDX-License-Identifier: AGPL-3.0-only

// What to repeat when a sender's files change (SEC3, A3). A sender with
// files of Skirl's own (the Wazuh integration) has a data file in
// upgrades/, named by its id. Those files have a revision: a number of
// their own, raised by one when their content changes and only then,
// whatever the release. The data lists each revision, newest first, with
// what it changed and the steps to repeat, by their ids (Step.id), on files
// older than it. The Send tab says which revision a topic's sender reports
// (topic.senders) and, unless it is the current one, the steps to repeat;
// the sender's help page lists them all (its generated "After an upgrade").
// tools/senderSetup.test.ts holds the files to the newest revision's
// fingerprint: a change to them without a new revision fails, and so does a
// new revision whose files did not change.

import type { SenderId } from './senders.ts'
import { numberedSteps, type Rendered } from './snippets.ts'

export type Revision = {
  revision: number
  /** The SHA-256 of the files at this revision (from reports_from on): see the data's "_". */
  fingerprint?: string
  changed: string
  repeat: string[]
}

export type SenderUpgrades = {
  /** The sender's files in the repository. */
  files: string[]
  /** The first revision whose files say which they are; older files say nothing. */
  reports_from: number
  /** Newest first; the newest is the files in the repository now. Revision 1, the first files, changed nothing. */
  revisions: Revision[]
}

const data = import.meta.glob<SenderUpgrades>('./upgrades/*.json', { eager: true, import: 'default' })

/** The revisions of a sender's files, if it has files of Skirl's own. */
export function upgradesOf(id: SenderId): SenderUpgrades | undefined {
  return data[`./upgrades/${id}.json`]
}

/** The senders with revisions, by the data files there are. */
export function sendersWithUpgrades(): string[] {
  return Object.keys(data).map((k) => k.replace(/^\.\/upgrades\/|\.json$/g, ''))
}

/** The revision of the files this Skirl shows to install. */
export function currentRevision(u: SenderUpgrades): number {
  return u.revisions[0].revision
}

export type Pending = {
  /** The files said a revision this Skirl has. */
  known: boolean
  current: number
  /** The revisions after the files', newest first: every one when not known, as each may be. */
  after: Revision[]
  /** The steps of those together, which installing the current files once covers. */
  repeat: string[]
}

/** Where a sender's files stand, from the revision they reported (none, or one this Skirl does not have: not known). */
export function pending(u: SenderUpgrades, revision: number | undefined): Pending {
  const current = currentRevision(u)
  const known = revision !== undefined && Number.isInteger(revision) && revision >= 1 && revision <= current
  const after = known ? u.revisions.filter((r) => r.revision > revision) : u.revisions
  return { known, current, after, repeat: [...new Set(after.flatMap((r) => r.repeat))] }
}

/** The numbers (from 1) of these steps in a sender's rendered steps, in order; none for steps it does not have. */
export function stepNumbers(r: Rendered, ids: string[]): number[] {
  if (r.kind !== 'steps') return []
  // An alternative is part of the step it is drawn under.
  return numberedSteps(r.steps).flatMap(({ n, step, alternatives }) => ([step, ...alternatives].some((s) => s.id && ids.includes(s.id)) ? [n] : []))
}

/** "step 3", "steps 1 and 2", "steps 1, 2, 5 and 6", "steps 1 to 6". */
export function stepsText(n: number[]): string {
  if (n.length === 0) return 'no steps'
  if (n.length === 1) return `step ${n[0]}`
  if (n.length > 2 && n.every((x, i) => i === 0 || x === n[i - 1] + 1)) return `steps ${n[0]} to ${n[n.length - 1]}`
  return `steps ${n.slice(0, -1).join(', ')} and ${n[n.length - 1]}`
}
