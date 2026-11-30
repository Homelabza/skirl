// SPDX-License-Identifier: AGPL-3.0-only

// What push.spec.ts reads back from a page and from the fake push service.

import type { Page } from '@playwright/test'
import type { Pushed } from './fakepush.ts'

/** The delivery rows of a message: "received" once the worker's receipt came. */
export async function deliveryStates(page: Page, id: string): Promise<string[]> {
  return (await (await page.request.get(`/api/v1/messages/${id}/deliveries`)).json()).map((d: { status: string }) => d.status)
}

/**
 * The titles of the notifications shown with this tag. Asked without
 * getNotifications' tag filter: in Chromium the filtered lookup can lag
 * behind a notification already shown and listed (seen on Linux: listed
 * at 20 ms, found by its tag only at 279 ms; in CI the M4 test once waited
 * out its 5 seconds on it).
 */
export async function shownTitles(page: Page, tag: string): Promise<string[]> {
  return page.evaluate(async (t) => (await (await navigator.serviceWorker.ready).getNotifications()).filter((n) => n.tag === t).map((n) => n.title), tag)
}

/** A push's notification tag: t<topic id>:<sequence>. */
export function tagOf(p: Pushed): string {
  return (p.payload as { notification: { tag: string } }).notification.tag
}

/** A push's receipt token (the fake push service decrypted it). Never printed. */
export function receiptOf(p: Pushed): string {
  return (p.payload as { notification: { data: { skirl: { receipt: string } } } }).notification.data.skirl.receipt
}
