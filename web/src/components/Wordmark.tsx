// SPDX-License-Identifier: AGPL-3.0-only

export function Wordmark({ as: Tag = 'div' }: { as?: 'div' | 'h1' }) {
  return (
    <Tag className="wordmark">
      <span className="wordmark-mark" aria-hidden="true" />
      skirl
    </Tag>
  )
}
