// SPDX-License-Identifier: AGPL-3.0-only

import type { HelpPage } from './pages.ts'

// The Help index (docs/specs/T2.md, sections 2 and 3): every page under one
// of three headings, with one line saying what it is for. Loaded with Help
// only. tools/help.test.ts checks that it lists every page of pages.ts, in
// the same order, and that each title is its page's own # heading.

export type HelpGroup = 'using' | 'connecting' | 'running'

export const HELP_GROUPS: { id: HelpGroup; title: string }[] = [
  { id: 'using', title: 'Using Skirl' },
  { id: 'connecting', title: 'Connecting things' },
  { id: 'running', title: 'Running Skirl' },
]

export type HelpEntry = { id: HelpPage; title: string; group: HelpGroup; line: string }

export const HELP_CONTENTS: HelpEntry[] = [
  { id: 'start-here', title: 'Start here', group: 'using', line: 'The first three things to do, and the four words to know.' },
  { id: 'inbox', title: 'The inbox', group: 'using', line: 'Unread and urgent messages, search, filters, and what follows you between devices.' },
  { id: 'topics', title: 'Topics', group: 'using', line: 'Making topics, who can see them, subscribing, muting and deleting.' },
  { id: 'sending', title: 'Sending messages', group: 'using', line: 'Sending a message from the app, with curl or from a script.' },
  { id: 'message-features', title: 'Message features', group: 'using', line: 'Markdown, emoji tags, action buttons, files, sending later, replacing and deleting.' },
  { id: 'phones', title: 'Phones and browsers', group: 'using', line: 'Notifications on an iPhone, on Android or on a computer, and what “received” means.' },
  { id: 'your-settings', title: 'Your settings', group: 'using', line: 'Notifications, quiet hours, devices, access tokens and your password.' },

  { id: 'connecting', title: 'Connecting your systems', group: 'connecting', line: 'How Connect a system works, and what to do when your tool is not listed.' },
  { id: 'curl', title: 'curl', group: 'connecting', line: 'One command, for a quick try or a script.' },
  { id: 'shell', title: 'Shell scripts', group: 'connecting', line: 'A small function for shell scripts and cron jobs.' },
  { id: 'python', title: 'Python', group: 'connecting', line: 'A few lines of Python, standard library only.' },
  { id: 'apprise', title: 'Apprise', group: 'connecting', line: 'For anything that sends through Apprise.' },
  { id: 'uptime-kuma', title: 'Uptime Kuma', group: 'connecting', line: 'Monitors going down and coming back up.' },
  { id: 'grafana', title: 'Grafana', group: 'connecting', line: 'Grafana alerts as they fire, replaced when they resolve.' },
  { id: 'alertmanager', title: 'Alertmanager', group: 'connecting', line: 'Prometheus alerts, replaced when they resolve.' },
  { id: 'github', title: 'GitHub', group: 'connecting', line: 'Pushes, pull requests, issues, releases and CI runs from GitHub.' },
  { id: 'gitea', title: 'Gitea and Forgejo', group: 'connecting', line: 'The same from Gitea and Forgejo.' },
  { id: 'gitlab', title: 'GitLab', group: 'connecting', line: 'Pushes, merge requests, issues and pipelines from GitLab.' },
  { id: 'slack', title: 'Slack-compatible webhooks', group: 'connecting', line: 'Tools that can post to a Slack webhook.' },
  { id: 'discord', title: 'Discord-compatible webhooks', group: 'connecting', line: 'Tools that can post to a Discord webhook.' },
  { id: 'home-assistant', title: 'Home Assistant', group: 'connecting', line: 'Home Assistant’s ntfy integration.' },
  { id: 'wazuh', title: 'Wazuh', group: 'connecting', line: 'Wazuh alerts from a level up, with checks that say what is wrong.' },
  { id: 'docker', title: 'Docker containers', group: 'connecting', line: 'Crashes, out-of-memory kills and failing health checks, from a small companion container.' },
  { id: 'webhook', title: 'Any webhook', group: 'connecting', line: 'Any tool that posts JSON, read by the generic template.' },
  { id: 'listen', title: 'Listen for a real message', group: 'connecting', line: 'Catch a tool’s real message and click a template together from it.' },
  { id: 'templates', title: 'Templates', group: 'connecting', line: 'How a template turns a tool’s JSON into a message, and writing one.' },
  { id: 'template-functions', title: 'Template functions', group: 'connecting', line: 'Every function a template can use, with examples.' },
  { id: 'ntfy-apps', title: "ntfy's apps and tools", group: 'connecting', line: 'Using ntfy’s phone apps, its command and other ntfy tools with Skirl.' },

  { id: 'people', title: 'People and roles', group: 'running', line: 'Admins and members, what each may do, and managing people.' },
  { id: 'tokens', title: 'Tokens and access', group: 'running', line: 'What a token can do; making, rotating and revoking one.' },
  { id: 'admin-settings', title: 'Admin settings', group: 'running', line: 'Every setting: what it does, its default, its range and when to change it.' },
  { id: 'rate-limits', title: 'Rate limits', group: 'running', line: 'How the limits work, with examples, and what a sender sees.' },
  { id: 'delivery', title: 'Delivery and the delivery log', group: 'running', line: 'Each delivery status, the delivery log, and proof that a device got it.' },
  { id: 'diagnostics', title: 'Diagnostics', group: 'running', line: 'Each check: what it tests, what a failure means, and how to fix it.' },
  { id: 'backup', title: 'Backup and restore', group: 'running', line: 'Making a backup, restoring one, and moving to another machine.' },
  { id: 'upgrading', title: 'Upgrading', group: 'running', line: 'Upgrading, going back, and what a version number tells you.' },
  { id: 'commands', title: 'The skirl commands', group: 'running', line: 'Every command and flag of skirl.' },
  { id: 'configuration', title: 'Configuration variables', group: 'running', line: 'Every start-up flag and environment variable.' },
  { id: 'privacy', title: 'Privacy', group: 'running', line: 'Exactly what leaves the server and when, and what Skirl keeps.' },
  { id: 'errors', title: 'Error messages', group: 'running', line: 'Every error message, what it means and what to do.' },
  { id: 'troubleshooting', title: 'When something does not work', group: 'running', line: 'The usual causes, in order, and how to check each.' },
]
