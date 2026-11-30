// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { buildParts, cleanLabel, type Existing, NO_PICKS, pathOf, pathText, read, replacing, replacingText, valueAt, valuesSeen } from './captureTemplate.ts'

const kuma = { heartbeat: { status: 0, msg: 'timeout' }, monitor: { name: 'Mail', url: 'https://mail.example.com', 'last-check': 'x' }, alerts: [{ id: 'a' }] }

describe('paths into a body', () => {
  it('reads values, and nothing where there is none', () => {
    expect(valueAt(kuma, ['monitor', 'name'])).toBe('Mail')
    expect(valueAt(kuma, ['alerts', 0, 'id'])).toBe('a')
    expect(valueAt(kuma, ['alerts', 3, 'id'])).toBeUndefined()
    expect(valueAt(kuma, ['monitor', 'name', 'deeper'])).toBeUndefined()
    expect(pathText(['alerts', 0, 'id'])).toBe('alerts[0].id')
    expect(pathOf('data.title')).toEqual(['data', 'title'])
  })

  it('lists the values seen at a path, as text, once each', () => {
    const bodies = [kuma, { heartbeat: { status: 1 } }, { heartbeat: { status: 0 } }, { heartbeat: null }]
    expect(valuesSeen(bodies, ['heartbeat', 'status'])).toEqual(['0', '1'])
  })
})

describe('reading safely', () => {
  it('puts every step inside with, and guards list indexes', () => {
    expect(read(['monitor', 'name'], (l) => `{{ ${l} }}`)).toBe('{{ with .monitor }}{{ .name }}{{ end }}')
    expect(read(['monitor', 'last-check'], (l) => `{{ ${l} }}`)).toBe('{{ with .monitor }}{{ (index . "last-check") }}{{ end }}')
    expect(read(['alerts', 2, 'id'], (l) => `{{ ${l} }}`)).toBe('{{ with .alerts }}{{ if gt (len .) 2 }}{{ with (index . 2) }}{{ .id }}{{ end }}{{ end }}{{ end }}')
  })

  it('keeps braces out of labels', () => {
    expect(cleanLabel(' {{ .x }} Host\\ ')).toBe('.x  Host')
  })
})

describe('the template', () => {
  it('is the generic one where nothing was picked', () => {
    const p = buildParts(NO_PICKS)
    expect([p.title, p.message, p.priority, p.tags, p.click, p.sequence_id]).toEqual([
      '{{ auto "title" }}',
      '{{ auto "message" }}',
      '{{ auto "priority" }}',
      '{{ auto "tags" }}',
      '{{ auto "link" }}',
      '{{ auto "sequence_id" }}',
    ])
  })

  it('reads each pick, commented, and maps the priority values seen', () => {
    const p = buildParts({
      title: ['monitor', 'name'],
      message: [
        { path: ['heartbeat', 'msg'], label: 'Status' },
        { path: ['monitor', 'url'], label: '' },
      ],
      priority: { path: ['heartbeat', 'status'], levels: { '0': 5, '1': 2, '2': 0 } },
      tags: [['monitor', 'name']],
      link: ['monitor', 'url'],
    })
    expect(p.title).toBe('{{- /* The title: monitor.name in the message. */ -}}\n{{- with .monitor }}{{ with .name }}{{ . }}{{ end }}{{ end }}')
    expect(p.message).toBe(
      [
        '{{- /* The message: each value picked, one a line; one missing from a message is left out. */ -}}',
        '{{- with .heartbeat }}{{ with .msg }}Status: {{ . }}\\n{{ end }}{{ end -}}',
        '{{- with .monitor }}{{ with .url }}{{ . }}\\n{{ end }}{{ end -}}',
      ].join('\n'),
    )
    expect(p.priority).toBe(
      '{{- /* The priority, from heartbeat.status: each value seen and the level it means; any other value, 3 Default. */ -}}\n' +
        '{{- with .heartbeat }}{{ $v := toString .status }}{{ if eq $v "0" }}5{{ else if eq $v "1" }}2{{ end }}{{ end }}',
    )
    expect(p.tags).toContain('{{- with .monitor }}{{ with .name }}{{ . }},{{ end }}{{ end -}}')
    expect(p.click).toContain('{{- with .monitor }}{{ with .url }}{{ . }}{{ end }}{{ end }}')
    expect(p.sequence_id).toBe('{{ auto "sequence_id" }}')
  })

  it('cannot be ended early by a key in a comment', () => {
    expect(buildParts({ ...NO_PICKS, title: ['a*/b'] }).title).toContain('/* The title: a* /b in the message. */')
  })
})

// docs/specs/T3.md, D11: saving over a name asks first, saying what goes.
describe('saving over a template', () => {
  const existing: Existing[] = [
    { name: 'generic', builtin: true, custom: false, aliases: ['auto'] },
    { name: 'github', builtin: true, custom: false },
    { name: 'gitea', builtin: true, custom: false, aliases: ['forgejo'] },
    { name: 'github', builtin: false, custom: true, replaces: true },
    { name: 'kuma', builtin: false, custom: true },
  ]

  it('says which kind it replaces, and nothing for a new name', () => {
    expect(replacing('mytool', existing)).toBeNull()
    expect(replacing('generic', existing)).toEqual({ kind: 'builtin', name: 'generic' })
    expect(replacing('kuma', existing)).toEqual({ kind: 'saved', name: 'kuma', ofBuiltin: false })
    expect(replacing('github', existing)).toEqual({ kind: 'saved', name: 'github', ofBuiltin: true })
    expect(replacing('forgejo', existing)).toEqual({ kind: 'alias', name: 'forgejo', of: 'gitea' })
    expect(replacing('auto', [])).toBeNull()
  })

  it('names what goes in plain words', () => {
    expect(replacingText({ kind: 'builtin', name: 'generic' })).toMatch(/^generic is a built-in template\. Saving replaces it .*\?template=generic/)
    expect(replacingText({ kind: 'saved', name: 'kuma', ofBuiltin: false })).toMatch(/^A template saved here is already called kuma\. Saving replaces it/)
    expect(replacingText({ kind: 'saved', name: 'github', ofBuiltin: true })).toMatch(/its own github, in place of the built-in/)
    expect(replacingText({ kind: 'alias', name: 'auto', of: 'generic' })).toMatch(/^auto is another name for the built-in generic/)
  })
})
