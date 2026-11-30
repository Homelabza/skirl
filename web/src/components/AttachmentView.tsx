// SPDX-License-Identifier: AGPL-3.0-only

import type { Attachment } from '../api/types.ts'
import { fileSize, isExpired, isOwnFile, isPicture, timeLeft } from '../lib/attachments.ts'
import { externalPicture, namesPicture, useExternalImages } from '../lib/externalImages.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { Picture } from './Picture.tsx'

/**
 * A message's file in the opened message (docs/specs/M6b.md, section 1). A
 * picture from this server shows, loaded lazily, at most 360 px tall; a
 * click opens it full size. Any other file is a row with its name, size,
 * time left and Download. A file on another site is a link, unless it is a
 * picture and the server lets pages load images from other sites.
 */
export function AttachmentView({ attachment: a, now }: { attachment: Attachment; now: Date }) {
  const external = useExternalImages()
  const expired = isExpired(a, now)
  if (isPicture(a) && !expired) {
    return (
      <a className="attach-picture" href={a.url} target="_blank" rel="noopener noreferrer" aria-label={`${a.name}, open full size`}>
        <img src={a.url} alt={a.name} loading="lazy" decoding="async" />
      </a>
    )
  }
  if (isOwnFile(a)) {
    return (
      <div className={`attach-file${expired ? ' is-expired' : ''}`}>
        <span className="attach-name">{a.name}</span>
        <span className="attach-meta">{[a.size !== undefined ? fileSize(a.size) : '', a.expires ? timeLeft(a.expires, now) : ''].filter(Boolean).join(' · ')}</span>
        {expired ? (
          <span className="attach-gone">No longer kept</span>
        ) : (
          <a className="btn btn-outline btn-small" href={a.url} download={a.name}>
            Download
          </a>
        )}
      </div>
    )
  }
  const href = safeUrl(a.url)
  const row = (
    <div className="attach-file">
      <span className="attach-name">{a.name}</span>
      <span className="attach-meta">{href ? `on ${new URL(href).host}` : 'link not allowed'}</span>
      {href && (
        <a className="btn btn-outline btn-small" {...linkProps(href)}>
          Open link
        </a>
      )}
    </div>
  )
  // A picture on another site loads only with "Load images from other
  // sites" on, over HTTPS (section 8).
  const remote = external && namesPicture(a.name, a.url) ? externalPicture(a.url) : null
  if (!remote) return row
  return (
    <a className="attach-picture" {...linkProps(remote)} aria-label={`${a.name}, open full size`}>
      <Picture src={remote} alt={a.name} fallback={row} />
    </a>
  )
}
