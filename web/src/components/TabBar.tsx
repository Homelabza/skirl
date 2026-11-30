// SPDX-License-Identifier: AGPL-3.0-only

import { NavLink } from 'react-router'

/** The phone layout's bottom tabs (below 720 px). */
export function TabBar() {
  return (
    <nav className="tabbar" aria-label="Sections">
      <NavLink to="/inbox">Inbox</NavLink>
      <NavLink to="/topics">Topics</NavLink>
      <NavLink to="/search">Search</NavLink>
      <NavLink to="/settings">Settings</NavLink>
    </nav>
  )
}
