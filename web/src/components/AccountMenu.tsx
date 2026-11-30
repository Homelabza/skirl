// SPDX-License-Identifier: AGPL-3.0-only

import { Menu } from '@base-ui/react/menu'
import { useNavigate } from 'react-router'
import type { User } from '../api/types.ts'
import { useSignOut } from './useSignOut.ts'

/** The signed-in user, with Settings and Sign out. */
export function AccountMenu({ user }: { user: User }) {
  const navigate = useNavigate()
  const signOut = useSignOut()
  const name = user.display_name || user.username
  return (
    <Menu.Root>
      <Menu.Trigger className="account-trigger">
        <span className="account-name">{name}</span>
        <span className="account-role">{user.role === 'admin' ? 'Admin' : 'Member'}</span>
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Positioner className="menu-positioner" side="top" align="start" sideOffset={6}>
          <Menu.Popup className="menu">
            <Menu.Item className="menu-item" onClick={() => navigate('/settings')}>
              Settings
            </Menu.Item>
            <Menu.Item className="menu-item" onClick={signOut}>
              Sign out
            </Menu.Item>
          </Menu.Popup>
        </Menu.Positioner>
      </Menu.Portal>
    </Menu.Root>
  )
}
