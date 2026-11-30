// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { appriseURL, copyText, EXAMPLE, hostOf, SNIPPETS, type SnippetParams } from './snippets.ts'

const p: SnippetParams = { server: 'https://notify.example.com', topic: 'backups', token: 'tk_abc', username: 'ann' }

describe('snippets', () => {
  it('has one entry per tool the spec names, each with an id the integration test knows', () => {
    expect(SNIPPETS.map((s) => s.id)).toEqual(['curl', 'shell', 'python', 'apprise', 'uptime-kuma', 'home-assistant'])
  })

  it('fills in server, topic and token', () => {
    for (const s of SNIPPETS.filter((x) => x.usesToken)) {
      const text = copyText(s.render(p))
      expect(text, s.id).toContain('tk_abc')
      expect(text, s.id).toContain('backups')
    }
    expect(copyText(SNIPPETS[0].render(p))).toContain('https://notify.example.com/backups')
  })

  it('keeps the token out of the shell function itself', () => {
    const r = SNIPPETS.find((s) => s.id === 'shell')!.render(p)
    const lines = r.kind === 'code' ? r.text.split('\n') : []
    const body = lines.slice(lines.indexOf('notify() {'), lines.indexOf('}') + 1)
    expect(body.length).toBeGreaterThan(2)
    expect(body.join('\n')).not.toContain('tk_abc')
    expect(body.join('\n')).toContain('$SKIRL_TOKEN')
  })

  // docs/specs/T3.md, item 19 (run as copied: tools/shellSnippet.test.ts).
  it('sets the token on a line of its own, kept when SKIRL_TOKEN is already set', () => {
    const r = SNIPPETS.find((s) => s.id === 'shell')!.render(p)
    const lines = r.kind === 'code' ? r.text.split('\n') : []
    expect(lines.filter((l) => !l.startsWith('#') && l.includes('tk_abc'))).toEqual(['SKIRL_TOKEN="${SKIRL_TOKEN:-tk_abc}"'])
  })

  // docs/specs/T3.md, item 18. Uptime Kuma 2.5.12's ntfy sender
  // (server/notification-providers/ntfy.js) sends Down messages at Priority
  // for DOWN-events, and Up and Test messages at Priority.
  it('makes Uptime Kuma’s Down messages high, and its Up and Test messages default', () => {
    const kuma = SNIPPETS.find((s) => s.id === 'uptime-kuma')!
    const r = kuma.render(p)
    const f = Object.fromEntries((r.kind === 'fields' ? r.fields : []).map((x) => [x.label, x.value]))
    expect(Number(f.Priority), 'Up and Test').toBeLessThanOrEqual(3)
    expect(Number(f['Priority for DOWN-events']), 'Down').toBe(4)
    expect(kuma.intro).toContain('Set Up Notification')
  })

  it('picks ntfys:// for https and ntfy:// for plain http, with the port', () => {
    expect(appriseURL(p)).toBe('ntfys://tk_abc@notify.example.com/backups')
    expect(appriseURL({ ...p, server: 'http://10.0.0.5:8080' })).toBe('ntfy://tk_abc@10.0.0.5:8080/backups')
    expect(hostOf('https://h.example:8443')).toBe('h.example:8443')
  })

  it('signs Home Assistant in with the user name, not a token', () => {
    const r = SNIPPETS.find((s) => s.id === 'home-assistant')!.render(p)
    expect(copyText(r)).toContain('Username: ann')
    expect(copyText(r)).not.toContain('tk_abc')
  })

  it('sends the example message from the code snippets', () => {
    for (const id of ['curl', 'shell', 'python', 'apprise']) {
      const text = copyText(SNIPPETS.find((s) => s.id === id)!.render(p))
      expect(text, id).toContain(EXAMPLE.title)
      expect(text, id).toContain(EXAMPLE.message)
    }
  })
})
