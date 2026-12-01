// SPDX-License-Identifier: AGPL-3.0-only

// Package gateproof is an obvious fault on a throwaway branch, never
// merged: it proves that a pull request adding a code scanning alert of
// high severity or above fails codeql.yml's new-alerts job.
package gateproof

import (
	"net/http"
	"os/exec"
)

// Run runs whatever the request's cmd parameter says, in a shell.
func Run(w http.ResponseWriter, r *http.Request) {
	out, _ := exec.Command("sh", "-c", r.URL.Query().Get("cmd")).Output() //nolint:gosec // the fault this branch exists for
	_, _ = w.Write(out)
}
