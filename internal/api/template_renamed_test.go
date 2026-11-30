// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
)

// docs/specs/T4.md, item 4: the templates the upgrade renamed (migration
// 0015 writes templates.renamed.<old> = <new>) are listed with the
// templates until an admin dismisses the note, for every admin at once.
func TestRenamedTemplatesNotedUntilDismissed(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	admin := hs.adminSession()
	for k, v := range map[string]string{"templates.renamed.auto": "auto-saved", "templates.renamed.forgejo": "forgejo-saved-2"} {
		if err := hs.store.SetSetting(ctx, hs.ws, k, v); err != nil {
			t.Fatal(err)
		}
	}
	renamed := func() string {
		t.Helper()
		rec := hs.api(http.MethodGet, "/api/v1/admin/templates", "", admin)
		if rec.Code != 200 {
			t.Fatalf("list %d %s", rec.Code, rec.Body)
		}
		r, ok := decode(t, rec.Body.Bytes())["renamed"]
		if !ok {
			t.Fatalf("no renamed in %s", rec.Body)
		}
		return fmt.Sprint(r)
	}
	if got := renamed(); got != "[map[from:auto to:auto-saved] map[from:forgejo to:forgejo-saved-2]]" {
		t.Fatalf("renamed %s", got)
	}
	// Members can neither see nor dismiss it.
	hs.member("ann", auth.NewUser{})
	if rec := hs.api(http.MethodPost, "/api/v1/admin/templates/renamed/dismiss", "", hs.session("ann")); rec.Code != 403 {
		t.Fatalf("member dismiss %d", rec.Code)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/admin/templates/renamed/dismiss", "", admin); rec.Code != 204 {
		t.Fatalf("dismiss %d %s", rec.Code, rec.Body)
	}
	if got := renamed(); got != "[]" {
		t.Fatalf("after dismissing: %s", got)
	}
	// The address does not take the name "renamed" from a template.
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/renamed", `{"message": "x"}`, admin)); r.code != 201 {
		t.Fatalf("put renamed %d %s", r.code, r.body)
	}
	if r := wrap(hs.api(http.MethodDelete, "/api/v1/admin/templates/renamed", "", admin)); r.code != 204 {
		t.Fatalf("delete renamed %d", r.code)
	}
}

// auto and forgejo are refused for a template as new is: the same code,
// and the same kind of sentence the app shows under Name.
func TestAliasNamesRefusedAsNewIs(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	for name, want := range map[string]string{
		"new":     `invalid request: template; "new" is taken by the page for a new template; pick another name`,
		"auto":    `invalid request: template; "auto" is another name for the built-in generic; pick another name, or generic to replace it`,
		"forgejo": `invalid request: template; "forgejo" is another name for the built-in gitea; pick another name, or gitea to replace it`,
	} {
		rec := hs.api(http.MethodPut, "/api/v1/admin/templates/"+name, `{"message": "x"}`, admin)
		assertError(t, rec, 400, 40084)
		if got := decode(t, rec.Body.Bytes())["error"]; got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
