// SPDX-License-Identifier: AGPL-3.0-only

import type { Locked } from '../api/types.ts'

/**
 * Where settings fixed at start were given, in words: the flag when they
 * came from a flag, the environment variable when they came from the
 * environment (docs/specs/T1a.md, section 4). The server says which
 * (Locked.by); without it, both are named.
 */
export function fixedAt(...settings: Locked<unknown>[]): string {
  const by = [...new Set(settings.filter((s) => s.locked).map((s) => s.by ?? ''))]
  const env = by.filter((b) => b.startsWith('SKIRL_'))
  const flags = by.filter((b) => b.startsWith('--'))
  if (env.length === 0 && flags.length === 0) {
    return "Set when Skirl was started, with a command-line flag or an environment variable; change it there and restart Skirl."
  }
  const where = [
    env.length > 0 ? `with ${env.join(' and ')} in Skirl's environment (a .env file, or the container's or service's settings)` : '',
    flags.length > 0 ? `on the command line (${flags.join(', ')})` : '',
  ].filter(Boolean)
  return `Set ${where.join(' and ')}; change it there and restart Skirl.`
}
