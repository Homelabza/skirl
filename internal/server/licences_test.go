// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// RC1, 1.2: the licences are reachable through the whole server, from a
// browser and from curl, and no ntfy route takes their addresses
// (internal/webui/licences_test.go holds the rest).
func TestServerServesTheLicences(t *testing.T) {
	h := newTestServer(t, t.TempDir()).http.Handler
	for _, file := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md"} {
		want, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, accept := range []string{"text/html,application/xhtml+xml", "*/*"} {
			req := httptest.NewRequest(http.MethodGet, "/licences/"+file, nil)
			req.Header.Set("Accept", accept)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
				t.Errorf("GET /licences/%s (Accept %s): %d %q, %d bytes; want %s", file, accept, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len(), file)
			}
		}
	}
}
