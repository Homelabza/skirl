// SPDX-License-Identifier: AGPL-3.0-only

import { randomBytes } from 'node:crypto'
import { defineConfig, devices } from '@playwright/test'
import { offlineArgs, offlineEnv } from './e2e/offline.ts'

// End-to-end tests against a skirl binary with a fresh data dir
// (e2e/serve.mjs). SKIRL_BIN names the binary (default: ../skirl-e2e, from
// `make e2e`): the release build plus -tags e2epush, which lets it send
// pushes to the test's fake push service on loopback.
//
// The admin password is random per run. It is passed to the workers in the
// environment and never printed; traces and videos stay off because they
// would record what is typed.
const port = Number(process.env.SKIRL_E2E_PORT ?? 18480)
process.env.SKIRL_E2E_PORT = String(port)
process.env.SKIRL_E2E_SECRET ??= randomBytes(18).toString('base64url')
// Every Skirl the tests start is given this setup token (e2e/setupToken.ts),
// so the first admin can be made; it is never printed either.
process.env.SKIRL_E2E_SETUP_TOKEN ??= randomBytes(24).toString('hex')
// The fake push service the push tests run (e2e/fakepush.ts).
const pushPort = Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491)
process.env.SKIRL_E2E_PUSH_PORT = String(pushPort)
process.env.SKIRL_E2E_PUSH_HOST = `127.0.0.1:${pushPort}`
// Nothing the run starts contacts the outside, and the run fails if
// anything tries (e2e/offline.ts): the record, the browsers' sink, and the
// guard in every Node process.
offlineEnv()

export default defineConfig({
  testDir: 'e2e',
  outputDir: 'e2e-results/output',
  globalSetup: './e2e/offline.setup.ts',
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  reporter: [['list'], ['html', { outputFolder: 'e2e-results/report', open: 'never' }]],
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: 'off',
    video: 'off',
    screenshot: 'only-on-failure',
    // Chromium's: the specs that launch their own add the same (offlineArgs).
    launchOptions: { args: offlineArgs() },
  },
  projects: [
    // The flows start from a fresh server (the first creates the admin).
    { name: 'flows', testMatch: /flows\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // Screenshots and the accessibility pass need the admin and messages.
    { name: 'visual', testMatch: /visual\.spec\.ts/, dependencies: ['flows'], use: { ...devices['Desktop Chrome'] } },
    // Push needs Chromium's new headless mode: the headless shell refuses
    // notification permission. After visual, so its screenshots are not
    // disturbed.
    { name: 'push', testMatch: /push\.spec\.ts/, dependencies: ['visual'], use: { ...devices['Desktop Chrome'], channel: 'chromium' } },
    // The wizard and Diagnostics, last: step 5 finishes setup.
    { name: 'wizard', testMatch: /wizard\.spec\.ts/, dependencies: ['push'], use: { ...devices['Desktop Chrome'], channel: 'chromium' } },
    // The admin console and topic tools (M6a), after setup is finished; the
    // delivery log runs its own fake push service on the push port.
    { name: 'console', testMatch: /console\.spec\.ts/, dependencies: ['wizard'], use: { ...devices['Desktop Chrome'] } },
    // The message features (M6b), after the console.
    { name: 'messages', testMatch: /messages\.spec\.ts/, dependencies: ['console'], use: { ...devices['Desktop Chrome'] } },
    // M6c: message templates, after the M6b features (it adds topics and templates).
    { name: 'templates', testMatch: /templates\.spec\.ts/, dependencies: ['messages'], use: { ...devices['Desktop Chrome'] } },
    // The "Send to this topic" snippets run for real with curl, sh, Python,
    // Apprise, aiontfy and Uptime Kuma's request, against a Skirl of their
    // own behind TLS (e2e/integrations.spec.ts). No browser.
    { name: 'integrations', testMatch: /integrations\.spec\.ts/ },
    // M6c: the webhook entries, given to real Grafana, Alertmanager and
    // Gitea containers (pinned by digest) and replayed as GitHub and GitLab
    // send them, against a Skirl of their own (e2e/webhooks.spec.ts). No
    // browser. Skipped without Docker, except in CI (SKIRL_E2E_WEBHOOKS).
    { name: 'webhooks', testMatch: /webhooks\.spec\.ts/, timeout: 600_000 },
    // Real proxies in Docker with a Skirl of their own (e2e/proxies.ts),
    // so no dependencies; the spec launches its own browser, which trusts
    // the test certificate. Skipped without Docker, except in CI
    // (SKIRL_E2E_PROXIES).
    { name: 'proxies', testMatch: /proxies\.spec\.ts/, timeout: 120_000, use: { ...devices['Desktop Chrome'] } },
    // R1: the README's quick start, run as written by CI's install job
    // against the container it started (e2e/quickstart.spec.ts).
    { name: 'quickstart', testMatch: /quickstart\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T1a: a cold first visit measured through a proxy that does not
    // compress, against a Skirl of its own (e2e/firstload.spec.ts).
    { name: 'firstload', testMatch: /firstload\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T1a: every page updates by itself, two browsers against a Skirl of
    // their own (e2e/live.spec.ts).
    { name: 'live', testMatch: /live\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T1a: the help pages, their commands run for real, and axe on /connect
    // and /help (e2e/help.spec.ts), against a Skirl of its own.
    { name: 'help', testMatch: /help\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T1a-ui: every route's layout at three desktop widths and a phone's,
    // both themes, against a Skirl of its own (e2e/layout.spec.ts).
    { name: 'layout', testMatch: /layout\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T1b: "Listen for a real message", five real payloads through the
    // template builder, against a Skirl of its own (e2e/capture.spec.ts).
    { name: 'capture', testMatch: /capture\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T1b: a real Wazuh manager following the Wazuh entry's steps
    // (e2e/wazuh.spec.ts), by hand and weekly: .github/workflows/wazuh.yml.
    { name: 'wazuh', testMatch: /wazuh\.spec\.ts/, timeout: 900_000 },
    // The Docker companion against a real daemon in docker:dind (e2e/docker.spec.ts), in CI.
    { name: 'docker', testMatch: /docker\.spec\.ts/, timeout: 900_000 },
    // T3, items 5 to 7: reading by link, Delete, a search too long, against
    // a Skirl of its own (e2e/reading.spec.ts).
    { name: 'reading', testMatch: /reading\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // T3, items 3 and 4: Overview and Diagnostics agree; a proxy save that
    // signs people out asks first (e2e/agree.spec.ts), a Skirl of its own.
    { name: 'agree', testMatch: /agree\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // SEC2: lock after inactivity, two tabs, shared computers, the
    // installed app (e2e/sessions.spec.ts), against a Skirl of its own
    // whose session clock the test moves (SKIRL_E2E_CLOCK).
    { name: 'sessions', testMatch: /sessions\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // SEC1's DEV2, fixed in SEC2: nothing of the previous person's is left
    // in the browser after Sign out (e2e/sec/device.sec.spec.ts), a Skirl
    // of its own.
    { name: 'device-sec', testMatch: /sec\/device\.sec\.spec\.ts/, use: { ...devices['Desktop Chrome'] } },
    // The same in WebKit and Firefox, where they are installed: SEC3 A1's
    // sign-out was measured in every engine (SKIRL_E2E_BROWSERS=webkit,firefox;
    // once: npx playwright install webkit firefox). CI installs Chromium only.
    // Playwright's WebKit on macOS stalls its pages' font loads while a
    // service worker is registered, so there the worker is left out.
    ...(process.env.SKIRL_E2E_BROWSERS ?? '')
      .split(',')
      .filter((b) => b === 'webkit' || b === 'firefox')
      .map((b) => ({
        name: `device-sec-${b}`,
        testMatch: /sec\/device\.sec\.spec\.ts/,
        // Chromium's flags mean nothing to them (offline.ts covers Chromium only).
        use: { ...(b === 'webkit' ? { ...devices['Desktop Safari'], serviceWorkers: 'block' as const } : devices['Desktop Firefox']), launchOptions: {} },
      })),
    // SEC2 and SEC3: what a message can do to its reader (XSS2, XSS3, XSS4,
    // XSS6), on plain HTTP and behind TLS, against a Skirl of its own
    // (e2e/reader.spec.ts). Every SEC1 browser proof runs in a project.
    { name: 'reader', testMatch: /\/reader\.spec\.ts$/, timeout: 120_000, use: { ...devices['Desktop Chrome'] } },
    // SEC3, AUTHZ4: a tab's live connection ends at once when its access
    // does, the skirl commands' changes included, and the tab does not keep
    // reconnecting (e2e/streams.spec.ts), a Skirl of its own.
    { name: 'streams', testMatch: /\/streams\.spec\.ts$/, use: { ...devices['Desktop Chrome'] } },
    // RC1 review, item 12: every guard against contacting the outside
    // refuses a meant attempt and writes it down (e2e/offline.spec.ts);
    // every run is held to them (e2e/offline.ts). A Skirl of its own.
    { name: 'offline', testMatch: /\/offline\.spec\.ts$/, use: { ...devices['Desktop Chrome'] } },
    // RC6, item 5: a burst of messages, ten a second for a minute, cannot
    // make the app refuse its own person (e2e/burst.spec.ts), against a
    // Skirl of its own with the real rate limits on.
    { name: 'burst', testMatch: /\/burst\.spec\.ts$/, use: { ...devices['Desktop Chrome'] } },
    // The same at the incident's own rate, nine a minute for ten minutes,
    // in real time (e2e/burst-slow.spec.ts): its own CI job.
    { name: 'burst-slow', testMatch: /\/burst-slow\.spec\.ts$/, timeout: 900_000, use: { ...devices['Desktop Chrome'] } },
    // RC7: repeats are one notification with a counter (e2e/groups.spec.ts):
    // 375 repeats in two minutes to six devices, one of them a real Chromium
    // service worker, with real web push to the test push service and the
    // real rate limits, then 16 minutes of quiet in a jump (the e2e build's
    // message clock), against a Skirl of its own; its own CI job. The new
    // headless mode, as push: the headless shell refuses notifications.
    { name: 'groups', testMatch: /\/groups\.spec\.ts$/, timeout: 600_000, use: { ...devices['Desktop Chrome'], channel: 'chromium' } },
  ],
  webServer: {
    command: `node e2e/serve.mjs ${port}`,
    url: `http://127.0.0.1:${port}/v1/health`,
    reuseExistingServer: false,
    timeout: 30_000,
    // The server's own log goes to e2e-results/server.log (paths only, no
    // query strings or credentials).
    stdout: 'ignore',
    stderr: 'pipe',
  },
})
