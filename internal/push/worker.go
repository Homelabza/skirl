// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"strings"
	"unicode"

	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/webui"
)

// What a device's service worker reports of itself (docs/specs/T5.md,
// section 2), beside the receipt: which build it is, and a step of its
// push handler that failed. The receipt token is the only proof either
// needs, so a report reaches the delivery that token was made for, and
// that delivery's device, and nothing else; an unknown token is ignored
// the same way as for the receipt.

// handlerSteps are the steps of the worker's push handler a report may
// name (web/src/sw.ts).
var handlerSteps = map[string]bool{
	"receipt": true, "parse": true, "show": true, "actions": true, "image": true, "badge": true, "withdrawn": true, "click": true,
}

const (
	// maxErrorName is the longest error name kept; others are "Error".
	maxErrorName = 40
	// MaxErrorMessage is how many characters of an error's message are kept.
	MaxErrorMessage = 200
)

// Failure is a worker's report of a step of its push handler that failed,
// as it sent it: its build, the step, the error's name and its message.
type Failure struct {
	Build, Step, Error, Message string
}

// HandlerFailed keeps a step of a device's push handler that failed, on
// the delivery the token was made for and on its device, and tells their
// pages. A step that is not one of the handler's, and an unknown or
// malformed token, are ignored: the answer is the same either way. The
// log gets the step and the error's name, never the token or the message.
func (s *Service) HandlerFailed(ctx context.Context, token string, f Failure) error {
	if s == nil || !validToken(token) || !handlerSteps[f.Step] {
		return nil
	}
	e := store.WorkerError{Step: f.Step, Error: errorName(f.Error), Message: oneLine(f.Message, MaxErrorMessage), At: s.clock.Now().Unix()}
	userID, err := s.cfg.Store.HandlerFailed(ctx, HashToken(token), e, workerBuild(f.Build))
	if err != nil || userID == 0 {
		return err
	}
	s.log.Debug("a device's push handler failed", "step", e.Step, "error", e.Error)
	s.changed(userID)
	return nil
}

// workerBuild is the build a worker named, or "" (none, or not a build).
func workerBuild(b string) string {
	if webui.ValidBuild(b) {
		return b
	}
	return ""
}

// errorName is a JavaScript error's name as sent (TypeError,
// NotAllowedError), or Error for anything that is not 1 to 40 letters.
func errorName(s string) string {
	if len(s) < 1 || len(s) > maxErrorName {
		return "Error"
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return "Error"
		}
	}
	return s
}

// oneLine is s on one line, of at most max characters: each run of
// spaces, line breaks and other control characters is one space, format
// characters (a direction override, say) go, and neither end has a space.
func oneLine(s string, max int) string {
	var b strings.Builder
	n, gap := 0, false
	for _, r := range strings.ToValidUTF8(s, "�") {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			gap = true
			continue
		}
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if gap && n > 0 {
			if n+2 > max { // no room for the space and what follows it
				break
			}
			b.WriteByte(' ')
			n++
		}
		gap = false
		if n == max {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
