// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { settled, type TestFact, testLines, THE_DEVICE } from '../push/selfTest.ts'
import { useEverySecond, useFollowedTest } from '../push/useFollowedTest.ts'
import { StatusIcon } from './StatusIcon.tsx'

const ICON = { pass: 'ok', fail: 'failed', warn: 'warning', skipped: 'warning' } as const

/**
 * The admin's "Send a test" (docs/specs/T5.md, section 3): the last three
 * lines of "Check this device", sent, arrived and handled without an
 * error, followed until each has its answer. The device is anyone's, the
 * page the admin's: the lines say "the device", not "this device".
 */
export function TestResult({ fact }: { fact: TestFact }) {
  const [now, setNow] = useState(() => Date.now())
  const ls = testLines(useFollowedTest(fact), now, undefined, THE_DEVICE)
  useEverySecond(!settled(ls), setNow)
  return (
    <ul className="test-result" aria-label="Test result" aria-live="polite">
      {ls
        .filter((l) => !l.later && l.status !== 'skipped')
        .map((l) => (
          <li key={l.id} className="test-result-line" data-check={`self-${l.id}`} data-status={l.status}>
            {l.status === 'wait' ? <span className="check-spinner" aria-hidden="true" /> : <StatusIcon kind={ICON[l.status]} />}
            <span>{l.found}</span>
          </li>
        ))}
    </ul>
  )
}
