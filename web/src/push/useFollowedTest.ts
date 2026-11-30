// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect } from 'react'
import { useDelivery } from '../api/push.ts'
import { latest, type TestFact, testSettled } from './selfTest.ts'

/** Calls tick with the time every second while on. */
export function useEverySecond(on: boolean, tick: (now: number) => void) {
  useEffect(() => {
    if (!on) return
    const t = setInterval(() => tick(Date.now()), 1000)
    return () => clearInterval(t)
  }, [on, tick])
}

/**
 * A test followed until it is received and its error report, if any, has
 * had time to come (push/selfTest.ts): the newest row the page has seen.
 */
export function useFollowedTest(t: TestFact | undefined): TestFact | undefined {
  const sent = t?.state === 'sent' ? t : undefined
  const followed = useDelivery(sent?.delivery.id ?? 0, (d) => !!sent && !testSettled({ ...sent, delivery: latest(sent.delivery, d) }, Date.now()))
  if (!sent) return t
  return { ...sent, delivery: latest(sent.delivery, followed.data) }
}
