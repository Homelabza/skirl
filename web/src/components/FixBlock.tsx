// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { caddyFull, type Fix, nginxFull, type Snippet, traefikFull } from '../setup/fixes.ts'
import { CopyButton } from './CopyButton.tsx'

function SnippetBox({ s }: { s: Snippet }) {
  return (
    <div className="code-block fix-snippet">
      <div className="code-head">
        <span className="mono dim">{s.title}</span>
        <CopyButton text={s.text} />
      </div>
      <pre className="code" tabIndex={0}>
        {s.text}
      </pre>
    </div>
  )
}

/** A fix: the note, the snippets with Copy, and the full example on demand. */
export function FixBlock({ fix, hostname }: { fix: Fix; hostname: string }) {
  const [full, setFull] = useState(false)
  return (
    <div className="fix">
      {fix.note && <p className="fix-note">{fix.note}</p>}
      {fix.snippets.map((s) => (
        <SnippetBox key={s.title} s={s} />
      ))}
      {fix.must && <AnyProxy hostname={hostname} must={fix.must} />}
      {fix.full &&
        (full || fix.snippets.length === 0 ? (
          <SnippetBox s={fix.full} />
        ) : (
          <button type="button" className="btn btn-ghost btn-small fix-more" onClick={() => setFull(true)}>
            Show full example
          </button>
        ))}
    </div>
  )
}

const TABS = [
  { id: 'nginx', label: 'nginx', snippet: () => nginxFull() },
  { id: 'caddy', label: 'Caddy', snippet: (h: string) => caddyFull(h) },
  { id: 'traefik', label: 'Traefik', snippet: (h: string) => traefikFull(h) },
] as const

/** An unknown proxy: what any proxy must do, and the three examples. */
function AnyProxy({ hostname, must }: { hostname: string; must: string[] }) {
  const [tab, setTab] = useState<(typeof TABS)[number]['id']>('nginx')
  const current = TABS.find((t) => t.id === tab) ?? TABS[0]
  return (
    <>
      <p className="fix-note">Whatever the proxy, it must:</p>
      <ul className="fix-must">
        {must.map((m) => (
          <li key={m}>{m}</li>
        ))}
      </ul>
      <div className="segmented fix-tabs" role="group" aria-label="Example for">
        {TABS.map((t) => (
          <button key={t.id} type="button" aria-pressed={t.id === tab} onClick={() => setTab(t.id)}>
            {t.label}
          </button>
        ))}
      </div>
      <SnippetBox s={current.snippet(hostname)} />
    </>
  )
}
