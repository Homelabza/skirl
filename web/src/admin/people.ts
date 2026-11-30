// SPDX-License-Identifier: AGPL-3.0-only

import type { Person } from '../api/types.ts'
import { plural, sum } from './format.ts'

/** 20 characters from a 56-letter alphabet without look-alikes: about 116 bits. */
export function generatePassword(): string {
  const chars = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789'
  const out: string[] = []
  const buf = new Uint8Array(1)
  while (out.length < 20) {
    crypto.getRandomValues(buf)
    if (buf[0] < 224) out.push(chars[buf[0] % 56]) // 224 = 4 × 56: no bias
  }
  return out.join('')
}

/** The active admins: the last one cannot be demoted, disabled or deleted. */
export const activeAdmins = (people: Person[]) => people.filter((p) => p.role === 'admin' && !p.disabled).length

/**
 * What deleting a person removes and what stays, for the confirmation
 * (docs/help/people.md#deleting-a-person): everything the database removes
 * with them, and that their files stay with their messages.
 */
export function deleteSummary(p: Person): { goes: string; stays: string } {
  return {
    goes:
      `Goes: the account and its sign-ins, ${plural(p.tokens, 'token', 'tokens')}, ${plural(sum(p.devices), 'device', 'devices')} with their lines in the delivery log, ` +
      'their subscriptions, what they have read, their quiet hours and their access to topics.',
    stays: 'Stays: the messages they sent and their files, until those expire as usual, the topics they made and the templates they changed.',
  }
}
