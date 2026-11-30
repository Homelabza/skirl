// SPDX-License-Identifier: AGPL-3.0-only

import { type ReactNode, useState } from 'react'

/**
 * A picture from another site, or what stands in for it when the browser
 * cannot load it (gone, or refused by the page's policy): a link.
 */
export function Picture({ src, alt, className, fallback }: { src: string; alt: string; className?: string; fallback: ReactNode }) {
  const [failed, setFailed] = useState(false)
  if (failed) return <>{fallback}</>
  return <img className={className} src={src} alt={alt} loading="lazy" decoding="async" referrerPolicy="no-referrer" onError={() => setFailed(true)} />
}
