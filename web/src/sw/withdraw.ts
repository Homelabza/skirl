// SPDX-License-Identifier: AGPL-3.0-only

// Taking down the notification of a deleted or cleared message
// (internal/push/withdraw.go; what each browser allows is in
// docs/help/message-features.md#clearing-and-deleting). Pure, so it can be
// tested without a worker.

/** A deleted or cleared sequence: its notifications' tag, when, and why. */
export type Withdrawn = { tag: string; time: number; why: 'deleted' | 'cleared' }

/** What a withdrawal needs of a notification showing. */
export type Note = {
  tag: string
  /** The message's time (Unix seconds); 0 when the notification does not say. */
  time: number
}

export type Engine = 'firefox' | 'firefox-android' | 'chromium' | 'other'

/** t<topic id>:<sequence id>, as internal/push.Tag makes it. */
const TAG = /^t\d{1,19}:[-_A-Za-z0-9]{1,64}$/
const MAX = 16

type Fields = Record<string, unknown>

function obj(v: unknown): Fields | null {
  return typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Fields) : null
}

function num(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

/** A list of withdrawn sequences as a push carries it; [] for anything else. */
export function readWithdrawn(v: unknown): Withdrawn[] {
  if (!Array.isArray(v)) return []
  const out: Withdrawn[] = []
  for (const x of v.slice(0, MAX)) {
    const o = obj(x) ?? {}
    const why = o.why === 'deleted' || o.why === 'cleared' ? o.why : null
    const time = num(o.time)
    if (typeof o.tag === 'string' && TAG.test(o.tag) && time !== null && why) out.push({ tag: o.tag, time, why })
  }
  return out
}

/**
 * A withdrawal ({"skirl":{"v":1,"withdraw":[...]}}): a push that shows
 * nothing of its own. Null when the push is something else.
 */
export function parseWithdrawal(text: string | null | undefined): Withdrawn[] | null {
  if (!text) return null
  let doc: unknown
  try {
    doc = JSON.parse(text)
  } catch {
    return null
  }
  const s = obj(obj(doc)?.skirl)
  return s && typeof s.v === 'number' && 'withdraw' in s ? readWithdrawn(s.withdraw) : null
}

/**
 * A notification from its tag and data as the worker shows them ({time,
 * ...}), or as a browser made it from a declarative push ({skirl: {time}}).
 */
export function noteOf(tag: string, data: unknown): Note {
  const d = obj(data) ?? {}
  return { tag, time: num(d.time) ?? num(obj(d.skirl)?.time) ?? 0 }
}

/**
 * Whether n shows the withdrawn sequence: by its tag, or by the tag
 * an older worker gave notifications (the sequence alone). One of a
 * version sent after the withdrawal stays.
 */
export function matches(n: Note, w: Withdrawn): boolean {
  if (n.time > w.time) return false
  return n.tag === w.tag || n.tag === w.tag.slice(w.tag.indexOf(':') + 1)
}

/** The browser engine, for what a withdrawal may do. */
export function engineOf(ua: string): Engine {
  if (/iPhone|iPad|iPod|CriOS|FxiOS|EdgiOS/.test(ua)) return 'other'
  if (/Firefox\//.test(ua)) return /Android/.test(ua) ? 'firefox-android' : 'firefox'
  if (/Chrome\/|Chromium\//.test(ua)) return 'chromium'
  return 'other'
}

export type WithdrawPlan = {
  /** Indexes into the notifications showing. */
  close: number[]
  /** One to replace in place with a line saying what happened, or null. */
  replace: { index: number; why: Withdrawn['why'] } | null
}

/**
 * What a withdrawal does to the notifications showing. It closes the
 * withdrawn ones. But a push that leaves nothing of the site showing,
 * with no window of it in view, costs the site: Chromium shows a
 * notification of its own once it has counted too many, and Firefox on a
 * computer drops the subscription when its quota (16, refilled by visits)
 * runs out. There the last one is replaced in place, silently, with one
 * line instead. Firefox on Android has no such quota: it closes them.
 */
export function planWithdrawal(shown: Note[], list: Withdrawn[], engine: Engine, visible: boolean): WithdrawPlan {
  const hits: { index: number; why: Withdrawn['why'] }[] = []
  shown.forEach((n, index) => {
    const w = list.find((x) => matches(n, x))
    if (w) hits.push({ index, why: w.why })
  })
  const close = hits.map((h) => h.index)
  if (hits.length === 0 || engine === 'firefox-android' || visible || shown.length > hits.length) return { close, replace: null }
  return { close: close.slice(1), replace: hits[0] }
}

/**
 * The notifications a new one closes as it is shown (keep: its own tag):
 * those of the sequences its push names as withdrawn.
 */
export function closedBy(shown: Note[], list: Withdrawn[], keep: string): number[] {
  const out: number[] = []
  shown.forEach((n, i) => {
    if (n.tag !== keep && list.some((w) => matches(n, w))) out.push(i)
  })
  return out
}

/** The one line that stands in for a withdrawn message. */
export function withdrawnLine(why: Withdrawn['why']): string {
  return why === 'cleared' ? 'This message was marked read.' : 'This message was deleted.'
}
