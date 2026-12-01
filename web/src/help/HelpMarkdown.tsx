// SPDX-License-Identifier: AGPL-3.0-only

import { compiler, type MarkdownToJSX, RuleType } from 'markdown-to-jsx'
import { createElement, isValidElement, type MouseEvent, type ReactNode, type RefObject, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { CopyButton } from '../components/CopyButton.tsx'
import { copy } from '../lib/clipboard.ts'
import { emojiText } from '../lib/emojiText.ts'
import { slug } from '../lib/slug.ts'
import { isSender } from '../topic/senders.ts'
import { helpLinkTarget } from './links.ts'
import { type HelpPage, helpHref } from './pages.ts'
import { fenceLanguage } from './fence.ts'
import { SetupHere } from './SetupHere.tsx'

// A help page from docs/help/, rendered with the app's Markdown library
// (markdown-to-jsx: React elements, raw HTML never parsed). Headings get
// GitHub's anchors, so links to a heading work on GitHub and here, and each
// has a link of its own that copies its address (docs/specs/T2.md, section
// 3); links between help pages stay in the app; links to the rest of docs/
// and to the repository's own files (../../CHANGELOG.md) go to the file on
// GitHub, but for the licences, which this server serves itself (links.ts).
// A ```text block is what a command prints: shown apart, with nothing to
// copy. A table or a printed line too wide for the column scrolls in a box
// of its own, words whole, which the keyboard then reaches (docs/specs/
// P1.md, section 1); a tag's emoji is shown as the inbox shows it
// (lib/emojiText.ts).

function HelpLink({ href = '', children }: { href?: string; children?: ReactNode }) {
  const to = helpLinkTarget(href)
  if (!to) return <span>{children}</span>
  if ('app' in to) return to.app.startsWith('#') ? <a href={to.app}>{children}</a> : <Link to={to.app}>{children}</Link>
  return (
    <a href={'file' in to ? to.file : to.out} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  )
}

/** The text of a code block's <code> child. */
function codeText(children: ReactNode): { text: string; lang: string } {
  const code = Array.isArray(children) ? children[0] : children
  if (isValidElement<{ children?: ReactNode; className?: string }>(code)) {
    const text = typeof code.props.children === 'string' ? code.props.children : String(code.props.children ?? '')
    return { text, lang: fenceLanguage(code.props.className) }
  }
  return { text: String(children ?? ''), lang: '' }
}

/** Whether the box is wider than itself, so scrolls: measured again whenever it or its content changes size. */
function useScrolls(ref: RefObject<HTMLElement | null>): boolean {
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

/**
 * What a command prints: it wraps at spaces only, each word whole (a span
 * that never breaks, not even after a hyphen: "--data-dir"); a word longer
 * than the box scrolls, from the keyboard too.
 */
function Printed({ body }: { body: string }) {
  const ref = useRef<HTMLPreElement>(null)
  const scrolls = useScrolls(ref)
  const parts = body.split(/(\s+)/).map((p, i) => (i % 2 === 1 || p === '' ? p : <span key={i} className="code-word">{p}</span>))
  return (
    <div className="code-block code-output">
      <div className="code-head">
        <span className="dim">It prints</span>
      </div>
      <pre className="code" ref={ref} tabIndex={scrolls ? 0 : undefined}>
        {parts}
      </pre>
    </div>
  )
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const { text, lang } = codeText(children)
  const body = text.replace(/\n$/, '')
  if (lang === 'text') return <Printed body={body} />
  return (
    <div className="code-block">
      <div className="code-head">
        <span className="mono dim">{lang || 'text'}</span>
        <CopyButton text={body} label="Copy" />
      </div>
      {/* A long line scrolls: reachable from the keyboard too. */}
      <pre className="code" tabIndex={0}>
        {body}
      </pre>
    </div>
  )
}

/** The words of a heading's children, for the copy link's name. */
function words(children: ReactNode): string {
  if (typeof children === 'string' || typeof children === 'number') return String(children)
  if (Array.isArray(children)) return children.map(words).join('')
  if (isValidElement<{ children?: ReactNode }>(children)) return words(children.props.children)
  return ''
}

/** A heading's own link: its address, copied when clicked. */
function HeadingLink({ href, name }: { href: string; name: string }) {
  const [copied, setCopied] = useState(false)
  const click = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return // a new tab, as any link
    e.preventDefault()
    window.history.replaceState(window.history.state, '', href)
    void copy(new URL(href, window.location.origin).href).then((ok) => {
      if (!ok) return
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    })
  }
  return (
    <a className="heading-link" href={href} onClick={click} aria-label={`Copy the link to “${name}”`} title="Copy the link to this heading">
      {copied ? 'Link copied' : '#'}
    </a>
  )
}

/** The id of the heading a table stands under: the one before it on the page. */
function headingAbove(box: HTMLElement): string | undefined {
  let el: Element | null = box
  while (el?.parentElement && !el.parentElement.classList.contains('help-md')) el = el.parentElement
  for (let at = el?.previousElementSibling; at; at = at.previousElementSibling) {
    const id = at.querySelector(':scope.help-heading :is(h1, h2, h3, h4)')?.id
    if (id) return id
  }
  return undefined
}

/**
 * A table, in a box that scrolls when the table is wider than the column:
 * then a region named by the heading above it, which the keyboard reaches
 * and so scrolls. Its words stay whole (help.css).
 */
function Table({ children, ...rest }: { children?: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const scrolls = useScrolls(ref)
  const [under, setUnder] = useState<string>()
  useLayoutEffect(() => {
    if (scrolls && ref.current) setUnder(headingAbove(ref.current))
  }, [scrolls])
  const region = scrolls ? { role: 'region', tabIndex: 0, ...(under ? { 'aria-labelledby': under } : { 'aria-label': 'Table' }) } : {}
  return (
    <div className="help-table" ref={ref} {...region}>
      <table {...rest}>{children}</table>
    </div>
  )
}

/**
 * Code in a line of text; one without a space (a flag, a name, a path) is
 * marked, so a table keeps it on one line. One that lists names with commas
 * (127.0.0.0/8,::1/128) is a list: it may break after a comma, and each name
 * stays whole.
 */
function InlineCode({ children, className, ...rest }: { children?: ReactNode; className?: string }) {
  const name = typeof children === 'string' && !/\s/.test(children)
  if (name && /,./.test(children)) {
    const names = children.split(/(?<=,)/)
    return (
      <code {...rest} className={[className, 'code-list'].filter(Boolean).join(' ')}>
        {names.map((n, i) => (
          <span key={i}>
            {i > 0 && <wbr />}
            <span className="code-name">{n}</span>
          </span>
        ))}
      </code>
    )
  }
  return (
    <code {...rest} className={[className, name ? 'code-name' : ''].filter(Boolean).join(' ') || undefined}>
      {children}
    </code>
  )
}

function headings(page: HelpPage): MarkdownToJSX.Overrides {
  const heading = (level: number) =>
    function Heading({ id, children }: { id?: string; children?: ReactNode }) {
      const href = level === 1 || !id ? helpHref(page) : helpHref(page, id)
      return (
        <div className={`help-heading help-heading-${level}`}>
          {createElement(`h${level}`, { id }, children)}
          <HeadingLink href={href} name={words(children)} />
        </div>
      )
    }
  return { h1: { component: heading(1) }, h2: { component: heading(2) }, h3: { component: heading(3) }, h4: { component: heading(4) } }
}

function options(page: HelpPage): MarkdownToJSX.Options {
  return {
    disableParsingRawHTML: true,
    ignoreHTMLBlocks: true,
    disableFrontmatter: true,
    forceBlock: true,
    wrapper: null,
    slugify: (s) => slug(s.replace(/`/g, '')),
    // Text, not code: a tag's emoji as the inbox shows it.
    renderRule: (next, node) => (node.type === RuleType.text ? emojiText(node.text) : next()),
    overrides: {
      a: { component: HelpLink },
      pre: { component: CodeBlock },
      code: { component: InlineCode },
      table: { component: Table },
      ...headings(page),
    },
  }
}

/** A sender's page's generated "where to do it" (topic/senderHelp.ts): text on GitHub, buttons here. */
const SETUP_BLOCK = /<!-- generated:setup -->\n[\s\S]*?<!-- end:setup -->\n?/

/**
 * docs/help Markdown, rendered. HTML comments (test markers) are left out;
 * a sender's page's setup block becomes its buttons (SetupHere).
 */
export function HelpMarkdown({ page, text }: { page: HelpPage; text: string }) {
  const out = useMemo(() => {
    const md = (t: string) => compiler(t.replace(/<!--[\s\S]*?-->\n?/g, ''), options(page))
    const block = SETUP_BLOCK.exec(text)
    if (!block || !isSender(page)) return { before: md(text), setup: null, after: null }
    return { before: md(text.slice(0, block.index)), setup: page, after: md(text.slice(block.index + block[0].length)) }
  }, [page, text])
  return (
    <div className="help-md">
      {out.before}
      {out.setup && <SetupHere id={out.setup} />}
      {out.after}
    </div>
  )
}
