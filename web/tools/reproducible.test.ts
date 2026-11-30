// SPDX-License-Identifier: AGPL-3.0-only

// SEC1 CI7: one commit gives one bundle. The build's id comes from the
// commit, not the clock (tools/buildId.ts), and the compressed copies are
// the same bytes on every machine (tools/compress.ts). The whole build,
// twice: TestSEC1_CI7_WebBuildIsReproducible (scripts/release).

import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { gunzipSync } from 'node:zlib'
import { afterAll, describe, expect, it } from 'vitest'
import { type Git, webBuildId } from './buildId.ts'
import { compressDir } from './compress.ts'

const COMMIT = 1795870667 // seconds, as git log -1 --format=%ct prints it
const NOW = 1800000000123

/** A git that answers as a checkout with or without changes would. */
function git(changes: string, time = String(COMMIT)): Git & { calls: string[][] } {
  const calls: string[][] = []
  const fn = ((args: string[]) => {
    calls.push(args)
    if (args[0] === 'status') return changes
    if (args[0] === 'log') return time
    return null
  }) as Git & { calls: string[][] }
  fn.calls = calls
  return fn
}

describe('SEC1 CI7: the build id', () => {
  it('is the commit time from SOURCE_DATE_EPOCH, whatever git or the clock say', () => {
    expect(webBuildId({ SOURCE_DATE_EPOCH: String(COMMIT) }, git(' M src/app.tsx', '1'), () => NOW)).toBe((COMMIT * 1000).toString(36))
  })

  it("is the commit's time from git when nothing the web app is built from has changed", () => {
    const g = git('')
    expect(webBuildId({}, g, () => NOW)).toBe((COMMIT * 1000).toString(36))
    // Its own folder and the help pages it shows, untracked files included.
    expect(g.calls[0]).toEqual(['status', '--porcelain', '--', '.', '../docs/help'])
  })

  it('is the time of the build for a tree with changes, so that build gets an id of its own', () => {
    expect(webBuildId({}, git(' M src/app.tsx'), () => NOW)).toBe(NOW.toString(36))
    expect(webBuildId({}, git('?? src/new.ts'), () => NOW)).toBe(NOW.toString(36))
  })

  it('is the time of the build without git (a copy of the files, such as a docker build given no SOURCE_DATE_EPOCH)', () => {
    expect(webBuildId({}, () => null, () => NOW)).toBe(NOW.toString(36))
    expect(webBuildId({ SOURCE_DATE_EPOCH: '' }, () => null, () => NOW)).toBe(NOW.toString(36))
  })

  it('refuses a SOURCE_DATE_EPOCH that is not seconds, rather than naming the build after nothing', () => {
    for (const bad of ['now', '-1', '1.5', '2026-11-29', ' 1795870667', '1'.repeat(13)]) {
      expect(() => webBuildId({ SOURCE_DATE_EPOCH: bad }, git(''), () => NOW)).toThrow(/SOURCE_DATE_EPOCH/)
    }
  })

  it('ignores a git time that is not a number', () => {
    expect(webBuildId({}, git('', 'fatal: not a git repository'), () => NOW)).toBe(NOW.toString(36))
  })

  it('is what internal/webui accepts and the end-to-end tests expect: letters and digits', () => {
    for (const id of [webBuildId({ SOURCE_DATE_EPOCH: '0' }, git(''), () => NOW), webBuildId({ SOURCE_DATE_EPOCH: '99999999999' }, git(''), () => NOW)]) {
      expect(id).toMatch(/^[a-z0-9]{1,64}$/)
    }
  })
})

describe('SEC1 CI7: the compressed copies', () => {
  const dir = mkdtempSync(join(tmpdir(), 'skirl-compress-'))
  afterAll(() => rmSync(dir, { recursive: true, force: true }))

  it('gzip: no time and the same system byte in the header, so the file is the same on every machine', async () => {
    const text = 'const skirl = "notifications";\n'.repeat(400)
    writeFileSync(join(dir, 'a.js'), text)
    compressDir(dir)
    const first = readFileSync(join(dir, 'a.js.gz'))
    // MTIME (bytes 4 to 7) zero, OS (byte 9) Unix, and it unpacks to the file.
    expect([...first.subarray(4, 8)]).toEqual([0, 0, 0, 0])
    expect(first[9]).toBe(3)
    expect(gunzipSync(first).toString()).toBe(text)
    await new Promise((r) => setTimeout(r, 1100)) // a second later: a time in the header would show
    compressDir(dir)
    expect(readFileSync(join(dir, 'a.js.gz')).equals(first)).toBe(true)
  })
})
