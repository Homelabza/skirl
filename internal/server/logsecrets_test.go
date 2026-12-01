// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
)

// lockedBuffer is a log destination the handlers may write to at once.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The secret parts of an address never reach the server's log
// (docs/specs/T3.md, item 2). A file's id, all a download needs, is cut to
// its first 6 characters, in the request line and in an error's; a
// receipt token is left out; the query string (ntfy's ?auth=), headers (a
// token, the setup token) and bodies (a password, a webhook body caught by
// "Listen for a real message") are never logged.
func TestLogKeepsSecretsOut(t *testing.T) {
	var logged lockedBuffer
	const setupToken = "setup-token-not-for-the-log"
	dataDir := t.TempDir()
	s, err := New(Config{DataDir: dataDir, Mode: ModeSelfHosted, SetupToken: setupToken}, testWeb, slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	do := func(method, target, body string, header map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s, want %d", method, target, rec.Code, rec.Body, want)
		}
		return rec
	}

	// The setup token, wrong and right, and the first admin's password.
	admin := `{"username":"admin","password":"admin-password-not-for-the-log"}`
	jsonBody := map[string]string{"Content-Type": "application/json"}
	do(http.MethodPost, "/api/v1/setup/admin", admin, map[string]string{"Content-Type": "application/json", "X-Setup-Token": "a-wrong-setup-guess"}, 403)
	rec := do(http.MethodPost, "/api/v1/setup/admin", admin, map[string]string{"Content-Type": "application/json", "X-Setup-Token": setupToken}, 201)
	session := rec.Result().Cookies()[0]
	ctx := context.Background()
	u, err := s.store.UserByName(ctx, s.ws, "admin")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.auth.CreateToken(ctx, auth.NewToken{UserID: u.ID, Name: "tests", Read: true, Publish: true})
	if err != nil {
		t.Fatal(err)
	}

	// ntfy's ?auth=: a whole Authorization header in the query string.
	authParam := base64.RawURLEncoding.EncodeToString([]byte("Bearer " + tok))
	do(http.MethodPost, "/alerts?auth="+authParam, "first", nil, 200)
	do(http.MethodGet, "/alerts/json?poll=1&auth="+authParam, "", nil, 200)

	// A file, and its link, which on this private topic needs a reader's
	// token besides (SEC3 AUTHZ7): in ?auth=, which the log must not show.
	rec = do(http.MethodPut, "/alerts", "file contents", map[string]string{"Authorization": "Bearer " + tok, "Filename": "notes.txt"}, 200)
	var msg struct {
		Attachment struct{ URL string } `json:"attachment"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &msg); err != nil {
		t.Fatal(err)
	}
	file := msg.Attachment.URL[strings.Index(msg.Attachment.URL, "/file/"):]
	id := strings.TrimSuffix(strings.TrimPrefix(file, "/file/"), ".txt")
	do(http.MethodGet, file+"?auth="+authParam, "", nil, 200)
	do(http.MethodHead, "/file/"+id, "", map[string]string{"Authorization": "Bearer " + tok}, 200)
	// One that cannot be read: the error's line names it the same way.
	path := filepath.Join(dataDir, AttachmentsDir, id)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path); err != nil { // a loop: opening it fails
		t.Fatal(err)
	}
	do(http.MethodGet, file, "", nil, 500)

	// A receipt token, as the service worker posts it, and its report of a
	// step that failed (docs/specs/T5.md, section 2).
	const receipt = "xwzKdrUS-nFx_n9bXpF6og"
	do(http.MethodPost, "/api/v1/receipts/"+receipt, `{"build":"mabc123"}`, jsonBody, 204)
	do(http.MethodPost, "/api/v1/receipts/"+receipt+"/failure", `{"step":"show","error":"TypeError","message":"handler-message-not-for-the-log"}`, jsonBody, 204)

	// A webhook body kept while the topic listens for a real message.
	do(http.MethodPost, "/api/v1/topics/alerts/capture", "", map[string]string{"Cookie": session.String()}, 200)
	do(http.MethodPost, "/alerts?template=generic&auth="+authParam, `{"title":"Disk","api_key":"webhook-body-secret"}`, jsonBody, 200)

	// SEC4: an error that holds a secret is the client's answer, never a
	// line of the log (writeError logs only what is not an API error): a
	// body that is not JSON around a password, and an inline template that
	// fails on the body's secret, which Go's message quotes to the sender.
	do(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"bad-json-password-not-for-the-log"`, jsonBody, 400)
	rec = do(http.MethodPost, "/alerts?template=yes&message="+url.QueryEscape("{{ fail .api_key }}")+"&auth="+authParam, `{"api_key":"template-error-secret"}`, jsonBody, 400)
	if !strings.Contains(rec.Body.String(), "template-error-secret") {
		t.Fatalf("the template's error does not quote the body: %s", rec.Body)
	}

	log := logged.String()
	for name, secret := range map[string]string{
		"setup token": setupToken, "wrong setup token": "a-wrong-setup-guess", "password": "admin-password-not-for-the-log",
		"token": tok, "auth parameter": authParam, "file id": id[:7], "receipt token": receipt[:4],
		"webhook body": "webhook-body-secret", "session": session.Value, "handler message": "handler-message-not-for-the-log",
		"password in a body that is not JSON": "bad-json-password-not-for-the-log", "body a template's error quotes": "template-error-secret",
	} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds the %s %q:\n%s", name, secret, log)
		}
	}
	for _, want := range []string{
		`path=/file/` + id[:6] + `…`, `path=/api/v1/receipts/… `, `path=/api/v1/receipts/…/failure `, `msg="request failed" method=GET path=/file/` + id[:6] + `…`,
		`path=/alerts/json`, `path=/api/v1/setup/admin status=403`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
}
