// SPDX-License-Identifier: AGPL-3.0-only

// Loaded first into every Node process of an end-to-end run (NODE_OPTIONS,
// offline.ts) and into every Vitest worker (tools/offline.setup.ts): a
// connection to anything but this machine is refused before its socket is
// opened, and written down (RC1 review, item 12). This machine is the
// loopback, localhost, the addresses of its own interfaces (the Docker
// bridge's gateway, where some tests' Skirl listens for containers), and
// the networks of this machine's Docker bridges (docker0, br-…), whose
// containers Linux routes to here (the docker project reaches its
// docker:dind by its address). On Linux its own addresses are also the
// kernel's local table's (/proc/net/fib_trie): os.networkInterfaces()
// leaves out an interface without carrier, and docker0 has none while no
// container is attached, which is when a test waits for its Skirl on the
// bridge's gateway. Another machine on the same LAN is outside.
// A Unix socket is local. Every TCP connection Node makes, http, https,
// fetch, WebSocket and net alike, goes through net.Socket's connect, which
// is where this sits; a name is judged as given, before it is looked up.
// It is put in once per process, however often it is loaded.

import { appendFileSync, readFileSync } from 'node:fs'
import net from 'node:net'
import { networkInterfaces } from 'node:os'

const state = (globalThis[Symbol.for('skirl.offline')] ??= { attempts: [], patched: false })

/** The attempts this process made so far (Vitest's check reads and clears it). */
export const attempts = state.attempts

const ipv4 = (s) => s.split('.').reduce((v, o) => ((v << 8) | Number(o)) >>> 0, 0)

/**
 * The IPv4 addresses the kernel's local table holds as this machine's own
 * (/proc/net/fib_trie: an address line, then its "/32 host LOCAL"), each
 * once, whatever the state of its interface.
 */
export function kernelOwn(fibTrie) {
  const own = new Set()
  let last
  for (const line of fibTrie.split('\n')) {
    const m = /^[\s|]*[|+]-- (\d+\.\d+\.\d+\.\d+)\b/.exec(line)
    if (m) last = m[1]
    else if (last && /^\s*\/32 host LOCAL\b/.test(line)) own.add(last)
  }
  return [...own]
}

function readOwn() {
  if (process.platform !== 'linux') return []
  try {
    return kernelOwn(readFileSync('/proc/net/fib_trie', 'utf8'))
  } catch {
    return []
  }
}

/** Whether host is this machine, judged by these interfaces (os.networkInterfaces()) and the kernel's own addresses. */
export function localTo(host, interfaces, own = []) {
  const h = String(host ?? 'localhost')
    .replace(/^\[|\]$/g, '')
    .toLowerCase()
  if (h === '' || h === 'localhost' || h.endsWith('.localhost')) return true
  const v4 = net.isIPv4(h)
  if (v4 && h.startsWith('127.')) return true
  if (!v4 && !net.isIPv6(h)) return false // any other name
  if (!v4 && (h === '::1' || /^::ffff:127\./.test(h))) return true
  if (v4 && own.includes(h)) return true
  for (const [name, addrs] of Object.entries(interfaces)) {
    for (const a of addrs ?? []) {
      if (a.address.toLowerCase() === h) return true
      const bridge = name === 'docker0' || name.startsWith('br-')
      if (bridge && v4 && net.isIPv4(a.address) && (ipv4(h) & ipv4(a.netmask)) === (ipv4(a.address) & ipv4(a.netmask))) return true
    }
  }
  return false
}

let known = networkInterfaces()
let own = readOwn()

/** Whether host is this machine; a Docker network made since is looked for once more. */
export function local(host) {
  if (localTo(host, known, own)) return true
  known = networkInterfaces()
  own = readOwn()
  return localTo(host, known, own)
}

function note(line) {
  state.attempts.push(line)
  const path = process.env.SKIRL_TEST_OFFLINE
  if (path) appendFileSync(path, `${new Date().toISOString()} ${line}\n`)
}

if (!state.patched) {
  state.patched = true
  const connect = net.Socket.prototype.connect
  net.Socket.prototype.connect = function (...args) {
    // As net's own normalizeArgs reads them: [options], [port, host] or [path].
    const a = Array.isArray(args[0]) ? args[0] : args
    let host
    let port
    let path
    if (a[0] !== null && typeof a[0] === 'object') ({ host, port, path } = a[0])
    else if (typeof a[0] === 'number' || /^\d+$/.test(String(a[0]))) [port, host] = [a[0], typeof a[1] === 'string' ? a[1] : undefined]
    else path = a[0]
    if (path === undefined && !local(host)) {
      note(`node (pid ${process.pid}): refused to connect to ${host}:${port}: outside this machine`)
      const err = Object.assign(new Error(`refused to connect to ${host}:${port}: the tests contact nothing outside this machine`), { code: 'ECONNREFUSED' })
      process.nextTick(() => this.destroy(err))
      return this
    }
    return connect.apply(this, args)
  }
}
