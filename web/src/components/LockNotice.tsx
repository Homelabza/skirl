// SPDX-License-Identifier: AGPL-3.0-only

/**
 * A minute before the session locks (session/lock.ts): a small notice with
 * "Stay signed in". Any click, key or touch in the app counts as use too.
 */
export function LockNotice({ warning, stay }: { warning: boolean; stay: () => void }) {
  if (!warning) return null
  return (
    <div className="lock-notice" role="alert">
      <span>Skirl locks in a minute without use. Your page and notifications stay; you enter your password to go on.</span>
      <button type="button" className="btn btn-primary btn-small" onClick={stay}>
        Stay signed in
      </button>
    </div>
  )
}
