// SPDX-License-Identifier: AGPL-3.0-only

package funcref

import (
	"os"
	"path/filepath"
	"testing"
)

// docs/specs/T1a.md, section 7: every function has an entry and every
// entry a function, every example renders, and the page is what the
// entries make (go run ./scripts/helpfuncs rewrites it).
func TestTheReferenceMatchesTheCode(t *testing.T) {
	for _, p := range Problems() {
		t.Error(p)
	}
	if t.Failed() {
		t.FailNow()
	}
	want, err := Markdown()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "..", Page))
	if err != nil {
		t.Fatalf("%v (go run ./scripts/helpfuncs makes it)", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of date: run go run ./scripts/helpfuncs", Page)
	}
}
