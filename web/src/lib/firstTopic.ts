// SPDX-License-Identifier: AGPL-3.0-only

import type { Topic, User } from '../api/types.ts'

/**
 * What the inbox's "No topics yet" offers someone who subscribes to no
 * topic (the RC1 review, item 5: a member was shown a curl to a private
 * topic of someone else's):
 * - topic: one they may send to and read, to send the example to;
 * - new: none, but they may make topics, so the form there makes one. An
 *   admin sees every topic, so the example names one that is free; a member
 *   cannot see others' private topics, so any name might be taken, and
 *   there is no example until the form has made the topic;
 * - ask: none, and they may not make topics: an admin gives them one.
 */
export type FirstSend = { kind: 'topic'; topic: string } | { kind: 'new'; topic: string | null } | { kind: 'ask' }

/** The name the example suggests for a first topic, and its numbered forms when taken. */
const SUGGEST = 'backups'

export function firstSend(user: Pick<User, 'role' | 'can_create_topics'>, topics: Topic[]): FirstSend {
  const admin = user.role === 'admin'
  // The example sends with this person's password: an admin's is refused at
  // a topic a member runs until the admin chooses it (40375), so not there.
  const usable = topics.filter((t) => t.can_publish && t.can_read && !(admin && t.run_by))
  if (usable.length > 0) return { kind: 'topic', topic: usable[0].name }
  if (!admin && !user.can_create_topics) return { kind: 'ask' }
  if (!admin) return { kind: 'new', topic: null }
  return { kind: 'new', topic: freeName(topics) }
}

/**
 * A name no topic has, to suggest for a new one: only an admin sees every
 * topic, so only to an admin, and only once the list is in.
 */
export function freeName(topics: Pick<Topic, 'name'>[]): string {
  const taken = new Set(topics.map((t) => t.name.toLowerCase()))
  if (!taken.has(SUGGEST)) return SUGGEST
  for (let i = 2; ; i++) if (!taken.has(`${SUGGEST}-${i}`)) return `${SUGGEST}-${i}`
}

/** The message the example sends: words that fit any topic. */
export const FIRST_MESSAGE = 'Hello from curl'
