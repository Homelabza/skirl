// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// docs.ntfy.sh/publish/: curl -d "Backup successful" ntfy.sh/mytopic
func TestPublishPlain(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		r := do(t, method, "/"+tp, "Disk full", nil)
		if r.status != 200 || r.contentType != "application/json" {
			t.Fatalf("%s: %d %q", method, r.status, r.contentType)
		}
		m := r.json(t)
		id, _ := m["id"].(string)
		if len(id) != 12 || m["event"] != "message" || m["topic"] != tp || m["message"] != "Disk full" {
			t.Fatalf("%s: %v", method, m)
		}
		tm, _ := m["time"].(float64)
		exp, _ := m["expires"].(float64)
		if tm == 0 || exp <= tm {
			t.Errorf("time %v expires %v", tm, exp)
		}
		for _, absent := range []string{"title", "priority", "tags", "click", "icon", "actions", "sequence_id", "content_type"} {
			if _, ok := m[absent]; ok {
				t.Errorf("%s present although unset: %v", absent, m)
			}
		}
	}
}

func TestPublishBodyHandling(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	cases := []struct {
		name, method, path, body string
		header                   map[string]string
		want                     string
	}{
		{"empty body is triggered", http.MethodPut, "/" + tp, "", nil, "triggered"},
		{"body is trimmed", http.MethodPost, "/" + tp, "  hello\n", nil, "hello"},
		{"body beats Message header", http.MethodPost, "/" + tp, "from-body", map[string]string{"Message": "from-header"}, "from-body"},
		{"Message header with empty body", http.MethodPut, "/" + tp, "", map[string]string{"X-Message": "from-header"}, "from-header"},
		{"m query with empty body", http.MethodPut, "/" + tp + "?m=from-query", "", nil, "from-query"},
		{"body beats m query", http.MethodPost, "/" + tp + "?m=from-query", "from-body", nil, "from-body"},
	}
	for _, c := range cases {
		r := do(t, c.method, c.path, c.body, c.header)
		if got := r.json(t)["message"]; got != c.want {
			t.Errorf("%s: message %q, want %q", c.name, got, c.want)
		}
	}
}

// docs.ntfy.sh/publish/#list-of-all-parameters: every alias as a header.
func TestPublishHeaderAliases(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	cases := []struct {
		header, value, field string
		want                 any
	}{
		{"X-Title", "a", "title", "a"}, {"Title", "b", "title", "b"}, {"t", "c", "title", "c"},
		{"X-Priority", "4", "priority", 4.0}, {"Priority", "high", "priority", 4.0},
		{"prio", "max", "priority", 5.0}, {"p", "urgent", "priority", 5.0},
		{"X-Tags", "a,b", "tags", []any{"a", "b"}}, {"Tags", "c", "tags", []any{"c"}},
		{"Tag", "d", "tags", []any{"d"}}, {"ta", "e,f", "tags", []any{"e", "f"}},
		{"X-Click", "https://x", "click", "https://x"}, {"Click", "mailto:a@b.c", "click", "mailto:a@b.c"},
		{"X-Icon", "https://x/i.png", "icon", "https://x/i.png"}, {"Icon", "https://y/i.png", "icon", "https://y/i.png"},
		{"X-Markdown", "true", "content_type", "text/markdown"}, {"Markdown", "yes", "content_type", "text/markdown"},
		{"md", "1", "content_type", "text/markdown"}, {"Content-Type", "text/markdown", "content_type", "text/markdown"},
		{"X-Sequence-ID", "s1", "sequence_id", "s1"}, {"Sequence-ID", "s2", "sequence_id", "s2"}, {"SID", "s3", "sequence_id", "s3"},
	}
	for _, c := range cases {
		m := publish(t, tp, "x", map[string]string{c.header: c.value})
		if !reflect.DeepEqual(m[c.field], c.want) {
			t.Errorf("%s: %s = %v, want %v", c.header, c.field, m[c.field], c.want)
		}
	}
	// Click is not validated; Markdown off leaves it off.
	if m := publish(t, tp, "x", map[string]string{"Click": "not a url", "Markdown": "no"}); m["click"] != "not a url" || m["content_type"] != nil {
		t.Errorf("got %v", m)
	}
}

func TestPublishQueryParameters(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	m := do(t, http.MethodPost, "/"+tp+"?x-title=canonical&t=alias&prio=low&ta=q1,q2&sid=qseq", "x", nil).json(t)
	if m["title"] != "canonical" || m["priority"] != 2.0 || !reflect.DeepEqual(m["tags"], []any{"q1", "q2"}) || m["sequence_id"] != "qseq" {
		t.Fatalf("got %v", m)
	}
	if m := do(t, http.MethodPost, "/"+tp+"?Title=upper", "x", nil).json(t); m["title"] != nil {
		t.Errorf("uppercase query name accepted: %v", m)
	}
	if m := do(t, http.MethodPost, "/"+tp+"?title=query", "x", map[string]string{"Title": "header"}).json(t); m["title"] != "header" {
		t.Errorf("header should beat query: %v", m)
	}
}

func TestPublishPriority(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for in, want := range map[string]float64{"1": 1, "min": 1, "low": 2, "4": 4, "high": 4, "5": 5, "max": 5, "urgent": 5, "URGENT": 5} {
		if m := publish(t, tp, "x", map[string]string{"Priority": in}); m["priority"] != want {
			t.Errorf("%q: priority %v, want %v", in, m["priority"], want)
		}
	}
	for _, bad := range []string{"0", "6", "7", "foo"} {
		wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"Priority": bad}), 400, 40007)
	}
}

// An explicit priority 3 (or "default") is shown; only an unset priority is omitted.
func TestPublishExplicitDefaultPriorityIsEchoed(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, v := range []string{"3", "default"} {
		if m := publish(t, tp, "x", map[string]string{"Priority": v}); m["priority"] != 3.0 {
			t.Errorf("Priority %s rendered as %v, want 3", v, m["priority"])
		}
	}
	if m := publish(t, tp, "x", nil); m["priority"] != nil {
		t.Errorf("unset priority rendered as %v", m["priority"])
	}
	// Also in replays, and a p=3 filter matches both.
	if got := poll(t, tp, "poll=1&p=3"); len(got) != 3 || got[0]["priority"] != 3.0 || got[2]["priority"] != nil {
		t.Errorf("replay: %v", got)
	}
}

func TestPublishRFC2047(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	if m := publish(t, tp, "x", map[string]string{"Title": "=?UTF-8?B?8J+HqfCfh6o=?="}); m["title"] != "🇩🇪" {
		t.Errorf("base64: %v", m["title"])
	}
	if m := publish(t, tp, "x", map[string]string{"Title": "=?UTF-8?Q?=C3=84pfel?="}); m["title"] != "Äpfel" {
		t.Errorf("quoted-printable: %v", m["title"])
	}
	if m := publish(t, tp, "x", map[string]string{"Tags": "tag1,=?UTF-8?B?8J+HqfCfh6o=?="}); !reflect.DeepEqual(m["tags"], []any{"tag1", "🇩🇪"}) {
		t.Errorf("encoded tag: %v", m["tags"])
	}
}

func TestPublishTags(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	if m := publish(t, tp, "x", map[string]string{"Tags": "a, b ,c"}); !reflect.DeepEqual(m["tags"], []any{"a", "b", "c"}) {
		t.Errorf("trimmed: %v", m["tags"])
	}
}

// skirl-differs: the M1 spec drops empty tags after trimming; ntfy keeps a
// whitespace-only entry as "" (it only drops entries that are empty before trimming).
func TestPublishWhitespaceTagsDropped(t *testing.T) {
	skirlDiffers(t, "whitespace-only tags are dropped")
	t.Parallel()
	if m := publish(t, topic(t), "x", map[string]string{"Tags": " a , ,b,, c "}); !reflect.DeepEqual(m["tags"], []any{"a", "b", "c"}) {
		t.Errorf("tags %v", m["tags"])
	}
}

// docs.ntfy.sh/publish/#limitations: title 1 KB, tags 512 bytes, rejected with 400.
func TestPublishSizeLimits(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "x", map[string]string{"Title": strings.Repeat("a", 1024)})
	wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"Title": strings.Repeat("a", 1025)}), 400, 40057)
	publish(t, tp, "x", map[string]string{"Tags": strings.Repeat("a", 512)})
	publish(t, tp, "x", map[string]string{"Tags": strings.Repeat("a", 256) + "," + strings.Repeat("b", 256)})
	wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"Tags": strings.Repeat("a", 513)}), 400, 40058)
	if m := publish(t, tp, strings.Repeat("a", 4095), nil); len(m["message"].(string)) != 4095 {
		t.Error("4095-byte body not kept whole")
	}
}

// skirl-differs: the M1 spec allows bodies up to 4096 bytes and answers 413
// above that; ntfy treats 4096 bytes and more as an attachment (400 40014
// with attachments disabled).
// A body of 4096 bytes or more is a file (M6b; before, Skirl refused it).
func TestPublishBodyLimit(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	if m := publish(t, tp, strings.Repeat("a", 4095), nil); len(m["message"].(string)) != 4095 || m["attachment"] != nil {
		t.Fatalf("4095 bytes: %v", m["attachment"])
	}
	m := publish(t, tp, strings.Repeat("a", 4096), nil)
	a, _ := m["attachment"].(map[string]any)
	if m["message"] != "You received a file: attachment.txt" || a["name"] != "attachment.txt" || a["type"] != "text/plain; charset=utf-8" || a["size"] != float64(4096) {
		t.Fatalf("4096 bytes: %v", m)
	}
}

func TestPublishValidation(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, c := range []struct {
		header map[string]string
		code   int
	}{
		{map[string]string{"Icon": "notaurl"}, 40021},
		{map[string]string{"Icon": "ftp://x/y.png"}, 40021},
		{map[string]string{"SID": "has space"}, 40049},
		{map[string]string{"SID": strings.Repeat("a", 65)}, 40049},
	} {
		wantError(t, do(t, http.MethodPost, "/"+tp, "x", c.header), 400, c.code)
	}
}

func TestPublishCacheNo(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	s := subscribe(t, "/"+tp+"/json")
	s.nextJSON() // open
	for _, v := range []string{"no", "false"} {
		m := publish(t, tp, "nocache-"+v, map[string]string{"Cache": v})
		if _, ok := m["expires"]; ok {
			t.Errorf("Cache: %s: expires present", v)
		}
		if live := s.nextJSON(); live["message"] != "nocache-"+v {
			t.Errorf("live subscriber got %v", live)
		}
	}
	publish(t, tp, "cached", nil)
	if got := messages(poll(t, tp, "poll=1")); got != "cached" {
		t.Errorf("poll returned %q; Cache: no messages must not be stored", got)
	}
}

func TestPublishTopicNames(t *testing.T) {
	t.Parallel()
	long := "t" + strings.Repeat("x", 63)
	if m := publish(t, long, "x", nil); m["topic"] != long {
		t.Errorf("64-character topic: %v", m)
	}
	// Reserved by both servers. (Subscribing to them is not comparable: ntfy
	// serves its own pages there, such as its documentation at /docs.)
	for _, r := range []string{"v1", "static", "app", "docs", "file", "account", "settings", "login", "signup", "metrics"} {
		wantError(t, do(t, http.MethodPost, "/"+r, "x", nil), 400, 40010)
	}
}

// skirl-differs: Skirl also reserves api, assets, setup, m, fonts, admin,
// inbox, topics and search for the web app and native API (ntfy accepts them
// as topics), and answers malformed topic names with 400 40009 (ntfy's router
// answers 404 40401).
func TestPublishSkirlTopicRules(t *testing.T) {
	skirlDiffers(t, "extra reserved names; 400 for malformed topics")
	t.Parallel()
	for _, r := range []string{"api", "assets", "setup", "m", "fonts", "admin", "inbox", "topics", "search"} {
		wantError(t, do(t, http.MethodPost, "/"+r, "x", nil), 400, 40010)
	}
	// Subscribing to any reserved name is refused the same way.
	for _, r := range []string{"api", "inbox", "docs", "settings"} {
		wantError(t, do(t, http.MethodGet, "/"+r+"/json?poll=1", "", nil), 400, 40010)
	}
	for _, bad := range []string{"a.b", "t" + strings.Repeat("x", 64)} {
		wantError(t, do(t, http.MethodPut, "/"+bad, "x", nil), 400, 40009)
	}
}

// skirl-differs: Skirl topics are case-insensitive (unique on lower(name));
// in ntfy "Alerts" and "alerts" are different topics.
func TestTopicsAreCaseInsensitive(t *testing.T) {
	skirlDiffers(t, "topic names match case-insensitively")
	t.Parallel()
	tp := topic(t)
	publish(t, strings.ToUpper(tp), "case", nil)
	got := poll(t, tp, "poll=1")
	if messages(got) != "case" || got[0]["topic"] != tp {
		t.Fatalf("got %v; want the message, shown under the subscriber's spelling", got)
	}
}

func TestPublishIgnoredHeaders(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, h := range []string{"X-Firebase", "Firebase", "X-UnifiedPush", "UnifiedPush", "up"} {
		if m := publish(t, tp, "x", map[string]string{h: "no"}); m["message"] != "x" {
			t.Errorf("%s: %v", h, m)
		}
	}
	if m := publish(t, tp, "x", map[string]string{"Timezone": "Not/AZone"}); m["message"] != "x" {
		t.Errorf("timezone without delay: %v", m)
	}
}

// E-mail and phone calls are not configurable, so both servers answer as an
// ntfy without them: 400 40001 and 400 40032, by any alias and from any source.
func TestPublishEmailAndCallRejected(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, h := range []string{"X-Email", "X-E-Mail", "Email", "E-Mail", "mail", "e"} {
		wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{h: "a@b.c"}), 400, 40001)
	}
	for _, q := range []string{"email", "e"} {
		wantError(t, do(t, http.MethodPost, "/"+tp+"?"+q+"=a@b.c", "x", nil), 400, 40001)
	}
	wantError(t, do(t, http.MethodGet, "/"+tp+"/publish?email=a@b.c", "", nil), 400, 40001)
	wantError(t, do(t, http.MethodPost, "/", `{"topic":"`+tp+`","email":"a@b.c"}`, nil), 400, 40001)
	for _, h := range []string{"X-Call", "Call"} {
		wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{h: "yes"}), 400, 40032)
	}
	wantError(t, do(t, http.MethodPost, "/"+tp+"?call=%2B1222", "x", nil), 400, 40032)
	wantError(t, do(t, http.MethodPost, "/", `{"topic":"`+tp+`","call":"yes"}`, nil), 400, 40032)
	// E-mail is checked first: before call, and before an invalid priority.
	wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"Email": "a@b.c", "Call": "yes", "Priority": "9"}), 400, 40001)
}

// skirl-differs: Skirl accepts and ignores the poll-id parameter. ntfy
// turns Poll-ID into a poll_request event. (Templates arrived in M6c.)
func TestPublishIgnoredInM1(t *testing.T) {
	skirlDiffers(t, "poll-id is ignored")
	t.Parallel()
	tp := topic(t)
	for h, v := range map[string]string{"X-Poll-ID": "abc", "Poll-ID": "abc"} {
		m := publish(t, tp, `{"a":1}`, map[string]string{h: v})
		if m["event"] != "message" || m["message"] != `{"a":1}` {
			t.Errorf("%s: %v", h, m)
		}
	}
}

// skirl-differs: a title that is not valid UTF-8 is refused with 400 40090;
// ntfy accepts it and replaces the bad bytes with U+FFFD.
func TestPublishTitleMustBeUTF8(t *testing.T) {
	skirlDiffers(t, "invalid UTF-8 titles are refused")
	t.Parallel()
	wantError(t, do(t, http.MethodPost, "/"+topic(t), "x", map[string]string{"Title": "bad\xff\xfetitle"}), 400, 40090)
}

// docs.ntfy.sh/publish/#webhooks-publish-via-get
func TestPublishViaGET(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	if m := do(t, http.MethodGet, "/"+tp+"/publish", "", nil).json(t); m["message"] != "triggered" {
		t.Errorf("publish: %v", m)
	}
	m := do(t, http.MethodGet, "/"+tp+"/send?message=hi+there&priority=high&tags=a,b&title=T", "", nil).json(t)
	if m["message"] != "hi there" || m["priority"] != 4.0 || m["title"] != "T" || !reflect.DeepEqual(m["tags"], []any{"a", "b"}) {
		t.Errorf("send: %v", m)
	}
	if m := do(t, http.MethodGet, "/"+tp+"/trigger", "", nil).json(t); m["message"] != "triggered" {
		t.Errorf("trigger: %v", m)
	}
}
