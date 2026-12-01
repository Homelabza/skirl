// SPDX-License-Identifier: AGPL-3.0-only

import { type RefObject, useLayoutEffect, useState } from 'react'

/**
 * Whether the box is wider than itself, so scrolls: measured again whenever
 * it or its content changes size. A box that scrolls is made one the
 * keyboard reaches (tabIndex 0), so it scrolls from the keyboard too.
 */
export function useScrolls(ref: RefObject<HTMLElement | null>): boolean {
  const [scrolls, setScrolls] = useState(false)
  useLayoutEffect(() => {
    const box = ref.current
    if (!box) return
    const measure = () => setScrolls(box.scrollWidth > box.clientWidth + 1)
    measure()
    const watch = new ResizeObserver(measure)
    watch.observe(box)
    if (box.firstElementChild) watch.observe(box.firstElementChild)
    return () => watch.disconnect()
  }, [ref])
  return scrolls
}
