// SPDX-License-Identifier: AGPL-3.0-only

import { type InfiniteData, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { keys } from '../api/queries.ts'
import type { MessagePage } from '../api/types.ts'
import { MessageList } from './MessageList.tsx'

// SEC2, INPUT3: a search the server cut short at its bounds says so, with
// what to do and where Help explains it.

function html(pages: MessagePage[]): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  const filter = { q: 'disk' }
  qc.setQueryData<InfiniteData<MessagePage, string>>(keys.messages(filter), { pages, pageParams: pages.map((_, i) => String(i)) })
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <MessageList filter={filter} words={['disk']} empty={<p>Nothing matches.</p>} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('a search cut short', () => {
  it('says so, and that Load more looks further back', () => {
    const h = html([{ messages: [], next: '42', cut_short: true }])
    expect(h).toContain('Search cut short: these are the newest matches it had time for. Load more looks further back.')
    expect(h).toContain('href="/help/inbox#when-a-search-is-cut-short"')
    expect(h).toContain('Load more')
  })
  it('says how to narrow it when it cannot go further', () => {
    const h = html([{ messages: [], next: '', cut_short: true }])
    expect(h).toContain('Search cut short: it could not look at every match. Add a word, or search in one topic, to narrow it.')
  })
  it('says nothing when the search looked at every match', () => {
    expect(html([{ messages: [], next: '' }])).not.toContain('cut short')
  })
})
