// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { externalPicture, namesPicture } from './externalImages.ts'

describe('pictures from other sites', () => {
  it('loads over HTTPS only', () => {
    expect(externalPicture('https://pics.example/a.png')).toBe('https://pics.example/a.png')
    for (const u of ['http://pics.example/a.png', 'javascript:alert(1)', 'data:image/png;base64,AAAA', '//pics.example/a.png', '/file/a.png', 'ftp://x/a.png', '', undefined])
      expect(externalPicture(u)).toBeNull()
  })

  // SEC2, XSS3: a message's picture must never make a reader's browser sign
  // in, or fail to, here or anywhere else.
  it('never loads this server, or an address that carries credentials, as a picture from another site', () => {
    const own = 'https://notify.example.com'
    expect(externalPicture('https://pics.example/a.png?size=2', own)).toBe('https://pics.example/a.png?size=2')
    for (const u of [
      'https://notify.example.com/v1/account?auth=QmFzaWMgeDp5',
      'https://notify.example.com/alerts/json?poll=1',
      'https://NOTIFY.example.com:443/file/abc.png',
      'https://reader:wrong@pics.example/a.png',
      'https://:secret@pics.example/a.png',
      'https://other-ntfy.example/v1/account?auth=QmFzaWMgeDp5',
      'https://other-ntfy.example/t/json?Authorization=QmVhcmVyIHg',
      'https://api.example/chart.png?access_token=abc',
      'https://api.example/chart.png?x=1&AUTH=abc',
    ])
      expect(externalPicture(u, own), u).toBeNull()
  })

  it('tells a picture by its name or path', () => {
    expect(namesPicture('door.JPG')).toBe(true)
    expect(namesPicture('attachment', 'https://cam.example/snap.webp?t=1')).toBe(true)
    expect(namesPicture('report.pdf', 'https://x.example/report.pdf')).toBe(false)
    expect(namesPicture(undefined, 'https://x.example/png')).toBe(false)
  })
})
