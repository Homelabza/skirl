// SPDX-License-Identifier: AGPL-3.0-only

import { CSPProvider } from '@base-ui/react/csp-provider'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { LOCKED, setUnauthorizedHandler } from './api/client.ts'
import { guardBackForward } from './session/forget.ts'
import { isSigningOut, tellTabs } from './session/lock.ts'
import { registerWorker } from './push/worker.ts'
import { routes } from './router.tsx'
import './styles/fonts.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/controls.css'
import './styles/layout.css'
import './styles/messages.css'
import './styles/pages.css'
import './styles/push.css'
import './styles/topic-sheet.css'
import './styles/check-device.css'
import './styles/setup.css'
import './styles/diagnostics.css'
import './styles/console.css'
import './styles/message-extras.css'
import './styles/templates.css'
import './styles/settings.css'
import './styles/session.css'

const router = createBrowserRouter(routes)

const queryClient = new QueryClient({
  defaultOptions: {
    // No refetch on every focus: the event stream keeps pages current, and
    // a tab shown after a minute hidden refetches (api/live.ts).
    queries: { staleTime: 10_000, retry: 1, refetchOnWindowFocus: false },
  },
})

// A 401 anywhere: forget everything cached and sign in again, coming back
// here afterwards. A locked session (40140) goes to the same screen, which
// then asks only for the password, and every other tab locks too.
// (Creating the first admin on /setup expects its own answers and never
// gets here.)
setUnauthorizedHandler((err) => {
  const { pathname, search } = window.location
  // The sign-in screen already, or a sign-out in this tab going there
  // (its own requests answer 401 on the way: no way back is wanted).
  if (pathname === '/login' || isSigningOut()) return
  queryClient.clear()
  if (err.code === LOCKED) tellTabs({ type: 'locked' })
  void router.navigate(`/login?next=${encodeURIComponent(pathname + search)}`, { replace: true })
})

// A page frozen in the back/forward cache before a sign-out in this browser
// shows nothing of it when Back brings it back (session/forget.ts): hidden
// before it is drawn, then the sign-in screen.
guardBackForward(window, () => {
  document.body.hidden = true
  window.location.replace('/login')
})

registerWorker()

const root = document.getElementById('root')
if (!root) {
  throw new Error('skirl: #root element missing from index.html')
}

// disableStyleElements: Base UI never renders a <style> element (the CSP
// allows none); the components used here need none.
createRoot(root).render(
  <StrictMode>
    <CSPProvider disableStyleElements>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </CSPProvider>
  </StrictMode>,
)
