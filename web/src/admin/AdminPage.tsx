// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import { useLocation } from 'react-router'
import { HelpEntry } from '../components/HelpEntry.tsx'
import { routeHelp } from '../help/entries.ts'
import { useTitle } from '../lib/title.ts'

/**
 * An admin section's header and body, as on Diagnostics. back is a way
 * back to the list a page belongs to (Settings, Templates), above the title.
 * "Learn more" goes to Help's entry for the page (help is one, else the
 * page's address finds it).
 */
export function AdminPage({
  title,
  sub,
  actions,
  back,
  mono = false,
  help,
  children,
}: {
  title: string
  sub?: ReactNode
  actions?: ReactNode
  back?: ReactNode
  mono?: boolean
  help?: string
  children: ReactNode
}) {
  useTitle(title)
  const { pathname } = useLocation()
  const learn = help ?? routeHelp(pathname)
  return (
    <>
      <header className="page-header diag-header">
        <div className="page-heading">
          {back}
          <h1 className={mono ? 'page-title mono' : 'page-title'}>{title}</h1>
          {(sub || learn) && (
            <p className="page-sub">
              {sub}
              {sub && learn && ' '}
              <HelpEntry to={learn} />
            </p>
          )}
        </div>
        {actions && <div className="diag-run">{actions}</div>}
      </header>
      {children}
    </>
  )
}
