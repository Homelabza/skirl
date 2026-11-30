// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/textsafe"
)

// maxAnswer is how much of a push service's answer is kept, in characters.
const maxAnswer = 300

// AnswerText is what a push service said when it refused a push, fit to
// show as plain text in the delivery log (T6): the reason of a JSON answer
// (Apple's "reason", Mozilla's "message" and "errno", any "error"), the
// words of an HTML page, or the text itself, with control characters
// replaced by spaces, runs of spaces made one, the subscription's endpoint
// and its token taken out (an answer may quote them), and cut at
// maxAnswer characters. "" when it said nothing.
func AnswerText(body []byte, endpoint string) string {
	s := strings.ToValidUTF8(string(body), "�")
	trimmed := strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(trimmed, "{"):
		if t, ok := jsonAnswer(trimmed); ok {
			s = t
		}
	case strings.HasPrefix(trimmed, "<"):
		s = htmlText(trimmed)
	}
	s = strings.Map(func(r rune) rune {
		if textsafe.Control(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = redactEndpoint(s, endpoint)
	if utf8.RuneCountInString(s) > maxAnswer {
		s = string([]rune(s)[:maxAnswer-1]) + "…"
	}
	return s
}

// jsonAnswer is the reason a JSON answer gives, as "message (errno 109)"
// for Mozilla's, "BadJwtToken" for Apple's; false when it names none.
func jsonAnswer(s string) (string, bool) {
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) != nil {
		return "", false
	}
	var parts []string
	for _, k := range []string{"reason", "message", "error", "error_description", "detail"} {
		switch v := m[k].(type) {
		case string:
			if v != "" && !contains(parts, v) {
				parts = append(parts, v)
			}
		case map[string]any: // FCM v1-style {"error": {"message": ...}}
			if msg, ok := v["message"].(string); ok && msg != "" {
				parts = append(parts, msg)
			}
		}
	}
	if errno, ok := m["errno"].(float64); ok {
		parts = append(parts, "(errno "+strconv.Itoa(int(errno))+")")
	}
	if len(parts) == 0 {
		// Some other shape: its keys and short values, in a stable order.
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if v, ok := m[k].(string); ok {
				parts = append(parts, k+": "+v)
			}
		}
	}
	return strings.Join(parts, " "), len(parts) > 0
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

var (
	htmlDrop = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)>`)
	htmlTag  = regexp.MustCompile(`(?s)<[^>]*>`)
)

// htmlText is the words of an HTML page (an error page some services give).
func htmlText(s string) string {
	s = htmlDrop.ReplaceAllString(s, " ")
	s = htmlTag.ReplaceAllString(s, " ")
	return html.UnescapeString(s)
}

// redactEndpoint takes the subscription's address, and its last part (the
// token that names the subscription), out of an answer.
func redactEndpoint(s, endpoint string) string {
	if endpoint == "" {
		return s
	}
	s = strings.ReplaceAll(s, endpoint, "<subscription>")
	if u, err := url.Parse(endpoint); err == nil {
		for _, part := range append(strings.Split(u.Path, "/"), u.RawQuery) {
			if len(part) >= 16 {
				s = strings.ReplaceAll(s, part, "<subscription>")
			}
			if v, err := url.QueryUnescape(part); err == nil && len(v) >= 16 {
				for _, kv := range strings.Split(v, "&") {
					if _, val, ok := strings.Cut(kv, "="); ok && len(val) >= 16 {
						s = strings.ReplaceAll(s, val, "<subscription>")
					}
				}
			}
		}
	}
	return s
}

// namesUrgency: a push service's answer says the Urgency header is what it
// refused (FCM: "invalid urgency header defined. Valid options are: high,
// normal and low."; Apple: {"reason":"BadUrgency"}).
func namesUrgency(body []byte) bool {
	return strings.Contains(strings.ToLower(string(body)), "urgency")
}
