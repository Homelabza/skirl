// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"net/netip"
	"sort"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/ratelimit"
)

// refusedRequests counts the request limit's refusals (42901) per minute
// over the last hour, per kind and per source, for Diagnostics' requests
// check (RC6). In memory: since the server started, at most the last
// hour. Bounded: refusedSources sources at most; past that a new source
// counts in its kind only, until an old one has had an hour without a
// refusal.
type refusedRequests struct {
	mu      sync.Mutex
	kinds   map[string]*lastHour
	sources map[diagnostics.RefusedSource]*lastHour // Count left 0 in the key
}

// refusedSources bounds the sources kept: a flood from many addresses
// (an IPv6 network has millions of /64s) makes no more.
const refusedSources = 100

// lastHour counts per minute, for the last 60 minutes.
type lastHour [60]struct {
	minute int64 // Unix minutes
	n      int
}

func (l *lastHour) add(minute int64) {
	s := &l[minute%60]
	if s.minute != minute {
		s.minute, s.n = minute, 0
	}
	s.n++
}

// sum counts the minutes after minute-60 up to minute.
func (l *lastHour) sum(minute int64) int {
	n := 0
	for _, s := range l {
		if s.n > 0 && s.minute > minute-60 && s.minute <= minute {
			n += s.n
		}
	}
	return n
}

func newRefusedRequests() *refusedRequests {
	return &refusedRequests{kinds: map[string]*lastHour{}, sources: map[diagnostics.RefusedSource]*lastHour{}}
}

func (t *refusedRequests) add(src diagnostics.RefusedSource, at time.Time) {
	minute := at.Unix() / 60
	t.mu.Lock()
	defer t.mu.Unlock()
	k := t.kinds[src.Kind]
	if k == nil {
		k = &lastHour{}
		t.kinds[src.Kind] = k
	}
	k.add(minute)
	s := t.sources[src]
	if s == nil {
		if len(t.sources) >= refusedSources {
			for key, old := range t.sources {
				if old.sum(minute) == 0 {
					delete(t.sources, key)
				}
			}
		}
		if len(t.sources) >= refusedSources {
			return
		}
		s = &lastHour{}
		t.sources[src] = s
	}
	s.add(minute)
}

// last is the last hour's counts at at, the sources most refused first.
func (t *refusedRequests) last(at time.Time) diagnostics.RequestRefusals {
	minute := at.Unix() / 60
	t.mu.Lock()
	defer t.mu.Unlock()
	out := diagnostics.RequestRefusals{Kinds: map[string]int{}}
	for kind, k := range t.kinds {
		if n := k.sum(minute); n > 0 {
			out.Kinds[kind] = n
		}
	}
	for src, s := range t.sources {
		if n := s.sum(minute); n > 0 {
			src.Count = n
			out.Sources = append(out.Sources, src)
		}
	}
	sort.Slice(out.Sources, func(i, j int) bool {
		a, b := out.Sources[i], out.Sources[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Person+a.Token+a.Addr < b.Person+b.Token+b.Addr
	})
	return out
}

// refusedSource says whose a refused request was: Skirl's pages reading or
// making a change (a session), a token, a password, or an address.
func refusedSource(r *http.Request, id auth.Identity, addr netip.Addr) diagnostics.RefusedSource {
	switch {
	case id.Anonymous():
		g := ratelimit.Group(addr)
		s := g.String()
		if g.Addr().Is4() {
			s = g.Addr().String()
		}
		return diagnostics.RefusedSource{Kind: diagnostics.RefusedAddress, Addr: s}
	case id.Token != nil:
		return diagnostics.RefusedSource{Kind: diagnostics.RefusedToken, Person: id.User.Username, Token: id.Token.Name}
	case id.SessionHash == "":
		return diagnostics.RefusedSource{Kind: diagnostics.RefusedPassword, Person: id.User.Username}
	case appRead(r, id):
		return diagnostics.RefusedSource{Kind: diagnostics.RefusedReads, Person: id.User.Username}
	}
	return diagnostics.RefusedSource{Kind: diagnostics.RefusedWrites, Person: id.User.Username}
}

// refusedRequest counts a request the request limit refused.
func (h *Handler) refusedRequest(r *http.Request, id auth.Identity, addr netip.Addr) {
	h.refused.add(refusedSource(r, id, addr), h.now())
}

// RequestRefusals is what Diagnostics' requests check reports.
func (h *Handler) RequestRefusals() diagnostics.RequestRefusals { return h.refused.last(h.now()) }
