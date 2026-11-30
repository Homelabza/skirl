// SPDX-License-Identifier: AGPL-3.0-only

import { Link, Navigate, useParams, useSearchParams } from 'react-router'
import { useMessage } from '../api/queries.ts'
import { useTitle } from '../lib/title.ts'

/**
 * /m/{id}: the message, opened, in its topic. /m/{id}?action={action id}
 * also asks about one of its http buttons (components/MessageActions.tsx):
 * where a notification's button goes when it is not allowed on this
 * device yet (sw/click.ts).
 */
export function MessageLink() {
  const { id = '' } = useParams()
  const [params] = useSearchParams()
  const action = params.get('action') ?? ''
  const m = useMessage(id)
  useTitle('Message')
  if (m.isPending) {
    return (
      <p className="list-status" role="status">
        Loading…
      </p>
    )
  }
  if (m.isError) {
    return (
      <div className="page-message">
        <h1 className="page-title">Message</h1>
        <p className="muted">This message does not exist any more, or you cannot read it.</p>
        <Link to="/inbox">Back to the inbox</Link>
      </div>
    )
  }
  return <Navigate to={`/topics/${encodeURIComponent(m.data.topic)}`} replace state={{ message: m.data, ...(action ? { action } : {}) }} />
}
