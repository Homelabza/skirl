// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { actionNote } from './actions.ts'

describe('action buttons before they are pressed', () => {
  it('says why one cannot be pressed', () => {
    expect(actionNote({ action: 'broadcast', label: 'Tell' }, 'ok')).toBe('Works in the Android app only')
    expect(actionNote({ id: 'a', action: 'http', label: 'Open', url: 'https://x.example' }, 'needs-https')).toBe('Needs HTTPS')
    expect(actionNote({ id: 'a', action: 'http', label: 'Open', url: 'https://x.example' }, 'unsupported')).toBe('Needs a browser with service workers')
    expect(actionNote({ action: 'http', label: 'Open', url: 'https://x.example' }, 'ok')).toBe('This action cannot run')
    expect(actionNote({ action: 'view', label: 'Go', url: 'javascript:alert(1)' }, 'ok')).toBe('This link is not allowed')
    expect(actionNote({ action: 'copy', label: 'Copy' }, 'ok')).toBe('Nothing to copy')
    expect(actionNote({ action: 'teleport', label: '?' }, 'ok')).toBe('Not supported')
  })

  it('has nothing to say when it can be pressed', () => {
    expect(actionNote({ id: 'a', action: 'http', label: 'Open', url: 'https://x.example' }, 'ok')).toBeNull()
    expect(actionNote({ action: 'view', label: 'Go', url: 'https://x.example' }, 'needs-https')).toBeNull()
    expect(actionNote({ action: 'copy', label: 'Copy', value: '1' }, 'ok')).toBeNull()
  })
})
