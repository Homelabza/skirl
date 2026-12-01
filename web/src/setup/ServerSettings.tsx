// SPDX-License-Identifier: AGPL-3.0-only

import { fixedAt } from './fixedAt.ts'
import { useSynced } from '../lib/useSynced.ts'
import { type FormEvent, useState } from 'react'
import { Link } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../api/client.ts'
import { manageKeys } from '../api/manage.ts'
import { useSaveAddress, useSaveProxy } from '../api/setup.ts'
import type { Overview, SetupSettings } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { errorText } from '../lib/errors.ts'
import { noLongerTrusted, signOutText } from './signOut.ts'

/** The public address and the proxy settings, or where they were fixed at start. */
export function ServerSettings({ settings }: { settings: SetupSettings }) {
  return (
    <section className="diag-section" aria-labelledby="server-h">
      <div className="diag-bar">
        <h2 className="section-title" id="server-h">
          Address and proxy
        </h2>
        <Link className="btn btn-outline btn-small" to="/setup?step=2">
          Run setup again
        </Link>
      </div>
      <div className="diag-settings">
        <AddressForm settings={settings} />
        <ProxyForm settings={settings} />
      </div>
    </section>
  )
}

function AddressForm({ settings }: { settings: SetupSettings }) {
  const [value, setValue] = useSynced(settings.base_url.value)
  const save = useSaveAddress()
  if (settings.base_url.locked) {
    return (
      <div className="field">
        <span className="field-label">Public address</span>
        <span className="locked-value mono">{settings.base_url.value}</span>
        <span className="field-hint">{fixedAt(settings.base_url)}</span>
      </div>
    )
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate(value)
  }
  return (
    <form className="form" onSubmit={submit}>
      <Field label="Public address" hint="The steps for each sender, links to files and the phone install link use it.">
        {(p) => <input {...p} className="input mono" value={value} onChange={(e) => setValue(e.target.value)} required autoCapitalize="none" spellCheck={false} />}
      </Field>
      <div className="form-actions">
        <button type="submit" className="btn btn-outline" disabled={save.isPending || value === settings.base_url.value}>
          Save address
        </button>
        <span className="form-status" role="status">
          {save.isError ? errorText(save.error) : save.isSuccess ? 'Saved.' : ''}
        </span>
      </div>
    </form>
  )
}

function ProxyForm({ settings }: { settings: SetupSettings }) {
  const [enabled, setEnabled] = useSynced(settings.proxy_enabled.value)
  const [trusted, setTrusted] = useSynced(settings.proxy_trusted.value.join('\n'))
  const [confirm, setConfirm] = useState(false)
  // A save that signs people out asks first, saying how many are signed in.
  const [signOut, setSignOut] = useState<string | null>(null)
  const [counting, setCounting] = useState(false)
  const qc = useQueryClient()
  const save = useSaveProxy()
  const locked = settings.proxy_enabled.locked && settings.proxy_trusted.locked
  if (locked) {
    return (
      <div className="field">
        <span className="field-label">Reverse proxy</span>
        <span className="locked-value">
          {settings.proxy_enabled.value ? 'Trusted: ' : 'Off. Trusted list: '}
          <span className="mono">{settings.proxy_trusted.value.join(', ')}</span>
        </span>
        <span className="field-hint">{fixedAt(settings.proxy_enabled, settings.proxy_trusted)}</span>
      </div>
    )
  }
  const list = trusted
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  // Nothing to save while the form says what is saved, as with Save address.
  const unchanged = enabled === settings.proxy_enabled.value && list.join('\n') === settings.proxy_trusted.value.join('\n')
  const send = () => {
    setSignOut(null)
    save.mutate(
      { enabled, trusted: list, confirm_public: confirm },
      { onError: (err) => err instanceof ApiError && err.code === 40971 && setConfirm(true), onSuccess: () => setConfirm(false) },
    )
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const before = { enabled: settings.proxy_enabled.value, trusted: settings.proxy_trusted.value }
    const after = { enabled, trusted: list }
    if (signOut !== null || noLongerTrusted(before, after).length === 0) {
      send()
      return
    }
    setCounting(true)
    try {
      const o = await qc.fetchQuery({ queryKey: manageKeys.overview, queryFn: ({ signal }) => api<Overview>('/admin/overview', { signal }), staleTime: 0 })
      setSignOut(signOutText(before, after, o.signed_in))
    } catch {
      setSignOut(signOutText(before, after, null))
    } finally {
      setCounting(false)
    }
  }
  return (
    <form className="form" onSubmit={(e) => void submit(e)}>
      {/* One of the two fixed at start: that one as text, no control to change (RC1, the review of PR 31, item 4). */}
      {settings.proxy_enabled.locked ? (
        <div className="field">
          <span className="field-label">Reverse proxy</span>
          <span className="locked-value">{settings.proxy_enabled.value ? 'On: Skirl believes its forwarded headers' : 'Off'}</span>
          <span className="field-hint">{fixedAt(settings.proxy_enabled)}</span>
        </div>
      ) : (
        <label className="check-row">
          <input
            type="checkbox"
            checked={enabled}
            onChange={(e) => {
              setEnabled(e.target.checked)
              setSignOut(null)
            }}
          />
          <span>Skirl is behind a reverse proxy: believe its forwarded headers</span>
        </label>
      )}
      {settings.proxy_trusted.locked ? (
        <div className="field">
          <span className="field-label">Trusted proxy addresses</span>
          <span className="locked-value mono">{settings.proxy_trusted.value.join(', ')}</span>
          <span className="field-hint">{fixedAt(settings.proxy_trusted)}</span>
        </div>
      ) : (
        <Field label="Trusted proxy addresses" hint="Addresses and CIDRs, one per line.">
          {(p) => (
            <textarea
              {...p}
              className="input textarea mono"
              rows={4}
              value={trusted}
              onChange={(e) => {
                setTrusted(e.target.value)
                setSignOut(null)
              }}
              spellCheck={false}
            />
          )}
        </Field>
      )}
      {signOut && (
        <p className="warning" role="note">
          {signOut}
        </p>
      )}
      {confirm && (
        <p className="warning" role="note">
          {save.error instanceof ApiError ? save.error.message.replace(/^.*; send confirm_public to trust it; /, '') : ''} is a public address. Trust it only if it
          is your own proxy. Save again to confirm.
        </p>
      )}
      <div className="form-actions">
        <button type="submit" className={signOut ? 'btn btn-danger' : 'btn btn-outline'} disabled={save.isPending || counting || unchanged}>
          {signOut ? 'Sign them out and save' : confirm ? 'Trust it and save' : 'Save proxy settings'}
        </button>
        {signOut && (
          <button type="button" className="btn btn-outline" onClick={() => setSignOut(null)}>
            Cancel
          </button>
        )}
        <span className="form-status" role="status">
          {save.isError && !confirm ? errorText(save.error) : save.isSuccess && !signOut ? 'Saved; it applies to the next request.' : ''}
        </span>
      </div>
    </form>
  )
}
