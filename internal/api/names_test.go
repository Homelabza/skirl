// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// SEC1 XSS5, the API side (SEC3): a name people choose holds no control
// character, line break or bidirectional override, on every route that sets
// one, the ntfy account route included, with the answer every other bad name
// gets (400 40093). A name stored before keeps working: the token still
// signs in, and changing something else about it leaves it alone. The
// proving test is cmd/skirl's TestSEC1_XSS5_CLITokenListPrintsTerminalEscapes.
func TestXSS5_APIRefusesControlCharactersInNames(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	ann, annTok := hs.member("ann", auth.NewUser{})
	annSess := hs.session("ann")
	hs.publish("t", "x", nil)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for _, bad := range []string{"ci\x1b]52;c;ZWNobyBoaQ==\x07", "two\nlines", "tab\there", "cr\rx", "\u202egnp.exe", "csi\u009b2J", "del\x7f", "sep\u2028x", "\u2066iso"} {
		assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":`+q(bad)+`,"can_read":true}`, annSess), 400, 40093)
		assertError(t, hs.api(http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10), `{"display_name":`+q(bad)+`}`, admin), 400, 40093)
		assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/t", `{"display_name":`+q(bad)+`}`, admin), 400, 40093)
		assertError(t, hs.do(http.MethodPost, "/v1/account/token", `{"label":`+q(bad)+`}`, basicAuth("ann", "ann-password")), 400, 40093)
	}
	// Printable Unicode is a name like any other.
	for _, good := range []string{"Zoë's 👩\u200d💻 laptop", "مرحبا", "日本語", "a \"quoted\" \\ name"} {
		if rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":`+q(good)+`,"can_read":true,"password":"ann-password"}`, annSess); rec.Code != 201 {
			t.Errorf("%q refused: %d %s", good, rec.Code, rec.Body)
		}
	}
	// A token named so before SEC3 still works, and changing its expiry
	// keeps its name.
	toks, err := hs.store.ListTokens(t.Context(), hs.ws, ann.ID)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, tk := range toks {
		if tk.Name == "t" { // the one hs.member made, annTok
			id = tk.ID
		}
	}
	old := "old\x1b[2K\nname"
	if _, err := hs.store.UpdateToken(t.Context(), hs.ws, id, store.TokenChange{Name: &old}); err != nil {
		t.Fatal(err)
	}
	if rec := hs.do(http.MethodPost, "/anns", "still works", bearer(annTok)); rec.Code != 200 {
		t.Errorf("a token with an old name: %d %s", rec.Code, rec.Body)
	}
	rec := hs.api(http.MethodPost, "/api/v1/tokens/"+strconv.FormatInt(id, 10)+"/rotate", `{"password":"ann-password"}`, annSess)
	if rec.Code/100 != 2 || decode(t, rec.Body.Bytes())["name"] != old {
		t.Errorf("rotating it keeps its name: %d %s", rec.Code, rec.Body)
	}
	// A person's old name shown stays when something else changes.
	if _, err := hs.store.UpdateUser(t.Context(), hs.ws, ann.ID, store.UserChange{DisplayName: &old}); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api(http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10), `{"can_create_topics":false}`, admin); rec.Code != 200 {
		t.Errorf("changing something else: %d %s", rec.Code, rec.Body)
	}
	if u, _ := hs.store.UserByName(t.Context(), hs.ws, "ann"); u.DisplayName != old {
		t.Errorf("the old name shown changed: %q", u.DisplayName)
	}
}
