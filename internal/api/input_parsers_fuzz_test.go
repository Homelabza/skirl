// SPDX-License-Identifier: AGPL-3.0-only

//go:build fuzz

package api

// SEC1 input fuzz targets (docs/specs/SEC1.md, "Input handling"): the
// request-side parsers of the publish and subscribe routes, called directly,
// with no network. Run each with
//
//	go test -tags fuzz -run '^$' -fuzz '^FuzzXxx$' -fuzztime 5m -parallel 2 ./internal/api/
//
// A failure is a panic, a broken invariant (what the parser lets through is
// more than the limits say) or one call slower than slowCall.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// slowCall: one parse that takes longer than this is a finding (a request
// that costs the server this much CPU for one header).
const slowCall = 2 * time.Second

func timed(t *testing.T, what string, fn func()) {
	t.Helper()
	start := time.Now()
	fn()
	if d := time.Since(start); d > slowCall {
		t.Fatalf("%s took %v", what, d)
	}
}

// fuzzRequest builds a request as net/http would hand it to a handler:
// header values net/http would refuse are left out.
func fuzzRequest(method, query string, header map[string]string) *http.Request {
	r := httptest.NewRequest(method, "/fuzz", nil)
	r.URL.RawQuery = query
	for k, v := range header {
		if validHeaderValue(v) {
			r.Header.Set(k, v)
		}
	}
	return r
}

// validHeaderValue is net/http's rule for a field value (httpguts): no
// control byte but tab.
func validHeaderValue(v string) bool {
	for i := 0; i < len(v); i++ {
		if b := v[i]; (b < ' ' && b != '\t') || b == 0x7f {
			return false
		}
	}
	return true
}

var fuzzNow = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

// FuzzPublishParams: every publish header and the query string, through
// fromParams, validate and the delay parser, as publishBody runs them.
func FuzzPublishParams(f *testing.F) {
	f.Add("Title", "high", "warning,skull", "https://x/", "https://x/i.png", "view, Open, https://x/", "", "", "30m", "", "yes", "seq-1", "no", "hello", "t=a&p=5")
	f.Add("=?UTF-8?B?w6TDtsO8?=", "urgent", "a,,b", "javascript:alert(1)", "notaurl", `[{"action":"http","label":"x","url":"https://y","headers":{"A":"b"}}]`, "https://x/f.jpg", "f.txt", "tomorrow, 10am", "Europe/Berlin", "1", "", "0", `a\nb`, "")
	f.Add("bad\xff\xfe", "u=4, i", strings.Repeat("a", 513), "", "ftp://x", "view", "ftp://x/f.jpg", "a/b\\c", "5s", "Mars/Olympus", "", "has space", "", "", "m=x&ta=a,b&in=10s")
	f.Add(strings.Repeat("t", 1025), "7", "", "", "", "copy, Copy, 123", "", "", "1795660000", "", "", "", "", "", "")
	f.Add("", "", "", "", "", "broadcast, Take, extras.cmd=pic, intent=com.x.Y", "", "", "2026-11-25T12:00:00Z", "Asia/Tokyo", "", "", "", "", "delay=Friday,+7am")
	f.Fuzz(func(t *testing.T, title, prio, tags, click, icon, actions, attachURL, filename, delay, tz, md, sid, cache, message, query string) {
		r := fuzzRequest(http.MethodPost, query, map[string]string{
			"X-Title": title, "X-Priority": prio, "X-Tags": tags, "X-Click": click, "X-Icon": icon,
			"X-Actions": actions, "X-Attach": attachURL, "X-Filename": filename, "X-Delay": delay,
			"X-Timezone": tz, "X-Markdown": md, "X-Sequence-ID": sid, "X-Cache": cache, "X-Message": message,
		})
		var pr *publishRequest
		var err error
		timed(t, "fromParams", func() { pr, err = fromParams(r) })
		if err != nil {
			return
		}
		timed(t, "validate", func() { err = pr.validate() })
		if err != nil {
			return
		}
		if len(pr.title) > maxTitleBytes || !utf8.ValidString(pr.title) {
			t.Fatalf("title passed: %q", pr.title)
		}
		if checkTags(pr.tags) != nil {
			t.Fatalf("tags passed: %q", pr.tags)
		}
		if len(pr.actions) > maxActions {
			t.Fatalf("%d actions passed", len(pr.actions))
		}
		if pr.template == "" && len(pr.message) > maxMessageBytes {
			t.Fatalf("message of %d bytes passed", len(pr.message))
		}
		if pr.delay != "" {
			var due time.Time
			timed(t, "parseDelay", func() { due, err = parseDelay(pr.delay, pr.timezone, fuzzNow, 72*time.Hour) })
			if err == nil && (due.Before(fuzzNow.Add(minDelay)) || due.After(fuzzNow.Add(72*time.Hour))) {
				t.Fatalf("delay %q gave %v", pr.delay, due)
			}
		}
		if _, err := json.Marshal(pr.actions); err != nil {
			t.Fatalf("actions do not marshal: %v", err)
		}
	})
}

// FuzzParseActions: the X-Actions header, simple and JSON formats.
func FuzzParseActions(f *testing.F) {
	for _, s := range []string{
		"view, Open portal, https://home.nest.com/, clear=true",
		"action=http, label=Close, url=https://x.lan/, method=PUT, headers.Authorization=Bearer abc, headers.X-A=b, body=hi",
		"broadcast, Take picture, extras.cmd=pic, extras.camera=front, intent=com.x.Y",
		"copy, Copy code, 123456", `view, "A, b; c", "https://x.com/?a=1,2"`, "view, Search, https://x.com/?q=a=b",
		"view, a, https://a, clear=yes; http, b, https://b; copy, c, d", "view, 'a\"b', 'https://x'", "view",
		`[{"action":"view","label":"Open","url":"https://x"}]`, `[{"action":"http","label":"x","url":"y","headers":{"a":"b"},"extras":{"c":"d"}}]`,
		`[{},{},{},{}]`, `[null]`, `[`, "=", ",", ";", `"`, "'", `a="`, "headers.=x",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var actions []action
		var err error
		timed(t, "parseActions", func() { actions, err = parseActions(s) })
		if err != nil {
			return
		}
		if len(actions) > maxActions {
			t.Fatalf("%d actions", len(actions))
		}
		for _, a := range actions {
			if a.Label == "" || a.Action == "" {
				t.Fatalf("action without label or type: %+v", a)
			}
			if (a.Action == "view" || a.Action == "http") && a.URL == "" {
				t.Fatalf("%s without url", a.Action)
			}
		}
		raw, err := json.Marshal(actions)
		if err != nil {
			t.Fatal(err)
		}
		again, err := parseActionsJSON(raw)
		if err != nil || len(again) != len(actions) {
			t.Fatalf("what was accepted is refused as JSON: %s: %v", raw, err)
		}
	})
}

// FuzzParseDelay: X-Delay/At/In and X-Timezone, natural language included.
func FuzzParseDelay(f *testing.F) {
	for _, s := range []string{"30m", "1h", "10s", "2 days", "3 days", "2d", "90 mins", "1795660000", "2026-11-25T12:00:00Z",
		"2026-11-25T12:00:00+01:00", "tomorrow, 3pm", "tomorrow, 10am", "9am", "Friday, 7am", "9s", "0", "73h", "4 days",
		"whenever", "1795000000", "next week", "in 2 hours", "noon", "midnight", "monday 10:30", "last friday", "this evening",
		"9223372036854775807", "-1", "99999999999999999999 days", "1e9", "1.5h", "tomorrow, 25pm", "31/02/2026", "2026-02-31"} {
		f.Add(s, "")
	}
	f.Add("tomorrow, 3pm", "Europe/Berlin")
	f.Add("9am", "Asia/Tokyo")
	f.Add("30m", "Mars/Olympus")
	f.Add("1h", "Local")
	f.Fuzz(func(t *testing.T, s, tz string) {
		var due time.Time
		var err error
		timed(t, "parseDelay", func() { due, err = parseDelay(s, tz, fuzzNow, 72*time.Hour) })
		if err == nil && (due.Before(fuzzNow.Add(minDelay)) || due.After(fuzzNow.Add(72*time.Hour))) {
			t.Fatalf("%q in %q: %v is outside 10s..72h", s, tz, due)
		}
	})
}

// FuzzSubscribeOptions: since (durations, Unix times, ids, all, latest,
// none), poll, scheduled and the filters, from headers and the query.
func FuzzSubscribeOptions(f *testing.F) {
	for _, s := range []string{"", "all", "latest", "none", "10m", "30s", "1795000000", "0", "-1", "abcdefABCDEF",
		"abcdefABCDE", "9223372036854775807", "9223372036854775808", "2562047h", "-10m", "1e3", "1h30m"} {
		f.Add(s, "poll=1&priority=high,urgent&tags=a,b", "")
	}
	f.Add("all", "since=all&p=4,5&scheduled=1&id=abc&m=x&t=y", "min,low,default")
	f.Add("", "", "u=1, i")
	f.Fuzz(func(t *testing.T, since, query, prio string) {
		r := fuzzRequest(http.MethodGet, query, map[string]string{"X-Since": since, "X-Priority": prio})
		var o subscribeOptions
		var err error
		timed(t, "parseSubscribeOptions", func() { o, err = parseSubscribeOptions(r, fuzzNow) })
		if err != nil {
			return
		}
		for _, p := range o.filter.priorities {
			if p < 1 || p > 5 {
				t.Fatalf("priority %d", p)
			}
		}
		if o.since.Kind == 0 && o.since.ID != "" {
			t.Fatalf("since %+v", o.since)
		}
	})
}

// FuzzPublishJSON: the body of PUT/POST / (publishJSON) through fromJSON
// and validate, with headers that it overrides.
func FuzzPublishJSON(f *testing.F) {
	for _, s := range []string{
		`{"topic":"mytopic","message":"hi","title":"t","priority":4,"tags":["warning"],"click":"https://x","attach":"https://x/f.jpg","filename":"f.jpg","markdown":true,"icon":"https://x/i.png","delay":"30m","timezone":"Europe/Berlin","sequence_id":"s-1"}`,
		`{"topic":"t","actions":[{"action":"view","label":"Open","url":"https://x"}]}`,
		`{"topic":"t","actions":"view, Open, https://x"}`, `{"topic":"t","priority":6}`, `{"topic":"t","email":"a@b"}`,
		`{"topic":"t","tags":[" ","",null]}`, `{"topic":"t","actions":null}`, `{"topic":"t","message":"\u0000"}`, `{"topic":"../x"}`,
		`{"topic":"t","delay":"tomorrow, 10am"}`, `[]`, `null`, `{"topic":1}`,
	} {
		f.Add([]byte(s), "")
	}
	f.Fuzz(func(t *testing.T, body []byte, title string) {
		if len(body) > maxJSONBody {
			return
		}
		var in jsonPublish
		if json.Unmarshal(body, &in) != nil || in.Topic == "" || checkTopic(in.Topic) != nil {
			return
		}
		r := fuzzRequest(http.MethodPost, "", map[string]string{"Title": title})
		h := &Handler{}
		var pr *publishRequest
		var err error
		timed(t, "fromJSON", func() { pr, err = h.fromJSON(r, &in) })
		if err != nil {
			return
		}
		if err := pr.validate(); err != nil {
			return
		}
		if len(pr.title) > maxTitleBytes || len(pr.actions) > maxActions || checkTags(pr.tags) != nil {
			t.Fatalf("passed: %+v", pr)
		}
		if pr.priority < 0 || pr.priority > 5 {
			t.Fatalf("priority %d", pr.priority)
		}
	})
}

// FuzzSafeFileName: what a publisher's file name (X-Filename) or a link's
// path (X-Attach) becomes: printable, no path separator, valid UTF-8, at
// most maxFileName bytes.
func FuzzSafeFileName(f *testing.F) {
	for _, s := range []string{"report.pdf", "../../etc/passwd", "a\\b", "..", ".", " ", "‮gnp.exe", "a\x00b",
		strings.Repeat("é", 150) + ".tar.gz", strings.Repeat("a", 300) + "." + strings.Repeat("b", 16), "\xff\xfe",
		"https://x/a/b/c.jpg?x=1", "https://x/", "https://x/%2e%2e/%2fetc", "https://x/" + strings.Repeat("a", 400)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, out := range []string{safeFileName(s), linkName(s)} {
			if len(out) > maxFileName {
				t.Fatalf("%d bytes: %q", len(out), out)
			}
			if !utf8.ValidString(out) || strings.ContainsAny(out, "/\\") {
				t.Fatalf("unsafe name %q", out)
			}
			for _, r := range out {
				if !unicode.IsPrint(r) && r != '…' {
					t.Fatalf("unprintable %U in %q", r, out)
				}
			}
		}
	})
}

var fuzzTopic = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

// FuzzTopicList: the {topics} segment of a subscribe URL.
func FuzzTopicList(f *testing.F) {
	for _, s := range []string{"a", "a,b,c", "A,a", "a,,b", "api", "a,api", strings.Repeat("a,", 151) + "b", "é", "a b", "x%2Cy"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var names []string
		var err error
		timed(t, "parseTopicList", func() { names, err = parseTopicList(s) })
		if err != nil {
			return
		}
		if len(names) == 0 || len(names) > maxTopicsPerSubscription {
			t.Fatalf("%d topics", len(names))
		}
		seen := map[string]bool{}
		for _, n := range names {
			if !fuzzTopic.MatchString(n) || isReserved(n) || seen[strings.ToLower(n)] {
				t.Fatalf("topic %q passed", n)
			}
			seen[strings.ToLower(n)] = true
		}
	})
}

// FuzzQueryParams: the query-string half of params (the URL a GET publish
// carries), including the RFC 2047 decoding the header half does.
func FuzzQueryParams(f *testing.F) {
	for _, s := range []string{"t=a&m=b&p=5", "title=x", "t=%ff", "t=%", "t=a;b", "=?UTF-8?Q?a?=", "t==?UTF-8?B?w6Q=?="} {
		f.Add(s, "=?UTF-8?B?w6TDtsO8?=")
	}
	f.Fuzz(func(t *testing.T, query, header string) {
		r := fuzzRequest(http.MethodGet, query, map[string]string{"X-Title": header})
		if _, err := url.ParseQuery(query); err != nil {
			_ = err // net/http drops what it cannot parse; so does r.URL.Query()
		}
		timed(t, "params", func() {
			p := newParams(r)
			_ = p.get(pTitle)
			_ = p.get(pMessage)
			_ = decodeHeader(header)
		})
	})
}
