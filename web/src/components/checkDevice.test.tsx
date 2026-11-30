// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import F from '../api/fixtures/contract4.json'
import type { Delivery } from '../api/types.ts'
import { ARRIVE_MS, lines, type TestFact } from '../push/selfTest.ts'
import { SelfTest, StepLines } from './SelfTest.tsx'
import { TestResult } from './TestResult.tsx'

// docs/specs/T5.md, section 3: "Check this device" and the admin's
// "Send a test", rendered from the server's JSON (api/fixtures/contract4.json).

function html(node: ReactNode, seed?: (qc: QueryClient) => void): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  seed?.(qc)
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  )
}
const text = (h: string) => h.replace(/<[^>]+>/g, '').replace(/&#x27;/g, "'").replace(/&quot;/g, '"').replace(/&amp;/g, '&')

describe("the admin's Send a test", () => {
  it('shows the same result lines when it comes back', () => {
    const h = html(<TestResult fact={{ state: 'sent', at: Date.now(), delivery: F.deliveryHandlerFailed as Delivery }} />)
    const t = text(h)
    expect(t).toContain('The push service took it.')
    expect(t).toContain('The device confirmed it within a second.')
    expect(t).toContain("Shown by the phone, but Skirl's code on the device failed at setting the app badge")
    expect(h).toContain('data-check="self-handler" data-status="fail"')
  })

  it('says it is still waiting while the device has not confirmed it', () => {
    const t = text(html(<TestResult fact={{ state: 'sent', at: Date.now(), delivery: F.deliverySent as Delivery }} />))
    expect(t).toContain('Waiting for the device to confirm it (0 of 60 seconds)…')
    expect(t).not.toContain('Not checked yet.')
  })

  // RC1, item 7: the test goes to anyone's device (a row of Diagnostics'
  // list) and is read on the admin's page, where "this device" is the
  // admin's own. Every answer it can show names the device it went to.
  it('never calls the device it went to "this device", whatever comes back', () => {
    const at = Date.now()
    const facts: TestFact[] = [
      { state: 'sending', at },
      { state: 'sent', at, delivery: F.deliverySent as Delivery },
      { state: 'sent', at: at - ARRIVE_MS, delivery: F.deliverySent as Delivery },
      { state: 'sent', at, delivery: F.deliveryReceived as Delivery },
      { state: 'sent', at: at - ARRIVE_MS, delivery: F.deliveryReceived as Delivery },
      { state: 'sent', at, delivery: F.deliveryHandlerFailed as Delivery },
      { state: 'sent', at, delivery: F.deliveryShowFailed as Delivery },
    ]
    const said = facts.map((f) => text(html(<TestResult fact={f} />)))
    expect(said.join(' ')).toContain('The device did not confirm it within 60 seconds.')
    expect(said.join(' ')).toContain("Skirl's code on the device reported no error.")
    for (const t of said) expect(t).not.toMatch(/\bthis (browser|device)\b|\bhere\b/i)
    // On the device itself, Check this device keeps its words.
    expect(lines({ done: true, test: facts[3] }, at + 60_000).map((l) => l.found)).toContain("Skirl's code on this device reported no error.")
  })
})

describe('Check this device', () => {
  it('starts with its button, and explains itself', () => {
    const t = text(html(<SelfTest />))
    expect(t).toContain('Check this device')
    expect(t).toContain('Goes through each step a notification takes here')
  })

  it('shows one line per step, with what to do for one that fails', () => {
    const h = html(<StepLines label="Check this device" lines={lines({ done: true, permission: { state: 'denied', unblock: 'Open the Settings app, then Notifications, then Skirl.' } }, 0)} />)
    expect(h.match(/data-check="self-/g)?.length).toBe(6)
    expect(h).toContain('data-check="self-permission" data-status="fail"')
    expect(text(h)).toContain('Notifications are blocked for this site. Open the Settings app, then Notifications, then Skirl.')
  })
})
