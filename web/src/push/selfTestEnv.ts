// SPDX-License-Identifier: AGPL-3.0-only

// What "Check this device" asks of this browser and the server
// (push/selfTestRun.ts).

import { api } from '../api/client.ts'
import { pushKey } from '../api/push.ts'
import type { Delivery, Device } from '../api/types.ts'
import { browserEnv, currentSubscription, sha256Hex } from './client.ts'
import { ASK_MS } from './selfTest.ts'
import type { SelfTestEnv } from './selfTestRun.ts'
import { platformOf, unblockSteps } from './state.ts'
import { runningBuild, updateNow } from './worker.ts'

export function browserSelfTestEnv(): SelfTestEnv {
  return {
    permission: () => {
      const env = browserEnv()
      return {
        state: env.pushSupported && env.secure ? env.permission : 'unsupported',
        unblock: unblockSteps(platformOf(navigator.userAgent, navigator.maxTouchPoints), env.standalone),
      }
    },
    subscription: async () => {
      const sub = await currentSubscription()
      return sub ? { endpoint: sub.endpoint, key: sub.options.applicationServerKey } : null
    },
    pushKey,
    devices: () => api<Device[]>('/devices'),
    sha256: sha256Hex,
    workerBuild: () => runningBuild(ASK_MS),
    update: () => updateNow(),
    sendTest: (id) => api<Delivery>(`/devices/${id}/test`, { method: 'POST' }),
    now: () => Date.now(),
  }
}
