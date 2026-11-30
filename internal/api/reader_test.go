// SPDX-License-Identifier: AGPL-3.0-only

package api

// SEC2, XSS3 (docs/security/review-2026-11.md): with "Load images from
// other sites" on, a message's icon or Markdown picture pointed at one of
// Skirl's ntfy addresses with ?auth=<a wrong password> made every reader's
// browser fail a sign-in in the reader's name, from the reader's address,
// until the reader was locked out. The web app no longer loads its own
// server as an outside picture (web/src/lib/externalImages.ts), and since a
// server may be reachable under names the app cannot all know, the server
// refuses what a browser marks as part of a page (auth.EmbeddedLoad) on
// the ntfy routes, and /api/v1 ignores the session cookie on such a load
// from another site. The browser proof is web/e2e/reader.spec.ts.

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// authOf is ntfy's ?auth= value for an Authorization header value.
func authOf(header string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(header))
}

// How browsers mark the loads a page makes (Fetch Metadata), and what a
// browser without Sec-Fetch-* sends for a picture (Accept).
var (
	asPicture         = map[string]string{"Sec-Fetch-Dest": "image", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Site": "cross-site", "Authorization": ""}
	asOwnPicture      = map[string]string{"Sec-Fetch-Dest": "image", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Site": "same-origin", "Authorization": ""}
	asPlainHTTPImage  = map[string]string{"Accept": "image/avif,image/webp,image/apng,image/*,*/*;q=0.8", "Authorization": ""}
	asOldSafariImage  = map[string]string{"Accept": "image/webp,image/png,image/svg+xml,image/*;q=0.8,video/*;q=0.8,*/*;q=0.5", "Authorization": ""}
	embeddedKinds     = []string{"image", "script", "style", "iframe", "frame", "object", "embed", "video", "audio", "track", "font", "worker", "manifest", "IMAGE", "some-future-kind"}
	notEmbeddedHeader = []map[string]string{
		{}, // curl, the ntfy apps, Home Assistant: no Sec-Fetch-* at all
		{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "cross-site"},  // fetch() from another site's page
		{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Accept": "image/png"},           // fetch() asking for a picture
		{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none"}, // the address opened in a tab
		{"Accept": "application/json"},
		{"Accept": "*/*"},
	}
)

func merged(base map[string]string, more map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// The finding itself, at the server: however many pictures a reader's
// browser loads with a wrong password for the reader, nothing is counted,
// and the reader signs in and the reader's tokens work from that address.
// The control at the end shows the limit is on: the same wrong password
// sent by a script locks the name out after ten.
func TestXSS3_PicturesNeverCountAsFailedSignIns(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	_, tok := hs.member("reader", auth.NewUser{})
	wrong := authOf("Basic " + base64.StdEncoding.EncodeToString([]byte("reader:not-the-password")))
	badToken := authOf("Bearer tk_notarealtokennotarealtoken12")
	marks := []map[string]string{asPicture, asOwnPicture, asPlainHTTPImage, asOldSafariImage}
	for _, kind := range embeddedKinds {
		marks = append(marks, map[string]string{"Sec-Fetch-Dest": kind, "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Site": "same-site", "Authorization": ""})
	}
	var refused []string
	for i, mark := range marks {
		for _, p := range []string{"/v1/account?auth=" + wrong, "/alerts/json?poll=1&auth=" + wrong, "/alerts/json?poll=1&auth=" + badToken, "/alerts/auth?auth=" + wrong} {
			for range 3 {
				rec := hs.do(http.MethodGet, p, "", mark)
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":40085`) {
					refused = append(refused, fmt.Sprintf("mark %d %v, GET %s: %d %s (want 400 40085)", i, mark, p, rec.Code, strings.TrimSpace(rec.Body.String())))
				}
			}
		}
	}
	if rec := hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"reader","password":"reader-password"}`, nil); rec.Code != 200 {
		t.Errorf("the reader signing in with the right password after the pictures: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.do(http.MethodGet, "/v1/account", "", map[string]string{"Authorization": "Bearer " + tok}); rec.Code != 200 {
		t.Errorf("the reader's token after the pictures: %d %s", rec.Code, rec.Body)
	}
	if len(refused) > 0 {
		t.Fatalf("%d of the pictures' requests were not refused, the first: %s", len(refused), refused[0])
	}
	// The control: a script sending the same wrong password is limited.
	last := 0
	for range 11 {
		last = hs.do(http.MethodGet, "/v1/account?auth="+wrong, "", map[string]string{"Authorization": ""}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("the eleventh wrong password from a script: %d, want 429 (the limit must be on for this test to mean anything)", last)
	}
}

// A picture never carries credentials, right ones included: it is refused
// before they are read, so a message cannot act as its reader.
func TestXSS3_PicturesCarryNoCredentials(t *testing.T) {
	hs := newHarness(t)
	hs.publish("alerts", "private words", nil)
	right := authOf("Bearer " + hs.adminToken)
	for _, mark := range []map[string]string{asPicture, asOwnPicture, asPlainHTTPImage} {
		rec := hs.do(http.MethodGet, "/alerts/json?poll=1&auth="+right, "", mark)
		assertError(t, rec, 400, 40085)
		if strings.Contains(rec.Body.String(), "private words") {
			t.Fatalf("a picture read a private topic: %s", rec.Body)
		}
		// The header form cannot come from a picture, but it is not read either.
		assertError(t, hs.do(http.MethodGet, "/alerts/json?poll=1", "", merged(mark, map[string]string{"Authorization": "Bearer " + hs.adminToken})), 400, 40085)
	}
}

// Nor can a picture change anything, even where no credentials are needed:
// on a topic anyone may send to, a picture cannot publish, clear or delete,
// or hold a stream open from each reader's address.
func TestXSS3_PicturesChangeNothing(t *testing.T) {
	hs := newHarness(t)
	hs.publish("pub", "keep me", map[string]string{"X-Sequence-ID": "disk"})
	hs.setVisibility("pub", store.VisibilityPublic)
	for _, mark := range []map[string]string{asPicture, asOwnPicture, asPlainHTTPImage, asOldSafariImage} {
		for _, p := range []string{"/pub/publish?message=from-a-picture", "/pub/send?m=from-a-picture", "/pub/trigger", "/pub/disk/clear", "/pub/disk/read", "/pub/disk/delete", "/pub/json", "/pub/sse", "/pub/raw?poll=1", "/pub/ws"} {
			assertError(t, hs.do(http.MethodGet, p, "", mark), 400, 40085)
		}
	}
	rec := hs.do(http.MethodGet, "/pub/json?poll=1", "", noAuth)
	got := lines(t, rec.Body.String())
	if len(got) != 1 || got[0]["message"] != "keep me" {
		t.Fatalf("after the pictures the topic holds %v, want only the message published before", got)
	}
}

// Everything that is not a page's picture, frame or script works as
// before: scripts and apps (no Sec-Fetch-*), fetch and EventSource pages
// of any site (empty), and a person opening the address (document).
func TestXSS3_ClientsAndPagesStillWork(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	hs.publish("pub", "hello", nil)
	hs.setVisibility("pub", store.VisibilityPublic)
	right := authOf("Bearer " + hs.adminToken)
	for i, mark := range notEmbeddedHeader {
		h := merged(mark, map[string]string{"Authorization": ""})
		if rec := hs.do(http.MethodGet, "/v1/account?auth="+right, "", h); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"username":"admin"`) {
			t.Fatalf("headers %d %v: GET /v1/account with ?auth=: %d %s", i, mark, rec.Code, rec.Body)
		}
		if rec := hs.do(http.MethodGet, "/pub/publish?message=sent-"+string(rune('a'+i)), "", h); rec.Code != 200 {
			t.Fatalf("headers %d %v: publish by GET: %d %s", i, mark, rec.Code, rec.Body)
		}
		if rec := hs.do(http.MethodGet, "/pub/json?poll=1", "", h); rec.Code != 200 {
			t.Fatalf("headers %d %v: poll: %d %s", i, mark, rec.Code, rec.Body)
		}
	}
	// A WebSocket handshake is not a picture (40016 here: the recorder does
	// not upgrade).
	assertError(t, hs.do(http.MethodGet, "/pub/ws", "", map[string]string{"Sec-Fetch-Dest": "websocket", "Sec-Fetch-Mode": "websocket", "Authorization": ""}), 400, 40016)
	// Wrong passwords from a page's fetch still count, as from any client.
	wrong := authOf("Basic " + base64.StdEncoding.EncodeToString([]byte("admin:wrong")))
	last := 0
	for range 11 {
		last = hs.do(http.MethodGet, "/v1/account?auth="+wrong, "", map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Authorization": ""}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("wrong passwords from a fetch: the eleventh got %d, want 429", last)
	}
}

// /api/v1: a picture from another site, or from another name of this
// server, does not act as the person signed in there. The app's own
// picture (the setup QR code, same-origin) still loads, and a browser that
// sends no Sec-Fetch-Site (plain HTTP on the network) is not second-guessed.
func TestXSS3_APIIgnoresTheCookieOnPicturesFromElsewhere(t *testing.T) {
	hs := newHarness(t)
	sess := hs.adminSession()
	for _, site := range []string{"same-site", "cross-site"} {
		h := merged(sess, map[string]string{"Sec-Fetch-Dest": "image", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Site": site})
		assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", h), 401, 40101)
	}
	for i, h := range []map[string]string{
		{"Sec-Fetch-Dest": "image", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Site": "same-origin"},
		{"Accept": "image/avif,image/webp,image/apng,image/*,*/*;q=0.8"},
		{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin"},
		{},
	} {
		if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", merged(sess, h)); rec.Code != 200 {
			t.Fatalf("headers %d %v: %d %s", i, h, rec.Code, rec.Body)
		}
	}
}

// SEC3, the low findings of the same area (moved from reader_sec_test.go,
// where SEC1 left them behind the sec1 tag).

// XSS1: the daily download volume of /file/ (attachment_visitor_daily_download)
// counted only the FIRST range of a Range header, while http.ServeContent
// served every range. Attacker 1 (anyone with a file link) sent
// "Range: bytes=<past the end>-,0-" (counted as 0 bytes, served as the
// whole file in a 206) or "bytes=-0,0-" (0 bytes counted, whole file in a
// multipart answer), and downloaded without limit after the volume was
// spent. Passing means: a visitor whose volume is spent gets no file bytes
// whatever Range they send, and a Range answer never carries more bytes
// than were counted.
func TestSEC1_XSS1_FileRangeBypassesDailyVolume(t *testing.T) {
	hs := newHarness(t)
	m := settings.DefaultMessages()
	m.FileSizeLimit, m.VisitorDailyBytes = 64<<10, 10<<10 // one 8 KB download fits, a second does not
	if err := hs.h.settings.SetMessages(t.Context(), m, "test"); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("z", 8<<10)
	_, path := hs.upload("files", body, map[string]string{"Filename": "f.bin"})
	if r := hs.do(http.MethodGet, path, "", nil); r.Code != 200 {
		t.Fatalf("first download: %d", r.Code)
	}
	// The volume is spent: a plain GET is refused (this part held already).
	assertError(t, hs.do(http.MethodGet, path, "", nil), 429, 42905)
	for _, rng := range []string{"bytes=99999999-,0-", "bytes=-0,0-", "bytes=0-0,1-"} {
		for i := range 5 {
			r := hs.do(http.MethodGet, path, "", map[string]string{"Range": rng})
			got, _ := io.ReadAll(r.Body)
			if r.Code == http.StatusPartialContent || r.Code == http.StatusOK {
				t.Errorf("Range %q, try %d, after the daily volume was spent: %d with %d bytes of a %d-byte file (want 429)",
					rng, i+1, r.Code, len(got), len(body))
				break
			}
		}
	}
}

// XSS1, the ways round it tried after the fix: whatever Range, If-Range or
// repeated header a visitor sends, the file bytes they get in a day never
// add up to more than the day's volume. Each case is a visitor of its own
// (its own address) asking 30 times.
func TestXSS1_NoRangeGetsMoreThanTheVolume(t *testing.T) {
	hs := newHarness(t)
	m := settings.DefaultMessages()
	const volume = 10 << 10
	m.FileSizeLimit, m.VisitorDailyBytes = 64<<10, volume
	if err := hs.h.settings.SetMessages(t.Context(), m, "test"); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("0123456789abcdef", 512) // 8 KB
	_, path := hs.upload("files", body, map[string]string{"Filename": "f.bin"})
	modified := hs.do(http.MethodHead, path, "", nil).Header().Get("Last-Modified")
	cases := [][][2]string{
		{{"Range", "bytes=99999999-,0-"}}, {{"Range", "bytes=-0,0-"}}, {{"Range", "bytes=0-0,1-"}},
		{{"Range", "bytes=0-,0-,0-"}}, {{"Range", "bytes=0-4095,4096-"}}, {{"Range", "bytes=0-0, -8192"}},
		// An If-Range that does not match makes ServeContent send the
		// whole file, whatever the Range says.
		{{"Range", "bytes=0-0"}, {"If-Range", `"some-etag"`}},
		{{"Range", "bytes=0-0"}, {"If-Range", "Mon, 02 Jan 2006 15:04:05 GMT"}},
		{{"Range", "bytes=0-0"}, {"If-Range", "not a date"}},
		// One that matches keeps the range.
		{{"Range", "bytes=0-0"}, {"If-Range", modified}},
		// Two Range lines: ServeContent and the count read the same one.
		{{"Range", "bytes=0-0"}, {"Range", "bytes=0-"}},
		{{"Range", "bytes=0-"}}, {{"Range", "bytes=-99999999"}}, {{"Range", "bytes= 0 - 0 "}}, {{"Range", "bytes=+0-"}},
		{{"Range", "bytes=-0"}}, {{"Range", "bytes=8191-"}}, {{"Range", "bytes=8192-"}}, {{"Range", "bytes=5-4"}},
		{{"Range", "Bytes=0-"}}, {{"Range", "items=0-"}}, {{"Range", "bytes=0-0,"}}, {{"Range", "bytes=1e3-"}},
	}
	for i, c := range cases {
		got := 0
		for range 30 {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", i+1)
			for _, kv := range c {
				req.Header.Add(kv[0], kv[1])
			}
			rec := httptest.NewRecorder()
			hs.srv.ServeHTTP(rec, req)
			if rec.Code == http.StatusOK || rec.Code == http.StatusPartialContent {
				got += rec.Body.Len()
			}
		}
		if got > volume {
			t.Errorf("%v: %d bytes in a day against a volume of %d", c, got, volume)
		}
	}
}

// XSS1: what planDownload counts is exactly what ServeContent then sends,
// for every Range and If-Range the test can think of, a file of any size
// (0 bytes included): the count is the body of a 200 or 206, and nothing
// else (a 416, a multipart answer) is ever sent.
func TestXSS1_CountIsWhatIsSent(t *testing.T) {
	modtime := time.Unix(1_700_000_000, 0)
	date := modtime.UTC().Format(http.TimeFormat)
	ranges := []string{"", "bytes=0-0", "bytes=0-", "bytes=-1", "bytes=-0", "bytes=3-", "bytes=3-2", "bytes=2-9999", "bytes=-9999",
		"bytes=0-0,1-1", "bytes=9-", "bytes=10-", "bytes=a-", "bytes=0-1-2", "bytes=--1", "bytes=0x1-", "bytes= 1-2", "bytes=1 -2",
		"bytes=1-\t2", "bytes=,0-", "bytes=0-,", "bytes=99999999999999999999-", "bytes=-99999999999999999999", "bytes=", "bytes"}
	for _, size := range []int{0, 1, 10} {
		content := strings.Repeat("x", size)
		for _, rng := range ranges {
			for _, ir := range []string{"", date, `"etag"`, `W/"etag"`, "garbage"} {
				req := httptest.NewRequest(http.MethodGet, "/file/x", nil)
				if rng != "" {
					req.Header.Set("Range", rng)
				}
				if ir != "" {
					req.Header.Set("If-Range", ir)
				}
				n := planDownload(req, int64(size), modtime)
				rec := httptest.NewRecorder()
				http.ServeContent(rec, req, "", modtime, strings.NewReader(content))
				if rec.Code != http.StatusOK && rec.Code != http.StatusPartialContent {
					t.Errorf("size %d, Range %q, If-Range %q: %d (Skirl sends the whole file or one range)", size, rng, ir, rec.Code)
					continue
				}
				if int64(rec.Body.Len()) != n || strings.HasPrefix(rec.Header().Get("Content-Type"), "multipart/") {
					t.Errorf("size %d, Range %q, If-Range %q: counted %d, sent %d (%d %s)", size, rng, ir, n, rec.Body.Len(), rec.Code, rec.Header().Get("Content-Type"))
				}
			}
		}
	}
}

// XSS1, the safety net: an answer of a file stops at what was counted,
// should ServeContent ever send more; an error answer is not cut.
func TestXSS1_AnswerStopsAtTheCount(t *testing.T) {
	rec := httptest.NewRecorder()
	w := &countedBody{ResponseWriter: rec, left: 5}
	w.WriteHeader(http.StatusPartialContent)
	if n, err := w.Write([]byte("0123456789")); n != 5 || err == nil || !w.trimmed || rec.Body.String() != "01234" {
		t.Fatalf("wrote %d %v %q", n, err, rec.Body)
	}
	if n, err := w.Write([]byte("x")); n != 0 || err == nil {
		t.Fatalf("after the count: %d %v", n, err)
	}
	rec = httptest.NewRecorder()
	e := &countedBody{ResponseWriter: rec, left: 0}
	http.Error(e, "invalid range", http.StatusRequestedRangeNotSatisfiable)
	if e.trimmed || !strings.Contains(rec.Body.String(), "invalid range") {
		t.Fatalf("an error answer was cut: %q", rec.Body)
	}
}

// XSS4: the ntfy streams return publisher text from Skirl's own origin with
// a type a browser runs as a classic script when nothing forbids sniffing:
// GET /{topic}/raw was text/plain without X-Content-Type-Options, so
// <script src="/t/raw?poll=1"> ran the topic's messages as JavaScript,
// which the page's script-src ('self', from default-src) allowed. Proven
// in a browser by web/e2e/reader.spec.ts (XSS4). Attacker 2, given any
// HTML injection; defence in depth. Passing means: every stream answer says
// nosniff, so a browser refuses it as a script (every other kind of answer:
// internal/server TestXSS4_NoAnswerMaySniff).
func TestSEC1_XSS4_RawStreamIsAScriptGadget(t *testing.T) {
	hs := newHarness(t)
	hs.publish("t", "window.pwned = 1", nil)
	for _, f := range []string{"raw", "json", "sse"} {
		rec := hs.do(http.MethodGet, "/t/"+f+"?poll=1", "", nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", f, rec.Code, rec.Body)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET /t/%s?poll=1: Content-Type %q, X-Content-Type-Options %q (want nosniff); body %q",
				f, rec.Header().Get("Content-Type"), got, rec.Body.String())
		}
	}
}
