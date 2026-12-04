// SPDX-License-Identifier: AGPL-3.0-only

import { type InfiniteData, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import type { MessageFilter } from '../api/cache.ts'
import fixtures from '../api/fixtures/groups.json'
import { readOnOpen } from '../api/groupQueries.ts'
import { groupKey } from '../api/groups.ts'
import { keys } from '../api/queries.ts'
import type { Message, MessagePage } from '../api/types.ts'
import { seenAt } from '../lib/time.ts'
import { all, type El, first, hasClass, parse, text } from '../test/html.ts'
import { GroupItem } from './GroupMessages.tsx'
import { MessageList } from './MessageList.tsx'

// docs/specs/RC7.md, section 1, "In the app": the inbox and a topic's list
// show a group as one row (the subject, "×N", first and last seen, the
// newest text); opened, every message of it, each on its own; search finds
// each message, and says of one in a group that it is one of N. The shapes
// are the server's (api/fixtures/groups.json). On rc.6 the row had no
// counter and no times, and opening it showed the newest message alone.

const list = fixtures.list as MessagePage
const groupPage = fixtures.groupPage as MessagePage
const search = fixtures.search as MessagePage
const g = fixtures.group
const now = new Date(g.last * 1000 + 60_000)

function render(filter: MessageFilter, page: MessagePage, opts: { open?: string; group?: MessagePage } = {}): El {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData<InfiniteData<MessagePage, string>>(keys.messages(filter), { pages: [page], pageParams: [''] })
  if (opts.group) qc.setQueryData<InfiniteData<MessagePage, string>>(groupKey(g.seq), { pages: [opts.group], pageParams: [''] })
  return parse(
    renderToStaticMarkup(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <MessageList filter={filter} words={filter.q ? [filter.q] : undefined} empty={<p>Nothing.</p>} initiallyExpanded={opts.open} />
        </MemoryRouter>
      </QueryClientProvider>,
    ),
  )
}

const rows = (root: El) => all(root, (e) => e.tag === 'article' && hasClass('row')(e))
const rowOf = (root: El, id: string) => rows(root).find((r) => r.attrs['data-message'] === id)
const part = (row: El | undefined, cls: string) => (row ? first(row, hasClass(cls)) : undefined)

describe('a group of repeats in a list', () => {
  it('is one row: ×375 before the subject, when it was first and last seen, the newest text', () => {
    const root = render({}, list)
    expect(rows(root)).toHaveLength(3)
    const row = rowOf(root, 'fim375aaaaaa')
    expect(text(part(row, 'row-title'))).toBe('×375 ⚠️ Integrity checksum changed.')
    expect(text(part(row, 'row-text'))).toBe('File: /srv/skirl-fim/site-375.conf (modified)')
    const firstSeen = seenAt(g.first, g.last, now)
    const lastSeen = seenAt(g.last, g.last, now)
    expect(text(part(row, 'row-group'))).toBe(`First seen ${firstSeen.label} · last seen ${lastSeen.label}`)
    // Each time says itself in full on hover, and to a machine.
    const times = all(part(row, 'row-group')!, (e) => e.tag === 'time')
    expect(times.map((t) => [t.attrs.dateTime, t.attrs.title])).toEqual([
      [firstSeen.iso, firstSeen.full],
      [lastSeen.iso, lastSeen.full],
    ])
    // Read out with the count in words, never as "times 375".
    const hit = first(row!, hasClass('row-hit'))
    expect(hit?.attrs['aria-label']).toBe('375 times: ⚠️ Integrity checksum changed., unread')
    expect(part(row, 'row-count')?.attrs['aria-hidden']).toBe('true')
  })

  it('is an ordinary row when it is one message, and so is a message in no group', () => {
    const root = render({}, list)
    for (const id of ['nas000000001', 'ssh000000001']) {
      const row = rowOf(root, id)
      expect(part(row, 'row-count'), id).toBeUndefined()
      expect(part(row, 'row-group'), id).toBeUndefined()
    }
    expect(text(part(rowOf(root, 'ssh000000001'), 'row-title'))).toBe('sshd: authentication failed.')
  })

  it('says the day of a first sighting before midnight', () => {
    // 23:50 the day before, the last at 00:30: the row is listed under the last one's day.
    const last = new Date(2026, 11, 3, 0, 30).getTime() / 1000
    const firstAt = new Date(2026, 11, 2, 23, 50).getTime() / 1000
    const at = new Date(2026, 11, 3, 9, 0)
    expect(seenAt(firstAt, last, at, false, 'en-GB').label).toBe('Wed 23:50')
    expect(seenAt(last, last, at, false, 'en-GB').label).toBe('00:30')
    expect(seenAt(last, last, at, true, 'en-GB').label).toBe('00:30:00')
  })
})

describe('a group opened', () => {
  it("shows its other messages under the newest's own, each with its time and text, and pages on", () => {
    const root = render({}, list, { open: 'fim375aaaaaa', group: groupPage })
    const row = rowOf(root, 'fim375aaaaaa')!
    // The newest, opened as any message is: its delivery lines' place, the full time and More.
    expect(first(row, (e) => e.attrs['aria-label'] === 'More actions')).toBeDefined()
    const section = part(row, 'group-list')
    expect(section?.attrs['aria-label']).toBe('The other 374 in this group')
    const items = all(section!, hasClass('group-item'))
    // Every message of the group but the row's own, newest first.
    expect(items.map((i) => i.attrs['data-message'])).toEqual(['fim374aaaaaa', 'fim373aaaaaa'])
    const t = seenAt(1764772513, g.last, now, true)
    expect(text(first(items[0], hasClass('group-item-time')))).toBe(t.label)
    expect(text(first(items[0], hasClass('group-item-text')))).toBe('File: /srv/skirl-fim/site-374.conf (modified)')
    // Status never by colour alone: an unread one says so.
    expect(text(first(items[1], hasClass('group-item-status')))).toBe('Unread')
    expect(first(items[0], hasClass('group-item-status'))).toBeUndefined()
    // Each opens on its own.
    expect(first(items[0], hasClass('group-item-hit'))?.attrs['aria-expanded']).toBe('false')
    expect(text(first(section!, hasClass('group-more')))).toBe('Load more of this group')
  })

  it('opens each message on its own: its delivery lines, More with its link and Delete', () => {
    const x = groupPage.messages[1]
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
    const root = parse(
      renderToStaticMarkup(
        <QueryClientProvider client={qc}>
          <MemoryRouter>
            <ul>
              <GroupItem message={x} open onToggle={() => {}} day={g.last} now={now} />
            </ul>
          </MemoryRouter>
        </QueryClientProvider>,
      ),
    )
    expect(first(root, hasClass('group-item'))?.attrs.class).toContain('is-open')
    expect(first(root, hasClass('row-details'))).toBeDefined()
    expect(first(root, (e) => e.attrs['aria-label'] === 'More actions')).toBeDefined()
    expect(text(first(root, hasClass('row-full-time')))).toBe(seenAt(x.time, g.last, now, true).full)
  })

  it('marks all of the group read; one message opened marks itself', () => {
    const [row, , single] = list.messages as Message[]
    expect(readOnOpen(row, false)).toBe('group')
    // The newest read, an older one perhaps not: the group is still read whole.
    expect(readOnOpen({ ...row, read: true }, false)).toBe('group')
    expect(readOnOpen(single, false)).toBe('message')
    expect(readOnOpen({ ...single, read: true }, false)).toBeNull()
    // A search result is its message.
    expect(readOnOpen(row, true)).toBe('message')
  })
})

describe('search', () => {
  it('shows every message, each saying it is one of its group', () => {
    const root = render({ q: 'passwd' }, search)
    expect(rows(root).map((r) => r.attrs['data-message'])).toEqual(['fim200aaaaaa', 'fim001aaaaaa'])
    for (const r of rows(root)) {
      expect(text(first(r, hasClass('row-group')))).toBe('One of 375 in its group')
      expect(first(r, hasClass('row-count'))).toBeUndefined()
    }
  })

  it('leads from an opened result to the rest of its group', () => {
    const root = render({ q: 'passwd' }, search, { open: 'fim200aaaaaa', group: groupPage })
    const r = rowOf(root, 'fim200aaaaaa')!
    const button = first(r, (e) => e.tag === 'button' && text(e) === 'The other 374 in its group')
    expect(button?.attrs['aria-expanded']).toBe('false')
  })
})
