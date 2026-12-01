// SPDX-License-Identifier: AGPL-3.0-only

// A code box names its language as Help's code blocks do (web/src/help/
// fence.ts): sh, never shell. Run in the page by layout.spec.ts on every
// route; src/topic/snippets.test.ts holds every sender's steps to the same.

export function codeBoxProblems(): string[] {
  const OTHER_NAMES: Record<string, string> = { shell: 'sh' }
  const problems: string[] = []
  for (const label of document.querySelectorAll<HTMLElement>('.code-block > .code-head > .mono:first-child')) {
    const said = label.innerText.trim()
    if (OTHER_NAMES[said]) problems.push(`a code box says "${said}", where Help says "${OTHER_NAMES[said]}"`)
  }
  return problems
}
