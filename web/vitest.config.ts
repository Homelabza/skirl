// SPDX-License-Identifier: AGPL-3.0-only

import { defineConfig } from 'vitest/config'

// Unit tests: pure functions and static rendering, so plain Node is enough
// (no DOM emulation). End-to-end tests are Playwright's (e2e/).
export default defineConfig({
  test: {
    environment: 'node',
    // tools/: tests that read the repository's files (Node types).
    include: ['src/**/*.test.{ts,tsx}', 'tools/**/*.test.ts'],
    // Nothing outside this machine: a test file that tries fails (RC1 review, item 12).
    setupFiles: ['tools/offline.setup.ts'],
  },
})
