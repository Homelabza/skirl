// SPDX-License-Identifier: AGPL-3.0-only

// The help pages (docs/specs/T1a.md, section 6; docs/specs/T2.md): the
// Markdown files in docs/help/, built into the app (each its own chunk) so
// the same text reads on GitHub and here and exists once. Only the ids are
// here, for links from anywhere in the app: the titles, the groups and the
// one-line descriptions load with Help (help/contents.ts). tools/help.test.ts
// checks that every file is listed and every in-app link to a page and
// heading resolves.

export const HELP_PAGE_IDS = [
  // Using Skirl
  'start-here',
  'inbox',
  'topics',
  'sending',
  'message-features',
  'phones',
  'your-settings',
  // Connecting things
  'connecting',
  'curl',
  'shell',
  'python',
  'apprise',
  'uptime-kuma',
  'grafana',
  'alertmanager',
  'github',
  'gitea',
  'gitlab',
  'slack',
  'discord',
  'home-assistant',
  'wazuh',
  'docker',
  'webhook',
  'listen',
  'templates',
  'template-functions',
  'ntfy-apps',
  // Running Skirl
  'people',
  'tokens',
  'admin-settings',
  'rate-limits',
  'delivery',
  'diagnostics',
  'backup',
  'upgrading',
  'commands',
  'configuration',
  'privacy',
  'errors',
  'troubleshooting',
] as const

export type HelpPage = (typeof HELP_PAGE_IDS)[number]

const files = import.meta.glob<string>('../../../docs/help/*.md', { query: '?raw', import: 'default' })

export function isHelpPage(id: string | undefined): id is HelpPage {
  return HELP_PAGE_IDS.some((p) => p === id)
}

/** A page's Markdown, loaded when first opened. */
export function loadHelp(id: HelpPage): Promise<string> {
  const load = files[`../../../docs/help/${id}.md`]
  return load ? load() : Promise.reject(new Error(`no help page ${id}`))
}

/** The in-app address of a page and, optionally, one of its headings. */
export function helpHref(page: HelpPage, heading?: string): string {
  return `/help/${page}${heading ? `#${heading}` : ''}`
}

/** A map entry ("page" or "page#heading", docs/help/map.json) as an in-app address, if it names a page. */
export function helpTarget(entry: string | undefined): string | undefined {
  if (!entry) return undefined
  const [page, heading] = entry.split('#')
  return isHelpPage(page) ? helpHref(page, heading) : undefined
}
