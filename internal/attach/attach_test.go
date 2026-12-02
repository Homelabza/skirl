// SPDX-License-Identifier: AGPL-3.0-only

package attach

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

type clock struct{ t atomic.Int64 }

func (c *clock) now() time.Time      { return time.Unix(c.t.Load(), 0) }
func (c *clock) add(d time.Duration) { c.t.Add(int64(d / time.Second)) }

type fixture struct {
	s     *Service
	st    *store.SQLite
	ws    int64
	topic store.Topic
	dir   string
	clock *clock
	lim   settings.Messages
}

func newFixture(t *testing.T, change func(*settings.Messages)) *fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "skirl.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.DefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topic, _, err := st.CreateTopic(ctx, store.Topic{WorkspaceID: ws.ID, Name: "files", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	u := store.User{WorkspaceID: ws.ID, Username: "ann", PasswordHash: "h", Role: store.RoleMember, CreatedAt: 1}
	if err := st.CreateUser(ctx, &u); err != nil {
		t.Fatal(err)
	}
	ann = Owner{UserID: u.ID}
	f := &fixture{st: st, ws: ws.ID, topic: topic, dir: filepath.Join(t.TempDir(), "attachments"), clock: &clock{}, lim: settings.DefaultMessages()}
	f.clock.t.Store(1_800_000_000)
	if change != nil {
		change(&f.lim)
	}
	f.s, err = New(Config{Dir: f.dir, Store: st, WorkspaceID: ws.ID, Limits: func() settings.Messages { return f.lim }, Now: f.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// ann is the fixture's user (set by newFixture).
var ann Owner

// store saves and commits a file with a stored message, as a publish does.
func (f *fixture) store(t *testing.T, o Owner, body []byte) *Upload {
	t.Helper()
	ctx := context.Background()
	u, err := f.s.Save(ctx, o, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	id := "m" + u.ID[:11]
	expires := f.clock.now().Add(f.lim.AttachmentExpiry).Unix()
	if err := f.s.Commit(ctx, u, o, 0, id, "file."+u.Ext, expires, true); err != nil {
		t.Fatal(err)
	}
	m := &store.Message{ID: id, WorkspaceID: f.ws, TopicID: f.topic.ID, Time: f.clock.now().Unix(), Expires: expires + 3600, Body: "x"}
	if err := f.st.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	return u
}

// files lists what is in the directory.
func (f *fixture) files(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestDetectAndServeAs(t *testing.T) {
	for _, c := range []struct {
		name, head, typ, ext string
		inline               bool
	}{
		{"png", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "image/png", "png", true},
		{"jpeg", "\xff\xd8\xff\xe0\x00\x10JFIF", "image/jpeg", "jpg", true},
		{"gif", "GIF89a\x01\x00", "image/gif", "gif", true},
		{"pdf", "%PDF-1.7\n", "application/pdf", "pdf", true},
		{"html", "<!doctype html><script>alert(1)</script>", "text/html; charset=utf-8", "html", false},
		{"svg with script", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, "text/plain; charset=utf-8", "txt", false},
		{"svg with a declaration", `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, "text/xml; charset=utf-8", "xml", false},
		{"xml", `<?xml version="1.0"?><a/>`, "text/xml; charset=utf-8", "xml", false},
		{"text", "hello", "text/plain; charset=utf-8", "txt", false},
		{"unknown binary", "\x00\x01\x02\x03", "application/octet-stream", "bin", false},
		// A picture with HTML after its header is a picture: shown as one,
		// never read as a page.
		{"polyglot", "\x89PNG\r\n\x1a\n<html><script>alert(1)</script></html>", "image/png", "png", true},
	} {
		typ := Detect([]byte(c.head))
		if typ != c.typ || Ext(typ) != c.ext || Inline(typ) != c.inline {
			t.Errorf("%s: %q .%s inline %v; want %q .%s inline %v", c.name, typ, Ext(typ), Inline(typ), c.typ, c.ext, c.inline)
		}
	}
}

// SECURITY.md, "Built in" (docs/security/claims.md): pictures (PNG, JPEG,
// GIF, WebP), MP4, MP3 and PDF open in the browser, everything else is a
// download. A type added to inline must be named there too.
func TestOnlyTheDocumentedTypesOpenInTheBrowser(t *testing.T) {
	heads := map[string]string{
		"image/png":       "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR",
		"image/jpeg":      "\xff\xd8\xff\xe0\x00\x10JFIF",
		"image/gif":       "GIF89a\x01\x00",
		"image/webp":      "RIFF\x00\x00\x00\x00WEBPVP8 ",
		"video/mp4":       "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom",
		"audio/mpeg":      "ID3\x03\x00\x00\x00\x00\x00\x00",
		"application/pdf": "%PDF-1.7\n",
	}
	for typ, head := range heads {
		if got := Detect([]byte(head)); got != typ || !Inline(got) {
			t.Errorf("%s: detected %q, inline %v", typ, got, Inline(got))
		}
	}
	if len(inline) != len(heads) {
		t.Errorf("%d types open in the browser, SECURITY.md names %d: %v", len(inline), len(heads), inline)
	}
	// Other media a browser could show are downloads: BMP, WebM, an icon,
	// Ogg, WAV.
	for _, head := range []string{"BM\x00\x00", "\x1a\x45\xdf\xa3", "\x00\x00\x01\x00", "OggS\x00", "RIFF\x00\x00\x00\x00WAVEfmt "} {
		if typ := Detect([]byte(head)); Inline(typ) {
			t.Errorf("%q (%s) opens in the browser", head, typ)
		}
	}
}

func TestSaveCommitOpen(t *testing.T) {
	f := newFixture(t, nil)
	u := f.store(t, ann, []byte("\x89PNG\r\n\x1a\nrest"))
	if len(u.ID) != IDLen || !ValidID(u.ID) || u.Type != "image/png" || u.Size != 12 {
		t.Fatalf("upload %+v", u)
	}
	row, fh, err := f.s.Open(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = fh.Close()
	if row.Owner != ann.Key() || row.UserID != ann.UserID || row.Name != "file.png" {
		t.Fatalf("row %+v", row)
	}
	// Named by the id only: nothing the publisher sent reaches the disk.
	if got := f.files(t); len(got) != 1 || got[0] != u.ID {
		t.Fatalf("files %v", got)
	}
}

func TestRefusedUploadLeavesNothing(t *testing.T) {
	f := newFixture(t, func(m *settings.Messages) { m.FileSizeLimit = 100 << 10 })
	_, err := f.s.Save(context.Background(), ann, bytes.NewReader(make([]byte, 300<<10)))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
	if got := f.files(t); len(got) != 0 {
		t.Fatalf("left behind: %v", got)
	}
	// Nothing stays reserved either: a file within the limit still fits.
	f.store(t, ann, make([]byte, 90<<10))
}

func TestConcurrentUploadsStayWithinTheTotals(t *testing.T) {
	const each = 40 << 10
	f := newFixture(t, func(m *settings.Messages) { m.VisitorSizeLimit = 200 << 10; m.TotalSizeLimit = 300 << 10 })
	var ok, refused atomic.Int32
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			o := ann
			if i%2 == 1 {
				o = Owner{Addr: netip.MustParseAddr("192.0.2.7")}
			}
			u, err := f.s.Save(context.Background(), o, bytes.NewReader(make([]byte, each)))
			switch {
			case errors.Is(err, ErrTooLarge):
				refused.Add(1)
			case err != nil:
				t.Error(err)
			default:
				if err := f.s.Commit(context.Background(), u, o, 0, "x"+u.ID[:11], "f", f.clock.now().Add(time.Hour).Unix(), false); err != nil {
					t.Error(err)
				}
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	mine, total, err := f.st.FileUsage(context.Background(), f.ws, ann.Key(), f.clock.now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if total > 300<<10 || mine > 200<<10 || int(ok.Load()) != len(f.files(t)) || ok.Load()+refused.Load() != 12 || ok.Load() != 7 {
		t.Fatalf("%d stored, %d refused; ann %d, total %d, on disk %d", ok.Load(), refused.Load(), mine, total, len(f.files(t)))
	}
}

func TestSweep(t *testing.T) {
	f := newFixture(t, func(m *settings.Messages) { m.AttachmentExpiry = time.Hour })
	ctx := context.Background()
	keep := f.store(t, ann, []byte("keep"))     // expires in an hour
	orphan := f.store(t, ann, []byte("orphan")) // its message is deleted below
	f.clock.add(30 * time.Minute)
	gone := f.store(t, ann, []byte("expires later"))
	// A message deleted (say with its topic): its file is an orphan, served
	// no more at once, removed once it is an hour old.
	if _, err := f.st.DeleteExpired(ctx, f.clock.now().Unix()+10*24*3600); err != nil { // every message
		t.Fatal(err)
	}
	// A file on disk with no row, and an upload abandoned mid-way.
	_ = os.WriteFile(filepath.Join(f.dir, newID()), []byte("stray"), 0o600)
	_ = os.WriteFile(filepath.Join(f.dir, ".upload-123"), []byte("half"), 0o600)
	if _, _, err := f.s.Open(ctx, orphan.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an orphan is served: %v", err)
	}

	f.clock.add(31 * time.Minute) // keep expired, orphan an hour old, gone not yet
	for _, name := range f.files(t) {
		old := f.clock.now().Add(-2 * time.Hour)
		_ = os.Chtimes(filepath.Join(f.dir, name), old, old)
	}
	if err := f.s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(f.files(t), " ")
	if strings.Contains(got, keep.ID) || strings.Contains(got, orphan.ID) || strings.Contains(got, ".upload-") || len(f.files(t)) != 1 || !strings.Contains(got, gone.ID) {
		t.Fatalf("after the sweep: %s (keep %s, gone %s, orphan %s)", got, keep.ID, gone.ID, orphan.ID)
	}
	if ids, _ := f.st.FileIDs(ctx); len(ids) != 1 || !ids[gone.Key] { // the rows hold keys
		t.Fatalf("rows %v", ids)
	}
}

// A file's id is its link's only secret: the log names a file by its first
// 6 characters, in the message and in the error (docs/specs/T3.md, item 2).
func TestLogNamesFilesByTheirStart(t *testing.T) {
	f := newFixture(t, func(m *settings.Messages) { m.AttachmentExpiry = time.Hour })
	var buf bytes.Buffer
	f.s.log = slog.New(slog.NewTextHandler(&buf, nil))
	u := f.store(t, ann, []byte("expires"))
	// Something removing it cannot remove: a directory with a file in it.
	path := filepath.Join(f.dir, u.ID)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.clock.add(2 * time.Hour)
	if err := f.s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	log := buf.String()
	if !strings.Contains(log, "could not remove an attachment") || strings.Contains(log, u.ID[:7]) || !strings.Contains(log, u.ID[:6]+"…") {
		t.Fatalf("log: %s", log)
	}
	if got := LogID(u.ID); got != u.ID[:6]+"…" {
		t.Fatalf("LogID %q", got)
	}
	if got := LogID("abc"); got != "abc…" {
		t.Fatalf("LogID of a short one %q", got)
	}
}

func TestDailyDownloadVolume(t *testing.T) {
	f := newFixture(t, func(m *settings.Messages) { m.VisitorDailyBytes = 1000 })
	if f.s.AllowDownload("a1", 600) != nil || f.s.AllowDownload("a2", 600) != nil {
		t.Fatal("first downloads refused")
	}
	if err := f.s.AllowDownload("a1", 600); !errors.Is(err, ErrBandwidth) {
		t.Fatalf("over the volume: %v", err)
	}
	f.clock.add(24 * time.Hour)
	if f.s.AllowDownload("a1", 600) != nil {
		t.Fatal("the next day is refused")
	}
}

func TestOwnerKeys(t *testing.T) {
	for o, want := range map[Owner]string{
		{UserID: 7}: "u7",
		{Addr: netip.MustParseAddr("198.51.100.4")}:         "a198.51.100.4/32",
		{Addr: netip.MustParseAddr("2001:db8:1:2:3:4:5:6")}: "a2001:db8:1:2::/64",
		{Addr: netip.MustParseAddr("::ffff:198.51.100.4")}:  "a198.51.100.4/32",
	} {
		if got := o.Key(); got != want {
			t.Errorf("%+v: %s, want %s", o, got, want)
		}
	}
}

// SEC4 (CodeQL go/path-injection at Open's os.Open). A file's path is made
// from the link a request names (/file/<id>, /api/v1/files/<id>) only after
// ValidID has passed it, in Open and before it in serveFile; ValidID takes
// IDLen characters of the id's alphabet and nothing else, so no separator,
// dot, NUL or other byte filepath.Join reads or cleans can be in it, at any
// place, and no other length; a valid id's path is a file directly in the
// folder. ValidID used to decode the id as base32 instead, which skips CR
// and LF and takes a last 0xff for NoPadding's pad: 31 letters and a line
// feed passed (no traversal, but not an id either).
func TestSEC4_ValidIDTakesTheAlphabetOnly(t *testing.T) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	if strings.ContainsAny(alphabet, "/\\.\x00") {
		t.Fatal("the alphabet holds a separator, a dot or a NUL")
	}
	for b := range 256 {
		want := strings.IndexByte(alphabet, byte(b)) >= 0
		for i := range IDLen {
			id := []byte(strings.Repeat("a", IDLen))
			id[i] = byte(b)
			if got := ValidID(string(id)); got != want {
				t.Errorf("byte %#02x at %d: ValidID %v, want %v", b, i, got, want)
				break
			}
		}
	}
	for n := range 3 * IDLen {
		if n != IDLen && ValidID(strings.Repeat("a", n)) {
			t.Errorf("ValidID takes %d characters", n)
		}
	}
	dir := t.TempDir()
	s := &Service{dir: dir}
	ids := []string{strings.Repeat("a", IDLen), strings.Repeat("7", IDLen)}
	for range 100 {
		ids = append(ids, newID())
	}
	for _, id := range ids {
		p := s.path(id)
		if !ValidID(id) || filepath.Dir(p) != dir || filepath.Base(p) != id || filepath.Clean(p) != p {
			t.Errorf("%q: ValidID %v, path %q, not a file directly in %q", id, ValidID(id), p, dir)
		}
	}
}
