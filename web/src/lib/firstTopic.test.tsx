// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import type { Topic, User } from '../api/types.ts'
import { FirstTopic } from '../routes/Inbox.tsx'
import { firstSend } from './firstTopic.ts'

// The RC1 review, item 5: a member with no topics was shown
// `curl -u sam … /backups` in the inbox, and backups was someone else's
// private topic. The example names a topic the person can send to, or there
// is none until the form has made one, or it says to ask an admin.

const ORIGIN = 'https://notify.example.com'
const member = (can_create_topics: boolean): User => ({ id: 2, username: 'sam', display_name: 'Sam', role: 'member', can_create_topics, created_at: 0, disabled: false })
const admin: User = { ...member(true), id: 1, username: 'ops', role: 'admin' }

function topic(name: string, rights: Partial<Topic> = {}): Topic {
  return {
    name,
    display_name: '',
    visibility: 'private',
    retention_days: 30,
    created_at: 0,
    can_read: true,
    can_publish: true,
    subscribed: false,
    unread: 0,
    unread_urgent: 0,
    last_message_time: 0,
    muted_until: 0,
    min_priority: 1,
    can_manage: false,
    ...rights,
  }
}

/** The empty inbox as it is drawn. */
function drawn(user: User, topics: Topic[]): string {
  const qc = new QueryClient()
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <FirstTopic user={user} topics={topics} origin={ORIGIN} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** The empty inbox's text, as it is drawn. */
function shown(user: User, topics: Topic[]): string {
  return drawn(user, topics).replace(/<[^>]+>/g, ' ').replace(/&quot;/g, '"').replace(/\s+/g, ' ')
}

/** The placeholder of the form's Topic field, if it has one. */
const placeholder = (user: User, topics: Topic[]) => /<input[^>]*placeholder="([^"]*)"/.exec(drawn(user, topics))?.[1] ?? null

// The polish round before 1.0.0: the form's Topic placeholder named
// alerts-uptime, a topic the person might only read, and the example sent
// "Backup finished" whatever the topic. The placeholder is the example's
// topic, which this person may send to, or none; the example's words fit
// any topic.
describe('the inbox with no topics, its suggestions', () => {
  it('suggest the topic the example sends to, or none when no name is known to work', () => {
    expect(placeholder(member(true), [topic('status', { can_publish: false })]), 'a member: any free-looking name may be taken').toBeNull()
    expect(placeholder(member(true), [topic('status', { can_publish: false }), topic('nas')])).toBe('nas')
    expect(placeholder(admin, [topic('backups', { run_by: 'sam' })])).toBe('backups-2')
    expect(placeholder(admin, [topic('alerts-uptime', { can_publish: false })])).toBe('backups')
  })

  it('send words that fit any topic', () => {
    for (const name of ['nas', 'cameras', 'alerts-uptime']) expect(shown(member(true), [topic(name)])).toContain(`curl -u sam -d "Hello from curl" ${ORIGIN}/${name}`)
    expect(shown(admin, [topic('cameras')])).not.toContain('Backup finished')
  })
})

describe('the inbox with no topics', () => {
  // What a member sees of the server in the walk-through: a public topic
  // they may only read. The admin's private backups is not listed for them.
  const readOnly = topic('status', { visibility: 'public_read', can_publish: false })

  it('a member with no topics who may make them: the form makes one; no example names a topic', () => {
    expect(firstSend(member(true), [readOnly])).toEqual({ kind: 'new', topic: null })
    const text = shown(member(true), [readOnly])
    expect(text).not.toContain('curl')
    expect(text).not.toContain('/backups')
    expect(text).toContain('Send a first message below to create one.')
    expect(text).toContain('Send a first message Topic') // the form, which names the new topic
    expect(text).toContain('Connect a system')
  })

  it('a member who may not make topics, with none to send to: ask an admin, and no form', () => {
    expect(firstSend(member(false), [readOnly])).toEqual({ kind: 'ask' })
    const text = shown(member(false), [readOnly])
    expect(text).not.toContain('curl')
    expect(text).toContain('There is none you may send to yet, and you may not make topics: ask an admin to give you one.')
    expect(text).not.toContain('Send a first message')
    // Connect a system would stop at its second step ("You cannot make topics"): not offered.
    expect(text).not.toContain('Connect a system')
  })

  it('a member with a topic they may send to: the example sends there, whether or not they may make topics', () => {
    const topics = [readOnly, topic('send-only', { can_read: false }), topic('nas')]
    for (const may of [true, false]) {
      expect(firstSend(member(may), topics)).toEqual({ kind: 'topic', topic: 'nas' })
      const text = shown(member(may), topics)
      expect(text).toContain(`curl -u sam -d "Hello from curl" ${ORIGIN}/nas`)
      expect(text).toContain('You may send to nas : subscribe to it there to have its messages here')
      expect(text.includes('Send a first message'), `the form, may make topics: ${may}`).toBe(may)
      expect(text, 'Connect leads somewhere: a topic to send to').toContain('Connect a system')
      expect(text, 'the example can be copied, as every command can').toContain('Copy')
    }
  })

  it('an admin: a topic they may send to with their password, else a free name to make one', () => {
    // A topic a member runs refuses the admin's password until chosen (40375).
    const runByMember = topic('backups', { run_by: 'sam' })
    expect(firstSend(admin, [])).toEqual({ kind: 'new', topic: 'backups' })
    expect(shown(admin, [])).toContain(`curl -u ops -d "Hello from curl" ${ORIGIN}/backups`)
    expect(firstSend(admin, [runByMember])).toEqual({ kind: 'new', topic: 'backups-2' })
    expect(firstSend(admin, [runByMember, topic('Backups-2', { run_by: 'sam' })])).toEqual({ kind: 'new', topic: 'backups-3' })
    expect(firstSend(admin, [runByMember, topic('nas')])).toEqual({ kind: 'topic', topic: 'nas' })
  })
})
