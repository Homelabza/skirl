// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// Every push the server sends, as it sends it, written to the web app's
// fixture web/src/api/fixtures/pushLinks.json. web/tools/appLinks.test.ts
// hands each to the service worker's own code, taps every notification and
// button it shows, and resolves every address that opens (and each
// declarative push's navigate, which Safari opens itself) against the
// app's routes, as it does the server checks' links (SEC3, E1). A Navigate
// added here without a case below fails this test.

var updateLinks = flag.Bool("update-links", false, "rewrite web/src/api/fixtures/pushLinks.json from the push payloads")

const pushLinksFixture = "../../web/src/api/fixtures/pushLinks.json"

// The origin the web app's tests use (web/src/sw/fakes.ts).
const fixtureOrigin = "https://notify.example.com"

type pushCase struct {
	Case    string          `json:"case"`
	Payload json.RawMessage `json:"payload"`
}

type pushLinksFile struct {
	Note  string     `json:"_"`
	Cases []pushCase `json:"cases"`
}

func pushCases(t *testing.T) []pushCase {
	t.Helper()
	var out []pushCase
	add := func(name string, b []byte, err error) {
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, pushCase{Case: name, Payload: json.RawMessage(b)})
	}
	token := "AAAAAAAAAAAAAAAAAAAAAA"
	full := &store.Message{
		ID: "hL8eRu7zKp2Q", TopicID: 3, Topic: "alerts", Time: 1_795_669_999, Title: "Disk 3: reallocated sectors rising", Body: "SMART attribute 5 went from 8 to 24.",
		Priority: 4, Tags: []string{"warning"},
		// ntfy's click address: the app shows it on the message; tapping the notification opens the message.
		Click: "https://nas.example.com/storage",
		Actions: json.RawMessage(`[{"id":"v1","action":"view","label":"Open the NAS","url":"https://nas.example.com/"},` +
			`{"id":"h1","action":"http","label":"Silence","url":"https://alerts.example.com/silence","method":"POST"}]`),
		Attachment: &store.Attachment{Name: "graph.png", Type: "image/png", FileID: "f1", Ext: "png"},
	}
	p := MessagePayload(full, fixtureOrigin, token, 3)
	b, err := Fit(&p)
	add("a message with a click address, a view action, an http action and a picture", b, err)
	plain := &store.Message{ID: "aB3dE5fG7hJ9", TopicID: 4, Topic: "backups", Time: 1_795_669_000, Body: "pve-01 → offsite. 14 VMs, no errors.", SequenceID: "nightly"}
	p = MessagePayload(plain, fixtureOrigin, token, 0)
	b, err = Fit(&p)
	add("a message without a title, in a sequence", b, err)
	p = TestPayload(fixtureOrigin, token, 0, 1_795_669_999)
	b, err = Fit(&p)
	add("a test notification (Send a test)", b, err)
	b, err = withdrawalPayload([]Withdrawn{{Tag: Tag(3, "hL8eRu7zKp2Q"), Time: 1_795_669_999, Why: "deleted"}, {Tag: Tag(4, "nightly"), Time: 1_795_669_000, Why: "cleared"}})
	add("a withdrawal (deleted and cleared)", b, err)
	return out
}

// navigateLiterals finds every address the package's code gives a
// notification to open: the string literals in each Navigate field of a
// Notification literal, and in each assignment to a Navigate field.
func navigateLiterals(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	lits := func(e ast.Expr) []string {
		var out []string
		ast.Inspect(e, func(n ast.Node) bool {
			if s, ok := n.(*ast.BasicLit); ok && s.Kind == token.STRING {
				v, _ := strconv.Unquote(s.Value)
				out = append(out, v)
			}
			return true
		})
		return out
	}
	found := map[string][]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok && id.Name == "Navigate" {
					found[f] = append(found[f], strings.Join(lits(x.Value), ""))
				}
			case *ast.AssignStmt:
				for i, l := range x.Lhs {
					if s, ok := l.(*ast.SelectorExpr); ok && s.Sel.Name == "Navigate" && i < len(x.Rhs) {
						found[f] = append(found[f], strings.Join(lits(x.Rhs[i]), ""))
					}
				}
			}
			return true
		})
	}
	return found
}

func TestEveryPushAddressIsInTheWebFixture(t *testing.T) {
	cases := pushCases(t)
	var navigates []string
	for _, c := range cases {
		var p Payload
		if err := json.Unmarshal(c.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if n := p.Notification.Navigate; n != "" {
			if !strings.HasPrefix(n, fixtureOrigin+"/") {
				t.Errorf("%s: navigate %q is not on this server", c.Case, n)
			}
			navigates = append(navigates, strings.TrimPrefix(n, fixtureOrigin))
		}
	}
	found := navigateLiterals(t)
	if len(found) == 0 {
		t.Fatal("found no Navigate in the package's code: the search is broken")
	}
	for f, paths := range found {
		for _, path := range paths {
			if path == "" {
				t.Errorf("%s: a Navigate with no literal path: write its path as a literal so this test can find its case", f)
				continue
			}
			covered := false
			for _, n := range navigates {
				covered = covered || strings.HasPrefix(n, path)
			}
			if !covered {
				t.Errorf("%s: Navigate %q is in the code but no case in pushCases sends it", f, path)
			}
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(pushLinksFile{
		Note:  "Every push the server sends, as it sends it: internal/push/links_test.go writes it (go test ./internal/push -run PushAddress -update-links). web/tools/appLinks.test.ts taps each in the service worker and resolves every address it opens.",
		Cases: cases,
	}); err != nil {
		t.Fatal(err)
	}
	want := buf.Bytes()
	if *updateLinks {
		if err := os.WriteFile(pushLinksFixture, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(pushLinksFixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is not what the server sends; run go test ./internal/push -run PushAddress -update-links\nwant:\n%s", pushLinksFixture, want)
	}
}
