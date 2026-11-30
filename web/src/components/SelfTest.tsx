// SPDX-License-Identifier: AGPL-3.0-only

import { useRef, useState } from 'react'
import { type Facts, type Line, lines, settled } from '../push/selfTest.ts'
import { runSelfTest } from '../push/selfTestRun.ts'
import { browserSelfTestEnv } from '../push/selfTestEnv.ts'
import { useEverySecond, useFollowedTest } from '../push/useFollowedTest.ts'
import { CheckLine } from './CheckLine.tsx'
import { LearnMore } from './LearnMore.tsx'

const STATUS = { pass: 'pass', fail: 'fail', warn: 'warn', wait: 'running', skipped: 'skipped' } as const

/** One line per step, as the wizard's checks are shown. */
export function StepLines({ lines: ls, label }: { lines: Line[]; label: string }) {
  return (
    <div className="checks selftest-lines" role="group" aria-label={label} aria-busy={!settled(ls)}>
      {ls.map((l) => (
        <CheckLine key={l.id} check={`self-${l.id}`} status={STATUS[l.status]} title={l.title} found={l.found} means={l.fix} />
      ))}
    </div>
  )
}

/** "Check this device" (docs/specs/T5.md, section 3), on Settings → Notifications. */
export function SelfTest() {
  const [facts, setFacts] = useState<Facts | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const run = useRef(0)
  const test = useFollowedTest(facts?.test)
  const ls = facts ? lines({ ...facts, test }, now) : null
  const busy = ls ? !settled(ls) : false
  useEverySecond(busy, setNow)
  const start = () => {
    const mine = ++run.current
    setNow(Date.now())
    setFacts({ done: false })
    void runSelfTest(browserSelfTestEnv(), (f) => {
      if (run.current === mine) setFacts(f)
    })
  }
  return (
    <section className="selftest" aria-labelledby="selftest-h">
      <h3 className="selftest-title" id="selftest-h">
        Check this device
      </h3>
      <p className="muted small">
        Goes through each step a notification takes here, sends a test, and says which step fails and what to do.{' '}
        <LearnMore page="phones" heading="check-this-device" />
      </p>
      <div>
        <button type="button" className="btn btn-outline" disabled={busy} onClick={start}>
          {busy ? 'Checking…' : ls ? 'Check this device again' : 'Check this device'}
        </button>
      </div>
      {ls && <StepLines lines={ls} label="Check this device" />}
    </section>
  )
}
