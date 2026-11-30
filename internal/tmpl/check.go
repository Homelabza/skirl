// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"errors"

	"github.com/homelabza/skirl/internal/tmpl/gotext"
)

// Check parses a named template's part without running it: the errors a
// publish would meet before rendering (too large, not parseable, refused).
func (e *Engine) Check(src string) error {
	if len(src) > MaxTemplateBytes {
		return &Error{Code: CodeTemplateTooLarge}
	}
	// A named template's functions, of a render that never runs.
	fm := (&Render{e: e}).funcMap(modeNamed)
	t, err := gotext.New("").Funcs(fm).Parse(src)
	if err != nil {
		return failed(CodeParse, "", err.Error(), err)
	}
	if disallowed(t) {
		return &Error{Code: CodeDisallowed}
	}
	return nil
}

// Position is the line and column (1-based; 0 when unknown) an error
// points at.
func Position(err error) (line, col int) {
	var e *Error
	if !errors.As(err, &e) {
		return 0, 0
	}
	return e.Line, e.Column
}
