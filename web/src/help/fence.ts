// SPDX-License-Identifier: AGPL-3.0-only

/**
 * A fence's language, from its <code>'s classes: markdown-to-jsx gives
 * both "language-sh lang-sh". sh and shell are one language, shown as sh.
 */
export function fenceLanguage(className = ''): string {
  const lang = /(?:^|\s)lang-(\S+)/.exec(className)?.[1] ?? ''
  return lang === 'shell' ? 'sh' : lang
}
