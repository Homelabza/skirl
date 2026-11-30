// SPDX-License-Identifier: AGPL-3.0-only

// What a sign-out leaves of the person in this browser (docs/specs/SEC3.md,
// A1; SEC1 DEV2). The server keeps nothing of theirs in the browser's HTTP
// cache: every answer that carries anyone's data, files included, is
// no-store. It used to ask the browser to drop its cache as well
// (Clear-Site-Data: "cache"), but Chromium holds that answer until it has
// looked at every entry of the whole cache, every site's, which took
// minutes on a big profile. So the app forgets, without waiting, what it
// keeps itself:
//
// - the notifications shown and the app badge (push/client.ts, clearShown);
// - the http action buttons' "Always allow" choices, which the page and
//   the service worker keep in Cache Storage (lib/allowedActions.ts);
// - and a page of this person's left in the browser's back/forward cache
//   (a whole earlier page, kept frozen when the tab went to another site)
//   shows nothing when Back brings it back after the sign-out: it goes to
//   the sign-in screen at once (guardBackForward).
//
// The push subscription stays, as it did: the server ended this browser's
// device with the session (DEV1), and the same person signing in again
// gets notifications back without being asked (push/usePush.ts).

import { clearShown } from '../push/client.ts'
import { forgetAllowances } from '../lib/allowedActions.ts'

/** localStorage: when this browser last signed out (ms), for pages in the back/forward cache. */
export const SIGNED_OUT_KEY = 'skirl.signed-out-at'

type Storage = Pick<globalThis.Storage, 'getItem' | 'setItem'>

/** The last sign-out's mark; undefined when storage cannot be read. */
export function signOutMark(storage: Storage | undefined = safeStorage()): string | null | undefined {
  try {
    return storage ? storage.getItem(SIGNED_OUT_KEY) : undefined
  } catch {
    return undefined
  }
}

/** Notes a sign-out, so that a page frozen before it does not come back. */
export function markSignedOut(storage: Storage | undefined = safeStorage(), now = Date.now()) {
  try {
    storage?.setItem(SIGNED_OUT_KEY, String(now))
  } catch {
    /* storage blocked: guardBackForward then sends every restored page to sign in */
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage
  } catch {
    return undefined
  }
}

/** Forgets what the app keeps of the person in this browser; never fails, never waits on the server. */
export async function forgetHere(): Promise<void> {
  await Promise.all([clearShown().catch(() => undefined), forgetAllowances().catch(() => undefined)])
}

type PageEvents = Pick<Window, 'addEventListener'>
type Restored = { persisted: boolean }

/**
 * A page this browser froze in its back/forward cache, brought back after a
 * sign-out (here or in another tab), shows nothing and goes to the sign-in
 * screen: hidden in the same task as the restore, before it is drawn.
 * Without readable storage every restored page goes there.
 */
export function guardBackForward(win: PageEvents, leave: () => void, mark: () => string | null | undefined = () => signOutMark()) {
  let atHide: string | null | undefined
  win.addEventListener('pagehide', (e) => {
    if ((e as unknown as Restored).persisted) atHide = mark()
  })
  win.addEventListener('pageshow', (e) => {
    if (!(e as unknown as Restored).persisted) return
    const now = mark()
    if (now === undefined || now !== atHide) leave()
  })
}
