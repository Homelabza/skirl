// SPDX-License-Identifier: AGPL-3.0-only

// RC1 review, item 12: the guards themselves, on every run (offline.ts).
// Each attempt here is meant. It is refused before anything leaves this
// machine and written to the record, then this test takes exactly those
// lines out again, so the run's teardown judges the rest as it would
// without this test. Were a guard missing, its line would be missing and
// the test fails.
import { request as apiRequest, expect, test } from '@playwright/test'
import { FakePushService } from './fakepush.ts'
import { startSkirl } from './firstload.ts'
import { outsideAttempts, takeOutside } from './offline.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_OFFLINE_PORT ?? 18496)
const BASE = `http://127.0.0.1:${PORT}`

test('every guard refuses the outside and writes the attempt down', async ({ browser }) => {
  const before = outsideAttempts().length
  const meant: RegExp[] = []

  // Chromium: a picture by IP address, and a page's own navigation.
  const ctx = await browser.newContext()
  const page = await ctx.newPage()
  await page.setContent('<img src="http://192.0.2.10/pixel.png">')
  await expect.poll(() => outsideAttempts().some((l) => l.includes('refused GET http://192.0.2.10'))).toBe(true)
  expect(await page.goto('https://example.com/').then(
    () => 'loaded',
    () => 'refused',
  )).toBe('refused')
  await ctx.close()
  meant.push(/browser .*: refused CONNECT example\.com:443: outside this machine$/, /browser .*: refused GET http:\/\/192\.0\.2\.10: outside this machine$/)

  // Node: the spec's own request.
  expect(await fetch('https://example.com/').then(
    () => 'answered',
    () => 'refused',
  )).toBe('refused')
  meant.push(/node \(pid \d+\): refused to connect to example\.com:443: outside this machine$/)

  // Skirl: a test notification to a device whose push service is a real
  // one. A Skirl of its own, stopped at once, so no retry follows.
  const skirl = await startSkirl(PORT, 'offline')
  try {
    const api = await apiRequest.newContext({ baseURL: BASE })
    expect((await api.post('/api/v1/setup/admin', { data: { username: 'offadmin', password: 'offline-not-a-real-password' }, headers: SETUP_HEADERS })).status()).toBe(201)
    const keys = new FakePushService(1).subscription('outside')
    const dev = await api.post('/api/v1/devices', {
      headers: { Origin: BASE },
      data: { endpoint: 'https://fcm.googleapis.com/fcm/send/rc1-offline-probe', keys: { p256dh: keys.p256dh, auth: keys.auth }, label: 'Probe', platform: 'Linux', installed: false },
    })
    expect(dev.status()).toBe(201)
    const { id } = (await dev.json()) as { id: number }
    await api.post(`/api/v1/devices/${id}/test`)
    await expect.poll(() => outsideAttempts().some((l) => /skirl \(pid \d+\): refused to look up fcm\.googleapis\.com/.test(l))).toBe(true)
    await api.dispose()
  } finally {
    skirl.stop()
  }
  meant.push(/skirl \(pid \d+\): refused to look up fcm\.googleapis\.com: outside this machine$/)

  // Only these lines go; anything else written meanwhile stays for the teardown.
  const taken = takeOutside(before, meant)
  for (const m of meant) expect(taken.some((l) => m.test(l)), `a line like ${m}`).toBe(true)
})
