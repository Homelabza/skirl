// SPDX-License-Identifier: AGPL-3.0-only

import { type SpawnSyncReturns, spawn, spawnSync } from 'node:child_process'
import { chmodSync, existsSync, linkSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, realpathSync, rmSync, statSync, symlinkSync, unlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { currentRevision, type SenderUpgrades, upgradesOf } from '../src/topic/upgrades.ts'
import { WAZUH_SCRIPT, WAZUH_WRAPPER } from '../src/topic/wazuhScript.ts'
import { WAZUH_REVISION, WEBHOOKS } from '../src/topic/webhookSnippets.ts'

describe('the Wazuh integration shown to paste', () => {
  it('is deploy/wazuh/, word for word', () => {
    expect(WAZUH_WRAPPER).toBe(readFileSync(new URL('../../deploy/wazuh/custom-skirl', import.meta.url), 'utf8'))
    expect(WAZUH_SCRIPT).toBe(readFileSync(new URL('../../deploy/wazuh/custom-skirl.py', import.meta.url), 'utf8'))
  })
})

// COMP1 (docs/security/review-2026-11.md): --configure runs as root in
// /var/ossec/etc, which Wazuh installs 770 wazuh:wazuh, so the wazuh user can
// put links (or anything else) at every name the script uses. Here the
// script runs with this machine's python3 -I in a manager's layout in a
// temporary folder, as one user who both plants the links and runs it: what
// is proved is that it never follows one, never writes into a file it did
// not create, and refuses with one line. Who owns what is proved on a real
// manager, with a hostile wazuh user and root (e2e/wazuh.spec.ts). CI runs
// these with the web app's unit tests (the Web job's npm test).

const BLOCK = '<integration>\n  <name>custom-skirl</name>\n  <hook_url>http://127.0.0.1:9/wazuh?template=wazuh</hook_url>\n  <api_key>tk_abcdefghijklmnopqrstuvwxyz012</api_key>\n  <level>7</level>\n  <alert_format>json</alert_format>\n</integration>\n'
const CONF = '<ossec_config>\n  <global>\n    <jsonout_output>yes</jsonout_output>\n  </global>\n</ossec_config>\n'
const SECRET = 'root:only:the attacker wants this\n'

let dir = ''
let home = '' // the fake /var/ossec
let etc = ''
let outside = '' // where the attacker points links: what root must never write or show

beforeEach(() => {
  dir = realpathSync(mkdtempSync(join(tmpdir(), 'skirl-wazuh-unit-')))
  home = join(dir, 'ossec')
  etc = join(home, 'etc')
  outside = join(dir, 'outside')
  for (const d of ['integrations', 'etc', 'logs']) mkdirSync(join(home, d), { recursive: true })
  mkdirSync(outside)
  // As Wazuh installs them (src/init/inst-functions.sh), owners aside.
  chmodSync(home, 0o750)
  chmodSync(etc, 0o770)
  chmodSync(join(home, 'logs'), 0o770)
  writeFileSync(join(home, 'integrations', 'custom-skirl.py'), WAZUH_SCRIPT)
  writeFileSync(join(etc, 'ossec.conf'), CONF, { mode: 0o660 })
  chmodSync(join(etc, 'ossec.conf'), 0o660)
  writeFileSync(join(outside, 'secret'), SECRET, { mode: 0o600 })
})

afterEach(() => rmSync(dir, { recursive: true, force: true }))

const run = (args: string[], input = ''): SpawnSyncReturns<string> =>
  spawnSync('python3', ['-I', join(home, 'integrations', 'custom-skirl.py'), ...args], { input, encoding: 'utf8', timeout: 20_000 })
const configure = () => run(['--configure'], BLOCK)
const conf = () => readFileSync(join(etc, 'ossec.conf'), 'utf8')
const outsideUntouched = () => {
  expect(readdirSync(outside).sort()).toEqual(['secret'])
  expect(readFileSync(join(outside, 'secret'), 'utf8')).toBe(SECRET)
}
/** One line, starting as the step's refusals do. */
const refused = (r: SpawnSyncReturns<string>, start: string, has: string) => {
  expect(r.status, r.stderr).toBe(1)
  expect(r.stderr).toBe('')
  expect(r.stdout.trim().split('\n')).toHaveLength(1)
  expect(r.stdout).toMatch(new RegExp(`^${start}`))
  expect(r.stdout).toContain(has)
}

describe('custom-skirl --configure in a directory someone else can change (COMP1)', () => {
  it('needs python3 to run these', () => {
    expect(spawnSync('python3', ['-I', '-c', 'import os; print(os.open in os.supports_dir_fd)'], { encoding: 'utf8' }).stdout.trim()).toBe('True')
  })

  it('replaces ossec.conf with a new file of the same mode, and keeps the first copy byte for byte', () => {
    const before = statSync(join(etc, 'ossec.conf'))
    const first = configure()
    expect(first.status, first.stdout + first.stderr).toBe(0)
    expect(first.stdout).toContain(`Added Skirl's block to ${etc}/ossec.conf (as it was: ${etc}/ossec.conf.skirl-backup).`)
    const after = statSync(join(etc, 'ossec.conf'))
    expect(after.ino).not.toBe(before.ino) // a new file, renamed over it
    expect(after.mode & 0o777).toBe(0o660)
    expect(after.gid).toBe(before.gid)
    expect(conf().match(/<name>custom-skirl<\/name>/g)).toHaveLength(1)
    expect(readFileSync(join(etc, 'ossec.conf.skirl-backup'), 'utf8')).toBe(CONF)
    expect(statSync(join(etc, 'ossec.conf.skirl-backup')).mode & 0o777).toBe(0o660)
    const again = configure()
    expect(again.stdout).toContain('as it was before Skirl first changed it')
    expect(readFileSync(join(etc, 'ossec.conf.skirl-backup'), 'utf8')).toBe(CONF)
    // Nothing else is left in etc: no temporary file.
    expect(readdirSync(etc).sort()).toEqual(['ossec.conf', 'ossec.conf.skirl-backup'])
  })

  it('keeps a copy 1.0.0-test.11 made', () => {
    writeFileSync(join(etc, 'ossec.conf.skirl-backup'), CONF, { mode: 0o660 })
    const r = configure()
    expect(r.status, r.stdout).toBe(0)
    expect(r.stdout).toContain('kept')
  })

  it('never writes through a link where the copy goes, dangling or not', () => {
    symlinkSync(join(outside, 'cron-job'), join(etc, 'ossec.conf.skirl-backup'))
    refused(configure(), 'Not changed: ', 'ossec.conf.skirl-backup is a link, so not the copy this step makes')
    expect(conf()).toBe(CONF)
    outsideUntouched()
    unlinkSync(join(etc, 'ossec.conf.skirl-backup'))
    symlinkSync(join(outside, 'secret'), join(etc, 'ossec.conf.skirl-backup'))
    refused(configure(), 'Not changed: ', 'is a link')
    outsideUntouched()
  })

  it('refuses a copy that is not a file', () => {
    mkdirSync(join(etc, 'ossec.conf.skirl-backup'))
    refused(configure(), 'Not changed: ', 'is not a file')
    expect(conf()).toBe(CONF)
  })

  it('never reads or writes through ossec.conf as a link, or a second name of another file', () => {
    unlinkSync(join(etc, 'ossec.conf'))
    symlinkSync(join(outside, 'secret'), join(etc, 'ossec.conf'))
    refused(configure(), 'Not changed: ', `${etc}/ossec.conf is a link, where Wazuh installs a file`)
    outsideUntouched()
    expect(existsSync(join(etc, 'ossec.conf.skirl-backup'))).toBe(false)
    // A hard link: the same file under two names.
    unlinkSync(join(etc, 'ossec.conf'))
    chmodSync(join(outside, 'secret'), 0o660)
    linkSync(join(outside, 'secret'), join(etc, 'ossec.conf'))
    refused(configure(), 'Not changed: ', 'has 2 names (hard links)')
    expect(readFileSync(join(outside, 'secret'), 'utf8')).toBe(SECRET)
    expect(existsSync(join(etc, 'ossec.conf.skirl-backup'))).toBe(false)
  })

  it('refuses /var/ossec/etc as a link to another folder', () => {
    rmSync(etc, { recursive: true })
    writeFileSync(join(outside, 'ossec.conf'), CONF)
    symlinkSync(outside, etc)
    refused(configure(), 'Not changed: ', `${etc} is a link, or not a folder`)
    expect(readdirSync(outside).sort()).toEqual(['ossec.conf', 'secret'])
    expect(readFileSync(join(outside, 'ossec.conf'), 'utf8')).toBe(CONF)
  })

  it('refuses /var/ossec writable by others, and ossec.conf not as Wazuh installs it', () => {
    chmodSync(join(etc, 'ossec.conf'), 0o600)
    refused(configure(), 'Not changed: ', 'mode 600, where Wazuh installs it')
    chmodSync(join(etc, 'ossec.conf'), 0o660)
    chmodSync(home, 0o770)
    refused(configure(), 'Not changed: ', 'mode 770, so someone other than root can change what is in it')
    expect(conf()).toBe(CONF)
  })

  it('does not wait on a pipe put where ossec.conf or ossec.log is', () => {
    unlinkSync(join(etc, 'ossec.conf'))
    expect(spawnSync('mkfifo', [join(etc, 'ossec.conf')]).status).toBe(0)
    refused(configure(), 'Not changed: ', 'is not a regular file')
    unlinkSync(join(etc, 'ossec.conf'))
    writeFileSync(join(etc, 'ossec.conf'), CONF, { mode: 0o660 })
    chmodSync(join(etc, 'ossec.conf'), 0o660)
    expect(spawnSync('mkfifo', [join(home, 'logs', 'ossec.log')]).status).toBe(0)
    const r = run(['--check-setup'])
    expect(r.error).toBeUndefined()
    expect(r.stdout).toContain('ossec.log is not a regular file')
  })

  it('the checks say so too, and read nothing through a link', () => {
    unlinkSync(join(etc, 'ossec.conf'))
    symlinkSync(join(outside, 'secret'), join(etc, 'ossec.conf'))
    symlinkSync(join(outside, 'secret'), join(home, 'logs', 'ossec.log'))
    const setup = run(['--check-setup'])
    expect(setup.stdout).toContain(`Wrong: ${etc}/ossec.conf is a link, where Wazuh installs a file`)
    expect(setup.stdout).toContain('ossec.log is a link, where Wazuh writes its log')
    const connection = run(['--check-connection'])
    expect(connection.stdout.trim()).toMatch(/^Not sent: .*ossec\.conf is a link/)
    expect(setup.stdout + connection.stdout).not.toContain('attacker')
    outsideUntouched()
  })

  it('never writes the integrations log through a link', () => {
    symlinkSync(join(outside, 'cron-job'), join(home, 'logs', 'integrations.log'))
    const alert = join(dir, 'alert.json')
    writeFileSync(alert, '{"id":"1","rule":{"id":"5902"}}')
    const r = run([alert, 'tk_abcdefghijklmnopqrstuvwxyz012', 'http://127.0.0.1:9/wazuh?template=wazuh', '', '', '10'])
    expect(r.status).toBe(1)
    outsideUntouched()
    // Without the link it writes its line, as before.
    unlinkSync(join(home, 'logs', 'integrations.log'))
    run([alert, 'tk_abcdefghijklmnopqrstuvwxyz012', 'http://127.0.0.1:9/wazuh?template=wazuh', '', '', '10'])
    expect(readFileSync(join(home, 'logs', 'integrations.log'), 'utf8')).toContain('custom-skirl: could not post alert 1 (rule 5902)')
  })

  it('a link swapped in while it runs is never written through', async () => {
    // The attacker's loop: links at the copy's name and at ossec.conf, and a
    // good ossec.conf back, over and over, each by an atomic rename.
    const good = join(dir, 'good.conf')
    writeFileSync(good, CONF, { mode: 0o660 })
    chmodSync(good, 0o660)
    const loop = [
      'while :; do',
      `  ln -sfn "${outside}/cron-job" "${etc}/.l1" && mv -f "${etc}/.l1" "${etc}/ossec.conf.skirl-backup"`,
      `  cp -p "${good}" "${etc}/.c" && mv -f "${etc}/.c" "${etc}/ossec.conf"`,
      `  ln -sfn "${outside}/secret" "${etc}/.l2" && mv -f "${etc}/.l2" "${etc}/ossec.conf"`,
      `  rm -f "${etc}/ossec.conf.skirl-backup"`,
      `  cp -p "${good}" "${etc}/.c" && mv -f "${etc}/.c" "${etc}/ossec.conf"`,
      'done',
    ].join('\n')
    const racer = spawn('sh', ['-c', loop], { stdio: 'ignore' })
    try {
      for (let i = 0; i < 60; i++) {
        const r = configure()
        // Changed, or refused with one line; never a traceback.
        expect(r.stderr, r.stdout).toBe('')
        expect(r.stdout.trim().split('\n'), r.stdout).toHaveLength(1)
        outsideUntouched()
        expect(readdirSync(etc).filter((f) => f.startsWith('.ossec.conf.skirl-'))).toEqual([])
      }
    } finally {
      racer.kill('SIGKILL')
    }
    outsideUntouched()
    expect(lstatSync(join(outside, 'secret')).isFile()).toBe(true)
  }, 120_000)
})

// RC1 review, 9: --check-setup says first which revision the files are, a
// number of their own, and it is never counted as wrong. On a setup with
// nothing wrong it prints exactly what the Send tab's check step shows.
describe('custom-skirl --check-setup names the files’ revision', () => {
  const lines = (r: SpawnSyncReturns<string>) => r.stdout.trim().split('\n')

  it('first, whatever else it finds', () => {
    const r = run(['--check-setup'])
    expect(r.status).toBe(1)
    expect(lines(r)[0]).toBe(`files: revision ${WAZUH_REVISION}`)
    expect(lines(r).at(-1)).toBe('Not ready: fix what is wrong above.')
  })

  it('as the Send tab’s check step prints it, on a setup that is ready', () => {
    expect(configure().status).toBe(0)
    // As the integrator writes ossec.log when it starts (dated after ossec.conf changed).
    writeFileSync(
      join(home, 'logs', 'ossec.log'),
      "2099/01/01 00:00:00 wazuh-integratord: INFO: Started (pid: 1).\n2099/01/01 00:00:00 wazuh-integratord: INFO: Enabling integration for: 'custom-skirl'.\n",
    )
    const r = run(['--check-setup'])
    const entry = WEBHOOKS.find((w) => w.id === 'wazuh')?.render({ server: 'http://127.0.0.1:9', topic: 'wazuh', token: 'tk_abcdefghijklmnopqrstuvwxyz012', username: 'u', events: '' })
    const step = entry?.kind === 'steps' ? entry.steps.find((s) => s.id === 'check-setup') : undefined
    expect(r.stdout.trim(), r.stderr).toBe(step?.prints)
    expect(r.status).toBe(0)
    expect(lines(r)[0]).toBe(`files: revision ${currentRevision(upgradesOf('wazuh') as SenderUpgrades)}`)
  })
})
