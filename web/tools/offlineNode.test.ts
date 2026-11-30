// SPDX-License-Identifier: AGPL-3.0-only

// RC1 review, item 12: the guard every Vitest worker and every Node process
// of an end-to-end run carries (e2e/offlineNode.mjs). What counts as this
// machine, and that a connection elsewhere is refused before it is made.

import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import type { NetworkInterfaceInfo } from 'node:os'
import { describe, expect, it } from 'vitest'
import { attempts, kernelOwn, localTo } from '../e2e/offlineNode.mjs'

const v4 = (address: string, netmask: string): NetworkInterfaceInfo => ({ address, netmask, family: 'IPv4', mac: '00:00:00:00:00:00', internal: false, cidr: null })

// A CI runner as Linux shows it: the loopback, the LAN, Docker's default
// bridge and a network a test made.
const runner = {
  lo: [{ ...v4('127.0.0.1', '255.0.0.0'), internal: true }],
  eth0: [v4('172.16.149.163', '255.255.240.0')],
  docker0: [v4('172.17.0.1', '255.255.0.0')],
  'br-5f2c9a': [v4('172.18.0.1', '255.255.0.0')],
}

describe('what is this machine', () => {
  it('is the loopback, localhost, its own addresses and its Docker bridges', () => {
    for (const host of [undefined, '', 'localhost', 'skirl.localhost', '127.0.0.1', '127.8.9.10', '::1', '[::1]', '::ffff:127.0.0.1', '172.16.149.163', '172.17.0.1', '172.17.0.5', '172.18.0.3']) {
      expect(localTo(host, runner), String(host)).toBe(true)
    }
  })
  it('is not another machine on the LAN, an address outside, or a name', () => {
    for (const host of ['172.16.149.1', '172.16.144.10', '10.0.0.1', '192.0.2.10', '8.8.8.8', '2001:db8::1', 'example.com', 'host.docker.internal', 'notify.test']) {
      expect(localTo(host, runner), host).toBe(false)
    }
  })
})

// The same runner while no container is attached to docker0: Linux gives
// it no carrier and os.networkInterfaces() leaves it out, but the kernel's
// local table still holds its address (CI, before the first container of
// the proxies, webhooks, docker and wazuh projects starts).
const noCarrier = { lo: runner.lo, eth0: runner.eth0 }
const fibTrie = `Main:
  +-- 0.0.0.0/0 3 0 5
     |-- 0.0.0.0
        /0 universe UNICAST
     +-- 172.16.144.0/20 2 0 2
        |-- 172.16.144.0
           /20 link UNICAST
        |-- 172.16.149.163
           /32 host LOCAL
     +-- 172.17.0.0/16 2 0 2
        +-- 172.17.0.0/31 1 0 0
           |-- 172.17.0.0
              /16 link UNICAST
           |-- 172.17.0.1
              /32 host LOCAL
        |-- 172.17.255.255
           /32 link BROADCAST
Local:
  +-- 0.0.0.0/0 3 0 5
     |-- 172.17.0.1
        /32 host LOCAL
     |-- 127.0.0.1
        /32 host LOCAL
`

describe('this machine without carrier on docker0', () => {
  it('reads its own addresses from the kernel, not the networks or broadcasts', () => {
    expect(kernelOwn(fibTrie).sort()).toEqual(['127.0.0.1', '172.16.149.163', '172.17.0.1'])
    expect(kernelOwn('')).toEqual([])
  })
  it('is the bridge gateway still, and nothing else that was not before', () => {
    expect(localTo('172.17.0.1', noCarrier), 'without the kernel table').toBe(false)
    expect(localTo('172.17.0.1', noCarrier, kernelOwn(fibTrie))).toBe(true)
    for (const host of ['172.17.0.0', '172.17.255.255', '172.17.0.5', '172.16.149.1', '8.8.8.8', 'example.com']) {
      expect(localTo(host, noCarrier, kernelOwn(fibTrie)), host).toBe(false)
    }
  })
})

describe('a connection', () => {
  it('to this machine is made, and one outside is refused before anything is sent and written down', async () => {
    const server = createServer((_, res) => res.end('ok'))
    await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok))
    try {
      const { port } = server.address() as AddressInfo
      expect(await (await fetch(`http://127.0.0.1:${port}/`)).text()).toBe('ok')
      expect(attempts).toEqual([])
      const outside = await fetch('https://example.com/').then(
        () => 'answered',
        (e: Error) => String((e.cause as { code?: string } | undefined)?.code),
      )
      expect(outside).toBe('ECONNREFUSED')
      // Taken out again, or this file's own check (tools/offline.setup.ts) fails it.
      expect(attempts.splice(0)).toEqual([expect.stringMatching(/^node \(pid \d+\): refused to connect to example\.com:443: outside this machine$/)])
    } finally {
      server.close()
    }
  })
})
