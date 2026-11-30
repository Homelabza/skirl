// SPDX-License-Identifier: AGPL-3.0-only

package funcref

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// The guide's worked example and its function table (docs/help/templates.md)
// are what the engine does: the template gives the result shown, and each
// example gives what the table says.

const guide = "docs/help/templates.md"

// block is the fenced block after a marker comment.
func block(t *testing.T, doc, marker string) string {
	t.Helper()
	_, after, ok := strings.Cut(doc, "<!-- "+marker+" -->")
	if !ok {
		t.Fatalf("%s: no <!-- %s --> marker", guide, marker)
	}
	m := regexp.MustCompile("(?s)```[a-z]*\n(.*?)\n```").FindStringSubmatch(after)
	if m == nil {
		t.Fatalf("%s: no code block after <!-- %s -->", guide, marker)
	}
	return m[1]
}

func readGuide(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", guide))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheTemplateGuidesExampleGivesWhatItSays(t *testing.T) {
	doc := readGuide(t)
	body, src, want := block(t, doc, "example-body"), block(t, doc, "example-template"), block(t, doc, "example-result")
	f, err := tmpl.ParseFile(src)
	if err != nil {
		t.Fatalf("the guide's template: %v", err)
	}
	e := tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable})
	r, err := e.Begin(context.Background(), []byte(body), http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out, err := r.File("kuma", f, nil, "")
	if err != nil {
		t.Fatalf("rendering the guide's template: %v", err)
	}
	got := fmt.Sprintf("Title: %s\nMessage: %s\nPriority: %s\nTags: %s\nLink: %s\nSequence id: %s",
		out.Title, out.Message, out.Priority, strings.Join(out.Tags, ","), out.Click, out.SequenceID)
	if got != want {
		t.Fatalf("the guide says\n%s\nthe engine gives\n%s", want, got)
	}
}

func TestTheTemplateGuidesFunctionTableIsRight(t *testing.T) {
	doc := readGuide(t)
	body := block(t, doc, "example-body")
	_, table, ok := strings.Cut(doc, "<!-- example-functions -->")
	if !ok {
		t.Fatal("no <!-- example-functions --> marker")
	}
	row := regexp.MustCompile("^\\| `([^`]+)`[^|]*\\| `(.+)` \\| `(.*)` \\|$")
	e := tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable})
	n := 0
	for line := range strings.SplitSeq(table, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		m := row.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n++
		example, want := strings.ReplaceAll(m[2], `\|`, "|"), strings.ReplaceAll(m[3], `\|`, "|")
		r, err := e.Begin(context.Background(), []byte(body), http.Header{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Inline("example", example)
		r.Close()
		if err != nil || got != want {
			t.Errorf("%s: %s gives %q (%v), the guide says %q", m[1], example, got, err, want)
		}
	}
	if n < 8 {
		t.Fatalf("found %d rows in the function table, want the eight to ten people use", n)
	}
}
