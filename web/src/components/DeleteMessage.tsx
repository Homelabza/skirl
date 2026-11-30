// SPDX-License-Identifier: AGPL-3.0-only

import { AlertDialog } from '@base-ui/react/alert-dialog'
import { useDeleteMessage } from '../api/queries.ts'
import type { Message } from '../api/types.ts'
import { ErrorText } from './ErrorText.tsx'

/**
 * The question before More → Delete: it goes for everyone, with its
 * earlier versions and its file, and cannot be brought back.
 */
export function DeleteMessage({ message: m, open, onOpenChange }: { message: Message; open: boolean; onOpenChange: (open: boolean) => void }) {
  const del = useDeleteMessage()
  const versions = (m.updates ?? 0) > 0
  return (
    <AlertDialog.Root
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o)
        if (!o) del.reset()
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Backdrop className="dialog-backdrop" />
        <AlertDialog.Popup className="dialog">
          <AlertDialog.Title className="dialog-title">Delete this message?</AlertDialog.Title>
          <AlertDialog.Description className="muted">
            It is removed for everyone who follows {m.topic}
            {versions ? ', with its earlier versions' : ''}
            {m.attachment ? ' and its file' : ''}, and cannot be brought back. Its notification goes too: at once in Chrome, Edge and Firefox; in
            Safari and on an iPhone, when the next notification arrives or Skirl is opened.
          </AlertDialog.Description>
          {del.isError && (
            <p className="form-error" role="alert">
              <ErrorText error={del.error} />
            </p>
          )}
          <div className="dialog-actions">
            <button type="button" className="btn btn-danger" disabled={del.isPending} onClick={() => del.mutate(m, { onSuccess: () => onOpenChange(false) })}>
              {del.isPending ? 'Deleting…' : 'Delete'}
            </button>
            <AlertDialog.Close className="btn btn-outline">Keep it</AlertDialog.Close>
          </div>
        </AlertDialog.Popup>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}
