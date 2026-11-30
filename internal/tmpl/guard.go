// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"text/template/parse"

	"github.com/homelabza/skirl/internal/tmpl/gotext"
)

// Refused at parse time, as ntfy v2.38.2 refuses them (400 40044): defining
// or invoking a template (define, block, template), and the builtins call
// (it invokes any function a value holds) and html, js and urlquery.
var refusedFuncs = map[string]bool{"call": true, "html": true, "js": true, "urlquery": true}

// disallowed reports a template that uses what is refused. It walks the
// whole tree, so a refused function is found wherever a function may stand:
// in a pipeline, an argument, a condition or a variable assignment.
func disallowed(t *gotext.Template) bool {
	if len(t.Templates()) > 1 { // define and block add templates
		return true
	}
	return refusedNode(t.Root)
}

func refusedNode(n parse.Node) bool {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return false
		}
		for _, c := range n.Nodes {
			if refusedNode(c) {
				return true
			}
		}
	case *parse.ActionNode:
		return refusedNode(n.Pipe)
	case *parse.IfNode:
		return refusedNode(n.Pipe) || refusedNode(n.List) || refusedNode(n.ElseList)
	case *parse.RangeNode:
		return refusedNode(n.Pipe) || refusedNode(n.List) || refusedNode(n.ElseList)
	case *parse.WithNode:
		return refusedNode(n.Pipe) || refusedNode(n.List) || refusedNode(n.ElseList)
	case *parse.TemplateNode:
		return true
	case *parse.PipeNode:
		if n == nil {
			return false
		}
		for _, c := range n.Cmds {
			if refusedNode(c) {
				return true
			}
		}
	case *parse.CommandNode:
		for _, a := range n.Args {
			if refusedNode(a) {
				return true
			}
		}
	case *parse.ChainNode:
		return refusedNode(n.Node)
	case *parse.IdentifierNode:
		return refusedFuncs[n.Ident]
	}
	return false
}
