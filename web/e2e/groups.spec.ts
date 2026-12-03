// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC7.md, section 3, item 2: repeats are one notification with
// a counter, end to end with real web push to a test push service. On
// 2026-12-03 one Wazuh rule fired 375 times in 42 minutes and every device
// got 375 notifications. Here: 375 messages with one title and different
// texts in two minutes, sent with the person's token to a topic that
// groups (the default), with the real rate limits on, to six devices
// (e2e/groups.ts: a real Chromium service worker, three Chrome phones, an
// iPhone and Firefox) and one signed-in page on the topic. Then:
// - each Chromium device got one alert (not silent, not an update) and at
//   most 9 quiet updates (one per 15 s and the last), the last with the
//   count 375 and the newest text within 15 s of the last message; Firefox
//   at most 3 (one per 60 s), its last within 60 s; the iPhone its alert
//   alone (DESIGN 5, "Per engine"); every push confirmed by its receipt;
// - the real worker shows one notification for the group, "×375 …", with
//   the newest text, replaced quietly;
// - the page shows one row marked ×375 with the newest text within 5 s;
// - every message is there: by id, in the group's route, and in the app,
//   the group's row opened and its list paged to the end;
// - a /json subscriber got all 375, one by one, without a group;
// - no 429 for the person in the server's log.
// Then 16 minutes of quiet (the e2e build's message clock, moved with the
// page's) and the same title once more: each device gets one new alert
// with a new tag, and the page a new row, a group of one with no counter.
// The numbers go to e2e-results/groups.json.

import { mkdirSync, writeFileSync } from 'node:fs'
import type { Page } from '@playwright/test'
import { allowances, findings, level, PERSON, TOPIC } from './burst.ts'
import { deliveryOf, type Engine, groupInApp, groupOf, groupPages, inTurn, isAlert, isUpdate, publish, type Push, startGroupsRun, subscribeJSON } from './groups.ts'
import { expect, row, test } from './helpers.ts'

const PORT = Number(process.env.SKIRL_E2E_GROUPS_PORT ?? 18612)
const PUSH_PORT = Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491)
const TITLE = 'Integrity checksum changed.'
const COUNT = 375
/** The burst: COUNT messages in two minutes, one every 320 ms. */
const EVERY_MS = 120_000 / COUNT
const text = (i: number) => `File '/etc/app/conf.d/part-${String(i).padStart(3, '0')}.conf' modified. Changed attributes: size, mtime, sha256.`
/** At most this often a group's notification is updated on one device (DESIGN 5: push.UpdateEvery for Chromium, 60 s for Firefox, never on WebKit). */
const EVERY: Record<Engine, number> = { chromium: 15_000, firefox: 60_000, webkit: Infinity }
/** Updates a device may get in the two minutes: one per EVERY, and the last one: 8 + 1, 2 + 1, none. */
const MOST: Record<Engine, number> = { chromium: 9, firefox: 3, webkit: 0 }
/** The last update, with the final count, comes at most EVERY after the last message. */
const LAST_WITHIN: Record<Engine, number> = { chromium: 15_000, firefox: 60_000, webkit: 0 }
/** A push's arrival here may be this much nearer the one before it than the server's spacing (the two sends' own times). */
const JITTER_MS = 1000
/** As RC6's fast run: requests a minute the open page may make. */
const BOUND = 120
/** The group's quiet time (the topic's default) and the jump past it. */
const QUIET_MINUTES = 15
const JUMP_S = 16 * 60

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

/** The notifications the real worker shows with this tag. */
async function shown(page: Page, tag: string) {
  return page.evaluate(async (t) => {
    const all = await (await navigator.serviceWorker.ready).getNotifications()
    return all.filter((n) => n.tag === t).map((n) => ({ title: n.title, body: n.body, silent: n.silent, renotify: (n as { renotify?: boolean }).renotify }))
  }, tag)
}

test.setTimeout(600_000)

test('375 repeats in two minutes: one alert per device and a few quiet updates, one row ×375, every message there', async ({ browser }) => {
  const began = Date.now()
  const run = await startGroupsRun(browser, PORT, 'groups', PUSH_PORT)
  const failed: string[] = []
  const fail = (s: string) => failed.push(s)
  const numbers: Record<string, unknown> = {}
  let json: Awaited<ReturnType<typeof subscribeJSON>> | null = null
  let reported = false
  try {
    const { page } = run.desk
    const topic = (await (await page.request.get(`/api/v1/topics/${TOPIC}`)).json()) as { grouping?: unknown }
    if (JSON.stringify(topic.grouping) !== JSON.stringify({ repeats: true, quiet_minutes: QUIET_MINUTES })) fail(`a new topic's grouping is ${JSON.stringify(topic.grouping)}, not on with ${QUIET_MINUTES} minutes`)
    await page.goto(`/topics/${TOPIC}`)
    json = await subscribeJSON(run)
    // As RC6's runs: the person's allowance full, as before an incident.
    for (let waited = 0; waited < 60_000 && level(run) < PERSON.burst - 10; waited += 1000) await sleep(1000)

    // The burst.
    const start = run.rec.now()
    const sends: ReturnType<typeof publish>[] = []
    for (let i = 0; i < COUNT; i++) {
      await sleep(Math.max(0, start + i * EVERY_MS - run.rec.now()))
      sends.push(publish(run, TITLE, text(i)))
    }
    const sent = await Promise.all(sends)
    const lastAt = Math.max(...sent.map((s) => s.at))
    expect(sent.filter((s) => s.status !== 200).map((s) => s.status), 'every message accepted, as without grouping').toEqual([])
    const [first, newest] = [sent[0], sent[COUNT - 1]]

    // The page: one row, ×375, the newest text, within 5 s of the last message.
    const rows = row(page, TITLE)
    let rowMs: number | null = null
    try {
      await expect(rows.filter({ hasText: `×${COUNT}` }).filter({ hasText: text(COUNT - 1) })).toHaveCount(1, { timeout: 5000 })
      rowMs = run.rec.now() - lastAt
    } catch {
      fail(`the page did not show one row marked ×${COUNT} with the newest text within 5 s of the last message`)
    }
    if ((await rows.count()) !== 1) fail(`the page shows ${await rows.count()} rows of the group, not 1`)

    // Each device's last update, and then a while longer than a Chromium
    // device's spacing, so a push that should not come would be here.
    const last = (name: string) => run.pushes.find((p) => p.device === name && p.at >= start && isUpdate(p) && groupOf(p)?.count === COUNT)
    const waiting = () => run.devices.filter((d) => d.engine !== 'webkit' && !last(d.name)).map((d) => d.name)
    for (let waited = 0; waited < 65_000 && waiting().length > 0; waited += 500) await sleep(500)
    await sleep(20_000)

    // What each device got.
    const firstAlert = run.pushes.find((p) => p.at >= start && isAlert(p))
    const G = groupOf(firstAlert ?? ({ note: {} } as Push))?.seq ?? -1
    const tag = firstAlert?.note.tag ?? ''
    const perDevice: Record<string, unknown> = {}
    const burstPushes = (name: string) => run.pushes.filter((p) => p.device === name && p.at >= start)
    for (const d of run.devices) {
      const mine = burstPushes(d.name)
      const alerts = mine.filter(isAlert)
      const updates = mine.filter(isUpdate)
      const other = mine.filter((p) => !isAlert(p) && !isUpdate(p))
      const f = (s: string) => fail(`${d.name} (${d.engine}): ${s}`)
      if (alerts.length !== 1) f(`${alerts.length} alerting pushes, not 1`)
      if (other.length > 0) f(`${other.length} pushes neither an alert nor a quiet update: ${JSON.stringify(other.slice(0, 2).map((p) => p.note))}`)
      if (updates.length > MOST[d.engine]) f(`${updates.length} quiet updates, over ${MOST[d.engine]}`)
      const a = alerts[0]
      if (a && (a.note.title !== TITLE || a.note.data?.skirl?.id !== first.id || groupOf(a)?.count !== 1)) f(`the alert is not the first message's: ${JSON.stringify(a.note)}`)
      const stray = mine.filter((p) => groupOf(p)?.seq !== G || p.note.tag !== tag)
      if (stray.length > 0) f(`${stray.length} pushes of another group or tag than the alert's, as ${JSON.stringify({ group: groupOf(stray[0]), tag: stray[0].note.tag })}`)
      let count = 1
      for (const u of updates) {
        const n = groupOf(u)?.count ?? 0
        if (n <= count) f(`an update's count went from ${count} to ${n}`)
        count = n
        // The newest message's text and id at that count (they were stored in the order sent).
        const m = sent[n - 1]
        if (u.note.title !== `×${n} ${TITLE}` || u.note.body !== text(n - 1) || u.note.data?.skirl?.id !== m?.id || u.note.navigate !== `${run.origin}/m/${m?.id}`) {
          f(`update ${n} does not show the count and the newest message: ${JSON.stringify({ title: u.note.title, body: u.note.body, navigate: u.note.navigate })}`)
        }
      }
      const gaps = mine.slice(1).map((p, i) => p.at - mine[i].at)
      if (gaps.some((g) => g < EVERY[d.engine] - JITTER_MS)) f(`two pushes ${Math.min(...gaps)} ms apart, under ${EVERY[d.engine]} ms`)
      const fin = last(d.name)
      const delay = fin ? fin.at - lastAt : null
      if (d.engine !== 'webkit' && (delay === null || delay > LAST_WITHIN[d.engine])) f(`the final count came ${delay} ms after the last message, over ${LAST_WITHIN[d.engine]}`)
      perDevice[d.name] = {
        engine: d.engine,
        real: d.real,
        pushes: mine.length,
        alerts: alerts.length,
        updates: updates.length,
        counts: updates.map((u) => groupOf(u)?.count),
        lastUpdateMs: delay,
        smallestGapMs: gaps.length > 0 ? Math.min(...gaps) : null,
        topicHeader: [...new Set(updates.map((u) => u.topic))],
      }
    }
    numbers.devices = perDevice

    // Every push confirmed by its receipt: its message's delivery to that
    // device is received; the other rows of those messages, repeats the
    // devices were not pushed, are skipped as grouped.
    const pushed = new Map<string, Set<number>>()
    for (const p of run.pushes.filter((q) => q.at >= start && groupOf(q)?.seq === G)) {
      const id = p.note.data?.skirl?.id ?? ''
      const dev = run.devices.find((d) => d.name === p.device)?.id ?? 0
      pushed.set(id, (pushed.get(id) ?? new Set()).add(dev))
    }
    const lines: Record<string, number> = {}
    for (const [id, devs] of pushed) {
      const res = await page.request.get(`/api/v1/messages/${id}/deliveries`)
      for (const r of (await res.json()) as { device_id: number; status: string; reason?: string }[]) {
        const want = devs.has(r.device_id) ? 'received' : 'skipped grouped'
        const got = r.status === 'skipped' ? `skipped ${r.reason}` : r.status
        lines[got] = (lines[got] ?? 0) + 1
        if (got !== want) fail(`message ${id}, device ${r.device_id}: ${got}, not ${want}`)
      }
    }
    numbers.deliveryLines = lines
    const standIns = run.pushes.filter((p) => p.device !== 'desk' && p.note.data?.skirl?.receipt).length
    if (run.receipts.posted !== standIns) fail(`the stand-ins posted ${run.receipts.posted} receipts for ${standIns} pushes`)

    // The real worker: one notification for the group, the final count and the newest text, replaced quietly.
    const onDesk = await shown(page, tag)
    numbers.deskNotifications = onDesk
    if (onDesk.length !== 1 || onDesk[0].title !== `×${COUNT} ${TITLE}` || onDesk[0].body !== text(COUNT - 1) || onDesk[0].silent !== true || onDesk[0].renotify !== false) {
      fail(`the worker shows ${JSON.stringify(onDesk)} for the group, not one "×${COUNT} ${TITLE}" with the newest text, silent and not renotifying`)
    }

    // Every message there: by id (with the person's own session, once the
    // app's reads allowance is back as RC6 lets it be), and in the group's list.
    const reads = () => allowances(run.name, run.rec.t0, run.rec.now(), 1000).at(-1)?.reads ?? 0
    for (let waited = 0; waited < 60_000 && reads() < PERSON.burst - 100; waited += 1000) await sleep(1000)
    const byId = await inTurn(sent, 4, async (s) => {
      const res = await page.request.get(`/api/v1/messages/${s.id}`)
      return { s, status: res.status(), m: res.ok() ? ((await res.json()) as { message: string; title: string; group?: { seq: number; count: number } }) : null }
    })
    const wrong = byId.filter(({ s, status, m }) => status !== 200 || m?.message !== text(sent.indexOf(s)) || m?.title !== TITLE || m?.group?.seq !== G || m?.group?.count !== COUNT)
    if (wrong.length > 0) fail(`${wrong.length} messages not as sent by id: ${JSON.stringify(wrong.slice(0, 3).map((w) => ({ id: w.s.id, status: w.status, group: w.m?.group })))}`)
    const { messages: listed, statuses } = await groupPages(page, first.id)
    if (statuses.some((s) => s !== 200)) fail(`the group's route answered ${statuses.join(', ')}`)
    if (listed.length !== COUNT || listed[0]?.id !== newest.id || listed.some((m, i) => i > 0 && m.seq >= listed[i - 1].seq)) fail(`the group's list holds ${listed.length}, newest ${listed[0]?.id}`)
    if ([...new Set(listed.map((m) => m.id))].sort().join() !== sent.map((s) => s.id).sort().join()) fail(`the group's list is not the ${COUNT} sent`)
    numbers.groupList = { messages: listed.length, pages: statuses.length }
    // In the app: the row opened, its list paged to the end: the other 374, each with its own text.
    try {
      const inApp = await groupInApp(rows.first(), TITLE)
      const textOf = new Map(sent.map((s, i) => [s.id, text(i)]))
      const ids = [newest.id, ...inApp.map((m) => m.id)]
      if (new Set(ids).size !== COUNT || ids.some((id) => !textOf.has(id))) fail(`the app's group shows ${inApp.length} others, not the ${COUNT - 1} sent before the newest`)
      const misread = inApp.filter((m) => m.text !== textOf.get(m.id))
      if (misread.length > 0) fail(`the app's group shows ${misread.length} messages with another text, as ${JSON.stringify(misread[0])}`)
      numbers.groupInApp = inApp.length
    } catch (err) {
      fail(`the app's group: ${String(err).split('\n')[0]}`)
    }

    // An ntfy client got all 375, one by one, as without grouping.
    const wire = json.lines.filter((l) => l.event === 'message')
    if (wire.map((l) => l.id).join() !== sent.map((s) => s.id).join()) fail(`/json got ${wire.length} messages, not the ${COUNT} sent in order`)
    if (wire.some((l, i) => l.title !== TITLE || l.message !== text(i) || 'group' in l)) fail('/json changed a message, or added its group')

    // 16 minutes of quiet, and the same title once more.
    const jumpAt = run.rec.now()
    await run.pass(JUMP_S, run.desk.ctx)
    // The group's notification as the next message comes. In CI (headless
    // Chromium on Linux) it was once gone from getNotifications by the time
    // the new alert had shown and 20 seconds passed, with no close reported
    // to the server; on macOS it stays. So what the new alert must leave
    // alone is what shows just before it, looked at again as soon as the
    // new one shows: oldBefore says which case a run was.
    const oldBefore = await shown(page, tag)
    const again = await publish(run, TITLE, text(COUNT))
    expect(again.status, 'the next message accepted').toBe(200)
    // Each device's new alert, then long enough for an update that should not come.
    const unalerted = () => run.devices.filter((d) => !run.pushes.some((p) => p.device === d.name && p.at >= jumpAt && isAlert(p)))
    for (let waited = 0; waited < 15_000 && unalerted().length > 0; waited += 500) await sleep(500)
    // The worker: the new alert is a notification of its own, beside the old one, as soon as it shows.
    const newTag = run.pushes.find((p) => p.at >= jumpAt && p.device === 'desk')?.note.tag ?? ''
    for (let waited = 0; waited < 5000 && (await shown(page, newTag)).length === 0; waited += 100) await sleep(100)
    const deskAfter = { oldBefore, old: await shown(page, tag), new: await shown(page, newTag) }
    numbers.deskNotificationsAfter = deskAfter
    if (oldBefore.length === 1 && deskAfter.old.length !== 1) fail(`the new alert took the group's notification away: ${JSON.stringify(deskAfter)}`)
    if (deskAfter.new.length !== 1 || deskAfter.new[0].title !== TITLE || deskAfter.new[0].body !== text(COUNT)) fail(`the worker shows ${JSON.stringify(deskAfter)}`)
    await sleep(EVERY.chromium + 5000)
    const fresh = (await (await page.request.get(`/api/v1/messages/${again.id}`)).json()) as { time: number; group?: { seq: number; count: number; first: number; last: number } }
    if (!fresh.group || fresh.group.seq === G || fresh.group.count !== 1 || fresh.group.first !== fresh.time || fresh.group.last !== fresh.time) fail(`the next message's group: ${JSON.stringify(fresh.group)}`)
    if (again.time - newest.time < JUMP_S) fail(`the next message is stamped ${again.time - newest.time} s after the last, not past the quiet time`)
    for (const d of run.devices) {
      const mine = run.pushes.filter((p) => p.device === d.name && p.at >= jumpAt)
      const a = mine[0]
      if (mine.length !== 1 || !isAlert(a) || a.note.tag === tag || a.note.title !== TITLE || a.note.data?.skirl?.id !== again.id || groupOf(a)?.seq !== fresh.group?.seq || groupOf(a)?.count !== 1) {
        fail(`${d.name}: after the quiet, ${JSON.stringify(mine.map((p) => ({ tag: p.note.tag, title: p.note.title, group: groupOf(p) })))}, not one new alert`)
      }
      const got = await deliveryOf(page, again.id, d.id)
      // Received, stamped by the push service's clock: moved with the message's.
      if (got?.status !== 'received' || (got.received_at ?? 0) < again.time) fail(`${d.name}: the next message's delivery is ${JSON.stringify(got)}`)
    }
    // The page: a new row on top, a group of one, no counter; the old one still ×375.
    try {
      await expect(rows).toHaveCount(2, { timeout: 5000 })
      await expect(rows.nth(0)).toContainText(text(COUNT))
      await expect(rows.nth(0)).not.toContainText(/×\d/)
      await expect(rows.nth(1)).toContainText(`×${COUNT}`)
    } catch (err) {
      fail(`the page after the quiet: ${String(err).split('\n')[0]}`)
    }
    const wireAfter = json.lines.filter((l) => l.event === 'message')
    if (wireAfter.length !== COUNT + 1 || wireAfter.at(-1)?.id !== again.id) fail(`/json after the quiet: ${wireAfter.length}`)

    json.close()
    json = null
    const f = await findings(run, 'groups', [run.desk], start, run.rec.now(), BOUND, 5000)
    if ((f.numbers.addressRefusedByServer as number) > 0) fail(`the server refused the devices' receipts ${f.numbers.addressRefusedByServer} times`)
    failed.push(...f.failed)
    Object.assign(numbers, {
      sent: COUNT + 1,
      burstSeconds: Math.round((lastAt - start) / 1000),
      rowShownMs: rowMs,
      seconds: Math.round((Date.now() - began) / 1000),
      personRefusedByServer: f.numbers.personRefusedByServer,
      receipts: f.numbers.receipts,
      perClientPerMinute: f.numbers.perClientPerMinute,
      lowest: f.numbers.lowest,
    })
    mkdirSync('e2e-results', { recursive: true })
    writeFileSync('e2e-results/groups.json', JSON.stringify(numbers, null, 2))
    console.log(`groups: ${JSON.stringify(numbers, null, 1)}`)
    reported = true
    expect(failed).toEqual([])
  } catch (err) {
    // What failed before a step that could not go on.
    if (!reported && failed.length > 0) console.log(`groups: failed so far:\n${failed.join('\n')}`)
    throw err
  } finally {
    json?.close()
    await run.stop()
  }
})
