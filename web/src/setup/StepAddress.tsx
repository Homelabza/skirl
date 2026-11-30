// SPDX-License-Identifier: AGPL-3.0-only

import { fixedAt } from './fixedAt.ts'
import { type FormEvent, useState } from 'react'
import { useSaveAddress } from '../api/setup.ts'
import type { SetupSettings } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { ErrorText } from '../components/ErrorText.tsx'

/**
 * Step 2: the public address, pre-filled from --base-url or else this
 * browser's address; the admin confirms or edits it.
 */
export function StepAddress({ settings, onNext }: { settings: SetupSettings; onNext: () => void }) {
  const stored = settings.base_url
  const origin = window.location.origin
  const [value, setValue] = useState(stored.value || origin)
  const save = useSaveAddress()
  const confirming = (stored.locked ? stored.value : value).trim().replace(/\/+$/, '')
  const elsewhere = confirming !== '' && confirming.toLowerCase() !== origin.toLowerCase()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (stored.locked) onNext()
    else save.mutate(value, { onSuccess: onNext })
  }

  return (
    <section className="panel auth-panel" aria-labelledby="address-h">
      <div className="panel-head">
        <h2 className="panel-title" id="address-h">
          Public address
        </h2>
      </div>
      <form className="panel-body form" onSubmit={submit}>
        <p className="muted">The address phones and browsers use to reach Skirl. Links in notifications and the QR code for phones use it.</p>
        {stored.locked ? (
          <div className="field">
            <span className="field-label">Public address</span>
            <span className="locked-value mono">{stored.value}</span>
            <span className="field-hint">{fixedAt(stored)}</span>
          </div>
        ) : (
          <Field label="Public address" hint="https:// and the host name, with a port if it is not the usual one. No path.">
            {(p) => (
              <input
                {...p}
                className="input mono"
                value={value}
                onChange={(e) => setValue(e.target.value)}
                required
                inputMode="url"
                autoCapitalize="none"
                spellCheck={false}
              />
            )}
          </Field>
        )}
        {elsewhere && (
          <p className="warning" role="note">
            You opened the wizard at {origin}, but you are confirming {confirming}. The connection test checks the address this browser uses, so open the wizard at {confirming} to test that one.
          </p>
        )}
        {save.isError && (
          <p className="form-error" role="alert">
            <ErrorText error={save.error} />
          </p>
        )}
        <div className="form-actions">
          <button type="submit" className="btn btn-primary btn-large" disabled={save.isPending}>
            {stored.locked ? 'Continue' : save.isPending ? 'Saving…' : 'Use this address'}
          </button>
        </div>
      </form>
    </section>
  )
}
