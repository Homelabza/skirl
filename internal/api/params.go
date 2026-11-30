// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Parameter names, canonical first, from docs.ntfy.sh/publish/#list-of-all-parameters
// and docs.ntfy.sh/subscribe/api/#list-of-all-parameters. Headers match
// case-insensitively; query parameters must be lowercase (ntfy's rule).
var (
	pMessage    = []string{"X-Message", "Message", "m"}
	pTitle      = []string{"X-Title", "Title", "t"}
	pPriority   = []string{"X-Priority", "Priority", "prio", "p"}
	pTags       = []string{"X-Tags", "Tags", "Tag", "ta"}
	pDelay      = []string{"X-Delay", "Delay", "X-At", "At", "X-In", "In"}
	pTimezone   = []string{"X-Timezone", "Timezone"}
	pActions    = []string{"X-Actions", "Actions", "Action"}
	pClick      = []string{"X-Click", "Click"}
	pAttach     = []string{"X-Attach", "Attach", "a"}
	pFilename   = []string{"X-Filename", "Filename", "file", "f"}
	pIcon       = []string{"X-Icon", "Icon"}
	pMarkdown   = []string{"X-Markdown", "Markdown", "md"}
	pSequenceID = []string{"X-Sequence-ID", "Sequence-ID", "SID"}
	pCache      = []string{"X-Cache", "Cache"}
	pEmail      = []string{"X-Email", "X-E-Mail", "Email", "E-Mail", "mail", "e"}
	pCall       = []string{"X-Call", "Call"}

	pPoll      = []string{"X-Poll", "Poll", "po"}
	pSince     = []string{"X-Since", "Since", "si"}
	pScheduled = []string{"X-Scheduled", "Scheduled", "sched"}
	pFilterID  = []string{"X-ID", "ID"}
)

// params reads request parameters: headers first (any alias), then the
// query string. JSON-body fields, where they exist, are applied on top by
// the caller, giving the precedence JSON > header > query.
type params struct {
	h http.Header
	q url.Values
}

func newParams(r *http.Request) params {
	return params{h: r.Header, q: r.URL.Query()}
}

var wordDecoder = &mime.WordDecoder{}

// rfc9218Priority matches the HTTP Priority header browsers send
// (RFC 9218, e.g. "u=4, i"). It is not an ntfy priority and is ignored.
var rfc9218Priority = regexp.MustCompile(`^\s*(u=\d|i\b)`)

func (p params) get(names []string) string {
	for _, n := range names {
		for _, v := range p.h.Values(n) {
			if n == "Priority" && rfc9218Priority.MatchString(v) {
				continue
			}
			if v = strings.TrimSpace(v); v != "" {
				return decodeHeader(v)
			}
		}
	}
	for _, n := range names {
		if v := strings.TrimSpace(p.q.Get(strings.ToLower(n))); v != "" {
			return v
		}
	}
	return ""
}

// decodeHeader decodes RFC 2047 encoded-words ("=?UTF-8?B?...?="). Values
// that fail to decode are used as sent.
func decodeHeader(v string) string {
	if !strings.Contains(v, "=?") {
		return v
	}
	if d, err := wordDecoder.DecodeHeader(v); err == nil {
		return d
	}
	return v
}

// parsePriority accepts 1-5 and the names min, low, default, high, max and
// urgent, in any case. Empty means "not set" and returns 0.
func parsePriority(s string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return 0, nil
	case "1", "min":
		return 1, nil
	case "2", "low":
		return 2, nil
	case "3", "default":
		return 3, nil
	case "4", "high":
		return 4, nil
	case "5", "max", "urgent":
		return 5, nil
	}
	return 0, errPriorityInvalid
}

// parsePriorityList parses a filter like "high,urgent" or "4,5".
func parsePriorityList(s string) ([]int, error) {
	if s == "" {
		return nil, nil
	}
	var out []int
	for _, part := range strings.Split(s, ",") {
		p, err := parsePriority(part)
		if err != nil || p == 0 {
			return nil, errPriorityInvalid
		}
		out = append(out, p)
	}
	return out, nil
}

const maxTagsBytes = 512

// parseTags splits "a, b,c" and drops empty entries.
func parseTags(s string) []string {
	var out []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// checkTags enforces ntfy's limit: all tags together at most 512 bytes
// (the tags themselves, not the separators).
func checkTags(tags []string) error {
	n := 0
	for _, t := range tags {
		n += len(t)
	}
	if n > maxTagsBytes {
		return errTagsTooLarge
	}
	return nil
}

// parseBool reads ntfy's boolean spellings. ok is false for anything else.
func parseBool(s string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "yes", "true":
		return true, true
	case "0", "no", "false":
		return false, true
	}
	return false, false
}

// truthy is parseBool with unrecognised values treated as false.
func truthy(s string) bool {
	v, _ := parseBool(s)
	return v
}

var sequenceIDPattern = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func checkSequenceID(s string) error {
	if s != "" && !sequenceIDPattern.MatchString(s) {
		return errSequenceIDInvalid
	}
	return nil
}

// checkIcon requires an absolute http(s) URL, as ntfy does.
func checkIcon(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errIconInvalid
	}
	return nil
}
