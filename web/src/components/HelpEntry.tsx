// SPDX-License-Identifier: AGPL-3.0-only

import { Link } from 'react-router'

/** "Learn more", as LearnMore, to a help entry (help/entries.ts); nothing when Help has none. */
export function HelpEntry({ to }: { to: string | undefined }) {
  if (!to) return null
  return (
    <Link className="learn-more" to={to}>
      Learn more
    </Link>
  )
}
