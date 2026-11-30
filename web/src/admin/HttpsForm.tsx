// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { useSaveConsoleSettings } from '../api/manage.ts'
import type { ConsoleSettings, HttpsSettings } from '../api/types.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { LeaveGuard } from '../components/LeaveGuard.tsx'
import { useSynced } from '../lib/useSynced.ts'

/** Why "HTTPS only" cannot be turned on from this page, in words. */
function httpsHereText(h: HttpsSettings): string {
  switch (h.here_problem) {
    case 'not_https':
      return 'To turn this on, open Skirl at its https:// address. This page is not on HTTPS as Skirl sees it: behind a proxy, Skirl must believe the proxy (Diagnostics → Address and proxy).'
    case 'address':
      return `Browsers keep this only for a name, not an address like ${h.here}. Open Skirl at its https:// name to turn it on.`
    case 'local_name':
      return `${h.here} is a name only this computer or your own network knows, so Skirl does not send this there: a phone or computer that does not trust its certificate could not open Skirl at all, and nothing else at that name could be reached over plain HTTP.`
  }
  return ''
}

/** What "HTTPS only" is doing now, in words. */
function httpsNowText(h: HttpsSettings, locale?: string): string {
  if (h.on) return `On for ${h.host}`
  if (h.forgetting) {
    const until = new Date(h.forgetting * 1000).toLocaleDateString(locale, { year: 'numeric', month: 'long', day: 'numeric' })
    return `Off; browsers are told to forget it for ${h.host} until ${until}`
  }
  return 'Off'
}

/**
 * Admin → Settings → HTTPS only (SEC3, DEPLOY3): Skirl's
 * Strict-Transport-Security, off until an admin turns it on from a page on
 * HTTPS at a name the internet knows (api.Headers). Turning it off asks
 * browsers to forget it.
 */
export function HttpsForm({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const h = s.https
  const [on, setOn] = useSynced(h.on)
  const [saved, setSaved] = useState('')
  const name = h.on ? h.host : h.here
  const blocked = !h.on && !!h.here_problem
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved('')
    save.mutate(
      { https: { on } },
      { onSuccess: () => setSaved(on ? 'Saved. Every answer over HTTPS says so from now on.' : 'Saved. Each browser that kept it forgets it at its next visit over HTTPS.') },
    )
  }
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={on !== h.on} />
      <p className="muted">
        Tells browsers to open Skirl at this name only over HTTPS, even when someone types <code>http://</code> or follows an old link, so
        nobody on the way can show them a plain-HTTP copy of it (HSTS).
      </p>
      <p className="muted small">Now: {httpsNowText(h)}.</p>
      {blocked && <p className="note small">{httpsHereText(h)}</p>}
      <label className="check-row">
        <input
          type="checkbox"
          checked={on}
          disabled={blocked}
          onChange={(e) => {
            setSaved('')
            setOn(e.target.checked)
          }}
        />
        <span>Browsers use only HTTPS for {name || 'this name'}</span>
      </label>
      <div className="note small">
        <p>
          <strong>Before you turn it on:</strong> for a year after their last visit, browsers then refuse {name || 'this name'} over plain
          HTTP, on every port, and let nobody click through a certificate warning there. Turn it on only once HTTPS works at this name with a
          certificate every phone and computer trusts (Let&rsquo;s Encrypt&rsquo;s, say), and nothing else at this name needs plain HTTP.
        </p>
        <p>
          It is for this one name only, never the names under it. To undo it, turn it off here while HTTPS still works: each browser forgets
          it at its next visit.
        </p>
      </div>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? (
          <span className="form-error">
            <ErrorText error={save.error} />
          </span>
        ) : (
          saved
        )}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || on === h.on}>
          Save
        </button>
      </div>
    </form>
  )
}
