// SPDX-License-Identifier: AGPL-3.0-only

// The Docker companion (docs/specs/T1c.md, cmd/skirl-docker): the "Docker"
// entry of Send to this topic, and the two compose files it shows whole.
// deploy/docker-companion/ holds the same files with example values, and
// docs/help/docker.md shows them in its steps (tools/deployExamples.test.ts,
// tools/helpSenders.test.ts).
import type { Step } from './snippets.ts'
import type { EventGroup, WebhookParams, WebhookSnippet } from './webhookSnippets.ts'

/**
 * The companion's image: the server's release rules and tags (release.yml),
 * and the tag VERSION gives the install guide's (written by
 * `go run ./scripts/release install-docs`).
 */
export const COMPANION_IMAGE = 'ghcr.io/homelabza/skirl-docker:1.0.0-rc.7'

/**
 * The socket proxy of the safer form, pinned by its multi-platform digest
 * (amd64, arm64, arm/v7): wollomatic/socket-proxy, Go's standard library
 * only, from scratch. Each method has an allowlist of anchored path regexes,
 * so it can let exactly these GETs through; anything else is refused (405 for
 * another method, 403 for another path). It does not cut a long /events.
 */
export const SOCKET_PROXY_IMAGE = 'docker.io/wollomatic/socket-proxy:1.14.0@sha256:fead157c4de4092461267092be49c993c2e6dd296a54c89ed04b8c870016b045'

/** What the companion reads: _ping, version, info (the host's name), events, the running containers and one container. */
export const PROXY_ALLOW_GET = '(/v1\\.[0-9]+)?/(_ping|version|info|events|containers/json|containers/[a-zA-Z0-9][a-zA-Z0-9_.-]*/json)'

export type CompanionForm = 'safer' | 'simple'

/** The compose file of a form, filled in. */
export function companionCompose(p: WebhookParams, form: CompanionForm): string {
  const env = [
    `      SKIRL_URL: ${p.server}/${p.topic}`,
    `      SKIRL_TOKEN: ${p.token}`,
    ...(p.events ? [`      EVENTS: ${p.events}`] : []),
    ...(form === 'safer' ? ['      DOCKER_HOST: tcp://socket-proxy:2375'] : []),
  ]
  const companion = [
    '  skirl-docker:',
    `    image: ${COMPANION_IMAGE}`,
    '    restart: unless-stopped',
    ...(form === 'safer' ? ['    depends_on: [socket-proxy]'] : ['    # The socket is root\'s: whoever can use it is root on the host.', '    user: "0:0"']),
    '    environment:',
    ...env,
    ...(form === 'simple' ? ['    volumes:', '      - /var/run/docker.sock:/var/run/docker.sock'] : ['    networks: [docker-proxy, default]']),
    '    # It never watches itself.',
    '    labels:',
    '      skirl.notify: "false"',
    '    read_only: true',
    '    cap_drop: [ALL]',
    '    security_opt: [no-new-privileges:true]',
  ]
  if (form === 'simple') {
    return [
      "# Skirl's Docker companion (the Docker containers page of Help, in your",
      '# Skirl), the simple form: it reads Docker\'s socket itself. Access to the',
      '# socket is access to the whole host, read-only or not; the safer form, on',
      '# the same page, puts a proxy in front.',
      'services:',
      ...companion,
      '',
    ].join('\n')
  }
  return [
    "# Skirl's Docker companion (the Docker containers page of Help, in your",
    '# Skirl), the safer form: a socket proxy lets it read events and',
    '# containers, and refuses everything else.',
    'services:',
    '  socket-proxy:',
    `    image: ${SOCKET_PROXY_IMAGE}`,
    '    restart: unless-stopped',
    '    # The socket is root\'s; the proxy has no capabilities and a read-only disk.',
    '    user: "0:0"',
    '    command:',
    '      - -listenip=0.0.0.0',
    '      - -allowfrom=skirl-docker',
    `      - '-allowGET=${PROXY_ALLOW_GET}'`,
    '    volumes:',
    '      - /var/run/docker.sock:/var/run/docker.sock',
    '    networks: [docker-proxy]',
    '    read_only: true',
    '    cap_drop: [ALL]',
    '    security_opt: [no-new-privileges:true]',
    ...companion,
    'networks:',
    '  # Only the companion reaches the proxy, and the proxy reaches nothing.',
    '  docker-proxy:',
    '    internal: true',
    '',
  ].join('\n')
}

/** The check after the install: what skirl-docker check prints (docs/help/docker.md). */
export function companionCheck(p: WebhookParams): string {
  return [
    'Settings: fine',
    "Docker: <its version> (API <the version asked for>), on <this host's name>",
    `Skirl: ${p.server} answers; messages go to the topic ${p.topic}`,
    `Events: ${(p.events || 'crash,oom,unhealthy,recovered,restart_loop').split(',').join(', ')}`,
    'Watching <n> running containers: <their names>',
    'Leaving out 1: <its container> (itself)',
    'OK',
  ].join('\n')
}

/**
 * The tick boxes, in two groups (docs/specs/T2.md, section 4): the problems,
 * on by default, and what you or your tools do on purpose, off by default
 * and sent at the lowest priority. Every event of the docker template is in
 * one of them (topic/webhookSnippets.test.ts).
 */
export const DOCKER_EVENT_GROUPS: EventGroup[] = [
  { label: 'Problems', events: ['crash', 'oom', 'unhealthy', 'recovered', 'restart_loop'] },
  {
    label: 'Activity',
    note: 'Things you or your tools do on purpose; turn these on for a full record.',
    events: ['stopped', 'started', 'restarted', 'updated'],
  },
]

/** The test: a container that crashes at once. */
export const COMPANION_TEST = "docker run --rm --name skirl-crash-test busybox:1.37 sh -c 'exit 3'"

function steps(p: WebhookParams): Step[] {
  return [
    {
      text: 'Access to Docker’s socket is access to the whole host, and mounting it read-only does not change that. The safer form puts a socket proxy in front, which lets the companion read events and containers and refuses everything else. In a folder of its own, put this in compose.yml:',
      code: { language: 'yaml', text: companionCompose(p, 'safer') },
    },
    {
      text: 'Or the simple form, which gives the companion the socket itself:',
      code: { language: 'yaml', text: companionCompose(p, 'simple') },
      alternative: true,
    },
    { text: 'Start it, in that folder:', code: { language: 'sh', text: 'docker compose up -d' } },
    {
      text: 'Check it: it reaches Docker and Skirl, sends nothing, and lists what it watches.',
      code: { language: 'sh', text: 'docker compose exec skirl-docker /skirl-docker check' },
      prints: companionCheck(p),
    },
    {
      text: 'See a message: a container that crashes at once arrives as "skirl-crash-test crashed":',
      code: { language: 'sh', text: COMPANION_TEST },
    },
  ]
}

export const DOCKER_SENDER: WebhookSnippet = {
  id: 'docker',
  label: 'Docker',
  group: 'monitoring',
  gets: 'A crash, an out-of-memory kill, a failing health check or a restart loop, and when it recovers.',
  suggest: 'docker',
  template: 'docker',
  intro:
    'An optional companion container watches Docker’s events and posts the ones worth knowing about: a stop someone asked for, compose down or an update says nothing. It needs nothing else from Skirl.',
  auth: 'header',
  eventGroups: DOCKER_EVENT_GROUPS,
  render: (p) => ({ kind: 'steps', steps: steps(p) }),
}
