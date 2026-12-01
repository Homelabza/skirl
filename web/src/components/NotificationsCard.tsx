// SPDX-License-Identifier: AGPL-3.0-only

import { LearnMore } from './LearnMore.tsx'
import { lazy, Suspense, useState } from 'react'
import { useTestDevice } from '../api/push.ts'
import { useMe } from '../api/queries.ts'
import { ago } from '../lib/ago.ts'
import { errorText } from '../lib/errors.ts'
import { readFlag, setFlag } from '../lib/flags.ts'
import { browserEnv } from '../push/client.ts'
import { platformOf, unblockSteps } from '../push/state.ts'
import { refreshLocal, usePush } from '../push/usePush.ts'
import { useNow } from '../lib/useNow.ts'
import { PrioritySquare } from './PrioritySquare.tsx'
import { StatusIcon } from './StatusIcon.tsx'

// Check this device loads when the card shows it, not with every first
// visit (e2e/firstload.spec.ts keeps the first load's bytes in a budget).
const SelfTest = lazy(() => import('./SelfTest.tsx').then((m) => ({ default: m.SelfTest })))

/**
 * "Notifications on this device": exactly one of six states, each with
 * plain wording and one action (docs/specs/M4.md, section 7).
 */
export function NotificationsCard() {
  const push = usePush()
  const me = useMe()
  // "This is a shared computer": the next person would see them (docs/specs/SEC2.md).
  if (me.data?.session?.kind === 'shared') return <SharedComputer />
  return (
    <section className="notify-card" id="notifications" aria-labelledby="notify-h">
      {push.state === 'needs-https' && <NeedsHttps />}
      {push.state === 'install' && <InstallGuide />}
      {push.state === 'unsupported' && <Unsupported />}
      {push.state === 'ask' && <Ask push={push} />}
      {push.state === 'blocked' && <Blocked standalone={push.standalone} />}
      {push.state === 'on' && <On push={push} />}
      {(push.state === 'on' || push.state === 'ask' || push.state === 'blocked') && (
        <Suspense fallback={null}>
          <SelfTest />
        </Suspense>
      )}
      <p className="muted small notify-help">
        How notifications reach phones and browsers, and what “received” means. <LearnMore page="phones" />
      </p>
    </section>
  )
}

type Push = ReturnType<typeof usePush>

function SharedComputer() {
  return (
    <section className="notify-card" id="notifications" aria-labelledby="notify-h">
      <div className="notify-plain">
        <h2 className="notify-title" id="notify-h">
          No notifications on a shared computer.
        </h2>
        <p className="muted">
          You signed in with “This is a shared computer”, so this browser gets no notifications: the next person here would see them. Sign in
          without it on a computer of your own to turn them on.
        </p>
      </div>
      <p className="muted small notify-help">
        How notifications reach phones and browsers, and what “received” means. <LearnMore page="phones" />
      </p>
    </section>
  )
}

function NeedsHttps() {
  return (
    <div className="notify-plain">
      <h2 className="notify-title" id="notify-h">
        Notifications need HTTPS.
      </h2>
      <p className="muted">
        Browsers deliver push notifications only to sites served over HTTPS (or opened on this computer as localhost). Serve Skirl through an
        HTTPS proxy to turn them on.
      </p>
    </div>
  )
}

function Unsupported() {
  return (
    <div className="notify-plain">
      <h2 className="notify-title" id="notify-h">
        This browser cannot receive notifications.
      </h2>
      <p className="muted">Push notifications work in Chrome, Edge, Firefox and Safari. Open Skirl in one of them to turn them on.</p>
    </div>
  )
}

const STEPS: [string, string, 'share' | 'add' | 'switch' | 'tap' | 'app'][] = [
  ['Tap Share', "In Safari's toolbar", 'share'],
  ['Choose Add to Home Screen', "Scroll the list if you don't see it", 'add'],
  ['Leave "Open as Web App" on', 'It is on unless you switch it off', 'switch'],
  ['Tap Add', 'Top right of the sheet', 'tap'],
  ['Open Skirl from your Home Screen', 'Sign in there if it asks, then allow notifications', 'app'],
]

/** iPhone or iPad in Safari: only a Home Screen app gets notifications. */
function InstallGuide() {
  const [hidden, setHidden] = useState(() => readFlag('skirl.install-guide-hidden'))
  if (hidden) {
    return (
      <div className="notify-plain">
        <h2 className="notify-title" id="notify-h">
          Notifications are off in Safari.
        </h2>
        <p className="muted">iPhones and iPads deliver notifications only to apps on the Home Screen.</p>
        <div>
          <button type="button" className="btn btn-outline" onClick={() => (setFlag('skirl.install-guide-hidden', false), setHidden(false))}>
            Show how to add it
          </button>
        </div>
      </div>
    )
  }
  return (
    <div className="notify-guide">
      <div className="notify-lead">
        <h2 className="notify-big" id="notify-h">
          Put this on your Home Screen.
        </h2>
        <p className="muted">iPhones deliver notifications only to Home Screen apps, not to Safari tabs.</p>
      </div>
      <ol className="install-steps">
        {STEPS.map(([title, hint, icon], i) => (
          <li key={title} className="install-step">
            <span className={`install-num${i === 0 ? ' is-first' : ''}`} aria-hidden="true">
              {i + 1}
            </span>
            <span className="install-text">
              <span className="install-title">{title}</span>
              <span className="install-hint">{hint}</span>
            </span>
            <StepIcon kind={icon} />
          </li>
        ))}
      </ol>
      <button type="button" className="btn btn-outline btn-tall" onClick={() => (setFlag('skirl.install-guide-hidden', true), setHidden(true))}>
        Keep using it in Safari without alerts
      </button>
    </div>
  )
}

function StepIcon({ kind }: { kind: 'share' | 'add' | 'switch' | 'tap' | 'app' }) {
  if (kind === 'app') {
    return (
      <span className="install-app" aria-hidden="true">
        <span />
      </span>
    )
  }
  return (
    <svg className="install-icon" width="24" height="24" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      {kind === 'share' && (
        <>
          <path d="M12 15V3.5M8 7l4-4 4 4" />
          <path d="M7 11H5.5v9.5h13V11H17" />
        </>
      )}
      {kind === 'add' && (
        <>
          <rect x="4" y="4" width="16" height="16" rx="3" />
          <path d="M12 8.5v7M8.5 12h7" />
        </>
      )}
      {kind === 'switch' && (
        <>
          <rect x="3" y="7" width="18" height="10" rx="5" />
          <circle cx="16" cy="12" r="3" />
        </>
      )}
      {kind === 'tap' && <path d="M5 12.5l4.5 4.5L19 7.5" />}
    </svg>
  )
}

/** Permission not asked yet (or granted, with this device turned off). */
function Ask({ push }: { push: Push }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const test = useTestDevice()
  const granted = browserEnv().permission === 'granted'
  const allow = () => {
    setError('')
    setBusy(true)
    push
      .turnOn()
      .then((d) => test.mutate(d.id))
      .catch((err: unknown) => setError(err instanceof Error && err.name === 'PermissionRefused' ? '' : errorText(err)))
      .finally(() => setBusy(false))
  }
  return (
    <div className="notify-allow">
      {push.standalone && (
        <span className="installed-note">
          <StatusIcon kind="ok" />
          Installed
        </span>
      )}
      <div className="notify-lead">
        <h2 className="notify-big" id="notify-h">
          {push.stale ? 'This device stopped receiving.' : push.standalone ? 'One tap left.' : 'Get alerts on this device.'}
        </h2>
        <p className="muted">
          {push.stale
            ? "The browser's push registration is gone. Turn notifications on again to get a new one."
            : 'Allow notifications so alerts reach this device when Skirl is closed.'}
        </p>
      </div>
      <div className="example">
        <span className="field-label">What an alert looks like</span>
        <div className="example-alert">
          <PrioritySquare priority={5} />
          <div className="example-body">
            <div className="example-meta">
              <span className="example-topic">alerts-uptime</span>
              <span className="example-time">now</span>
            </div>
            <span className="example-title">Mail server: SMTP port 25 not responding</span>
            <span className="example-text">3 failed checks from 2 probes.</span>
          </div>
        </div>
      </div>
      <ul className="notify-points">
        <li>You choose which topics can alert you.</li>
        <li>Mute a topic, or set the lowest priority that alerts you, on the topic's page.</li>
      </ul>
      <div className="notify-actions">
        <button type="button" className="btn btn-primary btn-cta" disabled={busy} onClick={allow}>
          {busy ? 'Turning on…' : granted ? 'Turn on notifications' : 'Allow notifications'}
        </button>
        <span className="notify-after">Then we send a test so you can see it arrive.</span>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
      </div>
    </div>
  )
}

function Blocked({ standalone }: { standalone: boolean }) {
  return (
    <div className="notify-plain">
      <h2 className="notify-title" id="notify-h">
        <StatusIcon kind="failed" />
        Notifications are blocked for this site.
      </h2>
      <p className="muted">{unblockSteps(platformOf(navigator.userAgent, navigator.maxTouchPoints), standalone)}</p>
      <div>
        <button type="button" className="btn btn-outline" onClick={() => void refreshLocal()}>
          Check again
        </button>
      </div>
    </div>
  )
}

function On({ push }: { push: Push }) {
  const test = useTestDevice()
  const now = useNow(1000)
  const [busy, setBusy] = useState(false)
  const [sentAt, setSentAt] = useState(0)
  const d = push.device
  const received = d?.last_received_at
  return (
    <div className="notify-plain">
      <h2 className="notify-title" id="notify-h">
        <StatusIcon kind="ok" />
        This device is receiving.
      </h2>
      <p className="muted">
        {received ? `Last notification arrived ${ago(received, now)}.` : 'No notification has arrived here yet. Send a test to check.'}
      </p>
      <div className="notify-buttons">
        <button
          type="button"
          className="btn btn-primary"
          disabled={!d || test.isPending}
          onClick={() => {
            if (!d) return
            setSentAt(Math.floor(Date.now() / 1000))
            test.mutate(d.id)
          }}
        >
          {test.isPending ? 'Sending…' : 'Send a test'}
        </button>
        <button
          type="button"
          className="btn btn-outline"
          disabled={busy}
          onClick={() => {
            setBusy(true)
            void push.turnOff().finally(() => setBusy(false))
          }}
        >
          Turn off
        </button>
      </div>
      <p className="form-status" role="status" aria-live="polite">
        {test.isError ? errorText(test.error) : test.data ? testProgress(test.data, sentAt, received ?? 0, now) : ''}
      </p>
    </div>
  )
}

/** How long "Send a test" waits for the receipt. */
const RECEIPT_WAIT = 20

/** Sent, then received: the receipt is the device's last_received_at. */
function testProgress(row: { status: string; reason?: string }, sentAt: number, received: number, now: Date): string {
  if (row.status === 'failed') return `The push service refused it (${row.reason}).`
  if (row.status === 'skipped') return `Not sent: ${row.reason}.`
  if (received >= sentAt - 1) return 'Sent → received: the test arrived on this device.'
  if (now.getTime() / 1000 - sentAt < RECEIPT_WAIT) return 'Sent. Waiting for this device to confirm it…'
  return 'Sent, but no receipt came within 20 seconds. On a computer the browser must be running; on a phone, check that notifications are allowed for Skirl.'
}
