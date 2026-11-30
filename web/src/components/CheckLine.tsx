// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import type { CheckStatus } from '../api/types.ts'
import { checkHelp } from '../help/entries.ts'
import { iconFor } from '../setup/titles.ts'
import { HelpEntry } from './HelpEntry.tsx'
import { StatusIcon } from './StatusIcon.tsx'

const SPOKEN: Record<CheckStatus | 'running', string> = { pass: 'Passed', warn: 'Warning', fail: 'Failed', skipped: 'Skipped', running: 'Running' }

/**
 * One check: its icon, a title, what was found, and for a problem what it
 * means; children (the fix) below.
 */
export function CheckLine({
  check,
  status,
  title,
  found,
  means,
  children,
}: {
  check?: string
  status: CheckStatus | 'running'
  title: string
  found: string
  means?: string
  children?: ReactNode
}) {
  const icon = iconFor(status)
  const problem = status === 'warn' || status === 'fail'
  return (
    <div className={`check-line${status === 'fail' ? ' is-failed' : ''}${status === 'warn' ? ' is-warning' : ''}`} data-check={check} data-status={status}>
      <span className="check-line-icon">{icon ? <StatusIcon kind={icon} /> : <span className="check-spinner" aria-hidden="true" />}</span>
      <div className="check-line-body">
        <div className="check-line-text">
          <span className="check-line-title">
            <span className="visually-hidden">{SPOKEN[status]}: </span>
            {title}
          </span>
          <span className="check-line-found">
            {found}
            {problem && means ? ` ${means}` : ''} <HelpEntry to={checkHelp(check)} />
          </span>
        </div>
        {children}
      </div>
    </div>
  )
}
