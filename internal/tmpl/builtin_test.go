// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

var update = flag.Bool("update", false, "rewrite testdata/builtin_cases.json's expectations from what the templates render")

// builtinCase is a row of testdata/builtin_cases.json: a payload as a tool
// sends it (body, headers, the sender's ?events=) and exactly what the
// built-in template makes of it (docs/specs/M6c.md, section 3). A row with
// Request takes its body and headers from that file under testdata: a
// request recorded from a real tool, or published by its makers
// (testdata/recorded; their licences are in THIRD_PARTY_NOTICES.md).
type builtinCase struct {
	Name    string            `json:"name"`
	Preset  string            `json:"preset"`
	Source  string            `json:"source,omitempty"`
	Request string            `json:"request,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Events  string            `json:"events,omitempty"`
	Body    json.RawMessage   `json:"body,omitempty"`
	Want    builtinWant       `json:"want"`
}

// recorded is a file under testdata/recorded.
type recorded struct {
	Source  string            `json:"source"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

// load fills in a row's request from its file.
func (c builtinCase) load() (builtinCase, error) {
	if c.Request == "" {
		return c, nil
	}
	if !fs.ValidPath(c.Request) || !strings.HasPrefix(c.Request, "recorded/") {
		return c, fmt.Errorf("request %q is not under testdata/recorded", c.Request)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(c.Request)))
	if err != nil {
		return c, err
	}
	var r recorded
	if err := json.Unmarshal(raw, &r); err != nil {
		return c, fmt.Errorf("%s: %w", c.Request, err)
	}
	c.Headers, c.Body = r.Headers, r.Body
	return c, nil
}

type builtinWant struct {
	Dropped    bool     `json:"dropped,omitempty"`
	Event      string   `json:"event,omitempty"`
	Title      string   `json:"title,omitempty"`
	Message    string   `json:"message,omitempty"`
	Priority   string   `json:"priority,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Click      string   `json:"click,omitempty"`
	SequenceID string   `json:"sequence_id,omitempty"`
	Actions    []Action `json:"actions,omitempty"`
}

func TestBuiltins(t *testing.T) {
	raw, err := os.ReadFile("testdata/builtin_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []builtinCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	seen := map[string]bool{}
	for i, c := range cases {
		f, _, ok := Builtin(c.Preset)
		if !ok {
			t.Fatalf("%s: no built-in %q", c.Name, c.Preset)
		}
		seen[c.Preset] = true
		full, err := c.load()
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		got, err := renderCase(e, f, full)
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		if *update {
			cases[i].Want = got
			continue
		}
		if !reflect.DeepEqual(got, c.Want) {
			g, _ := json.MarshalIndent(got, "", "  ")
			w, _ := json.MarshalIndent(c.Want, "", "  ")
			t.Errorf("%s:\n--- got\n%s\n--- want\n%s", c.Name, g, w)
		}
	}
	for _, n := range BuiltinNames() {
		// generic, wazuh and docker have corpora of their own (corpus_test.go).
		if !seen[n] && n != "generic" && n != "wazuh" && n != "docker" {
			t.Errorf("no case for the built-in %s", n)
		}
	}
	if *update {
		b, _ := json.MarshalIndent(cases, "", " ")
		if err := os.WriteFile("testdata/builtin_cases.json", append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func renderCase(e *Engine, f *File, c builtinCase) (builtinWant, error) {
	h := http.Header{}
	for k, v := range c.Headers {
		h.Set(k, v)
	}
	on, err := f.Selected(c.Events)
	if err != nil {
		return builtinWant{}, err
	}
	r, err := e.Begin(context.Background(), c.Body, h)
	if err != nil {
		return builtinWant{}, err
	}
	defer r.Close()
	out, err := r.File(c.Preset, f, on, "")
	if errors.Is(err, ErrDropped) {
		return builtinWant{Dropped: true, Event: r.Event()}, nil
	}
	if err != nil {
		return builtinWant{}, err
	}
	return builtinWant{Event: out.Event, Title: out.Title, Message: out.Message, Priority: out.Priority, Tags: out.Tags,
		Click: out.Click, SequenceID: out.SequenceID, Actions: out.Actions}, nil
}

// Every built-in parses, and its source is what ParseFile reads.
func TestBuiltinsParse(t *testing.T) {
	want := []string{"alertmanager", "discord", "docker", "generic", "gitea", "github", "gitlab", "grafana", "slack", "wazuh"}
	if !slices.Equal(BuiltinNames(), want) {
		t.Fatalf("%v", BuiltinNames())
	}
	for _, n := range append(BuiltinNames(), "forgejo", "auto") {
		f, src, ok := Builtin(n)
		if !ok || f == nil || !strings.Contains(src, "message:") {
			t.Errorf("%s", n)
		}
		if _, err := New(Funcs{Map: funcs.Map, Printable: funcs.Printable}).CheckFile(f); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}

// "new" is the address of the new-template page, so no template may have it.
func TestValidNameRefusesNew(t *testing.T) {
	if err := ValidName("new"); err == nil || !strings.Contains(err.Error(), "new template") {
		t.Errorf("ValidName(new) = %v", err)
	}
	for _, ok := range []string{"news", "new-alerts", "renew"} {
		if err := ValidName(ok); err != nil {
			t.Errorf("ValidName(%s) = %v", ok, err)
		}
	}
}
