// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"fmt"
	"strings"
)

// RC6: when the server refuses requests, Diagnostics says how many, whose
// and what to do, so a person looking for the cause does not have to read
// the container's log. On 2026-12-03 a burst of alerts made the app's own
// background reads use up its person's request allowance, and the pages
// said only "Messages could not be loaded".

// Who a refused request was, as the requests check counts it.
const (
	RefusedReads    = "reads"    // Skirl's pages reading, with a person's browser session
	RefusedWrites   = "writes"   // a change made in Skirl's pages
	RefusedToken    = "token"    // a request with a token
	RefusedPassword = "password" // a request with a password (ntfy's apps, scripts)
	RefusedAddress  = "address"  // signed out, counted by its address
)

// RequestRefusals is what the request limit refused (42901) in the last
// hour, per kind and per source, the most refused first. It is counted in
// memory (api.Handler.RequestRefusals): since Skirl started, at most the
// last hour.
type RequestRefusals struct {
	Kinds   map[string]int
	Sources []RefusedSource
}

// RefusedSource is one source of refused requests: a person's pages or
// password (Person), a token (Person and Token, its name) or, signed out,
// an address (Addr: an IPv4 address or an IPv6 /64, as the limit counts).
type RefusedSource struct {
	Kind   string
	Person string
	Token  string
	Addr   string
	Count  int
}

// refusedKinds, in the order the check names them; the first four are
// signed-in people's.
var refusedKinds = []string{RefusedReads, RefusedWrites, RefusedToken, RefusedPassword, RefusedAddress}

// refusedWords says a kind as the check does: "mostly …".
var refusedWords = map[string]string{
	RefusedReads:    "from Skirl's own pages reading",
	RefusedWrites:   "changes made in Skirl's pages",
	RefusedToken:    "with tokens",
	RefusedPassword: "with passwords",
	RefusedAddress:  "from visitors not signed in",
}

// who names a source so a person can act on it.
func (s RefusedSource) who() string {
	switch s.Kind {
	case RefusedReads, RefusedWrites:
		return s.Person + "'s pages"
	case RefusedToken:
		return fmt.Sprintf("%s's token %q", s.Person, s.Token)
	case RefusedPassword:
		return s.Person + "'s password"
	}
	return "from " + s.Addr
}

// refusedNotCounted is what every answer of the check ends with.
const refusedNotCounted = " Counted since Skirl started, at most the last hour. Only the request limit is counted (error 42901): failed sign-ins, new topics and open subscriptions have limits of their own and answer 429 too."

// requests warns when the request limit refused a signed-in person's
// requests in the last hour: Skirl's pages, the changes made in them, or
// a person's tokens or password. Refused visitors who are not signed in
// are said, without a warning: holding them back is the limit's work.
func (r *Runner) requests(context.Context) Check {
	c := Check{ID: "requests"}
	if r.cfg.Requests == nil {
		c.Status, c.Found = Skipped, "What the request limit refused is not known here."
		return c
	}
	got := r.cfg.Requests()
	top := map[string]RefusedSource{}
	for _, s := range got.Sources { // the most refused first
		if _, ok := top[s.Kind]; !ok {
			top[s.Kind] = s
		}
	}
	part := func(kind string) string {
		s := fmt.Sprintf("%s (%d", refusedWords[kind], got.Kinds[kind])
		if t, ok := top[kind]; ok {
			s += ", the most " + t.who()
		}
		return s + ")"
	}
	total, signedIn, main := 0, 0, ""
	for _, k := range refusedKinds {
		n := got.Kinds[k]
		if n == 0 {
			continue
		}
		if c.Counts == nil {
			c.Counts = map[string]int{}
		}
		c.Counts[k] = n
		total += n
		if k != RefusedAddress {
			signedIn += n
			if main == "" || n > got.Kinds[main] {
				main = k
			}
		}
	}
	switch {
	case total == 0:
		c.Status, c.Found = Pass, "No request was refused in the last hour."+refusedNotCounted
		return c
	case signedIn == 0:
		c.Status = Pass
		c.Found = fmt.Sprintf("No signed-in person's request was refused in the last hour. %s %s, whom the limit holds back.",
			plural(total, "request was refused", "requests were refused"), part(RefusedAddress)) + refusedNotCounted
		return c
	}
	var also []string
	for _, k := range refusedKinds {
		if k != main && got.Kinds[k] > 0 {
			also = append(also, part(k))
		}
	}
	c.Status = Warn
	c.Found = fmt.Sprintf("Requests refused: %d in the last hour, mostly %s.", total, part(main))
	if len(also) > 0 {
		c.Found += " Also " + strings.Join(also, "; ") + "."
	}
	c.Found += refusedNotCounted
	c.Means, c.Fix = refusedAdvice(main)
	return c
}

// refusedAdvice is what refusals of kind mean, and what to do.
func refusedAdvice(kind string) (means, fix string) {
	limits := "Admin → Settings → Rate limits"
	switch kind {
	case RefusedReads:
		return "Skirl's own pages, in that person's open tabs and installed apps, asked for more than their allowance for pages reading, so lists stopped refreshing and some pages could not load. During a burst of messages Skirl's pages space their own refreshing, but a tab opened before Skirl was upgraded does not, until it is reloaded.",
			"Reload Skirl in that person's open tabs and apps: one opened before the upgrade shows New version of Skirl. If it goes on, raise Requests in a burst, signed in, in " + limits + "."
	case RefusedWrites:
		return "Changes made in Skirl's pages were refused: they share that person's allowance with everything else they do, their scripts and tools with their tokens or password among it.",
			"Find what else sends with that person's tokens or password (Admin → Tokens shows when each was last used), and make it send less often."
	case RefusedToken:
		return "A script or tool with that token sends or reads faster than its person's allowance lets it, so its requests were refused, and so were the changes that person made in Skirl's pages meanwhile. Skirl's pages reading have an allowance of their own and still load.",
			"Make the script that uses that token send less often (Admin → Tokens shows when it was last used), or list the machine it runs on in Addresses without limits, in " + limits + "."
	}
	return "A tool that signs in with that password sends or reads faster than its person's allowance lets it, so its requests were refused, and so were the changes that person made in Skirl's pages meanwhile. Skirl's pages reading have an allowance of their own and still load.",
		"Make the tool that signs in with that password send less often, or give it a token, or list the machine it runs on in Addresses without limits, in " + limits + "."
}
