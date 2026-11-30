// SPDX-License-Identifier: AGPL-3.0-only

import { Fragment } from 'react'
import { highlight } from '../lib/highlight.ts'
import { linkify, linkProps } from '../lib/links.ts'

function Marked({ text, words }: { text: string; words?: string[] }) {
  if (!words || words.length === 0) return <>{text}</>
  return (
    <>
      {highlight(text, words).map((p, i) => (p.mark ? <mark key={i}>{p.text}</mark> : <Fragment key={i}>{p.text}</Fragment>))}
    </>
  )
}

/**
 * Publisher text, always as text: allowed URLs become links, search words
 * are marked. Nothing is ever parsed as HTML (Markdown included, in M3).
 */
export function RichText({ text, words, links = true }: { text: string; words?: string[]; links?: boolean }) {
  if (!links) return <Marked text={text} words={words} />
  return (
    <>
      {linkify(text).map((s, i) =>
        s.href ? (
          <a key={i} {...linkProps(s.href)}>
            <Marked text={s.text} words={words} />
          </a>
        ) : (
          <Marked key={i} text={s.text} words={words} />
        ),
      )}
    </>
  )
}
