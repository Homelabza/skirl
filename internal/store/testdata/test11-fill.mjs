// SPDX-License-Identifier: AGPL-3.0-only

// How testdata/test11.db was made (docs/specs/SEC2.md, acceptance: an
// upgrade from 1.0.0-test.11 with real data loses nothing), kept so it can
// be made again. Derived from test8-fill.mjs. Build skirl 1.0.0-test.11
// (a private test build, older than this repository's history: its
// source is not in it) with -tags e2epush and serve it on a fresh data dir
// (SKIRL_E2E_PUSH_HOST=127.0.0.1:<push port>, --base-url <base>):
//
//   node test11-fill.mjs 11 <base> <push port>
//
// then stop it (the WAL is checkpointed), copy skirl.db here, and replace
// the two push.vapid_* settings with FIXTURE-NOT-A-KEY. Every password is
// the fake one below; the push service is a local stand-in answering 201.
// Last, it turns proxy mode on the way test.11's "Trust this proxy" did:
// the old default list (every private network) plus the proxy it saw.
import { createECDH, randomBytes } from 'node:crypto'
import http from 'node:http'

const [stage, base, pushPort] = process.argv.slice(2)
const ORIGIN = base
const PW = 'fixture-password-not-real-1'

function jar() {
  let cookie = ''
  return async (path, { method = 'GET', body, headers = {}, raw } = {}) => {
    const h = { Origin: ORIGIN, ...headers }
    if (cookie) h.Cookie = cookie
    if (body !== undefined && !raw) h['Content-Type'] = 'application/json'
    const res = await fetch(base + path, { method, headers: h, body: raw ?? (body === undefined ? undefined : JSON.stringify(body)) })
    const sc = res.headers.getSetCookie?.() ?? []
    if (sc.length) cookie = sc.map((c) => c.split(';')[0]).join('; ')
    const text = await res.text()
    let json
    try { json = JSON.parse(text) } catch { json = text }
    if (res.status >= 400) throw new Error(`${method} ${path}: ${res.status} ${text}`)
    return json
  }
}

async function signIn(username, password = PW) {
  const c = jar()
  await c('/api/v1/auth/login', { method: 'POST', body: { username, password } })
  return c
}

function sub(name) {
  const ecdh = createECDH('prime256v1')
  ecdh.generateKeys()
  return {
    endpoint: `http://127.0.0.1:${pushPort}/push/${name}`,
    keys: { p256dh: ecdh.getPublicKey().toString('base64url'), auth: randomBytes(16).toString('base64url') },
  }
}

const basic = (u, p = PW) => 'Basic ' + Buffer.from(`${u}:${p}`).toString('base64')

async function ntfy(path, { method = 'POST', body = '', headers = {} } = {}) {
  const res = await fetch(base + path, { method, headers, body })
  const t = await res.text()
  if (res.status >= 400) throw new Error(`${method} ${path}: ${res.status} ${t}`)
  return t ? JSON.parse(t) : null
}


// 1.0.0-test.11 has no setup token: the first admin is open.
{
  const anon = jar()
  await anon('/api/v1/setup/admin', { method: 'POST', body: { username: 'owner', password: PW } })
  const o = await signIn('owner')
  await o('/api/v1/setup/complete', { method: 'POST', body: {} }).catch((e) => console.log('complete:', e.message))
  await o('/api/v1/admin/templates/deploys', { method: 'PUT', body: { title: '{{ .app }} {{ .status }}', message: '{{ .commit }} by {{ .who }}' } })
}
// Stage 8 of test8-fill.mjs.
const pushServer = http.createServer((req, res) => {
  req.resume()
  req.on('end', () => {
    res.writeHead(201)
    res.end()
  })
})
await new Promise((r) => pushServer.listen(Number(pushPort), '127.0.0.1', r))

const owner = await signIn('owner')
for (const [username, extra] of [
  ['ann', { display_name: 'Ann Example' }],
  ['bob', {}],
  ['carl', {}],
]) {
  await owner('/api/v1/users', { method: 'POST', body: { username, password: PW, can_create_topics: true, ...extra } })
}
await owner('/api/v1/topics', { method: 'POST', body: { name: 'alerts', visibility: 'private' } })
await owner('/api/v1/topics', { method: 'POST', body: { name: 'news', visibility: 'public' } })
await owner('/api/v1/topics', { method: 'POST', body: { name: 'backups', visibility: 'private' } })
await owner('/api/v1/topics/alerts/access/ann', { method: 'PUT', body: { can_read: true, can_publish: true } })
await owner('/api/v1/topics/alerts/access/bob', { method: 'PUT', body: { can_read: true, can_publish: false } })
await owner('/api/v1/topics/alerts/access/carl', { method: 'PUT', body: { can_read: true, can_publish: true } })
await owner('/api/v1/topics/backups/access/ann', { method: 'PUT', body: { can_read: true, can_publish: true } })

const ownerTok = await owner('/api/v1/tokens', { method: 'POST', body: { name: 'scripts', topic: '', can_read: false, can_publish: true } })
const ann = await signIn('ann')
const annTok = await ann('/api/v1/tokens', { method: 'POST', body: { name: 'nas', topic: 'alerts', can_read: true, can_publish: true } })
const carl = await signIn('carl')
const carlTok = await carl('/api/v1/tokens', { method: 'POST', body: { name: 'carl-box', topic: '', can_read: true, can_publish: true } })

// Devices, browser reports, subscriptions, mutes, quiet hours.
const annDev = await ann('/api/v1/devices', { method: 'POST', body: { ...sub('ann-phone'), label: 'Ann phone', platform: 'Safari on iOS', installed: true } })
await owner('/api/v1/devices', { method: 'POST', body: { ...sub('owner-desk'), label: 'Desk', platform: 'Chrome on macOS', installed: false } })
await ann('/api/v1/clients/seen', { method: 'POST', body: { platform: 'Safari on iOS', installed: true, push: 'on' } }).catch((e) => console.log('seen:', e.message))
await ann('/api/v1/topics/alerts/subscription', { method: 'PUT' })
await ann('/api/v1/topics/news/subscription', { method: 'PUT' })
await ann('/api/v1/topics/backups/subscription', { method: 'PUT' })
await ann('/api/v1/topics/news/subscription', { method: 'PATCH', body: { muted_until: 253402300799 } }).catch((e) => console.log('mute:', e.message))
await ann('/api/v1/topics/backups/subscription', { method: 'PATCH', body: { min_priority: 4 } }).catch((e) => console.log('minprio:', e.message))
await ann('/api/v1/push/quiet-hours', { method: 'PUT', body: { enabled: true, from: '22:00', to: '07:00', days: [0, 1, 2, 3, 4, 5, 6], timezone: 'Europe/London', min_priority: 5 } }).catch((e) => console.log('quiet:', e.message))
await owner('/api/v1/topics/alerts/subscription', { method: 'PUT' })

// Messages: plain, with tags and priority, a sequence and its update, a clear.
const bearer = (t) => ({ Authorization: `Bearer ${t}` })
await ntfy('/alerts', { body: 'Volume 2 is at 98%.', headers: { ...bearer(ownerTok.token), Title: 'Disk full', Priority: '5', Tags: 'warning,nas' } })
await ntfy('/alerts', { body: 'Backup started', headers: { ...bearer(annTok.token), 'X-Sequence-ID': 'nightly' } })
await ntfy('/alerts/nightly', { body: 'Backup finished', headers: bearer(annTok.token) })
await ntfy('/alerts', { body: 'Job 7 running', headers: { ...bearer(annTok.token), 'X-Sequence-ID': 'job7' } })
await ntfy('/alerts/job7/clear', { method: 'PUT', headers: bearer(annTok.token) })
await ntfy('/news', { body: 'Public note', headers: { Title: 'Hello' } })
await ntfy('/backups', { body: 'Snapshot ok', headers: { ...bearer(ownerTok.token), Priority: '2' } })
// Read state: one read mark, everything in news read.
const inbox = await ann('/api/v1/messages?topic=alerts')
const first = (inbox.messages ?? inbox)[0]
if (first?.id) await ann(`/api/v1/messages/${first.id}/read`, { method: 'POST' })
const news = await ann('/api/v1/messages?topic=news')
const top = (news.messages ?? news)[0]
await ann('/api/v1/messages/read-all', { method: 'POST', body: { topic: 'news', through: top.seq } })
// A scheduled message, an hour out.
await ntfy('/alerts', { body: 'Later', headers: { ...bearer(ownerTok.token), Delay: '1h', Title: 'Scheduled' } })
// A capture with a body.
await owner('/api/v1/topics/backups/capture', { method: 'POST' })
await ntfy('/backups', { body: JSON.stringify({ status: 'ok', host: 'nas' }), headers: { ...bearer(ownerTok.token), 'Content-Type': 'application/json' } })
// A test notification (a delivery without a message).
await ann(`/api/v1/devices/${annDev.id}/test`, { method: 'POST' }).catch((e) => console.log('test push:', e.message))
// A file from carl, then carl goes (owner deleted:u<id>), and a topic at the top goes.
await ntfy('/alerts', { method: 'PUT', body: Buffer.from('%PDF-1.4 fixture report\n'), headers: { ...bearer(carlTok.token), Filename: 'report.pdf' } })
await owner('/api/v1/topics', { method: 'POST', body: { name: 'scratch', visibility: 'private' } })
await ntfy('/scratch', { body: 'gone soon', headers: bearer(ownerTok.token) })
// Settings, as an admin changes them.
await owner('/api/v1/admin/settings', { method: 'PATCH', body: { defaults: { retention_days: 14, visibility: 'private', can_create_topics: false } } })
await new Promise((r) => setTimeout(r, 1500)) // the pushes go out
const users = await owner('/api/v1/users')
const carlRow = (users.users ?? users).find((u) => u.username === 'carl')
await owner(`/api/v1/users/${carlRow.id}`, { method: 'DELETE' })
await owner('/api/v1/topics/scratch', { method: 'DELETE' })
pushServer.close()


// Proxy mode as the test.11 wizard's "Trust this proxy" stored it: the old
// default list (every private network) plus the proxy it saw.
{
  const o = await signIn('owner')
  await o('/api/v1/setup/proxy', { method: 'PUT', body: { enabled: true, trusted: ['127.0.0.0/8', '::1/128', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', 'fc00::/7', '172.18.0.5'] } }).catch((e) => console.log('proxy:', e.message))
}
console.log('test11 fill done')
