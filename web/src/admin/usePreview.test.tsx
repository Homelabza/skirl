// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { type Capture, captureKey } from '../api/capture.ts'
import { ApiError } from '../api/client.ts'
import { EMPTY_PARTS, type Preview, type PreviewInput } from '../api/templates.ts'
import type { Topic } from '../api/types.ts'
import CaptureBuilder from '../topic/CaptureBuilder.tsx'
import { TemplateEditor } from './TemplateEditor.tsx'
import { SAMPLES } from './templateSamples.ts'
import { startPreview } from './usePreview.ts'

// The RC1 review, item 3: a template preview showed "Change the template or
// the sample to see the result." until something changed. Every preview
// asks for its result when its page opens (Admin → Templates: a built-in,
// this server's own, a new one; a topic's "As it will arrive"), and says it
// is on its way meanwhile; later changes wait for typing to pause.
// layout.spec.ts proves it in the browser, with the page's clock held.

const input: PreviewInput = { ...EMPTY_PARTS, message: '{{ .status }}', body: { status: 'firing' }, headers: {}, events_param: '' }
const result: Preview = { dropped: false, title: '', message: 'firing', priority: 3, tags: [], emoji: [], actions: [] }

describe('when a preview is asked for', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('asks at once when nothing is shown yet: no timer has to fire', async () => {
    const send = vi.fn(() => Promise.resolve(result))
    const done = vi.fn()
    startPreview(send, input, true, 700, done)
    expect(send).toHaveBeenCalledTimes(1)
    expect(send).toHaveBeenCalledWith(input, expect.any(AbortSignal))
    await vi.waitFor(() => expect(done).toHaveBeenCalledWith({ result }))
    expect(vi.getTimerCount()).toBe(0)
  })

  it('after that, waits for changes to pause', async () => {
    const send = vi.fn(() => Promise.resolve(result))
    const done = vi.fn()
    const cancel = startPreview(send, input, false, 700, done)
    vi.advanceTimersByTime(699)
    expect(send).not.toHaveBeenCalled()
    cancel()
    // A change within the pause starts again.
    startPreview(send, input, false, 700, done)
    vi.advanceTimersByTime(699)
    expect(send).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(send).toHaveBeenCalledTimes(1)
    await vi.waitFor(() => expect(done).toHaveBeenCalledWith({ result }))
  })

  it('cancels the request a change overtakes, and says nothing of it', async () => {
    let signal: AbortSignal | undefined
    const send = vi.fn((_: PreviewInput, s: AbortSignal) => {
      signal = s
      return new Promise<Preview>((_, reject) => s.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))))
    })
    const done = vi.fn()
    startPreview(send, input, true, 700, done)()
    expect(signal?.aborted).toBe(true)
    await vi.runAllTimersAsync()
    expect(done).not.toHaveBeenCalled()
  })

  it('says the server paused the previews, or why it failed', async () => {
    const done = vi.fn()
    startPreview(() => Promise.reject(new ApiError(429, 42901, 'limit reached', 2)), input, true, 700, done)
    await vi.waitFor(() => expect(done).toHaveBeenCalledWith({ failed: 'Preview paused for a moment (too many in a minute).' }))
  })
})

function html(node: React.ReactNode, fill?: (qc: QueryClient) => void): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  fill?.(qc)
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  )
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
}

describe('a preview as its page opens', () => {
  const noop = () => undefined
  const parts = { ...EMPTY_PARTS, title: '{{ .repository.full_name }}', message: '{{ .head_commit.message }}' }

  for (const [what, draft, readOnly] of [
    ['a built-in', { name: 'github', parts, sample: SAMPLES.github, isNew: false, builtin: true }, true],
    ['this server’s own', { name: 'deploys', parts, sample: SAMPLES.github, isNew: false, builtin: false }, false],
    ['a new one', { name: '', parts: EMPTY_PARTS, sample: { body: { status: 'firing' }, headers: {} }, isNew: true, builtin: false }, false],
  ] as const) {
    it(`Admin → Templates, ${what}: says the result is on its way, not to change something`, () => {
      const text = html(<TemplateEditor draft={draft} readOnly={readOnly} onSaved={noop} onDeleted={noop} />)
      expect(text).toContain(' Preview Rendering… ')
      expect(text).not.toContain('Change the template or the sample')
    })
  }

  it('a topic’s As it will arrive, with a body caught: the same', () => {
    const topic = { name: 'alerts-uptime', display_name: '', visibility: 'private', can_manage: true, can_read: true, can_publish: true } as Topic
    const capture: Capture = {
      listening_until: 0,
      keep: 5,
      max_body: 65536,
      bodies: [
        {
          id: 1,
          received_at: 1764400000,
          content_type: 'application/json',
          body: '{"monitor": {"name": "Mail server"}, "heartbeat": {"msg": "Connection timed out"}}',
          text: true,
          generic: { title: 'Mail server', message: 'Connection timed out', priority: '', tags: '', click: '', sequence_id: '', from: { title: 'monitor.name', message: 'heartbeat.msg' } },
        },
      ],
    }
    const text = html(<CaptureBuilder topic={topic} admin onSaved={noop} />, (qc) => qc.setQueryData(captureKey(topic.name), capture))
    expect(text).toContain(' As it will arrive Rendering… ')
    expect(text).not.toContain('Change the template or the sample')
  })
})
