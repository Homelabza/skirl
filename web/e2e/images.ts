// SPDX-License-Identifier: AGPL-3.0-only

// The container images the end-to-end tests run, from images.Dockerfile,
// where each is pinned by tag and digest and Dependabot keeps it up to date
// (it reads FROM lines). A name the file lacks, or an image there without
// its digest, stops the run before anything is pulled (SEC1 CI4).

import { readFileSync } from 'node:fs'

const PINNED = /^[a-z0-9][a-z0-9._/-]*:[A-Za-z0-9_][A-Za-z0-9._-]*@sha256:[0-9a-f]{64}$/

/** The images of an images.Dockerfile, by stage name; throws for one not pinned. */
export function parseImages(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [i, line] of text.split('\n').entries()) {
    if (!/^FROM\s/i.test(line)) continue
    const m = /^FROM\s+(\S+)\s+AS\s+([\w-]+)\s*$/i.exec(line)
    if (!m || !PINNED.test(m[1])) throw new Error(`images.Dockerfile:${i + 1}: want FROM image:tag@sha256:digest AS name, not ${JSON.stringify(line)}`)
    out[m[2]] = m[1]
  }
  return out
}

const IMAGES = parseImages(readFileSync(new URL('./images.Dockerfile', import.meta.url), 'utf8'))

/** The pinned image named name in images.Dockerfile. */
export function image(name: string): string {
  const found = IMAGES[name]
  if (!found) throw new Error(`images.Dockerfile has no image named ${name}`)
  return found
}
