// SPDX-License-Identifier: AGPL-3.0-only

import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { ownFile } from '../lib/attachments.ts'
import { ExternalImages } from '../lib/externalImages.ts'
import { Markdown } from './Markdown.tsx'

const html = (text: string) => renderToStaticMarkup(<Markdown text={text} />)

/** What would make a page run or fetch something: none of it may appear. */
function expectInert(out: string) {
  // Only elements the renderer makes, with only harmless attributes. (Text
  // is escaped: a "<" in it is "&lt;", so every "<" here opens a real tag.)
  const tags = ['div', 'p', 'span', 'a', 'img', 'em', 'strong', 'del', 'code', 'pre', 'h4', 'h5', 'h6', 'ul', 'ol', 'li', 'blockquote', 'hr', 'br', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'sup']
  const attrs = ['class', 'href', 'target', 'rel', 'title', 'src', 'alt', 'loading', 'decoding', 'start', 'align', 'id']
  for (const [, tag, rest] of out.matchAll(/<([a-z0-9]+)([^>]*)>/gi)) {
    expect(tags).toContain(tag.toLowerCase())
    for (const [, name] of rest.matchAll(/\s([^\s=/]+)(?:="[^"]*")?/g)) expect(attrs).toContain(name.toLowerCase())
  }
  for (const [, href] of out.matchAll(/\shref="([^"]*)"/gi)) expect(href).toMatch(/^(https?:\/\/[^/]|mailto:|tel:|geo:)/)
  // Every image is this server's own file.
  for (const [, src] of out.matchAll(/<img[^>]*\ssrc="([^"]*)"/gi)) expect(src).toMatch(/^\/file\/[^/?#]+$/)
}

describe('Markdown', () => {
  it('renders what the spec lists', () => {
    const out = html('**bold** *em* `code` [link](https://example.com)\n\n# Big\n\n## Less\n\n### Small\n\n- one\n- two\n\n1. first\n\n> quoted\n\n---\n\n```\nblock\n```')
    expect(out).toContain('<strong>bold</strong>')
    expect(out).toContain('<em>em</em>')
    expect(out).toContain('<code>code</code>')
    expect(out).toContain('<a href="https://example.com/" target="_blank" rel="noopener noreferrer">link</a>')
    // Headings below the message title (an h3), never above it.
    expect(out).toContain('<h4 class="md-h md-h4">Big</h4>')
    expect(out).toContain('<h5 class="md-h md-h5">Less</h5>')
    expect(out).toContain('<h6 class="md-h md-h6">Small</h6>')
    expect(out).not.toMatch(/<h[1-3]/)
    expect(out).toMatch(/<ul>.*<li>one<\/li>/)
    expect(out).toMatch(/<ol[^>]*>.*first/)
    expect(out).toContain('<blockquote>')
    expect(out).toContain('<hr')
    expect(out).toMatch(/<pre><code[^>]*>block/)
  })

  it('keeps raw HTML as text', () => {
    for (const raw of [
      '<script>alert(1)</script>',
      '<img src=x onerror=alert(1)>',
      '<iframe src="https://evil.example"></iframe>',
      '<a href="javascript:alert(1)">x</a>',
      '<div style="position:fixed;inset:0">cover</div>',
      '<svg onload=alert(1)>',
      '<style>body{display:none}</style>',
      '<details open ontoggle=alert(1)>',
      '<form action="https://evil.example"><button>go</button></form>',
      '<!-- comment --><b>bold</b>',
    ]) {
      const out = html(`before\n\n${raw}\n\nafter ${raw}`)
      expectInert(out)
      expect(out).toContain('&lt;')
    }
  })

  it('turns links it does not allow into text', () => {
    for (const href of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'java\tscript:alert(1)', 'vbscript:x', 'data:text/html,<script>alert(1)</script>', 'file:///etc/passwd', '//evil.example/x', '/relative', '#top']) {
      const out = html(`[click](${href}) and <${href}>`)
      expectInert(out)
      expect(out).not.toContain('<a ')
    }
    // Reference-style too.
    expectInert(html('[x][r]\n\n[r]: javascript:alert(1)'))
  })

  it('never nests a link in a link', () => {
    const out = html('[outer [inner](https://b.example) https://c.example](https://a.example)')
    expectInert(out)
    expect(out.match(/<a /g)?.length ?? 0).toBeLessThanOrEqual(1)
    expect(out).not.toMatch(/<a [^>]*>[^]*<a /)
  })

  it('loads pictures from this server only; others become links', () => {
    expect(html('![door](/file/abc.png)')).toContain('<img class="md-img" src="/api/v1/files/abc.png" alt="door" loading="lazy" decoding="async"/>')
    const out = html('![tracker](https://evil.example/pixel.gif) ![x](javascript:alert(1)) ![y](data:image/png;base64,AAAA) ![z](/file/../api/v1/me) ![w](/file/a.png?x=1)')
    expectInert(out)
    expect(out).not.toContain('<img')
    expect(out).toContain('<a href="https://evil.example/pixel.gif" target="_blank" rel="noopener noreferrer">tracker</a>')
  })

  it('with "Load pictures from other sites" on, loads HTTPS pictures, and only those', () => {
    const on = (text: string) =>
      renderToStaticMarkup(
        <ExternalImages.Provider value={true}>
          <Markdown text={text} />
        </ExternalImages.Provider>,
      )
    expect(on('![chart](https://pics.example/c.png)')).toContain('<img class="md-img" src="https://pics.example/c.png" alt="chart" loading="lazy" decoding="async" referrerPolicy="no-referrer"/>')
    for (const src of ['http://pics.example/c.png', 'javascript:alert(1)', 'data:image/png;base64,AAAA']) expect(on(`![x](${src})`)).not.toContain('<img')
  })

  it('stays quick and inert on a 100 KB line', () => {
    for (const line of ['a'.repeat(100_000), '*'.repeat(100_000), '['.repeat(50_000) + ']('.repeat(25_000), '`'.repeat(100_000), '<'.repeat(100_000), '_a'.repeat(50_000)]) {
      const start = performance.now()
      const out = html(line)
      expect(performance.now() - start).toBeLessThan(5000) // catastrophic slowness would take far longer; a busy CI runner takes up to 2 s
      expectInert(out)
    }
  })

  it('knows its own files', () => {
    // SEC3 AUTHZ7: the app fetches this server's files with its session.
    expect(ownFile('/file/a.png', 'https://s.example')).toBe('/api/v1/files/a.png')
    expect(ownFile('https://s.example/file/a.png', 'https://s.example')).toBe('/api/v1/files/a.png')
    expect(ownFile('/api/v1/files/a.png', 'https://s.example')).toBe('/api/v1/files/a.png')
    expect(ownFile('/api/v1/files/a.png?x=1', 'https://s.example')).toBeNull()
    expect(ownFile('/api/v1/auth/me', 'https://s.example')).toBeNull()
    expect(ownFile('https://other.example/file/a.png', 'https://s.example')).toBeNull()
    expect(ownFile('/files/a.png', 'https://s.example')).toBeNull()
    expect(ownFile('/file/../api', 'https://s.example')).toBeNull()
  })
})
