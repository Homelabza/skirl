// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { ApiError } from '../api/client.ts'
import { useSetupAdmin, useSetupState } from '../api/queries.ts'
import { CodeBox } from '../components/CodeBox.tsx'
import { Field } from '../components/Field.tsx'
import { errorText } from '../lib/errors.ts'
import { PlainHttpWarning } from '../routes/AuthLayout.tsx'

/** Step 1: the first admin account. Afterwards the wizard goes on to step 2. */
export function StepAdmin() {
  const state = useSetupState()
  const setup = useSetupAdmin()
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [token, setToken] = useState('')
  const tokenRequired = state.data?.token_required ?? false

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setup.mutate({ username, password, display_name: displayName, token: tokenRequired ? token : undefined })
  }

  return (
    <section className="panel auth-panel" aria-labelledby="setup-h">
      <div className="panel-head">
        <h2 className="panel-title" id="setup-h">
          Admin account
        </h2>
      </div>
      <form className="panel-body form" onSubmit={submit}>
        <p className="muted">It manages people, topics and tokens. You can add everyone else later.</p>
        <PlainHttpWarning />
        <Field label="Username" hint="Lowercase letters, digits, _, . and -.">
          {(p) => (
            <input {...p} className="input" value={username} onChange={(e) => setUsername(e.target.value)} required autoComplete="username" autoCapitalize="none" spellCheck={false} />
          )}
        </Field>
        <Field label="Display name">
          {(p) => <input {...p} className="input" value={displayName} onChange={(e) => setDisplayName(e.target.value)} autoComplete="name" />}
        </Field>
        <Field label="Password" hint="At least 8 characters.">
          {(p) => (
            <input {...p} className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={8} autoComplete="new-password" />
          )}
        </Field>
        {tokenRequired && (
          <Field label="Setup token" hint="From the server's log: see below.">
            {(p) => (
              <input
                {...p}
                className="input mono"
                type="password"
                value={token}
                onChange={(e) => setToken(e.target.value.trim())}
                required
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </Field>
        )}
        {tokenRequired && (
          <div className="setup-token-help">
            <p className="muted small">
              The setup token proves you run this server, so nobody who reaches it first can make the admin. Skirl prints a new one in its log at every start until the
              admin exists, on the line with setup_token: use the last one. In Docker:
            </p>
            <CodeBox text="docker logs skirl 2>&1 | grep setup_token | tail -n 1" label="The setup token, in Docker" />
            <p className="muted small">With systemd:</p>
            <CodeBox text="sudo journalctl -u skirl -o cat | grep setup_token | tail -n 1" label="The setup token, with systemd" />
            <p className="muted small">
              When SKIRL_SETUP_TOKEN is set, it is that value instead, and nothing is printed. Lost it? Restart Skirl and take the new one, or make the admin on
              the server itself, as the install guide's "Before the first admin exists" shows.
            </p>
          </div>
        )}
        {setup.isError && (
          <p className="form-error" role="alert">
            {setup.error instanceof ApiError && setup.error.code === 40301 && tokenRequired
              ? 'That is not the setup token. Copy it again from the log.'
              : errorText(setup.error)}
          </p>
        )}
        <div className="form-actions">
          <button type="submit" className="btn btn-primary btn-large" disabled={setup.isPending}>
            {setup.isPending ? 'Creating…' : 'Create admin account'}
          </button>
        </div>
      </form>
    </section>
  )
}
