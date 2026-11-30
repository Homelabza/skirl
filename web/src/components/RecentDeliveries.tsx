// SPDX-License-Identifier: AGPL-3.0-only

import { useRecentDeliveries } from '../api/setup.ts'
import { formatTime } from '../lib/time.ts'
import { deliverySentence } from '../setup/sentences.ts'

function Time({ unix }: { unix: number }) {
  const t = formatTime(unix)
  return (
    <time className="mono small dim" dateTime={t.iso} title={t.full}>
      {t.label}
    </time>
  )
}

export function RecentDeliveries() {
  const recent = useRecentDeliveries()
  return (
    <section className="diag-section" aria-labelledby="recent-h">
      <div className="diag-bar">
        <h2 className="section-title" id="recent-h">
          Recent deliveries
        </h2>
      </div>
      {recent.data && recent.data.length === 0 && <p className="muted">No message has been pushed to a device yet.</p>}
      <ul className="recent-list">
        {recent.data?.map((d) => (
          <li key={d.id} className="recent-item">
            <Time unix={d.time} />
            <span className="mono small recent-topic">{d.topic}</span>
            <span>{deliverySentence(d)}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
