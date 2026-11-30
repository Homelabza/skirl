// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"text/template/parse"
	"time"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/tmpl/gotext"
)

// The golden table: each case was published to ntfy v2.38.2 as an inline
// template (Message) with the body, and want is ntfy's answer.
const goldenTable = "../../../test/compat/testdata/template_functions.json"

type goldenCase struct {
	Name     string          `json:"name"`
	Template string          `json:"template"`
	Body     json.RawMessage `json:"body"`
	RawBody  *string         `json:"rawBody"` // sent verbatim instead of body: not JSON
	Want     struct {
		Status  int     `json:"status"`
		Message *string `json:"message"`
		Code    int     `json:"code"`
	} `json:"want"`
}

// TestGoldenTable renders every case of the table with Map through the
// vendored engine, the way ntfy's server renders an inline message, and
// compares with ntfy's answer.
func TestGoldenTable(t *testing.T) {
	data, err := os.ReadFile(goldenTable)
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 500 {
		t.Fatalf("only %d cases", len(cases))
	}
	defer func(l *time.Location) { time.Local = l }(time.Local)
	time.Local = time.UTC // the ntfy container's zone
	for _, c := range cases {
		body := []byte(c.Body)
		if c.RawBody != nil {
			body = []byte(*c.RawBody)
		}
		msg, code := renderLikeNtfy(c.Template, body, 100*time.Millisecond)
		if code == 40055 && c.Want.Code != 40055 {
			// Slower than ntfy was on this machine (the race detector, a
			// busy CI runner): the functions are under test, not the speed.
			t.Logf("%s: timed out, retrying with a longer deadline", c.Name)
			msg, code = renderLikeNtfy(c.Template, body, 10*time.Second)
		}
		switch {
		case c.Want.Status == 200 && code == 0 && c.Want.Message != nil && msg == *c.Want.Message:
		case c.Want.Status == 400 && code == c.Want.Code:
		default:
			want := ""
			if c.Want.Message != nil {
				want = *c.Want.Message
			}
			t.Errorf("%s: template %.200q\n got code %d message %.300q\nwant status %d code %d message %.300q",
				c.Name, c.Template, code, msg, c.Want.Status, c.Want.Code, want)
		}
	}
}

// renderLikeNtfy renders tpl against body as ntfy's renderTemplate does (with
// a deadline of 100 ms in ntfy), then
// applies the two later steps of ntfy's publish path that change a message:
// an empty one becomes "triggered", and invalid UTF-8 and NULs are cleaned. It
// returns the message, or ntfy's error code.
func renderLikeNtfy(tpl string, body []byte, deadline time.Duration) (string, int) {
	if len(tpl) > 32*1024 {
		return "", 40056
	}
	var data any
	if err := json.Unmarshal(bytes.TrimSpace(body), &data); err != nil {
		return "", 40042
	}
	t, err := gotext.New("").Funcs(Map(nil)).PrintCheck(func(v any) error { return CheckPrintable(v) }).Parse(tpl)
	if err != nil {
		return "", 40043
	}
	if len(t.Templates()) > 1 || disallowedNode(t.Root) {
		return "", 40044
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	w := &cappedWriter{limit: 1 << 20}
	if err := t.ExecuteContext(ctx, w, data); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", 40055
		}
		return "", 40045
	}
	out := strings.TrimSpace(strings.ReplaceAll(w.buf.String(), `\n`, "\n"))
	if len(out) > 4096 {
		return "", 40041
	}
	if out == "" {
		out = "triggered"
	}
	if !utf8.ValidString(out) {
		out = strings.ToValidUTF8(out, "�")
	}
	return strings.ReplaceAll(out, "\x00", ""), 0
}

// cappedWriter refuses a write that would take it past limit bytes.
type cappedWriter struct {
	buf   bytes.Buffer
	limit int
}

var errOutputLimit = errors.New("limit reached")

func (w *cappedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		return 0, errOutputLimit
	}
	return w.buf.Write(p)
}

// disallowedNode reports whether the tree holds a {{template}} or {{block}}
// or names call, html, js or urlquery anywhere a function can appear.
func disallowedNode(n parse.Node) bool {
	switch n := n.(type) {
	case *parse.ListNode:
		return n != nil && slices.ContainsFunc(n.Nodes, disallowedNode)
	case *parse.ActionNode:
		return disallowedNode(n.Pipe)
	case *parse.IfNode:
		return disallowedBranch(&n.BranchNode)
	case *parse.RangeNode:
		return disallowedBranch(&n.BranchNode)
	case *parse.WithNode:
		return disallowedBranch(&n.BranchNode)
	case *parse.TemplateNode:
		return true
	case *parse.PipeNode:
		return n != nil && slices.ContainsFunc(n.Cmds, func(c *parse.CommandNode) bool { return disallowedNode(c) })
	case *parse.CommandNode:
		return slices.ContainsFunc(n.Args, disallowedNode)
	case *parse.ChainNode:
		return disallowedNode(n.Node)
	case *parse.IdentifierNode:
		switch n.Ident {
		case "call", "html", "js", "urlquery":
			return true
		}
	}
	return false
}

func disallowedBranch(b *parse.BranchNode) bool {
	return disallowedNode(b.Pipe) || disallowedNode(b.List) || disallowedNode(b.ElseList)
}
