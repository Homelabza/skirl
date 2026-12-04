// SPDX-License-Identifier: AGPL-3.0-only

import { Link } from 'react-router'
import { useOverview } from '../api/manage.ts'
import { useAdminDevices, useLastDiagnostics } from '../api/setup.ts'
import { QueryError } from '../components/QueryError.tsx'
import { StatusIcon } from '../components/StatusIcon.tsx'
import { ago } from '../lib/ago.ts'
import { errorText } from '../lib/errors.ts'
import { useNow } from '../lib/useNow.ts'
import { serverVerdict, statusLook } from '../setup/serverChecks.ts'
import { AdminPage } from './AdminPage.tsx'
import { approxDuration, SECOND_MS } from '../lib/duration.ts'
import { bytes, devicesText, plural, sum } from './format.ts'

/** Admin → Overview: the figures from /admin/overview. */
export function Overview() {
  const o = useOverview()
  if (!o.data) {
    return (
      <AdminPage title="Overview">
        <p className="diag-body muted">{o.isError ? errorText(o.error) : 'Loading…'}</p>
      </AdminPage>
    )
  }
  const d = o.data
  const version = d.version ? `Skirl ${d.version}` : 'Skirl'
  const sent24 = d.deliveries_24h
  const failed24 = (sent24.failed ?? 0) + (sent24.skipped ?? 0)
  const cards = [
    { label: 'People', title: plural(d.users, 'person', 'people'), sub: <Link to="/admin/people">Manage people</Link> },
    { label: 'Topics', title: plural(d.topics, 'topic', 'topics'), sub: <Link to="/admin/topics">All topics</Link> },
    { label: 'Devices', title: plural(sum(d.devices), 'device', 'devices'), sub: devicesText(d.devices) },
    { label: 'Messages', title: `${d.messages_24h} today`, sub: `${d.messages_7d} in 7 days` },
    {
      label: 'Deliveries',
      title: `${sum(sent24)} today`,
      sub: `${sent24.received ?? 0} received, ${failed24} not sent or failed · ${sum(d.deliveries_7d)} in 7 days`,
    },
    // What grouping repeats saved (RC7): the alerts devices did not make, and the repeats that joined a notification.
    ...(d.grouping_24h
      ? [
          {
            label: 'Grouping',
            title: `${plural(d.grouping_24h.saved, 'fewer alert', 'fewer alerts')} in the last 24 hours`,
            sub: `${plural(d.grouping_24h.repeats, 'repeat', 'repeats')} grouped with the notification already showing`,
          },
        ]
      : []),
  ]
  return (
    <AdminPage title="Overview" sub={`${version} · up ${approxDuration(d.uptime_seconds * SECOND_MS)} · database ${bytes(d.database_bytes)}`}>
      <DiagnosticsLine />
      <QueryError query={o} />
      <section className="diag-cards" aria-label="Figures">
        {cards.map((c) => (
          <div key={c.label} className="diag-card">
            <div className="diag-card-label">
              <span>{c.label}</span>
            </div>
            <span className="diag-card-title">{c.title}</span>
            <span className="diag-card-sub">{c.sub}</span>
          </div>
        ))}
      </section>
      <div className="diag-body">
        <section className="diag-section" aria-labelledby="busiest-h">
          <div className="diag-bar">
            <h2 className="section-title" id="busiest-h">
              Busiest topics
            </h2>
            <span className="muted small">messages in the last 7 days</span>
          </div>
          {d.busiest.length === 0 ? (
            <p className="empty">No messages in the last 7 days.</p>
          ) : (
            <ol className="busy-list">
              {d.busiest.map((b) => (
                <li key={b.name} className="busy-item">
                  <Link className="mono" to={`/topics/${encodeURIComponent(b.name)}`}>
                    {b.name}
                  </Link>
                  <span className="mono small">{b.messages}</span>
                </li>
              ))}
            </ol>
          )}
        </section>
        {d.commit && (
          <p className="muted small mono">
            {d.commit.slice(0, 12)}
            {d.built_at ? ` · built ${d.built_at}` : ''}
          </p>
        )}
      </div>
    </AdminPage>
  )
}

/**
 * The Diagnostics summary, linking there: the verdict Diagnostics' own
 * headline starts with, from the same run (setup/serverChecks.ts). A run
 * older than half an hour is never shown as current: opening the page has
 * started a new one, and the line says so until it ends (docs/specs/T1a.md,
 * section 2). Its icon and mark are those its checks' cards have there
 * (statusLook).
 */
function DiagnosticsLine() {
  const last = useLastDiagnostics()
  const devices = useAdminDevices()
  const now = useNow(30_000)
  const v = serverVerdict(last.data, devices.data?.not_receiving ?? 0, now)
  const run = v.checks ? last.data?.last : null
  const checking = !!last.data?.running
  const text = [v.text, run ? `Checked ${ago(run.at, now)}${checking ? ', checking again…' : '.'}` : ''].filter(Boolean).join(' ')
  const look = statusLook(v.status)
  return (
    <p className={`overview-diag${look.problem ? ' is-problem' : ''}`}>
      <StatusIcon kind={look.icon} />
      <span>{text}</span>
      <Link to="/admin/diagnostics">Open Diagnostics</Link>
    </p>
  )
}
