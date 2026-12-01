// SPDX-License-Identifier: AGPL-3.0-only

import { type SpawnSyncReturns, spawn, spawnSync } from 'node:child_process'
import { chmodSync, existsSync, linkSync, lstatSync, lutimesSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, realpathSync, renameSync, rmSync, statSync, symlinkSync, unlinkSync, utimesSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'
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

// The script loaded as a module, with some of its names set first: PROC (the
// kernel's /proc, faked in the temporary folder, so these run on any system)
// and the reading limits.
const HARNESS = `import importlib.util, json, sys
path, names = sys.argv[1], json.loads(sys.argv[2])
spec = importlib.util.spec_from_file_location("custom_skirl", path)
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
for k, v in names.items():
    setattr(m, k, v)
sys.exit(m.main([path] + sys.argv[3:]))`
const runWith = (names: Record<string, string | number>, args: string[]): SpawnSyncReturns<string> =>
  spawnSync('python3', ['-I', '-c', HARNESS, join(home, 'integrations', 'custom-skirl.py'), JSON.stringify({ PROC: join(dir, 'proc'), ...names }), ...args], { encoding: 'utf8', timeout: 20_000 })
const checkSetup = (names: Record<string, string | number> = {}) => runWith(names, ['--check-setup'])

const PID = 4242
const TICK = Number(spawnSync('python3', ['-I', '-c', 'import os; print(os.sysconf("SC_CLK_TCK"))'], { encoding: 'utf8' }).stdout.trim())
/**
 * wazuh-integratord running as pid since start (whole seconds), as the
 * kernel says it (/proc/<pid>/stat, field 22, and btime in /proc/stat) and
 * its pid file in var/run; name: what the kernel calls that process.
 */
function integrator(start: number, pid = PID, name = 'wazuh-integrato') {
  const proc = join(dir, 'proc')
  mkdirSync(join(proc, String(pid)), { recursive: true })
  writeFileSync(join(proc, 'stat'), `cpu  1 2 3 4\nbtime ${start - 1000}\nprocesses 99\n`)
  writeFileSync(join(proc, String(pid), 'stat'), `${pid} (${name}) S 1 ${pid} ${pid} 0 -1 4194624 294 0 0 0 0 1 0 0 20 0 2 0 ${1000 * TICK} 27283456 836 18446744073709551615 1 1 0\n`)
  mkdirSync(join(home, 'var', 'run'), { recursive: true })
  writeFileSync(join(home, 'var', 'run', `wazuh-integratord-${pid}.pid`), `${pid}\n`)
}
const two = (n: number) => String(n).padStart(2, '0')
/** A time as Wazuh writes it in its log, in this machine's time zone. */
const stamp = (t: number) => {
  const d = new Date(t * 1000)
  return `${d.getFullYear()}/${two(d.getMonth() + 1)}/${two(d.getDate())} ${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`
}
/** What wazuh-integratord writes when it starts as pid at t (and enables custom-skirl, unless told otherwise). */
const said = (t: number, pid = PID, then = "INFO: Enabling integration for: 'custom-skirl'.") =>
  `${stamp(t)} wazuh-integratord: INFO: Started (pid: ${pid}).\n${stamp(t + 1)} wazuh-integratord: ${then}\n`
const OTHER = (t: number) => `${stamp(t)} wazuh-monitord: INFO: Starting new log after rotation.\n`
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
/** The folder Wazuh rotates ossec.log into on the day of t (logs/wazuh/<year>/<Mon>), made, and that day's number. */
function archives(t: number): { folder: string; dd: string } {
  const d = new Date(t * 1000)
  const folder = join(home, 'logs', 'wazuh', String(d.getFullYear()), MONTHS[d.getMonth()])
  mkdirSync(folder, { recursive: true })
  return { folder, dd: two(d.getDate()) }
}
/** The block in ossec.conf, from a while before the integrator started at start. */
function configured(start: number) {
  expect(configure().status).toBe(0)
  utimesSync(join(etc, 'ossec.conf'), start - 60, start - 60)
}
/** The check step's lines as the Send tab shows them (http://: no certificates line). */
function shownLines(): string {
  const entry = WEBHOOKS.find((w) => w.id === 'wazuh')?.render({ server: 'http://127.0.0.1:9', topic: 'wazuh', token: 'tk_abcdefghijklmnopqrstuvwxyz012', username: 'u', events: '' })
  const step = entry?.kind === 'steps' ? entry.steps.find((s) => s.id === 'check-setup') : undefined
  return step?.prints ?? ''
}
const ENABLED = "wazuh-integratord: Enabling integration for: 'custom-skirl'"
/** The integrator's line of the check, and how it ended. */
const verdict = (r: SpawnSyncReturns<string>) => {
  const lines = r.stdout.trim().split('\n')
  return { line: lines.at(-2), last: lines.at(-1), status: r.status, stderr: r.stderr }
}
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
    // The log is read only while the integrator runs, started after ossec.conf changed.
    const start = Math.floor(Date.now() / 1000) - 3600
    integrator(start)
    utimesSync(join(etc, 'ossec.conf'), start - 60, start - 60)
    expect(spawnSync('mkfifo', [join(home, 'logs', 'ossec.log')]).status).toBe(0)
    const r = checkSetup()
    expect(r.error).toBeUndefined()
    expect(r.stdout).toContain('ossec.log is not a regular file')
  })

  it('the checks say so too, and read nothing through a link', () => {
    unlinkSync(join(etc, 'ossec.conf'))
    symlinkSync(join(outside, 'secret'), join(etc, 'ossec.conf'))
    symlinkSync(join(outside, 'secret'), join(home, 'logs', 'ossec.log'))
    const start = Math.floor(Date.now() / 1000) - 3600
    integrator(start)
    lutimesSync(join(etc, 'ossec.conf'), start - 60, start - 60)
    const setup = checkSetup()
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
    // The integrator running since after ossec.conf changed, and what it wrote then in ossec.log.
    const start = Math.floor(Date.now() / 1000) - 3600
    configured(start)
    integrator(start)
    writeFileSync(join(home, 'logs', 'ossec.log'), said(start))
    const r = checkSetup()
    expect(r.stdout.trim(), r.stderr).toBe(shownLines())
    expect(r.status).toBe(0)
    expect(lines(r)[0]).toBe(`files: revision ${currentRevision(upgradesOf('wazuh') as SenderUpgrades)}`)
  })
})

// RC4, section 1: a day after the manager started, Wazuh has rotated what the
// integrator said then into logs/wazuh/<year>/<Mon>/ossec-<dd>.log.gz, and the
// setup check said Wrong. It finds the start where Wazuh keeps it, says
// what is wrong and only that, and says when it cannot tell, without
// counting it as wrong. The archives are wazuh's: never read through a link,
// never a pipe, and never more than the limits allow. (On a real manager,
// with a real rotation: e2e/wazuh.spec.ts.)
describe('custom-skirl --check-setup finds what the integrator said at its start', () => {
  const now = () => Math.floor(Date.now() / 1000)
  /** A ready setup, the integrator started an hour ago (or at start), and ossec.log since a rotation. */
  const ready = (start = now() - 3600) => {
    configured(start)
    integrator(start)
    writeFileSync(join(home, 'logs', 'ossec.log'), OTHER(start + 600))
    return start
  }
  const enabled = { line: ENABLED, last: 'OK', status: 0, stderr: '' }
  const cannotTell = (start: number) => ({
    line: `Cannot tell whether wazuh-integratord enabled custom-skirl: it has run since ${stamp(start)}, and no log Wazuh still keeps records that start; to be sure, run --check-connection, then send the test alert`,
    last: 'OK',
    status: 0,
    stderr: '',
  })
  const wrong = (line: string) => ({ line: `Wrong: ${line}`, last: 'Not ready: fix what is wrong above.', status: 1, stderr: '' })

  it('in ossec.log, and in the archive of the day it started, compressed or not', () => {
    const start = ready()
    writeFileSync(join(home, 'logs', 'ossec.log'), OTHER(start - 60) + said(start) + OTHER(start + 600))
    expect(verdict(checkSetup()), 'ossec.log').toEqual(enabled)
    // A rotation later: in the day's archive only, as Wazuh compresses it.
    writeFileSync(join(home, 'logs', 'ossec.log'), OTHER(start + 600))
    const { folder, dd } = archives(start)
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(OTHER(start - 60) + said(start)))
    expect(verdict(checkSetup()), 'the archive').toEqual(enabled)
    expect(checkSetup().stdout.trim()).toBe(shownLines())
    // monitord.compress=0 keeps it as it is; and while Wazuh compresses one,
    // the whole file and a .gz cut short are both there.
    unlinkSync(join(folder, `ossec-${dd}.log.gz`))
    writeFileSync(join(folder, `ossec-${dd}.log`), said(start))
    expect(verdict(checkSetup()), 'not compressed').toEqual(enabled)
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(OTHER(start - 60).repeat(50) + said(start)).subarray(0, 40))
    expect(verdict(checkSetup()), 'being compressed').toEqual(enabled)
    unlinkSync(join(folder, `ossec-${dd}.log`))
    expect(verdict(checkSetup()), 'a .gz cut short, alone').toEqual(cannotTell(start))
  })

  it('in the day’s later archives, the day after it and the day before', () => {
    const start = ready()
    const { folder, dd } = archives(start)
    // Several the same day: base, then -001, -002, the newest last.
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(OTHER(start - 7200)))
    writeFileSync(join(folder, `ossec-${dd}-001.log.gz`), gzipSync(said(start)))
    writeFileSync(join(folder, `ossec-${dd}-002.log.gz`), gzipSync(OTHER(start + 60)))
    expect(verdict(checkSetup())).toEqual(enabled)
    rmSync(join(home, 'logs', 'wazuh'), { recursive: true })
    // Midnight's rotation names the archive for the day that ended, so a
    // start in the seconds after it is in the day before's.
    const before = archives(start - 86400)
    writeFileSync(join(before.folder, `ossec-${before.dd}.log.gz`), gzipSync(said(start)))
    expect(verdict(checkSetup()), 'the day before').toEqual(enabled)
    rmSync(join(home, 'logs', 'wazuh'), { recursive: true })
    // Started just before midnight, enabled just after: the next day's archive.
    const late = ready(now() - 86400 - 3600)
    const after = archives(late + 86400)
    writeFileSync(join(after.folder, `ossec-${after.dd}.log.gz`), gzipSync(said(late)))
    expect(verdict(checkSetup()), 'the day after').toEqual(enabled)
    // Two days before is not where that start can be: not read.
    rmSync(join(home, 'logs', 'wazuh'), { recursive: true })
    const old = archives(late - 2 * 86400)
    writeFileSync(join(old.folder, `ossec-${old.dd}.log.gz`), gzipSync(said(late)))
    expect(verdict(checkSetup()), 'two days before').toEqual(cannotTell(late))
  })

  it('in ossec.json when the log is JSON only', () => {
    const start = ready()
    const json = (t: number, level: string, description: string) => `${JSON.stringify({ timestamp: stamp(t), tag: 'wazuh-integratord', level, description })}\n`
    writeFileSync(join(home, 'logs', 'ossec.json'), json(start, 'info', `Started (pid: ${PID}).`) + json(start, 'info', "Enabling integration for: 'custom-skirl'."))
    expect(verdict(checkSetup()), 'ossec.json').toEqual(enabled)
    unlinkSync(join(home, 'logs', 'ossec.json'))
    const { folder, dd } = archives(start)
    writeFileSync(join(folder, `ossec-${dd}.json.gz`), gzipSync(json(start, 'info', `Started (pid: ${PID}).`) + json(start, 'error', "Unable to enable integration for: 'custom-skirl'. File not found inside 'integrations'.")))
    expect(verdict(checkSetup()), 'its archive, not enabled').toEqual(wrong(`wazuh-integratord did not enable custom-skirl when it last started, at ${stamp(start)}: restart the manager; if it still does not, ${home}/logs/ossec.log says why`))
  })

  it('this start, not an older one with the same pid (a container restarted)', () => {
    const start = ready()
    // The same pid an hour before, in the same archive: never taken for this start.
    const { folder, dd } = archives(start)
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(said(start - 3600, PID, "ERROR: Unable to enable integration for: 'custom-skirl'. File not found inside 'integrations'.") + said(start)))
    expect(verdict(checkSetup())).toEqual(enabled)
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(said(start - 3600)))
    expect(verdict(checkSetup()), 'only the older one').toEqual(cannotTell(start))
    // Another integrator's lines after it are not its own.
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(said(start, PID, 'INFO: Started (pid: 99).') + `${stamp(start + 2)} wazuh-integratord: INFO: Enabling integration for: 'custom-skirl'.\n`))
    expect(verdict(checkSetup()).line, 'a later start').toMatch(/^Wrong: wazuh-integratord did not enable custom-skirl/)
  })

  it('says what is wrong: not running, ossec.conf changed since, not enabled, not yet', () => {
    const start = ready()
    writeFileSync(join(home, 'logs', 'ossec.log'), said(start))
    expect(verdict(checkSetup())).toEqual(enabled)
    // A pid file left behind, its pid now another process's.
    writeFileSync(join(dir, 'proc', String(PID), 'stat'), `${PID} (sshd) S 1 ${PID} ${PID} 0 -1 4194624 294 0 0 0 0 1 0 0 20 0 2 0 ${1000 * TICK} 1 1\n`)
    const notRunning = wrong(`wazuh-integratord is not running: restart the manager; if it stops again, ${home}/logs/ossec.log says why`)
    expect(verdict(checkSetup()), 'another process').toEqual(notRunning)
    rmSync(join(dir, 'proc', String(PID)), { recursive: true })
    expect(verdict(checkSetup()), 'no process').toEqual(notRunning)
    rmSync(join(home, 'var', 'run'), { recursive: true })
    expect(verdict(checkSetup()), 'no pid file').toEqual(notRunning)
    // Running, and ossec.conf changed after it started, logs or not.
    integrator(start)
    utimesSync(join(etc, 'ossec.conf'), start + 120, start + 120)
    expect(verdict(checkSetup()), 'changed').toEqual(wrong('ossec.conf changed after wazuh-integratord last started: restart the manager'))
    unlinkSync(join(home, 'logs', 'ossec.log'))
    expect(verdict(checkSetup()), 'changed, no log').toEqual(wrong('ossec.conf changed after wazuh-integratord last started: restart the manager'))
    utimesSync(join(etc, 'ossec.conf'), start - 60, start - 60)
    // Its start, and an error instead of custom-skirl enabled.
    writeFileSync(join(home, 'logs', 'ossec.log'), said(start, PID, "ERROR: Unable to enable integration for: 'custom-skirl'. File not found inside 'integrations'."))
    expect(verdict(checkSetup()), 'not enabled').toEqual(wrong(`wazuh-integratord did not enable custom-skirl when it last started, at ${stamp(start)}: restart the manager; if it still does not, ${home}/logs/ossec.log says why`))
    // Just started, still waiting for the alerts queue (up to 99 s): not yet.
    const recent = ready(now() - 10)
    writeFileSync(join(home, 'logs', 'ossec.log'), `${stamp(recent)} wazuh-integratord: INFO: Started (pid: ${PID}).\n`)
    expect(verdict(checkSetup()).line, 'just started').toMatch(/^Wrong: wazuh-integratord started 1\d s ago and has not said yet whether it enabled custom-skirl: run this again in two minutes$/)
  })

  it('cannot tell when no log it keeps records the start, and that is not wrong', () => {
    const start = ready(now() - 40 * 86400)
    const r = checkSetup()
    expect(verdict(r)).toEqual(cannotTell(start))
    expect(r.stdout).not.toContain('Wrong:')
    // ossec.log gone too, as just after a rotation.
    unlinkSync(join(home, 'logs', 'ossec.log'))
    expect(verdict(checkSetup())).toEqual(cannotTell(start))
  })

  it('reads at most what its limits allow: large, many, and small archives that unpack to large ones', () => {
    const start = ready()
    const { folder, dd } = archives(start)
    const budget = 1 << 20
    // The start at the end of what unpacks to four times the budget, from a few kilobytes.
    const bomb = gzipSync(Buffer.concat([Buffer.alloc(4 * budget, 'x'), Buffer.from(`\n${said(start)}`)]))
    expect(bomb.length).toBeLessThan(budget / 8)
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), bomb)
    expect(verdict(checkSetup({ LOG_BUDGET: budget })), 'unpacks past the budget').toEqual(cannotTell(start))
    expect(verdict(checkSetup({ LOG_BUDGET: 8 * budget })), 'within it').toEqual(enabled)
    // Only the first gzip member, the one Wazuh writes: what is appended after it is not unpacked.
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), Buffer.concat([gzipSync(OTHER(start)), gzipSync(said(start))]))
    expect(verdict(checkSetup()), 'a second member').toEqual(cannotTell(start))
    // A plain log larger than the budget: its end, the newest lines, is read.
    unlinkSync(join(folder, `ossec-${dd}.log.gz`))
    writeFileSync(join(home, 'logs', 'ossec.log'), `${said(start)}${'y'.repeat(2 * budget)}\n`)
    expect(verdict(checkSetup({ LOG_BUDGET: budget })), 'its start before the end').toEqual(cannotTell(start))
    writeFileSync(join(home, 'logs', 'ossec.log'), `${'y'.repeat(2 * budget)}\n${said(start)}`)
    expect(verdict(checkSetup({ LOG_BUDGET: budget })), 'its start at the end').toEqual(enabled)
    // Many archives: at most LOG_FILES are opened, newest first.
    writeFileSync(join(home, 'logs', 'ossec.log'), OTHER(start + 600))
    writeFileSync(join(folder, `ossec-${dd}.log.gz`), gzipSync(said(start)))
    for (let i = 1; i <= 12; i++) writeFileSync(join(folder, `ossec-${dd}-${String(i).padStart(3, '0')}.log.gz`), gzipSync(OTHER(start + i)))
    expect(verdict(checkSetup({ LOG_FILES: 10 })), 'past LOG_FILES').toEqual(cannotTell(start))
    expect(verdict(checkSetup({ LOG_FILES: 14 })), 'within it').toEqual(enabled)
    // Not gzip at all where an archive should be: nothing in it counts.
    writeFileSync(join(folder, `ossec-${dd}-012.log.gz`), 'not gzip')
    expect(verdict(checkSetup())).toEqual(enabled)
  })

  it('never reads an archive or its folders through a link, nor a pipe', () => {
    const start = ready()
    const { folder, dd } = archives(start)
    const year = join(home, 'logs', 'wazuh', folder.split('/').at(-2) ?? '')
    const file = join(folder, `ossec-${dd}.log.gz`)
    writeFileSync(file, gzipSync(said(start)))
    expect(verdict(checkSetup())).toEqual(enabled)
    // Where each link points, the same start: read, it would say enabled.
    const there = join(dir, 'elsewhere')
    mkdirSync(join(there, 'wazuh', folder.split('/').at(-2) ?? '', folder.split('/').at(-1) ?? ''), { recursive: true })
    writeFileSync(join(there, 'wazuh', folder.split('/').slice(-2).join('/'), `ossec-${dd}.log.gz`), gzipSync(said(start)))
    const cases: [string, string, string][] = [
      [join(home, 'logs', 'wazuh'), join(there, 'wazuh'), 'is a link, or not a folder, where Wazuh keeps its old logs'],
      [year, join(there, 'wazuh', folder.split('/').at(-2) ?? ''), 'is a link, or not a folder, where Wazuh keeps its old logs'],
      [folder, join(there, 'wazuh', folder.split('/').slice(-2).join('/')), 'is a link, or not a folder, where Wazuh keeps its old logs'],
      [file, join(there, 'wazuh', folder.split('/').slice(-2).join('/'), `ossec-${dd}.log.gz`), 'is a link, where Wazuh writes its log'],
    ]
    for (const [at, to, says] of cases) {
      const moved = `${at}.moved`
      renameSync(at, moved)
      symlinkSync(to, at)
      expect(verdict(checkSetup()), at).toEqual(wrong(`${at} ${says}: someone other than root may have put it there`))
      unlinkSync(at)
      renameSync(moved, at)
    }
    // A pipe in place of the archive, and a file in place of a folder.
    unlinkSync(file)
    expect(spawnSync('mkfifo', [file]).status).toBe(0)
    const r = checkSetup()
    expect(r.error).toBeUndefined()
    expect(verdict(r)).toEqual(wrong(`${file} is not a regular file, where Wazuh writes its log: someone other than root may have put it there`))
    rmSync(join(home, 'logs', 'wazuh'), { recursive: true })
    writeFileSync(join(home, 'logs', 'wazuh'), '')
    expect(verdict(checkSetup())).toEqual(wrong(`${join(home, 'logs', 'wazuh')} is a link, or not a folder, where Wazuh keeps its old logs: someone other than root may have put it there`))
    outsideUntouched()
  })
})
