// SPDX-License-Identifier: AGPL-3.0-only

// Status is never colour alone: check, triangle and cross (SPEC section 11).
export function StatusIcon({ kind }: { kind: 'ok' | 'warning' | 'failed' }) {
  return (
    <svg className={`status-icon status-${kind}`} width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      {kind === 'ok' && (
        <>
          <circle cx="8" cy="8" r="6.5" />
          <path d="M5 8.2l2 2 4-4.4" />
        </>
      )}
      {kind === 'warning' && <path d="M8 2.2l6.2 11H1.8zM8 6.4v3.2M8 11.4v.2" />}
      {kind === 'failed' && (
        <>
          <circle cx="8" cy="8" r="6.5" />
          <path d="M5.6 5.6l4.8 4.8M10.4 5.6l-4.8 4.8" />
        </>
      )}
    </svg>
  )
}
