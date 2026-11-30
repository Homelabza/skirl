// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// A corpus is real payloads, each as a tool sends it, with where it came
// from (docs/specs/T1b.md, sections 1 and 3): testdata/generic/ for the
// generic template, testdata/wazuh/ for wazuh. Each is rendered through
// its built-in and compared with the snapshot beside it, which was read by
// eye (go test ./internal/tmpl -run Corpus -update rewrites it).

// corpusFile is one payload: JSON in body, or anything else in body_text.
type corpusFile struct {
	Tool        string `json:"tool"`
	Kind        string `json:"kind"`
	Source      string `json:"source"`
	Retrieved   string `json:"retrieved"`
	Note        string `json:"note"`
	ContentType string `json:"content_type"`
	// Events is the ?events= it was sent with (empty: the template's defaults).
	Events   string          `json:"events,omitempty"`
	Body     json.RawMessage `json:"body,omitempty"`
	BodyText string          `json:"body_text,omitempty"`
}

// snapshot is what a built-in made of a payload.
type snapshot struct {
	Tool       string   `json:"tool"`
	Kind       string   `json:"kind"`
	Dropped    string   `json:"dropped,omitempty"`
	Event      string   `json:"event,omitempty"`
	Title      string   `json:"title"`
	Message    string   `json:"message"`
	Priority   string   `json:"priority"`
	Tags       []string `json:"tags,omitempty"`
	Click      string   `json:"click,omitempty"`
	SequenceID string   `json:"sequence_id,omitempty"`
}

// The generic template: at least 15 tools (docs/specs/T1b.md, section 1).
func TestGenericCorpus(t *testing.T) { runCorpus(t, "generic", 15, 15) }

// The wazuh template: at least 8 real alerts of different kinds, from a
// running manager (docs/specs/T1b.md, section 3).
func TestWazuhCorpus(t *testing.T) { runCorpus(t, "wazuh", 1, 8) }

// The docker template: every kind the Docker companion sends, made by its
// rules from real events (docs/specs/T1c.md).
func TestDockerCorpus(t *testing.T) { runCorpus(t, "docker", 1, 8) }

func runCorpus(t *testing.T, preset string, minTools, minFiles int) {
	dir := filepath.Join("testdata", preset)
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	f, _, ok := Builtin(preset)
	if !ok {
		t.Fatalf("no built-in %s", preset)
	}
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	got := map[string]snapshot{}
	tools := map[string]bool{}
	for _, path := range files {
		name := filepath.Base(path)
		if name == "snapshots.json" {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var c corpusFile
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Tool == "" || c.Source == "" {
			t.Errorf("%s: say which tool and where the payload came from", name)
		}
		tools[c.Tool] = true
		body := []byte(c.Body)
		if c.BodyText != "" {
			body = []byte(c.BodyText)
		}
		got[name] = renderCorpus(t, e, f, preset, c, body)
	}
	if len(tools) < minTools || len(got) < minFiles {
		t.Errorf("%d tools and %d payloads in %s, want at least %d and %d", len(tools), len(got), dir, minTools, minFiles)
	}
	snaps := filepath.Join(dir, "snapshots.json")
	if *update {
		b, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile(snaps, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(snaps)
	if err != nil {
		t.Fatalf("%v (go test ./internal/tmpl -run Corpus -update writes it)", err)
	}
	var want map[string]snapshot
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(got))
	for n := range got {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !reflect.DeepEqual(got[n], want[n]) {
			g, _ := json.MarshalIndent(got[n], "", "  ")
			w, _ := json.MarshalIndent(want[n], "", "  ")
			t.Errorf("%s:\n--- got\n%s\n--- want\n%s", n, g, w)
		}
	}
	for n := range want {
		if _, ok := got[n]; !ok {
			t.Errorf("snapshot of %s, which is not in %s", n, dir)
		}
	}
}

func renderCorpus(t *testing.T, e *Engine, f *File, preset string, c corpusFile, body []byte) snapshot {
	t.Helper()
	h := http.Header{}
	if c.ContentType != "" {
		h.Set("Content-Type", c.ContentType)
	}
	begin := e.Begin
	if f.AnyBody {
		begin = e.BeginAny
	}
	r, err := begin(context.Background(), body, h)
	if err != nil {
		t.Fatalf("%s %s: %v", c.Tool, c.Kind, err)
	}
	defer r.Close()
	on, err := f.Selected(c.Events)
	if err != nil {
		t.Fatal(err)
	}
	s := snapshot{Tool: c.Tool, Kind: c.Kind}
	out, err := r.File(preset, f, on, "")
	if errors.Is(err, ErrDropped) {
		s.Dropped = r.Event()
		return s
	}
	if err != nil {
		t.Fatalf("%s %s: %v", c.Tool, c.Kind, err)
	}
	s.Event, s.Title, s.Message, s.Priority, s.Tags, s.Click, s.SequenceID = out.Event, out.Title, out.Message, out.Priority, out.Tags, out.Click, out.SequenceID
	// Never one line of raw JSON, never empty, never over the limit.
	if strings.TrimSpace(s.Message) == "" {
		t.Errorf("%s %s: an empty message", c.Tool, c.Kind)
	}
	if m := strings.TrimSpace(s.Message); (strings.HasPrefix(m, "{") || strings.HasPrefix(m, "[")) && json.Valid([]byte(m)) {
		t.Errorf("%s %s: the message is raw JSON: %.80s", c.Tool, c.Kind, m)
	}
	if len(s.Title) > MaxMessageBytes || len(s.Message) > MaxMessageBytes {
		t.Errorf("%s %s: over %d bytes", c.Tool, c.Kind, MaxMessageBytes)
	}
	return s
}
