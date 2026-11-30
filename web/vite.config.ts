// SPDX-License-Identifier: AGPL-3.0-only

import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import { buildId, webBuildId } from './tools/buildId.ts'
import { compressDist } from './tools/compress.ts'

// Names the service worker's caches, so a new build's worker drops the old
// ones; the worker reports it with every receipt, and dist/build.json says
// it for the server (docs/specs/T5.md, section 2). The commit's time, so one
// commit gives one bundle; a tree with changes gets the time of the build
// (tools/buildId.ts).
const build = webBuildId()

// https://vite.dev/config/
export default defineConfig({
  // buildId: dist/build.json. compressDist: name.br and name.gz beside
  // every text file of dist/, which internal/webui serves by
  // Accept-Encoding (docs/specs/T1a.md).
  plugins: [react(), buildId(build), compressDist()],
  define: { __SKIRL_BUILD__: JSON.stringify(build) },
  server: {
    // `skirl serve --dev-web=http://localhost:5173` proxies here; keep the port fixed.
    port: 5173,
    strictPort: true,
    // The help pages are docs/help/*.md, outside web/ (src/help/pages.ts).
    fs: { allow: ['.', '../docs/help'] },
  },
  build: {
    outDir: 'dist',
    // internal/webui gives files under assets/ (content-hashed names) a one-year
    // immutable cache header. Change both together.
    assetsDir: 'assets',
    // The first load is about 620 kB of script (147 kB brotli: React,
    // React Router, TanStack Query, Base UI and the screens) in a few
    // chunks; the admin console, the wizard, Connect a system and Help load
    // when opened (src/router.tsx). Every text file goes out compressed
    // (compressDist; e2e/firstload.spec.ts holds the budget).
    chunkSizeWarningLimit: 640,
    rolldownOptions: {
      // A second entry: the service worker, at the fixed path /sw.js (its
      // scope is the whole app). It imports nothing the app imports, so it
      // stays one file with no imports, as a classic worker must.
      input: {
        main: fileURLToPath(new URL('index.html', import.meta.url)),
        sw: fileURLToPath(new URL('src/sw.ts', import.meta.url)),
      },
      output: {
        entryFileNames: (chunk) => (chunk.name === 'sw' ? 'sw.js' : 'assets/[name]-[hash].js'),
        // The small parts every screen uses travel as one file: each file of
        // a first visit costs a response with its headers (e2e/firstload.spec.ts).
        codeSplitting: {
          groups: [
            {
              name: 'ui',
              test: /\/src\/(components\/(CopyButton|ErrorText|HelpEntry|StatusIcon|LearnMore|PrioritySquare)\.tsx|lib\/useNow\.ts|api\/(manage|push|templates)\.ts)$/,
              includeDependenciesRecursively: false,
            },
          ],
        },
      },
      plugins: [
        {
          // A module both import would become a chunk sw.js imports, and
          // the browser would refuse the worker. Fail the build instead.
          name: 'skirl-sw-one-file',
          generateBundle(_, bundle) {
            const sw = bundle['sw.js']
            if (sw?.type === 'chunk' && (sw.imports.length > 0 || sw.dynamicImports.length > 0)) {
              this.error(`sw.js must import nothing; it imports ${[...sw.imports, ...sw.dynamicImports].join(', ')}`)
            }
          },
        },
      ],
    },
  },
})
