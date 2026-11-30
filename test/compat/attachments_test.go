// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// Attachments (docs.ntfy.sh/publish/#attachments; docs/specs/M6b.md,
// section 1). Both servers run with a 1 MiB file limit.

const attachmentLimit = 1 << 20

const pngFile = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89"

// filePath is the path of an attachment's url, to fetch from this server.
func filePath(t *testing.T, m map[string]any) string {
	t.Helper()
	a, _ := m["attachment"].(map[string]any)
	u, _ := a["url"].(string)
	i := strings.Index(u, "/file/")
	if i < 0 {
		t.Fatalf("attachment url %q", u)
	}
	return u[i:]
}

func TestAttachmentUpload(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, h := range []map[string]string{{"X-Filename": "cat.png"}, {"Filename": "cat.png"}, {"file": "cat.png"}, {"f": "cat.png"}} {
		r := do(t, http.MethodPut, "/"+tp, pngFile, h)
		m := r.json(t)
		a, _ := m["attachment"].(map[string]any)
		if r.status != 200 || m["message"] != "You received a file: cat.png" || a["name"] != "cat.png" || a["type"] != "image/png" ||
			a["size"] != float64(len(pngFile)) || a["expires"].(float64) <= m["time"].(float64) {
			t.Fatalf("%v: %d %v", h, r.status, m)
		}
		if got := do(t, http.MethodGet, filePath(t, m), "", nil); got.status != 200 || got.body != pngFile {
			t.Fatalf("%v: fetch %d", h, got.status)
		}
	}
	// The query parameter, a caption and a default name.
	m := do(t, http.MethodPut, "/"+tp+"?filename=q.png", pngFile, map[string]string{"X-Message": "a caption", "Title": "T"}).json(t)
	if m["message"] != "a caption" || m["title"] != "T" || m["attachment"].(map[string]any)["name"] != "q.png" {
		t.Fatalf("query: %v", m)
	}
	m = do(t, http.MethodPut, "/"+tp, pngFile, nil).json(t)
	if m["attachment"].(map[string]any)["name"] != "attachment.png" {
		t.Fatalf("default name: %v", m)
	}
	// A short text with a file name is a file too.
	m = do(t, http.MethodPut, "/"+tp, "hello file", map[string]string{"Filename": "note.txt"}).json(t)
	if a := m["attachment"].(map[string]any); a["name"] != "note.txt" || a["type"] != "text/plain; charset=utf-8" || a["size"] != float64(10) {
		t.Fatalf("text file: %v", m)
	}
	// Polls and streams carry it the same way.
	poll := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", nil)
	if !strings.Contains(poll.body, `"name":"note.txt"`) {
		t.Fatalf("poll: %s", poll.body)
	}
}

func TestAttachmentNotUTF8(t *testing.T) {
	t.Parallel()
	m := do(t, http.MethodPost, "/"+topic(t), "ab\xffcd", nil).json(t)
	a, _ := m["attachment"].(map[string]any)
	if m["message"] != "You received a file: attachment.txt" || a["name"] != "attachment.txt" || a["size"] != float64(5) ||
		!strings.HasPrefix(a["type"].(string), "text/plain") {
		t.Fatalf("%v", m)
	}
}

func TestAttachmentLink(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, c := range []struct {
		header         map[string]string
		path, body     string
		name, url, msg string
	}{
		{map[string]string{"X-Attach": "https://example.com/files/report.pdf"}, "/" + tp, "see file", "report.pdf", "https://example.com/files/report.pdf", "see file"},
		{map[string]string{"Attach": "https://example.com"}, "/" + tp, "x", "attachment", "https://example.com", "x"},
		{map[string]string{"a": "https://example.com/x.jpg", "f": "mine.jpg"}, "/" + tp, "x", "mine.jpg", "https://example.com/x.jpg", "x"},
		{nil, "/" + tp + "?attach=https://example.com/a.png&filename=b.png&message=hi", "", "b.png", "https://example.com/a.png", "hi"},
	} {
		m := do(t, http.MethodPost, c.path, c.body, c.header).json(t)
		want := map[string]any{"name": c.name, "url": c.url}
		if a, _ := m["attachment"].(map[string]any); !sameJSON(a, want) || m["message"] != c.msg {
			t.Errorf("%v %s: %v", c.header, c.path, m)
		}
	}
	m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"j","attach":"https://example.com/j.png","filename":"jj.png"}`, nil).json(t)
	if a, _ := m["attachment"].(map[string]any); !sameJSON(a, map[string]any{"name": "jj.png", "url": "https://example.com/j.png"}) {
		t.Errorf("JSON: %v", m)
	}
	for _, bad := range []string{"ftp://example.com/x", "notaurl"} {
		wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"X-Attach": bad}), 400, 40013)
	}
	wantError(t, do(t, http.MethodPost, "/", `{"topic":"`+tp+`","attach":"file:///etc/passwd"}`, nil), 400, 40013)
}

func TestAttachmentLimit(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	wantError(t, do(t, http.MethodPut, "/"+tp, strings.Repeat("z", attachmentLimit+1), map[string]string{"Filename": "big.bin"}), 413, 41301)
	if m := do(t, http.MethodPut, "/"+tp, strings.Repeat("z", attachmentLimit/2), map[string]string{"Filename": "ok.bin"}).json(t); m["attachment"] == nil {
		t.Fatalf("half the limit: %v", m)
	}
}

func TestAttachmentNotFound(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/file/abcdefabcdef.png", "/file/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png", "/file/x"} {
		wantError(t, do(t, http.MethodGet, p, "", nil), 404, 40401)
	}
}

// skirl-differs: a file id is 32 characters of base32 (160 random bits),
// not the 12-character message id, and the file is kept 7 days, not 3
// hours (never longer than its topic keeps the message).
func TestAttachmentIDAndExpiry(t *testing.T) {
	skirlDiffers(t, "file ids of 160 bits; files kept 7 days")
	t.Parallel()
	m := do(t, http.MethodPut, "/"+topic(t), pngFile, map[string]string{"Filename": "a.png"}).json(t)
	p := filePath(t, m)
	id, _, _ := strings.Cut(strings.TrimPrefix(p, "/file/"), ".")
	if len(id) != 32 || id == m["id"] {
		t.Fatalf("id %q", id)
	}
	if got := m["attachment"].(map[string]any)["expires"].(float64) - m["time"].(float64); got != 7*24*3600 {
		t.Fatalf("kept %v seconds", got)
	}
}

// skirl-differs: only pictures, mp4, mp3 and PDF are served inline; any
// other file downloads as application/octet-stream, and every file comes
// with nosniff, a sandbox policy and Cross-Origin-Resource-Policy. ntfy
// always sends Content-Disposition: attachment, and HTML as text/plain.
// Range requests work (ntfy answers the whole file).
func TestAttachmentServing(t *testing.T) {
	skirlDiffers(t, "inline only for safe types; octet-stream otherwise; sandboxed; ranges")
	t.Parallel()
	tp := topic(t)
	png := do(t, http.MethodPut, "/"+tp, pngFile, map[string]string{"Filename": "a.png"}).json(t)
	html := do(t, http.MethodPut, "/"+tp, "<!doctype html><script>alert(1)</script>", map[string]string{"Filename": "evil.html"}).json(t)
	for _, c := range []struct {
		m         map[string]any
		typ, disp string
	}{{png, "image/png", "inline; filename=a.png"}, {html, "application/octet-stream", "attachment; filename=evil.html"}} {
		r := do(t, http.MethodGet, filePath(t, c.m), "", nil)
		for k, want := range map[string]string{"Content-Type": c.typ, "Content-Disposition": c.disp, "X-Content-Type-Options": "nosniff",
			"Content-Security-Policy": "sandbox; default-src 'none'", "Cross-Origin-Resource-Policy": "same-site"} {
			if got := r.header.Get(k); got != want {
				t.Errorf("%s: %s %q, want %q", c.typ, k, got, want)
			}
		}
	}
	r := do(t, http.MethodGet, filePath(t, png), "", map[string]string{"Range": "bytes=0-7"})
	if r.status != 206 || r.body != pngFile[:8] {
		t.Fatalf("range: %d", r.status)
	}
}

// sameJSON compares two decoded JSON objects.
func sameJSON(a, b map[string]any) bool { return reflect.DeepEqual(a, b) }
