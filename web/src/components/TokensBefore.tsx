// SPDX-License-Identifier: AGPL-3.0-only

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api/client.ts'
import type { Token } from '../api/types.ts'
import { madeBy, rights } from '../lib/tokens.ts'
import { ErrorText } from './ErrorText.tsx'
import { LearnMore } from './LearnMore.tsx'

/**
 * After a password change (SEC3, AUTH7): the tokens made before it still
 * work, and a session taken before the change could have made one. Lists
 * them and asks which to revoke; those made in the app are ticked.
 */
export function TokensBefore({ tokens, onDone }: { tokens: Token[]; onDone: () => void }) {
  const qc = useQueryClient()
  const [picked, setPicked] = useState(() => new Set(tokens.filter((t) => t.made_by === 'session').map((t) => t.id)))
  const revoke = useMutation({
    mutationFn: async (ids: number[]) => {
      for (const id of ids) await api<void>(`/tokens/${id}`, { method: 'DELETE' })
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: ['tokens'] }),
    onSuccess: onDone,
  })
  const toggle = (id: number, on: boolean) => {
    const next = new Set(picked)
    if (on) next.add(id)
    else next.delete(id)
    setPicked(next)
  }
  return (
    <div className="tokens-before" role="region" aria-labelledby="tokens-before-h">
      <h3 className="subsection-title" id="tokens-before-h">
        Revoke tokens made before?
      </h3>
      <p className="muted small">
        Your other sessions are signed out, but these tokens still work. If someone used your account, they could have made one: revoke any you do not
        know. <LearnMore page="your-settings" heading="password" />
      </p>
      <ul className="token-list">
        {tokens.map((t) => (
          <li key={t.id} className="token-item">
            <label className="check-row">
              <input type="checkbox" checked={picked.has(t.id)} onChange={(e) => toggle(t.id, e.target.checked)} aria-label={`Revoke ${t.name}`} />
              <span className="token-main">
                <span className="strong">{t.name}</span> <span className="mono small dim">{t.prefix}</span>
                <span className="muted small">
                  {[
                    `made ${new Date(t.created_at * 1000).toLocaleString(undefined, { hourCycle: 'h23' })}`,
                    madeBy(t) || 'where it was made is not recorded',
                    t.topic ? `topic ${t.topic} only` : 'every topic you can use',
                    rights(t),
                  ].join(' · ')}
                </span>
              </span>
            </label>
          </li>
        ))}
      </ul>
      {revoke.isError && (
        <p className="form-error">
          <ErrorText error={revoke.error} />
        </p>
      )}
      <div className="person-actions">
        <button type="button" className="btn btn-danger btn-small" disabled={revoke.isPending || picked.size === 0} onClick={() => revoke.mutate([...picked])}>
          Revoke {picked.size === 1 ? 'this token' : `these ${picked.size}`}
        </button>
        <button type="button" className="btn btn-ghost btn-small" onClick={onDone}>
          Keep them all
        </button>
      </div>
    </div>
  )
}
