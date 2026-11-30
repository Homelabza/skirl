// SPDX-License-Identifier: AGPL-3.0-only

import { helpHref, isHelpPage } from './pages.ts'

const REPO = 'https://github.com/homelabza/skirl/blob/main/'

/**
 * The licences (RC1, 1.2): Skirl's own and the notices of everything it is
 * built from, which the server serves as plain text from the binary
 * (internal/webui/licences.go), the bytes of the repository's LICENSE and
 * THIRD_PARTY_NOTICES.md. Files, not pages of the app: a link to one opens
 * it in a tab of its own (an installed app has no back button).
 */
export const LICENCES = {
  skirl: '/licences/LICENSE',
  notices: '/licences/THIRD_PARTY_NOTICES.md',
} as const

/** A help page's link to a root file the server also serves: this server's copy, not GitHub's. */
const SERVED: Record<string, string> = {
  '../../LICENSE': LICENCES.skirl,
  '../../THIRD_PARTY_NOTICES.md': LICENCES.notices,
}

/**
 * Where a link in a help page goes: a page of the app (another help page,
 * or #heading on this one), a file the server serves, another site, or
 * nowhere, when it is shown as plain text. HelpMarkdown.tsx renders them
 * so; tools/appLinks.test.ts checks every one.
 */
export function helpLinkTarget(href: string): { app: string } | { file: string } | { out: string } | null {
  const page = /^([a-z-]+)\.md(#[\w-]+)?$/.exec(href)
  if (page && isHelpPage(page[1])) return { app: helpHref(page[1]) + (page[2] ?? '') }
  if (href.startsWith('#')) return { app: href }
  if (Object.hasOwn(SERVED, href)) return { file: SERVED[href] }
  const doc = /^\.\.\/([\w/-]+\.md(#[\w-]+)?)$/.exec(href)
  const root = /^\.\.\/\.\.\/([\w-]+\.md(#[\w-]+)?)$/.exec(href)
  const url = root ? REPO + root[1] : doc ? `${REPO}docs/${doc[1]}` : /^https?:\/\//.test(href) ? href : null
  return url ? { out: url } : null
}
