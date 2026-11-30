// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'
import { MessageList } from '../components/MessageList.tsx'
import { searchProblem, searchWords } from '../lib/highlight.ts'
import { useTitle } from '../lib/title.ts'
import { Field } from '../components/Field.tsx'

/** Search with the query in the URL; fetching waits 250 ms after typing. */
export function Search() {
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const [debounced, setDebounced] = useState(q)
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q), 250)
    return () => clearTimeout(t)
  }, [q])
  useTitle(q ? `Search: ${q}` : 'Search')
  // Too long for the server: said beside the box (here, and in the
  // sidebar on a wide screen), and nothing is sent.
  const problem = searchProblem(q)
  const words = searchProblem(debounced) ? [] : searchWords(debounced)
  return (
    <>
      <header className="page-header">
        <div className="page-heading">
          <h1 className="page-title">Search</h1>
          <p className="page-sub">Titles, text and tags in your inbox.</p>
        </div>
        <form role="search" className="search-page-form" onSubmit={(e) => e.preventDefault()}>
          <Field label="Search" error={problem}>
            {(p) => (
              <input {...p}
                className="input"
                type="search"
                aria-invalid={problem !== null}
                value={q}
                placeholder="Title, text, tags"
                autoFocus={q === ''}
                onChange={(e) => setParams(e.target.value ? { q: e.target.value } : {}, { replace: true })}
              />
            )}
          </Field>
        </form>
      </header>
      <MessageList
        key={debounced}
        filter={{ q: debounced }}
        enabled={words.length > 0 && problem === null}
        words={words}
        empty={<p className="empty">{problem ? 'Shorten the search to see what matches.' : words.length > 0 ? 'No messages match.' : 'Type a word to search your messages.'}</p>}
      />
    </>
  )
}
