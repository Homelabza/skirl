// SPDX-License-Identifier: AGPL-3.0-only

// Every destructive confirmation has a way back (the RC1 last pass, item
// 9: a template's Delete asked "Delete for good" with no Cancel). The app
// draws the button that does what cannot be undone as danger (.btn-danger),
// so a destructive confirmation is a danger button that a press brings up.
// The walk finds them rather than a list: on every route it is given, it
// presses every control (button, menu item, tab, summary), and every
// control that press brought up, with every change the page sends to the
// server held (answered 503, written down), so nothing is changed; what
// the app sends by itself that changes nothing kept is not counted. Each
// danger button brought up must have a way back beside it, and it reads
// Cancel, the app's one word for it (docs/specs/P1.md, section 1, decision
// 2: it had five, Cancel, Keep, Keep it, "Keep it, pick another name" and
// Keep them all); that way back must send nothing and leave the page as it
// was before the first press. A danger button shown from the start (Delete
// topic, armed by typing the topic's name) must be off.
// tools/confirmations.test.ts holds the source to the same, for the
// questions a press alone does not bring up (a save that would sign people
// out, a name already taken, the tokens made before a password change).
// A Save a press brings up (a token's Rename, Customise on a built-in
// template) is off: a press changes no field, and a Save waits for a
// change (e2e/saveButtons.ts).

import type { BrowserContext, Page, Request } from '@playwright/test'
import { SAVE } from './saveButtons.ts'

/**
 * What the app sends by itself that changes nothing a person keeps, so is
 * let through: that it is in use (the lock's clock), what this browser
 * can do (for Diagnostics) and which messages are still there (docs/api.md).
 */
const UNCHANGING = [/\/api\/v1\/auth\/activity$/, /\/api\/v1\/clients\/seen$/, /\/api\/v1\/messages\/existing$/]
/**
 * A template's preview changes nothing either, but the server allows each
 * admin 30 a minute, which the walk would spend for the tests after it:
 * answered here (refused), and not counted as a change.
 */
const PREVIEW = /\/preview$/

/**
 * Words that offer a way back, whatever they say, so that one not called
 * Cancel is found and refused, not taken for no way back at all.
 */
const WAY_BACK = /^(Cancel|Keep|Back|Close|Stay|No|Leave it|Don’t)\b/

type Control = { id: number; name: string; nth: number; danger: boolean; disabled: boolean; fresh: boolean; inMain: boolean }
type Step = { name: string; nth: number }

export type Walked = {
  /** Each destructive confirmation found: where, the presses that led to it, its button and its way back. */
  confirmations: string[]
  /** Danger buttons shown from the start. */
  standing: string[]
  /** Two presses whose second repeats the first's verb, not drawn as danger ("Replace the push keys", "Replace them"). */
  asked: string[]
  /** Presses that sent a change at once (held). */
  atOnce: string[]
  problems: string[]
  presses: number
  /** Controls the walk could not press again (gone, covered), for the record. */
  missed: string[]
}

/** The shown controls, in document order, each with an id that stays while it does; mark: what is shown now is no longer fresh. */
function controls(mark: boolean): Control[] {
  const shown = (el: Element) => {
    if (el.closest('.visually-hidden, [hidden], template, dialog:not([open])')) return false
    const r = el.getBoundingClientRect()
    if (r.width === 0 && r.height === 0) return false
    const cs = getComputedStyle(el)
    return cs.visibility !== 'hidden' && cs.display !== 'none'
  }
  const w = window as unknown as { walkNext?: number }
  const out: Control[] = []
  const count = new Map<string, number>()
  for (const el of document.querySelectorAll<HTMLElement>('button, [role="button"], [role="menuitem"], [role="tab"], summary')) {
    if (!shown(el)) continue
    const name = (el.getAttribute('aria-label') || el.innerText || '').replace(/\s+/g, ' ').trim()
    const nth = count.get(name) ?? 0
    count.set(name, nth + 1)
    if (!el.hasAttribute('data-walk-id')) {
      w.walkNext = (w.walkNext ?? 0) + 1
      el.setAttribute('data-walk-id', String(w.walkNext))
    }
    // New, or the same element now saying something else (React keeps the
    // button when Delete turns into Delete for good).
    const was = el.getAttribute('data-walk-seen')
    const now = `${name}|${el.classList.contains('btn-danger')}`
    const fresh = was === null || (was !== now && (el.hasAttribute('data-walk-pressed') ? el.classList.contains('btn-danger') : true))
    if (mark) el.setAttribute('data-walk-seen', now)
    const disabled = (el as HTMLButtonElement).disabled === true || el.getAttribute('aria-disabled') === 'true'
    out.push({ id: Number(el.getAttribute('data-walk-id')), name, nth, fresh, danger: el.classList.contains('btn-danger'), disabled, inMain: !!el.closest('main') })
  }
  return out
}

/** What the page shows and holds, to compare: its main column's text (times like "2 minutes ago" as one word) and its fields. */
function state(): { text: string; fields: string } {
  const main = (document.querySelector('main') ?? document.body) as HTMLElement
  const text = main.innerText
    .replace(/\b(just now|yesterday|\d+ (min|h|seconds?|minutes?|hours?|days?|weeks?) ago|in \d+ (seconds?|minutes?|hours?|days?))\b/g, 'TIME')
    .replace(/\s+/g, ' ')
    .trim()
  const fields = [...main.querySelectorAll<HTMLInputElement>('input, textarea, select')].map((f) => (f.type === 'checkbox' || f.type === 'radio' ? String(f.checked) : f.value)).join('\u0000')
  return { text, fields }
}

const differ = (a: string, b: string) => {
  let i = 0
  while (i < a.length && a[i] === b[i]) i++
  return `"…${a.slice(Math.max(0, i - 30), i + 30)}…" became "…${b.slice(Math.max(0, i - 30), i + 30)}…"`
}

/**
 * Walks routes (open: goes to one and waits until it has drawn), pressing
 * what is on each and what each press brings up, one press deep below
 * that; the shell's own controls (outside main) once in the walk.
 */
export async function walkConfirmations(ctx: BrowserContext, page: Page, origin: string, routes: string[], open: (page: Page, path: string) => Promise<void>): Promise<Walked> {
  const found: Walked = { confirmations: [], standing: [], asked: [], atOnce: [], problems: [], presses: 0, missed: [] }
  const held: string[] = []
  const ours = (url: URL) => url.origin === origin
  await ctx.route(
    ours,
    async (route) => {
      const r = route.request()
      const path = new URL(r.url()).pathname
      if (['GET', 'HEAD', 'OPTIONS'].includes(r.method()) || UNCHANGING.some((re) => re.test(path))) return route.fallback()
      if (!PREVIEW.test(path)) held.push(`${r.method()} ${path}`)
      return route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 50300, http: 503, error: 'held by the test: nothing is changed' }) })
    },
  )
  const inflight = new Set<Request>()
  page.on('request', (r) => {
    if (!/\/api\/v1\/events/.test(r.url())) inflight.add(r)
  })
  page.on('requestfinished', (r) => inflight.delete(r))
  page.on('requestfailed', (r) => inflight.delete(r))
  const settle = async () => {
    const end = Date.now() + 4000
    for (let quiet = Date.now(); Date.now() < end; await new Promise((r) => setTimeout(r, 20))) {
      if (inflight.size > 0) quiet = Date.now()
      else if (Date.now() - quiet >= 150) break
    }
    await page.waitForLoadState('domcontentloaded')
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  }
  const list = async (mark: boolean) => {
    try {
      return await page.evaluate(controls, mark)
    } catch {
      await settle()
      return page.evaluate(controls, mark)
    }
  }
  const press = async (c: Control) => {
    found.presses++
    await page.locator(`[data-walk-id="${c.id}"]`).click({ timeout: 3000 })
    await settle()
  }
  const find = (all: Control[], s: Step) => all.find((c) => c.name === s.name && c.nth === s.nth)
  /** The route, with the presses of path made again; what is shown then, all marked as seen. */
  const reach = async (route: string, path: Step[]): Promise<Control[] | null> => {
    await open(page, route)
    await settle()
    let all = await list(true)
    for (const s of path) {
      const c = find(all, s)
      if (!c) return null
      await press(c)
      all = await list(true)
    }
    return all
  }
  const shellDone = new Set<string>()

  const explore = async (route: string, path: Step[], only?: Step[]) => {
    let all = await reach(route, path)
    if (!all) return
    if (path.length === 0) {
      for (const d of all.filter((c) => c.danger)) {
        found.standing.push(`${route}: "${d.name}"${d.disabled ? ', off until armed' : ''}`)
        if (!d.disabled) found.problems.push(`${route}: the danger button "${d.name}" acts with one press, without asking`)
      }
    }
    const targets = only ? only.map((s) => ({ ...s, inMain: true })) : all.map((c) => ({ name: c.name, nth: c.nth, inMain: c.inMain }))
    const deeper: { step: Step; only: Step[] }[] = []
    let dirty = false
    for (const t of targets) {
      if (path.length === 0 && !t.inMain) {
        if (shellDone.has(t.name)) continue
        shellDone.add(t.name)
      }
      if (dirty) {
        all = await reach(route, path)
        if (!all) return
        dirty = false
      }
      // What is shown now, all seen; the control as listed, or, when the
      // page drew it again since (an answer came), by its name.
      const pre = await list(true)
      const listed = find(all, t)
      const c = pre.find((x) => x.id === listed?.id) ?? find(pre, t)
      if (!c) found.missed.push(`${route} ${path.map((p) => p.name).join(' → ')} "${t.name}" #${t.nth}: not found again`)
      if (!c || c.disabled) continue
      const url = page.url()
      const before = await page.evaluate(state)
      const heldAt = held.length
      // Marked before the press: gone after it when the press took it away.
      await page.evaluate((id) => document.querySelector(`[data-walk-id="${id}"]`)?.setAttribute('data-walk-pressed', ''), c.id)
      try {
        await press(c)
      } catch (e) {
        found.missed.push(`${route} ${path.map((p) => p.name).join(' → ')} "${c.name}": ${String(e).split('\n')[0]}`)
        dirty = true
        continue
      }
      const after = await list(false)
      const fresh = after.filter((x) => x.fresh)
      const sent = held.slice(heldAt)
      const where = [route, ...path.map((s) => s.name), c.name].map((s) => `"${s}"`).join(' → ')
      for (const s of fresh.filter((x) => SAVE.test(x.name) && !x.disabled)) found.problems.push(`${where} brings up "${s.name}" on, with nothing changed`)
      // One shown off, to be armed (a topic's Delete, on its tab): nothing asked yet.
      for (const d of fresh.filter((x) => x.danger && x.disabled)) found.standing.push(`${where}: "${d.name}", off until armed`)
      const danger = fresh.find((x) => x.danger && !x.disabled)
      const way = fresh.find((x) => x.name === 'Cancel' && !x.disabled) ?? fresh.find((x) => WAY_BACK.test(x.name) && !x.disabled)
      if (danger) {
        if (sent.length > 0) found.problems.push(`${where} sent ${sent.join(', ')} before asking "${danger.name}"`)
        if (!way) {
          found.confirmations.push(`${where} → "${danger.name}": no way back`)
          found.problems.push(`${where} asks "${danger.name}" with no way back: no Cancel beside it`)
        } else {
          if (way.name !== 'Cancel') found.problems.push(`${where} → "${danger.name}": its way back reads "${way.name}", not Cancel`)
          const wayAt = held.length
          await press(way)
          const now = await page.evaluate(state)
          const left = (await list(false)).filter((x) => x.danger && x.fresh)
          const wrong = [
            ...(held.length > wayAt ? [`it sent ${held.slice(wayAt).join(', ')}`] : []),
            ...(left.length > 0 ? [`"${left[0].name}" is still there`] : []),
            ...(now.text !== before.text ? [`the page is not as it was: ${differ(before.text, now.text)}`] : []),
            ...(now.fields !== before.fields ? ['a field is not as it was'] : []),
          ]
          found.confirmations.push(`${where} → "${danger.name}", way back "${way.name}"${wrong.length ? `: ${wrong.join('; ')}` : ''}`)
          if (wrong.length) found.problems.push(`${where} → "${danger.name}" → "${way.name}": ${wrong.join('; ')}`)
        }
        dirty = true
        continue
      }
      if (sent.length > 0) found.atOnce.push(`${where}: ${sent.join(', ')}`)
      const verb = c.name.split(' ')[0]
      const again = fresh.find((x) => x.name !== c.name && x.name.split(' ')[0] === verb)
      if (again && sent.length === 0) found.asked.push(`${where} → "${again.name}"${way ? `, way back "${way.name}"` : ', no way back'}`)
      const still = await page.evaluate(() => !!document.querySelector('[data-walk-pressed]')).catch(() => false)
      // Anything else that went or changed (a row folded away): the next press starts again.
      const others = (xs: Control[]) => xs.filter((x) => x.id !== c.id).map((x) => x.name).join('|')
      dirty = page.url() !== url || fresh.length > 0 || sent.length > 0 || !still || others(pre) !== others(after)
      if (path.length === 0 && fresh.length > 0 && page.url() === url) deeper.push({ step: { name: c.name, nth: c.nth }, only: fresh.map((x) => ({ name: x.name, nth: x.nth })) })
      await page.evaluate(() => document.querySelector('[data-walk-pressed]')?.removeAttribute('data-walk-pressed')).catch(() => undefined)
    }
    for (const d of deeper) await explore(route, [...path, d.step], d.only)
  }

  for (const route of routes) await explore(route, [])
  await ctx.unroute(ours)
  for (const k of ['confirmations', 'standing', 'asked', 'atOnce', 'problems', 'missed'] as const) found[k] = [...new Set(found[k])]
  return found
}
