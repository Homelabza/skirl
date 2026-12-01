// SPDX-License-Identifier: AGPL-3.0-only

// Package attach stores and serves the files attached to messages
// (docs/specs/M6b.md, section 1). Files live in <data-dir>/attachments/,
// named by an unguessable id; never by anything the publisher sent.
package attach

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// Errors of Save and Download.
var (
	// ErrTooLarge: the file, the visitor's total or the server's total is
	// over its limit (ntfy: 413 41301).
	ErrTooLarge = errors.New("attachment too large, or the visitor's or the server's total reached")
	// ErrBandwidth: the visitor's daily download volume is spent (ntfy: 429 42905).
	ErrBandwidth = errors.New("daily download volume reached")
)

// idAlphabet is lower-case base32's: no separator, dot or NUL.
const idAlphabet = "abcdefghijklmnopqrstuvwxyz234567"

// idEncoding: lower-case base32 without padding, safe in a URL and a file name.
var idEncoding = base32.NewEncoding(idAlphabet).WithPadding(base32.NoPadding)

// IDLen is the length of a file id: 20 random bytes, 160 bits.
const IDLen = 32

// chunk is how much is reserved against the limits at a time while reading.
const chunk = 64 << 10

// Owner is whom a file counts against.
type Owner struct {
	UserID int64      // 0: anonymous
	Addr   netip.Addr // the client address, for anonymous publishers
}

// Key is the owner as stored: u<user id>, or a<prefix> for an address
// (IPv4 /32, IPv6 /64, as the rate limiter groups visitors).
func (o Owner) Key() string {
	if o.UserID != 0 {
		return "u" + strconv.FormatInt(o.UserID, 10)
	}
	return "a" + AddrKey(o.Addr)
}

// AddrKey groups addresses: IPv4 /32, IPv6 /64.
func AddrKey(a netip.Addr) string {
	a = a.Unmap()
	if !a.IsValid() {
		return "unknown"
	}
	bits := 32
	if a.Is6() {
		bits = 64
	}
	p, _ := a.Prefix(bits)
	return p.String()
}

// Upload is a file saved to disk and not yet tied to a stored message.
// ID is its link, the secret part of its URL and its name on disk; Key
// (store.FileKey of the link) is what the database holds.
type Upload struct {
	ID   string
	Key  string
	Type string
	Ext  string
	Size int64
	path string
	key  string
}

// Service keeps the files.
type Service struct {
	dir    string
	st     store.Store
	ws     int64
	limits func() settings.Messages
	now    func() time.Time
	log    *slog.Logger

	mu       sync.Mutex
	used     map[string]int64 // committed bytes per owner, loaded on first use
	usedAll  int64
	inflight map[string]int64 // reserved by uploads under way
	inAll    int64
	loaded   bool

	dlMu sync.Mutex
	dl   map[string]*volume // per visitor key, today's downloads

	// links finds a file's link (its name here) by its key (SEC2 DATA4):
	// the database holds only the key.
	linkMu sync.RWMutex
	links  map[string]string
}

type volume struct {
	day   string
	bytes int64
}

// Config configures a Service. Limits is read at every upload, so a change
// in Admin → Settings applies at once.
type Config struct {
	Dir         string
	Store       store.Store
	WorkspaceID int64
	Limits      func() settings.Messages
	Now         func() time.Time
	Log         *slog.Logger
}

// New makes the directory (0700) if needed, and learns the links of the
// files in it.
func New(cfg Config) (*Service, error) {
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("attachments: %w", err)
	}
	s := &Service{dir: cfg.Dir, st: cfg.Store, ws: cfg.WorkspaceID, limits: cfg.Limits, now: cfg.Now, log: cfg.Log,
		used: map[string]int64{}, inflight: map[string]int64{}, dl: map[string]*volume{}, links: map[string]string{}}
	entries, err := os.ReadDir(cfg.Dir)
	if err != nil {
		return nil, fmt.Errorf("attachments: %w", quiet(err))
	}
	for _, e := range entries {
		if e.Type().IsRegular() && ValidID(e.Name()) {
			s.links[store.FileKey(e.Name())] = e.Name()
		}
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.limits == nil {
		s.limits = settings.DefaultMessages
	}
	return s, nil
}

// Dir is where the files are.
func (s *Service) Dir() string { return s.dir }

// Limits are the limits in force.
func (s *Service) Limits() settings.Messages { return s.limits() }

func newID() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return idEncoding.EncodeToString(b)
}

// ValidID reports whether id could be a file id: IDLen characters of
// idAlphabet (160 bits, every such text decodes) and nothing else. It is
// what keeps a link a request names from being any other path (Open). Not
// idEncoding.DecodeString: that skips CR and LF, and takes a last 0xff for
// NoPadding's pad.
func ValidID(id string) bool {
	if len(id) != IDLen {
		return false
	}
	for i := range len(id) {
		if strings.IndexByte(idAlphabet, id[i]) < 0 {
			return false
		}
	}
	return true
}

func (s *Service) path(id string) string { return filepath.Join(s.dir, id) }

// reserve takes n bytes from the owner's and the server's allowance.
func (s *Service) reserve(ctx context.Context, key string, n int64) error {
	lim := s.limits()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		_, total, err := s.st.FileUsage(ctx, s.ws, "", s.now().Unix())
		if err != nil {
			return err
		}
		s.usedAll, s.loaded = total, true
	}
	if _, ok := s.used[key]; !ok {
		mine, _, err := s.st.FileUsage(ctx, s.ws, key, s.now().Unix())
		if err != nil {
			return err
		}
		s.used[key] = mine
	}
	if s.used[key]+s.inflight[key]+n > lim.VisitorSizeLimit || s.usedAll+s.inAll+n > lim.TotalSizeLimit {
		return ErrTooLarge
	}
	s.inflight[key] += n
	s.inAll += n
	return nil
}

func (s *Service) release(key string, n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inflight[key] -= n
	s.inAll -= n
	if s.inflight[key] <= 0 {
		delete(s.inflight, key)
	}
}

// Save streams r to a new file, enforcing the file size limit and the
// owner's and server's totals while it reads, and detects the type from
// the content. A refused upload leaves nothing behind. The file counts as
// reserved until Commit or Discard.
func (s *Service) Save(ctx context.Context, o Owner, r io.Reader) (*Upload, error) {
	lim := s.limits()
	u := &Upload{ID: newID(), key: o.Key()}
	u.Key, u.path = store.FileKey(u.ID), s.path(u.ID)
	tmp, err := os.CreateTemp(s.dir, ".upload-*")
	if err != nil {
		return nil, err
	}
	var reserved int64
	fail := func(err error) (*Upload, error) {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		s.release(u.key, reserved)
		return nil, err
	}
	head := make([]byte, 0, 512)
	buf := make([]byte, chunk)
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			if u.Size+int64(n) > lim.FileSizeLimit {
				return fail(ErrTooLarge)
			}
			if err := s.reserve(ctx, u.key, int64(n)); err != nil {
				return fail(err)
			}
			reserved += int64(n)
			if len(head) < cap(head) {
				head = append(head, buf[:min(n, cap(head)-len(head))]...)
			}
			if _, err := tmp.Write(buf[:n]); err != nil {
				return fail(err)
			}
			u.Size += int64(n)
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return fail(rerr)
		}
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		return fail(err)
	}
	if err := os.Rename(tmp.Name(), u.path); err != nil {
		_ = os.Remove(tmp.Name())
		s.release(u.key, reserved)
		return nil, quiet(err)
	}
	s.addLink(u.ID)
	u.Type = Detect(head)
	u.Ext = Ext(u.Type)
	return u, nil
}

// Discard removes an upload that will not be used.
func (s *Service) Discard(u *Upload) {
	if u == nil {
		return
	}
	_ = os.Remove(u.path)
	s.dropLink(u.Key)
	s.release(u.key, u.Size)
}

// Commit records the file for its message, sent to topicID: from now on
// it counts as used rather than reserved. The row holds the file's key,
// not its link; the topic is who may download it (SEC3, AUTHZ7).
func (s *Service) Commit(ctx context.Context, u *Upload, o Owner, topicID int64, messageID, name string, expires int64, cached bool) error {
	f := store.File{ID: u.Key, WorkspaceID: s.ws, MessageID: messageID, Cached: cached, Owner: u.key, UserID: o.UserID,
		Name: name, Type: u.Type, Size: u.Size, Expires: expires, CreatedAt: s.now().Unix(), TopicID: topicID}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.st.InsertFile(ctx, f); err != nil {
		return err
	}
	s.inflight[u.key] -= u.Size
	s.inAll -= u.Size
	if s.inflight[u.key] <= 0 {
		delete(s.inflight, u.key)
	}
	if _, ok := s.used[u.key]; ok {
		s.used[u.key] += u.Size
	}
	s.usedAll += u.Size
	return nil
}

// Remove deletes a committed file whose message could not be stored.
func (s *Service) Remove(ctx context.Context, u *Upload) {
	if err := s.st.DeleteFiles(ctx, []string{u.Key}); err != nil {
		s.log.Warn("could not remove an attachment's row", "file", LogID(u.ID), "err", err)
	}
	_ = os.Remove(u.path)
	s.dropLink(u.Key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.used[u.key]; ok {
		s.used[u.key] -= u.Size
	}
	s.usedAll -= u.Size
}

// Forget is called after a person is deleted. Their files stay with their
// messages (store.DeleteUser moves them off the person's key), so what they
// hold counts against nobody's allowance any more, only the server's total.
func (s *Service) Forget(userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.used, Owner{UserID: userID}.Key())
}

// Open returns the file whose link is link, if it may be served now,
// opened for reading. Its row is found by the link's key.
func (s *Service) Open(ctx context.Context, link string) (store.File, *os.File, error) {
	if !ValidID(link) {
		return store.File{}, nil, store.ErrNotFound
	}
	f, err := s.st.FileByID(ctx, s.ws, store.FileKey(link), s.now().Unix())
	if err != nil {
		return store.File{}, nil, err
	}
	fh, err := os.Open(s.path(link))
	if errors.Is(err, os.ErrNotExist) {
		return store.File{}, nil, store.ErrNotFound
	}
	if err != nil {
		return store.File{}, nil, quiet(err)
	}
	return f, fh, nil
}

// AllowDownload takes n bytes from the visitor's daily download volume.
func (s *Service) AllowDownload(visitor string, n int64) error {
	day := s.now().UTC().Format(time.DateOnly)
	s.dlMu.Lock()
	defer s.dlMu.Unlock()
	v := s.dl[visitor]
	if v == nil || v.day != day {
		v = &volume{day: day}
		s.dl[visitor] = v
	}
	if v.bytes+n > s.limits().VisitorDailyBytes {
		return ErrBandwidth
	}
	v.bytes += n
	return nil
}

// Sweep removes expired files, files whose message is gone, files on disk
// without a row and uploads abandoned for an hour. It runs hourly, and
// after a topic, user or sequence is deleted.
func (s *Service) Sweep(ctx context.Context) error {
	now := s.now()
	dead, err := s.st.DeadFiles(ctx, now.Unix())
	if err != nil {
		return err
	}
	if len(dead) > 0 {
		ids := make([]string, len(dead))
		for i, f := range dead {
			ids[i] = f.ID
		}
		if err := s.st.DeleteFiles(ctx, ids); err != nil {
			return err
		}
		for _, f := range dead {
			link, ok := s.Link(f.ID)
			if !ok {
				continue // not on disk
			}
			if err := os.Remove(s.path(link)); err != nil && !errors.Is(err, os.ErrNotExist) {
				s.log.Warn("could not remove an attachment", "file", LogID(link), "err", quiet(err))
				continue
			}
			s.dropLink(f.ID)
		}
		s.log.Info("attachments removed", "count", len(dead))
	}
	known, err := s.st.FileIDs(ctx)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() || now.Sub(info.ModTime()) < time.Hour {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasPrefix(name, ".upload-"):
			_ = os.Remove(filepath.Join(s.dir, name))
		case ValidID(name) && !known[store.FileKey(name)]: // the rows hold keys
			if err := os.Remove(filepath.Join(s.dir, name)); err == nil {
				s.dropLink(store.FileKey(name))
			}
		}
	}
	// Totals are read again from the rows on the next upload.
	s.mu.Lock()
	s.used, s.loaded = map[string]int64{}, false
	s.mu.Unlock()
	return nil
}

// Detect is the type of a file from its first 512 bytes, never from what
// the publisher said.
func Detect(head []byte) string {
	return http.DetectContentType(head)
}

// inline are the types served for the browser to show; everything else is
// a download.
var inline = map[string]string{
	"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp",
	"video/mp4": "mp4", "audio/mpeg": "mp3", "application/pdf": "pdf",
}

// Inline reports whether a detected type is served inline.
func Inline(typ string) bool {
	_, ok := inline[typ]
	return ok
}

// IsImage reports a type the web app and pushes show as a picture.
func IsImage(typ string) bool {
	return Inline(typ) && strings.HasPrefix(typ, "image/")
}

// Ext is the file name extension for a detected type, as ntfy names them.
func Ext(typ string) string {
	if e, ok := inline[typ]; ok {
		return e
	}
	mt, _, _ := strings.Cut(typ, ";")
	switch strings.TrimSpace(mt) {
	case "text/plain":
		return "txt"
	case "text/html":
		return "html"
	case "text/xml":
		return "xml"
	case "application/zip":
		return "zip"
	case "application/x-gzip":
		return "gz"
	case "application/json":
		return "json"
	}
	return "bin"
}
