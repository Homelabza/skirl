// SPDX-License-Identifier: AGPL-3.0-only

import { compiler, type MarkdownToJSX } from 'markdown-to-jsx'
import { createContext, type ReactNode, useContext, useMemo } from 'react'
import { ownFile } from '../lib/attachments.ts'
import { externalPicture, useExternalImages } from '../lib/externalImages.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { Picture } from './Picture.tsx'

// A message flagged as Markdown, opened (docs/specs/M6b.md, section 4).
// markdown-to-jsx builds React elements, never HTML: raw HTML is not
// parsed (it shows as text), links go through the M3 allow-list, and a
// picture loads only from this server's /file/. Anything else is a link.

/** Inside a link: a link in its text is only text (no nested anchors). */
const InLink = createContext(false)

type LinkProps = { href?: string; title?: string; children?: ReactNode }

function Link({ href, title, children }: LinkProps) {
  const nested = useContext(InLink)
  const url = safeUrl(href)
  if (nested || !url) return <span>{children}</span>
  return (
    <InLink.Provider value={true}>
      <a {...linkProps(url)} title={title}>
        {children}
      </a>
    </InLink.Provider>
  )
}

type ImageProps = { src?: string; alt?: string; title?: string }

function Image({ src, alt, title }: ImageProps) {
  const external = useExternalImages()
  const own = ownFile(src)
  if (own) return <img className="md-img" src={own} alt={alt ?? ''} title={title} loading="lazy" decoding="async" />
  // From another site: loaded only when the setting is on, over HTTPS;
  // otherwise a link to it, named by its text.
  const link = <Link href={src}>{alt || src || 'Picture'}</Link>
  const remote = external ? externalPicture(src) : null
  return remote ? <Picture className="md-img" src={remote} alt={alt ?? ''} fallback={link} /> : link
}

/**
 * Headings sit below the message's own title (an h3), at body size steps:
 * # is an h4, ## an h5, the rest h6.
 */
function heading(level: 4 | 5 | 6) {
  const Tag = `h${level}` as const
  return function Heading({ children }: { children?: ReactNode }) {
    return <Tag className={`md-h md-h${level}`}>{children}</Tag>
  }
}

const H4 = heading(4)
const H5 = heading(5)
const H6 = heading(6)

const options: MarkdownToJSX.Options = {
  disableParsingRawHTML: true,
  ignoreHTMLBlocks: true,
  disableFrontmatter: true,
  forceBlock: true,
  wrapper: null,
  overrides: {
    a: { component: Link },
    img: { component: Image },
    h1: { component: H4 },
    h2: { component: H5 },
    h3: { component: H6 },
    h4: { component: H6 },
    h5: { component: H6 },
    h6: { component: H6 },
  },
}

/** Markdown text, rendered. */
export function Markdown({ text }: { text: string }) {
  const out = useMemo(() => compiler(text, options), [text])
  return <div className="md">{out}</div>
}
