// SPDX-License-Identifier: AGPL-3.0-only

// Help's pages carry HTML comments (markers the tests read) that neither a
// page nor a search shows. Only Skirl's own docs/help files, built into the
// app, come here: nothing a sender or a member writes.

/**
 * Markdown without its HTML comments; with lineEnd, each comment's line end
 * goes too. Removed until none is left: taking one out can join what was
 * around it into another ("<!-<!-- a -->- b -->" leaves "<!-- b -->").
 */
export function withoutComments(md: string, { lineEnd = false } = {}): string {
  const comment = lineEnd ? /<!--[\s\S]*?-->\n?/g : /<!--[\s\S]*?-->/g
  let text = md
  for (let before = ''; before !== text; ) {
    before = text
    text = text.replace(comment, '')
  }
  return text
}
