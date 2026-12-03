// SPDX-License-Identifier: AGPL-3.0-only

// Package settings holds the settings that change while the server runs:
// the public address, the reverse proxy, and the setup wizard's progress
// (docs/specs/M5.md, section 1). They live in the database. A flag or
// environment variable given explicitly wins over the stored value, and
// the setting is then locked: the API refuses to change it.
//
// Readers get an immutable snapshot (Get), so a change takes effect on the
// next request without a restart.
package settings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// Setting keys.
const (
	KeyBaseURL      = "server.base_url"
	KeyProxyEnabled = "proxy.enabled"
	KeyProxyTrusted = "proxy.trusted"
	KeyCompletedAt  = "setup.completed_at"
	KeySkipped      = "setup.skipped"

	// The first admin (docs/specs/SEC2.md, AUTH4). KeySetupTokenHash holds
	// the hex SHA-256 of the setup token the server made at its first start,
	// and KeySetupTokenAt when (Unix seconds); both are emptied once anyone
	// has an account. KeySetupClosed is set by the database itself when the
	// first account is made, however it is made (store migration 0024), and
	// never removed: the wizard's first step is closed for good.
	KeySetupTokenHash = "setup.token_hash"
	KeySetupTokenAt   = "setup.token_at"
	KeySetupClosed    = "setup.closed_at"

	// Defaults for new topics and people (M6a, Admin → Settings).
	KeyDefaultRetention  = "topics.default_retention_days"
	KeyDefaultVisibility = "topics.default_visibility"
	KeyDefaultCanCreate  = "users.default_can_create_topics"
	// Repeats in a new topic (RC7): grouped or not ("true"/"false"), and
	// the quiet time in minutes.
	KeyDefaultGroupRepeats = "topics.default_group_repeats"
	KeyDefaultGroupQuiet   = "topics.default_group_quiet_minutes"
)

// ErrDefaults: a retention outside 1 to 3650 days, or no visibility.
var ErrDefaults = errors.New("the default retention must be 1 to 3650 days and the visibility private, public_read, public_write or public")

// ErrGroupQuiet: a quiet time of repeats outside 5 to 60 minutes.
var ErrGroupQuiet = errors.New("quiet_minutes must be 5 to 60")

// MaxTrusted is how many addresses and CIDRs the trusted list may hold.
const MaxTrusted = 64

var (
	// ErrLocked: the setting was given on the command line.
	ErrLocked = errors.New("set on the command line")
	// ErrBaseURL: not an http(s) address without path, user info, query
	// or fragment.
	ErrBaseURL = errors.New("the public address must be http:// or https:// with a host and no path")
	// ErrTrusted: an entry is neither an address nor a CIDR, or there are
	// too many.
	ErrTrusted = errors.New("the trusted list holds addresses and CIDRs, at most 64")
	// ErrPublicProxy: proxy mode would trust a public address without
	// confirmation.
	ErrPublicProxy = errors.New("a trusted address is public: confirm it")
)

// Values is one consistent view of the settings. Never modify one.
type Values struct {
	// BaseURL is scheme://host[:port] with no trailing slash, or "".
	BaseURL      string
	ProxyEnabled bool
	ProxyTrusted []netip.Prefix
	// CompletedAt is when the wizard was finished (Unix seconds), or 0.
	CompletedAt int64
	// Skipped lists the checks the admin chose to continue without.
	Skipped []string
	Defaults
	Messages Messages
	SignIn   SignIn
	// HSTS is "HTTPS only" (hsts.go).
	HSTS HSTS
}

// Defaults are what new topics and people get unless told otherwise.
type Defaults struct {
	RetentionDays   int
	Visibility      string
	CanCreateTopics bool
	// Grouping is a new topic's (RC7); store.DefaultGrouping unless set.
	Grouping store.Grouping
}

// Proxy is the reverse-proxy setting as the rate limiter reads it.
func (v *Values) Proxy() ratelimit.Proxy {
	return ratelimit.Proxy{Enabled: v.ProxyEnabled, Trusted: v.ProxyTrusted}
}

// Overrides are the flags and environment variables given explicitly.
type Overrides struct {
	BaseURL      *url.URL // --base-url
	ProxyEnabled *bool    // --behind-proxy
	// ProxyTrusted is --trusted-proxies when ProxyTrustedSet.
	ProxyTrusted    []netip.Prefix
	ProxyTrustedSet bool
}

// Locks says which settings an override fixes.
type Locks struct {
	BaseURL      bool
	ProxyEnabled bool
	ProxyTrusted bool
}

// Live is the running server's settings.
type Live struct {
	st  store.SettingStore // nil: kept in memory only (tests)
	ws  int64
	log *slog.Logger
	ov  Overrides

	mu     sync.Mutex // serialises changes
	stored Values     // what the database holds (under mu)
	cur    atomic.Pointer[Values]
}

// Load reads the stored settings and applies the overrides. A nil store
// keeps everything in memory.
func Load(ctx context.Context, st store.SettingStore, ws int64, ov Overrides, log *slog.Logger) (*Live, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	l := &Live{st: st, ws: ws, log: log, ov: ov}
	l.stored = Values{ProxyTrusted: ratelimit.DefaultTrusted(),
		Defaults: Defaults{RetentionDays: 30, Visibility: store.VisibilityPrivate, CanCreateTopics: true, Grouping: store.DefaultGrouping},
		Messages: DefaultMessages()}
	if st != nil {
		rows := map[string]string{}
		for _, prefix := range []string{"server.", "proxy.", "setup.", "topics.", "users.", "messages.", "signin."} {
			r, err := st.Settings(ctx, ws, prefix)
			if err != nil {
				return nil, fmt.Errorf("settings: %w", err)
			}
			for k, v := range r {
				rows[k] = v
			}
		}
		if err := l.stored.read(rows); err != nil {
			return nil, err
		}
	}
	l.publish()
	return l, nil
}

// read fills v from stored rows; missing keys keep their defaults.
func (v *Values) read(rows map[string]string) error {
	if s := rows[KeyBaseURL]; s != "" {
		u, err := ParseBaseURL(s)
		if err != nil {
			return fmt.Errorf("setting %s %q: %w", KeyBaseURL, s, err)
		}
		v.BaseURL = u
	}
	if s, ok := rows[KeyProxyEnabled]; ok {
		v.ProxyEnabled = s == "true"
	}
	if s, ok := rows[KeyProxyTrusted]; ok {
		p, err := ratelimit.ParsePrefixes(s)
		if err != nil {
			return fmt.Errorf("setting %s: %w", KeyProxyTrusted, err)
		}
		v.ProxyTrusted = p
	}
	if s := rows[KeyCompletedAt]; s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return fmt.Errorf("setting %s %q: %w", KeyCompletedAt, s, err)
		}
		v.CompletedAt = n
	}
	if s := rows[KeySkipped]; s != "" {
		v.Skipped = strings.Split(s, ",")
	}
	if s, ok := rows[KeyDefaultRetention]; ok {
		n, err := strconv.Atoi(s)
		if err != nil {
			return fmt.Errorf("setting %s %q: %w", KeyDefaultRetention, s, err)
		}
		v.RetentionDays = n
	}
	if s, ok := rows[KeyDefaultVisibility]; ok {
		v.Visibility = s
	}
	if s, ok := rows[KeyDefaultCanCreate]; ok {
		v.CanCreateTopics = s == "true"
	}
	if s, ok := rows[KeyDefaultGroupRepeats]; ok {
		v.Grouping.Repeats = s == "true"
	}
	if s, ok := rows[KeyDefaultGroupQuiet]; ok {
		n, err := strconv.Atoi(s)
		if err != nil || CheckGrouping(store.Grouping{QuietMinutes: n}) != nil {
			return fmt.Errorf("setting %s %q: %w", KeyDefaultGroupQuiet, s, ErrGroupQuiet)
		}
		v.Grouping.QuietMinutes = n
	}
	if err := v.SignIn.read(rows); err != nil {
		return err
	}
	if err := v.HSTS.read(rows); err != nil {
		return err
	}
	return v.Messages.read(rows)
}

// CheckGrouping validates a grouping: the quiet time 5 to 60 minutes.
func CheckGrouping(g store.Grouping) error {
	if g.QuietMinutes < store.MinGroupQuiet || g.QuietMinutes > store.MaxGroupQuiet {
		return ErrGroupQuiet
	}
	return nil
}

// CheckDefaults validates new defaults.
func CheckDefaults(d Defaults) error {
	switch d.Visibility {
	case store.VisibilityPrivate, store.VisibilityPublicRead, store.VisibilityPublicWrite, store.VisibilityPublic:
	default:
		return ErrDefaults
	}
	if d.RetentionDays < 1 || d.RetentionDays > 3650 {
		return ErrDefaults
	}
	return CheckGrouping(d.Grouping)
}

// SetDefaults stores the defaults for new topics and people.
func (l *Live) SetDefaults(ctx context.Context, d Defaults, by string) error {
	if err := CheckDefaults(d); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.save(ctx, map[string]string{KeyDefaultRetention: strconv.Itoa(d.RetentionDays),
		KeyDefaultVisibility: d.Visibility, KeyDefaultCanCreate: strconv.FormatBool(d.CanCreateTopics),
		KeyDefaultGroupRepeats: strconv.FormatBool(d.Grouping.Repeats), KeyDefaultGroupQuiet: strconv.Itoa(d.Grouping.QuietMinutes)}); err != nil {
		return err
	}
	l.stored.Defaults = d
	l.publish()
	l.log.Info("defaults changed", "retention_days", d.RetentionDays, "visibility", d.Visibility, "can_create_topics", d.CanCreateTopics,
		"group_repeats", d.Grouping.Repeats, "group_quiet_minutes", d.Grouping.QuietMinutes, "by", by)
	return nil
}

// publish makes the stored values plus the overrides current. Call with
// mu held (or before l is shared).
func (l *Live) publish() {
	v := l.stored
	v.ProxyTrusted = slices.Clone(v.ProxyTrusted)
	v.Skipped = slices.Clone(v.Skipped)
	if l.ov.BaseURL != nil {
		v.BaseURL = normalise(l.ov.BaseURL)
	}
	if l.ov.ProxyEnabled != nil {
		v.ProxyEnabled = *l.ov.ProxyEnabled
	}
	if l.ov.ProxyTrustedSet {
		v.ProxyTrusted = slices.Clone(l.ov.ProxyTrusted)
	}
	l.cur.Store(&v)
}

// Get returns the current settings.
func (l *Live) Get() *Values { return l.cur.Load() }

// Locked reports which settings the command line fixes.
func (l *Live) Locked() Locks {
	return Locks{BaseURL: l.ov.BaseURL != nil, ProxyEnabled: l.ov.ProxyEnabled != nil, ProxyTrusted: l.ov.ProxyTrustedSet}
}

func (l *Live) save(ctx context.Context, rows map[string]string) error {
	if l.st == nil {
		return nil
	}
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if err := l.st.SetSetting(ctx, l.ws, k, rows[k]); err != nil {
			return fmt.Errorf("settings: %w", err)
		}
	}
	return nil
}

// SetBaseURL stores the public address (see ParseBaseURL). by names who
// changed it, for the log.
func (l *Live) SetBaseURL(ctx context.Context, raw, by string) (string, error) {
	if l.ov.BaseURL != nil {
		return "", ErrLocked
	}
	u, err := ParseBaseURL(raw)
	if err != nil {
		return "", err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.save(ctx, map[string]string{KeyBaseURL: u}); err != nil {
		return "", err
	}
	l.stored.BaseURL = u
	l.publish()
	l.log.Info("public address changed", "base_url", u, "by", by)
	return u, nil
}

// SetProxy stores the proxy mode and trusted list. Turning proxy mode on
// with a public address in the list needs confirmPublic. A locked part
// may be sent unchanged.
func (l *Live) SetProxy(ctx context.Context, enabled bool, trusted []string, confirmPublic bool, by string) error {
	list, err := ParseTrusted(trusted)
	if err != nil {
		return err
	}
	cur := l.Get()
	if l.ov.ProxyEnabled != nil && enabled != cur.ProxyEnabled {
		return ErrLocked
	}
	if l.ov.ProxyTrustedSet && !slices.Equal(list, cur.ProxyTrusted) {
		return ErrLocked
	}
	if enabled && !confirmPublic && len(PublicEntries(list)) > 0 {
		return ErrPublicProxy
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// A locked part stays as stored: the flag only covers it.
	rows := map[string]string{}
	if l.ov.ProxyEnabled == nil {
		rows[KeyProxyEnabled] = strconv.FormatBool(enabled)
	}
	if !l.ov.ProxyTrustedSet {
		rows[KeyProxyTrusted] = FormatPrefixes(list)
	}
	if err := l.save(ctx, rows); err != nil {
		return err
	}
	if l.ov.ProxyEnabled == nil {
		l.stored.ProxyEnabled = enabled
	}
	if !l.ov.ProxyTrustedSet {
		l.stored.ProxyTrusted = list
	}
	l.publish()
	l.log.Info("proxy settings changed", "enabled", enabled, "trusted", FormatPrefixes(list), "by", by)
	return nil
}

// Skip records that the admin continued without a check.
func (l *Live) Skip(ctx context.Context, check, by string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slices.Contains(l.stored.Skipped, check) {
		return nil
	}
	skipped := append(slices.Clone(l.stored.Skipped), check)
	if err := l.save(ctx, map[string]string{KeySkipped: strings.Join(skipped, ",")}); err != nil {
		return err
	}
	l.stored.Skipped = skipped
	l.publish()
	l.log.Info("setup check skipped", "check", check, "by", by)
	return nil
}

// Complete records that the wizard was finished at now.
func (l *Live) Complete(ctx context.Context, now int64, by string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.save(ctx, map[string]string{KeyCompletedAt: strconv.FormatInt(now, 10)}); err != nil {
		return err
	}
	l.stored.CompletedAt = now
	l.publish()
	l.log.Info("setup completed", "by", by)
	return nil
}

// ParseBaseURL checks a public address and returns it as
// scheme://host[:port]: http or https, a host, no user info, no path
// beyond "/", no query or fragment.
func ParseBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2048 {
		return "", ErrBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", ErrBaseURL
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", ErrBaseURL
		}
	}
	return normalise(u), nil
}

func normalise(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

// ParseTrusted reads the trusted list: addresses and CIDRs, at most
// MaxTrusted, duplicates dropped.
func ParseTrusted(entries []string) ([]netip.Prefix, error) {
	if len(entries) > MaxTrusted {
		return nil, ErrTrusted
	}
	var out []netip.Prefix
	for _, e := range entries {
		if strings.Contains(e, ",") || strings.TrimSpace(e) == "" {
			return nil, ErrTrusted
		}
		p, err := ratelimit.ParsePrefixes(e)
		if err != nil || len(p) != 1 {
			return nil, ErrTrusted
		}
		if !slices.Contains(out, p[0]) {
			out = append(out, p[0])
		}
	}
	return out, nil
}

// PublicEntries are the entries of list not inside loopback or the
// private ranges.
func PublicEntries(list []netip.Prefix) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range list {
		if !IsPrivate(p) {
			out = append(out, p)
		}
	}
	return out
}

// IsPrivate reports whether p lies wholly inside loopback or a private
// range.
func IsPrivate(p netip.Prefix) bool {
	for _, r := range ratelimit.PrivateRanges() {
		if r.Bits() <= p.Bits() && r.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

// FormatPrefixes writes a list as the flag takes it: a bare address for a
// single host, a CIDR otherwise, separated by commas.
func FormatPrefixes(list []netip.Prefix) string {
	parts := make([]string, len(list))
	for i, p := range list {
		parts[i] = FormatPrefix(p)
	}
	return strings.Join(parts, ",")
}

// FormatPrefix writes one entry: a bare address for a single host.
func FormatPrefix(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}
