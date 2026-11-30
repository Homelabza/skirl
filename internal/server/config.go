// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"fmt"
	"net/netip"
	"net/url"
)

// Mode selects self-hosted or hosted-cloud behaviour. M0 accepts and stores it;
// nothing depends on it yet.
type Mode string

const (
	ModeSelfHosted Mode = "selfhosted"
	ModeCloud      Mode = "cloud"
)

// ParseMode validates a --mode value.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case ModeSelfHosted, ModeCloud:
		return m, nil
	default:
		return "", fmt.Errorf("unknown mode %q (want %s or %s)", s, ModeSelfHosted, ModeCloud)
	}
}

// BuildInfo identifies the running binary.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// Config is everything `skirl serve` takes from flags and the environment.
// There is no config file; everything else will live in the database.
type Config struct {
	// Listen is the TCP address to serve on, e.g. ":8080".
	Listen string
	// DataDir holds the SQLite database, attachments and generated secrets.
	DataDir string
	// DatabaseURL will select PostgreSQL (M7); empty means SQLite in DataDir.
	// Until then New refuses a non-empty value. Never log it: it may hold a
	// password.
	DatabaseURL string
	// BaseURL is the public address given on the command line, or nil.
	// Given, it wins over the stored setting and is locked in the web app.
	BaseURL *url.URL
	Mode    Mode
	// DevWeb, when set, proxies the web app to a Vite dev server instead of
	// serving the embedded build.
	DevWeb *url.URL
	Build  BuildInfo

	// BehindProxy reads the client address from X-Forwarded-For when the
	// connection comes from one of TrustedProxies. Each counts only when its
	// ...Set flag says it was given (flag or environment); otherwise the
	// stored setting applies (internal/settings).
	BehindProxy       bool
	BehindProxySet    bool
	TrustedProxies    []netip.Prefix
	TrustedProxiesSet bool
	// NoRateLimit turns off every limit except failed logins.
	NoRateLimit bool
	// SetupToken (SKIRL_SETUP_TOKEN), when set, is the setup token that
	// must accompany the request that creates the first admin; unset, the
	// server makes one at its first start (setup.go). Never log it.
	SetupToken string
	// LockedBy names where each setting fixed at start came from, as the
	// person wrote it: "--base-url" for the flag, "SKIRL_BASE_URL" for the
	// environment. Keys: base_url, proxy_enabled, proxy_trusted, rate_limits.
	LockedBy map[string]string
}
