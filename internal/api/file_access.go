// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// Who may download a file (SEC3, AUTHZ7). A file is part of the message it
// came with, so it goes to whoever may read that message's topic now:
//
//   - A file of a topic anyone may read ("Anyone can read", "Public") goes
//     to anyone with its link, as in ntfy. A link copied out of Skirl
//     cannot be withdrawn while the topic stays open: only deleting the
//     message (or making the topic private) ends it.
//   - Any other file goes only to someone who may read its topic at this
//     moment: on /file/<id> with a password or token (Basic, Bearer or
//     ?auth=, as every ntfy route takes them; ntfy's Android and iOS apps
//     send the account's password with every download from its server),
//     or on /api/v1/files/<id> with the app's session. So a person removed
//     from the topic, disabled or deleted, a revoked token and a signed-out
//     browser get nothing more, links they saw or not. /file/ still never
//     reads the session cookie (its answers carry
//     Access-Control-Allow-Origin: *), and reads no credentials from a
//     page's picture or frame (auth.EmbeddedLoad, as SEC2's XSS3): a
//     message's picture cannot sign its reader in or fail sign-ins in
//     their name.
//   - A notification's picture is fetched by the browser itself, with no
//     credentials: its push carries a link signed by this server that
//     works for as long as the push may wait for the device (at most three
//     days). The key lives only in memory, so after a restart such links
//     stop working; a push still waiting then shows without its picture.
//   - A file whose topic is not known (sent with "Cache: no" before
//     1.0.0-test.13) goes only to admins.

// fileSigner signs the short-lived links of notification pictures.
type fileSigner struct{ key [32]byte }

func newFileSigner() *fileSigner {
	s := &fileSigner{}
	_, _ = rand.Read(s.key[:])
	return s
}

func (s *fileSigner) mac(link string, until int64) string {
	m := hmac.New(sha256.New, s.key[:])
	m.Write([]byte("skirl file link\x00" + link + "\x00" + strconv.FormatInt(until, 10)))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// SignedFilePath is where a stored file is served for until: its path,
// with a signature that only this server (while it runs) can make. For a
// notification's picture (push.Config.ImagePath).
func (h *Handler) SignedFilePath(a *store.Attachment, until time.Time) string {
	if a == nil {
		return ""
	}
	if a.Link == "" {
		return a.Path() // a file this server does not have: 404 either way
	}
	u := until.Unix()
	return a.Path() + "?until=" + strconv.FormatInt(u, 10) + "&sig=" + h.fileLinks.mac(a.Link, u)
}

// signedFor reports whether r carries a signature for link that holds now.
func (h *Handler) signedFor(r *http.Request, link string) bool {
	q := r.URL.Query()
	until, err := strconv.ParseInt(q.Get("until"), 10, 64)
	sig := q.Get("sig")
	if err != nil || sig == "" || until <= h.now().Unix() {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(h.fileLinks.mac(link, until)))
}

type fileReaderKey struct{}

// fileReader is who /api/v1/files/<id> was asked by: the session's person.
func fileReader(r *http.Request) (auth.Identity, bool) {
	id, ok := r.Context().Value(fileReaderKey{}).(auth.Identity)
	return id, ok
}

// fileAccess decides whether f may go to r (serveFile), and answers when
// it may not: 401 (40101) without credentials, 403 (40301) for someone who
// may not read the topic, as a subscription would be answered.
func (h *Handler) fileAccess(w http.ResponseWriter, r *http.Request, link string, f store.File) bool {
	ctx := r.Context()
	t, err := h.store.FileTopic(ctx, h.workspaceID, f.ID)
	known := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, h.log, r, err)
		return false
	}
	if known && auth.PublicAllows(t.Visibility, auth.Read) {
		return true
	}
	if h.signedFor(r, link) {
		return true
	}
	id, ok := fileReader(r)
	if !ok {
		if auth.EmbeddedLoad(r) {
			writeError(w, h.log, r, errUnauthorized) // a page's picture never signs in
			return false
		}
		addr := ratelimit.ClientAddr(r, h.proxy())
		if id, err = h.auth.Ntfy(ctx, r, addr); err != nil {
			h.failedCredentials(w, r, addr, err)
			return false
		}
	}
	switch {
	case id.Anonymous():
		writeError(w, h.log, r, errUnauthorized)
		return false
	case !known && id.Admin():
		return true
	case !known:
		writeError(w, h.log, r, errForbidden)
		return false
	}
	if _, _, err := h.auth.ReadTopic(ctx, id, t.Name); err != nil {
		writeError(w, h.log, r, accessError(err))
		return false
	}
	return true
}

// nativeFile answers GET /api/v1/files/{file}: a file, for the app's
// signed-in person, if they may read its topic now. It is /file/<id>
// (serveFile: the same headers, sandbox and download volume) with the
// session as its reader, so the app's pictures and downloads need no link
// that outlives the person's access.
func (h *Handler) nativeFile(w http.ResponseWriter, r *http.Request, c caller) {
	r2 := r.Clone(context.WithValue(r.Context(), fileReaderKey{}, c.id))
	r2.URL.Path = "/file/" + r.PathValue("file")
	r2.URL.RawPath = ""
	h.serveFile(sessionFile{w}, r2)
}

// sessionFile adjusts serveFile's headers for an answer that read the
// session cookie: no Access-Control-Allow-Origin: *, and never stored by
// the browser (SEC2 DEV2: after Sign out nothing of the person's stays).
type sessionFile struct{ http.ResponseWriter }

func (w sessionFile) fix() {
	w.Header().Del("Access-Control-Allow-Origin")
	w.Header().Set("Cache-Control", "no-store")
}

func (w sessionFile) WriteHeader(code int) {
	w.fix()
	w.ResponseWriter.WriteHeader(code)
}

func (w sessionFile) Write(b []byte) (int, error) {
	w.fix()
	return w.ResponseWriter.Write(b)
}

// nativeFilePath is where the app fetches a stored file: /api/v1/files/
// in place of /file/ (nativeFile).
func nativeFilePath(a *store.Attachment) string {
	return "/api/v1/files/" + strings.TrimPrefix(a.Path(), "/file/")
}
