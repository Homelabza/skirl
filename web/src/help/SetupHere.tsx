// SPDX-License-Identifier: AGPL-3.0-only

import { Link } from 'react-router'
import { useTopics } from '../api/queries.ts'
import { setupLine } from '../topic/senderHelp.ts'
import { type SenderId, setupHref, topicsUsing } from '../topic/senders.ts'

/**
 * Where to do it, at the top of a sender's help page (SEC3, A3): "Set this
 * up" opens Connect a system at the sender, and "Open your setup" each
 * topic of this person's the sender already sends to, at its Send tab;
 * both have this server's address, the topic and the token filled in. On
 * GitHub the page has the same as text (its generated setup block,
 * topic/senderHelp.ts), which this stands in for.
 */
export function SetupHere({ id }: { id: SenderId }) {
  const topics = useTopics()
  const using = topicsUsing(topics.data, id)
  return (
    <aside className="setup-here" aria-label="Where to set it up">
      <div className="setup-here-actions">
        <Link className="btn btn-primary" to={`/connect?sender=${encodeURIComponent(id)}`}>
          Set this up
        </Link>
        {using.map(({ topic }) => (
          <Link key={topic.name} className="btn btn-outline" to={setupHref(topic.name, id)}>
            Open your setup <span className="mono">{topic.name}</span>
          </Link>
        ))}
      </div>
      <p className="muted small">{setupLine(id)}</p>
    </aside>
  )
}
