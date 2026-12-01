// SPDX-License-Identifier: AGPL-3.0-only

import { matchRoutes, Navigate, type RouteObject } from 'react-router'
import { Inbox } from './routes/Inbox.tsx'
import { Install } from './routes/Install.tsx'
import { Login } from './routes/Login.tsx'
import { MessageLink } from './routes/MessageLink.tsx'
import { NotFound } from './routes/NotFound.tsx'
import { Loading, Root } from './routes/Root.tsx'
import { Search } from './routes/Search.tsx'
import { Settings, SettingsSection } from './routes/Settings.tsx'
import { Shell } from './routes/Shell.tsx'
import { TopicPage } from './routes/TopicPage.tsx'
import { Topics } from './routes/Topics.tsx'

// Deep links the server answers with the app (internal/api, internal/webui):
// /login, /setup, /install, /inbox, /topics, /topics/{name}, /search,
// /settings, /settings/{section}, /connect, /help, /help/{page}, /m/{id},
// /admin/{overview,people,topics,tokens,log,diagnostics}, /admin/settings,
// /admin/settings/{section}, /admin/templates, /admin/templates/{name|new}.
// /licences/LICENSE and /licences/THIRD_PARTY_NOTICES.md are not pages but
// files the server serves itself (internal/webui/licences.go): a plain
// link, never a <Link> (help/links.ts).
//
// handle.query: the query parameters a page reads from its address, the
// only ones a link to it may carry. web/tools/appLinks.test.ts resolves
// every link a server check, a delivery status, an error or a help page can
// produce against these routes, and checks the page reads each of these.
//
// An address with no page is one page, NotFound, inside the frame of the
// part of the app it is in (docs/specs/P1.md, section 1, decision 3): the
// app's (signed out, that frame asks for a sign-in first), or the admin
// console's for an admin; a member at any admin address gets the app's
// (routes/AdminShell.tsx).
type AdminSection = keyof typeof import('./admin/index.ts')

/** An admin section, from the console's own chunk. */
const admin = (name: AdminSection) => async () => ({ Component: (await import('./admin/index.ts'))[name] })

// The wizard and the admin console's frame are chunks of their own too:
// most visits need neither, so the first download does not carry them
// (docs/specs/T1a.md, section 1).
const setup = async () => ({ Component: (await import('./routes/Setup.tsx')).Setup })
// "Connect a system" (docs/specs/T1a.md, section 5), its own chunk too.
const connect = async () => ({ Component: (await import('./routes/Connect.tsx')).Connect })
// Help (docs/specs/T1a.md, section 6): the pages of docs/help/.
const help = async () => ({ Component: (await import('./routes/Help.tsx')).Help })

export const routes: RouteObject[] = [
  {
    element: <Root />,
    hydrateFallbackElement: <Loading />,
    children: [
      { path: '/setup', lazy: setup, handle: { query: ['step'] } },
      { path: '/login', element: <Login />, handle: { query: ['next'] } },
      { path: '/install', element: <Install /> },
      {
        path: '/admin',
        lazy: admin('AdminShell'),
        children: [
          { index: true, element: <Navigate to="/admin/overview" replace /> },
          { path: 'overview', lazy: admin('Overview') },
          { path: 'people', lazy: admin('People') },
          { path: 'topics', lazy: admin('AdminTopics') },
          { path: 'tokens', lazy: admin('AdminTokens') },
          { path: 'log', lazy: admin('DeliveryLog'), handle: { query: ['status', 'user', 'topic', 'device'] } },
          { path: 'diagnostics', lazy: admin('Diagnostics') },
          { path: 'templates', lazy: admin('AdminTemplates') },
          // T1a-ui: one template a page; new from a built-in with ?from=.
          { path: 'templates/new', lazy: admin('AdminTemplate'), handle: { query: ['from'] } },
          { path: 'templates/:name', lazy: admin('AdminTemplate') },
          { path: 'settings', lazy: admin('AdminSettings') },
          { path: 'settings/:section', lazy: admin('AdminSettingsSection') },
          // Inside the console's frame (an admin's only).
          { path: '*', element: <NotFound nearest={adminNearest} /> },
        ],
      },
      {
        element: <Shell />,
        children: [
          { path: '/', element: <Navigate to="/inbox" replace /> },
          { path: '/inbox', element: <Inbox />, handle: { query: ['filter'] } },
          { path: '/topics', element: <Topics />, handle: { query: ['new'] } },
          { path: '/topics/:name', element: <TopicPage />, handle: { query: ['tab', 'filter', 'sender'] } },
          { path: '/search', element: <Search />, handle: { query: ['q'] } },
          { path: '/settings', element: <Settings /> },
          { path: '/settings/:section', element: <SettingsSection /> },
          { path: '/connect', lazy: connect, handle: { query: ['sender', 'topic'] } },
          { path: '/help', lazy: help, handle: { query: ['q'] } },
          { path: '/help/:page', lazy: help },
          { path: '/m/:id', element: <MessageLink />, handle: { query: ['action'] } },
          // Inside the app's frame, once signed in.
          { path: '*', element: <NotFound nearest={nearestPage} /> },
        ],
      },
    ],
  },
]

/**
 * The nearest real page above an address the app has no page for: the
 * longest leading part of it that is one ("/topics/ops" for
 * "/topics/ops/x"), or "/" when none is.
 */
export function nearestPage(pathname: string): string {
  const parts = pathname.split('/').filter(Boolean)
  while (parts.length > 0) {
    parts.pop()
    const at = `/${parts.join('/')}`
    const leaf = matchRoutes(routes, at)?.at(-1)?.route
    if (leaf && leaf.path !== '*') return at
  }
  return '/'
}

/** The same in the admin console, where /admin itself is Overview. */
export function adminNearest(pathname: string): string {
  const at = nearestPage(pathname)
  return at === '/admin' ? '/admin/overview' : at
}
