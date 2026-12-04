// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"
	jwt "github.com/golang-jwt/jwt/v5"
)

// VAPID tokens (RFC 8292), signed once per push service and reused
// (docs/specs/RC1.md, item 1.4). The push library signs a new one for every
// push; Apple asks senders not to refresh theirs more than once an hour
// ("Sending web push notifications in web apps and browsers"), and RFC 8292
// (section 5) encourages reuse, so a push service can cache the check of
// its signature. What each service accepts:
//
//   - exp: at most a day ahead at Apple (BadJwtToken), Mozilla (autopush-rs,
//     extractors/subscription.rs: FutureExpirationToken), Google (FCM,
//     web.dev's "Common issues") and in RFC 8292 (2, 4.2), which makes a
//     token past its exp invalid too; Mozilla and Google refuse one.
//   - aud: the origin of the push resource (RFC 8292, 2): one per host, so
//     each of Microsoft's hosts (wns2-….notify.windows.com) has its own.
//   - Nobody documents a limit on how often a token may change but Apple,
//     and Apple documents no answer to a sender who ignores it.
//
// A token is valid for vapidLifetime and used for vapidReuse from when it
// was signed, judged by the wall clock: a clock that jumps forward past the
// reuse window, or back before the signing, gets a new one, so a token is
// never sent after its exp or with an exp more than vapidLifetime ahead.
const (
	// vapidLifetime is how long one VAPID token is valid (its exp): half
	// the day every push service allows, so a server clock up to 12 hours
	// fast is still inside it.
	vapidLifetime = 12 * time.Hour
	// vapidReuse is how long a token is used before a new one is signed:
	// twice Apple's hour, so a clock that runs a little fast never makes it
	// more often; it then has 10 of its 12 hours left, for a server clock
	// that is slow.
	vapidReuse = 2 * time.Hour
)

// vapidKey is what a token is good for: the push service's origin (its
// aud), the key pair it is signed with and the subject it names. A device
// still on the previous pair (rotate.go) is sent the previous pair's token;
// one on the current pair never is.
type vapidKey struct{ aud, public, sub string }

type vapidToken struct {
	header string // the whole Authorization value
	signed int64  // wall clock, Unix seconds
}

// vapidTokens are the tokens in use, at most one per vapidKey.
type vapidTokens struct {
	mu     sync.Mutex
	tokens map[vapidKey]vapidToken
	signs  int // how many were signed, for tests
}

func newVAPIDTokens() *vapidTokens { return &vapidTokens{tokens: map[vapidKey]vapidToken{}} }

// authorization is the Authorization header for a push to ep signed with
// keys and naming subject, at now: the one in use while it is younger than
// vapidReuse, else a new one. Two pushes at once share one signing: the
// lock is held while it signs (a few tens of microseconds).
func (c *vapidTokens) authorization(ep *url.URL, subject string, keys *webpush.VAPIDKeys, now time.Time) (string, error) {
	sub := vapidSubject(subject)
	k := vapidKey{aud: audience(ep), public: keys.PublicKeyString(), sub: sub}
	n := now.Unix() // the wall clock: time.Time's own comparisons use the monotonic one
	c.mu.Lock()
	defer c.mu.Unlock()
	if tok, ok := c.tokens[k]; ok && tok.signed <= n && n < tok.signed+int64(vapidReuse/time.Second) {
		return tok.header, nil
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"aud": k.aud,
		"exp": n + int64(vapidLifetime/time.Second),
		"sub": sub,
	}).SignedString(keys.PrivateKey())
	if err != nil {
		return "", err
	}
	// Tokens out of use go: keys that are gone (rotate.go), devices
	// removed, a push service no device uses any more.
	for old, tok := range c.tokens {
		if n < tok.signed || n >= tok.signed+int64(vapidReuse/time.Second) {
			delete(c.tokens, old)
		}
	}
	tok := vapidToken{header: "vapid t=" + signed + ", k=" + k.public, signed: n}
	c.tokens[k] = tok
	c.signs++
	return tok.header, nil
}

// send POSTs one push: encrypted by the push library (RFC 8291), with the
// headers its SendNotification sets, and the token in use for the push
// service (authorization) instead of one the library would sign for this
// push alone. An empty urgency sends none, and an empty topic none (RFC
// 8030, section 5.4: a push service keeps only the newest pending push of
// a topic; groups.go, updateTopic).
func (s *Service) send(ctx context.Context, ep *url.URL, keys webpush.Keys, vapid *webpush.VAPIDKeys, subject string, plain []byte, ttl int, u webpush.Urgency, topic string) (*http.Response, error) {
	body, err := webpush.EncryptNotification(plain, keys, 0)
	if err != nil {
		return nil, err
	}
	auth, err := s.vapid.authorization(ep, subject, vapid, s.clock.Now())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(ttl))
	switch u {
	case webpush.UrgencyVeryLow, webpush.UrgencyLow, webpush.UrgencyNormal, webpush.UrgencyHigh:
		req.Header.Set("Urgency", string(u))
	}
	if topic != "" {
		req.Header.Set("Topic", topic)
	}
	req.Header.Set("Authorization", auth)
	return s.client.Do(req)
}

// vapidSubject is the sub claim for a device's origin, as the push library
// made it: an https URL or a mailto: address as it is, anything else as a
// mailto: (Apple refuses a subject that is neither).
func vapidSubject(s string) string {
	if strings.HasPrefix(s, "https:") || strings.HasPrefix(s, "mailto:") {
		return s
	}
	return "mailto:" + s
}

// audience is the origin of ep (RFC 6454, 6.1): scheme and host in lower
// case, and the port only when it is not the scheme's own, so an endpoint
// written with ":443" names the push service as the service itself does.
func audience(ep *url.URL) string {
	scheme, host, port := strings.ToLower(ep.Scheme), strings.ToLower(ep.Hostname()), ep.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	switch {
	case port != "":
		host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		host = "[" + host + "]"
	}
	return scheme + "://" + host
}
