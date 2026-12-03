// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// caller is who a request comes from, worked out once by the middleware.
type caller struct {
	id   auth.Identity
	addr netip.Addr
	// fail is the address the caller's failed credentials count against
	// (ratelimit.FailureAddr): addr, or behind a proxy Skirl does not
	// believe, a stand-in for the client that proxy names (SEC3, AUTH8).
	fail netip.Addr
	// session is the request's session cookie's (/api/v1 only): set for a
	// live session, locked or not, so that signing out, unlocking and
	// signing in again know which one it is.
	session auth.SessionInfo
}

func (c caller) visitor() ratelimit.Visitor {
	return ratelimit.Visitor{UserID: c.id.UserID(), Addr: c.addr}
}

type callerKey struct{}

func withCaller(r *http.Request, c caller) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), callerKey{}, c))
}

// callerOf returns the request's caller. Handlers are only reached through
// the middleware, which always sets one; the zero caller is anonymous.
func callerOf(r *http.Request) caller {
	c, _ := r.Context().Value(callerKey{}).(caller)
	return c
}

// accessError turns an auth error into the answer ntfy gives.
func accessError(err error) error {
	var le *auth.LimitError
	switch {
	case errors.As(err, &le):
		return tooMany(errTooManyAuthFailures, le.RetryAfter)
	case errors.Is(err, auth.ErrInvalidCredentials):
		return errUnauthorized
	case errors.Is(err, auth.ErrForbidden):
		return errForbidden
	case errors.Is(err, auth.ErrRunByOther):
		return errRunByOther
	}
	return err
}

// ntfy wraps an ntfy-compatible route, in ntfy's order: CORS header,
// credentials (401, or 429 after too many failures), then the request
// limit (429). Failed credentials use up the address's request allowance
// too (failedCredentials). Session cookies are never read here; that is
// what makes Access-Control-Allow-Origin: * safe on these routes.
//
// Before all that, a request the browser marks as a picture, frame,
// script or other part of a page (auth.EmbeddedLoad) is refused: no
// client of these routes is one, and a message's picture pointed here
// would otherwise act from every reader's browser and address: fail
// sign-ins in the reader's name until they are locked out, publish,
// clear or delete on a topic anyone may send to, or hold streams open
// (SEC1 XSS3). Nothing is read or counted for it. A person opening the
// address, fetch, EventSource and WebSocket pages, and every client that
// is not a browser are not affected.
func (h *Handler) ntfy(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		// Messages, accounts and streams: never kept by a browser or a
		// proxy (DEV2).
		w.Header().Set("Cache-Control", "no-store")
		if auth.EmbeddedLoad(r) {
			writeError(w, h.log, r, errEmbedded)
			return
		}
		addr := ratelimit.ClientAddr(r, h.proxy())
		fail := ratelimit.FailureAddr(r, h.proxy())
		id, err := h.auth.Ntfy(r.Context(), r, fail)
		if err != nil {
			h.failedCredentials(w, r, addr, err)
			return
		}
		c := caller{id: id, addr: addr, fail: fail}
		if ok, wait := h.limits.AllowRequest(c.visitor()); !ok {
			h.refusedRequest(r, c.id, c.addr)
			writeError(w, h.log, r, tooMany(errTooManyRequests, wait))
			return
		}
		next(w, withCaller(r, c))
	}
}

// failedCredentials answers a request whose credentials failed, or were
// refused by the failed sign-in limit. The request still takes one from
// the address's allowance, as a signed-out one does (docs/specs/SEC2.md,
// AUTH1), so failing credentials are no way round the request limit; once
// that is used up the answer is its 429.
//
// Credentials that were never decided are no failure (RC6): the request
// ended while they were being looked up (its browser cancelled it, as the
// app does with a refetch it no longer needs, while its session was
// being read), or the store failed. Nothing is taken from the address,
// and the failed sign-in counts already leave such a check out
// (auth.settle); the answer is writeError's: none for a client that has
// gone, a 500 for the store.
func (h *Handler) failedCredentials(w http.ResponseWriter, r *http.Request, addr netip.Addr, err error) {
	if !credentialsDecided(err) {
		writeError(w, h.log, r, err)
		return
	}
	if ok, wait := h.limits.AllowRequest(ratelimit.Visitor{Addr: addr}); !ok {
		h.refusedRequest(r, auth.Identity{}, addr)
		err = tooMany(errTooManyRequests, wait)
	}
	writeError(w, h.log, r, accessError(err))
}

// credentialsDecided reports an authentication error that is a verdict on
// the credentials: wrong, or refused by the failed sign-in limit (or a
// rule of access).
func credentialsDecided(err error) bool {
	var le *auth.LimitError
	return errors.As(err, &le) || errors.Is(err, auth.ErrInvalidCredentials) ||
		errors.Is(err, auth.ErrForbidden) || errors.Is(err, auth.ErrRunByOther)
}

// embeddedFromElsewhere reports a picture, frame or other part of a page
// that the browser says was asked for by another site or another name of
// this server (Sec-Fetch-Site same-site or cross-site). /api/v1 ignores
// the session cookie on it: a message's picture pointed at another name of
// this server must not act as the person signed in there. The app's own
// pictures (the setup QR code) are same-origin, and without Sec-Fetch-Site
// nothing is assumed.
func embeddedFromElsewhere(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return site != "" && site != "same-origin" && site != "none" && auth.EmbeddedLoad(r)
}

// preflightHeaders is the Access-Control-Allow-Headers answer: Authorization
// and every header the ntfy routes read. A wildcard would not do: the Fetch
// standard never lets "*" cover Authorization.
var preflightHeaders = func() string {
	names := []string{"Authorization", "Content-Type", "Accept", "Cache-Control", "Last-Event-ID",
		"X-Firebase", "Firebase", "X-UnifiedPush", "UnifiedPush", "UP", "X-Poll-ID", "Poll-ID",
		"X-Template", "Template", "Tpl", "X-Timezone", "Timezone"}
	for _, list := range [][]string{pMessage, pTitle, pPriority, pTags, pDelay, pActions, pClick, pAttach,
		pFilename, pIcon, pMarkdown, pSequenceID, pCache, pEmail, pCall, pPoll, pSince, pScheduled, pFilterID} {
		names = append(names, list...)
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		if k := strings.ToLower(n); !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}()

// preflight answers OPTIONS on the ntfy routes, as ntfy does (rate-limited,
// 200), so browser pages on any site can publish and subscribe with
// credentials they hold. Access-Control-Allow-Credentials is never sent.
func (h *Handler) preflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	v := ratelimit.Visitor{Addr: ratelimit.ClientAddr(r, h.proxy())}
	if ok, wait := h.limits.AllowRequest(v); !ok {
		h.refusedRequest(r, auth.Identity{}, v.Addr)
		writeError(w, h.log, r, tooMany(errTooManyRequests, wait))
		return
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, PUT, POST, PATCH, DELETE")
	w.Header().Set("Access-Control-Allow-Headers", preflightHeaders)
	w.WriteHeader(http.StatusOK)
}

// publishTopic resolves the topic of a publish: the topic, or (exists
// false) permission to create it once the message is valid. Everything the
// caller may not do, including a topic that does not exist, is the same
// 403.
func (h *Handler) publishTopic(r *http.Request, name string) (store.Topic, bool, error) {
	c := callerOf(r)
	t, exists, err := h.auth.PublishTarget(r.Context(), c.id, name)
	if errors.Is(err, auth.ErrRunByOther) {
		// Said in the log and on Diagnostics too: the script that got it may
		// not show its errors.
		h.log.Warn("an admin's token or password was refused on a topic someone else runs (error 40375)",
			"topic", name, "admin", c.id.User.Username)
		h.refusals.add(strings.ToLower(name), c.id.User.Username, h.now().Unix())
	}
	return t, exists, accessError(err)
}

// createTopic creates a topic by publishing, within the topic-creation limit.
func (h *Handler) createTopic(ctx context.Context, c caller, name string) (store.Topic, error) {
	if ok, wait := h.limits.AllowTopicCreation(c.visitor()); !ok {
		return store.Topic{}, tooMany(errTooManyNewTopics, wait)
	}
	t, err := h.auth.CreateTopic(ctx, c.id, name)
	return t, accessError(err)
}
