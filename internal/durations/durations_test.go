// SPDX-License-Identifier: AGPL-3.0-only

package durations

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"testing"
	"time"
)

// The cases the web app's web/src/lib/duration.test.ts runs too, so the
// two cannot disagree.
const casesFile = "../../web/src/api/fixtures/durations.json"

type cases struct {
	Format  []textCase `json:"format"`
	Approx  []textCase `json:"approx"`
	Parse   []textCase `json:"parse"`
	Invalid []string   `json:"invalid"`
}

type textCase struct {
	MS   float64 `json:"ms"`
	Text string  `json:"text"`
}

func (c textCase) d() time.Duration { return time.Duration(math.Round(c.MS * 1e6)) }

func load(t *testing.T) cases {
	t.Helper()
	raw, err := os.ReadFile(casesFile)
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Format) == 0 || len(c.Approx) == 0 || len(c.Parse) == 0 || len(c.Invalid) == 0 {
		t.Fatalf("%s is missing cases", casesFile)
	}
	return c
}

// Format writes each the way people write it, and Parse reads it back.
func TestFormatRoundTrips(t *testing.T) {
	for _, c := range load(t).Format {
		if got := Format(c.d()); got != c.Text {
			t.Errorf("Format(%v) = %q, want %q", c.d(), got, c.Text)
		}
		if got, err := Parse(c.Text); err != nil || got != c.d() {
			t.Errorf("Parse(%q) = %v, %v; want %v", c.Text, got, err, c.d())
		}
	}
}

func TestApprox(t *testing.T) {
	for _, c := range load(t).Approx {
		if got := Approx(c.d()); got != c.Text {
			t.Errorf("Approx(%v) = %q, want %q", c.d(), got, c.Text)
		}
	}
}

// Parse reads the forms people write and Go's own, "1m0s" included.
func TestParse(t *testing.T) {
	c := load(t)
	for _, p := range c.Parse {
		if got, err := Parse(p.Text); err != nil || got != p.d() {
			t.Errorf("Parse(%q) = %v, %v; want %v", p.Text, got, err, p.d())
		}
	}
	for _, s := range c.Invalid {
		if got, err := Parse(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q) = %v, %v; want ErrInvalid", s, got, err)
		}
	}
}

// Every duration Go writes, Parse reads as the same, and so does Format's
// text of it: a value saved before this release ("1m0s") reads as it did.
func TestGoFormsAndFormatAgree(t *testing.T) {
	for _, d := range []time.Duration{0, 1, 999, time.Microsecond, 1500 * time.Microsecond, 500 * time.Millisecond, 5 * time.Second,
		time.Minute, 10 * time.Minute, 90 * time.Minute, 72 * time.Hour, 168 * time.Hour, 87600 * time.Hour, 93784005 * time.Millisecond, math.MaxInt64} {
		if got, err := Parse(d.String()); err != nil || got != d {
			t.Errorf("Parse(%q) = %v, %v", d.String(), got, err)
		}
		if got, err := Parse(Format(d)); err != nil || got != d {
			t.Errorf("Parse(Format(%v) = %q) = %v, %v", d, Format(d), got, err)
		}
	}
	if got := Format(math.MaxInt64); got != "106751 days 23 hours 47 minutes 16 seconds 854.775807 ms" {
		t.Errorf("Format(max) = %q", got)
	}
	if got := Format(-90 * time.Second); got != "-1 minute 30 seconds" {
		t.Errorf("Format(-90s) = %q", got)
	}
	if got := Format(math.MinInt64); got != "-106751 days 23 hours 47 minutes 16 seconds 854.775807 ms" {
		t.Errorf("Format(min) = %q", got)
	}
	if got := Approx(-192 * time.Second); got != "-3 minutes 12 seconds" {
		t.Errorf("Approx(-192s) = %q", got)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"1m0s", "1 hour and 30 minutes", "500 ms", "1.5h", "30d", "0", "", "5"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := Parse(s)
		if err != nil {
			return
		}
		if d < 0 {
			t.Fatalf("Parse(%q) = %v: negative", s, d)
		}
		if back, err := Parse(Format(d)); err != nil || back != d {
			t.Fatalf("Parse(%q) = %v, but Format writes %q, read back as %v, %v", s, d, Format(d), back, err)
		}
	})
}
