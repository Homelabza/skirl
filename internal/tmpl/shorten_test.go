// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"strings"
	"testing"
)

// docs/specs/T3.md, D12: shorten, a saved template's, cuts at a character
// and marks the cut with "…"; an inline template has no such function, as
// in ntfy.
func TestShortenInSavedTemplates(t *testing.T) {
	f, err := ParseFile("message: '[{{ shorten 5 .s }}][{{ .short | shorten 5 }}][{{ shorten 0 .s }}][{{ shorten 1 .s }}]'\n")
	if err != nil {
		t.Fatal(err)
	}
	got, err := begin(t, New(testFuncs()), `{"s": "aééééé", "short": "ab"}`).File("s", f, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Message != "[aééé…][ab][][…]" {
		t.Fatalf("%q", got.Message)
	}
	if _, err := begin(t, New(testFuncs()), `{}`).Inline("message query parameter", `{{ shorten 3 "abcdef" }}`); code(err) != CodeParse || !strings.Contains(err.Error(), "not defined") {
		t.Fatalf("inline: %v", err)
	}
}

// docs/specs/T3.md, D8: auto gives what the sender stated, else its guess.
func TestAutoTakesWhatTheSenderStated(t *testing.T) {
	f, _, _ := Builtin("generic")
	body := `{"title": "Guessed", "message": "From the body", "severity": "critical", "status": "firing", "id": "a1", "url": "https://guessed.example.com/"}`
	r := begin(t, New(testFuncs()), body)
	r.SetStated(Stated{Title: "Stated", Priority: "2", Tags: "a,b", Link: "https://stated.example.com/"})
	got, err := r.File("generic", f, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Stated" || got.Message != "From the body" || got.Priority != "2" || strings.Join(got.Tags, ",") != "a,b" ||
		got.Click != "https://stated.example.com/" || got.SequenceID == "" {
		t.Fatalf("%+v", got)
	}
}
