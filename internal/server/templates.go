// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// TemplateEngine is the message template engine with ntfy's functions
// (docs/specs/M6c.md): the server's, and the CLI's for checking a template
// before it is stored.
func TemplateEngine() *tmpl.Engine {
	return tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable})
}
