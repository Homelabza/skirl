// SPDX-License-Identifier: AGPL-3.0-only

// Like things on a page drawn alike, checked inside the page
// (page.evaluate) as e2e/layoutChecks.ts's are: self-contained, returning
// what is wrong in words, or nothing. The polish list before 1.0.0 found
// each: Settings → Notifications' "Get alerts on this device." larger than
// the page's title; "It may" (Settings → Access tokens) and a template's
// "Buttons (up to 3)" 2 px right of the other labels; "Rename" as grey text
// beside the bordered Rotate and Revoke; "Keep messages (days)" with its
// unit in the label, where the other settings put it beside the field.
// After it, the inbox banners' "Dismiss" and the delivery log's "Clear" as
// grey text beside the outlined "Continue setup", "Set up" and "Filter".

/**
 * No heading larger than the page's title; a legend's text at its
 * fieldset's edge; a row's buttons alike, a ghost among outlined ones only
 * as Cancel; a field's unit beside it, not in its label.
 */
export function alikeProblems(): string[] {
  const problems: string[] = []
  const shown = (el: Element) => {
    if (el.closest('.visually-hidden, [hidden], template, dialog:not([open])')) return false
    const r = el.getBoundingClientRect()
    if (r.width === 0 && r.height === 0) return false
    const cs = getComputedStyle(el)
    return cs.visibility !== 'hidden' && cs.display !== 'none'
  }
  const words = (el: Element) => ((el as HTMLElement).innerText ?? el.textContent ?? '').replace(/\s+/g, ' ').trim()
  const px = (el: Element) => parseFloat(getComputedStyle(el).fontSize)
  /** Where an element's own text starts, or NaN without any. */
  const textLeft = (el: Element) => {
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      if (!n.textContent?.trim()) continue
      const r = document.createRange()
      r.selectNodeContents(n)
      const box = r.getClientRects()[0]
      if (box) return box.left
    }
    return NaN
  }

  // The title is the page's largest heading.
  const title = [...document.querySelectorAll('h1')].find(shown)
  if (title) {
    for (const h of document.querySelectorAll('h2, h3, h4, h5, h6, [role="heading"]:not(h1)')) {
      if (!shown(h) || h.closest('[role="dialog"], [role="alertdialog"]')) continue
      if (px(h) > px(title) + 0.5) problems.push(`the heading "${words(h).slice(0, 40)}" is ${px(h)} px, larger than the page's title "${words(title).slice(0, 40)}" (${px(title)} px)`)
    }
  }

  // A legend starts where its fieldset's content does, as the labels
  // around it do: browsers give a legend 2 px of padding of its own.
  for (const legend of document.querySelectorAll('legend')) {
    const set = legend.parentElement
    if (!set || !shown(legend) || !words(legend)) continue
    const cs = getComputedStyle(set)
    const edge = set.getBoundingClientRect().left + parseFloat(cs.borderLeftWidth) + parseFloat(cs.paddingLeft)
    const at = textLeft(legend)
    if (Math.abs(at - edge) > 0.5) problems.push(`the label "${words(legend).slice(0, 40)}" starts ${Math.round((at - edge) * 10) / 10} px from its group's edge, where the labels around it start`)
  }

  // The buttons of one row (a list item's actions, such as a token's
  // Rename, Rotate and Revoke; a banner's; a form's, such as the delivery
  // log's Filter and Clear) are peers, drawn alike: a ghost button (no
  // border, no fill) among outlined ones reads as text beside buttons,
  // unless it is the way back (Cancel), which steps back on purpose.
  const clear = (c: string) => c === 'transparent' || /rgba\(.*,\s*0\)$/.test(c)
  const look = (b: Element) => {
    const cs = getComputedStyle(b)
    const edge = parseFloat(cs.borderLeftWidth) > 0 && cs.borderLeftStyle !== 'none' && !clear(cs.borderLeftColor)
    return edge && clear(cs.backgroundColor) ? 'outlined' : !edge && clear(cs.backgroundColor) ? 'ghost' : 'filled'
  }
  for (const group of new Set([...document.querySelectorAll('.btn')].map((b) => b.parentElement))) {
    if (!group) continue
    const row = [...group.children].filter((b) => b.matches('.btn') && shown(b) && !(b as HTMLButtonElement).disabled)
    const outlined = row.find((b) => look(b) === 'outlined')
    if (!outlined) continue
    for (const b of row) {
      if (look(b) === 'ghost' && words(b) !== 'Cancel') problems.push(`"${words(b)}" is a ghost button beside the outlined "${words(outlined)}"`)
    }
  }

  // A unit stands beside its field, never in its label ("Keep messages (days)").
  for (const label of document.querySelectorAll('.field-label, label')) {
    const text = words(label)
    if (shown(label) && /\((?:days?|hours?|minutes?|seconds?|ms|bytes?|[KMG]B)\)$/i.test(text)) problems.push(`the label "${text}" holds its unit: it goes beside the field`)
  }
  return problems
}
