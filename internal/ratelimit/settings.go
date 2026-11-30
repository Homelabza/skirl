// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/durations"
)

// SettingsPrefix starts every rate-limit key in the settings table. The
// values are read at startup; Admin → Settings changes them at once
// (Limiter.SetConfig). 0 turns a limit off.
const SettingsPrefix = "ratelimit."

// Setting keys.
const (
	KeyAnonRequestBurst  = "ratelimit.anonymous.request_burst"
	KeyAnonRequestEvery  = "ratelimit.anonymous.request_replenish"
	KeyAnonSubscriptions = "ratelimit.anonymous.subscriptions"
	KeyAuthRequestBurst  = "ratelimit.authenticated.request_burst"
	KeyAuthRequestEvery  = "ratelimit.authenticated.request_replenish"
	KeyAuthSubscriptions = "ratelimit.authenticated.subscriptions"
	KeyAuthTopicBurst    = "ratelimit.authenticated.topic_creation_burst"
	KeyAuthTopicEvery    = "ratelimit.authenticated.topic_creation_replenish"
	KeyFailedLogins      = "ratelimit.failed_logins.limit"
	KeyFailedLoginWindow = "ratelimit.failed_logins.window"
	KeyExempt            = "ratelimit.exempt"
)

const durationSettingExample = "a length of time such as 5 seconds, 500 ms or 10 minutes"

// durationKeys are the settings that hold a length of time. The settings
// table keeps each as Go writes it ("1m0s"), which every release reads; the
// API shows it as people write it ("1 minute") and takes either.
var durationKeys = map[string]bool{KeyAnonRequestEvery: true, KeyAuthRequestEvery: true, KeyAuthTopicEvery: true, KeyFailedLoginWindow: true}

// Readable is a stored value as Admin → Settings shows it: a length of
// time in words ("1 minute"), anything else as it is.
func Readable(key, value string) string {
	if durationKeys[key] {
		if d, err := durations.Parse(value); err == nil {
			return durations.Format(d)
		}
	}
	return value
}

// Stored is a value given for key as the settings table keeps it: a length
// of time as Go writes it ("1 minute" and "60s" are kept as "1m0s"),
// anything else trimmed. FromSettings says whether it is valid.
func Stored(key, value string) string {
	value = strings.TrimSpace(value)
	if durationKeys[key] {
		if d, err := durations.Parse(value); err == nil {
			return d.String()
		}
	}
	return value
}

// DefaultSettings is DefaultConfig as settings rows.
func DefaultSettings() map[string]string {
	c := DefaultConfig()
	return map[string]string{
		KeyAnonRequestBurst:  strconv.Itoa(c.Anonymous.RequestBurst),
		KeyAnonRequestEvery:  c.Anonymous.RequestEvery.String(),
		KeyAnonSubscriptions: strconv.Itoa(c.Anonymous.Subscriptions),
		KeyAuthRequestBurst:  strconv.Itoa(c.Authenticated.RequestBurst),
		KeyAuthRequestEvery:  c.Authenticated.RequestEvery.String(),
		KeyAuthSubscriptions: strconv.Itoa(c.Authenticated.Subscriptions),
		KeyAuthTopicBurst:    strconv.Itoa(c.Authenticated.TopicBurst),
		KeyAuthTopicEvery:    c.Authenticated.TopicEvery.String(),
		KeyFailedLogins:      strconv.Itoa(c.FailedLogins),
		KeyFailedLoginWindow: c.FailedLoginWindow.String(),
		KeyExempt:            "",
	}
}

// FromSettings builds a Config from settings rows. Missing keys keep their
// defaults; a malformed value is an error naming the key.
func FromSettings(s map[string]string) (Config, error) {
	c := DefaultConfig()
	ints := map[string]*int{
		KeyAnonRequestBurst: &c.Anonymous.RequestBurst, KeyAnonSubscriptions: &c.Anonymous.Subscriptions,
		KeyAuthRequestBurst: &c.Authenticated.RequestBurst, KeyAuthSubscriptions: &c.Authenticated.Subscriptions,
		KeyAuthTopicBurst: &c.Authenticated.TopicBurst, KeyFailedLogins: &c.FailedLogins,
	}
	for k, dst := range ints {
		v, ok := s[k]
		if !ok {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("setting %s = %q: want a whole number, 0 or more", k, v)
		}
		*dst = n
	}
	times := map[string]*time.Duration{
		KeyAnonRequestEvery: &c.Anonymous.RequestEvery, KeyAuthRequestEvery: &c.Authenticated.RequestEvery,
		KeyAuthTopicEvery: &c.Authenticated.TopicEvery, KeyFailedLoginWindow: &c.FailedLoginWindow,
	}
	for k, dst := range times {
		v, ok := s[k]
		if !ok {
			continue
		}
		d, err := durations.Parse(v)
		if err != nil {
			return Config{}, fmt.Errorf("setting %s = %q: want %s", k, v, durationSettingExample)
		}
		*dst = d
	}
	if v := s[KeyExempt]; v != "" {
		p, err := ParsePrefixes(v)
		if err != nil {
			return Config{}, fmt.Errorf("setting %s: %w", KeyExempt, err)
		}
		c.Exempt = p
	}
	return c, nil
}
