// SPDX-License-Identifier: AGPL-3.0-only

// Where a failed delivery failed, from its reason (SEC3 E3), as the server
// tells them apart (internal/push/failures.go, FailureKind): the delivery
// log says it under the reason. A device that was off, asleep or had its
// browser closed is never one: its line stays "sent".

const NO_ACCESS = 'no access to the topic'
const RESTARTED = 'server restarted'
const NETWORK = 'network error'
const REFUSED = 'push service refused: '

export function failureWhere(reason: string | undefined | null): string {
  const r = reason ?? ''
  if (r === NO_ACCESS) return 'Not a failure: the person may no longer read the topic.'
  if (r === RESTARTED) return 'Skirl was stopped for over an hour while sending it.'
  if (r === NETWORK) return 'This server could not reach the push service.'
  if (r.startsWith(REFUSED)) {
    const code = Number(r.slice(REFUSED.length))
    // 406: Microsoft's push service over its throttle limit (busy, send.go).
    if (code === 429 || code === 406 || code >= 500) return 'The push service was busy or down at every try.'
  }
  return 'The push service refused it for this device.'
}
