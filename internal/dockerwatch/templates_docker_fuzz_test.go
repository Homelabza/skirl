// SPDX-License-Identifier: AGPL-3.0-only

//go:build fuzz

package dockerwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// SEC1 templates review (TMPL): the Docker path end to end. A container a
// stranger controls (its name, image, labels, exit code, health-check
// output) shapes the events the companion reads; the rules turn them into
// notices, which are posted as JSON and rendered on the server with the
// docker built-in (?template=docker). Nothing may panic, and the render
// must end within the deadline (docs/specs/M6c.md:134; 1 s of slack for a
// busy fuzzer).
//
//	go test -tags fuzz -run '^$' -fuzz '^FuzzDockerPayload$' -fuzztime 5m -parallel 2 ./internal/dockerwatch/

type fuzzInspector struct{ info Info }

func (f fuzzInspector) Inspect(string) (Info, bool) { return f.info, true }

func FuzzDockerPayload(f *testing.F) {
	names, _ := filepath.Glob(filepath.Join("testdata", "events", "*.jsonl"))
	for _, n := range names {
		raw, err := os.ReadFile(n) //nolint:gosec // G304: the package's own testdata
		if err == nil {
			f.Add(raw, "Get \"http://localhost/\": dial tcp: connection refused", int64(16<<20))
		}
	}
	f.Add([]byte(`{"Type":"container","Action":"die","Actor":{"ID":"x","Attributes":{"name":"<img src=x>","image":"a","exitCode":"137"}},"timeNano":1}`), "", int64(0))
	e := tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable})
	file, _, ok := tmpl.Builtin("docker")
	if !ok {
		f.Fatal("no docker built-in")
	}
	f.Fuzz(func(t *testing.T, stream []byte, health string, memLimit int64) {
		r := NewRules("fuzz-host", Kinds, fuzzInspector{Info{ImageID: "sha256:1", HasHealth: true, HealthOutput: health, MemoryLimit: memLimit}})
		var notices []Notice
		var last time.Time
		for _, line := range bytes.Split(stream, []byte("\n")) {
			ev, err := ParseEvent(line)
			if err != nil {
				continue
			}
			notices = append(notices, r.Handle(ev)...)
			if w := ev.When(); w.After(last) {
				last = w
			}
		}
		notices = append(notices, r.Tick(last.Add(24*time.Hour))...)
		notices = append(notices, r.Release()...)
		for _, n := range notices {
			body, err := json.Marshal(n)
			if err != nil {
				t.Fatalf("a notice that is not JSON: %v", err)
			}
			done := make(chan string, 1)
			go func() {
				rd, err := e.Begin(context.Background(), body, http.Header{"Content-Type": {"application/json"}})
				if err != nil {
					var te *tmpl.Error
					if errors.As(err, &te) && te.Code == tmpl.CodeBodyTooLarge {
						done <- ""
						return
					}
					done <- "Begin: " + err.Error()
					return
				}
				defer rd.Close()
				on, _ := file.Selected("")
				_, err = rd.File("docker", file, on, "")
				var te *tmpl.Error
				if err != nil && !errors.Is(err, tmpl.ErrDropped) && !errors.As(err, &te) {
					done <- "an error that is not the engine's: " + err.Error()
					return
				}
				done <- ""
			}()
			select {
			case msg := <-done:
				if msg != "" {
					t.Fatalf("%s (notice %s)", msg, body)
				}
			case <-time.After(time.Second):
				t.Fatalf("time-limit escape: the docker template on %s", body)
			}
		}
	})
}
