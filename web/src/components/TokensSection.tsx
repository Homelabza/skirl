// SPDX-License-Identifier: AGPL-3.0-only

import { LearnMore } from './LearnMore.tsx'
import { type FormEvent, useState } from 'react'
import { useCreateToken, useRenameToken, useRevokeToken, useRotateToken, useTokens } from '../api/manage.ts'
import type { Token } from '../api/types.ts'
import { ago } from '../lib/ago.ts'
import { madeBy, tokenState, rights } from '../lib/tokens.ts'
import { useNow } from '../lib/useNow.ts'
import { CopyButton } from './CopyButton.tsx'
import { Field } from './Field.tsx'
import { ErrorText } from './ErrorText.tsx'

const EXPIRY: [string, string][] = [
  ['', 'Never'],
  ['7d', 'In 7 days'],
  ['30d', 'In 30 days'],
  ['90d', 'In 90 days'],
  ['365d', 'In a year'],
]

/** A secret, once: shown with Copy and a warning, until dismissed. */
export function SecretOnce({ token, onDone }: { token: Token; onDone: () => void }) {
  return (
    <div className="secret-once" role="region" aria-label={`New secret for ${token.name}`}>
      <p className="strong">Copy the secret for “{token.name}” now. It will not be shown again.</p>
      <div className="secret-row">
        <code className="mono secret-value">{token.token}</code>
        <CopyButton text={token.token ?? ''} label="Copy" className="btn btn-primary btn-small" />
      </div>
      <div>
        <button type="button" className="btn btn-ghost btn-small" onClick={onDone}>
          I have copied it
        </button>
      </div>
    </div>
  )
}

/** Settings → Access tokens: the user's own tokens. */
/**
 * ownPage: on Settings → Access tokens, whose title already says it, and
 * whose header has the page's own "Learn more": the intro then has none
 * (the RC1 last pass, item 8; e2e/layoutChecks.ts).
 */
export function TokensSection({ ownPage = false }: { ownPage?: boolean }) {
  const tokens = useTokens()
  const [secret, setSecret] = useState<Token | null>(null)
  const now = useNow(60_000)
  const live = tokens.data?.filter((t) => tokenState(t, now.getTime() / 1000) === 'active') ?? []
  return (
    <section className="settings-section" aria-labelledby="tokens-h">
      <h2 className={ownPage ? 'visually-hidden' : 'section-title'} id="tokens-h">
        Access tokens
      </h2>
      <p className="muted">
        For scripts and apps that send or read without your password. Limit each to one topic where you can.
        {!ownPage && (
          <>
            {' '}
            <LearnMore page="tokens" />
          </>
        )}
      </p>
      {secret && <SecretOnce token={secret} onDone={() => setSecret(null)} />}
      {tokens.isError && <p className="form-error"><ErrorText error={tokens.error} /></p>}
      {tokens.isSuccess && live.length === 0 && <p className="empty">No tokens yet.</p>}
      {live.length > 0 && (
        <ul className="token-list">
          {live.map((t) => (
            <TokenItem key={t.id} t={t} now={now} onSecret={setSecret} />
          ))}
        </ul>
      )}
      <NewTokenForm onSecret={setSecret} />
    </section>
  )
}

function TokenItem({ t, now, onSecret }: { t: Token; now: Date; onSecret: (t: Token) => void }) {
  const rename = useRenameToken()
  const rotate = useRotateToken()
  const revoke = useRevokeToken()
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(t.name)
  const [confirm, setConfirm] = useState(false)
  // A token that can read is rotated only with the current password (SEC3, AUTH7).
  const [asking, setAsking] = useState(false)
  const [password, setPassword] = useState('')
  const failed = rename.error ?? rotate.error ?? revoke.error
  const doRotate = (e?: FormEvent) => {
    e?.preventDefault()
    const done = (n: Token) => {
      setAsking(false)
      setPassword('')
      onSecret(n)
    }
    if (t.can_read) rotate.mutate({ id: t.id, password }, { onSuccess: done })
    else rotate.mutate(t.id, { onSuccess: done })
  }
  const save = (e: FormEvent) => {
    e.preventDefault()
    rename.mutate({ id: t.id, name: name.trim() }, { onSuccess: () => setEditing(false) })
  }
  return (
    <li className="token-item">
      <div className="token-main">
        {editing ? (
          <form className="token-rename" onSubmit={save}>
            <Field label="Name">
              {(p) => <input {...p} className="input" value={name} onChange={(e) => setName(e.target.value)} required maxLength={128} />}
            </Field>
            <button type="submit" className="btn btn-primary btn-small" disabled={rename.isPending || name.trim() === ''}>
              Save
            </button>
            <button type="button" className="btn btn-ghost btn-small" onClick={() => setEditing(false)}>
              Cancel
            </button>
          </form>
        ) : (
          <span className="strong">{t.name}</span>
        )}
        <span className="mono small dim">{t.prefix}</span>
        <span className="muted small">
          {[
            t.topic ? `Topic ${t.topic} only` : 'Every topic you can use',
            rights(t),
            t.expires_at ? `expires ${new Date(t.expires_at * 1000).toLocaleDateString()}` : 'never expires',
            t.last_used_at ? `used ${ago(t.last_used_at, now)}` : 'never used',
            madeBy(t),
          ]
            .filter(Boolean)
            .join(' · ')}
        </span>
        {asking && (
          <form className="token-rename" onSubmit={doRotate}>
            <Field label="Your current password" hint="A token that can read is rotated only with it.">
              {(p) => <input {...p} className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" />}
            </Field>
            <button type="submit" className="btn btn-primary btn-small" disabled={rotate.isPending || password === ''}>
              Rotate
            </button>
            <button type="button" className="btn btn-ghost btn-small" onClick={() => (setAsking(false), setPassword(''))}>
              Cancel
            </button>
          </form>
        )}
        {failed && (
          <span className="form-error small" role="alert">
            <ErrorText error={failed} />
          </span>
        )}
      </div>
      <div className="token-actions">
        {!editing && (
          <button type="button" className="btn btn-outline btn-small" onClick={() => setEditing(true)} aria-label={`Rename ${t.name}`}>
            Rename
          </button>
        )}
        {!asking && (
          <button
            type="button"
            className="btn btn-outline btn-small"
            disabled={rotate.isPending}
            onClick={() => (t.can_read ? setAsking(true) : doRotate())}
            aria-label={`Rotate ${t.name}`}
          >
            Rotate
          </button>
        )}
        {confirm ? (
          <>
            <button type="button" className="btn btn-danger btn-small" disabled={revoke.isPending} onClick={() => revoke.mutate(t.id)}>
              Revoke now
            </button>
            <button type="button" className="btn btn-ghost btn-small" onClick={() => setConfirm(false)}>
              Cancel
            </button>
          </>
        ) : (
          <button type="button" className="btn btn-outline btn-small" onClick={() => setConfirm(true)} aria-label={`Revoke ${t.name}`}>
            Revoke
          </button>
        )}
      </div>
    </li>
  )
}

function NewTokenForm({ onSecret }: { onSecret: (t: Token) => void }) {
  const create = useCreateToken()
  const [name, setName] = useState('')
  const [topic, setTopic] = useState('')
  const [read, setRead] = useState(false)
  const [send, setSend] = useState(true)
  const [expires, setExpires] = useState('')
  // A token that can read needs the current password (SEC3, AUTH7).
  const [password, setPassword] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate(
      { name: name.trim(), topic: topic.trim() || undefined, can_read: read, can_publish: send, expires_in: expires || undefined, password: read ? password : undefined },
      {
        onSuccess: (t) => {
          setName('')
          setTopic('')
          setPassword('')
          onSecret(t)
        },
      },
    )
  }
  return (
    <form className="form settings-form token-new" onSubmit={submit} aria-labelledby="new-token-h">
      <h3 className="subsection-title" id="new-token-h">
        New token
      </h3>
      <Field label="Name" hint="What uses it, so you know which to revoke.">
        {(p) => <input {...p} className="input" value={name} onChange={(e) => setName(e.target.value)} required maxLength={128} placeholder="backup script" />}
      </Field>
      <Field label="Limit to one topic" hint="Optional. Empty: every topic you can use.">
        {(p) => (
          <input {...p} className="input mono" value={topic} onChange={(e) => setTopic(e.target.value)} maxLength={64} pattern="[\-_A-Za-z0-9]{1,64}" autoComplete="off" spellCheck={false} />
        )}
      </Field>
      <fieldset className="check-group">
        <legend className="field-label">It may</legend>
        <label className="check-row">
          <input type="checkbox" checked={send} onChange={(e) => setSend(e.target.checked)} />
          <span>Send messages</span>
        </label>
        <label className="check-row">
          <input type="checkbox" checked={read} onChange={(e) => setRead(e.target.checked)} />
          <span>Read messages</span>
        </label>
      </fieldset>
      {read && (
        <Field label="Your current password" hint="A token that can read is made only with it: someone at your signed-in browser could otherwise keep reading.">
          {(p) => <input {...p} className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" />}
        </Field>
      )}
      <Field label="Expires">
        {(p) => (
          <select {...p} className="input select" value={expires} onChange={(e) => setExpires(e.target.value)}>
            {EXPIRY.map(([v, label]) => (
              <option key={v} value={v}>
                {label}
              </option>
            ))}
          </select>
        )}
      </Field>
      <p className="form-status" role="status" aria-live="polite">
        {!read && !send ? <span className="form-error">Pick send, read or both.</span> : create.isError ? <span className="form-error"><ErrorText error={create.error} /></span> : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={create.isPending || name.trim() === '' || (!read && !send) || (read && password === '')}>
          Create token
        </button>
      </div>
    </form>
  )
}
