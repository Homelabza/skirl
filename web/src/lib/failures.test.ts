// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { failureWhere } from './failures.ts'

describe('SEC3 E3: where a delivery failed', () => {
  it('tells the kinds apart as the server does', () => {
    expect(failureWhere('push service refused: 410')).toBe('The push service refused it for this device.')
    expect(failureWhere('made with a push key this server no longer has')).toBe('The push service refused it for this device.')
    expect(failureWhere('push service refused: 429')).toBe('The push service was busy or down at every try.')
    expect(failureWhere('push service refused: 503')).toBe('The push service was busy or down at every try.')
    // RC1 review, item 11: Microsoft's throttle (internal/push/send.go, busy).
    expect(failureWhere('push service refused: 406')).toBe('The push service was busy or down at every try.')
    expect(failureWhere('network error')).toBe('This server could not reach the push service.')
    expect(failureWhere('server restarted')).toBe('Skirl was stopped for over an hour while sending it.')
    expect(failureWhere('no access to the topic')).toBe('Not a failure: the person may no longer read the topic.')
  })
})
