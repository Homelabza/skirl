// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { Link } from 'react-router'
import { useSetupState } from '../api/queries.ts'
import type { User } from '../api/types.ts'
import { readFlag, setFlag } from '../lib/flags.ts'

const KEY = 'skirl.setup-banner-dismissed'

/** For admins, in the inbox, until setup is finished or this is dismissed. */
export function SetupBanner({ user }: { user: User }) {
  const setup = useSetupState()
  const [dismissed, setDismissed] = useState(() => readFlag(KEY))
  if (user.role !== 'admin' || dismissed || !setup.data || setup.data.completed) return null
  return (
    <div className="notify-banner setup-banner" role="region" aria-label="Setup">
      <span>Setup is not finished: the connection test and a test notification are still to do.</span>
      <span className="notify-banner-actions">
        <Link className="btn btn-outline btn-small" to={`/setup?step=${setup.data.step ?? 2}`}>
          Continue setup
        </Link>
        <button type="button" className="btn btn-outline btn-small" onClick={() => (setFlag(KEY, true), setDismissed(true))}>
          Dismiss
        </button>
      </span>
    </div>
  )
}
