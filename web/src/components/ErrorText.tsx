// SPDX-License-Identifier: AGPL-3.0-only

import { errorHelp, errorText } from '../lib/errors.ts'
import { HelpEntry } from './HelpEntry.tsx'

/** An error as the app words it, and a link to what Help says about it. */
export function ErrorText({ error }: { error: unknown }) {
  const href = errorHelp(error)
  return (
    <>
      {errorText(error)}
      {href && (
        <>
          {' '}
          <HelpEntry to={href} />
        </>
      )}
    </>
  )
}
