// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// Every link a server check can produce, written to the web app's fixture
// web/src/api/fixtures/checkLinks.json, which web/tools/appLinks.test.ts
// resolves against the app's routes (web/src/router.tsx) and the query
// parameters each page reads. A check linked to /admin/deliveries, an API
// path, and nothing noticed: a new Link here now needs a case below, and
// its address a page.

var updateLinks = flag.Bool("update-links", false, "rewrite web/src/api/fixtures/checkLinks.json from the checks")

const linksFixture = "../../web/src/api/fixtures/checkLinks.json"

type producedLink struct {
	Check string `json:"check"`
	Case  string `json:"case"`
	Label string `json:"label"`
	To    string `json:"to"`
}

type linksFile struct {
	Note  string         `json:"_"`
	Links []producedLink `json:"links"`
}

// linkCases puts each check in every state that gives it a link.
func linkCases(t *testing.T) []producedLink {
	var out []producedLink
	add := func(name string, c Check) {
		if c.Link == nil {
			t.Fatalf("%s: no link: %+v", name, c)
		}
		out = append(out, producedLink{Check: c.ID, Case: name, Label: c.Link.Label, To: c.Link.To})
	}

	f := newDeliveryFixture(t)
	ann, bob := f.user(t, "ann"), f.user(t, "bob")
	phone, laptop := f.device(t, ann, "Pixel 8"), f.device(t, bob, "Firefox on Linux")
	f.deliver(t, f.message(t, 300), phone, store.DeliveryReceived, 300)
	f.deliver(t, nil, laptop, store.DeliveryFailed, 60)
	add("one device failing", f.check(t))
	f.deliver(t, f.message(t, 30), phone, store.DeliveryFailed, 30)
	add("several devices failing", f.check(t))
	return out
}

// linkLabels finds every Link the server's code writes, by its label: a
// diagnostics Link{...} with a literal Label anywhere under internal/ or cmd/.
func linkLabels(t *testing.T) []string {
	var labels []string
	for _, dir := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok || !isLinkType(file, lit.Type) {
					return true
				}
				label := ""
				for _, e := range lit.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok && identName(kv.Key) == "Label" {
						if s, ok := kv.Value.(*ast.BasicLit); ok && s.Kind == token.STRING {
							label, _ = strconv.Unquote(s.Value)
						}
					}
				}
				if label == "" {
					t.Errorf("%s: a Link without a literal Label: write it as a literal so this test can find its case", p)
				}
				labels = append(labels, label)
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return labels
}

// isLinkType: Link inside this package, diagnostics.Link elsewhere.
func isLinkType(file *ast.File, e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return file.Name.Name == "diagnostics" && x.Name == "Link"
	case *ast.SelectorExpr:
		return identName(x.X) == "diagnostics" && x.Sel.Name == "Link"
	}
	return false
}

func identName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func TestEveryCheckLinkIsInTheWebFixture(t *testing.T) {
	links := linkCases(t)
	labels := linkLabels(t)
	if len(labels) == 0 {
		t.Fatal("found no Link in the server's code: the search is broken")
	}
	for _, l := range labels {
		if !slices.ContainsFunc(links, func(p producedLink) bool { return p.Label == l }) {
			t.Errorf("Link %q is written in the server's code but no case in linkCases produces it", l)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // "&" as itself in the addresses
	enc.SetIndent("", "  ")
	if err := enc.Encode(linksFile{
		Note:  "Every link a server check can produce: internal/diagnostics/links_test.go writes it (go test ./internal/diagnostics -run CheckLink -update-links). web/tools/appLinks.test.ts resolves each in the app.",
		Links: links,
	}); err != nil {
		t.Fatal(err)
	}
	want := buf.Bytes()
	if *updateLinks {
		if err := os.WriteFile(linksFixture, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(linksFixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is not what the checks produce; run go test ./internal/diagnostics -run CheckLink -update-links\nwant:\n%s", linksFixture, want)
	}
}
