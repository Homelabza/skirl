// SPDX-License-Identifier: AGPL-3.0-only

import { type KeyboardEvent, useRef } from 'react'
import { panelId, TAB_LABELS, type TabId, tabId } from './topicLib.ts'

/**
 * The topic page's tabs (docs/design/mockups/topic-*.html): the ARIA tabs
 * pattern, arrow keys move between them, the selected one is in the URL.
 */
export function TopicTabs({ tabs, current, onSelect, base }: { tabs: TabId[]; current: TabId; onSelect: (t: TabId) => void; base: string }) {
  const refs = useRef<Partial<Record<TabId, HTMLButtonElement | null>>>({})
  const move = (e: KeyboardEvent, i: number) => {
    const next = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: tabs.length - 1 }[e.key]
    if (next === undefined) return
    e.preventDefault()
    const t = tabs[(next + tabs.length) % tabs.length]
    onSelect(t)
    refs.current[t]?.focus()
  }
  return (
    <div role="tablist" aria-label="Topic sections" className="topic-tabs">
      {tabs.map((t, i) => (
        <button
          key={t}
          ref={(el) => {
            refs.current[t] = el
          }}
          type="button"
          role="tab"
          id={tabId(base, t)}
          aria-selected={t === current}
          aria-controls={panelId(base, t)}
          tabIndex={t === current ? 0 : -1}
          className="topic-tab"
          onClick={() => onSelect(t)}
          onKeyDown={(e) => move(e, i)}
        >
          {TAB_LABELS[t]}
        </button>
      ))}
    </div>
  )
}
