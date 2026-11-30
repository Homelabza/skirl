// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import { Link } from 'react-router'

/**
 * A settings list (docs/specs/T1a-ui.md, section 1): one row per section,
 * its title, what it holds and what it is set to now. The whole row is
 * the link to the section's own page.
 */
export function SettingsList({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul className="settings-list" aria-label={label}>
      {children}
    </ul>
  )
}

export function SettingsRow({ to, title, what, now }: { to: string; title: string; what: string; now?: string }) {
  return (
    <li>
      <Link className="settings-row" to={to}>
        <span className="settings-row-text">
          <span className="settings-row-title">{title}</span>
          <span className="settings-row-what">{what}</span>
          {now && <span className="settings-row-now">{now}</span>}
        </span>
        <span className="settings-row-go" aria-hidden="true">
          ›
        </span>
      </Link>
    </li>
  )
}

/** A section page's way back to its list, above the title. */
export function BackLink({ to, children }: { to: string; children: string }) {
  return (
    <Link className="page-back" to={to} aria-label={`Back to ${children}`}>
      <span aria-hidden="true">←</span> {children}
    </Link>
  )
}
