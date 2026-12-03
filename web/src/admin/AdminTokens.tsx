// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { useAdminTokens, useRevokeToken } from '../api/manage.ts'
import type { Token } from '../api/types.ts'
import { madeBy, rights, tokenState } from '../lib/tokens.ts'
import { StatusIcon } from '../components/StatusIcon.tsx'
import { ago } from '../lib/ago.ts'
import { useNow } from '../lib/useNow.ts'
import { AdminPage } from './AdminPage.tsx'
import { plural } from './format.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { QueryError } from '../components/QueryError.tsx'

const STATE = { active: { label: 'Active', icon: 'ok' }, expired: { label: 'Expired', icon: 'warning' }, revoked: { label: 'Revoked', icon: 'failed' } } as const

/** Admin → Tokens: everyone's, never their secrets. */
export function AdminTokens() {
  const tokens = useAdminTokens()
  const now = useNow(60_000)
  const [all, setAll] = useState(false)
  const t = now.getTime() / 1000
  const list = (tokens.data ?? []).filter((k) => all || tokenState(k, t) === 'active')
  const active = (tokens.data ?? []).filter((k) => tokenState(k, t) === 'active').length
  return (
    <AdminPage
      title="Tokens"
      sub={tokens.data ? `${plural(active, 'active token', 'active tokens')}. Each person makes their own in Settings → Access tokens.` : undefined}
      actions={
        <label className="check-row">
          <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />
          <span>Show revoked and expired</span>
        </label>
      }
    >
      <div className="diag-body">
        <QueryError query={tokens} />
        {tokens.isSuccess && list.length === 0 && <p className="empty">No tokens.</p>}
        {list.length > 0 && (
          <div className="table-wrap">
            <table className="diag-table data-table">
              <thead>
                <tr>
                  <th scope="col">Token</th>
                  <th scope="col">Owner</th>
                  <th scope="col">Limited to</th>
                  <th scope="col">May</th>
                  <th scope="col">Last used</th>
                  <th scope="col">Expires</th>
                  <th scope="col">State</th>
                  <th scope="col">
                    <span className="visually-hidden">Action</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {list.map((k) => (
                  <TokenRow key={k.id} k={k} now={now} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </AdminPage>
  )
}

function TokenRow({ k, now }: { k: Token; now: Date }) {
  const revoke = useRevokeToken(true)
  const [confirm, setConfirm] = useState(false)
  const st = STATE[tokenState(k, now.getTime() / 1000)]
  return (
    <tr className={st.label === 'Active' ? undefined : 'is-muted'}>
      <td data-label="Token">
        <span className="strong">{k.name}</span>
        <span className="mono small dim cell-sub">{k.prefix}</span>
        {madeBy(k) && <span className="small muted cell-sub">{madeBy(k)}</span>}
      </td>
      <td data-label="Owner" className="mono">
        {k.user}
      </td>
      <td data-label="Limited to" className={k.topic ? 'mono' : undefined}>
        {k.topic ?? 'every topic'}
      </td>
      <td data-label="May">{rights(k)}</td>
      <td data-label="Last used" className="mono small">
        {k.last_used_at ? ago(k.last_used_at, now) : 'never'}
      </td>
      <td data-label="Expires" className="mono small">
        {k.expires_at ? new Date(k.expires_at * 1000).toLocaleDateString() : 'never'}
      </td>
      <td data-label="State">
        <span className="device-status">
          <StatusIcon kind={st.icon} />
          <span>{st.label}</span>
        </span>
      </td>
      <td className="diag-action">
        {st.label === 'Active' &&
          (confirm ? (
            <>
              <button type="button" className="btn btn-danger btn-small" disabled={revoke.isPending} onClick={() => revoke.mutate(k.id)}>
                Revoke now
              </button>
              <button type="button" className="btn btn-ghost btn-small" onClick={() => setConfirm(false)}>
                Cancel
              </button>
            </>
          ) : (
            <button type="button" className="btn btn-outline btn-small" onClick={() => setConfirm(true)} aria-label={`Revoke ${k.name} of ${k.user}`}>
              Revoke
            </button>
          ))}
        {revoke.isError && <span className="form-error small"><ErrorText error={revoke.error} /></span>}
      </td>
    </tr>
  )
}
