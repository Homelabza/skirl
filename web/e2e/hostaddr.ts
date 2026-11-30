// SPDX-License-Identifier: AGPL-3.0-only

import { spawnSync } from 'node:child_process'

/**
 * The address a test Skirl listens on when containers must reach it as
 * host.docker.internal (proxies.ts, webhookTools.ts). On Linux that name is
 * the Docker bridge's gateway (host-gateway), so Skirl listens there: the
 * containers reach it, the machine's network does not (CI's runners may be
 * VMs on a LAN). Docker Desktop forwards to the loopback.
 */
/**
 * The DNS server of every test container (docker run --dns): a loopback
 * address where nothing answers, in the container or on this machine. So
 * a container resolves the names Docker gives it (other containers by
 * name, host.docker.internal from --add-host) and nothing else, and a
 * tool's own update check or telemetry (Traefik looks for a new version
 * at start; Caddy would ask Let's Encrypt for a name it has no
 * certificate for) fails at once instead of leaving this machine (RC1
 * review, item 12; web/e2e/offline.ts). Pulling an image is the Docker
 * daemon's, not a container's, and is not affected.
 */
export const NO_DNS = ['--dns', '127.0.0.2']

export const CONTAINER_HOST: string = (() => {
  if (process.platform !== 'linux') return '127.0.0.1'
  const r = spawnSync('docker', ['network', 'inspect', 'bridge', '--format', '{{(index .IPAM.Config 0).Gateway}}'], { encoding: 'utf8', timeout: 15_000 })
  const ip = r.status === 0 ? r.stdout.trim() : ''
  return /^\d+\.\d+\.\d+\.\d+$/.test(ip) ? ip : '127.0.0.1'
})()
