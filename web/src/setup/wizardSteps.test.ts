// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { SetupSettings, User } from '../api/types.ts'
import type { CheckId } from './checks.ts'
import type { Connection } from './run.ts'
import { wizardSteps } from './wizardSteps.ts'

// RC1, the owner's review of PR #31: /setup after setup was done showed
// step 5 ticked and step 4 not. Once setup is finished the wizard (plain
// /setup, or Run setup again on Diagnostics) shows every step done, with
// what was chosen. A member never sees it (e2e/wizard.spec.ts).

const admin = { id: 1, username: 'admin', display_name: 'Admin', role: 'admin', can_create_topics: true } as User
const NOW = new Date(2026, 10, 29, 12)
const settings = (completedAt: number, skipped: string[] = []): SetupSettings => ({
  base_url: { value: 'https://notify.example.com', locked: false },
  proxy_enabled: { value: false, locked: false },
  proxy_trusted: { value: [], locked: false },
  skipped,
  completed_at: completedAt,
})
const IDS: CheckId[] = ['https', 'address', 'host', 'scheme', 'visitor-address', 'websocket', 'stream']
const conn = (bad: CheckId[] = []) => ({ results: IDS.map((id) => ({ id, status: bad.includes(id) ? 'fail' : 'pass', found: '' })), proxy: 'nginx', probe: null, clock: null }) as Connection
const done = (s: ReturnType<typeof wizardSteps>) => s.filter((x) => x.done).map((x) => x.n)

describe('the wizard after setup', () => {
  const finished = settings(Math.floor(NOW.getTime() / 1000) - 3600)

  it('shows every step done, whichever step is open, and what was chosen', () => {
    for (const step of [2, 3, 4, 5]) {
      const list = wizardSteps(admin, finished, null, step, NOW)
      expect(done(list), `step ${step} open`).toEqual([1, 2, 3, 4, 5])
      expect(list.map((s) => s.sub)).toEqual([
        'Created · admin',
        'https://notify.example.com',
        'Every check passed',
        'Generated for you, nothing to paste',
        'Setup finished today',
      ])
      expect(list.some((s) => s.problem)).toBe(false)
    }
  })

  it('says which connection checks it went on without', () => {
    const list = wizardSteps(admin, settings(finished.completed_at, ['websocket', 'stream']), null, 3, NOW)
    expect(list[2]).toMatchObject({ done: true, problem: true, sub: 'Went on without: Live connection gets through, Messages stream without delay' })
  })

  it('shows the connection test run again in this browser', () => {
    const list = wizardSteps(admin, finished, conn(['websocket', 'stream']), 3, NOW)
    expect(list[2]).toMatchObject({ done: true, problem: true, sub: '2 of 7 checks need a fix' })
    expect(done(list)).toEqual([1, 2, 3, 4, 5])
  })

  it('says when setup was finished on another day', () => {
    const list = wizardSteps(admin, settings(Math.floor(new Date(2026, 10, 3, 9).getTime() / 1000)), null, 2, NOW)
    expect(list[4].sub).toMatch(/^Setup finished on .*3/)
  })
})

describe('the wizard before setup is finished', () => {
  const open = settings(0)
  it('ticks the steps gone through, and the test notification only once finished', () => {
    expect(done(wizardSteps(null, null, null, 1, NOW))).toEqual([])
    expect(done(wizardSteps(admin, open, null, 2, NOW))).toEqual([1])
    expect(done(wizardSteps(admin, open, null, 3, NOW))).toEqual([1, 2])
    expect(done(wizardSteps(admin, open, conn(), 4, NOW))).toEqual([1, 2, 3])
    expect(done(wizardSteps(admin, open, conn(), 5, NOW))).toEqual([1, 2, 3, 4])
    expect(wizardSteps(admin, open, null, 3, NOW)[2].sub).toBe('Run from this browser')
    expect(wizardSteps(admin, open, null, 5, NOW)[4].sub).toBe('Sent to this browser and your phone')
  })
})
