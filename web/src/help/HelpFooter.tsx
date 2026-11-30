// SPDX-License-Identifier: AGPL-3.0-only

import { LICENCES } from './links.ts'

/**
 * The foot of every Help page: the licences (RC1, 1.2), files the server
 * serves as they ship in the archives and images (links.ts), each opened in
 * a tab of its own; and, for admins, the version.
 */
export function HelpFooter({ version }: { version?: string }) {
  return (
    <footer className="help-foot muted small">
      <p>
        <a href={LICENCES.notices} target="_blank" rel="noopener noreferrer">
          Licences
        </a>{' '}
        of everything Skirl is built from. Skirl itself is free software under the{' '}
        <a href={LICENCES.skirl} target="_blank" rel="noopener noreferrer">
          GNU Affero General Public License, version 3
        </a>
        .
      </p>
      {version && <p>Skirl {version}</p>}
    </footer>
  )
}
