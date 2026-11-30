// SPDX-License-Identifier: AGPL-3.0-only

// How testdata/test14.db was made (docs/specs/RC1.md, item 4: an upgrade
// from 1.0.0-test.14 with real data loses nothing), kept so it can be made
// again. It goes on from test12-fill.mjs: the data dir is born on test.11
// and filled on test.12 as that script says, then used on test.12, test.13
// and test.14 the way the owner's server was, on one data dir:
//
//   1. test.11 (371b4cc): node test12-fill.mjs 11 <base> <push port> <state>
//   2. test.12 (4bd730d): node test12-fill.mjs 12 <base> <push port> <state>
//      and, on the same server, node test14-fill.mjs 12 <base> <push port> <state>
//   3. test.13 (811cebd): node test14-fill.mjs 13 <base> <push port> <state>
//   4. test.14 (6384183): node test14-fill.mjs 14 <base> <push port> <state>
//
// Each server built with -tags e2epush at its merge commit, served on the
// same data dir and port (SKIRL_E2E_PUSH_HOST=127.0.0.1:<push port>,
// --listen 127.0.0.1:<port>) and stopped after its stages (the WAL is
// checkpointed). Stage 13 runs `skirl token create` on the running server:
// SKIRL_FIXTURE_BIN=<the test.13 binary> SKIRL_FIXTURE_DATA=<the data dir>.
// Then copy skirl.db here as test14.db and, with sqlite3: replace the four
// push.vapid_* keys (the pair and the one it replaced) with
// FIXTURE-NOT-A-KEY and FIXTURE-PREVIOUS-NOT-A-KEY, the same in
// device_push_keys; replace the data dir's path in settings with /data
// (Diagnostics writes it into diagnostics.last); VACUUM; and delete the
// test14.db-wal and -shm sqlite3 leaves beside it on macOS. `strings
// test14.db | grep -i -E 'Users|claude-'` finds nothing.
//
// What it adds to test12-fill.mjs's:
//   - stage 12, on test.12: topics made by members (erin-lab, ann-home),
//     and an admin's token sending to erin-lab, which migration 0032 turns
//     into Send for the admin there;
//   - stage 13, on test.13 (migrations 0026 to 0034): tokens made in a
//     sign-in, with a password through ntfy's account API and with the
//     skirl command (token_origins), one with an emoji in its name, a read
//     token refused without the password (40372); devices with histories
//     (device_histories, device_links, device_events), one signed out of
//     and back into on the same subscription ("returned"); the push keys
//     replaced, one device moved to the new key with its next push and the
//     others still on the old one (device_push_keys, push.vapid_previous_*);
//     the senders of three topics (topic_senders: Wazuh's files reporting
//     1.0.0-test.13, Wazuh's from before, Grafana); erin-lab taken from erin
//     by the admin (topics_taken_over); the admin's token refused on
//     ann-home (40375) until the admin took Send there; a file of a private
//     topic (attachment_topics); priority-1 pushes Chrome's push service
//     refuses (test.13 marked them very-low) and a push service that refuses
//     a device, both failed without the service's words;
//   - stage 14, on test.14 (migration 0035): the same pushes again: the
//     priority-1 ones arrive (Urgency low, and sent again at once without an
//     Urgency when a service refuses it), the refused device's failure keeps
//     the service's words (delivery_answers); a second file; receipts from a
//     new build of the service worker.
//
// Fixture values (none is a secret: they exist only in this fixture), as
// test12-fill.mjs's plus: the tokens this script made, as the run that made
// test14.db printed them, are in the comment of TestUpgradeFromTest14KeepsEveryRowAndID;
// every password is PW below.
import { createDecipheriv, createECDH, hkdfSync, randomBytes } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import http from 'node:http'

const [stage, base, pushPort, stateFile] = process.argv.slice(2)
if (!['12', '13', '14'].includes(stage) || !base || !pushPort || !stateFile) {
  console.error('usage: node test14-fill.mjs 12|13|14 <base> <push port> <state file>')
  process.exit(2)
}
const ORIGIN = base
const PW = 'fixture-password-not-real-1'
const state = JSON.parse(readFileSync(stateFile, 'utf8'))
// A real tool's request body, from internal/tmpl/testdata (its "body").
const sample = (p) => JSON.stringify(JSON.parse(readFileSync(new URL(`../../tmpl/testdata/${p}`, import.meta.url), 'utf8')).body)

function jar({ cookie = '', display = 'browser' } = {}) {
  const c = async (path, { method = 'GET', body, headers = {}, raw, ok = [] } = {}) => {
    const h = { Origin: ORIGIN, 'X-Skirl-Display': display, ...headers }
    if (c.cookie) h.Cookie = c.cookie
    if (body !== undefined && !raw) h['Content-Type'] = 'application/json'
    const res = await fetch(base + path, { method, headers: h, body: raw ?? (body === undefined ? undefined : JSON.stringify(body)) })
    const sc = res.headers.getSetCookie?.() ?? []
    if (sc.length) c.cookie = sc.map((x) => x.split(';')[0]).filter((x) => !x.endsWith('=')).join('; ')
    const text = await res.text()
    let json
    try { json = JSON.parse(text) } catch { json = text }
    if (res.status >= 400 && !ok.includes(res.status)) throw new Error(`${method} ${path}: ${res.status} ${text}`)
    return res.status >= 400 ? { status: res.status, error: json } : json
  }
  c.cookie = cookie
  return c
}

async function signIn(username, opts = {}) {
  const c = jar(opts)
  await c('/api/v1/auth/login', { method: 'POST', body: { username, password: PW } })
  return c
}

// The push service. Each subscription's keys are kept in the state file, so
// a later stage decrypts what is pushed to a device an earlier one made.
// Names say how the stand-in answers, as the real services do:
//   *-fcm           Chrome's (FCM): 400 for an Urgency other than high,
//                   normal or low, in FCM's words;
//   *-urgency-once  the first push with an Urgency header: the same 400;
//   *-refuses       every push: 400, with words of its own.
const FCM_BAD_URGENCY = 'invalid urgency header defined. Valid options are: high, normal and low.'
const REFUSED = 'fixture: this push service refuses the subscription (stage ' + stage + ')'
const subs = new Map()
for (const [name, s] of Object.entries(state.subs ?? {})) {
  const ecdh = createECDH('prime256v1')
  ecdh.setPrivateKey(Buffer.from(s.priv, 'base64url'))
  subs.set(name, { ecdh, auth: Buffer.from(s.auth, 'base64url') })
}
function sub(name) {
  const ecdh = createECDH('prime256v1')
  ecdh.generateKeys()
  const auth = randomBytes(16)
  subs.set(name, { ecdh, auth })
  return subscription(name)
}
function subscription(name) {
  const { ecdh, auth } = subs.get(name)
  return {
    endpoint: `http://127.0.0.1:${pushPort}/push/${name}`,
    keys: { p256dh: ecdh.getPublicKey().toString('base64url'), auth: auth.toString('base64url') },
  }
}
function keepSubs() {
  return Object.fromEntries([...subs].map(([n, { ecdh, auth }]) => [n, { priv: ecdh.getPrivateKey().toString('base64url'), auth: auth.toString('base64url') }]))
}

// RFC 8291 (aes128gcm, one record), as test12-fill.mjs.
function decrypt({ ecdh, auth }, body) {
  const salt = body.subarray(0, 16)
  const idLen = body[20]
  const serverKey = body.subarray(21, 21 + idLen)
  const ct = body.subarray(21 + idLen)
  const secret = ecdh.computeSecret(serverKey)
  const info = Buffer.concat([Buffer.from('WebPush: info\0'), ecdh.getPublicKey(), serverKey])
  const ikm = Buffer.from(hkdfSync('sha256', secret, auth, info, 32))
  const cek = Buffer.from(hkdfSync('sha256', ikm, salt, Buffer.from('Content-Encoding: aes128gcm\0'), 16))
  const nonce = Buffer.from(hkdfSync('sha256', ikm, salt, Buffer.from('Content-Encoding: nonce\0'), 12))
  const d = createDecipheriv('aes-128-gcm', cek, nonce)
  d.setAuthTag(ct.subarray(ct.length - 16))
  const plain = Buffer.concat([d.update(ct.subarray(0, ct.length - 16)), d.final()])
  let end = plain.length
  while (end > 0 && plain[end - 1] === 0) end--
  return JSON.parse(plain.subarray(0, end - 1).toString('utf8'))
}

const pushed = []
const refused = []
const urgencyRefused = new Set()
const pushServer = http.createServer((req, res) => {
  const chunks = []
  req.on('data', (b) => chunks.push(b))
  req.on('end', () => {
    const name = (req.url ?? '').replace(/^\/push\//, '')
    const urgency = req.headers.urgency
    let answer = null
    if (name.endsWith('-fcm') && urgency !== undefined && !['high', 'normal', 'low'].includes(urgency)) answer = FCM_BAD_URGENCY
    if (name.endsWith('-urgency-once') && urgency !== undefined && !urgencyRefused.has(name)) {
      urgencyRefused.add(name)
      answer = FCM_BAD_URGENCY
    }
    if (name.endsWith('-refuses')) answer = REFUSED
    if (answer) {
      refused.push({ name, urgency, answer })
      res.writeHead(400, { 'Content-Type': 'text/plain' })
      res.end(answer)
      return
    }
    const s = subs.get(name)
    if (s) {
      try {
        pushed.push({ name, urgency, payload: decrypt(s, Buffer.concat(chunks)) })
      } catch (e) {
        console.log('push to', name, 'not decrypted:', e.message)
      }
    }
    res.writeHead(201)
    res.end()
  })
})
await new Promise((r) => pushServer.listen(Number(pushPort), '127.0.0.1', r))

const basic = (u) => 'Basic ' + Buffer.from(`${u}:${PW}`).toString('base64')
const bearer = (t) => ({ Authorization: `Bearer ${t}` })

async function ntfy(path, { method = 'POST', body = '', headers = {}, ok = [] } = {}) {
  const res = await fetch(base + path, { method, headers, body })
  const t = await res.text()
  if (res.status >= 400 && !ok.includes(res.status)) throw new Error(`${method} ${path}: ${res.status} ${t}`)
  const json = t ? JSON.parse(t) : null
  return res.status >= 400 ? { status: res.status, error: json } : json
}

// Waits until the push service has had n more pushes (or refusals).
async function settle(before, n) {
  for (let i = 0; i < 100 && pushed.length + refused.length < before + n; i++) await new Promise((r) => setTimeout(r, 100))
  await new Promise((r) => setTimeout(r, 700))
}
const count = () => pushed.length + refused.length

// What the service worker does with each push it got: a receipt with its
// build; on a device whose subscription is on a replaced key and that is in
// moves, the new key and a new subscription with the same token.
let handled = 0
async function worker({ fail = new Set(), moves = new Set() } = {}) {
  const build = (await fetch(base + '/build.json').then((r) => r.json()).catch(() => ({}))).build ?? 'fixture'
  for (const p of pushed.slice(handled)) {
    const d = p.payload?.notification?.data?.skirl
    const token = d?.receipt
    if (!token) continue
    if (fail.has(p.name)) {
      fail.delete(p.name)
      await fetch(`${base}/api/v1/receipts/${token}/failure`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ build, step: 'show', error: 'TypeError', message: 'fixture: the notification could not be shown' }),
      })
      continue
    }
    await fetch(`${base}/api/v1/receipts/${token}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ build }) })
    if (d.move && moves.has(p.name)) {
      moves.delete(p.name)
      const key = await fetch(`${base}/api/v1/receipts/${token}/key`, { method: 'POST' }).then((r) => r.json())
      const moved = sub(`moved-${p.name}`)
      const res = await fetch(`${base}/api/v1/receipts/${token}/move`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(moved) })
      if (res.status !== 204) throw new Error(`move ${p.name}: ${res.status} ${await res.text()}`)
      out.moved = { device: p.name, to: `moved-${p.name}`, key: key.public_key ? 'the new key' : key }
    }
  }
  handled = pushed.length
  return build
}

// Diagnostics, as opening the page runs them when the last run is stale
// ("Run checks" would reach Google's, Mozilla's and Apple's push services);
// a run less than an hour old is shown as it is.
async function diagnostics(owner) {
  const start = Math.floor(Date.now() / 1000) - 3600
  for (let i = 0; i < 100; i++) {
    const d = await owner('/api/v1/admin/diagnostics')
    if (d?.last?.at >= start && !d.running) return d.last.checks.map((c) => `${c.id}: ${c.status}`)
    await new Promise((r) => setTimeout(r, 300))
  }
  throw new Error('diagnostics did not run')
}

const out = {}
const tokens = { ...(state.stage12?.tokens ?? {}), ...(state.tokens14 ?? {}) }

// Stage 12, on 1.0.0-test.12: what only a release before test.13 can leave.
if (stage === '12') {
  const owner = await signIn('owner')
  const erin = await signIn('erin')
  const ann = await signIn('ann')
  await erin('/api/v1/topics', { method: 'POST', body: { name: 'erin-lab', visibility: 'private' } })
  await ann('/api/v1/topics', { method: 'POST', body: { name: 'ann-home', visibility: 'private' } })
  await erin('/api/v1/topics/erin-lab/subscription', { method: 'PUT' })
  await ann('/api/v1/topics/ann-home/subscription', { method: 'PUT' })
  await ntfy('/erin-lab', { body: 'Lab power cycled', headers: { Authorization: basic('erin'), Title: 'Lab' } })
  // The admin's token sends to a member's topic, as test.12 let it: 0032
  // gives the admin Send there, so it keeps working on test.13.
  await ntfy('/erin-lab', { body: 'UPS on battery', headers: { ...bearer(tokens.scripts), Priority: '4' } })
  // ann-home has only ann's own messages: on test.13 the admin's token is
  // refused there.
  await ntfy('/ann-home', { body: 'Front door opened', headers: { Authorization: basic('ann'), 'X-Sequence-ID': 'door' } })
  await owner('/api/v1/auth/me')
  writeFileSync(stateFile, JSON.stringify({ ...state, stage12x: { topics: ['erin-lab', 'ann-home'] } }, null, 2))
  pushServer.close()
  console.log('test14 fill, stage 12 done')
  process.exit(0)
}

// Stage 13, on 1.0.0-test.13 (migrations 0026 to 0034).
if (stage === '13') {
  const owner = await signIn('owner')
  const ann = await signIn('ann')
  const annApp = await signIn('ann', { display: 'standalone' })
  const erin = await signIn('erin')
  const dora = await signIn('dora')

  // Tokens, by where they were made (0026). A read token needs the password.
  const noPw = await owner('/api/v1/tokens', { method: 'POST', body: { name: 'no-password', topic: '', can_read: true, can_publish: false }, ok: [400, 401, 403] })
  if (!JSON.stringify(noPw.error ?? '').includes('40372')) throw new Error('a read token without the password: ' + JSON.stringify(noPw))
  tokens['ha-reader'] = (await owner('/api/v1/tokens', { method: 'POST', body: { name: 'ha-reader', topic: '', can_read: true, can_publish: false, password: PW } })).token
  tokens['phone 📱'] = (await owner('/api/v1/tokens', { method: 'POST', body: { name: 'phone 📱', topic: 'alerts', can_read: false, can_publish: true } })).token
  tokens['ntfy-android'] = (await ntfy('/v1/account/token', { body: JSON.stringify({ label: 'ntfy-android' }), headers: { Authorization: basic('ann'), 'Content-Type': 'application/json' } })).token
  tokens['cron-cli'] = execFileSync(process.env.SKIRL_FIXTURE_BIN, ['token', 'create', 'erin', '--name', 'cron-cli', '--topic', 'alerts', '--publish', '--data-dir', process.env.SKIRL_FIXTURE_DATA], { encoding: 'utf8' }).trim()

  // A topic for Wazuh, one for an older Wazuh integration.
  await owner('/api/v1/topics', { method: 'POST', body: { name: 'siem', visibility: 'private' } })
  await owner('/api/v1/topics', { method: 'POST', body: { name: 'siem-old', visibility: 'private' } })
  await owner('/api/v1/topics/siem/subscription', { method: 'PUT' })

  // Devices made here, so the push service can decrypt what they get.
  const mac = await owner('/api/v1/devices', { method: 'POST', body: { ...sub('owner-mac-fcm'), label: 'Mac', platform: 'Chrome on macOS', installed: false } })
  const ipad = await annApp('/api/v1/devices', { method: 'POST', body: { ...sub('ann-ipad'), label: 'Skirl app on iPad', platform: 'Safari on iOS', installed: true } })
  const phone = await erin('/api/v1/devices', { method: 'POST', body: { ...sub('erin-phone-urgency-once'), label: 'Erin phone', platform: 'Chrome on Android', installed: true } })
  const desktop = await dora('/api/v1/devices', { method: 'POST', body: { ...sub('dora-desktop-refuses'), label: 'Dora desktop', platform: 'Firefox on Linux', installed: false } })
  out.devices = { Mac: mac.id, 'ann iPad': ipad.id, 'Erin phone': phone.id, 'Dora desktop': desktop.id }

  // A device's history across sign-out and sign-in (0028): ann's laptop
  // goes with the session she signs out of, and comes back with its
  // history when she signs in again there, on the same subscription.
  const annLaptop = await signIn('ann')
  const first = await annLaptop('/api/v1/devices', { method: 'POST', body: { ...sub('ann-laptop-13'), label: 'Ann laptop', platform: 'Chrome on macOS', installed: false } })
  await annLaptop('/api/v1/auth/logout', { method: 'POST' })
  const annAgain = await signIn('ann')
  const back = await annAgain('/api/v1/devices', { method: 'POST', body: { ...subscription('ann-laptop-13'), label: 'Ann laptop', platform: 'Chrome on macOS', installed: false } })
  out.devices['Ann laptop, again'] = back.id
  out.devices['Ann laptop, before'] = first.id

  // Messages: a priority-1 one (Chrome's push service refuses test.13's
  // very-low Urgency), an ordinary one, dora's on legacy (her desktop's
  // service refuses it).
  let before = count()
  await ntfy('/alerts', { body: 'low priority test', headers: { ...bearer(tokens.scripts), Priority: '1' } })
  await ntfy('/alerts', { body: 'Disk 3 is healthy again', headers: { ...bearer(tokens['phone 📱']), Title: 'Disk' } })
  await ntfy('/legacy', { body: 'Old job ran', headers: bearer(tokens['legacy-cron']) })
  await settle(before, 6)
  await worker({ fail: new Set(['erin-phone-urgency-once']) })

  // Senders (0031): Wazuh with files that say test.13, Wazuh from before,
  // Grafana; only a template's own integration names its files.
  await ntfy('/siem?template=wazuh', { body: sample('wazuh/fim-file-added.json'), headers: { ...bearer(tokens.scripts), 'Content-Type': 'application/json', 'User-Agent': 'wazuh-custom-skirl/1.0.0-test.13' } })
  await ntfy('/siem-old?template=wazuh', { body: sample('wazuh/manager-started.json'), headers: { ...bearer(tokens.scripts), 'Content-Type': 'application/json', 'User-Agent': 'Python-urllib/3.10' } })
  await ntfy('/alerts?template=grafana', { body: sample('recorded/grafana/firing.json'), headers: { ...bearer(tokens.scripts), 'Content-Type': 'application/json', 'User-Agent': 'Grafana/12.3.0' } })

  // Topics members run (0032): the admin takes erin-lab from erin; on
  // ann-home the admin's token is refused (40375) until the admin takes
  // Send there.
  await owner('/api/v1/topics/erin-lab/access/erin', { method: 'DELETE' })
  const squat = await ntfy('/ann-home', { body: 'Garage open', headers: bearer(tokens.scripts), ok: [403] })
  if (!JSON.stringify(squat.error ?? '').includes('40375')) throw new Error('the admin token on ann-home: ' + JSON.stringify(squat))
  await owner('/api/v1/topics/ann-home/access/owner', { method: 'PUT', body: { can_read: false, can_publish: true } })
  await ntfy('/ann-home', { body: 'Garage open', headers: bearer(tokens.scripts) })

  // A file of a private topic: it goes only to the topic's readers (0032).
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
  const graph = await ntfy('/alerts', { method: 'PUT', body: png, headers: { ...bearer(tokens.nas), Filename: 'graph.png' } })
  out.files = { 'graph.png': graph.attachment?.url }

  // The push keys replaced (0029): the next push asks each device to move;
  // the Mac does, the others stay on the old key (ann's are in her quiet
  // hours, which hold every push back from 22:00 to 07:00 in London).
  const rot = await owner('/api/v1/admin/push/rotate-key', { method: 'POST', body: {} })
  out.rotation = { moving: rot.moving, gone: rot.gone }
  before = count()
  await ntfy('/alerts', { body: 'After the new keys', headers: bearer(tokens.scripts) })
  await settle(before, 3)
  await worker({ moves: new Set(['owner-mac-fcm']) })
  if (!out.moved) throw new Error('the Mac did not move to the new key')
  out.diagnostics = await diagnostics(owner)
  out.refused = refused.map((r) => `${r.name} (Urgency ${r.urgency}): ${r.answer}`)
  out.pushes = pushed.length

  writeFileSync(stateFile, JSON.stringify({ ...state, subs: keepSubs(), tokens14: tokens, ownerCookie14: owner.cookie, stage13: out }, null, 2))
  pushServer.close()
  console.log(JSON.stringify({ tokens, ...out }, null, 2))
  console.log('test14 fill, stage 13 done')
  process.exit(0)
}

// Stage 14, on 1.0.0-test.14 (migration 0035).
const owner = jar({ cookie: state.ownerCookie14 })
await owner('/api/v1/auth/me')
let before = count()
// The priority-1 message again: Urgency low, which Chrome's service takes;
// erin's phone's refuses the first push with an Urgency, and it is sent
// again at once without one. dora's desktop's service still refuses it:
// the failure keeps its words now.
await ntfy('/alerts', { body: 'low priority test', headers: { ...bearer(tokens.scripts), Priority: '1' } })
await ntfy('/legacy', { body: 'Old job ran again', headers: bearer(tokens['legacy-cron']) })
await settle(before, 5)
const nas = await ntfy('/alerts', { method: 'PUT', body: Buffer.from('fixture notes, test.14\n'), headers: { ...bearer(tokens.nas), Filename: 'notes.txt' } })
await settle(count(), 3)
out.build = await worker()
out.files = { 'notes.txt': nas.attachment?.url }
out.diagnostics = await diagnostics(owner)
out.refused = refused.map((r) => `${r.name} (Urgency ${r.urgency}): ${r.answer}`)
out.pushes = pushed.map((p) => `${p.name} (Urgency ${p.urgency})`)
const failed = await owner('/api/v1/admin/deliveries?status=failed')
out.failedDeliveries = (failed.deliveries ?? failed).length
writeFileSync(stateFile, JSON.stringify({ ...state, subs: keepSubs(), stage14: out }, null, 2))
pushServer.close()
console.log(JSON.stringify(out, null, 2))
console.log('test14 fill, stage 14 done')
