// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func request(header map[string]string, query string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/topic?"+query, nil)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	return r
}

// Every alias, as a header and as a (lowercase) query parameter.
func TestEveryAliasIsRead(t *testing.T) {
	groups := map[string][]string{
		"message": pMessage, "title": pTitle, "tags": pTags, "click": pClick,
		"icon": pIcon, "sequence": pSequenceID,
	}
	for field, names := range groups {
		for _, name := range names {
			for _, viaHeader := range []bool{true, false} {
				var r *http.Request
				if viaHeader {
					r = request(map[string]string{name: "v-" + name}, "")
				} else {
					r = request(nil, url.Values{strings.ToLower(name): {"v-" + name}}.Encode())
				}
				if got := newParams(r).get(names); got != "v-"+name {
					t.Errorf("%s via %s (header=%v): got %q", field, name, viaHeader, got)
				}
			}
		}
	}
}

func TestQueryNamesMustBeLowercase(t *testing.T) {
	if got := newParams(request(nil, "Title=upper")).get(pTitle); got != "" {
		t.Fatalf("uppercase query key accepted: %q", got)
	}
	// "ti" is not an alias (ntfy's title section says so; its parameter table and server disagree).
	if got := newParams(request(map[string]string{"ti": "x"}, "")).get(pTitle); got != "" {
		t.Fatalf("ti accepted as title alias")
	}
}

func TestHeaderBeatsQueryAndCanonicalNameComesFirst(t *testing.T) {
	r := request(map[string]string{"Title": "header"}, "title=query")
	if got := newParams(r).get(pTitle); got != "header" {
		t.Errorf("got %q, want header", got)
	}
	r = request(nil, "x-title=canonical&t=alias")
	if got := newParams(r).get(pTitle); got != "canonical" {
		t.Errorf("got %q, want the canonical query name first", got)
	}
}

func TestRFC2047(t *testing.T) {
	tests := map[string]string{
		"=?UTF-8?B?8J+HqfCfh6o=?=": "🇩🇪",
		"=?UTF-8?Q?=C3=84pfel?=":   "Äpfel",
		"plain":                    "plain",
		"=?broken":                 "=?broken",
	}
	for in, want := range tests {
		r := request(map[string]string{"Title": in}, "")
		if got := newParams(r).get(pTitle); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	r := request(map[string]string{"Tags": "tag1,=?UTF-8?B?8J+HqfCfh6o=?="}, "")
	if got := parseTags(newParams(r).get(pTags)); !reflect.DeepEqual(got, []string{"tag1", "🇩🇪"}) {
		t.Errorf("encoded single tag: %q", got)
	}
}

func TestBrowserPriorityHeaderIsIgnored(t *testing.T) {
	// RFC 9218: browsers send "Priority: u=4" on fetch/EventSource requests.
	r := request(map[string]string{"Priority": "u=4, i"}, "priority=high")
	if got := newParams(r).get(pPriority); got != "high" {
		t.Fatalf("got %q; want the RFC 9218 header skipped and the query used", got)
	}
}

func TestParsePriority(t *testing.T) {
	ok := map[string]int{
		"": 0, "1": 1, "min": 1, "2": 2, "low": 2, "3": 3, "default": 3,
		"4": 4, "high": 4, "5": 5, "max": 5, "urgent": 5, "URGENT": 5, " High ": 4,
	}
	for in, want := range ok {
		if got, err := parsePriority(in); err != nil || got != want {
			t.Errorf("parsePriority(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"0", "6", "7", "foo", "4.0", "-1"} {
		if _, err := parsePriority(bad); !errors.Is(err, errPriorityInvalid) {
			t.Errorf("parsePriority(%q) accepted", bad)
		}
	}
	if got, err := parsePriorityList("high,5,min"); err != nil || !reflect.DeepEqual(got, []int{4, 5, 1}) {
		t.Errorf("list: %v %v", got, err)
	}
	if _, err := parsePriorityList("high,"); err == nil {
		t.Error("empty entry in a priority filter accepted")
	}
}

func TestTags(t *testing.T) {
	if got := parseTags(" a , ,b,, c "); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("got %q", got)
	}
	if parseTags("") != nil {
		t.Error("empty header should give no tags")
	}
	if err := checkTags([]string{strings.Repeat("a", 512)}); err != nil {
		t.Error("512 bytes rejected")
	}
	if err := checkTags([]string{strings.Repeat("a", 256), strings.Repeat("a", 256)}); err != nil {
		t.Error("separators must not count towards the limit")
	}
	if err := checkTags([]string{strings.Repeat("a", 513)}); !errors.Is(err, errTagsTooLarge) {
		t.Error("513 bytes accepted")
	}
}

func TestBoolsAndValidators(t *testing.T) {
	for _, s := range []string{"1", "yes", "true", "TRUE", " Yes "} {
		if v, ok := parseBool(s); !v || !ok {
			t.Errorf("%q not true", s)
		}
	}
	for _, s := range []string{"0", "no", "false"} {
		if v, ok := parseBool(s); v || !ok {
			t.Errorf("%q not false", s)
		}
	}
	if _, ok := parseBool("maybe"); ok {
		t.Error("maybe accepted")
	}
	for s, ok := range map[string]bool{"": true, "my-seq_1": true, "has space": false, strings.Repeat("a", 65): false} {
		if (checkSequenceID(s) == nil) != ok {
			t.Errorf("sequence id %q: ok=%v", s, !ok)
		}
	}
	for s, ok := range map[string]bool{"": true, "https://x/i.png": true, "http://x": true, "notaurl": false, "ftp://x/y.png": false} {
		if (checkIcon(s) == nil) != ok {
			t.Errorf("icon %q: ok=%v", s, !ok)
		}
	}
}

func TestFromParams(t *testing.T) {
	r := request(map[string]string{
		"Title": "Hi", "p": "high", "ta": "warning,skull", "Click": "mailto:a@b.c",
		"Icon": "https://x/i.png", "md": "yes", "SID": "seq-1", "Cache": "no",
		"Actions": "view, Open, https://example.com",
		// accepted and ignored
		"Firebase": "no", "UnifiedPush": "1", "Poll-ID": "x",
	}, "")
	pr, err := fromParams(r)
	if err != nil {
		t.Fatal(err)
	}
	if pr.title != "Hi" || pr.priority != 4 || !reflect.DeepEqual(pr.tags, []string{"warning", "skull"}) ||
		pr.click != "mailto:a@b.c" || pr.icon != "https://x/i.png" || !pr.markdown ||
		pr.sequenceID != "seq-1" || pr.cache || len(pr.actions) != 1 {
		t.Fatalf("unexpected %+v", pr)
	}

	r = request(map[string]string{"Content-Type": "text/markdown; charset=utf-8"}, "")
	if pr, _ := fromParams(r); !pr.markdown || !pr.cache {
		t.Error("Content-Type: text/markdown should enable markdown; cache defaults on")
	}
}

func TestFromParamsRejectsEmailAndCall(t *testing.T) {
	for _, h := range pEmail {
		if _, err := fromParams(request(map[string]string{h: "a@b.c"}, "")); !errors.Is(err, errEmailDisabled) {
			t.Errorf("%s header: err = %v", h, err)
		}
		if _, err := fromParams(request(nil, strings.ToLower(h)+"=a@b.c")); !errors.Is(err, errEmailDisabled) {
			t.Errorf("%s query: err = %v", h, err)
		}
	}
	for _, h := range pCall {
		if _, err := fromParams(request(map[string]string{h: "yes"}, "")); !errors.Is(err, errCallDisabled) {
			t.Errorf("%s header: err = %v", h, err)
		}
	}
	// ntfy checks e-mail first: before call, and before an invalid priority.
	_, err := fromParams(request(map[string]string{"Email": "a@b.c", "Call": "yes", "Priority": "9"}, ""))
	if !errors.Is(err, errEmailDisabled) {
		t.Errorf("err = %v, want the e-mail error first", err)
	}
}
