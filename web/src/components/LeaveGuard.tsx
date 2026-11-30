// SPDX-License-Identifier: AGPL-3.0-only

import { AlertDialog } from '@base-ui/react/alert-dialog'
import { useEffect } from 'react'
import { useBlocker } from 'react-router'

/**
 * Asks before leaving a settings page with unsaved changes
 * (docs/specs/T1a-ui.md, section 1): another page of the app asks here;
 * closing or reloading the tab gets the browser's own question.
 */
export function LeaveGuard({ dirty }: { dirty: boolean }) {
  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && currentLocation.pathname !== nextLocation.pathname)
  useEffect(() => {
    if (!dirty) return
    const ask = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', ask)
    return () => window.removeEventListener('beforeunload', ask)
  }, [dirty])
  // The changes were saved (or undone) while the question was open.
  useEffect(() => {
    if (blocker.state === 'blocked' && !dirty) blocker.proceed()
  }, [blocker, dirty])
  return (
    <AlertDialog.Root
      open={blocker.state === 'blocked'}
      onOpenChange={(open) => {
        if (!open && blocker.state === 'blocked') blocker.reset()
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Backdrop className="dialog-backdrop" />
        <AlertDialog.Popup className="dialog">
          <AlertDialog.Title className="dialog-title">Leave without saving?</AlertDialog.Title>
          <AlertDialog.Description className="muted">The changes on this page are not saved.</AlertDialog.Description>
          <div className="dialog-actions">
            <AlertDialog.Close className="btn btn-primary">Stay and save</AlertDialog.Close>
            <button type="button" className="btn btn-outline" onClick={() => blocker.state === 'blocked' && blocker.proceed()}>
              Leave without saving
            </button>
          </div>
        </AlertDialog.Popup>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}
