// SPDX-License-Identifier: AGPL-3.0-only

// Command helpfuncs writes docs/help/template-functions.md, the template
// function reference, from internal/tmpl/funcs/docs*.go (docs/specs/T1a.md,
// section 7). Run it from the repository root after changing a function or
// its entry; internal/tmpl/funcref's test fails until it is run.
//
//	go run ./scripts/helpfuncs
package main

import (
	"fmt"
	"os"

	"github.com/homelabza/skirl/internal/tmpl/funcref"
)

func main() {
	page, err := funcref.Markdown()
	if err != nil {
		fmt.Fprintln(os.Stderr, "helpfuncs:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(funcref.Page, []byte(page), 0o644); err != nil { //nolint:gosec // G306: a documentation page in the repository
		fmt.Fprintln(os.Stderr, "helpfuncs:", err)
		os.Exit(1)
	}
	fmt.Println("helpfuncs: wrote", funcref.Page)
}
