// SPDX-License-Identifier: AGPL-3.0-only

// Every sender's steps, followed exactly with the default settings, deliver
// at least one message (docs/specs/T3.md, "Add to the T2 coverage work").
// This is where each sender is run: the spec whose RUNNERS has it, and how.
// tools/senderRuns.test.ts fails when a sender in SENDERS
// (src/topic/senders.ts) has no row here, or the spec named has no runner
// for it; each spec fails when one of its runners did not render the steps
// with the defaults or no message arrived.

import type { SenderId } from '../src/topic/senders.ts'

export type SenderRun = {
  spec: 'integrations.spec.ts' | 'webhooks.spec.ts'
  /** real: the tool itself; replay: the tool's own recorded requests; reproduced: its request rebuilt from its source. */
  how: 'real' | 'replay' | 'reproduced'
  /** What runs, and for a sender that cannot be run for real in CI, why and what covers it instead. */
  note: string
}

export const SENDER_RUNS: Record<SenderId, SenderRun> = {
  curl: { spec: 'integrations.spec.ts', how: 'real', note: 'curl as installed, the snippet as shown.' },
  shell: { spec: 'integrations.spec.ts', how: 'real', note: 'sh and curl, the snippet as shown, with no SKIRL_TOKEN in the environment.' },
  python: { spec: 'integrations.spec.ts', how: 'real', note: 'The venv’s Python with no site-packages (standard library only).' },
  apprise: { spec: 'integrations.spec.ts', how: 'real', note: 'The Apprise CLI, pip install apprise==2.3.0.' },
  'uptime-kuma': {
    spec: 'integrations.spec.ts',
    how: 'reproduced',
    note:
      'Uptime Kuma needs its web app driven over socket.io to add a notification, so the request its ntfy provider sends is rebuilt from server/notification-providers/ntfy.js at 2.5.12 with the form’s values: the Test button, a monitor going down and coming up.',
  },
  'home-assistant': {
    spec: 'integrations.spec.ts',
    how: 'reproduced',
    note: 'A whole Home Assistant is too heavy for CI: aiontfy==0.8.6, the library its ntfy integration uses, makes the integration’s calls with the steps’ values.',
  },
  grafana: { spec: 'webhooks.spec.ts', how: 'real', note: 'A Grafana container, the contact point made with the steps’ values, its test and a real rule firing and resolving.' },
  alertmanager: { spec: 'webhooks.spec.ts', how: 'real', note: 'An Alertmanager container with the receiver as shown, an alert firing and resolving.' },
  wazuh: {
    spec: 'webhooks.spec.ts',
    how: 'real',
    note: 'The steps on a manager’s layout in a temporary folder, with real alerts. A real Wazuh manager following the steps is e2e/wazuh.spec.ts (.github/workflows/wazuh.yml).',
  },
  docker: {
    spec: 'webhooks.spec.ts',
    how: 'replay',
    note: 'The compose file’s address and token, with the notices the companion posts for real events. The companion against a real Docker daemon is e2e/docker.spec.ts.',
  },
  github: { spec: 'webhooks.spec.ts', how: 'replay', note: 'GitHub cannot be driven from CI: its own recorded deliveries are sent to the steps’ Payload URL.' },
  gitea: { spec: 'webhooks.spec.ts', how: 'real', note: 'A Gitea container with the webhook as the steps make it, a push, a pull request and a merge.' },
  gitlab: { spec: 'webhooks.spec.ts', how: 'replay', note: 'A GitLab container is too heavy for CI: its recorded deliveries are sent with the steps’ URL and header.' },
  slack: { spec: 'webhooks.spec.ts', how: 'real', note: 'Alertmanager’s slack_configs posting to the Webhook URL.' },
  discord: { spec: 'webhooks.spec.ts', how: 'real', note: 'Alertmanager’s discord_configs posting to the Webhook URL.' },
  webhook: { spec: 'webhooks.spec.ts', how: 'replay', note: 'A JSON body posted with the steps’ URL and header, as any tool posts one; then with a template an admin wrote.' },
}

/** The senders a spec runs. */
export const runsIn = (spec: SenderRun['spec']) =>
  (Object.keys(SENDER_RUNS) as SenderId[]).filter((id) => SENDER_RUNS[id].spec === spec).sort()
