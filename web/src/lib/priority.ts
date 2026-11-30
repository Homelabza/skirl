// SPDX-License-Identifier: AGPL-3.0-only

// The one place a priority is named (RC1 review). Each of ntfy's five
// levels has one name, ntfy's own (min, low, default, high, urgent; ntfy's
// max is urgent too), written as a name: "Min" to "Urgent". With its
// number it reads "4 High": the number, a space, the name. The app, Help
// and the commands say it no other way; tools/wording.test.ts fails on
// another form anywhere in the app or Help (cmd/skirl/wording_test.go in
// what the server and the commands print).

const NAMES = { 1: 'Min', 2: 'Low', 3: 'Default', 4: 'High', 5: 'Urgent' } as const

/** The five priorities, lowest first. */
export const PRIORITIES = [1, 2, 3, 4, 5] as const

/** A message without a priority counts as 3, as in ntfy. */
export function effectivePriority(p: number | undefined): number {
  return p !== undefined && p >= 1 && p <= 5 ? Math.trunc(p) : 3
}

/** The name alone: "High". Not exported: the app shows a name with its number, or as statusText does. */
function priorityName(p: number | undefined): string {
  return NAMES[effectivePriority(p) as keyof typeof NAMES]
}

/** The number and the name: "4 High". A choice in a list says this. */
export function priorityText(p: number | undefined): string {
  return `${effectivePriority(p)} ${priorityName(p)}`
}

/** The square's label: "Priority 4 High". */
export function priorityLabel(p: number | undefined): string {
  return `Priority ${priorityText(p)}`
}

/** Urgent filter and counts: priority 4 and 5. */
export const URGENT_FROM = 4

/** "Urgent · unread", "High", "Unread", or nothing. */
export function statusText(m: { priority?: number; read: boolean }): string {
  const parts: string[] = []
  const p = effectivePriority(m.priority)
  if (p >= 4) parts.push(priorityName(p))
  if (!m.read) parts.push(parts.length ? 'unread' : 'Unread')
  return parts.join(' · ')
}
