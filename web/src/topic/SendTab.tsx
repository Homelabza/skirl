// SPDX-License-Identifier: AGPL-3.0-only

import { LearnMore } from '../components/LearnMore.tsx'
import { Link, useSearchParams } from 'react-router'
import { useCompose } from '../api/queries.ts'
import type { Topic } from '../api/types.ts'
import { SenderSetup } from './SenderSetup.tsx'
import { isSender, type SenderId, sendersOf } from './senders.ts'
import { SNIPPETS } from './snippets.ts'
import { reachText } from './topicLib.ts'
import { WEBHOOKS } from './webhookSnippets.ts'
import { ErrorText } from '../components/ErrorText.tsx'

/**
 * "Send to this topic" (docs/specs/M6a.md, section 3; the webhooks,
 * docs/specs/M6c.md, section 4). The sender shown is in the address
 * (?sender=, read by TopicPage: asked), where a sender's help page sends
 * "Open your setup"; without it, the sender that sent here last, else
 * curl (SEC3, A3).
 */
export function SendTab({ topic, username, admin, asked }: { topic: Topic; username: string; admin: boolean; asked: string | null }) {
  const [, setParams] = useSearchParams()
  const pick: SenderId = isSender(asked) ? asked : (sendersOf(topic)[0]?.id ?? 'curl')
  const setPick = (id: SenderId) =>
    setParams(
      (p) => {
        p.set('sender', id)
        return p
      },
      { replace: true },
    )
  return (
    <section className="send" aria-labelledby="send-h">
      <div className="send-intro">
        <h2 className="send-title" id="send-h">
          Pick what's sending
        </h2>
        <p className="muted">
          Anything that can send to ntfy can send here. Each one below has been run against Skirl. Something else?{' '}
          <Link to={`/connect?topic=${encodeURIComponent(topic.name)}`}>Connect a system</Link> walks you through it.{' '}
          <LearnMore page="connecting" heading="when-yours-is-not-listed" />
        </p>
      </div>
      <div className="send-picker" role="group" aria-label="Sender">
        {SNIPPETS.map((s) => (
          <button key={s.id} type="button" className="chip" aria-pressed={s.id === pick} onClick={() => setPick(s.id)}>
            {s.label}
          </button>
        ))}
      </div>
      <div className="send-picker" role="group" aria-label="Webhook sender">
        <span className="send-picker-label muted small">Webhooks</span>
        {WEBHOOKS.map((s) => (
          <button key={s.id} type="button" className="chip" aria-pressed={s.id === pick} onClick={() => setPick(s.id)}>
            {s.label}
          </button>
        ))}
      </div>
      <SenderSetup topic={topic} pick={pick} username={username} admin={admin} />
      <TestMessage topic={topic} />
    </section>
  )
}

function TestMessage({ topic }: { topic: Topic }) {
  const compose = useCompose()
  const reach = reachText(topic.devices, topic.notified)
  return (
    <div className="send-test">
      <button
        type="button"
        className="btn btn-primary btn-large"
        disabled={compose.isPending}
        onClick={() => compose.mutate({ topic: topic.name, title: 'Test message', message: 'Sent from "Send to this topic".' })}
      >
        {compose.isPending ? 'Sending…' : 'Send a test message'}
      </button>
      <span className="muted small" role="status">
        {compose.isError ? <span className="form-error"><ErrorText error={compose.error} /></span> : compose.isSuccess ? `Sent. ${reach}` : reach}
      </span>
    </div>
  )
}
