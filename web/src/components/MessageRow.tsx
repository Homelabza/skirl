// SPDX-License-Identifier: AGPL-3.0-only

import { Menu } from '@base-ui/react/menu'
import { lazy, Suspense, useEffect, useId, useState } from 'react'
import { Link } from 'react-router'
import { useCanDelete, useMarkRead } from '../api/queries.ts'
import type { Message } from '../api/types.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { effectivePriority, statusText } from '../lib/priority.ts'
import { formatTime } from '../lib/time.ts'
import { ownFile } from '../lib/attachments.ts'
import { copy } from '../lib/clipboard.ts'
import { emojiText } from '../lib/emojiText.ts'
import { externalPicture, useExternalImages } from '../lib/externalImages.ts'
import { AttachmentView } from './AttachmentView.tsx'
import { DeleteMessage } from './DeleteMessage.tsx'
import { MessageActions } from './MessageActions.tsx'
import { Picture } from './Picture.tsx'
import { DeliveryLines } from './DeliveryLines.tsx'
import { PrioritySquare } from './PrioritySquare.tsx'
import { RichText } from './RichText.tsx'
import { Versions } from './Versions.tsx'

// The Markdown renderer is its own chunk, loaded the first time a Markdown
// message is opened: most messages never need it.
const Markdown = lazy(() => import('./Markdown.tsx').then((m) => ({ default: m.Markdown })))

type Props = {
  message: Message
  expanded: boolean
  onToggle: () => void
  /** False in a topic's own list, where the topic is the page. */
  showTopic?: boolean
  /** Search words to emphasise. */
  words?: string[]
  now: Date
}

/**
 * One message. The whole row is one button (stretched under the content)
 * that opens it, marking it read; links and buttons inside sit above it.
 */
export function MessageRow({ message: m, expanded, onToggle, showTopic = true, words, now }: Props) {
  const id = useId()
  const markRead = useMarkRead()
  const p = effectivePriority(m.priority)
  const t = formatTime(m.time, now)
  const status = statusText(m)
  const text = m.message ?? ''
  const heading = m.title || text
  const click = safeUrl(m.click)
  // Tags that are emoji short codes show as emoji in front of the heading,
  // as in ntfy's clients; the others stay labels.
  const emoji = m.emoji ?? []
  const codes = new Set(emoji.map((e) => e.tag))
  const labels = (m.tags ?? []).filter((t) => !codes.has(t))
  const chars = emojiText(emoji.map((e) => e.char).join(' '))
  // The publisher's icon: from this server always; from another site only
  // with "Load pictures from other sites" on, over HTTPS (section 8).
  const external = useExternalImages()
  const icon = ownFile(m.icon) ?? (external ? externalPicture(m.icon) : null)
  // Markdown renders only once opened; closed, the text is as sent (as in
  // ntfy). Without a title the rendered text takes the heading's place,
  // which stays for assistive technology.
  const markdown = expanded && m.content_type === 'text/markdown' && text !== ''
  const open = () => {
    if (!m.read) markRead.mutate({ message: m, read: true })
  }
  // Opening marks it read, whichever way it opened: a click on the row, or
  // arriving open from its link (/m/{id}, where a notification goes). Only
  // the opening: More → Mark unread on an open message keeps it unread.
  const { mutate } = markRead
  useEffect(() => {
    if (expanded && !m.read) mutate({ message: m, read: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps -- on opening only
  }, [expanded])
  const classes = ['row', m.read ? 'is-read' : 'is-unread', expanded ? 'is-expanded' : '', p === 5 ? 'is-urgent' : '']
  return (
    <article className={classes.join(' ')} aria-labelledby={`${id}-h`} data-message={m.id}>
      <button
        type="button"
        className="row-hit"
        aria-expanded={expanded}
        aria-controls={`${id}-d`}
        aria-label={`${chars ? `${chars} ` : ''}${heading || 'Message'}${m.read ? '' : ', unread'}`}
        onClick={onToggle}
      />
      <time className="row-time" dateTime={t.iso} title={t.full}>
        {t.label}
      </time>
      <PrioritySquare priority={m.priority} />
      <div className="row-body" id={`${id}-d`}>
        {icon && <Picture className="row-icon" src={icon} alt="" fallback={null} />}
        {(showTopic || status) && (
          <div className="row-meta">
            {showTopic && (
              <Link className="row-topic" to={`/topics/${encodeURIComponent(m.topic)}`}>
                {m.topic}
              </Link>
            )}
            {status && <span className="row-status">{status}</span>}
          </div>
        )}
        <h3 className={markdown && !m.title ? 'row-title visually-hidden' : 'row-title'} id={`${id}-h`}>
          {chars && <span className="row-emoji">{chars} </span>}
          {click && m.title ? (
            <a {...linkProps(click)} className="row-title-link" onClick={open}>
              <RichText text={m.title} words={words} links={false} />
            </a>
          ) : (
            <RichText text={heading} words={words} />
          )}
        </h3>
        {markdown ? (
          <div className={m.title ? 'row-text row-md' : 'row-text row-md is-main'}>
            <Suspense fallback={<span className="md-pending">{text}</span>}>
              <Markdown text={text} />
            </Suspense>
          </div>
        ) : (
          m.title &&
          text && (
            <p className="row-text">
              <RichText text={text} words={words} />
            </p>
          )
        )}
        {labels.length > 0 && (
          <ul className="tags" aria-label="Tags">
            {labels.map((tag, i) => (
              <li key={i} className="tag">
                <RichText text={tag} words={words} />
              </li>
            ))}
          </ul>
        )}
        {expanded && <Details message={m} click={m.title ? null : click} full={t.full} onOpen={open} now={now} iconShown={icon !== null} />}
      </div>
    </article>
  )
}

type DetailsProps = { message: Message; click: string | null; full: string; onOpen: () => void; now: Date; iconShown: boolean }

function Details({ message: m, click, full, onOpen, now, iconShown }: DetailsProps) {
  const markRead = useMarkRead()
  const canDelete = useCanDelete(m)
  const [deleting, setDeleting] = useState(false)
  const iconLink = iconShown ? null : safeUrl(m.icon)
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
                <Menu.Item className="menu-item" onClick={() => markRead.mutate({ message: m, read: !m.read })}>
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
    </div>
  )
}
