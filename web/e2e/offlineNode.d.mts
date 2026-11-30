// SPDX-License-Identifier: AGPL-3.0-only

// The types of offlineNode.mjs.

import type { NetworkInterfaceInfo } from 'node:os'

/** The attempts this process made so far to contact anything outside this machine. */
export const attempts: string[]

/** The IPv4 addresses the kernel's local table (/proc/net/fib_trie) holds as this machine's own, whatever the state of their interface. */
export function kernelOwn(fibTrie: string): string[]

/** Whether host is this machine, judged by these interfaces (os.networkInterfaces()) and the kernel's own addresses. */
export function localTo(host: string | undefined, interfaces: NodeJS.Dict<NetworkInterfaceInfo[]>, own?: string[]): boolean

/** Whether host is this machine: the loopback, localhost, its own interfaces' addresses, or a Docker bridge's network. */
export function local(host: string | undefined): boolean
