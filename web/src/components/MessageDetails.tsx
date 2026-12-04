// SPDX-License-Identifier: AGPL-3.0-only

import { Menu } from '@base-ui/react/menu'
import { type ReactNode, useState } from 'react'
import { useCanDelete, useMarkRead } from '../api/queries.ts'
import type { Message } from '../api/types.ts'
import { copy } from '../lib/clipboard.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { AttachmentView } from './AttachmentView.tsx'
import { DeleteMessage } from './DeleteMessage.tsx'
import { DeliveryLines } from './DeliveryLines.tsx'
import { MessageActions } from './MessageActions.tsx'
import { Versions } from './Versions.tsx'

type Props = {
  message: Message
  /** The message's link, where the title does not carry it. */
  click: string | null
  full: string
  onOpen: () => void
  now: Date
  iconShown: boolean
  /** More → Mark read and Mark unread, where they mean more than this message (a group's row: the group). */
  onRead?: (read: boolean) => void
  /** Below the footer: a group's other messages (RC7). */
  children?: ReactNode
}

/**
 * An opened message below its text: its file, its buttons, its earlier
 * versions, one delivery line per device of the reader's, the full time
 * and More (Mark read or unread, Copy link to message, Delete).
 */
export function MessageDetails({ message: m, click, full, onOpen, now, iconShown, onRead, children }: Props) {
  const markRead = useMarkRead()
  const canDelete = useCanDelete(m)
  const [deleting, setDeleting] = useState(false)
  const iconLink = iconShown ? null : safeUrl(m.icon)
  const read = onRead ?? ((r: boolean) => markRead.mutate({ message: m, read: r }))
  return (
    <div className="row-details">
      {m.attachment && <AttachmentView attachment={m.attachment} now={now} />}
      <MessageActions message={m} click={click} onOpen={onOpen} />
      <Versions message={m} now={now} />
      <DeliveryLines messageId={m.id} now={now} />
      <div className="row-footer">
        <span className="row-full-time">{full}</span>
        {iconLink && (
          <a className="row-icon-link" {...linkProps(iconLink)}>
            Publisher icon
          </a>
        )}
        <Menu.Root>
          <Menu.Trigger className="btn btn-ghost btn-small row-menu-trigger" aria-label="More actions">
            More
          </Menu.Trigger>
          <Menu.Portal>
            <Menu.Positioner className="menu-positioner" side="bottom" align="end" sideOffset={4}>
              <Menu.Popup className="menu">
                <Menu.Item className="menu-item" onClick={() => read(!m.read)}>
                  {m.read ? 'Mark unread' : 'Mark read'}
                </Menu.Item>
                <Menu.Item className="menu-item" onClick={() => void copy(`${location.origin}/m/${m.id}`)}>
                  Copy link to message
                </Menu.Item>
                {canDelete && (
                  <Menu.Item className="menu-item" onClick={() => setDeleting(true)}>
                    Delete
                  </Menu.Item>
                )}
              </Menu.Popup>
            </Menu.Positioner>
          </Menu.Portal>
        </Menu.Root>
        {canDelete && <DeleteMessage message={m} open={deleting} onOpenChange={setDeleting} />}
      </div>
      {children}
    </div>
  )
}
