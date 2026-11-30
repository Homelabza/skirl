// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Inbox search (docs/specs/M3.md, section 3; SEC2 INPUT3): the search
// index asked for the caller's topics only, within the bounds of one
// search.

// searchChunk bounds how many topics one search query names: each is a
// phrase of an OR in the FTS5 query, which FTS5 merges row by row.
const searchChunk = 64

// search runs the search over the caller's topics, a chunk at a time,
// within the bounds of one search (INPUT3): each chunk looks at no more
// than SearchRows matches, and nothing runs after SearchTime. What was
// found until then is kept. resume is 0 when every match was looked at;
// otherwise matches below it were not (math.MaxInt64: none could be), and
// the next page goes on from there.
func (s *SQLite) search(ctx context.Context, q InboxQuery, words string) (seqs []int64, resume int64, err error) {
	budget, limit := q.SearchRows, q.SearchTime
	if budget <= 0 {
		budget = DefaultSearchRows
	}
	if limit <= 0 {
		limit = DefaultSearchTime
	}
	sctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// Where a chunk stopped looking: nothing below it was looked at.
	stop := func(last int64) {
		if last == 0 {
			last = math.MaxInt64 // not one: nothing was looked at
			if q.Before > 0 {
				last = q.Before
			}
		}
		resume = max(resume, last)
	}
	for chunk := range slices.Chunk(q.Topics, searchChunk) {
		if sctx.Err() != nil && ctx.Err() == nil {
			stop(0) // out of time before this chunk
			continue
		}
		found, last, more, err := s.searchSeqs(sctx, q, chunk, words, budget)
		seqs = append(seqs, found...)
		switch {
		case err != nil && ctx.Err() == nil && sctx.Err() != nil:
			stop(last) // the time bound ended it, not the caller
		case err != nil:
			return nil, 0, err
		case more:
			stop(last)
		}
	}
	return seqs, resume, nil
}

// searchSeqs asks the search index for the newest matches in the given
// topics only (each message's topic is a token of the index's topic
// column, migration 0022), so it costs what those topics hold, however
// much the rest of the server holds. It looks at no more than budget
// matches, newest first, and keeps those the list may show, until it has
// Limit. last is the seq of the last match it looked at (0: none); more
// says it stopped at the budget with matches left.
func (s *SQLite) searchSeqs(ctx context.Context, q InboxQuery, topics []InboxTopic, words string, budget int) (found []int64, last int64, more bool, err error) {
	var a args
	values := make([]string, 0, len(topics))
	tokens := make([]string, 0, len(topics))
	for _, t := range topics {
		values = append(values, `(`+a.add(t.ID)+`, `+a.add(t.ReadThrough)+`)`)
		tokens = append(tokens, `"t`+strconv.FormatInt(t.ID, 10)+`"`)
	}
	match := `{title body tags} : (` + words + `) AND topic : (` + strings.Join(tokens, " OR ") + `)`
	hits := `SELECT rowid AS seq FROM messages_fts WHERE messages_fts MATCH ` + a.add(match)
	if q.Before > 0 {
		hits += ` AND rowid < ` + a.add(q.Before)
	}
	// One more than the budget tells whether there was a match beyond it.
	hits += ` ORDER BY rowid DESC LIMIT ` + a.add(budget+1)
	w := filters(q, &a)
	if q.Unread {
		w += ` AND COALESCE(rm.read, m.seq <= i.read_through) = 0`
	}
	// Every match comes back, newest first, with whether the list shows it:
	// the matches looked at are what the budget counts, and reading stops
	// once Limit are kept. CROSS JOIN keeps the matches the outer loop, so
	// they come in the index's order and nothing is sorted.
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated; every value is bound
	query := `WITH inbox (topic_id, read_through) AS (VALUES ` + strings.Join(values, ", ") + `),
		hits AS (` + hits + `)
		SELECT h.seq, CASE WHEN ` + w + ` THEN 1 ELSE 0 END FROM hits h
		CROSS JOIN messages m ON m.seq = h.seq
		CROSS JOIN inbox i ON i.topic_id = m.topic_id
		LEFT JOIN read_marks rm ON rm.user_id = ` + a.add(q.UserID) + ` AND rm.message_seq = m.seq`
	rows, err := s.reader.QueryContext(ctx, query, a...)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	looked := 0
	for rows.Next() {
		var seq int64
		var keep bool
		if err := rows.Scan(&seq, &keep); err != nil {
			return found, last, false, err
		}
		if looked == budget {
			return found, last, true, nil // the one beyond the budget
		}
		looked++
		last = seq
		if keep {
			found = append(found, seq)
			if len(found) == q.Limit {
				return found, last, false, nil
			}
		}
	}
	return found, last, false, rows.Err()
}

// fts5Words turns plain words into an FTS5 expression: each word quoted
// (so AND, OR, NOT, NEAR, *, ^ and column filters are just text), all of
// them required, the last one a prefix. A word with no letter or digit
// would be an empty phrase to the unicode61 tokenizer, so it is left out.
// A NUL would end the expression where FTS5 reads it (it takes a C string:
// SEC1's INPUT1), so it separates words, as it does for the tokenizer.
func fts5Words(words []string) string {
	parts := make([]string, 0, len(words))
	for i, w := range words {
		if !strings.ContainsFunc(w, isTokenRune) {
			continue
		}
		w = strings.ReplaceAll(w, "\x00", " ")
		p := `"` + strings.ReplaceAll(w, `"`, `""`) + `"`
		if i == len(words)-1 {
			p += "*"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " AND ")
}

// isTokenRune: the characters unicode61 keeps in tokens by default
// (categories L*, N* and Co).
func isTokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Co, r)
}
