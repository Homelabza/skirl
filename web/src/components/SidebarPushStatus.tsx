// SPDX-License-Identifier: AGPL-3.0-only

import { Link } from 'react-router'
import { ago } from '../lib/ago.ts'
import { useNow } from '../lib/useNow.ts'
import { usePush } from '../push/usePush.ts'
import { StatusIcon } from './StatusIcon.tsx'

/** The sidebar footer status from the inbox mockup; links to Settings → Notifications. */
export function SidebarPushStatus() {
  const push = usePush()
  const now = useNow()
  if (!push.loaded) return null
  const on = push.state === 'on'
  const received = push.device?.last_received_at
  return (
    <Link className="push-status" to="/settings/notifications">
      <StatusIcon kind={on ? 'ok' : push.stale || push.state === 'blocked' ? 'failed' : 'warning'} />
      <span className="push-status-text">
        <span className="push-status-title">{on ? 'This browser is receiving' : 'Notifications are off'}</span>
        <span className="push-status-sub">
          {on ? (received ? `Last one ${ago(received, now)}` : 'Nothing arrived yet') : push.stale ? 'This device stopped receiving' : 'Turn them on in Settings'}
        </span>
      </span>
    </Link>
  )
}
