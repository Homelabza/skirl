// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect } from 'react'

/** Sets the document title while a page is shown. */
export function useTitle(title: string) {
  useEffect(() => {
    document.title = title ? `${title} · skirl` : 'skirl'
  }, [title])
}
