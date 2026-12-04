// SPDX-License-Identifier: AGPL-3.0-only

import { lazy, Suspense, useEffect, useId, useState } from 'react'
import { Link } from 'react-router'
import { readOnOpen, useGroup, useMarkGroupRead } from '../api/groupQueries.ts'
import { openOn, repeated } from '../api/groups.ts'
import { useMarkRead } from '../api/queries.ts'
import type { Message } from '../api/types.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { effectivePriority, statusText } from '../lib/priority.ts'
import { formatTime } from '../lib/time.ts'
import { ownFile } from '../lib/attachments.ts'
import { emojiText } from '../lib/emojiText.ts'
import { externalPicture, useExternalImages } from '../lib/externalImages.ts'
import { GroupCount, GroupSeen, OneOfGroup } from './GroupParts.tsx'
import { GroupMessages, GroupToggle } from './GroupMessages.tsx'
import { MessageDetails } from './MessageDetails.tsx'
import { Picture } from './Picture.tsx'
import { PrioritySquare } from './PrioritySquare.tsx'
import { RichText } from './RichText.tsx'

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
  /**
   * The row is this one message even when it is one of a repeats group
   * (RC7): a search result, a linked message. Otherwise a message of a
   * group of two or more is its group's row: the newest, with the count.
   */
  oneMessage?: boolean
}

/**
 * One message, or one repeats group (RC7) as its newest message with
 * "×N", when it was first and last seen, and opened, the group's other
 * messages under it. The whole row is one button (stretched under the
 * content) that opens it, marking it read (a group: all of it); links and
 * buttons inside sit above it.
 */
export function MessageRow({ message: row, expanded, onToggle, showTopic = true, words, now, oneMessage = false }: Props) {
  const id = useId()
  const markRead = useMarkRead()
  const markGroup = useMarkGroupRead()
  const g = oneMessage ? undefined : repeated(row)
  // An open group's row stays on the message it was opened on, as the
  // group's own list has it now, while repeats arrive: they go to the top
  // of that list and move the count, and the open message, its delivery
  // lines and its menu stay put (nothing is asked for a repeat), also when a
  // message open on its own becomes a group of two. Closed, the row is the
  // newest again.
  const [pin, setPin] = useState<string | null>(null)
  if (expanded && !oneMessage && row.group && pin === null) setPin(row.id)
  if (!expanded && pin !== null) setPin(null)
  const list = useGroup(row, expanded && g !== undefined)
  const m = openOn(row, pin, list.data)
  const p = effectivePriority(m.priority)
  const t = formatTime(m.time, now)
  const status = statusText(m)
  const text = m.message ?? ''
  const heading = m.title || text
  const click = safeUrl(m.click)
  const member = oneMessage ? repeated(m) : undefined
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
  // A group is opened whole: every message of it read (POST …/group/read),
  // not only the newest, whose read state is the group's.
  const { mutate } = markRead
  const { mutate: mutateGroup } = markGroup
  const open = () => {
    const what = readOnOpen(m, oneMessage)
    if (what === 'group') mutateGroup({ message: m, read: true })
    else if (what === 'message') mutate({ message: m, read: true })
  }
  // Opening marks it read, whichever way it opened: a click on the row, or
  // arriving open from its link (/m/{id}, where a notification goes). Only
  // the opening: More → Mark unread on an open message keeps it unread, and
  // a repeat arriving while its group is open asks nothing.
  useEffect(() => {
    if (expanded) open()
    // eslint-disable-next-line react-hooks/exhaustive-deps -- on opening only
  }, [expanded])
  const classes = ['row', m.read ? 'is-read' : 'is-unread', expanded ? 'is-expanded' : '', p === 5 ? 'is-urgent' : '', g ? 'is-group' : '']
  return (
    <article className={classes.join(' ')} aria-labelledby={`${id}-h`} data-message={m.id} data-group={m.group?.seq}>
      <button
        type="button"
        className="row-hit"
        aria-expanded={expanded}
        aria-controls={`${id}-d`}
        aria-label={`${g ? `${g.count} times: ` : ''}${chars ? `${chars} ` : ''}${heading || 'Message'}${m.read ? '' : ', unread'}`}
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
          {g && <GroupCount group={g} />}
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
        {g && <GroupSeen group={g} now={now} />}
        {member && <OneOfGroup group={member} />}
        {labels.length > 0 && (
          <ul className="tags" aria-label="Tags">
            {labels.map((tag, i) => (
              <li key={i} className="tag">
                <RichText text={tag} words={words} />
              </li>
            ))}
          </ul>
        )}
        {expanded && (
          <MessageDetails
            message={m}
            click={m.title ? null : click}
            full={t.full}
            onOpen={open}
            now={now}
            iconShown={icon !== null}
            onRead={g ? (read) => markGroup.mutate({ message: m, read }) : undefined}
          >
            {g && <GroupMessages message={m} now={now} />}
            {member && <GroupToggle message={m} now={now} />}
          </MessageDetails>
        )}
      </div>
    </article>
  )
}
