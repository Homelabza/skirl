// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { AdminNotFound } from '../admin/AdminNotFound.tsx'
import { nearestPage } from '../router.tsx'
import { ADMIN_SECTIONS } from '../admin/sections.ts'
import { NotFound } from './NotFound.tsx'

// An address the app has no page for: the page says which, and offers the
// nearest real one; under /admin/, the console's sections.

const at = (path: string, node: ReactNode) => renderToStaticMarkup(<MemoryRouter initialEntries={[path]}>{node}</MemoryRouter>)
const text = (html: string) => html.replace(/<[^>]+>/g, '')

describe('the nearest real page', () => {
  it('is the longest leading part of the address that is a page', () => {
    expect(nearestPage('/topics/ops/x')).toBe('/topics/ops')
    expect(nearestPage('/m/aB3dE5fG7hJ9/x')).toBe('/m/aB3dE5fG7hJ9')
    expect(nearestPage('/admin/log/x')).toBe('/admin/log')
    expect(nearestPage('/admin/templates/github/x')).toBe('/admin/templates/github')
    expect(nearestPage('/admin/deliveries')).toBe('/admin')
    expect(nearestPage('/nowhere/at/all')).toBe('/')
    expect(nearestPage('/nowhere')).toBe('/')
  })
})

describe('Nothing here', () => {
  it('says which address and links to the nearest page', () => {
    const html = at('/topics/ops/x', <NotFound nearest={nearestPage} />)
    expect(text(html)).toContain('Skirl has no page at /topics/ops/x.')
    expect(text(html)).toContain('The nearest page is /topics/ops. Or go to the inbox.')
    expect(html).toContain('href="/topics/ops"')
    expect(html).toContain('href="/inbox"')
  })

  it('offers the inbox when nothing above the address is a page', () => {
    const html = at('/nowhere', <NotFound nearest={nearestPage} />)
    expect(text(html)).toContain('Skirl has no page at /nowhere.')
    expect(text(html)).toContain('Go to the inbox')
    expect(text(html)).not.toContain('nearest')
  })
})

describe('Nothing here, in the admin console', () => {
  it('says which address and lists the sections', () => {
    const html = at('/admin/deliveries', <AdminNotFound nearest={nearestPage} />)
    expect(text(html)).toContain('The admin console has no page at /admin/deliveries.')
    expect(text(html)).not.toContain('The nearest page')
    for (const [path, label] of ADMIN_SECTIONS) expect(html).toMatch(new RegExp(`<li><a href="${path}"[^>]*>${label}</a></li>`))
  })

  it('links to the nearest page inside the console when there is one', () => {
    const html = at('/admin/log/x', <AdminNotFound nearest={nearestPage} />)
    expect(text(html)).toContain('The nearest page is /admin/log.')
    expect(html).toContain('href="/admin/log"')
  })
})
