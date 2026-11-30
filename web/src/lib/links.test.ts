// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { linkify, linkProps, safeUrl } from './links.ts'

describe('safeUrl', () => {
  it('allows http, https, mailto, tel and geo', () => {
    expect(safeUrl('https://example.com/a?b=1')).toBe('https://example.com/a?b=1')
    expect(safeUrl('http://nas.local:5000')).toBe('http://nas.local:5000/')
    expect(safeUrl('mailto:ops@example.com')).toBe('mailto:ops@example.com')
    expect(safeUrl('tel:+27215550100')).toBe('tel:+27215550100')
    expect(safeUrl('geo:-33.92,18.42')).toBe('geo:-33.92,18.42')
    expect(safeUrl('  HTTPS://Example.com  ')).toBe('https://example.com/')
  })

  it('refuses everything else, however it is spelled', () => {
    for (const bad of [
      'javascript:alert(1)',
      'JavaScript:alert(1)',
      ' javascript:alert(1)',
      'java\tscript:alert(1)',
      'java\nscript:alert(1)',
      'jav&#x09;ascript:alert(1)',
      'data:text/html,<script>alert(1)</script>',
      'vbscript:msgbox(1)',
      'file:///etc/passwd',
      'blob:https://example.com/x',
      'ftp://example.com',
      '/relative/path',
      '//example.com',
      'example.com',
      'http://',
      '',
      undefined,
      null,
    ]) {
      expect(safeUrl(bad), String(bad)).toBeNull()
    }
  })
})

describe('linkProps', () => {
  it('opens web links in a new tab without opener or referrer', () => {
    expect(linkProps('https://example.com/')).toEqual({ href: 'https://example.com/', target: '_blank', rel: 'noopener noreferrer' })
    expect(linkProps('mailto:a@b.c')).toEqual({ href: 'mailto:a@b.c' })
  })
})

describe('linkify', () => {
  it('turns allowed URLs in text into links', () => {
    expect(linkify('Backup log: https://nas.local/log?id=4. Done.')).toEqual([
      { text: 'Backup log: ' },
      { text: 'https://nas.local/log?id=4', href: 'https://nas.local/log?id=4' },
      { text: '. Done.' },
    ])
    expect(linkify('mail ops@example.com or mailto:ops@example.com')).toEqual([
      { text: 'mail ops@example.com or ' },
      { text: 'mailto:ops@example.com', href: 'mailto:ops@example.com' },
    ])
  })

  it('keeps brackets that belong to the URL and drops ones that close the sentence', () => {
    expect(linkify('(see https://en.wikipedia.org/wiki/Skirl_(music))')).toEqual([
      { text: '(see ' },
      { text: 'https://en.wikipedia.org/wiki/Skirl_(music)', href: 'https://en.wikipedia.org/wiki/Skirl_(music)' },
      { text: ')' },
    ])
  })

  it('leaves everything else as text', () => {
    const text = '<img src=x onerror=alert(1)> javascript:alert(1) data:text/html,x'
    expect(linkify(text)).toEqual([{ text }])
    expect(linkify('')).toEqual([])
  })
})
