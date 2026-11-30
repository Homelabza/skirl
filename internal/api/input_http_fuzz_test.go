// SPDX-License-Identifier: AGPL-3.0-only

//go:build fuzz

package api

// SEC1 input fuzz targets that go through the real handler and a real
// SQLite store (no network: requests go straight into the mux). A failure
// is a 5xx answer (an input the API did not expect reached the store or
// a panic), a panic, or one request slower than slowCall.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// fuzzServer is the harness's wiring for a *testing.F: one store and
// handler for the whole run, an admin token and an admin session, a member
// session, and a few topics with messages to search and replay.
type fuzzServer struct {
	mux        *http.ServeMux
	adminToken string
	admin      string // Cookie header value
	member     string // Cookie header value
}

func newFuzzServer(f *testing.F) *fuzzServer {
	f.Helper()
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(f.TempDir(), "skirl.db"))
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = st.Close() })
	ws, err := st.DefaultWorkspace(ctx)
	if err != nil {
		f.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	live, err := settings.Load(ctx, st, ws.ID, settings.Overrides{}, log)
	if err != nil {
		f.Fatal(err)
	}
	lim := ratelimit.DefaultConfig()
	lim.Disabled, lim.FailedLogins = true, 0
	limits := ratelimit.New(lim, nil)
	now := func() time.Time { return testNow }
	authSvc := auth.NewService(auth.Config{Store: st, WorkspaceID: ws.ID, Params: &fastParams, Limits: limits, Now: now,
		TopicDefaults: func() (int, string) { d := live.Get().Defaults; return d.RetentionDays, d.Visibility }})
	files, err := attach.New(attach.Config{Dir: filepath.Join(f.TempDir(), "attachments"), Store: st, WorkspaceID: ws.ID,
		Limits: func() settings.Messages { return live.Get().Messages }, Now: now})
	if err != nil {
		f.Fatal(err)
	}
	st.SetFileLinks(files.Link)
	done := make(chan struct{})
	f.Cleanup(func() { close(done) })
	h := New(Config{Store: st, Hub: hub.New(0), Auth: authSvc, Limits: limits, Attach: files,
		Templates: tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable}), Settings: live,
		Log: log, WorkspaceID: ws.ID, Now: now, StreamsDone: done,
		Web: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "web app") })})
	mux := http.NewServeMux()
	h.Register(mux)
	mux.Handle("/", h.Fallback(h.web))

	admin, err := authSvc.CreateFirstAdmin(ctx, auth.NewUser{Username: "admin", Password: "admin-password"})
	if err != nil {
		f.Fatal(err)
	}
	tok, _, err := authSvc.CreateToken(ctx, auth.NewToken{UserID: admin.ID, Name: "fuzz", Read: true, Publish: true})
	if err != nil {
		f.Fatal(err)
	}
	if _, err := authSvc.CreateUser(ctx, auth.NewUser{Username: "member", Password: "member-password"}); err != nil {
		f.Fatal(err)
	}
	fs := &fuzzServer{mux: mux, adminToken: tok}
	fs.admin = fs.login(f, "admin", "admin-password")
	fs.member = fs.login(f, "member", "member-password")
	for _, topic := range []string{"alerts", "public-one"} {
		for _, body := range []string{"disk full on nas", "backup finished", "the quick brown fox", "ünïcödé text 日本語"} {
			rec := fs.do(http.MethodPost, "/"+topic, body, map[string]string{"Authorization": "Bearer " + tok, "Title": body, "Tags": "warning"})
			if rec.Code != http.StatusOK {
				f.Fatalf("seed publish: %d %s", rec.Code, rec.Body)
			}
		}
	}
	vis := store.VisibilityPublic
	t, err := st.TopicByName(ctx, ws.ID, "public-one")
	if err != nil {
		f.Fatal(err)
	}
	if _, err := st.UpdateTopic(ctx, ws.ID, t.ID, store.TopicChange{Visibility: &vis}); err != nil {
		f.Fatal(err)
	}
	for _, sess := range []string{fs.admin, fs.member} {
		for _, topic := range []string{"alerts", "public-one"} {
			fs.do(http.MethodPut, "/api/v1/topics/"+topic+"/subscription", "", map[string]string{"Cookie": sess})
		}
	}
	return fs
}

func (fs *fuzzServer) login(f *testing.F, user, pass string) string {
	f.Helper()
	rec := fs.do(http.MethodPost, "/api/v1/auth/login", `{"username":"`+user+`","password":"`+pass+`"}`,
		map[string]string{"Content-Type": "application/json"})
	for _, c := range rec.Result().Cookies() {
		if c.Name == httpsSessionCookie || c.Name == plainSessionCookie {
			return c.Name + "=" + c.Value
		}
	}
	f.Fatalf("login %s: %d %s", user, rec.Code, rec.Body)
	return ""
}

func (fs *fuzzServer) do(method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "/", rd)
	req.URL.Path, req.URL.RawQuery, _ = strings.Cut(target, "?")
	req.RequestURI = target
	for k, v := range header {
		if validHeaderValue(v) {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	fs.mux.ServeHTTP(rec, req)
	return rec
}

// check fails on a 5xx or a request slower than slowCall.
func (fs *fuzzServer) check(t *testing.T, method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	start := time.Now()
	rec := fs.do(method, target, body, header)
	if d := time.Since(start); d > slowCall {
		t.Fatalf("%s %q took %v", method, target, d)
	}
	if rec.Code >= 500 {
		t.Fatalf("%s %q %v: %d %s", method, target, header, rec.Code, rec.Body)
	}
	return rec
}

// FuzzPublishHTTP: a publish with every parameter, through the real
// handler and store, signed in as the admin or anonymous (a public topic).
func FuzzPublishHTTP(f *testing.F) {
	fs := newFuzzServer(f)
	f.Add(false, "alerts", "body", "Title", "high", "warning", "https://x", "https://x/i.png", "view, Open, https://x", "", "", "", "", "", "", "", "")
	f.Add(true, "public-one", "body", "", "", "", "", "", "", "https://x/f.jpg", "f.jpg", "30m", "", "seq-1", "", "", "p=4")
	f.Add(false, "alerts", strings.Repeat("x", 5000), "", "", "", "", "", "", "", "big.bin", "", "", "", "", "", "")
	f.Add(false, "alerts", `{"a":1}`, "", "", "", "", "", "", "", "", "", "", "", "yes", "{{ .a }}", "")
	f.Add(false, "alerts", "x", "", "", "", "", "", "", "", "", "tomorrow, 10am", "Europe/Berlin", "", "", "", "cache=no")
	f.Add(false, "newtopic", "\xff\xfe", "", "", "", "", "", "", "", "", "", "", "", "", "", "")
	f.Fuzz(func(t *testing.T, anon bool, topic, body, title, prio, tags, click, icon, actions, attachURL, filename, delay, tz, sid, md, tpl, query string) {
		if strings.ContainsAny(topic, "/?#") {
			return
		}
		header := map[string]string{"Title": title, "Priority": prio, "Tags": tags, "Click": click, "Icon": icon,
			"Actions": actions, "Attach": attachURL, "Filename": filename, "Delay": delay, "Timezone": tz,
			"X-Sequence-ID": sid, "Markdown": md, "Template": tpl}
		if !anon {
			header["Authorization"] = "Bearer " + fs.adminToken
		}
		target := "/" + urlEscape(topic)
		if query != "" {
			target += "?" + query
		}
		fs.check(t, http.MethodPost, target, body, header)
	})
}

// urlEscape keeps a fuzzed topic a single path segment.
func urlEscape(s string) string {
	return strings.NewReplacer("%", "%25", " ", "%20").Replace(s)
}

// FuzzPublishJSONHTTP: PUT / with a JSON body.
func FuzzPublishJSONHTTP(f *testing.F) {
	fs := newFuzzServer(f)
	for _, s := range []string{
		`{"topic":"alerts","message":"hi","title":"t","priority":4,"tags":["warning"],"click":"https://x","attach":"https://x/f.jpg","filename":"f.jpg","markdown":true,"icon":"https://x/i.png","delay":"30m","timezone":"Europe/Berlin","sequence_id":"s-1"}`,
		`{"topic":"alerts","actions":[{"action":"http","label":"x","url":"https://y","headers":{"a":"b"},"body":"c"}]}`,
		`{"topic":"public-one","message":"anon"}`, `{"topic":"new-topic","message":"x"}`, `{"topic":"alerts","delay":"tomorrow"}`,
	} {
		f.Add(false, s)
		f.Add(true, s)
	}
	f.Fuzz(func(t *testing.T, anon bool, body string) {
		header := map[string]string{}
		if !anon {
			header["Authorization"] = "Bearer " + fs.adminToken
		}
		fs.check(t, http.MethodPut, "/", body, header)
	})
}

// FuzzSubscribeHTTP: a poll (it returns at once) with since and the
// filters, from the query or headers.
func FuzzSubscribeHTTP(f *testing.F) {
	fs := newFuzzServer(f)
	for _, s := range []string{"all", "latest", "none", "10m", "1795000000", "abcdefABCDEF", "0", "-1", "2562047h"} {
		f.Add(false, "alerts", "json", s, "poll=1")
		f.Add(true, "public-one,alerts", "sse", s, "poll=1&priority=high&tags=warning")
	}
	f.Add(false, "alerts,ALERTS,public-one", "raw", "", "poll=1&scheduled=1&id=abc&m=x&t=y")
	f.Fuzz(func(t *testing.T, anon bool, topics, format, since, query string) {
		switch format {
		case "json", "sse", "raw":
		default:
			return
		}
		if strings.ContainsAny(topics, "/?#") {
			return
		}
		header := map[string]string{"X-Since": since, "X-Poll": "1"}
		if !anon {
			header["Authorization"] = "Bearer " + fs.adminToken
		}
		fs.check(t, http.MethodGet, "/"+urlEscape(topics)+"/"+format+"?"+query, "", header)
	})
}

// FuzzInboxSearch: GET /api/v1/messages (the search box and the list
// parameters) as a member and as the admin.
func FuzzInboxSearch(f *testing.F) {
	fs := newFuzzServer(f)
	for _, q := range []string{"disk", "disk full", `"disk"`, "dis*", "NEAR(disk full)", "title:disk", "-disk", "^disk", "{title}: disk",
		"disk OR backup", "a AND b NOT c", "日本", "ünï", `"`, `""`, "*", "(", ")", ":", "a\"b", "́", "x" + strings.Repeat(" y", 7)} {
		f.Add(false, q, "")
		f.Add(true, q, "unread=1&limit=5&min_priority=3")
	}
	f.Add(false, "disk", "topic=alerts&before=99")
	f.Add(false, "a\x00b", "")
	f.Fuzz(func(t *testing.T, member bool, q, extra string) {
		sess := fs.admin
		if member {
			sess = fs.member
		}
		target := "/api/v1/messages?q=" + strings.NewReplacer("%", "%25", "&", "%26", "#", "%23", "+", "%2B", " ", "+").Replace(q)
		if extra != "" {
			target += "&" + extra
		}
		fs.check(t, http.MethodGet, target, "", map[string]string{"Cookie": sess})
	})
}

// FuzzNativeBodies: JSON bodies of /api/v1 routes a member (or an admin)
// can send, through decodeBody and the handlers.
func FuzzNativeBodies(f *testing.F) {
	fs := newFuzzServer(f)
	routes := []string{
		"POST /api/v1/auth/login", "POST /api/v1/topics", "PATCH /api/v1/topics/alerts", "POST /api/v1/tokens",
		"POST /api/v1/messages", "POST /api/v1/messages/read-all", "POST /api/v1/messages/existing", "PUT /api/v1/push/quiet-hours",
		"PATCH /api/v1/topics/alerts/subscription", "POST /api/v1/topics/alerts/capture/preview",
		"PATCH /api/v1/admin/settings", "POST /api/v1/admin/templates/preview", "POST /api/v1/users", "POST /api/v1/clients/seen",
		"PUT /api/v1/topics/alerts/access/member",
	}
	for i := range routes {
		for _, b := range []string{`{}`, `{"name":"x"}`, `{"topic":"alerts","message":"hi","title":"t","priority":3}`,
			`{"ids":["abcdefABCDEF"]}`, `{"start":"22:00","end":"07:00","days":[1,2]}`, `{"username":"u","password":"p"}`,
			`{"visibility":"public","retention_days":7}`, `{"through":9223372036854775807}`, `{"template":"{{ .a }}","body":"{\"a\":1}"}`,
			`[` + strings.Repeat(`[`, 100) + `]`, `{"a":1,"a":2}`, `null`, `"x"`} {
			f.Add(uint8(i), false, b)
			f.Add(uint8(i), true, b)
		}
	}
	f.Fuzz(func(t *testing.T, route uint8, member bool, body string) {
		method, path, _ := strings.Cut(routes[int(route)%len(routes)], " ")
		sess := fs.admin
		if member {
			sess = fs.member
		}
		fs.check(t, method, path, body, map[string]string{"Cookie": sess, "Content-Type": "application/json"})
	})
}
