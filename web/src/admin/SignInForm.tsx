// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { useSaveConsoleSettings } from '../api/manage.ts'
import type { ConsoleSettings } from '../api/types.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { Field } from '../components/Field.tsx'
import { LeaveGuard } from '../components/LeaveGuard.tsx'
import { useSynced } from '../lib/useSynced.ts'
import { lockText } from '../session/labels.ts'

/**
 * Admin → Settings → Sign-in (docs/specs/SEC2.md): "Lock after", the
 * longest any browser tab may go unused before Skirl asks for the password
 * again, and the rules no setting changes.
 */
export function SignInForm({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const si = s.sign_in
  const [lock, setLock] = useSynced(si.lock_after)
  const [saved, setSaved] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate({ sign_in: { lock_after: lock } }, { onSuccess: () => setSaved(true) })
  }
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={lock !== si.lock_after} />
      <Field
        label="Lock after"
        hint="How long a browser tab may go unused before Skirl shows the sign-in screen and asks for the password again. Each person may choose a shorter time in their Settings."
      >
        {(p) => (
          <select {...p} className="input select" value={lock} onChange={(e) => setLock(Number(e.target.value))}>
            <option value={0}>Never</option>
            {si.lock_choices.map((c) => (
              <option key={c} value={c}>
                {lockText(c)}
              </option>
            ))}
          </select>
        )}
      </Field>
      <div className="note small">
        <p>
          <strong>The installed app never locks.</strong> On a phone's Home Screen or as an installed app on a computer, Skirl stays signed in
          until the person signs out, changes their password, or you end the session or disable them. This setting is for browser tabs only.
        </p>
        <p>
          A lock is not a sign-out: notifications keep arriving, and after the password the person is back where they were. Use is a click, a
          key or a touch in Skirl; a tab left open does not count. Scripts with tokens never lock.
        </p>
        <p>
          A sign-in in a browser tab ends for good {lockText(si.browser_lifetime)} after it was made, however much it is used, and with it
          that browser's notifications. A sign-in with “This is a shared computer” ticked locks after {lockText(si.shared_lock_after)},
          ends when the browser closes or after {lockText(si.shared_lifetime)}, and gets no notifications.
        </p>
      </div>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? (
          <span className="form-error">
            <ErrorText error={save.error} />
          </span>
        ) : saved ? (
          'Saved. Applies at once to every browser tab.'
        ) : (
          ''
        )}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || lock === si.lock_after}>
          Save
        </button>
      </div>
    </form>
  )
}
