// SPDX-License-Identifier: AGPL-3.0-only

import { Drawer } from '@base-ui/react/drawer'
import type { Topic } from '../api/types.ts'
import { useNow } from '../lib/useNow.ts'
import { mutedText } from '../lib/mute.ts'
import { priorityText } from '../lib/priority.ts'
import { TopicPushControls } from './TopicPushControls.tsx'

/**
 * A subscribed topic's notification settings on a phone: one button that
 * opens a sheet with Mute, "Notify me from priority" and Unsubscribe, so
 * the header takes one row before the first message.
 */
export function TopicNotificationsSheet({ topic: t, onUnsubscribe, busy }: { topic: Topic; onUnsubscribe: () => void; busy: boolean }) {
  const now = useNow()
  const muted = t.muted_until > now.getTime() / 1000
  const status = muted ? mutedText(t.muted_until, now) : t.min_priority > 1 ? `From priority ${priorityText(t.min_priority)}` : 'Every message'
  return (
    <Drawer.Root>
      <Drawer.Trigger className="btn btn-outline topic-sheet-trigger">
        <span>Notifications</span>
        <span className="topic-sheet-status">{status}</span>
      </Drawer.Trigger>
      <Drawer.Portal>
        <Drawer.Backdrop className="sheet-backdrop" />
        <Drawer.Viewport className="sheet-viewport">
          <Drawer.Popup className="sheet">
            <div className="sheet-handle" aria-hidden="true" />
            <Drawer.Title className="sheet-title">Notifications</Drawer.Title>
            <Drawer.Description className="muted small">
              For <span className="mono">{t.name}</span> on your devices.
            </Drawer.Description>
            <TopicPushControls topic={t} />
            <div className="sheet-actions">
              <button type="button" className="btn btn-outline" disabled={busy} onClick={onUnsubscribe}>
                Unsubscribe
              </button>
              <Drawer.Close className="btn btn-primary">Done</Drawer.Close>
            </div>
          </Drawer.Popup>
        </Drawer.Viewport>
      </Drawer.Portal>
    </Drawer.Root>
  )
}
