// SPDX-License-Identifier: AGPL-3.0-only

// Registers /sw.js, keeps it up to date, and tells the app when a new
// version of the page is there. Only in a production build: the dev
// server does not serve the worker.
//
// The worker updates whenever Skirl is opened (docs/specs/T5.md, section
// 2): at start, and when the app is shown again after a while (a Home
// Screen app brought back is not a navigation, so the browser does not
// look by itself). A new worker takes over at once when the one running is
// not this page's build, or the server said this device's is old;
// otherwise "New version — reload" offers it, as before. Taking over at
// once is safe: the files under /assets/ have content-hashed names, so any
// worker serves the same bytes for a name, and each build's caches carry
// its build in their name, so the new one never reads the old one's.

declare const __SKIRL_BUILD__: string

/** This page's build: the id the worker of the same build answers with ("" in tests). */
export const PAGE_BUILD: string = typeof __SKIRL_BUILD__ === 'string' ? __SKIRL_BUILD__ : ''

/** How long a worker has to say its build. */
const ASK_MS = 3_000
/** A tab hidden longer than this looks for a new worker when shown again. */
export const RECHECK_AFTER = 60_000

type Listener = () => void
const listeners = new Set<Listener>()
/** The page is older than the worker (or a worker waits to take over): offer a reload. */
let offered = false
let waiting: ServiceWorker | null = null
let reg: ServiceWorkerRegistration | null = null
/** The server said this device's worker is old: the next one takes over at once. */
let needsUpdate = false
/** Reload once the waiting worker took over (the prompt's Reload). */
let reloadOnChange = false

function announce(w: ServiceWorker | null) {
  waiting = w
  offered = true
  for (const l of listeners) l()
}

/** Calls l when a new version of the page is there (at once, if it already is). */
export function onUpdate(l: Listener): () => void {
  listeners.add(l)
  if (offered) l()
  return () => listeners.delete(l)
}

/** Asks a worker its build (docs/specs/T5.md, contract 5); null when it does not answer in time, as an older one does not. */
export function askBuild(w: ServiceWorker | null | undefined, ms = ASK_MS): Promise<string | null> {
  if (!w) return Promise.resolve(null)
  return new Promise((resolve) => {
    const ch = new MessageChannel()
    const done = (build: string | null) => {
      clearTimeout(late)
      ch.port1.close()
      resolve(build)
    }
    const late = setTimeout(() => done(null), ms)
    ch.port1.onmessage = (e: MessageEvent<{ build?: unknown } | null>) => done(typeof e.data?.build === 'string' && e.data.build ? e.data.build : null)
    try {
      w.postMessage({ type: 'skirl-version' }, [ch.port2])
    } catch {
      done(null)
    }
  })
}

/**
 * Whether a newly installed worker takes over without waiting for every
 * tab to close: when the server said this device's worker is old, or the
 * running one is not this page's build (null: it did not say, so it is
 * older than this page).
 */
export function takeOverAtOnce(running: string | null, page: string, serverSaysOld: boolean): boolean {
  return serverSaysOld || running !== page
}

/** A worker that installed and waits. */
async function installed(w: ServiceWorker) {
  if (takeOverAtOnce(await askBuild(reg?.active), PAGE_BUILD, needsUpdate)) {
    w.postMessage({ type: 'skirl-skip-waiting' })
    return // controllerChanged decides whether the page should reload
  }
  announce(w)
}

/** A new worker controls this page: the prompt's Reload, or offer one when this page is older than it. */
async function controllerChanged() {
  if (reloadOnChange) {
    window.location.reload()
    return
  }
  const build = await askBuild(navigator.serviceWorker.controller)
  if (build && build !== PAGE_BUILD) announce(null)
}

function update(r: ServiceWorkerRegistration | null) {
  if (r?.active) void r.update().catch(() => undefined)
}

function watchVisibility() {
  let hiddenAt = document.visibilityState === 'hidden' ? Date.now() : 0
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') {
      hiddenAt = Date.now()
      return
    }
    if (hiddenAt && Date.now() - hiddenAt > RECHECK_AFTER) update(reg)
    hiddenAt = 0
  })
}

export function registerWorker() {
  if (!('serviceWorker' in navigator) || !import.meta.env.PROD || !window.isSecureContext) return
  navigator.serviceWorker.addEventListener('controllerchange', () => void controllerChanged())
  void navigator.serviceWorker
    .register('/sw.js', { scope: '/' })
    .then((r) => {
      reg = r
      // A version already waiting (installed while this page was closed).
      if (r.waiting && navigator.serviceWorker.controller) void installed(r.waiting)
      r.addEventListener('updatefound', () => {
        const w = r.installing
        w?.addEventListener('statechange', () => {
          // installed with a controller: an update, not the first install.
          if (w.state === 'installed' && navigator.serviceWorker.controller) void installed(w)
        })
      })
      update(r)
      watchVisibility()
    })
    .catch(() => {
      /* no worker: the app works, without push and offline start */
    })
}

/** The server says this device's worker is old (needs_update): look for the new one, which takes over at once. */
export function updateSoon() {
  needsUpdate = true
  if (reg?.waiting) reg.waiting.postMessage({ type: 'skirl-skip-waiting' })
  else update(reg)
}

/** Waits until w is active (true) or gone or late (false), telling it to take over once installed. */
function activation(w: ServiceWorker, ms: number): Promise<boolean> {
  return new Promise((resolve) => {
    const check = () => {
      if (w.state === 'installed') w.postMessage({ type: 'skirl-skip-waiting' })
      if (w.state === 'activated') done(true)
      else if (w.state === 'redundant') done(false)
    }
    const done = (ok: boolean) => {
      clearTimeout(late)
      w.removeEventListener('statechange', check)
      resolve(ok)
    }
    const late = setTimeout(() => done(false), ms)
    w.addEventListener('statechange', check)
    check()
  })
}

/** "Check this device": looks for a new worker now and lets it take over at once; whether one did. */
export async function updateNow(ms = 15_000): Promise<boolean> {
  if (!('serviceWorker' in navigator)) return false
  const r = reg ?? (await navigator.serviceWorker.getRegistration('/')) ?? null
  if (!r) return false
  needsUpdate = true
  await r.update().catch(() => undefined)
  const w = r.installing ?? r.waiting
  return w ? activation(w, ms) : false
}

/** The build of the worker that runs this app; null when it does not say, 'none' when there is none. */
export async function runningBuild(ms = ASK_MS): Promise<string | null | 'none'> {
  if (!('serviceWorker' in navigator)) return 'none'
  const r = await navigator.serviceWorker.getRegistration('/')
  if (!r?.active) return 'none'
  return askBuild(r.active, ms)
}

/** Lets the waiting version take over, then reloads into it; a page older than its worker just reloads. */
export function applyUpdate() {
  if (!waiting) {
    window.location.reload()
    return
  }
  reloadOnChange = true
  waiting.postMessage({ type: 'skirl-skip-waiting' })
}
