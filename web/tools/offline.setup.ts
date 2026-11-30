// SPDX-License-Identifier: AGPL-3.0-only

// No unit test contacts anything outside this machine (RC1 review, item
// 12): every Vitest worker refuses such a connection before its socket is
// opened (e2e/offlineNode.mjs), and a test file that tried fails here,
// even one that caught the refusal. Programs a test starts (sh, curl,
// python3) are not Node and not watched: they are pointed at 127.0.0.1.

import { afterAll } from 'vitest'
import { attempts } from '../e2e/offlineNode.mjs'

afterAll(() => {
  if (attempts.length === 0) return
  const tried = attempts.splice(0)
  throw new Error(`a test tried to contact something outside this machine; no test may (e2e/offlineNode.mjs):\n${tried.join('\n')}`)
})
