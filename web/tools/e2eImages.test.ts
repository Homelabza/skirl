// SPDX-License-Identifier: AGPL-3.0-only

// SEC1 CI4: the end-to-end tests' container images are exact, by tag and
// digest, all in e2e/images.Dockerfile, where Dependabot keeps them up to
// date. The release's own images: TestSEC1_CI4_ReleaseBuildToolsPinnedByDigest.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { image, parseImages } from '../e2e/images.ts'

const E2E = fileURLToPath(new URL('../e2e/', import.meta.url))
const FILE = readFileSync(join(E2E, 'images.Dockerfile'), 'utf8')

function tsFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name)
    if (e.isDirectory()) return tsFiles(p)
    return e.name.endsWith('.ts') ? [p] : []
  })
}

describe('SEC1 CI4: the end-to-end images', () => {
  it('are each pinned by tag and digest', () => {
    const images = parseImages(FILE)
    expect(Object.keys(images).sort()).toEqual(['alertmanager', 'busybox', 'busybox-before', 'caddy', 'dind', 'gitea', 'grafana', 'nginx', 'traefik', 'wazuh'])
    for (const ref of Object.values(images)) expect(ref).toMatch(/^[a-z0-9][a-z0-9._/-]*:[\w][\w.-]*@sha256:[0-9a-f]{64}$/)
    expect(image('nginx')).toBe(images.nginx)
  })

  it('refuses a tag without its digest, an ARG and an unnamed stage', () => {
    expect(() => parseImages('FROM nginx:1.30.8-alpine AS nginx\n')).toThrow(/images.Dockerfile:1/)
    expect(() => parseImages('FROM ${NGINX} AS nginx\n')).toThrow()
    expect(() => parseImages('FROM nginx:1.30.8-alpine@sha256:' + '0'.repeat(64) + '\n')).toThrow()
    expect(() => parseImages('FROM nginx@sha256:' + '0'.repeat(64) + ' AS nginx\n')).toThrow()
    expect(() => image('no-such-image')).toThrow(/no image named/)
  })

  // docker.spec.ts updates a watched stack from busybox-before to busybox and
  // waits for "has a new image": the same image twice changes nothing, and
  // the test times out after minutes (Dependabot #25 made 1.37 and 1.36 both
  // 1.38). Dependabot moves each tag to the newest of its own variant, so
  // two variants never meet.
  it('give the docker spec two different busybox images, which Dependabot cannot make one', () => {
    const variant = (ref: string) => /^busybox:[\d.]+(-[a-z]+)?@/.exec(ref)?.[1] ?? ''
    const [now, before] = [image('busybox'), image('busybox-before')]
    expect(now.slice(now.indexOf('@')), 'busybox and busybox-before are the same image').not.toBe(before.slice(before.indexOf('@')))
    expect(variant(before), 'busybox-before must be another variant of busybox (-musl, -glibc or -uclibc), not just an older version').toMatch(/^-(?:musl|glibc|uclibc)$/)
    expect(variant(now)).not.toBe(variant(before))
  })

  it('are named nowhere else: no test pulls one of them by a tag of its own', () => {
    const repos = Object.values(parseImages(FILE)).map((ref) => ref.slice(0, ref.indexOf(':')))
    for (const file of tsFiles(E2E)) {
      const text = readFileSync(file, 'utf8')
      expect(text, file).not.toMatch(/@sha256:[0-9a-f]{64}/)
      for (const repo of repos) expect(text, `${file} names ${repo} with a tag`).not.toMatch(new RegExp(`['"\`]${repo.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&')}:`))
    }
  })
})
