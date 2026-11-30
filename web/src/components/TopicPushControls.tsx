// SPDX-License-Identifier: AGPL-3.0-only

import { Menu } from '@base-ui/react/menu'
import { useId } from 'react'
import { useSubscriptionPush } from '../api/push.ts'
import { MUTED_FOREVER, type Topic } from '../api/types.ts'
import { mutedText } from '../lib/mute.ts'
import { PRIORITIES, priorityText } from '../lib/priority.ts'
import { useNow } from '../lib/useNow.ts'

/** Mute and "Notify me from priority", for a subscribed topic. */
export function TopicPushControls({ topic: t }: { topic: Topic }) {
  const set = useSubscriptionPush(t.name)
  const now = useNow()
  const id = useId()
  const muted = t.muted_until > now.getTime() / 1000
  const muteFor = (hours: number) => set.mutate({ muted_until: Math.floor(now.getTime() / 1000) + hours * 3600 })
  return (
    <div className="topic-push">
      {muted ? (
        <span className="topic-muted">
          <span>{mutedText(t.muted_until, now)}</span>
          <button type="button" className="btn btn-outline" disabled={set.isPending} onClick={() => set.mutate({ muted_until: 0 })}>
            Unmute
          </button>
        </span>
      ) : (
        <Menu.Root>
          <Menu.Trigger className="btn btn-outline" disabled={set.isPending}>
            Mute
          </Menu.Trigger>
          <Menu.Portal>
            <Menu.Positioner className="menu-positioner" side="bottom" align="end" sideOffset={4}>
              <Menu.Popup className="menu">
                <Menu.Item className="menu-item" onClick={() => muteFor(1)}>
                  For 1 hour
                </Menu.Item>
                <Menu.Item className="menu-item" onClick={() => muteFor(8)}>
                  For 8 hours
                </Menu.Item>
                <Menu.Item className="menu-item" onClick={() => set.mutate({ muted_until: MUTED_FOREVER })}>
                  Until I turn it back on
                </Menu.Item>
              </Menu.Popup>
            </Menu.Positioner>
          </Menu.Portal>
        </Menu.Root>
      )}
      <span className="field field-row">
        <label className="field-label" htmlFor={id}>
          Notify me from priority
        </label>
        <select id={id} className="input select" value={t.min_priority} disabled={set.isPending} onChange={(e) => set.mutate({ min_priority: Number(e.target.value) })}>
          {PRIORITIES.map((v) => (
            <option key={v} value={v}>
              {priorityText(v)}
            </option>
          ))}
        </select>
      </span>
    </div>
  )
}
