// SPDX-License-Identifier: AGPL-3.0-only

// The setup token of every Skirl the tests start (docs/specs/SEC2.md,
// AUTH4): the first admin is made only with it. One random value per run,
// made in playwright.config.ts and given to each server as
// SKIRL_SETUP_TOKEN. Never printed.

export const SETUP_TOKEN = process.env.SKIRL_E2E_SETUP_TOKEN ?? ''

/** The header POST /api/v1/setup/admin needs. */
export const SETUP_HEADERS = { 'X-Setup-Token': SETUP_TOKEN }

/** The environment of a Skirl the tests start: this one's, with the setup token. */
export function skirlEnv(): NodeJS.ProcessEnv {
  return { ...process.env, SKIRL_SETUP_TOKEN: SETUP_TOKEN }
}
