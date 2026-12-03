// SPDX-License-Identifier: AGPL-3.0-only

import { errorText } from '../lib/errors.ts'
import { ErrorText } from './ErrorText.tsx'

/** What QueryError reads of a query (useQuery's and useInfiniteQuery's results both have it). */
export type Asked = { isError: boolean; error: unknown; data: unknown; isFetching: boolean; refetch: () => unknown }

/**
 * A list the server did not give (docs/specs/RC6.md, section 2, item 3).
 * Before it has anything: why, as the app words it. Once it has: the list
 * stays as it was, and one quiet line says it is not up to date, with Try
 * again. (The request allowance's 429 never comes here: requests wait for
 * it, api/client.ts, and LimitNotice says so.)
 */
export function QueryError({ query }: { query: Asked }) {
  if (!query.isError) return null
  if (query.data === undefined) {
    return (
      <p className="form-error">
        <ErrorText error={query.error} />
      </p>
    )
  }
  return (
    <p className="stale-line" role="status">
      Not up to date. {errorText(query.error)}{' '}
      <button type="button" className="btn btn-ghost btn-small" disabled={query.isFetching} onClick={() => void query.refetch()}>
        Try again
      </button>
    </p>
  )
}
