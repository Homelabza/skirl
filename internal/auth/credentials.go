// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"encoding/base64"
	"net/http"
	"strings"
)

type credKind int

const (
	credNone      credKind = iota // nothing usable: the caller is anonymous
	credPassword                  // Basic user:password
	credToken                     // Bearer, or Basic with an empty username
	credMalformed                 // something was sent but cannot be read
)

// credentials are what a request presented. Never log them.
type credentials struct {
	kind     credKind
	username string
	password string
	token    string
}

// ntfyCredentials reads credentials the way ntfy does
// (docs.ntfy.sh/publish/#authentication): the Authorization header, or the
// auth (or authorization) query parameter carrying the base64 of a whole
// header value, which wins over the header. Cookies are never read here.
//
// Two things are more lenient than ntfy v2.38.2: the parameter may use
// either base64 alphabet, with or without padding (ntfy takes only
// unpadded URL-safe base64 and answers anything else with a 500), and the
// scheme name is case-insensitive (ntfy refuses "bearer").
//
// One thing is stricter: a request the browser marks as part of a page
// (EmbeddedLoad: a picture, a frame, a script) carries no credentials,
// whatever its address says. A message's picture pointed at
// /v1/account?auth=<a wrong password> would otherwise make each reader's
// browser fail a sign-in in the reader's name, from the reader's address
// (SEC1 XSS3). Such a request is anonymous and nothing is counted.
func ntfyCredentials(r *http.Request) credentials {
	if EmbeddedLoad(r) {
		return credentials{kind: credNone}
	}
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	q := r.URL.Query()
	param := q.Get("auth")
	if param == "" {
		param = q.Get("authorization")
	}
	if param != "" {
		decoded, ok := decodeAnyBase64(param)
		if !ok {
			return credentials{kind: credMalformed}
		}
		value = strings.TrimSpace(decoded)
	}
	return parseAuthorization(value)
}

// EmbeddedLoad reports whether the browser marked r as something a page
// loads into itself (a picture, a frame, a script, a style sheet, a font,
// a media file) rather than a request a client makes on purpose (fetch,
// XMLHttpRequest, EventSource, a WebSocket) or a page the person opens.
//
// Browsers say so in Sec-Fetch-Dest (Fetch Metadata: Chrome and Edge 80,
// Firefox 90, Safari 16.4), but only to an HTTPS or loopback address. Any
// value other than empty, document or websocket counts as embedded, an
// unknown one included, so a new kind of embedding fails safe. Without
// the header (a plain-HTTP address on the network, an older Safari), an
// Accept that starts with "image/" is a picture: it is the Fetch
// standard's default for an image and what every current browser sends.
// Clients that are not browsers (curl, the ntfy apps, Home Assistant, the
// compat suite) send neither, so nothing changes for them.
func EmbeddedLoad(r *http.Request) bool {
	if dest := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Dest"))); dest != "" {
		return dest != "empty" && dest != "document" && dest != "websocket"
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Accept"))), "image/")
}

// bearerCredentials reads only "Authorization: Bearer <token>", the one form
// /api/v1 accepts besides the session cookie.
func bearerCredentials(r *http.Request) credentials {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	if !strings.EqualFold(scheme, "bearer") {
		return credentials{kind: credNone}
	}
	if tok := strings.TrimSpace(rest); tok != "" {
		return credentials{kind: credToken, token: tok}
	}
	return credentials{kind: credMalformed}
}

// parseAuthorization reads a Basic or Bearer header value. Other schemes,
// and an empty value, mean no credentials, as in ntfy.
func parseAuthorization(value string) credentials {
	scheme, rest, found := strings.Cut(value, " ")
	if !found {
		return credentials{kind: credNone}
	}
	rest = strings.TrimSpace(rest)
	switch {
	case strings.EqualFold(scheme, "bearer"):
		if rest == "" {
			return credentials{kind: credMalformed}
		}
		return credentials{kind: credToken, token: rest}
	case strings.EqualFold(scheme, "basic"):
		raw, err := base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return credentials{kind: credMalformed}
		}
		user, pass, ok := strings.Cut(string(raw), ":")
		switch {
		case !ok:
			return credentials{kind: credMalformed}
		case user == "":
			return credentials{kind: credToken, token: pass}
		}
		return credentials{kind: credPassword, username: user, password: pass}
	}
	return credentials{kind: credNone}
}

// decodeAnyBase64 accepts standard and URL-safe base64, padded or not. A
// query string turns an unescaped "+" into a space, so spaces are read as
// "+".
func decodeAnyBase64(s string) (string, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "+")
	s = strings.TrimRight(s, "=")
	if strings.ContainsAny(s, "-_") {
		b, err := base64.RawURLEncoding.DecodeString(s)
		return string(b), err == nil
	}
	b, err := base64.RawStdEncoding.DecodeString(s)
	return string(b), err == nil
}
