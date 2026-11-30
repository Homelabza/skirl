// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Auth tests, from docs.ntfy.sh/publish/#authentication and
// docs.ntfy.sh/config/#access-control, checked against ntfy v2.38.2 with
// auth-default-access: deny-all (docs/ntfy-compat.md, "Golden run (M2)").

var anon = map[string]string{"Authorization": ""}

func basic(user, pass string) map[string]string {
	return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))}
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// authParam is ?auth= as ntfy documents it: the Authorization header value
// in base64 without padding (ntfy decodes it as URL-safe base64).
func authParam(name, header string) string {
	return name + "=" + base64.RawURLEncoding.EncodeToString([]byte(header))
}

// unique returns a message body no other test sends.
func unique(t *testing.T, label string) string { return label + " " + topic(t) }

func noWWWAuthenticate(t *testing.T, r response) {
	t.Helper()
	if v := r.header.Get("WWW-Authenticate"); v != "" {
		t.Errorf("WWW-Authenticate %q: ntfy sends none", v)
	}
}

func TestAuthNoCredentialsIsForbidden(t *testing.T) {
	needAuth(t)
	t.Parallel()
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/" + topicPrivate, "hi"},
		{http.MethodPut, "/" + topicPrivate, "hi"},
		{http.MethodGet, "/" + topicPrivate + "/publish?m=hi", ""},
		{http.MethodPost, "/", `{"topic":"` + topicPrivate + `","message":"hi"}`},
		{http.MethodGet, "/" + topicPrivate + "/json?poll=1", ""},
		{http.MethodGet, "/" + topicPrivate + "/sse?poll=1", ""},
		{http.MethodGet, "/" + topicPrivate + "/raw?poll=1", ""},
		{http.MethodGet, "/" + topicPrivate + "/ws", ""},
	} {
		r := do(t, c.method, c.path, c.body, anon)
		wantError(t, r, 403, 40301)
		noWWWAuthenticate(t, r)
	}
}

func TestAuthFormsPublish(t *testing.T) {
	needAuth(t)
	t.Parallel()
	forms := map[string]struct {
		header map[string]string
		query  string
	}{
		"basic":               {basic(fx.adminUser, fx.adminPassword), ""},
		"bearer":              {bearer(fx.adminToken), ""},
		"basic, token":        {basic("", fx.adminToken), ""},
		"auth param, basic":   {anon, authParam("auth", "Basic "+base64.StdEncoding.EncodeToString([]byte(fx.adminUser+":"+fx.adminPassword)))},
		"auth param, bearer":  {anon, authParam("auth", "Bearer "+fx.adminToken)},
		"authorization param": {anon, authParam("authorization", "Bearer "+fx.adminToken)},
	}
	var sent []string
	for name, f := range forms {
		body := unique(t, name)
		path := "/" + topicPrivate
		if f.query != "" {
			path += "?" + f.query
		}
		if r := do(t, http.MethodPost, path, body, f.header); r.status != 200 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
		sent = append(sent, body)
	}
	got := messages(poll(t, topicPrivate, "poll=1"))
	for _, b := range sent {
		if !strings.Contains(got, b) {
			t.Errorf("%q not stored", b)
		}
	}
}

func TestAuthFormsSubscribe(t *testing.T) {
	needAuth(t)
	t.Parallel()
	body := unique(t, "subscribe forms")
	publish(t, topicPrivate, body, nil)
	for name, path := range map[string]string{
		"basic":              "",
		"bearer":             "",
		"basic, token":       "",
		"auth param, basic":  "&" + authParam("auth", "Basic "+base64.StdEncoding.EncodeToString([]byte(fx.adminUser+":"+fx.adminPassword))),
		"auth param, bearer": "&" + authParam("auth", "Bearer "+fx.adminToken),
	} {
		header := anon
		switch name {
		case "basic":
			header = basic(fx.adminUser, fx.adminPassword)
		case "bearer":
			header = bearer(fx.adminToken)
		case "basic, token":
			header = basic("", fx.adminToken)
		}
		r := do(t, http.MethodGet, "/"+topicPrivate+"/json?poll=1"+path, "", header)
		if r.status != 200 || !strings.Contains(r.body, body) {
			t.Errorf("%s: %d %q", name, r.status, r.body)
		}
	}
}

// The auth parameter exists for browsers' WebSocket, which cannot send headers.
func TestAuthWebSocket(t *testing.T) {
	needAuth(t)
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws := "ws" + strings.TrimPrefix(baseURL, "http") + "/" + topicPrivate + "/ws"
	conn, resp, err := websocket.Dial(ctx, ws+"?"+authParam("auth", "Bearer "+fx.adminToken), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	if _, data, err := conn.Read(ctx); err != nil || !strings.Contains(string(data), `"open"`) {
		t.Fatalf("open: %s %v", data, err)
	}
	body := unique(t, "ws auth")
	publish(t, topicPrivate, body, nil)
	for { // other tests publish to the same topic
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("message %q not received: %v", body, err)
		}
		if strings.Contains(string(data), body) {
			break
		}
	}

	_, resp, err = websocket.Dial(ctx, ws, &websocket.DialOptions{HTTPHeader: authHeader(anon)})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("no credentials: %v %v", resp, err)
	}
}

func TestAuthBadCredentials(t *testing.T) {
	needAuth(t)
	t.Parallel()
	for name, h := range map[string]map[string]string{
		"wrong password":       basic(fx.adminUser, "wrong-"+fx.adminPassword),
		"unknown user":         basic("compat-nobody", "whatever-password"),
		"unknown token":        bearer("tk_" + strings.Repeat("a", 29)),
		"expired token":        bearer(fx.expiredToken),
		"revoked token":        bearer(fx.revokedToken),
		"unknown token, basic": basic("", "tk_"+strings.Repeat("b", 29)),
		"undecodable basic":    {"Authorization": "Basic !!!"},
	} {
		for _, path := range []string{"/" + topicMemberRW, "/" + topicMemberRW + "/json?poll=1"} {
			method := http.MethodPost
			if strings.Contains(path, "json") {
				method = http.MethodGet
			}
			r := do(t, method, path, "hi", h)
			if r.status != 401 {
				t.Errorf("%s %s: %d %s", name, path, r.status, r.body)
				continue
			}
			wantError(t, r, 401, 40101)
			noWWWAuthenticate(t, r)
		}
	}
}

func TestAuthNoAccess(t *testing.T) {
	needAuth(t)
	t.Parallel()
	member := basic(fx.memberUser, fx.memberPassword)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/" + topicPrivate},
		{http.MethodGet, "/" + topicPrivate + "/json?poll=1"},
		{http.MethodPost, "/" + topicMemberRO},
		{http.MethodGet, "/" + topicMemberWO + "/json?poll=1"},
		{http.MethodGet, "/" + topicMemberRW + "," + topicPrivate + "/json?poll=1"},
	} {
		for _, h := range []map[string]string{member, bearer(fx.memberToken)} {
			r := do(t, c.method, c.path, "hi", h)
			wantError(t, r, 403, 40301)
			noWWWAuthenticate(t, r)
		}
	}
}

func TestAuthMemberAccess(t *testing.T) {
	needAuth(t)
	t.Parallel()
	for _, h := range []map[string]string{basic(fx.memberUser, fx.memberPassword), bearer(fx.memberToken)} {
		for _, c := range []struct{ method, path string }{
			{http.MethodPost, "/" + topicMemberRW},
			{http.MethodGet, "/" + topicMemberRW + "/json?poll=1"},
			{http.MethodGet, "/" + topicMemberRO + "/json?poll=1"},
			{http.MethodPost, "/" + topicMemberWO},
			{http.MethodGet, "/" + topicMemberRW + "," + topicMemberRO + "/json?poll=1"},
		} {
			if r := do(t, c.method, c.path, unique(t, "member"), h); r.status != 200 {
				t.Errorf("%s %s: %d %s", c.method, c.path, r.status, r.body)
			}
		}
	}
}

func TestAuthAnonymousPublicTopics(t *testing.T) {
	needAuth(t)
	t.Parallel()
	for tp, want := range map[string][2]int{ // publish, subscribe
		topicPublicRead:  {403, 200},
		topicPublicWrite: {200, 403},
		topicPublic:      {200, 200},
	} {
		p := do(t, http.MethodPost, "/"+tp, unique(t, "anonymous"), anon)
		s := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", anon)
		if p.status != want[0] || s.status != want[1] {
			t.Errorf("%s: publish %d subscribe %d, want %v", tp, p.status, s.status, want)
		}
	}
}

// Whether a topic exists must not show: a topic one may not use and one
// that does not exist get the same answer.
func TestAuthNoSuchTopicLooksLikeNoAccess(t *testing.T) {
	needAuth(t)
	t.Parallel()
	missing := topic(t)
	for _, h := range []map[string]string{anon, basic(fx.memberUser, fx.memberPassword)} {
		for _, c := range []struct{ method, existing, missing string }{
			{http.MethodPost, "/" + topicPrivate, "/" + missing},
			{http.MethodGet, "/" + topicPrivate + "/json?poll=1", "/" + missing + "/json?poll=1"},
		} {
			a, b := do(t, c.method, c.existing, "x", h), do(t, c.method, c.missing, "x", h)
			if a.status != 403 || a.status != b.status || a.body != b.body || a.contentType != b.contentType {
				t.Errorf("%s %s: %d %q / %s: %d %q", c.method, c.existing, a.status, a.body, c.missing, b.status, b.body)
			}
		}
	}
}

// ntfy decides access before it reads the request's parameters.
func TestAuthAccessBeforeValidation(t *testing.T) {
	needAuth(t)
	t.Parallel()
	wantError(t, do(t, http.MethodPost, "/"+topicPrivate, "x", map[string]string{"Authorization": "", "Priority": "9"}), 403, 40301)
	wantError(t, do(t, http.MethodGet, "/"+topicPrivate+"/json?since=nonsense", "", anon), 403, 40301)
	wantError(t, do(t, http.MethodPost, "/", `{"topic":`, anon), 400, 40024)
	wantError(t, do(t, http.MethodPost, "/docs", "x", anon), 400, 40010)
}

func TestAuthCORS(t *testing.T) {
	needAuth(t)
	t.Parallel()
	origin := map[string]string{"Origin": "https://elsewhere.example"}
	for name, r := range map[string]response{
		"200": do(t, http.MethodPost, "/"+topicPrivate, "cors", origin),
		"401": do(t, http.MethodPost, "/"+topicPrivate, "x", basic(fx.adminUser, "wrong-password")),
		"403": do(t, http.MethodPost, "/"+topicPrivate, "x", anon),
	} {
		if r.header.Get("Access-Control-Allow-Origin") != "*" || r.header.Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("%s: %v", name, r.header)
		}
	}
	r := do(t, http.MethodOptions, "/"+topicPrivate, "", map[string]string{"Authorization": "", "Origin": "https://elsewhere.example",
		"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization,x-title"})
	if r.status != 200 || r.header.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(r.header.Get("Access-Control-Allow-Methods"), "POST") {
		t.Fatalf("preflight: %d %v", r.status, r.header)
	}
}

// skirl-differs: ntfy answers preflights with Access-Control-Allow-Headers: *,
// which the Fetch standard never lets cover Authorization, so browsers
// refuse cross-origin requests that carry credentials. Skirl names it.
func TestAuthPreflightNamesAuthorization(t *testing.T) {
	skirlDiffers(t, "preflight lists Authorization instead of *")
	needAuth(t)
	t.Parallel()
	r := do(t, http.MethodOptions, "/"+topicPrivate, "", map[string]string{"Authorization": "", "Origin": "https://elsewhere.example",
		"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization"})
	if allow := strings.ToLower(r.header.Get("Access-Control-Allow-Headers")); !strings.Contains(allow, "authorization") || strings.Contains(allow, "*") {
		t.Fatalf("Access-Control-Allow-Headers %q", allow)
	}
}

// skirl-differs: ntfy decodes ?auth= only as unpadded URL-safe base64 and
// answers anything else with 500 50001. Skirl takes either alphabet, padded
// or not, and answers what it cannot decode with 401.
func TestAuthParamAnyBase64(t *testing.T) {
	skirlDiffers(t, "auth parameter in standard or padded base64; 401 for garbage")
	needAuth(t)
	t.Parallel()
	header := "Basic " + base64.StdEncoding.EncodeToString([]byte(fx.adminUser+":"+fx.adminPassword)) + " "
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding} {
		if r := do(t, http.MethodPost, "/"+topicPrivate+"?auth="+url.QueryEscape(enc.EncodeToString([]byte(header))), "x", anon); r.status != 200 {
			t.Errorf("%v: %d %s", enc, r.status, r.body)
		}
	}
	wantError(t, do(t, http.MethodPost, "/"+topicPrivate+"?auth=!!!", "x", anon), 401, 40101)
}

// skirl-differs: ntfy refuses "bearer" in lower case with 401 (it accepts
// "basic"); auth schemes are case-insensitive (RFC 9110), so Skirl takes both.
func TestAuthLowercaseScheme(t *testing.T) {
	skirlDiffers(t, "lowercase bearer accepted")
	needAuth(t)
	t.Parallel()
	if r := do(t, http.MethodPost, "/"+topicPrivate, "x", map[string]string{"Authorization": "bearer " + fx.adminToken}); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
}

// skirl-differs: ntfy checks credentials on every request, so bad ones make
// even /v1/health a 401. Skirl's health check ignores them.
func TestAuthHealthIgnoresCredentials(t *testing.T) {
	skirlDiffers(t, "health ignores credentials")
	needAuth(t)
	t.Parallel()
	if r := do(t, http.MethodGet, "/v1/health", "", basic(fx.adminUser, "wrong-password")); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
}

// skirl-differs: ntfy tokens grant the whole account. Skirl tokens can be
// limited to one topic and to read or publish; this one may only publish
// to auth-private.
func TestAuthScopedToken(t *testing.T) {
	skirlDiffers(t, "scoped tokens")
	needAuth(t)
	if fx.scopedToken == "" {
		t.Skip("SKIRL_COMPAT_SCOPED_TOKEN not set")
	}
	t.Parallel()
	if r := do(t, http.MethodPost, "/"+topicPrivate, "scoped", bearer(fx.scopedToken)); r.status != 200 {
		t.Fatalf("publish to its topic: %d %s", r.status, r.body)
	}
	wantError(t, do(t, http.MethodGet, "/"+topicPrivate+"/json?poll=1", "", bearer(fx.scopedToken)), 403, 40301)
	wantError(t, do(t, http.MethodPost, "/"+topicMemberRW, "x", bearer(fx.scopedToken)), 403, 40301)
	wantError(t, do(t, http.MethodPost, "/"+topic(t), "x", bearer(fx.scopedToken)), 403, 40301) // cannot create topics
}

// skirl-differs: a request a browser marks as part of a page (Sec-Fetch-Dest
// image, script, iframe and the rest, or a picture's Accept where no
// Sec-Fetch-* is sent) is refused with 400 40085 before any credentials are
// read, so a message's picture cannot sign its reader in or fail sign-ins
// in the reader's name, nor send, clear or delete (SEC2, XSS3; kept by
// SEC3, B1). ntfy answers it as any request. It holds on every ntfy route
// that reads credentials or acts; /v1/health and /file/ (a file is often a
// picture) answer as before. Clients that are not browsers send neither
// header, and a page's fetch, EventSource and WebSocket are "empty" or
// "websocket", so they are not affected.
func TestAuthPagePicturesRefused(t *testing.T) {
	skirlDiffers(t, "a page's picture, frame or script gets no answer from the ntfy routes")
	needAuth(t)
	t.Parallel()
	q := authParam("auth", "Bearer "+fx.adminToken)
	tp := topic(t)
	marks := []map[string]string{{"Sec-Fetch-Dest": "image"}, {"Sec-Fetch-Dest": "script"}, {"Sec-Fetch-Dest": "iframe"},
		{"Sec-Fetch-Dest": "style"}, {"Sec-Fetch-Dest": "video"}, {"Accept": "image/avif,image/webp,*/*"}}
	for _, path := range []string{"/" + topicPrivate + "/json?poll=1&" + q, "/" + topicPrivate + "/raw?poll=1&" + q, "/" + topicPrivate + "/sse?poll=1&" + q,
		"/" + topicPrivate + "/auth?" + q, "/v1/account?" + q, "/v1/version?" + q, "/" + tp + "/publish?message=pictured&" + q} {
		for _, mark := range marks {
			h := map[string]string{"Authorization": ""}
			for k, v := range mark {
				h[k] = v
			}
			wantError(t, do(t, http.MethodGet, path, "", h), 400, 40085)
		}
	}
	// Nothing was sent by the picture pointed at the publish address.
	if r := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", nil); strings.Contains(r.body, "pictured") {
		t.Fatalf("a picture published: %s", r.body)
	}
	for _, h := range []map[string]string{{"Sec-Fetch-Dest": "empty"}, {"Sec-Fetch-Dest": "document"}, {}} {
		h["Authorization"] = ""
		if r := do(t, http.MethodGet, "/"+topicPrivate+"/json?poll=1&"+q, "", h); r.status != 200 {
			t.Fatalf("%v: %d %s", h, r.status, r.body)
		}
	}
	// The health check and a file are not ntfy's credentials routes: a page
	// may show a file as a picture, and a status page may embed the check.
	if r := do(t, http.MethodGet, "/v1/health", "", map[string]string{"Sec-Fetch-Dest": "image"}); r.status != 200 {
		t.Fatalf("health as a picture: %d %s", r.status, r.body)
	}
	// A topic anyone may read: there a file's link alone opens it on both
	// servers (elsewhere Skirl gives a file only to a reader, SEC3 AUTHZ7).
	up := do(t, http.MethodPut, "/"+topicPublicRead, pngFile, map[string]string{"Filename": "a.png"}).json(t)
	if r := do(t, http.MethodGet, filePath(t, up), "", map[string]string{"Sec-Fetch-Dest": "image", "Authorization": ""}); r.status != 200 || r.body != pngFile {
		t.Fatalf("a file as a picture: %d", r.status)
	}
}
