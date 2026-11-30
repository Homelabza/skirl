// SPDX-License-Identifier: AGPL-3.0-only

// The wizard's list of steps (routes/Setup.tsx): each with its title, what
// was chosen or found, and whether it is done.

import type { SetupSettings, User } from '../api/types.ts'
import type { CheckId } from './checks.ts'
import type { Connection } from './run.ts'
import { TITLES } from './titles.ts'

export type StepInfo = { n: number; title: string; sub: string; done: boolean; problem?: boolean }

/**
 * The five steps, step being the one shown. Once setup is finished every
 * step is done, whichever is shown, each with what was chosen (RC1: /setup
 * after setup showed step 5 ticked and step 4 not, the steps before the
 * one shown being the only ones it counted). Run setup again on
 * Diagnostics opens the same list.
 */
export function wizardSteps(admin: User | null, settings: SetupSettings | null, conn: Connection | null, step: number, now = new Date()): StepInfo[] {
  const finished = !!settings?.completed_at
  const problems = conn ? conn.results.filter((r) => r.status !== 'pass').length : 0
  const skipped = (settings?.skipped ?? []).filter((id): id is CheckId => id in TITLES)
  // What step 3 found in this browser; once finished without a test here,
  // what was chosen then: every check passed, or the ones gone on without.
  const connection = conn
    ? { sub: problems ? `${problems} of ${conn.results.length} checks need a fix` : 'Every check passed', problem: problems > 0 }
    : finished
      ? { sub: skipped.length ? `Went on without: ${skipped.map((id) => TITLES[id][0]).join(', ')}` : 'Every check passed', problem: skipped.length > 0 }
      : { sub: 'Run from this browser', problem: false }
  return [
    { n: 1, title: 'Admin account', sub: admin ? `Created · ${admin.username}` : 'The account that runs Skirl', done: !!admin },
    { n: 2, title: 'Public address', sub: settings?.base_url.value || 'Where people reach Skirl', done: !!settings?.base_url.value && (finished || step > 2) },
    { n: 3, title: 'Connection test', sub: connection.sub, done: finished || (!!conn && step > 3), problem: connection.problem },
    { n: 4, title: 'Push keys', sub: 'Generated for you, nothing to paste', done: finished || step > 4 },
    {
      n: 5,
      title: 'Test notification',
      sub: finished ? `Setup finished ${finishedOn(settings.completed_at, now)}` : 'Sent to this browser and your phone',
      done: finished,
    },
  ]
}

/** "today", "on 3 Dec": when setup was finished. */
function finishedOn(unix: number, now: Date): string {
  const d = new Date(unix * 1000)
  if (d.toDateString() === now.toDateString()) return 'today'
  return `on ${new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: d.getFullYear() === now.getFullYear() ? undefined : 'numeric' }).format(d)}`
}
