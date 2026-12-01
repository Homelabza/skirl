// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { Link } from 'react-router'
import { readFlag, setFlag } from '../lib/flags.ts'
import { usePush } from '../push/usePush.ts'

const KEY = 'skirl.notify-banner-dismissed'

/** Once, in the inbox, until dismissed: where to turn notifications on. */
export function NotifyBanner() {
  const push = usePush()
  const [dismissed, setDismissed] = useState(() => readFlag(KEY))
  if (dismissed || !push.loaded || push.state === 'on' || push.state === 'unsupported') return null
  return (
    <div className="notify-banner" role="region" aria-label="Notifications">
      <span>
        {push.state === 'install'
          ? 'Add Skirl to your Home Screen to get alerts on this iPhone.'
          : push.state === 'needs-https'
            ? 'Notifications need HTTPS; this server is on plain HTTP.'
            : 'Get alerts on this device, even when Skirl is closed.'}
      </span>
      <span className="notify-banner-actions">
        <Link className="btn btn-outline btn-small" to="/settings/notifications">
          {push.state === 'needs-https' ? 'Why' : 'Set up'}
        </Link>
        <button type="button" className="btn btn-outline btn-small" onClick={() => (setFlag(KEY, true), setDismissed(true))}>
          Dismiss
        </button>
      </span>
    </div>
  )
}
