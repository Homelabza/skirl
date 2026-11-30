// SPDX-License-Identifier: AGPL-3.0-only

import { type TextareaHTMLAttributes, useLayoutEffect, useRef } from 'react'

type Props = Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'value' | 'rows'> & { value: string; rows?: number }

/**
 * A textarea that shows at least rows lines (four unless said) and grows
 * with what is in it, so nothing is hidden behind a scroll bar
 * (docs/specs/T1a-ui.md, section 2). It grows again when its width changes
 * and lines wrap differently.
 */
export function AutoTextarea({ value, rows = 4, ...rest }: Props) {
  const ref = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const fit = () => {
      el.style.height = 'auto'
      el.style.height = `${el.scrollHeight + el.offsetHeight - el.clientHeight}px`
    }
    fit()
    let width = el.clientWidth
    const watch = new ResizeObserver(() => {
      if (el.clientWidth === width) return
      width = el.clientWidth
      fit()
    })
    watch.observe(el)
    return () => watch.disconnect()
  }, [value])
  return <textarea ref={ref} {...rest} rows={rows} value={value} />
}
