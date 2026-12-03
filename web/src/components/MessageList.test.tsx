// SPDX-License-Identifier: AGPL-3.0-only

import { type InfiniteData, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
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

// docs/specs/RC6.md, section 2, item 3: "Messages could not be loaded" told
// the owner nothing, and a refresh that failed hid the list he had.
describe('a list the server did not give', () => {
  const failed = (data: MessagePage[] | undefined, error: unknown) => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryOnMount: false, staleTime: Infinity } } })
    const filter = { topic: 'wazuh' }
    if (data) qc.setQueryData<InfiniteData<MessagePage, string>>(keys.messages(filter), { pages: data, pageParams: [''] })
    else qc.getQueryCache().build(qc, { queryKey: keys.messages(filter) })
    qc.getQueryCache().find({ queryKey: keys.messages(filter) })?.setState({ status: 'error', error: error as Error, fetchStatus: 'idle' })
    return renderToStaticMarkup(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <MessageList filter={filter} empty={<p>Nothing.</p>} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
  }
  const page: MessagePage = {
    messages: [{ id: 'm1', sequence_id: 'm1', seq: 1, time: 1764756000, event: 'message', topic: 'wazuh', title: 'Integrity checksum changed', message: '/etc/passwd', read: false }],
    next: '',
  }

  it('keeps what it had when a refresh fails, and says it is not up to date', () => {
    const h = failed([page], new TypeError('Failed to fetch'))
    expect(h).toContain('Integrity checksum changed')
    expect(h).toContain('Not up to date. The server did not answer. Check the connection and try again.')
    expect(h).toContain('Try again')
    expect(h).not.toContain('could not be loaded')
  })

  it('says what happened when its first load fails', () => {
    expect(failed(undefined, new TypeError('Failed to fetch'))).toContain('Messages could not be loaded. The server did not answer. Check the connection and try again.')
    expect(failed(undefined, new ApiError(502, 0, 'Bad Gateway', null))).toContain('The server did not answer: the proxy in front of it says Bad Gateway.')
  })
})
