// SPDX-License-Identifier: AGPL-3.0-only

// One sample per built-in template, for Admin → Templates' preview: the body
// and headers each tool sends, cut down (docs/specs/M6c.md, section 4).

export type Sample = { body: unknown; headers: Record<string, string> }

export const SAMPLES: Record<string, Sample> = {
  alertmanager: {
    headers: {},
    body: {
      version: '4',
      groupKey: '{}:{alertname="DiskAlmostFull"}',
      status: 'firing',
      receiver: 'skirl',
      commonLabels: { alertname: 'DiskAlmostFull', severity: 'critical', instance: 'nas01:9100' },
      externalURL: 'http://alertmanager.example:9093',
      alerts: [
        {
          status: 'firing',
          labels: { alertname: 'DiskAlmostFull', instance: 'nas01:9100', severity: 'critical' },
          annotations: { summary: 'Volume 2 is at 91%', description: '/volume2 has 412 GB free of 4.6 TB.' },
          startsAt: '2026-11-25T21:52:00Z',
          endsAt: '0001-01-01T00:00:00Z',
          generatorURL: 'http://prometheus.example:9090/graph?g0.expr=disk',
        },
      ],
    },
  },
  grafana: {
    headers: {},
    body: {
      receiver: 'skirl',
      status: 'firing',
      groupKey: '{}:{alertname="High CPU"}',
      commonLabels: { alertname: 'High CPU', instance: 'pve-01' },
      externalURL: 'https://grafana.example/',
      alerts: [
        {
          status: 'firing',
          labels: { alertname: 'High CPU', instance: 'pve-01' },
          annotations: { summary: 'CPU above 90% for 10 minutes' },
          valueString: "[ var='A' labels={instance=pve-01} value=93.4 ]",
          dashboardURL: 'https://grafana.example/d/xyz',
          panelURL: 'https://grafana.example/d/xyz?viewPanel=4',
          silenceURL: 'https://grafana.example/alerting/silence/new',
        },
      ],
      title: '[FIRING:1] High CPU',
      message: 'CPU above 90% for 10 minutes',
    },
  },
  github: {
    headers: { 'X-GitHub-Event': 'push' },
    body: {
      ref: 'refs/heads/main',
      deleted: false,
      compare: 'https://github.com/example/app/compare/1a2b3c4...5d6e7f8',
      pusher: { name: 'ann' },
      commits: [
        { id: '5d6e7f8a9b', message: 'Fix the login redirect\n\nIt looped.' },
        { id: '4c3b2a1f0e', message: 'Add a test for it' },
      ],
      repository: { name: 'app', full_name: 'example/app', html_url: 'https://github.com/example/app' },
      sender: { login: 'ann' },
    },
  },
  gitea: {
    headers: { 'X-Gitea-Event': 'push' },
    body: {
      ref: 'refs/heads/main',
      compare_url: 'https://git.example/ann/app/compare/1a2b3c4...5d6e7f8',
      commits: [{ id: '5d6e7f8a9b', message: 'Fix the login redirect\n' }],
      pusher: { login: 'ann', username: 'ann' },
      repository: { name: 'app', full_name: 'ann/app', html_url: 'https://git.example/ann/app' },
    },
  },
  gitlab: {
    headers: { 'X-Gitlab-Event': 'Pipeline Hook' },
    body: {
      object_kind: 'pipeline',
      object_attributes: { id: 31, ref: 'main', status: 'failed', url: 'https://gitlab.example/ann/app/-/pipelines/31' },
      user: { username: 'ann' },
      project: { id: 15, name: 'app', path_with_namespace: 'ann/app', web_url: 'https://gitlab.example/ann/app' },
      commit: { title: 'Fix the login redirect' },
    },
  },
  slack: {
    headers: {},
    body: {
      text: 'Backup report',
      attachments: [
        {
          color: 'danger',
          title: 'Backup of pve-01 failed',
          title_link: 'https://backup.example/jobs/42',
          text: 'Exit code 2 after 14 minutes.',
          fields: [{ title: 'Host', value: 'pve-01' }],
        },
      ],
    },
  },
  discord: {
    headers: {},
    body: {
      content: 'Download complete',
      embeds: [{ title: 'Dune (2021)', description: 'Imported into Movies.', color: 3066993, url: 'https://radarr.example/movie/1' }],
    },
  },
}
