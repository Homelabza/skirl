// SPDX-License-Identifier: AGPL-3.0-only

// "Load pictures from other sites" (docs/specs/M6b.md, section 8). Off:
// publisher icons, linked image files and Markdown images from other sites
// are links, and the page's img-src stays 'self' data:. On: they load, over
// HTTPS only (img-src gains https:), except this server's own address and
// addresses that carry credentials (SEC2, XSS3), which stay links. The
// server never fetches them.

import { createContext, useContext } from 'react'

/** The setting as this page loaded with it; off outside the signed-in app. */
export const ExternalImages = createContext(false)

export function useExternalImages(): boolean {
  return useContext(ExternalImages)
}

let atLoad: boolean | undefined

/**
 * The page's policy was fixed when it loaded, so a change of the setting
 * applies from the next load: the first value seen is kept.
 */
export function externalImagesAtLoad(seen: boolean | undefined): boolean {
  if (atLoad === undefined && seen !== undefined) atLoad = seen
  return atLoad ?? false
}

/**
 * Query parameters that carry a password or token: ntfy's and Skirl's
 * (?auth=, ?authorization=) and OAuth's bearer token (RFC 6750,
 * ?access_token=). A picture with one would make each reader's browser
 * sign in, or fail to, at the address it names (SEC1 XSS3).
 */
const CREDENTIAL_PARAMS = new Set(['auth', 'authorization', 'access_token'])

/**
 * The URL as a picture a page may load from another site, or null: https
 * only, never this server itself (its own pictures are /file/ paths, which
 * the callers take first), and never an address that carries credentials
 * (user:password@, or a parameter above). Another name of this server the
 * page cannot know is caught by the server, which answers no picture on
 * its ntfy addresses (internal/auth EmbeddedLoad).
 */
export function externalPicture(url: string | undefined, own = globalThis.location?.origin ?? ''): string | null {
  if (!url) return null
  try {
    const u = new URL(url.trim())
    if (u.protocol !== 'https:' || !u.hostname || u.username || u.password) return null
    if (own && u.origin === own) return null
    for (const k of u.searchParams.keys()) if (CREDENTIAL_PARAMS.has(k.toLowerCase())) return null
    return u.href
  } catch {
    return null
  }
}

const PICTURE_NAME = /\.(png|jpe?g|gif|webp|avif)$/i

/** A link's name or path that names a picture. */
export function namesPicture(...names: (string | undefined)[]): boolean {
  return names.some((n) => {
    if (!n) return false
    try {
      return PICTURE_NAME.test(new URL(n).pathname)
    } catch {
      return PICTURE_NAME.test(n)
    }
  })
}
