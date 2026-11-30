// SPDX-License-Identifier: AGPL-3.0-only

// RC1, section 5: a help page's code blocks as the app renders them. A
// ```text block is what a command prints: "It prints", nothing to copy. Any
// other block is labelled with its language alone (markdown-to-jsx gives
// its <code> "language-sh lang-sh"; the label showed both until RC1) and
// has a Copy button.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { fenceLanguage } from '../src/help/fence.ts'
import { HelpMarkdown } from '../src/help/HelpMarkdown.tsx'
import type { HelpPage } from '../src/help/pages.ts'

const HELP = new URL('../../docs/help/', import.meta.url).pathname

function render(page: string, text: string): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity, enabled: false } } })
  return renderToStaticMarkup(h(QueryClientProvider, { client: qc }, h(MemoryRouter, { initialEntries: [`/help/${page}`] }, h(HelpMarkdown, { page: page as HelpPage, text }))))
}

/** Each code block's head: its label, and whether it has a Copy button. */
function heads(html: string): { label: string; copy: boolean }[] {
  return [...html.matchAll(/<div class="code-head">([\s\S]*?)<\/div><pre/g)].map((m) => ({
    label: /<span class="[^"]*">([^<]*)<\/span>/.exec(m[1])?.[1] ?? '',
    copy: /<button/.test(m[1]),
  }))
}

describe('help code blocks', () => {
  it('reads the language from either class', () => {
    expect(fenceLanguage('language-sh lang-sh')).toBe('sh')
    expect(fenceLanguage('lang-yaml')).toBe('yaml')
    expect(fenceLanguage('language-shell lang-shell')).toBe('sh')
    expect(fenceLanguage('')).toBe('')
    expect(fenceLanguage(undefined)).toBe('')
  })

  it('shows what a command prints apart, and a command with its language and Copy', () => {
    const md = '# T\n\n```sh\nskirl version\n```\n\n```text\nskirl 1.0.0\n```\n\n```shell\ncurl -sS https://notify.example.com/v1/health\n```\n'
    expect(heads(render('commands', md))).toEqual([
      { label: 'sh', copy: true },
      { label: 'It prints', copy: false },
      { label: 'sh', copy: true },
    ])
  })

  it('on every help page: no label carries a class name, and no printed output has a Copy button', () => {
    let blocks = 0
    let prints = 0
    for (const f of readdirSync(HELP).filter((n) => n.endsWith('.md'))) {
      const md = readFileSync(join(HELP, f), 'utf8')
      for (const head of heads(render(f.replace(/\.md$/, ''), md))) {
        blocks++
        expect(head.label, `docs/help/${f}`).not.toMatch(/language-|lang-/)
        if (head.label === 'It prints') {
          prints++
          expect(head.copy, `docs/help/${f}: output with a Copy button`).toBe(false)
        }
      }
    }
    expect(blocks).toBeGreaterThan(100)
    expect(prints, 'the ```text blocks of docs/help').toBeGreaterThanOrEqual(30)
  })
})
