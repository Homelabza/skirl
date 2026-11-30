// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import { ThemeSwitch } from '../components/ThemeSwitch.tsx'
import { Wordmark } from '../components/Wordmark.tsx'

/** The wizard mockup's frame: wordmark and theme, a lead, a panel. */
export function AuthLayout({ step, lead, children }: { step?: string; lead: ReactNode; children: ReactNode }) {
  return (
    <div className="auth">
      <header className="auth-header">
        <Wordmark />
        <div className="auth-header-end">
          {step && <span className="auth-step">{step}</span>}
          <ThemeSwitch className="auth-theme" />
        </div>
      </header>
      <main className="auth-main">
        <div className="auth-lead">{lead}</div>
        {children}
      </main>
    </div>
  )
}

/** On plain HTTP away from this machine, passwords travel unencrypted. */
export function PlainHttpWarning() {
  const { protocol, hostname } = window.location
  const local = hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '[::1]' || hostname.endsWith('.localhost')
  if (protocol !== 'http:' || local) return null
  return (
    <p className="warning" role="note">
      This connection is not encrypted: the password can be read on the way to the server.
    </p>
  )
}
