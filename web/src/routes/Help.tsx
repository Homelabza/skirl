// SPDX-License-Identifier: AGPL-3.0-only

// Help, inside the app (docs/specs/T1a.md, section 6; docs/specs/T2.md,
// sections 2 and 3): /help is the index, every page under its group with
// one line; /help/<page> is a page of docs/help/; /help?q= searches every
// page in the browser.

import { Fragment, useEffect, useRef, useState } from 'react'
import { Link, NavLink, useLocation, useNavigate, useOutletContext, useParams, useSearchParams } from 'react-router'
import { useOverview } from '../api/manage.ts'
import type { User } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { HELP_CONTENTS, HELP_GROUPS } from '../help/contents.ts'
import { HelpFooter } from '../help/HelpFooter.tsx'
import { HelpMarkdown } from '../help/HelpMarkdown.tsx'
import { type HelpPage, helpHref, isHelpPage, loadHelp } from '../help/pages.ts'
import { type HelpSection, marks, queryWords, searchHelp, sectionsOf } from '../help/search.ts'
import { useTitle } from '../lib/title.ts'
import '../styles/help.css'

let sections: Promise<HelpSection[]> | null = null

/** Every page's sections, loaded once, the first time Help is searched. */
function allSections(): Promise<HelpSection[]> {
  sections ??= Promise.all(HELP_CONTENTS.map(async (p) => sectionsOf(p.id, p.title, await loadHelp(p.id)))).then((all) => all.flat())
  // A page that failed to load is tried again next time.
  sections.catch(() => {
    sections = null
  })
  return sections
}

export function Help() {
  const { page } = useParams()
  const [params] = useSearchParams()
  const q = params.get('q') ?? ''
  const index = page === undefined
  const id: HelpPage | null = index ? null : isHelpPage(page) ? page : null
  const { hash } = useLocation()
  // The page loaded last, or that it failed; shown only while it is the one asked for.
  const [loaded, setLoaded] = useState<{ id: string; text: string | null } | null>(null)
  const current = HELP_CONTENTS.find((p) => p.id === id)
  useTitle(q ? `Help: “${q}”` : current ? `Help: ${current.title}` : 'Help')
  // The version, at the foot under the licences: for admins only, as
  // Overview and ntfy's /v1/version give it (never to a signed-out visitor
  // or a token).
  const user = useOutletContext<User | undefined>()
  const overview = useOverview(user?.role === 'admin', true)
  const version = user?.role === 'admin' ? overview.data?.version : undefined

  useEffect(() => {
    if (!id) return
    let live = true
    loadHelp(id).then(
      (text) => live && setLoaded({ id, text }),
      () => live && setLoaded({ id, text: null }),
    )
    return () => {
      live = false
    }
  }, [id])

  // A link to a heading: show it once the page is there.
  const text = loaded?.id === id ? loaded.text : null
  const failed = loaded?.id === id && loaded.text === null
  useEffect(() => {
    if (!text || q) return
    const target = hash ? document.getElementById(decodeURIComponent(hash.slice(1))) : null
    if (target) target.scrollIntoView({ block: 'start' })
    else window.scrollTo({ top: 0 })
  }, [text, hash, q])

  // The list of pages scrolls on its own beside the page: when a page
  // opens, its entry is brought into the list's view, in the middle, if it
  // was outside (the RC1 review, item 7: a page far down the list opened
  // with its entry out of sight). Only the list moves, not the window.
  const nav = useRef<HTMLElement>(null)
  useEffect(() => {
    const list = nav.current
    const entry = list?.querySelector<HTMLElement>('[aria-current="page"]')
    if (!list || !entry || entry.getClientRects().length === 0) return
    const box = list.getBoundingClientRect()
    const r = entry.getBoundingClientRect()
    if (r.top < box.top || r.bottom > box.bottom) list.scrollTop += r.top - box.top - (box.height - r.height) / 2
  }, [id])

  return (
    <div className="help">
      <nav className="help-nav" aria-label="Help pages" ref={nav}>
        <SearchField q={q} />
        {!index && (
          <Link className="help-nav-all" to="/help">
            All help pages
          </Link>
        )}
        <div className="help-nav-groups">
          {HELP_GROUPS.map((g) => (
            <Fragment key={g.id}>
              <p className="help-nav-title" id={`help-nav-${g.id}`}>
                {g.title}
              </p>
              <ul aria-labelledby={`help-nav-${g.id}`}>
                {HELP_CONTENTS.filter((p) => p.group === g.id).map((p) => (
                  <li key={p.id}>
                    <NavLink to={helpHref(p.id)} end className="help-nav-link">
                      {p.title}
                    </NavLink>
                  </li>
                ))}
              </ul>
            </Fragment>
          ))}
        </div>
      </nav>
      <article className="help-page" aria-busy={!q && !!id && !text && !failed}>
        {q ? (
          <Results q={q} />
        ) : index ? (
          <HelpIndex />
        ) : !id ? (
          <>
            <h1 className="page-title">No such help page</h1>
            <p>
              <Link to="/help">All help pages</Link> are listed on Help’s first page.
            </p>
          </>
        ) : failed ? (
          <p className="form-error" role="alert">
            This page did not load. Reload to try again.
          </p>
        ) : text ? (
          <HelpMarkdown page={id} text={text} />
        ) : (
          <p className="muted">Loading…</p>
        )}
        <HelpFooter version={version} />
      </article>
    </div>
  )
}

/**
 * The search box. Typing goes to /help?q=, which keeps the query in the
 * URL; elsewhere in Help the box is empty. No local state, so it keeps
 * focus while the page changes under it.
 */
function SearchField({ q }: { q: string }) {
  const navigate = useNavigate()
  const { page } = useParams()
  const go = (value: string) => navigate(value ? `/help?q=${encodeURIComponent(value)}` : '/help', { replace: page === undefined && q !== '' })
  return (
    <form
      role="search"
      className="help-search"
      onSubmit={(e) => {
        e.preventDefault()
        go(q)
      }}
    >
      <Field label="Search help">
        {(p) => <input {...p} className="input" type="search" placeholder="Setting, sender, error" value={q} onChange={(e) => go(e.target.value)} />}
      </Field>
    </form>
  )
}

function HelpIndex() {
  return (
    <div className="help-index">
      <h1 className="page-title">Help</h1>
      <p className="muted">Everything Skirl can do, and what to do when it does not. Search above, or start with a page below.</p>
      {HELP_GROUPS.map((g) => (
        <section key={g.id} aria-labelledby={`help-group-${g.id}`}>
          <h2 className="help-index-title" id={`help-group-${g.id}`}>
            {g.title}
          </h2>
          <ul className="help-index-list">
            {HELP_CONTENTS.filter((p) => p.group === g.id).map((p) => (
              <li key={p.id}>
                <Link to={helpHref(p.id)}>{p.title}</Link>
                <span className="muted">{p.line}</span>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}

function Marked({ text, words }: { text: string; words: string[][] }) {
  return (
    <>
      {marks(text, words).map((piece, i) => (piece.mark ? <mark key={i}>{piece.text}</mark> : <Fragment key={i}>{piece.text}</Fragment>))}
    </>
  )
}

function Results({ q }: { q: string }) {
  const [all, setAll] = useState<HelpSection[] | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let live = true
    allSections().then(
      (s) => live && setAll(s),
      () => live && setFailed(true),
    )
    return () => {
      live = false
    }
  }, [])
  const words = queryWords(q)
  const results = all ? searchHelp(all, q) : []
  return (
    <div className="help-results" aria-busy={!all && !failed}>
      <h1 className="page-title">Search help</h1>
      <p role="status" className="muted">
        {failed
          ? 'Help could not be searched: a page did not load. Reload to try again.'
          : !all
            ? 'Searching…'
            : results.length === 0
              ? `Nothing in Help matches “${q}”. Try fewer words, or another word for it.`
              : `${results.length === 40 ? 'The first 40' : results.length} ${results.length === 1 ? 'place' : 'places'} for “${q}”`}
      </p>
      {results.length > 0 && (
        <ol className="help-result-list">
          {results.map((r) => (
            <li key={`${r.page}#${r.anchor}`}>
              <Link to={helpHref(r.page, r.anchor || undefined)} className="help-result-link">
                <span className="help-result-page">{r.title}</span>
                {r.anchor && (
                  <>
                    <span aria-hidden="true"> › </span>
                    <span className="help-result-heading">
                      <Marked text={r.heading} words={words} />
                    </span>
                  </>
                )}
              </Link>
              {r.line !== r.heading && (
                <p className="help-result-line">
                  <Marked text={r.line} words={words} />
                </p>
              )}
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}
