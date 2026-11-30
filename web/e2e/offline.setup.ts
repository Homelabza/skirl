// SPDX-License-Identifier: AGPL-3.0-only

// The global setup and teardown of every end-to-end run (offline.ts): the
// browsers' sink runs for the whole run, and the run fails if anything
// tried to contact the outside.

import { rmSync } from 'node:fs'
import { outsideAttempts, outsideLog, startSink } from './offline.ts'

export default async function globalSetup() {
  const stop = await startSink()
  return async () => {
    await stop()
    const tried = outsideAttempts()
    if (tried.length === 0) {
      rmSync(outsideLog(), { force: true })
      return
    }
    throw new Error(
      `${tried.length} attempt${tried.length === 1 ? '' : 's'} to contact something outside this machine; no test may (web/e2e/offline.ts). ` +
        `The record is ${outsideLog()}:\n${tried.join('\n')}`,
    )
  }
}
