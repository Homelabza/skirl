// SPDX-License-Identifier: AGPL-3.0-only

// How testdata/test12.db was made (docs/specs/SEC3.md, ground rules: an
// upgrade from 1.0.0-test.12 with real data loses nothing), kept so it can
// be made again. Derived from test11-fill.mjs. Both builds it needs are
// private test builds, older than this repository's history: their
// source is not in it.
//
// A real install running test.12 was set up before it, so the data dir is
// born on test.11 and filled on test.12, in two stages on one data dir:
//
//   1. Build skirl 1.0.0-test.11 with -tags e2epush, serve it
//      on a fresh data dir (SKIRL_E2E_PUSH_HOST=127.0.0.1:<push port>,
//      --listen 127.0.0.1:<port>), and run
//        node test12-fill.mjs 11 <base> <push port> <state file>
//      then stop it. This is what only an older release can leave: a
//      device registered before test.12, which no sign-in owns
//      (device_sessions has no row for it), sessions made before test.12
//      (session_state has no row until the app uses them), a sequence whose
//      sender nobody recorded (migration 0018: "unknown"), and proxy mode
//      turned on the way test.11's "Trust this proxy" did it.
//   2. Build skirl 1.0.0-test.12 the same way, serve it on the
//      same data dir and port, and run
//        node test12-fill.mjs 12 <base> <push port> <state file>
//      then stop it (the WAL is checkpointed: no -wal or -shm is left).
//      <state file> carries a test.11 session cookie and token from the
//      first stage to the second, and gets what the second printed.
//
// Then copy skirl.db here as test12.db and replace the two push.vapid_*
// settings with FIXTURE-NOT-A-KEY (sqlite3 on macOS then leaves an empty
// test12.db-wal and a test12.db-shm beside it: delete both).
//
// Stage 12 alone also works on a fresh data dir: it then makes the first
// admin with the setup token test.12 printed at its first start
// (SKIRL_FIXTURE_SETUP_TOKEN=<it>), and every table gets rows, but no
// device is from before test.12. The setup token flow and such a device
// cannot be in one database: the token is there only while nobody has an
// account, and a device needs an account, whose first row closes setup for
// good (migration 0024). The committed fixture takes the two-stage way,
// which is the way the owner's server came to test.12.
//
// What it holds, besides everything test11-fill.mjs makes: sessions of
// each kind (an ordinary browser, the installed app, "This is a shared
// computer", and two from test.11, one of them since used by the app);
// "Lock after" for the server (8 hours) and ann's own (1 hour); sequences
// owned by a person (with a password and signed in), a full-rights token,
// a publish-only token, nobody (the public topic) and nobody known (from
// test.11), and erin's update and clear under ann's ids, which went to
// sequences of their own (nightly-<12>, job8-<12>); devices tied to their
// sessions, ann's laptop gone with the session she signed out of, dora's
// laptop from test.11 tied to none; a worker's build on three devices and
// a step that failed on the desk; a scheduled message from the publish-only
// token; two files (kept by key only); a deleted message ("zebra", which
// the search no longer finds) and the word "volume", which it finds; the
// trusted proxies as Diagnostics' "Trust only this proxy" leaves them.
//
// Fixture values (none is a secret: they exist only in this fixture):
//   - people: owner (admin), dora, ann (display name Ann Example), bob,
//     carl (deleted at the end), erin; every password is PW below;
//   - tokens, as the run that made test12.db printed them:
//       legacy-cron (owner, topic legacy, publish only, made on test.11):
//         tk_jtduhf143df093eb4irl3t616gimw
//       scripts (owner, every topic, publish only):
//         tk_ha8xwb20qdjcuqgom24wtlip3q692
//       nas (ann, topic alerts, read and publish):
//         tk_gdkkrh6a1azyvpjc77olv8v553i7v
//       ann-reader (ann, every topic, read only, ends 2026-12-29):
//         tk_tw3jj0jg38vny1jo7dd28xzixyj5g
//       erin-ci (erin, topic alerts, publish only):
//         tk_9y5yjo4hl3t5ettm2gbjxjtg4b3lh
//       carl-box went with carl;
//   - file links (the attachments directory of the data dir that made it):
//       http://127.0.0.1:21900/file/vsnszgfr4gjuxtzlx6wi6b3rukgbrjbs.png (ann's)
//       http://127.0.0.1:21900/file/f3mqhykawejkgxkmuhnzxuvqhn7chfy3.pdf (carl's)
//   - the push service is a local stand-in answering 201. It decrypts each
//     push (RFC 8291) to answer with the receipt and a worker's report, as
//     the service worker does.
import { createDecipheriv, createECDH, hkdfSync, randomBytes } from 'node:crypto'
import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import http from 'node:http'

const [stage, base, pushPort, stateFile] = process.argv.slice(2)
if (!['11', '12'].includes(stage) || !base || !pushPort || !stateFile) {
  console.error('usage: node test12-fill.mjs 11|12 <base> <push port> <state file>')
  process.exit(2)
}
const ORIGIN = base
const PW = 'fixture-password-not-real-1'
// The old default list of trusted proxies (every private network) plus the
// proxy test.11's wizard saw, as test11-fill.mjs stores it.
const OLD_TRUSTED = ['127.0.0.0/8', '::1/128', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', 'fc00::/7', '172.18.0.5']
const state = stage === '11' || !existsSync(stateFile) ? {} : JSON.parse(readFileSync(stateFile, 'utf8'))

// jar is one browser: its cookie, and, for the app's requests from
// test.12 on, X-Skirl-Display (where it runs: browser or standalone).
function jar({ cookie = '', display } = {}) {
  const c = async (path, { method = 'GET', body, headers = {}, raw } = {}) => {
    const h = { Origin: ORIGIN, ...headers }
    if (display) h['X-Skirl-Display'] = display
    if (c.cookie) h.Cookie = c.cookie
    if (body !== undefined && !raw) h['Content-Type'] = 'application/json'
    const res = await fetch(base + path, { method, headers: h, body: raw ?? (body === undefined ? undefined : JSON.stringify(body)) })
    const sc = res.headers.getSetCookie?.() ?? []
    if (sc.length) c.cookie = sc.map((x) => x.split(';')[0]).filter((x) => !x.endsWith('=')).join('; ')
    const text = await res.text()
    let json
    try { json = JSON.parse(text) } catch { json = text }
    if (res.status >= 400) throw new Error(`${method} ${path}: ${res.status} ${text}`)
    return json
  }
  c.cookie = cookie
  return c
}

async function signIn(username, { display, shared = false } = {}) {
  const c = jar({ display })
  await c('/api/v1/auth/login', { method: 'POST', body: { username, password: PW, ...(shared ? { shared: true } : {}) } })
  return c
}

// The push service: each subscription's keys, and what was pushed to it.
const subs = new Map()
const pushed = []
function sub(name) {
  const ecdh = createECDH('prime256v1')
  ecdh.generateKeys()
  const auth = randomBytes(16)
  subs.set(name, { ecdh, auth })
  return {
    endpoint: `http://127.0.0.1:${pushPort}/push/${name}`,
    keys: { p256dh: ecdh.getPublicKey().toString('base64url'), auth: auth.toString('base64url') },
  }
}

// RFC 8291 (aes128gcm, one record), as a browser decrypts a push
// (web/e2e/fakepush.ts).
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

const pushServer = http.createServer((req, res) => {
  const chunks = []
  req.on('data', (b) => chunks.push(b))
  req.on('end', () => {
    const name = (req.url ?? '').replace(/^\/push\//, '')
    const s = subs.get(name)
    if (s) {
      try {
        pushed.push({ name, payload: decrypt(s, Buffer.concat(chunks)) })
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

async function ntfy(path, { method = 'POST', body = '', headers = {} } = {}) {
  const res = await fetch(base + path, { method, headers, body })
  const t = await res.text()
  if (res.status >= 400) throw new Error(`${method} ${path}: ${res.status} ${t}`)
  return t ? JSON.parse(t) : null
}

const settle = () => new Promise((r) => setTimeout(r, 1500)) // the pushes go out

// Stage 11, on 1.0.0-test.11: only what an older release can leave.
if (stage === '11') {
  // test.11 has no setup token: the first admin is open.
  const setup = jar()
  await setup('/api/v1/setup/admin', { method: 'POST', body: { username: 'owner', password: PW } })
  const owner = await signIn('owner')
  await owner('/api/v1/setup/address', { method: 'PUT', body: { base_url: base } })
  await owner('/api/v1/setup/complete', { method: 'POST', body: {} })
  await owner('/api/v1/users', { method: 'POST', body: { username: 'dora', password: PW, can_create_topics: false } })
  await owner('/api/v1/topics', { method: 'POST', body: { name: 'legacy', visibility: 'private' } })
  await owner('/api/v1/topics/legacy/access/dora', { method: 'PUT', body: { can_read: true, can_publish: true } })
  const cron = await owner('/api/v1/tokens', { method: 'POST', body: { name: 'legacy-cron', topic: 'legacy', can_read: false, can_publish: true } })
  // dora's laptop: registered before test.12, so no sign-in owns it.
  const dora = await signIn('dora')
  await dora('/api/v1/devices', { method: 'POST', body: { ...sub('dora-laptop'), label: 'Dora laptop', platform: 'Firefox on Linux', installed: false } })
  await dora('/api/v1/topics/legacy/subscription', { method: 'PUT' })
  await ntfy('/legacy', { body: 'Old backup done', headers: { ...bearer(cron.token), 'X-Sequence-ID': 'old-backup', Title: 'Legacy' } })
  await settle()
  // Proxy mode as test.11's "Trust this proxy" stored it.
  await owner('/api/v1/setup/proxy', { method: 'PUT', body: { enabled: true, trusted: OLD_TRUSTED } })
  writeFileSync(stateFile, JSON.stringify({ ownerCookie: owner.cookie, tokens: { 'legacy-cron': cron.token } }, null, 2))
  pushServer.close()
  console.log('test12 fill, stage 11 done')
  process.exit(0)
}

// Stage 12, on 1.0.0-test.12.
const out = { tokens: { ...state.tokens }, files: {}, messages: {}, sequences: {} }

// The setup token flow. On the stage-11 data dir, setup is closed for good
// (0024): no token opens it. On a fresh one, the token test.12 printed.
{
  const anon = jar()
  const st = await anon('/api/v1/setup/state')
  if (st.needs_admin) {
    const token = process.env.SKIRL_FIXTURE_SETUP_TOKEN
    if (!st.token_required || !token) throw new Error('setup is open: set SKIRL_FIXTURE_SETUP_TOKEN to the token in the server log')
    await anon('/api/v1/setup/admin', { method: 'POST', headers: { 'X-Setup-Token': token }, body: { username: 'owner', password: PW } }).catch((e) => {
      throw new Error('setup admin: ' + e.message)
    })
    const o = await signIn('owner')
    await o('/api/v1/setup/address', { method: 'PUT', body: { base_url: base } })
    await o('/api/v1/setup/complete', { method: 'POST', body: {} })
    await o('/api/v1/users', { method: 'POST', body: { username: 'dora', password: PW, can_create_topics: false } })
    await o('/api/v1/setup/proxy', { method: 'PUT', body: { enabled: true, trusted: OLD_TRUSTED } })
  } else {
    const refused = await anon('/api/v1/setup/admin', { method: 'POST', headers: { 'X-Setup-Token': 'f'.repeat(64) }, body: { username: 'mallory', password: PW } })
      .then(() => false, () => true)
    if (!refused) throw new Error('setup let a second admin in')
  }
  const again = await jar()('/api/v1/setup/state')
  if (again.needs_admin) throw new Error('setup is still open')
}

// owner's session from test.11, used by the installed app now: it gets
// its kind (session_state) the first time.
if (state.ownerCookie) await jar({ cookie: state.ownerCookie, display: 'standalone' })('/api/v1/auth/me')

const owner = await signIn('owner', { display: 'browser' })
await owner('/api/v1/admin/templates/deploys', { method: 'PUT', body: { title: '{{ .app }} {{ .status }}', message: '{{ .commit }} by {{ .who }}' } })
for (const [username, extra] of [
  ['ann', { display_name: 'Ann Example' }],
  ['bob', {}],
  ['carl', {}],
  ['erin', {}],
]) {
  await owner('/api/v1/users', { method: 'POST', body: { username, password: PW, can_create_topics: true, ...extra } })
}
await owner('/api/v1/topics', { method: 'POST', body: { name: 'alerts', visibility: 'private' } })
await owner('/api/v1/topics', { method: 'POST', body: { name: 'news', visibility: 'public' } })
await owner('/api/v1/topics', { method: 'POST', body: { name: 'backups', visibility: 'private' } })
await owner('/api/v1/topics/alerts/access/ann', { method: 'PUT', body: { can_read: true, can_publish: true } })
await owner('/api/v1/topics/alerts/access/bob', { method: 'PUT', body: { can_read: true, can_publish: false } })
await owner('/api/v1/topics/alerts/access/carl', { method: 'PUT', body: { can_read: true, can_publish: true } })
await owner('/api/v1/topics/alerts/access/erin', { method: 'PUT', body: { can_read: true, can_publish: true } })
await owner('/api/v1/topics/backups/access/ann', { method: 'PUT', body: { can_read: true, can_publish: true } })

// Sessions of each kind: an ordinary browser, the installed app, and
// "This is a shared computer".
const ann = await signIn('ann', { display: 'browser' })
const annApp = await signIn('ann', { display: 'standalone' })
const bob = await signIn('bob', { shared: true })
const carl = await signIn('carl', { display: 'browser' })
const erin = await signIn('erin')

// Tokens: publish only, full rights (read and publish), read only.
const tok = async (c, body) => {
  const t = await c('/api/v1/tokens', { method: 'POST', body })
  out.tokens[body.name] = t.token
  return t
}
const ownerTok = await tok(owner, { name: 'scripts', topic: '', can_read: false, can_publish: true })
const annTok = await tok(ann, { name: 'nas', topic: 'alerts', can_read: true, can_publish: true })
await tok(ann, { name: 'ann-reader', topic: '', can_read: true, can_publish: false, expires_in: '30d' })
const carlTok = await tok(carl, { name: 'carl-box', topic: '', can_read: true, can_publish: true })
const erinTok = await tok(erin, { name: 'erin-ci', topic: 'alerts', can_read: false, can_publish: true })

// Lock after inactivity: the server's (Admin → Settings → Sign-in) and
// ann's own, shorter one. Then ann does something.
{
  const cur = await owner('/api/v1/admin/settings')
  await owner('/api/v1/admin/settings', {
    method: 'PATCH',
    body: {
      sign_in: { lock_after: 28800 },
      messages: { ...cur.messages, load_external_images: true },
      rate_limits: { 'ratelimit.exempt': '192.0.2.10' },
    },
  })
}
await ann('/api/v1/auth/lock', { method: 'PUT', body: { lock_after: 3600 } })
await ann('/api/v1/auth/activity', { method: 'POST', body: {} })
await annApp('/api/v1/auth/activity', { method: 'POST', body: {} })

// Devices, each tied to the session that registered it; browser reports,
// subscriptions, mutes, quiet hours. A shared computer gets no
// notifications.
const annLaptop = await ann('/api/v1/devices', { method: 'POST', body: { ...sub('ann-laptop'), label: 'Ann laptop', platform: 'Chrome on macOS', installed: false } })
const annPhone = await annApp('/api/v1/devices', { method: 'POST', body: { ...sub('ann-phone'), label: 'Ann phone', platform: 'Safari on iOS', installed: true } })
const desk = await owner('/api/v1/devices', { method: 'POST', body: { ...sub('owner-desk'), label: 'Desk', platform: 'Chrome on macOS', installed: false } })
await erin('/api/v1/devices', { method: 'POST', body: { ...sub('erin-tablet'), label: 'Erin tablet', platform: 'Chrome on Android', installed: true } })
await bob('/api/v1/devices', { method: 'POST', body: { ...sub('bob-shared'), label: 'Library PC', platform: 'Edge on Windows', installed: false } })
  .then(() => { throw new Error('a shared computer registered a device') }, () => {})
await annApp('/api/v1/clients/seen', { method: 'POST', body: { platform: 'Safari on iOS', installed: true, push: 'on' } })
await ann('/api/v1/clients/seen', { method: 'POST', body: { platform: 'Chrome on macOS', installed: false, push: 'on' } })
await ann('/api/v1/topics/alerts/subscription', { method: 'PUT' })
await ann('/api/v1/topics/news/subscription', { method: 'PUT' })
await ann('/api/v1/topics/backups/subscription', { method: 'PUT' })
await ann('/api/v1/topics/news/subscription', { method: 'PATCH', body: { muted_until: 253402300799 } })
await ann('/api/v1/topics/backups/subscription', { method: 'PATCH', body: { min_priority: 4 } })
await ann('/api/v1/push/quiet-hours', { method: 'PUT', body: { enabled: true, from: '22:00', to: '07:00', days: [0, 1, 2, 3, 4, 5, 6], timezone: 'Europe/London', min_priority: 5 } })
await owner('/api/v1/topics/alerts/subscription', { method: 'PUT' })
await erin('/api/v1/topics/alerts/subscription', { method: 'PUT' })

// Messages, and the sequences they make, by each kind of sender: a
// publish-only token, a token with full rights, a person (with their
// password, and signed in), and nobody (a public topic).
const sent = async (key, p) => {
  const m = await p
  out.messages[key] = m.id
  if (m.sequence_id) out.sequences[key] = m.sequence_id
  return m
}
await sent('disk', ntfy('/alerts', { body: 'Volume 2 is at 98%.', headers: { ...bearer(ownerTok.token), Title: 'Disk full', Priority: '5', Tags: 'warning,nas' } }))
await sent('nightly', ntfy('/alerts', { body: 'Backup started', headers: { ...bearer(annTok.token), 'X-Sequence-ID': 'nightly' } }))
await sent('nightly-update', ntfy('/alerts/nightly', { body: 'Backup finished', headers: bearer(annTok.token) }))
await sent('job7', ntfy('/alerts', { body: 'Job 7 running', headers: { ...bearer(annTok.token), 'X-Sequence-ID': 'job7' } }))
await ntfy('/alerts/job7/clear', { method: 'PUT', headers: bearer(annTok.token) })
await sent('job8', ntfy('/alerts', { body: 'Job 8 running', headers: { ...bearer(annTok.token), 'X-Sequence-ID': 'job8' } }))
await sent('by-hand', ntfy('/alerts', { body: 'Checked by hand', headers: { Authorization: basic('ann'), 'X-Sequence-ID': 'ann-manual' } }))
await sent('carl-job', ntfy('/alerts', { body: 'Carl job queued', headers: { ...bearer(carlTok.token), 'X-Sequence-ID': 'carl-job' } }))
// Another sender under ann's ids: erin's update and clear go to sequences
// of their own (<id>-<12 characters>), and ann's stay as they were.
await sent('erin-update', ntfy('/alerts', { body: 'Backup checked by CI', headers: { ...bearer(erinTok.token), 'X-Sequence-ID': 'nightly' } }))
const erinClear = await ntfy('/alerts/job8/clear', { method: 'PUT', headers: bearer(erinTok.token) })
if (erinClear?.sequence_id) out.sequences['erin-clear'] = erinClear.sequence_id
await sent('restore', owner('/api/v1/messages', { method: 'POST', body: { topic: 'backups', title: 'Restore', message: 'Restore test passed', priority: 3, tags: ['white_check_mark'] } }))
await sent('news', ntfy('/news', { body: 'Public note', headers: { Title: 'Hello', 'X-Sequence-ID': 'news-seq' } }))
await sent('news-update', ntfy('/news/news-seq', { body: 'Public note, corrected' }))
await sent('snapshot', ntfy('/backups', { body: 'Snapshot ok', headers: { ...bearer(ownerTok.token), Priority: '2' } }))
// Read state: one read mark, everything in news read.
const inbox = await ann('/api/v1/messages?topic=alerts')
const first = (inbox.messages ?? inbox)[0]
await ann(`/api/v1/messages/${first.id}/read`, { method: 'POST' })
const news = await ann('/api/v1/messages?topic=news')
const top = (news.messages ?? news)[0]
await ann('/api/v1/messages/read-all', { method: 'POST', body: { topic: 'news', through: top.seq } })
// A scheduled message from the publish-only token, two days out.
await sent('scheduled', ntfy('/alerts', { body: 'Later', headers: { ...bearer(ownerTok.token), Delay: '48h', Title: 'Scheduled' } }))
// A capture with a body.
await owner('/api/v1/topics/backups/capture', { method: 'POST' })
await ntfy('/backups', { body: JSON.stringify({ status: 'ok', host: 'nas' }), headers: { ...bearer(ownerTok.token), 'Content-Type': 'application/json' } })
// A test notification (a delivery without a message).
await annApp(`/api/v1/devices/${annPhone.id}/test`, { method: 'POST' })
// Files: the database keeps only their keys (0023). One from ann, kept;
// one from carl, who then goes (owner deleted:u<id>).
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==', 'base64')
const photo = await sent('photo', ntfy('/alerts', { method: 'PUT', body: png, headers: { ...bearer(annTok.token), Filename: 'rack.png' } }))
out.files['rack.png'] = photo.attachment?.url
const report = await sent('report', ntfy('/alerts', { method: 'PUT', body: Buffer.from('%PDF-1.4 fixture report\n'), headers: { ...bearer(carlTok.token), Filename: 'report.pdf' } }))
out.files['report.pdf'] = report.attachment?.url
// A deleted message: its position is kept (deleted_messages), its words
// are not (the search index forgets them, 0022).
const zebra = await sent('deleted', owner('/api/v1/messages', { method: 'POST', body: { topic: 'alerts', message: 'Temporary zebra note' } }))
await settle() // its pushes are planned first, as when a person deletes it
await owner(`/api/v1/messages/${zebra.id}`, { method: 'DELETE' })
// A topic at the top that goes.
await owner('/api/v1/topics', { method: 'POST', body: { name: 'scratch', visibility: 'private' } })
await ntfy('/scratch', { body: 'gone soon', headers: bearer(ownerTok.token) })
await settle()

// What the service worker reports: a receipt with its build for each push
// it got, and on the desk, a step of its handler that failed.
const build = (await fetch(base + '/build.json').then((r) => r.json()).catch(() => ({}))).build ?? 'fixture'
let failed = false
for (const p of pushed) {
  const token = p.payload?.notification?.data?.skirl?.receipt
  if (!token) continue
  if (p.name === 'owner-desk' && !failed) {
    failed = true
    await fetch(`${base}/api/v1/receipts/${token}/failure`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ build, step: 'show', error: 'TypeError', message: 'fixture: the notification could not be shown' }),
    })
    continue
  }
  await fetch(`${base}/api/v1/receipts/${token}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ build }) })
}
console.log('pushes decrypted:', pushed.length, 'build', build)

// A device whose session then ended: ann signs out of the laptop's browser,
// and the laptop goes with that session (DEV1), its deliveries with it.
await ann('/api/v1/auth/logout', { method: 'POST' })
const left = await annApp('/api/v1/devices')
if ((left.devices ?? left).some((d) => d.id === annLaptop.id)) throw new Error('the laptop outlived its session')
out.devices = { 'Ann phone': annPhone.id, Desk: desk.id, 'Ann laptop (gone)': annLaptop.id }

// Settings, as an admin changes them.
await owner('/api/v1/admin/settings', { method: 'PATCH', body: { defaults: { retention_days: 14, visibility: 'private', can_create_topics: false } } })
const users = await owner('/api/v1/users')
const carlRow = (users.users ?? users).find((u) => u.username === 'carl')
await owner(`/api/v1/users/${carlRow.id}`, { method: 'DELETE' })
delete out.tokens['carl-box']
await owner('/api/v1/topics/scratch', { method: 'DELETE' })
pushServer.close()

// Diagnostics' "Trust only this proxy" (web/src/setup/TrustProxy.tsx with
// narrow, trustList.ts narrowed): every entry that trusts a whole private
// network goes, and the proxy's network joins (172.18.0.5 is in Docker's
// range, so the network is what the page offers first).
{
  const st = await owner('/api/v1/setup/state')
  const list = st.settings.proxy_trusted.value
  const wide = new Set(['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', 'fc00::/7'])
  const narrowed = [...list.filter((e) => !wide.has(e)), '172.18.0.0/16']
  await owner('/api/v1/setup/proxy', { method: 'PUT', body: { enabled: true, trusted: narrowed } })
  out.trusted = (await owner('/api/v1/setup/state')).settings.proxy_trusted.value
}
writeFileSync(stateFile, JSON.stringify({ ...state, stage12: out }, null, 2))
console.log(JSON.stringify(out, null, 2))
console.log('test12 fill, stage 12 done')
