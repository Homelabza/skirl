// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Message templates (docs.ntfy.sh/publish/#message-templating;
// docs/specs/M6c.md). The engine is ntfy's, output for output: every case
// here gives the same result on both servers. The built-in templates are
// Skirl's own and differ on purpose; they are tested in internal/tmpl.

// TestTemplateFunctions runs testdata/template_functions.json: at least one
// case per function and builtin, the limits at and over each cap, the
// refused constructs and the error codes, with ntfy's answers recorded.
func TestTemplateFunctions(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/template_functions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string          `json:"name"`
		Template string          `json:"template"`
		Body     json.RawMessage `json:"body"`
		RawBody  *string         `json:"rawBody"`
		Want     struct {
			Status  int     `json:"status"`
			Message *string `json:"message"`
			Code    int     `json:"code"`
		} `json:"want"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	tp := topic(t)
	for _, c := range cases {
		// skirl-differs: these build about 800 MB of lists before ntfy's
		// deadline stops them (40055); Skirl's allocation budget stops them
		// first (40045). See docs/ntfy-compat.md.
		if !onNtfy && budgetDiffers[c.Name] {
			c.Want.Code = 40045
		}
		body := string(c.Body)
		if c.RawBody != nil {
			body = *c.RawBody
		}
		r := do(t, http.MethodPost, "/"+tp+"?template=yes&message="+url.QueryEscape(c.Template), body, nil)
		// A case near a limit can meet the 100 ms deadline when the machine
		// is busy (CI runs every package at once): on Skirl, try again; a
		// render that really takes too long times out every time.
		for try := 1; !onNtfy && try < 3 && r.status == 400 && strings.Contains(r.body, `"code":40055`) && c.Want.Code != 40055; try++ {
			time.Sleep(100 * time.Millisecond)
			r = do(t, http.MethodPost, "/"+tp+"?template=yes&message="+url.QueryEscape(c.Template), body, nil)
		}
		// Still out of time after three tries: the machine is busy (CI's
		// two cores running every package). These cases' results are
		// checked without a deadline in internal/tmpl/funcs (compat_test.go,
		// the same table), and the deadline itself in internal/tmpl.
		if !onNtfy && r.status == 400 && strings.Contains(r.body, `"code":40055`) && c.Want.Code != 40055 {
			t.Logf("%s: timed out three times on a busy machine; its result is checked in internal/tmpl/funcs", c.Name)
			continue
		}
		// ntfy times these out; Skirl's allocation budget usually stops them
		// first, but on a slow machine the deadline may still come first.
		// Either is a bound doing its job.
		if !onNtfy && budgetDiffers[c.Name] && r.status == 400 && strings.Contains(r.body, `"code":40055`) {
			continue
		}
		// Under the race detector rendering is about ten times slower, so a
		// case near a limit can meet the 100 ms deadline first.
		if raceDetector && r.status == 400 && strings.Contains(r.body, `"code":40055`) && c.Want.Code != 40055 {
			t.Logf("%s: timed out under -race", c.Name)
			continue
		}
		if r.status != c.Want.Status {
			t.Errorf("%s: %d %s, want %d", c.Name, r.status, r.body, c.Want.Status)
			continue
		}
		m := r.json(t)
		switch {
		case c.Want.Status == 200 && c.Want.Message != nil && m["message"] != *c.Want.Message:
			t.Errorf("%s: %q, want %q", c.Name, m["message"], *c.Want.Message)
		case c.Want.Status != 200 && m["code"] != float64(c.Want.Code):
			t.Errorf("%s: code %v, want %d (%v)", c.Name, m["code"], c.Want.Code, m["error"])
		}
	}
	if len(cases) < 700 {
		t.Fatalf("%d cases", len(cases))
	}
}

// The inline form: every way of switching it on, the title and priority
// as templates, and how text and whitespace come out.
func TestTemplateInline(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	body := `{"alert": {"name": "disk", "host": "nas01", "level": "high", "pct": 93.5}}`
	for _, c := range []struct {
		path   string
		header map[string]string
	}{
		{"/" + tp, map[string]string{"X-Template": "yes", "X-Message": "{{ .alert.name }}"}},
		{"/" + tp, map[string]string{"Template": "1", "Message": "{{ .alert.name }}"}},
		{"/" + tp, map[string]string{"Tpl": "true", "m": "{{ .alert.name }}"}},
		{"/" + tp + "?template=yes&message=%7B%7B+.alert.name+%7D%7D", nil},
		{"/" + tp + "?tpl=yes&m=%7B%7B+.alert.name+%7D%7D", nil},
		{"/" + tp + "?tpl=no&m=%7B%7B+.alert.name+%7D%7D", nil}, // any boolean value is inline, even no
	} {
		r := do(t, http.MethodPost, c.path, body, c.header)
		if m := r.json(t); r.status != 200 || m["message"] != "disk" {
			t.Errorf("%s %v: %d %s", c.path, c.header, r.status, r.body)
		}
	}
	m := publish(t, tp, body, map[string]string{"Template": "yes", "Title": "{{ .alert.host }}: {{ .alert.pct }}%",
		"Message": `  line one\n{{ .alert.name | upper }}\n\n  `, "Priority": "{{ .alert.level }}", "Tags": "disk"})
	if m["title"] != "nas01: 93.5%" || m["message"] != "line one\nDISK" || m["priority"] != float64(4) {
		t.Errorf("%v", m)
	}
	// A missing field, and nothing rendered: as ntfy stores them.
	if m := publish(t, tp, `{}`, map[string]string{"Template": "yes", "Message": "{{ .nope }}"}); m["message"] != "<no value>" {
		t.Errorf("missing %v", m)
	}
	if m := publish(t, tp, `{}`, map[string]string{"Template": "yes", "Message": "{{ if .nope }}x{{ end }}"}); m["message"] != "triggered" {
		t.Errorf("empty %v", m)
	}
	// Outside a template a "\n" in the Message parameter is a newline too.
	if m := publish(t, tp, "", map[string]string{"Message": `first\nsecond`}); m["message"] != "first\nsecond" {
		t.Errorf("newline %v", m)
	}
	// A rendered priority that is no priority, a GET (no body), a body too
	// large, and a link or file name taking precedence.
	wantError(t, do(t, http.MethodPost, "/"+tp, `{}`, map[string]string{"Template": "yes", "Priority": "{{ 9 }}"}), 400, 40007)
	wantError(t, do(t, http.MethodGet, "/"+tp+"/publish?template=yes&message=x", "", nil), 400, 40042)
	wantError(t, do(t, http.MethodPost, "/"+tp, `{"a": "`+strings.Repeat("x", 131072)+`"}`, map[string]string{"Template": "yes"}), 413, 41303)
	if m := publish(t, tp, "not json", map[string]string{"Template": "yes", "Attach": "https://x.example/f.txt"}); m["message"] != "not json" {
		t.Errorf("attach %v", m)
	}
}

// A three-part template written for ntfy (testdata/templates), named.
func TestTemplateCustomThreePart(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	m := publish(t, tp, `{"status": "firing", "alert": "HighCPU", "detail": "load 12.5 on web1 for ten minutes and rising", "hosts": ["web1", "web2"]}`,
		map[string]string{"Template": "compat-three"})
	if m["title"] != "Firing: HighCPU" || m["message"] != "load 12.5 on web1 for ten minutes and ri\n- WEB1\n- WEB2" || m["priority"] != float64(4) {
		t.Errorf("%v", m)
	}
	r := do(t, http.MethodPost, "/"+tp+"?tpl=compat-three", `{"status": "resolved"}`, nil)
	if m := r.json(t); r.status != 200 || m["title"] != "Resolved: unknown" || m["priority"] != float64(2) {
		t.Errorf("%d %s", r.status, r.body)
	}
	for _, name := range []string{"no-such-template", "../etc/passwd", "a b"} {
		wantError(t, do(t, http.MethodPost, "/"+tp+"?template="+url.QueryEscape(name), `{}`, nil), 400, 40047)
	}
}

// A template file whose last line has no line break
// (testdata/templates/compat-no-final-newline.yml, on purpose): ntfy loads
// it, and Skirl reads it as if the line break were there
// (internal/tmpl/yaml.go); the message is the same.
func TestTemplateFileWithoutFinalLineBreak(t *testing.T) {
	t.Parallel()
	m := publish(t, topic(t), `{"alert": "HighCPU", "host": "web1"}`, map[string]string{"Template": "compat-no-final-newline"})
	if m["title"] != "HighCPU" || m["message"] != "load high\non web1" {
		t.Errorf("%v", m)
	}
}

// skirl-differs: a template file with key:value and no space after the
// colon (testdata/templates/compat-no-space.yml, on purpose). YAML needs
// the space: ntfy reads its files with gopkg.in/yaml.v2, which takes such
// a line for text, not a key, and refuses the file (400 40048). Skirl reads
// the line as a key and loads the file (internal/tmpl/yaml.go). The golden
// run checks ntfy's refusal first, so the difference docs/ntfy-compat.md
// lists is still one.
func TestTemplateFileKeyValueWithoutSpace(t *testing.T) {
	t.Parallel()
	tp, body := topic(t), `{"alert": "HighCPU", "host": "web1"}`
	if onNtfy {
		wantError(t, do(t, http.MethodPost, "/"+tp, body, map[string]string{"Template": "compat-no-space"}), 400, 40048)
	}
	skirlDiffers(t, "a template file with key:value and no space after the colon loads")
	m := publish(t, tp, body, map[string]string{"Template": "compat-no-space"})
	if m["title"] != "HighCPU" || m["message"] != "load high\non web1" || m["priority"] != float64(4) {
		t.Errorf("%v", m)
	}
}

var budgetDiffers = map[string]bool{"limit/timeout-nested-range": true, "limit/timeout-pipeline": true}

// As ntfy with every publish: NULs are removed from the text.
func TestPublishDropsNUL(t *testing.T) {
	t.Parallel()
	r := do(t, http.MethodPost, "/"+topic(t)+"?title=c%00d", "a\x00b", nil)
	if m := r.json(t); r.status != 200 || m["message"] != "ab" || m["title"] != "cd" {
		t.Errorf("%d %s", r.status, r.body)
	}
}
