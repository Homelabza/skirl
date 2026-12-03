// SPDX-License-Identifier: AGPL-3.0-only

import type { Group } from '../api/types.ts'
import { seenAt } from '../lib/time.ts'

// What a row says of its repeats group (RC7). The counter goes first, as
// in the notification ("×12 Integrity checksum changed.", docs/specs/RC7.md
// and the push side's title), so a title cut short keeps it.

/** "×375" before the subject of a group's row; read out as "375 times". */
export function GroupCount({ group: g }: { group: Group }) {
  return (
    <>
      <span className="row-count" aria-hidden="true">
        ×{g.count}
      </span>{' '}
      <span className="visually-hidden">{g.count} times: </span>
    </>
  )
}

/** "First seen 14:02 · last seen 14:44", in the day the row is listed under. */
export function GroupSeen({ group: g, now }: { group: Group; now: Date }) {
  const first = seenAt(g.first, g.last, now)
  const last = seenAt(g.last, g.last, now)
  return (
    <p className="row-group">
      First seen{' '}
      <time dateTime={first.iso} title={first.full}>
        {first.label}
      </time>{' '}
      · last seen{' '}
      <time dateTime={last.iso} title={last.full}>
        {last.label}
      </time>
    </p>
  )
}

/** A search result, or a linked message, that is one of a group: "One of 375 in its group". */
export function OneOfGroup({ group: g }: { group: Group }) {
  return <p className="row-group">One of {g.count} in its group</p>
}
