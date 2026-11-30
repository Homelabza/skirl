// SPDX-License-Identifier: AGPL-3.0-only

// Compressed copies of the built web app (docs/specs/T1a.md, section 1):
// name.br (brotli, quality 11) and name.gz (gzip, level 9) beside every
// text file in dist/, the copied public/ files included, written once at
// build time, brotli with Node's zlib and gzip with pako. internal/webui
// picks one per request by Accept-Encoding; a copy that is not smaller than
// its file is not written.
//
// Both give the same bytes for the same file on every machine, so one commit
// gives one bundle (SEC1 CI7). Node's gzip does not: its zlib (Chromium's)
// picks its matching code by processor, and macOS and Linux builds differed
// in every .gz file. pako is zlib written in JavaScript, so it cannot, and
// its files are as small as Node's.

import { existsSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { extname, join, resolve } from 'node:path'
import { brotliCompressSync, constants } from 'node:zlib'
import { gzip } from 'pako'
import type { Plugin } from 'vite'

/** The text files worth compressing; fonts and images are compressed already. */
export const TEXT = new Set(['.html', '.js', '.mjs', '.css', '.json', '.map', '.webmanifest', '.svg', '.txt', '.xml', '.wasm'])

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    return statSync(p).isDirectory() ? files(p) : [p]
  })
}

/** Writes the copies for every text file under dir; returns what it wrote. */
export function compressDir(dir: string): { file: string; size: number; br?: number; gz?: number }[] {
  const out = []
  for (const file of files(dir)) {
    if (!TEXT.has(extname(file))) continue
    const data = readFileSync(file)
    const br = brotliCompressSync(data, {
      params: {
        [constants.BROTLI_PARAM_QUALITY]: constants.BROTLI_MAX_QUALITY,
        [constants.BROTLI_PARAM_SIZE_HINT]: data.length,
        [constants.BROTLI_PARAM_MODE]: constants.BROTLI_MODE_TEXT,
      },
    })
    // pako's header holds no time and says Unix (3) as the system.
    const gz = gzip(data, { level: 9 })
    const row: { file: string; size: number; br?: number; gz?: number } = { file, size: data.length }
    if (br.length < data.length) {
      writeFileSync(`${file}.br`, br)
      row.br = br.length
    }
    if (gz.length < data.length) {
      writeFileSync(`${file}.gz`, gz)
      row.gz = gz.length
    }
    out.push(row)
  }
  return out
}

/** The Vite plugin: compresses dist/ once everything is written. */
export function compressDist(): Plugin {
  let outDir = 'dist'
  return {
    name: 'skirl-compress',
    apply: 'build',
    configResolved(c) {
      outDir = resolve(c.root, c.build.outDir)
    },
    // Also called after a failed build: then there may be nothing to compress,
    // and the build's own error is the one to show.
    closeBundle(error?: Error) {
      if (error || !existsSync(outDir)) return
      compressDir(outDir)
    },
  }
}
