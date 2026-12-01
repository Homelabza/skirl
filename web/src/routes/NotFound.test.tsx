// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { adminNearest, nearestPage } from '../router.tsx'
import { NotFound } from './NotFound.tsx'

// An address the app has no page for: one page wherever it is (docs/specs/
// P1.md, section 1, decision 3), which says which address and offers the
// nearest real page, else the inbox. e2e/notFoundChecks.ts holds it to
// the same in every frame, a member's at an admin address included.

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

  it('is Overview for the admin console itself', () => {
    expect(adminNearest('/admin/deliveries')).toBe('/admin/overview')
    expect(adminNearest('/admin/log/x')).toBe('/admin/log')
  })
})

describe('Nothing here', () => {
  it('says which address and links to the nearest page', () => {
    const html = at('/topics/ops/x', <NotFound nearest={nearestPage} />)
    expect(text(html)).toBe('Nothing hereSkirl has no page at /topics/ops/x.The nearest page is /topics/ops. Or go to the inbox.')
    expect(html).toContain('<h1 class="page-title">Nothing here</h1>')
    expect(html).toContain('href="/topics/ops"')
    expect(html).toContain('href="/inbox"')
  })

  it('offers the inbox when nothing above the address is a page', () => {
    const html = at('/nowhere', <NotFound nearest={nearestPage} />)
    expect(text(html)).toBe('Nothing hereSkirl has no page at /nowhere.Go to the inbox')
  })

  it('is the same page in the admin console, with its nearest page', () => {
    expect(text(at('/admin/log/x', <NotFound nearest={adminNearest} />))).toBe('Nothing hereSkirl has no page at /admin/log/x.The nearest page is /admin/log. Or go to the inbox.')
    expect(text(at('/admin/deliveries', <NotFound nearest={adminNearest} />))).toContain('The nearest page is /admin/overview.')
  })
})
