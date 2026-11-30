// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	mpw "mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

const pngHead = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00"

// upload publishes body as a file and returns the message and the /file/ path.
func (hs *harness) upload(topic, body string, h map[string]string) (map[string]any, string) {
	hs.t.Helper()
	rec := hs.do(http.MethodPut, "/"+topic, body, h)
	if rec.Code != 200 {
		hs.t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	m := decode(hs.t, rec.Body.Bytes())
	a, _ := m["attachment"].(map[string]any)
	u, _ := a["url"].(string)
	_, p, _ := strings.Cut(u, "://")
	_, p, _ = strings.Cut(p, "/")
	return m, "/" + p
}

func TestFileServing(t *testing.T) {
	hs := newHarness(t)
	for _, c := range []struct {
		name, body, typ, disposition string
	}{
		{"cat.png", pngHead, "image/png", `inline; filename=cat.png`},
		{"evil.html", "<!doctype html><script>alert(document.cookie)</script>", "application/octet-stream", `attachment; filename=evil.html`},
		{"x.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, "application/octet-stream", `attachment; filename=x.svg`},
		{"x.xml", `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`, "application/octet-stream", `attachment; filename=x.xml`},
		// A picture that is also a page is served as the picture, and
		// sandboxed: it can never run as Skirl.
		{"poly.png", pngHead + "<html><script>alert(1)</script></html>", "image/png", `inline; filename=poly.png`},
		{"script.js", "alert(1)", "application/octet-stream", `attachment; filename=script.js`},
	} {
		m, path := hs.upload("files", c.body, map[string]string{"Filename": c.name})
		if !strings.HasPrefix(path, "/file/") || len(path) < len("/file/")+32 {
			t.Fatalf("%s: url %v", c.name, m["attachment"])
		}
		rec := hs.do(http.MethodGet, path, "", map[string]string{"Cookie": "skirl_session=abc"})
		h := rec.Header()
		if rec.Code != 200 || rec.Body.String() != c.body {
			t.Fatalf("%s: %d", c.name, rec.Code)
		}
		for k, want := range map[string]string{
			"Content-Type": c.typ, "Content-Disposition": c.disposition, "X-Content-Type-Options": "nosniff",
			"Content-Security-Policy": "sandbox; default-src 'none'", "Cross-Origin-Resource-Policy": "same-site",
		} {
			if h.Get(k) != want {
				t.Errorf("%s: %s = %q, want %q", c.name, k, h.Get(k), want)
			}
		}
		if h.Get("Set-Cookie") != "" {
			t.Errorf("%s: a cookie was set", c.name)
		}
	}
}

func TestFileRangeAndErrors(t *testing.T) {
	hs := newHarness(t)
	body := strings.Repeat("0123456789", 100)
	_, path := hs.upload("files", body, map[string]string{"Filename": "digits.txt"})
	rec := hs.do(http.MethodGet, path, "", map[string]string{"Range": "bytes=10-19"})
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "0123456789" || rec.Header().Get("Content-Range") != "bytes 10-19/1000" {
		t.Fatalf("range: %d %q %s", rec.Code, rec.Body, rec.Header().Get("Content-Range"))
	}
	if head := hs.do(http.MethodHead, path, "", nil); head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "1000" {
		t.Fatalf("head: %d %v", head.Code, head.Header())
	}
	// The extension in the link does not matter; the id does.
	if r := hs.do(http.MethodGet, strings.TrimSuffix(path, ".txt")+".png", "", nil); r.Code != 200 || r.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("other extension: %d %s", r.Code, r.Header().Get("Content-Type"))
	}
	for _, p := range []string{"/file/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png", "/file/short.png", "/file/"} {
		assertError(t, hs.do(http.MethodGet, p, "", nil), 404, 40401)
	}
	// POST takes the update route, and file is a reserved topic name.
	assertError(t, hs.do(http.MethodPost, path, "x", nil), 400, 40010)
}

func TestAttachmentLimits(t *testing.T) {
	hs := newHarness(t)
	m := settings.DefaultMessages()
	m.FileSizeLimit, m.VisitorDailyBytes = 8<<10, 10<<10 // 5 KB + 1 KB fit, another 5 KB does not
	if err := hs.h.settings.SetMessages(t.Context(), m, "test"); err != nil {
		t.Fatal(err)
	}
	assertError(t, hs.do(http.MethodPut, "/files", strings.Repeat("x", 9<<10), map[string]string{"Filename": "big.bin"}), 413, 41301)
	if entries, _ := os.ReadDir(hs.h.attach.Dir()); len(entries) != 0 {
		t.Fatalf("a refused upload left %d files", len(entries))
	}
	_, path := hs.upload("files", strings.Repeat("y", 5<<10), map[string]string{"Filename": "ok.bin"})
	if r := hs.do(http.MethodGet, path, "", nil); r.Code != 200 {
		t.Fatalf("first download: %d", r.Code)
	}
	if r := hs.do(http.MethodGet, path, "", map[string]string{"Range": "bytes=0-1023"}); r.Code != 206 {
		t.Fatalf("a range within the volume: %d", r.Code)
	}
	assertError(t, hs.do(http.MethodGet, path, "", nil), 429, 42905)
	if r := hs.do(http.MethodHead, path, "", nil); r.Code != 200 {
		t.Fatalf("HEAD counts nothing: %d", r.Code)
	}
}

func TestAttachmentWireAndText(t *testing.T) {
	hs := newHarness(t)
	m, _ := hs.upload("files", pngHead, nil)
	a := m["attachment"].(map[string]any)
	if m["message"] != "You received a file: attachment.png" || a["name"] != "attachment.png" || a["type"] != "image/png" ||
		a["size"] != float64(len(pngHead)) || a["expires"] != float64(testNow.Add(7*24*time.Hour).Unix()) {
		t.Fatalf("upload %v", m)
	}
	// A caption, and a binary body that is not valid UTF-8.
	m, _ = hs.upload("files", pngHead, map[string]string{"Filename": "c.png", "X-Message": "a caption"})
	if m["message"] != "a caption" {
		t.Fatalf("caption %v", m)
	}
	m, _ = hs.upload("files", "ab\xffcd", nil)
	if m["attachment"].(map[string]any)["name"] != "attachment.txt" {
		t.Fatalf("non-UTF-8 %v", m)
	}
	// A link elsewhere: name and url only.
	for h, want := range map[string]map[string]any{
		"https://example.com/files/report.pdf": {"name": "report.pdf", "url": "https://example.com/files/report.pdf"},
		"https://example.com":                  {"name": "attachment", "url": "https://example.com"},
	} {
		r := hs.do(http.MethodPost, "/files", "see file", map[string]string{"X-Attach": h})
		got := decode(t, r.Body.Bytes())
		if !mapsEqual(got["attachment"].(map[string]any), want) || got["message"] != "see file" {
			t.Errorf("%s: %v", h, got)
		}
	}
	// A short topic keeps the file only as long as the message.
	hs.publish("brief", "x", nil)
	_ = hs.api(http.MethodPatch, "/api/v1/topics/brief", `{"retention_days":1}`, hs.adminSession())
	m, _ = hs.upload("brief", pngHead, nil)
	if m["attachment"].(map[string]any)["expires"] != m["expires"] {
		t.Fatalf("file outlives its message: %v", m)
	}
}

func TestFilesGoWithTheirTopic(t *testing.T) {
	hs := newHarness(t)
	_, path := hs.upload("doomed", pngHead, map[string]string{"Filename": "a.png"})
	if r := hs.do(http.MethodGet, path, "", nil); r.Code != 200 {
		t.Fatalf("before: %d", r.Code)
	}
	if r := hs.api(http.MethodDelete, "/api/v1/topics/doomed", "", hs.adminSession()); r.Code != 204 {
		t.Fatalf("delete: %d", r.Code)
	}
	assertError(t, hs.do(http.MethodGet, path, "", nil), 404, 40401)
}

// multipart builds the composer's form: fields, then the file.
func formBody(t *testing.T, fields map[string]string, filename, content string) (string, string) {
	t.Helper()
	var b strings.Builder
	mw := mpw.NewWriter(&b)
	for _, k := range []string{"topic", "title", "message", "priority", "tags", "markdown"} {
		if v, ok := fields[k]; ok {
			_ = mw.WriteField(k, v)
		}
	}
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	return b.String(), mw.FormDataContentType()
}

func TestComposeWithAFile(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	post := func(body, ct string, h map[string]string) *httptest.ResponseRecorder {
		all := map[string]string{"Content-Type": ct, "Authorization": ""}
		for k, v := range h {
			all[k] = v
		}
		return hs.do(http.MethodPost, "/api/v1/messages", body, all)
	}
	body, ct := formBody(t, map[string]string{"topic": "pics", "title": "Front door", "message": "Someone at the door", "priority": "4"}, "door.png", pngHead)
	rec := post(body, ct, admin)
	m := decode(t, rec.Body.Bytes())
	a, _ := m["attachment"].(map[string]any)
	if rec.Code != 200 || m["title"] != "Front door" || m["priority"] != float64(4) || a["name"] != "door.png" || a["type"] != "image/png" {
		t.Fatalf("compose: %d %s", rec.Code, rec.Body)
	}
	// The web app gets a path on this server, fetched with its session
	// (SEC3 AUTHZ7: /api/v1/files/ checks it may read the topic now).
	if u, _ := a["url"].(string); !strings.HasPrefix(u, "/api/v1/files/") {
		t.Fatalf("url %v", a["url"])
	}
	if r := hs.api(http.MethodGet, a["url"].(string), "", admin); r.Code != 200 || r.Body.String() != pngHead {
		t.Fatalf("fetch: %d", r.Code)
	}
	// The same message reaches ntfy clients with an absolute link.
	poll := hs.do(http.MethodGet, "/pics/json?poll=1", "", bearer(hs.adminToken))
	if !strings.Contains(poll.Body.String(), `"url":"http://example.com/file/`) {
		t.Fatalf("poll %s", poll.Body)
	}

	// The right to send is checked before the file is stored.
	_, tok := hs.member("sam", auth.NewUser{NoTopicCreation: true})
	_ = tok
	body, ct = formBody(t, map[string]string{"topic": "pics"}, "x.png", pngHead)
	before, _ := os.ReadDir(hs.h.attach.Dir())
	assertError(t, post(body, ct, hs.session("sam")), 403, 40301)
	if after, _ := os.ReadDir(hs.h.attach.Dir()); len(after) != len(before) {
		t.Fatal("a refused compose stored its file")
	}
	// Over the file size: refused, nothing left.
	ms := settings.DefaultMessages()
	ms.FileSizeLimit = 1 << 10
	_ = hs.h.settings.SetMessages(t.Context(), ms, "test")
	body, ct = formBody(t, map[string]string{"topic": "pics"}, "big.bin", strings.Repeat("z", 4<<10))
	assertError(t, post(body, ct, admin), 413, 41301)
	if after, _ := os.ReadDir(hs.h.attach.Dir()); len(after) != len(before) {
		t.Fatal("a refused upload left a file")
	}
	// No file part: a plain message.
	body, ct = formBody(t, map[string]string{"topic": "pics", "message": "text only"}, "", "")
	if r := post(body, ct, admin); r.Code != 200 || decode(t, r.Body.Bytes())["attachment"] != nil {
		t.Fatalf("no file: %d %s", r.Code, r.Body)
	}
	// From another site: refused before anything is read.
	body, ct = formBody(t, map[string]string{"topic": "pics"}, "x.png", pngHead)
	h := map[string]string{"Origin": "https://evil.example"}
	for k, v := range admin {
		h[k] = v
	}
	if r := post(body, ct, h); r.Code != 403 {
		t.Fatalf("cross-origin: %d", r.Code)
	}
}

func TestMessageSettingsInTheConsole(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	got := decode(t, hs.api(http.MethodGet, "/api/v1/admin/settings", "", admin).Body.Bytes())["messages"].(map[string]any)
	want := map[string]any{"file_size_limit": float64(15 << 20), "total_size_limit": float64(5 << 30), "visitor_size_limit": float64(100 << 20),
		"visitor_daily_download": float64(500 << 20), "attachment_expiry_hours": float64(168), "max_delay_hours": float64(72), "load_external_images": false}
	if !mapsEqual(got, want) {
		t.Fatalf("defaults %v", got)
	}
	body := `{"messages":{"file_size_limit":1024,"total_size_limit":4096,"visitor_size_limit":2048,"visitor_daily_download":8192,"attachment_expiry_hours":3,"max_delay_hours":24,"load_external_images":false}}`
	if r := hs.api(http.MethodPatch, "/api/v1/admin/settings", body, admin); r.Code != 200 {
		t.Fatalf("patch: %d %s", r.Code, r.Body)
	}
	// In force at once: a 2 KB file is now too large.
	assertError(t, hs.do(http.MethodPut, "/files", strings.Repeat("x", 2048), map[string]string{"Filename": "f"}), 413, 41301)
	m, _ := hs.upload("files", "small", map[string]string{"Filename": "s.txt"})
	if m["attachment"].(map[string]any)["expires"] != float64(testNow.Add(3*time.Hour).Unix()) {
		t.Fatalf("expiry %v", m["attachment"])
	}
	for _, bad := range [][2]string{
		{`"file_size_limit":1024`, `"file_size_limit":0`},
		{`"attachment_expiry_hours":3`, `"attachment_expiry_hours":0`},
		{`"max_delay_hours":24`, `"max_delay_hours":721`},
	} {
		assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", strings.Replace(body, bad[0], bad[1], 1), admin), 400, 40077)
	}
	hs.member("sam", auth.NewUser{})
	assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", body, hs.session("sam")), 403, 40301)
}

// A person's files stay with their messages after the person is deleted
// (docs/specs/T3.md, item 13), through the hourly sweep, until they expire.
func TestFilesStayWhenTheirSenderIsDeleted(t *testing.T) {
	hs := newHarness(t)
	u, tok := hs.member("ann", auth.NewUser{})
	hs.publish("shared", "made by the admin", nil)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "shared").ID, u.ID, store.Grant{CanRead: true, CanPublish: true})
	rec := hs.do(http.MethodPut, "/shared", pngHead, map[string]string{"Filename": "a.png", "Authorization": "Bearer " + tok})
	url := decode(t, rec.Body.Bytes())["attachment"].(map[string]any)["url"].(string)
	path := url[strings.Index(url, "/file/"):]
	if r := hs.do(http.MethodGet, path, "", nil); r.Code != 200 {
		t.Fatalf("before: %d", r.Code)
	}
	if r := hs.api(http.MethodDelete, "/api/v1/users/"+num(u.ID), "", hs.adminSession()); r.Code != 204 {
		t.Fatalf("delete: %d %s", r.Code, r.Body)
	}
	if err := hs.h.attach.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := hs.do(http.MethodGet, path, "", nil); r.Code != 200 || !strings.HasPrefix(r.Body.String(), "\x89PNG") {
		t.Fatalf("after deleting ann: %d %q", r.Code, r.Body.String())
	}
}

// docs/specs/M6b.md, section 8: the web app learns the setting from /me.
func TestExternalImagesInMe(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	if me := decode(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", admin).Body.Bytes()); me["load_external_images"] != false || me["username"] == nil {
		t.Fatalf("off: %v", me)
	}
	body := `{"messages":{"file_size_limit":1024,"total_size_limit":4096,"visitor_size_limit":2048,"visitor_daily_download":8192,"attachment_expiry_hours":3,"max_delay_hours":24,"load_external_images":true}}`
	if r := hs.api(http.MethodPatch, "/api/v1/admin/settings", body, admin); r.Code != 200 {
		t.Fatalf("patch: %d %s", r.Code, r.Body)
	}
	if me := decode(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", admin).Body.Bytes()); me["load_external_images"] != true {
		t.Fatalf("on: %v", me)
	}
}

// A long file name is shortened at a character boundary, with "…" before
// its ending, which it keeps (docs/specs/T3.md, D12).
func TestLongFileNameKeepsItsEnding(t *testing.T) {
	for _, c := range []struct{ in, suffix string }{
		{"a" + strings.Repeat("é", 150) + ".pdf", "é….pdf"},
		{strings.Repeat("x", 300), "x…"},
		{"a" + strings.Repeat("é", 150), "é…"},
	} {
		got := safeFileName(c.in)
		if len(got) > maxFileName || !strings.HasSuffix(got, c.suffix) || strings.ContainsRune(got, '�') {
			t.Errorf("%d bytes in: %d bytes out, ends %q", len(c.in), len(got), got[max(0, len(got)-12):])
		}
	}
	if got := safeFileName("short.pdf"); got != "short.pdf" {
		t.Errorf("short: %q", got)
	}
}
