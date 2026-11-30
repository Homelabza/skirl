// SPDX-License-Identifier: AGPL-3.0-only

// Grafana for webhooks.spec.ts: a real Grafana with the snippet's webhook
// contact point provisioned, its contact-point test fired as the Test
// button does, and a real alert rule (on the bundled TestData source) that
// fires and then resolves on its own.
import { randomBytes } from 'node:crypto'
import { chmodSync, mkdirSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect } from '@playwright/test'
import type { Rendered } from '../src/topic/snippets.ts'
import type { WebhookParams, WebhookSnippet } from '../src/topic/webhookSnippets.ts'
import { IMAGES, pull, runContainer, until } from './webhookTools.ts'

type Row = { title?: string; sequence_id: string; updates?: number }

export type GrafanaContext = {
  params: WebhookParams
  containers: string[]
  secrets: string[]
  rowsUntil: (topic: string, what: string, ok: (r: Row[]) => boolean, ms?: number) => Promise<Row[]>
  fieldsOf: (r: Rendered) => Record<string, string>
}

const NAME = `skirl-e2e-grafana${process.env.SKIRL_E2E_ID ?? ''}`
const PORT = Number(process.env.SKIRL_E2E_GRAFANA_PORT ?? 18542)

const yaml = (s: string) => `'${s.replace(/'/g, "''")}'`

/** The provisioning: the snippet's contact point, a quick policy, TestData and one rule. */
function provisioning(dir: string, f: Record<string, string>) {
  // Grafana runs as its own user in the container: it must be able to read these.
  chmodSync(dir, 0o755)
  for (const d of ['alerting', 'datasources']) mkdirSync(join(dir, d), { recursive: true, mode: 0o755 })
  writeFileSync(
    join(dir, 'alerting', 'contact-points.yaml'),
    [
      'apiVersion: 1',
      'contactPoints:',
      '  - orgId: 1',
      '    name: skirl',
      '    receivers:',
      '      - uid: skirl-webhook',
      '        type: webhook',
      '        settings:',
      `          url: ${yaml(f.URL)}`,
      `          httpMethod: ${yaml(f['HTTP Method'])}`,
      `          authorization_scheme: ${yaml(f['Authorization Header - Scheme'])}`,
      `          authorization_credentials: ${yaml(f['Authorization Header - Credentials'])}`,
      '',
    ].join('\n'),
  )
  // Grafana's default policy waits 30 s and groups for 5 min; a test cannot.
  writeFileSync(
    join(dir, 'alerting', 'policies.yaml'),
    ['apiVersion: 1', 'policies:', '  - orgId: 1', '    receiver: skirl', "    group_by: ['grafana_folder', 'alertname']", '    group_wait: 1s', '    group_interval: 5s', '    repeat_interval: 1h', ''].join('\n'),
  )
  writeFileSync(
    join(dir, 'datasources', 'testdata.yaml'),
    ['apiVersion: 1', 'datasources:', '  - name: TestData', '    uid: testdata', '    type: grafana-testdata-datasource', '    access: proxy', '    isDefault: true', ''].join('\n'),
  )
  // TestData's predictable_csv_wave: 2 for 60 s, then 1 for 60 s; above 1.5 fires.
  writeFileSync(
    join(dir, 'alerting', 'rules.yaml'),
    [
      'apiVersion: 1',
      'groups:',
      '  - orgId: 1',
      '    name: skirl-e2e',
      '    folder: Servers',
      '    interval: 10s',
      '    rules:',
      '      - uid: skirl-cpu',
      '        title: High CPU',
      '        condition: C',
      '        data:',
      '          - refId: A',
      '            relativeTimeRange: {from: 300, to: 0}',
      '            datasourceUid: testdata',
      '            model:',
      '              refId: A',
      '              scenarioId: predictable_csv_wave',
      '              csvWave:',
      '                - {timeStep: 60, valuesCSV: "2,1", labels: "instance=pve-01"}',
      '          - refId: B',
      '            datasourceUid: __expr__',
      '            model: {refId: B, type: reduce, expression: A, reducer: last}',
      '          - refId: C',
      '            datasourceUid: __expr__',
      '            model:',
      '              refId: C',
      '              type: threshold',
      '              expression: B',
      '              conditions:',
      '                - evaluator: {type: gt, params: [1.5]}',
      '        noDataState: OK',
      '        execErrState: Error',
      '        for: 0s',
      '        annotations:',
      '          summary: CPU above 90% for 10 minutes',
      '        labels:',
      '          severity: critical',
      '',
    ].join('\n'),
  )
}

export async function grafanaRunner(s: WebhookSnippet, c: GrafanaContext) {
  const f = c.fieldsOf(s.render(c.params))
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-grafana-'))
  provisioning(dir, f)
  const pass = randomBytes(18).toString('base64url')
  c.secrets.push(pass)
  pull(IMAGES.grafana)
  runContainer(NAME, ['-p', `127.0.0.1:${PORT}:3000`, '-e', `GF_SECURITY_ADMIN_PASSWORD=${pass}`, '-e', `GF_SERVER_ROOT_URL=http://localhost:${PORT}/`,
    '-e', 'GF_ANALYTICS_REPORTING_ENABLED=false', '-e', 'GF_ANALYTICS_CHECK_FOR_UPDATES=false', '-e', 'GF_PLUGINS_PREINSTALL_DISABLED=true', '-v', `${dir}:/etc/grafana/provisioning:ro`], IMAGES.grafana)
  c.containers.push(NAME)
  const G = `http://127.0.0.1:${PORT}`
  const auth = `Basic ${Buffer.from(`admin:${pass}`).toString('base64')}`
  await until('Grafana', async () => (await fetch(`${G}/api/health`)).ok, 180_000)
  const topic = c.params.topic

  // The contact point's Test button: Grafana sends a test alert through the
  // stored integration, the credentials included.
  let receiver: string | undefined
  await until('the provisioned contact point', async () => {
    const res = await fetch(`${G}/apis/notifications.alerting.grafana.app/v1beta1/namespaces/default/receivers`, { headers: { Authorization: auth } })
    const list = (await res.json()) as { items?: { metadata: { name: string }; spec: { title: string } }[] }
    receiver = list.items?.find((i) => i.spec.title === 'skirl')?.metadata.name
    return receiver !== undefined
  }, 60_000)
  const res = await fetch(`${G}/apis/notifications.alerting.grafana.app/v1beta1/namespaces/default/receivers/${receiver}/test`, {
    method: 'POST',
    headers: { Authorization: auth, 'Content-Type': 'application/json' },
    body: JSON.stringify({
      integration: { uid: 'skirl-webhook', type: 'webhook', version: 'v1', settings: { url: f.URL, httpMethod: f['HTTP Method'], authorization_scheme: f['Authorization Header - Scheme'] }, secureFields: { authorization_credentials: true } },
      alert: { labels: { alertname: 'TestAlert' }, annotations: {} },
    }),
  })
  expect(res.ok, `the contact-point test: HTTP ${res.status}`).toBe(true)
  await c.rowsUntil(topic, 'the contact-point test', (r) => r.some((x) => (x.title ?? '').startsWith('TestAlert')), 60_000)

  // The rule fires within a wave (at most 2 min), then resolves a minute later.
  const fired = await c.rowsUntil(topic, 'the rule firing', (r) => r.some((x) => x.title === 'High CPU · pve-01'), 240_000)
  const seq = fired.find((x) => x.title === 'High CPU · pve-01')?.sequence_id
  const r = await c.rowsUntil(topic, 'the rule resolving', (x) => x.some((y) => y.sequence_id === seq && y.title === 'Resolved: High CPU · pve-01'), 240_000)
  // One row for the alert: the resolved message replaced the firing one.
  expect(r.filter((x) => (x.title ?? '').includes('High CPU')).length).toBe(1)
}
