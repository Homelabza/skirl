// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import type { SetupSettings } from '../api/types.ts'
import { all, first, hasClass, parse, text } from '../test/html.ts'
import { StepTest } from './StepTest.tsx'

// Setup step 5 opened before a public address is saved (RC4): the QR code
// was a broken image. The server makes it from the public address
// (/api/v1/setup/qr.svg, internal/api/qr.go) and answers 404, 40470, "no
// public address is stored yet", without one. The step now says what is
// missing and goes back to step 2 instead; e2e/phoneLinkChecks.ts follows
// it there in the browser. The step's notifications card and devices list
// read this browser's push state, which a static render has not: they
// are left out.

vi.mock('../components/NotificationsCard.tsx', () => ({ NotificationsCard: () => null }))
vi.mock('../components/DevicesList.tsx', () => ({ DevicesList: () => null }))

beforeAll(() => {
  const location = { protocol: 'http:', hostname: '127.0.0.1', origin: 'http://127.0.0.1:8080' }
  Object.assign(globalThis, { window: { location } })
})

const settings = (base: string): SetupSettings => ({
  base_url: { value: base, locked: false },
  proxy_enabled: { value: false, locked: false },
  proxy_trusted: { value: [], locked: false },
  skipped: [],
  completed_at: 0,
})

function step5(base: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, enabled: false } } })
  const html = renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <StepTest settings={settings(base)} onAddress={() => {}} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  const phone = first(parse(html), hasClass('phone-link'))
  return { phone, images: all(parse(html), (e) => e.tag === 'img') }
}

describe('step 5: the phone link', () => {
  it('has no QR code before a public address is saved: it says what is missing and goes to step 2', () => {
    const { phone, images } = step5('')
    expect(images, 'no image the server cannot make').toEqual([])
    const note = first(phone!, (e) => e.attrs.role === 'note')
    expect(text(first(note!, (e) => e.tag === 'p'))).toBe('No QR code yet: it is made from the public address, which is not saved.')
    const go = first(note!, (e) => e.tag === 'button')
    expect([text(go), go?.attrs.type]).toEqual(['Go to step 2, Public address', 'button'])
    // Nothing to scan, so the step does not ask for it; the link is this browser's address.
    expect(text(first(phone!, (e) => e.tag === 'p'))).toBe('Open this link on the phone. It shows the steps for that phone and turns notifications on.')
    expect(text(first(phone!, hasClass('phone-link-row')))).toBe('http://127.0.0.1:8080/installCopy link')
  })

  it('shows the QR code of the public address once it is saved', () => {
    const { phone, images } = step5('https://notify.example.com')
    expect(images.map((i) => [i.attrs.src, i.attrs.alt])).toEqual([['/api/v1/setup/qr.svg', 'QR code for https://notify.example.com/install']])
    expect(first(phone!, (e) => e.attrs.role === 'note')).toBeUndefined()
    expect(text(first(phone!, (e) => e.tag === 'p'))).toBe('Scan the code, or open this link on the phone. It shows the steps for that phone and turns notifications on.')
    expect(text(first(phone!, hasClass('phone-link-row')))).toBe('https://notify.example.com/installCopy link')
  })
})
