// SPDX-License-Identifier: AGPL-3.0-only

// "Connect a system" (docs/specs/T1a.md, section 5): one guided path from
// "I have a thing that should notify me" to "its first message arrived".
// The steps live in the URL (?sender=, ?topic=), so a link can start at
// any of them and "Connect another" is /connect.

import { type FormEvent, useEffect, useId, useState } from 'react'
import { Link, useOutletContext, useSearchParams } from 'react-router'
import { useCreateTopic } from '../api/manage.ts'
import { useMessages, useSetupState, useSubscription, useTopic, useTopics } from '../api/queries.ts'
import type { Message, Topic, User } from '../api/types.ts'
import { CodeBox } from '../components/CodeBox.tsx'
import { Field } from '../components/Field.tsx'
import { LearnMore } from '../components/LearnMore.tsx'
import { useTitle } from '../lib/title.ts'
import { SenderSetup } from '../topic/SenderSetup.tsx'
import { GROUPS, isSender, type Sender, SENDERS, searchSenders } from '../topic/senders.ts'
import '../styles/connect.css'
import { ErrorText } from '../components/ErrorText.tsx'

const STEPS = ['What is sending?', 'Where should it go?', 'Set it up', 'Waiting for the first message'] as const

/** How long to wait for the first message before saying what usually went wrong. */
export const WAIT_MS = 120_000

/** Names a topic may have (docs/SPEC.md, section 6; reserved ones are refused by the server). */
const TOPIC_NAME = /^[-_A-Za-z0-9]{1,64}$/

export function Connect() {
  const user = useOutletContext<User>()
  const [params, setParams] = useSearchParams()
  const senderId = params.get('sender')
  const sender = isSender(senderId) ? SENDERS.find((s) => s.id === senderId) : undefined
  const topic = params.get('topic') ?? ''
  const step = !sender ? 1 : !topic ? 2 : 3
  useTitle('Connect a system')
  const go = (next: Record<string, string>) => setParams({ ...Object.fromEntries(params), ...next })

  return (
    <>
      <header className="page-header">
        <div className="page-heading">
          <h1 className="page-title">Connect a system</h1>
          <p className="page-sub">From the thing that should notify you to its first message here.</p>
        </div>
      </header>
      {/* The body starts where the title does (docs/specs/T1a-ui.md, section 4). */}
      <div className="connect">
        <ol className="connect-progress" aria-label="Steps">
          {STEPS.map((label, i) => (
            <li key={label} aria-current={i + 1 === step || (step === 3 && i === 3) ? 'step' : undefined} className={i + 1 < step ? 'is-done' : undefined}>
              <span className="connect-progress-n mono">{i + 1}</span>
              <span>{label}</span>
            </li>
          ))}
        </ol>
        {step === 1 && <PickSender onPick={(s) => go({ sender: s.id })} />}
        {step === 2 && sender && <PickTopic sender={sender} user={user} onPick={(name) => go({ topic: name })} onBack={() => setParams({})} />}
        {step === 3 && sender && <SetUp key={`${sender.id}/${topic}`} sender={sender} topicName={topic} user={user} />}
      </div>
    </>
  )
}

/** Step 1: a searchable grid of every sender, grouped. */
function PickSender({ onPick }: { onPick: (s: Sender) => void }) {
  const [query, setQuery] = useState('')
  const found = searchSenders(query)
  return (
    <section className="connect-step" aria-labelledby="connect-1">
      <h2 className="section-title" id="connect-1">
        What is sending?
      </h2>
      <Field label="Search" hint="By name or by what it sends: Grafana, backups, pull requests.">
        {(p) => <input {...p} className="input connect-search" type="search" value={query} onChange={(e) => setQuery(e.target.value)} autoComplete="off" />}
      </Field>
      {found.length === 0 && (
        <p className="empty">
          Nothing by that name. Most tools that send notifications speak ntfy: pick <strong>curl</strong> to see the address and token, or{' '}
          <strong>Any webhook</strong> for a tool that posts JSON. <LearnMore page="connecting" heading="when-yours-is-not-listed" />
        </p>
      )}
      {GROUPS.map((g) => {
        const tiles = found.filter((s) => s.group === g.id)
        if (tiles.length === 0) return null
        return (
          <section key={g.id} className="connect-group" aria-labelledby={`group-${g.id}`}>
            <h3 className="connect-group-title" id={`group-${g.id}`}>
              {g.label}
            </h3>
            <ul className="connect-tiles">
              {tiles.map((s) => (
                <li key={s.id}>
                  <button type="button" className="connect-tile" onClick={() => onPick(s)}>
                    <span className="connect-tile-name">{s.label}</span>
                    <span className="connect-tile-gets">{s.gets}</span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
      <p className="connect-missing muted">
        Is yours missing? It probably works with{' '}
        <button type="button" className="link-button" onClick={() => onPick(ANY_WEBHOOK)}>
          Any webhook
        </button>
        , which reads any JSON as a message. For a built-in template made for it,{' '}
        <a href={TEMPLATE_REQUEST} target="_blank" rel="noreferrer">
          open an issue on GitHub
        </a>{' '}
        with a sample of what it sends, secrets removed, or mail it to <a href="mailto:support@skirl.app">support@skirl.app</a>.
      </p>
    </section>
  )
}

// docs/specs/T1b.md, section 4: the issue form is .github/ISSUE_TEMPLATE/template-request.yml.
const TEMPLATE_REQUEST = 'https://github.com/homelabza/skirl/issues/new?template=template-request.yml'
const ANY_WEBHOOK = SENDERS.find((s) => s.id === 'webhook') as Sender

/**
 * Step 2: an existing topic, or a new one named after the sender. A name
 * is called new only once the list of topics is in, and only while no
 * topic of the list has it (names are the same whatever their case): the
 * suggestion waits for the list and follows it until the person types, and
 * a name typed, or one the list gains later, that is a topic says so (the
 * owner's last pass of RC1, item 1).
 */
function PickTopic({ sender, user, onPick, onBack }: { sender: Sender; user: User; onPick: (name: string) => void; onBack: () => void }) {
  const topics = useTopics()
  const create = useCreateTopic()
  const canCreate = user.can_create_topics || user.role === 'admin'
  const list = topics.data
  // Topics this person can both send to and read: the first message must show here.
  const usable = (list ?? []).filter((t) => t.can_publish && t.can_read)
  const taken = new Set((list ?? []).map((t) => t.name.toLowerCase()))
  const [mode, setMode] = useState<'new' | 'existing'>(canCreate ? 'new' : 'existing')
  // What the person typed; null until then, so the suggestion is the list's.
  const [typed, setTyped] = useState<string | null>(null)
  const name = typed ?? (list ? freeName(sender.suggest, taken) : '')
  // Once made, the list has it: that is no reason to say it exists.
  const exists = create.isPending || create.isSuccess ? undefined : list?.find((t) => t.name.toLowerCase() === name.toLowerCase())
  const [existing, setExisting] = useState('')
  const pick = existing || usable[0]?.name || ''
  const sub = useSubscription(pick)
  const radio = useId()
  const valid = TOPIC_NAME.test(name) && !exists

  const chooseExisting = (t: Topic) => {
    setExisting(t.name)
    setMode('existing')
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (mode === 'new') {
      if (!valid) return
      create.mutate({ name }, { onSuccess: (t) => onPick(t.name) })
      return
    }
    if (!pick) return
    const t = usable.find((u) => u.name === pick)
    // Its first message shows here only if it is in this person's inbox.
    if (t && !t.subscribed) sub.mutate(true, { onSuccess: () => onPick(pick) })
    else onPick(pick)
  }
  const failed = create.error ?? sub.error
  return (
    <section className="connect-step" aria-labelledby="connect-2">
      <h2 className="section-title" id="connect-2">
        Where should {sender.label} send?
      </h2>
      <p className="muted">
        A topic is a named list of messages: everything sent to it lands in the same place, and everyone who subscribes gets its notifications.
      </p>
      {!list ? (
        topics.isError ? (
          <>
            <p className="form-error" role="alert">
              <ErrorText error={topics.error} />
            </p>
            <div className="connect-actions">
              <button type="button" className="btn btn-ghost" onClick={onBack}>
                Back
              </button>
              <button type="button" className="btn btn-outline" onClick={() => void topics.refetch()}>
                Try again
              </button>
            </div>
          </>
        ) : (
          <p className="muted">Loading…</p>
        )
      ) : (
        <form className="connect-form" onSubmit={submit}>
          {canCreate && (
            <label className="check-row">
              <input type="radio" name={radio} checked={mode === 'new'} onChange={() => setMode('new')} />
              <span>A new topic</span>
            </label>
          )}
          {canCreate && mode === 'new' && (
            <Field label="Topic name" hint="Letters, digits, - and _. It is part of the address the sender uses.">
              {(p) => <input {...p} className="input mono" value={name} onChange={(e) => setTyped(e.target.value.trim())} maxLength={64} spellCheck={false} autoComplete="off" />}
            </Field>
          )}
          {canCreate && mode === 'new' && exists && <Exists topic={exists} usable={usable.includes(exists)} onUse={() => chooseExisting(exists)} />}
          {usable.length > 0 && (
            <label className="check-row">
              <input type="radio" name={radio} checked={mode === 'existing'} onChange={() => setMode('existing')} />
              <span>A topic you have</span>
            </label>
          )}
          {mode === 'existing' && usable.length > 0 && (
            <Field label="Topic" hint="It is added to your inbox if it is not there yet.">
              {(p) => (
                <select {...p} className="input select" value={pick} onChange={(e) => setExisting(e.target.value)}>
                  {usable.map((t) => (
                    <option key={t.name} value={t.name}>
                      {t.display_name ? `${t.name} · ${t.display_name}` : t.name}
                    </option>
                  ))}
                </select>
              )}
            </Field>
          )}
          {!canCreate && usable.length === 0 && (
            <p className="form-error">You cannot make topics, and there is none you can both send to and read. Ask an admin for one.</p>
          )}
          {mode === 'new' && name !== '' && !TOPIC_NAME.test(name) && <p className="form-error">A topic name uses only letters, digits, - and _ (up to 64).</p>}
          {failed && (
            <p className="form-error" role="alert">
              <ErrorText error={failed} />
            </p>
          )}
          <div className="connect-actions">
            <button type="button" className="btn btn-ghost" onClick={onBack}>
              Back
            </button>
            <button type="submit" className="btn btn-primary" disabled={create.isPending || sub.isPending || (mode === 'new' ? !valid : !pick)}>
              {create.isPending ? 'Making the topic…' : 'Continue'}
            </button>
          </div>
        </form>
      )}
    </section>
  )
}

/** A name typed under A new topic that is a topic already: never called new. */
function Exists({ topic, usable, onUse }: { topic: Topic; usable: boolean; onUse: () => void }) {
  return (
    <p className="form-error">
      <span className="mono">{topic.name}</span> is a topic already, not a new one:{' '}
      {usable ? (
        <>
          <button type="button" className="link-button" onClick={onUse}>
            use it
          </button>{' '}
          as a topic you have, or type another name.
        </>
      ) : (
        'one you cannot both send to and read, so type another name.'
      )}
    </p>
  )
}

/** The suggestion, or the suggestion with a number when it is taken. */
function freeName(base: string, taken: Set<string>): string {
  if (!taken.has(base)) return base
  for (let i = 2; i < 100; i++) if (!taken.has(`${base}-${i}`)) return `${base}-${i}`
  return base
}

/** Steps 3 and 4: the sender's setup, then the wait for its first message. */
function SetUp({ sender, topicName, user }: { sender: Sender; topicName: string; user: User }) {
  const topic = useTopic(topicName)
  const sub = useSubscription(topicName)
  // Any message from a little before this page counts: the sender may be quick.
  const [since] = useState(() => Math.floor(Date.now() / 1000) - 10)
  const [waiting, setWaiting] = useState(false)
  const [late, setLate] = useState(false)
  const messages = useMessages({ topic: topicName }, topic.isSuccess)
  useEffect(() => {
    if (!waiting) return
    const t = setTimeout(() => setLate(true), WAIT_MS)
    return () => clearTimeout(t)
  }, [waiting])
  const arrived = messages.data?.pages
    .flatMap((p) => p.messages)
    .filter((m) => m.time >= since)
    .at(-1)

  if (topic.isPending) return <p className="muted">Loading…</p>
  if (topic.data === undefined) {
    return (
      <p className="form-error" role="alert">
        <ErrorText error={topic.error} /> <Link to="/connect">Start again</Link>
      </p>
    )
  }
  const t = topic.data
  return (
    <>
      <section className="connect-step" aria-labelledby="connect-3">
        <h2 className="section-title" id="connect-3">
          Set up {sender.label} to send to <span className="mono">{t.name}</span>
        </h2>
        {!t.subscribed && t.can_read && (
          <p className="connect-note">
            This topic is not in your inbox, so its first message would not show here.{' '}
            <button type="button" className="btn btn-outline btn-small" disabled={sub.isPending} onClick={() => sub.mutate(true)}>
              Subscribe
            </button>
          </p>
        )}
        <div className="send">
          <SenderSetup topic={t} pick={sender.id} username={user.username} admin={user.role === 'admin'} />
        </div>
        {!waiting && !arrived && (
          <div className="connect-actions">
            <button type="button" className="btn btn-primary" onClick={() => setWaiting(true)}>
              It is set up: wait for its first message
            </button>
          </div>
        )}
      </section>
      {(waiting || arrived) && <Waiting topic={t} message={arrived} late={late} />}
    </>
  )
}

/** Step 4: listening (the tab's stream fills the topic's list), then "It works." */
function Waiting({ topic, message, late }: { topic: Topic; message: Message | undefined; late: boolean }) {
  const setup = useSetupState()
  const server = (setup.data?.base_url || window.location.origin).replace(/\/+$/, '')
  if (message) {
    return (
      <section className="connect-step connect-done" aria-labelledby="connect-4" aria-live="polite">
        <h2 className="section-title" id="connect-4">
          It works.
        </h2>
        <p className="muted">
          The first message arrived in <span className="mono">{topic.name}</span>:
        </p>
        <article className="connect-message">
          {message.title && <h3 className="connect-message-title">{message.title}</h3>}
          <p>{message.message}</p>
        </article>
        <div className="connect-actions">
          <Link className="btn btn-primary" to={`/topics/${encodeURIComponent(topic.name)}`}>
            Open the topic
          </Link>
          <Link className="btn btn-outline" to="/connect">
            Connect another
          </Link>
        </div>
      </section>
    )
  }
  return (
    <section className="connect-step" aria-labelledby="connect-4" aria-live="polite">
      <h2 className="section-title" id="connect-4">
        Waiting for the first message
      </h2>
      <p className="muted" role="status">
        Send something from it now (most have a test button). It shows here as soon as it arrives.
      </p>
      {late && (
        <div className="connect-reasons">
          <p>Nothing yet after two minutes. Usually it is one of these:</p>
          <ol>
            <li>
              <strong>The address is wrong.</strong> The sender must use <span className="mono">{server}</span>, exactly. On the machine that sends, run this
              health check:
              <CodeBox text={`curl -sS ${server}/v1/health`} label="The health check" prints={'{"healthy":true}'} />
            </li>
            <li>
              <strong>The token is missing or wrong.</strong> Skirl then refuses the message with 401 or 403, and the sender's log or test button says so.
              Make a new token above and paste it in again.
            </li>
            <li>
              <strong>The sender cannot reach this server.</strong> If the health check above times out or cannot find the name, the sender is on a
              network that cannot reach this address: use one it can reach. <LearnMore page="troubleshooting" heading="a-sender-gets-no-message-through" />
            </li>
          </ol>
        </div>
      )}
    </section>
  )
}
