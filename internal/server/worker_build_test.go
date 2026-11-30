// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
)

// The server's worker build is the embedded web app's build.json
// (docs/specs/T5.md, section 2), unknown without one and with --dev-web,
// and GET /api/v1/push/key says it.
func TestServerKnowsItsWorkerBuild(t *testing.T) {
	built := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><title>skirl</title>")},
		"build.json": {Data: []byte(`{"build":"mabc123"}`)},
	}
	dev, _ := url.Parse("http://localhost:5173")
	for _, c := range []struct {
		name string
		cfg  Config
		web  fs.FS
		want string
	}{
		{"embedded", Config{Mode: ModeSelfHosted}, built, "mabc123"},
		{"no build.json", Config{Mode: ModeSelfHosted}, testWeb, ""},
		{"the dev server", Config{Mode: ModeSelfHosted, DevWeb: dev}, built, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.cfg.DataDir, c.cfg.SetupToken = t.TempDir(), testSetupToken
			s, err := New(c.cfg, c.web, discardLogger())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			req := httptest.NewRequest(http.MethodPost, "/api/v1/setup/admin", strings.NewReader(`{"username":"admin","password":"admin-password-long"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Setup-Token", testSetupToken)
			rec := httptest.NewRecorder()
			s.http.Handler.ServeHTTP(rec, req)
			if rec.Code != 201 {
				t.Fatalf("admin: %d %s", rec.Code, rec.Body)
			}
			session := rec.Result().Cookies()[0]
			req = httptest.NewRequest(http.MethodGet, "/api/v1/push/key", nil)
			req.Header.Set("Cookie", session.Name+"="+session.Value)
			rec = httptest.NewRecorder()
			s.http.Handler.ServeHTTP(rec, req)
			var key struct {
				PublicKey   string `json:"public_key"`
				WorkerBuild string `json:"worker_build"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &key); err != nil || rec.Code != 200 || key.PublicKey == "" || key.WorkerBuild != c.want {
				t.Fatalf("push key: %d %s, want worker_build %q", rec.Code, rec.Body, c.want)
			}
		})
	}
}
