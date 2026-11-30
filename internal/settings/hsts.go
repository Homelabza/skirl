// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// "HTTPS only" (SEC3, DEPLOY3): Skirl's Strict-Transport-Security header,
// edited in Admin → Settings → HTTPS only. Off on every install until an
// admin turns it on from a page Skirl sees over HTTPS, and then sent only
// over HTTPS, only for that one host name, without includeSubDomains or
// preload. Turned off, Skirl tells browsers to forget it (max-age=0) for
// as long as any of them may still remember it.
const (
	// KeyHSTSHost is the host name it was turned on at ("" never).
	KeyHSTSHost = "server.hsts_host"
	// KeyHSTSOn is "true" while it is on.
	KeyHSTSOn = "server.hsts_on"
	// KeyHSTSChangedAt is when it was last turned on or off (Unix seconds).
	KeyHSTSChangedAt = "server.hsts_changed_at"
)

// HSTSMaxAge is how long browsers are asked to remember: a year, renewed
// by every answer over HTTPS (RFC 6797 section 6.1.1).
const HSTSMaxAge = 365 * 24 * time.Hour

var (
	// ErrHSTSAddress: browsers never keep HSTS for an IP address (RFC 6797
	// section 8.1.1), so there is nothing to turn on.
	ErrHSTSAddress = errors.New("browsers keep HTTPS only for host names, not addresses")
	// ErrHSTSLocalName: a name of this computer or of a local network.
	ErrHSTSLocalName = errors.New("a name only your own network knows")
)

// HSTS is the "HTTPS only" setting.
type HSTS struct {
	// Host is the name it was turned on at, lower case ("" never).
	Host string
	On   bool
	// ChangedAt is when it was last turned on or off (Unix seconds).
	ChangedAt int64
}

// Header is the Strict-Transport-Security value for an answer over HTTPS
// to host (as the browser asked for it, a port allowed), or "" for none:
// max-age=<a year> while on; max-age=0 for a year after it was turned off,
// so every browser that kept it forgets it at its next visit; nothing for
// any other host, and nothing on an install where it was never on (a
// header of the proxy's own then stays the only one).
func (h HSTS) Header(host string, now time.Time) string {
	if h.Host == "" || HSTSHostName(host) != h.Host {
		return ""
	}
	if h.On {
		return "max-age=" + strconv.FormatInt(int64(HSTSMaxAge/time.Second), 10)
	}
	if now.Unix() < h.ChangedAt+int64(HSTSMaxAge/time.Second) {
		return "max-age=0"
	}
	return ""
}

// HSTSHostName is host without its port or a final dot, in lower case.
func HSTSHostName(host string) string {
	if strings.HasPrefix(host, "[") { // [v6]:port
		if end := strings.Index(host, "]"); end > 0 {
			return strings.ToLower(host[:end+1])
		}
	}
	if i := strings.LastIndex(host, ":"); i >= 0 && strings.Count(host, ":") == 1 {
		host = host[:i]
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// localSuffixes are names that only a local network or this computer
// knows: no public certificate authority issues certificates for them, so
// HTTPS there rests on a private CA or a self-signed certificate.
var localSuffixes = []string{".localhost", ".local", ".lan", ".home", ".home.arpa", ".internal", ".intranet", ".corp", ".private", ".localdomain"}

// HSTSHostProblem says why Skirl does not send HSTS for host: an IP
// address (browsers ignore it), or a name only this computer or a local
// network knows (localhost, a name without a dot, .local, .lan,
// .home.arpa, .internal and the like). There, HSTS would turn the browser's
// certificate warning, which a person can click through, into a page that
// cannot be opened on every device that does not trust the certificate
// (RFC 6797 sections 8.4 and 12.1), and would stop plain HTTP to every
// other port of that name (Appendix B), where a home server often runs
// other things. nil: a name HSTS is safe for.
func HSTSHostProblem(host string) error {
	name := HSTSHostName(host)
	if a, err := netip.ParseAddr(strings.Trim(name, "[]")); err == nil && a.IsValid() {
		return ErrHSTSAddress
	}
	if name == "" || name == "localhost" || !strings.Contains(name, ".") {
		return ErrHSTSLocalName
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(name, s) {
			return ErrHSTSLocalName
		}
	}
	return nil
}

func (h *HSTS) read(rows map[string]string) error {
	h.Host = rows[KeyHSTSHost]
	h.On = rows[KeyHSTSOn] == "true"
	if s := rows[KeyHSTSChangedAt]; s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return fmt.Errorf("setting %s %q: %w", KeyHSTSChangedAt, s, err)
		}
		h.ChangedAt = n
	}
	return nil
}

// SetHSTS turns "HTTPS only" on for host, or off. The caller has checked
// that the request doing it came over HTTPS at host. Turning it on at
// another name moves it there (the first name's browsers keep it until it
// runs out, or until Skirl is reached there over HTTPS and it is turned
// off again from there). Off when it was never on changes nothing.
func (l *Live) SetHSTS(ctx context.Context, on bool, host string, now time.Time, by string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur := l.stored.HSTS
	next := cur
	switch {
	case on:
		name := HSTSHostName(host)
		if err := HSTSHostProblem(name); err != nil {
			return err
		}
		if cur.On && cur.Host == name {
			return nil
		}
		next = HSTS{Host: name, On: true, ChangedAt: now.Unix()}
	case !cur.On:
		return nil
	default:
		next.On, next.ChangedAt = false, now.Unix()
	}
	if err := l.save(ctx, map[string]string{KeyHSTSHost: next.Host, KeyHSTSOn: strconv.FormatBool(next.On),
		KeyHSTSChangedAt: strconv.FormatInt(next.ChangedAt, 10)}); err != nil {
		return err
	}
	l.stored.HSTS = next
	l.publish()
	l.log.Info("HTTPS only changed", "on", next.On, "host", next.Host, "by", by)
	return nil
}
