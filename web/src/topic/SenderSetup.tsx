// SPDX-License-Identifier: AGPL-3.0-only

import { Fragment, lazy, type ReactNode, Suspense, useState } from 'react'
import { Link } from 'react-router'
import { useCreateToken, useRotateToken, useTokens } from '../api/manage.ts'
import { useSetupState } from '../api/queries.ts'
import { type TemplateName, useTemplateNames } from '../api/templates.ts'
import type { Token, Topic, TopicSender } from '../api/types.ts'
import { CodeBox } from '../components/CodeBox.tsx'
import { CopyButton } from '../components/CopyButton.tsx'
import { formatTime } from '../lib/time.ts'
import { useNow } from '../lib/useNow.ts'
import { type SenderId, sendersOf } from './senders.ts'
import { copyText, HELD, hasSecret, NO_TOKEN, type NoSecret, numberedSteps, type Rendered, SNIPPETS, type SnippetParams, withoutPlaceholder } from './snippets.ts'
import { type Pending, pending, stepNumbers, stepsText, upgradesOf } from './upgrades.ts'
import { isPublishToken, publishTokenName } from './topicLib.ts'
import { eventsParam, groupsOf, WAZUH_LEVEL, WAZUH_LEVELS, WEBHOOKS } from './webhookSnippets.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { LearnMore } from '../components/LearnMore.tsx'

// "Listen for a real message", a chunk of its own: only Any webhook shows it.
const CaptureBuilder = lazy(() => import('./CaptureBuilder.tsx'))

/**
 * How to set up one sender for a topic: its steps or snippet, the events
 * to receive, and the publish-only token. The topic's Send tab and
 * "Connect a system" both show it (docs/specs/T1a.md, section 5).
 */
export function SenderSetup({ topic, pick, username, admin }: { topic: Topic; pick: SenderId; username: string; admin: boolean }) {
  const setup = useSetupState()
  const tokens = useTokens(topic.name)
  const create = useCreateToken()
  const rotate = useRotateToken()
  const templates = useTemplateNames()
  // The events chosen for each template, until the user leaves the page.
  const [chosen, setChosen] = useState<Record<string, string[]>>({})
  // Any webhook's template: generic, until one is saved from a real message.
  const [anyTemplate, setAnyTemplate] = useState('generic')
  // Wazuh: the lowest rule level the manager sends (<level>).
  const [level, setLevel] = useState<number>(WAZUH_LEVEL)
  // The secret lives in this component only: it is gone once the user
  // leaves the page (docs/specs/M6a.md, section 3).
  const [secret, setSecret] = useState<Token | null>(null)
  const now = useNow(60_000).getTime() / 1000
  const existing = tokens.data?.find((t) => isPublishToken(t, topic.name, now))
  const shown = secret ?? existing
  const server = (setup.data?.base_url || window.location.origin).replace(/\/+$/, '')
  const params: SnippetParams = { server, topic: topic.name, token: secret?.token ?? existing?.prefix ?? NO_TOKEN, username }
  const hook = WEBHOOKS.find((s) => s.id === pick)
  const plain = SNIPPETS.find((s) => s.id === pick) ?? SNIPPETS[0]
  const snippet: { label: string; intro: string } = hook ?? plain
  const tpl = hook?.template ? findTemplate(templates.data, hook.template) : undefined
  const events = tpl?.events ?? []
  const on = new Set(chosen[hook?.template ?? ''] ?? events.filter((e) => e.default).map((e) => e.id))
  const usesToken = hook ? true : plain.usesToken
  const filled = hook ? hook.render({ ...params, events: eventsParam(events, on), template: anyTemplate, level }) : plain.render(params)
  // No placeholder or masked token can be copied: what holds one waits for
  // a real token, and its box, the value or the token's note says why: no
  // token yet, or one whose secret was shown only once (RC1, item 3).
  const why: NoSecret | null = !usesToken || hasSecret(params.token) ? null : shown ? 'gone' : 'none'
  const rendered = why ? withoutPlaceholder(filled, why) : filled
  const toggle = (id: string, yes: boolean) =>
    hook && setChosen((c) => ({ ...c, [hook.template]: events.filter((e) => (e.id === id ? yes : on.has(e.id))).map((e) => e.id) }))
  const busy = create.isPending || rotate.isPending
  const failed = create.error ?? rotate.error
  // Already sending here: its steps are to set it up again (SEC3, A3).
  const connected = sendersOf(topic).find((s) => s.id === pick)

  const newToken = () =>
    create.mutate({ name: publishTokenName(topic.name), topic: topic.name, can_read: false, can_publish: true }, { onSuccess: setSecret })
  const rotateToken = () => shown && rotate.mutate(shown.id, { onSuccess: setSecret })

  return (
    <>
      <p className="send-what">
        {snippet.intro} <LearnMore page={pick} />
      </p>
      {connected && <Connected id={pick} label={snippet.label} seen={connected.seen} steps={filled} held={why !== null} />}
      {events.length > 0 && (
        <fieldset className="send-events">
          <legend className="field-label">Events to send</legend>
          {groupsOf(events, hook?.eventGroups).map((g) => {
            const boxes = g.events.map((e) => (
              <label key={e.id} className="check-row">
                <input type="checkbox" checked={on.has(e.id)} disabled={on.size === 1 && on.has(e.id)} onChange={(ev) => toggle(e.id, ev.target.checked)} />
                <span>{e.label}</span>
              </label>
            ))
            if (!g.label) return <Fragment key="rest">{boxes}</Fragment>
            const note = `send-events-${g.label.toLowerCase()}-note`
            return (
              <fieldset key={g.label} className="send-event-group" aria-describedby={g.note ? note : undefined}>
                <legend className="send-event-group-title">{g.label}</legend>
                {g.note && (
                  <p className="muted small send-event-group-note" id={note}>
                    {g.note}
                  </p>
                )}
                {boxes}
              </fieldset>
            )
          })}
        </fieldset>
      )}
      {hook?.id === 'wazuh' && (
        <div className="field send-level">
          <label className="field-label" htmlFor="wazuh-level">
            Send alerts from level
          </label>
          <select id="wazuh-level" className="input select" value={level} onChange={(e) => setLevel(Number(e.target.value))} aria-describedby="wazuh-level-hint">
            {WAZUH_LEVELS.map((l) => (
              <option key={l} value={l}>
                {l} and up
              </option>
            ))}
          </select>
          <span className="field-hint" id="wazuh-level-hint">
            Wazuh's rule levels run from 0 to 16. 7 and up leaves out routine events; 3 sends almost everything.
          </span>
        </div>
      )}
      <SnippetView rendered={rendered} label={snippet.label} why={why ?? 'none'} />
      {hook?.id === 'webhook' && <AnyWebhook names={templates.data} admin={admin} />}
      {hook?.id === 'webhook' && topic.can_manage && (
        <Suspense fallback={<p className="muted small">Loading…</p>}>
          <CaptureBuilder topic={topic} admin={admin} onSaved={setAnyTemplate} />
        </Suspense>
      )}
      {usesToken && (
        <TokenBox topic={topic.name} shown={shown} filled={!!secret} busy={busy} onRotate={rotateToken} onNew={newToken}>
          {failed && (
            <p className="form-error" role="alert">
              <ErrorText error={failed} />
            </p>
          )}
        </TokenBox>
      )}
    </>
  )
}

/**
 * The token of the steps above, and what is drawn of it (RC1, item 3):
 * none yet, so what holds it is left out; one whose secret was shown only
 * once, so it is left out still; or its secret, filled in above.
 */
export function TokenBox({ topic, shown, filled, busy, onRotate, onNew, children }: {
  topic: string
  shown: Token | undefined
  filled: boolean
  busy: boolean
  onRotate: () => void
  onNew: () => void
  children?: ReactNode
}) {
  const note = filled
    ? 'The secret is filled in above until you leave this page. Copy it now: it is not shown again.'
    : shown
      ? 'Its secret was shown only once, when it was made, so it is not filled in above. Rotate gives it a new secret and New token makes another; either fills it in until you leave this page.'
      : `New token makes "${publishTokenName(topic)}" and fills its secret in above until you leave this page.`
  return (
    <div className="send-token">
      <div className="send-token-text">
        <span className="send-token-label">{filled ? 'Token in this example' : 'Token'}</span>
        {shown ? (
          <>
            <span className="mono">{shown.name}</span>
            <span className="muted small">Can publish to this topic only. Cannot read messages.</span>
          </>
        ) : (
          <span className="muted small">None yet.</span>
        )}
        <span className="muted small" id="new-token-note">
          {note}
        </span>
      </div>
      <div className="send-token-actions">
        {shown && (
          <button type="button" className="btn btn-outline" disabled={busy} onClick={onRotate}>
            Rotate
          </button>
        )}
        <button type="button" className="btn btn-outline" disabled={busy} onClick={onNew} aria-describedby="new-token-note">
          New token
        </button>
      </div>
      {children}
    </div>
  )
}

/**
 * A sender that already sends to this topic: when it last did, that these
 * are its steps with the topic's values, and, for a sender with files of
 * Skirl's own, which revision they are and, unless it is the current one,
 * what changed since and the steps to repeat (upgrades.ts).
 */
export function Connected({ id, label, seen, steps, held }: { id: SenderId; label: string; seen: TopicSender; steps: Rendered; held: boolean }) {
  const now = useNow(60_000)
  const last = formatTime(seen.last_at, now)
  const u = upgradesOf(id)
  const p = u && pending(u, seen.files_revision)
  return (
    <section className="send-connected" aria-labelledby="send-connected-h">
      <h3 className="send-connected-title" id="send-connected-h">
        {label} already sends to this topic
      </h3>
      <p className="muted small">
        Last sent:{' '}
        <time dateTime={last.iso} title={last.full}>
          {last.label}
        </time>
        .{' '}
        {held
          ? 'To set it up again, the steps below have this topic’s values; what holds the token shows once New token or Rotate below fills in a secret.'
          : 'To set it up again, the steps below have this topic’s values and the token’s secret.'}{' '}
        <LearnMore page="connecting" heading="setting-it-up-again" />
      </p>
      {u && p && (
        <div className="send-upgrades">
          <p className="send-upgrades-lead">{revisionLead(p, seen.files_revision, u.reports_from)}</p>
          {p.after.length > 0 && (
            <>
              <ul className="send-upgrades-list">
                {p.after.map((r) => (
                  <li key={r.revision}>
                    Revision {r.revision}: {r.changed}
                  </li>
                ))}
              </ul>
              <p className="send-upgrades-repeat">
                {p.repeat.length > 0
                  ? `To bring them to revision ${p.current}, repeat ${stepsText(stepNumbers(steps, p.repeat))}.`
                  : 'Nothing to repeat.'}
              </p>
            </>
          )}
        </div>
      )}
    </section>
  )
}

/** The first line of the note on a sender's files: which revision they are, as far as Skirl knows. */
function revisionLead(p: Pending, said: number | undefined, first: number): string {
  if (p.known) {
    return p.after.length === 0
      ? `Its files are revision ${p.current}, the current one: nothing to repeat.`
      : `Its files are revision ${said}; the current ones are revision ${p.current}. What changed since:`
  }
  if (said !== undefined) return `Its files say revision ${said}, which this Skirl does not have (its own are revision ${p.current}), so every revision is listed:`
  return `Its files do not say which revision they are, so they are older than revision ${first}, the first to say. Every revision is listed, as each may be newer than theirs:`
}

/** A sender's snippet, form or steps as drawn; why: what a held box says. */
export function SnippetView({ rendered: r, label, why }: { rendered: Rendered; label: string; why: NoSecret }) {
  if (r.kind === 'code' && r.held) return <HeldBox language={r.language} text={HELD[why]} />
  if (r.kind === 'code') {
    return (
      <div className="code-block">
        <div className="code-head">
          <span className="mono dim">{r.language}</span>
          <CopyButton text={copyText(r)} label="Copy" />
        </div>
        <pre className="code" aria-label={`${label} snippet`} tabIndex={0}>
          {r.text}
        </pre>
      </div>
    )
  }
  if (r.kind === 'fields') {
    return (
      <div className="code-block">
        <div className="code-head">
          <span className="dim">{label} form</span>
        </div>
        <Fields fields={r.fields} />
      </div>
    )
  }
  return (
    <ol className="send-steps">
      {numberedSteps(r.steps).map(({ step, alternatives }) => (
        <li key={step.text}>
          {[step, ...alternatives].map((s) => (
            <Fragment key={s.text}>
              {s.alternative ? <p className="send-step-or">{s.text}</p> : <span>{s.text}</span>}
              {s.fields && <Fields fields={s.fields} />}
              {s.code && <CodeBox text={s.code.text} language={s.code.language} label={`${label}: ${s.text}`} prints={s.prints} />}
              {s.held && <HeldBox language={s.held} text={HELD[why]} />}
            </Fragment>
          ))}
        </li>
      ))}
    </ol>
  )
}

/** Where a command or file that holds the token goes, until there is a secret to fill in: nothing to copy. */
function HeldBox({ language, text }: { language: string; text: string }) {
  return (
    <div className="code-block">
      <div className="code-head">
        <span className="mono dim">{language}</span>
      </div>
      <p className="code-held">{text}</p>
    </div>
  )
}

function Fields({ fields }: { fields: { label: string; value: string; mono?: boolean }[] }) {
  return (
    <dl className="send-fields">
      {fields.map((f) => (
        <div key={f.label} className="send-field">
          <dt>{f.label}</dt>
          <dd>
            <span className={f.mono ? 'mono' : undefined}>{f.value}</span>
            {f.mono && <CopyButton text={f.value} label="Copy" />}
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** A template by its name or one of its aliases (forgejo is gitea). */
function findTemplate(names: TemplateName[] | undefined, name: string): TemplateName | undefined {
  return names?.find((n) => n.name === name) ?? names?.find((n) => n.aliases?.includes(name))
}

function AnyWebhook({ names, admin }: { names: TemplateName[] | undefined; admin: boolean }) {
  const others = (names ?? []).filter((n) => n.name !== 'generic')
  return (
    <p className="muted small">
      {others.length > 0 && (
        <>
          Or name another template after ?template=: <span className="mono">{others.map((n) => n.name).join(', ')}</span>.{' '}
        </>
      )}
      {admin && (
        <>
          Write your own in <Link to="/admin/templates">Admin → Templates</Link>.
        </>
      )}
    </p>
  )
}

