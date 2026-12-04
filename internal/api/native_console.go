// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// The admin console's Overview, Delivery log and Settings
// (docs/specs/M6a.md, section 2).

// BuildInfo identifies the running binary, for the Overview.
type BuildInfo struct {
	Version, Commit, Date string
}

type busyJSON struct {
	Name     string `json:"name"`
	Messages int    `json:"messages"`
}

type overviewJSON struct {
	Version       string         `json:"version"`
	Commit        string         `json:"commit"`
	BuiltAt       string         `json:"built_at"`
	StartedAt     int64          `json:"started_at"`
	UptimeSeconds int64          `json:"uptime_seconds"`
	DatabaseBytes int64          `json:"database_bytes"`
	Users         int            `json:"users"`
	Topics        int            `json:"topics"`
	Devices       map[string]int `json:"devices"`
	Messages24h   int            `json:"messages_24h"`
	Messages7d    int            `json:"messages_7d"`
	Deliveries24h map[string]int `json:"deliveries_24h"`
	Deliveries7d  map[string]int `json:"deliveries_7d"`
	Busiest       []busyJSON     `json:"busiest"`
	// SignedIn: who would have to sign in again if the session cookie's
	// name changed (turning proxy mode off; docs/specs/T3.md, item 3).
	SignedIn signedInJSON `json:"signed_in"`
	// Grouping24h: what grouping repeats saved in the last day (RC7).
	Grouping24h groupingSavedJSON `json:"grouping_24h"`
}

type signedInJSON struct {
	People   int `json:"people"`
	Sessions int `json:"sessions"`
}

// overview gives the console's first page its figures.
func (h *Handler) overview(w http.ResponseWriter, r *http.Request, _ caller) {
	now := h.now()
	o, err := h.store.Overview(r.Context(), h.workspaceID, now.Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := overviewJSON{
		Version: h.build.Version, Commit: known(h.build.Commit), BuiltAt: known(h.build.Date),
		StartedAt: h.startedAt.Unix(), UptimeSeconds: int64(now.Sub(h.startedAt) / time.Second),
		DatabaseBytes: fileSizes(h.dbPath, h.dbPath+"-wal"),
		Users:         o.Users, Topics: o.Topics, Devices: o.DevicesByState,
		Messages24h: o.Messages24h, Messages7d: o.Messages7d, Deliveries24h: o.Deliveries24h, Deliveries7d: o.Deliveries7d,
		Busiest: []busyJSON{}, SignedIn: signedInJSON{People: o.SignedIn, Sessions: o.Sessions},
	}
	for _, b := range o.Busiest {
		out.Busiest = append(out.Busiest, busyJSON(b))
	}
	saved, err := h.groupingSaved(r.Context(), 0, 0)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out.Grouping24h = *saved
	// Its devices are the device list's, which Diagnostics' Devices card and
	// the list below it count (RC1): one function for all three.
	if h.diagnostics != nil {
		sum, err := h.diagnostics.Devices(r.Context())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Devices = sum.ByState
	}
	writeJSON(w, http.StatusOK, out)
}

func fileSizes(paths ...string) int64 {
	var n int64
	for _, p := range paths {
		if p == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// logRowJSON is a line of the delivery log; Test marks a test
// notification, which has no message or topic.
type logRowJSON struct {
	ID           int64  `json:"id"`
	Test         bool   `json:"test,omitempty"`
	MessageID    string `json:"message_id"`
	MessageTitle string `json:"message_title"`
	MessageText  string `json:"message_text"`
	Topic        string `json:"topic"`
	User         string `json:"user"`
	DeviceID     int64  `json:"device_id"`
	Device       string `json:"device"`
	Status       string `json:"status"`
	Reason       string `json:"reason"`
	// Answer is what the push service said when it refused the push,
	// plain text (T6).
	Answer     string `json:"answer,omitempty"`
	Attempts   int    `json:"attempts"`
	CreatedAt  int64  `json:"created_at"`
	SentAt     int64  `json:"sent_at"`
	ReceivedAt int64  `json:"received_at"`
	// Handler: the newest step of the device's push handler that failed
	// for this delivery, when one was reported (docs/specs/T5.md).
	Handler *diagnostics.HandlerError `json:"handler,omitempty"`
	// Grouped and ClosedAt as deliveryJSON's (RC7). Builder P.
	Grouped  bool  `json:"grouped,omitempty"`
	ClosedAt int64 `json:"closed_at,omitempty"`
}

type logPageJSON struct {
	Rows []logRowJSON `json:"rows"`
	// Next is the cursor of the next page ("" at the end).
	Next string `json:"next"`
}

// maxLogText is how much of a message's text a log row carries.
const maxLogText = 140

// deliveryLog is the delivery log, newest first, paged with ?before=.
// Filters: status, user (user name), topic (name), device (id).
func (h *Handler) deliveryLog(w http.ResponseWriter, r *http.Request, _ caller) {
	ctx := r.Context()
	q := r.URL.Query()
	f := store.DeliveryFilter{Status: q.Get("status"), Limit: 50}
	switch f.Status {
	case "", store.DeliveryQueued, store.DeliverySent, store.DeliveryReceived, store.DeliverySkipped, store.DeliveryFailed:
	default:
		h.fail(w, r, errParamInvalid.with("status"))
		return
	}
	ints := map[string]*int64{"device": &f.DeviceID, "before": &f.Before}
	for k, dst := range ints {
		if v := q.Get(k); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				h.fail(w, r, errParamInvalid.with(k))
				return
			}
			*dst = n
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			h.fail(w, r, errParamInvalid.with("limit"))
			return
		}
		f.Limit = n
	}
	empty := func() { writeJSON(w, http.StatusOK, logPageJSON{Rows: []logRowJSON{}}) }
	if name := q.Get("user"); name != "" {
		u, err := h.store.UserByName(ctx, h.workspaceID, strings.ToLower(name))
		if errors.Is(err, store.ErrNotFound) {
			empty()
			return
		} else if err != nil {
			h.fail(w, r, err)
			return
		}
		f.UserID = u.ID
	}
	if name := q.Get("topic"); name != "" {
		t, err := h.store.TopicByName(ctx, h.workspaceID, name)
		if errors.Is(err, store.ErrNotFound) {
			empty()
			return
		} else if err != nil {
			h.fail(w, r, err)
			return
		}
		f.TopicID = t.ID
	}
	rows, err := h.store.DeliveryLog(ctx, h.workspaceID, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := logPageJSON{Rows: make([]logRowJSON, 0, len(rows))}
	for _, d := range rows {
		text := []rune(d.MessageBody)
		if len(text) > maxLogText {
			text = append(text[:maxLogText], '…')
		}
		out.Rows = append(out.Rows, logRowJSON{ID: d.ID, Test: d.MessageSeq == 0, MessageID: d.MessageID, MessageTitle: d.MessageTitle, MessageText: string(text),
			Topic: d.Topic, User: d.Username, DeviceID: d.DeviceID, Device: d.DeviceLabel, Status: d.Status, Reason: d.Reason, Answer: d.Answer,
			Attempts: d.Attempts, CreatedAt: d.CreatedAt, SentAt: d.SentAt, ReceivedAt: d.ReceivedAt,
			Handler: diagnostics.HandlerErrorOf(d.Handler), Grouped: d.Grouped, ClosedAt: d.ClosedAt})
	}
	if len(rows) == f.Limit {
		out.Next = strconv.FormatInt(rows[len(rows)-1].ID, 10)
	}
	writeJSON(w, http.StatusOK, out)
}

type defaultsJSON struct {
	RetentionDays   int    `json:"retention_days"`
	Visibility      string `json:"visibility"`
	CanCreateTopics bool   `json:"can_create_topics"`
	// Grouping is a new topic's grouping of repeats (RC7).
	Grouping groupingJSON `json:"grouping"`
}

// defaultsPatchJSON changes the defaults: the first three as always, and
// the grouping, or any field of it, only if given.
type defaultsPatchJSON struct {
	RetentionDays   int                `json:"retention_days"`
	Visibility      string             `json:"visibility"`
	CanCreateTopics bool               `json:"can_create_topics"`
	Grouping        *groupingPatchJSON `json:"grouping"`
}

// defaults are the stored defaults with p applied, checked.
func (p *defaultsPatchJSON) defaults(current settings.Defaults) (settings.Defaults, error) {
	g, err := p.Grouping.apply(current.Grouping)
	if err != nil {
		return settings.Defaults{}, err
	}
	d := settings.Defaults{RetentionDays: p.RetentionDays, Visibility: p.Visibility, CanCreateTopics: p.CanCreateTopics, Grouping: g}
	if settings.CheckDefaults(d) != nil {
		return settings.Defaults{}, errDefaultsInvalid
	}
	return d, nil
}

type rateLimitsJSON struct {
	// Locked: --no-rate-limit (or SKIRL_NO_RATE_LIMIT) turned them off
	// at start; By says which.
	Locked bool              `json:"locked"`
	By     string            `json:"by,omitempty"`
	Values map[string]string `json:"values"`
}

// messagesJSON is settings.Messages: sizes in bytes, times in hours.
type messagesJSON struct {
	FileSizeLimit     int64 `json:"file_size_limit"`
	TotalSizeLimit    int64 `json:"total_size_limit"`
	VisitorSizeLimit  int64 `json:"visitor_size_limit"`
	VisitorDailyBytes int64 `json:"visitor_daily_download"`
	ExpiryHours       int   `json:"attachment_expiry_hours"`
	MaxDelayHours     int   `json:"max_delay_hours"`
	ExternalImages    bool  `json:"load_external_images"`
}

func toMessagesJSON(m settings.Messages) messagesJSON {
	return messagesJSON{FileSizeLimit: m.FileSizeLimit, TotalSizeLimit: m.TotalSizeLimit, VisitorSizeLimit: m.VisitorSizeLimit,
		VisitorDailyBytes: m.VisitorDailyBytes, ExpiryHours: int(m.AttachmentExpiry / time.Hour), MaxDelayHours: int(m.MaxDelay / time.Hour),
		ExternalImages: m.ExternalImages}
}

func (j messagesJSON) settings() settings.Messages {
	return settings.Messages{FileSizeLimit: j.FileSizeLimit, TotalSizeLimit: j.TotalSizeLimit, VisitorSizeLimit: j.VisitorSizeLimit,
		VisitorDailyBytes: j.VisitorDailyBytes, AttachmentExpiry: time.Duration(j.ExpiryHours) * time.Hour,
		MaxDelay: time.Duration(j.MaxDelayHours) * time.Hour, ExternalImages: j.ExternalImages}
}

type consoleSettingsJSON struct {
	Defaults   defaultsJSON   `json:"defaults"`
	RateLimits rateLimitsJSON `json:"rate_limits"`
	Messages   messagesJSON   `json:"messages"`
	SignIn     signInJSON     `json:"sign_in"`
	HTTPS      hstsJSON       `json:"https"`
}

func (h *Handler) consoleSettings(r *http.Request) (consoleSettingsJSON, error) {
	d := h.settings.Get().Defaults
	values, err := h.store.Settings(r.Context(), h.workspaceID, ratelimit.SettingsPrefix)
	if err != nil {
		return consoleSettingsJSON{}, err
	}
	all := ratelimit.DefaultSettings()
	for k, v := range values {
		if _, ok := all[k]; ok {
			all[k] = v
		}
	}
	for k, v := range all {
		all[k] = ratelimit.Readable(k, v) // "1 minute", not the table's "1m0s"
	}
	return consoleSettingsJSON{
		Defaults: defaultsJSON{RetentionDays: d.RetentionDays, Visibility: d.Visibility, CanCreateTopics: d.CanCreateTopics,
			Grouping: toGroupingJSON(d.Grouping)},
		RateLimits: rateLimitsJSON{Locked: h.limits.Config().Disabled, By: h.lockedBy["rate_limits"], Values: all},
		Messages:   toMessagesJSON(h.settings.Get().Messages),
		SignIn:     toSignInJSON(h.settings.Get().SignIn),
		HTTPS:      h.hstsSettings(r),
	}, nil
}

// getConsoleSettings answers GET /admin/settings.
func (h *Handler) getConsoleSettings(w http.ResponseWriter, r *http.Request, _ caller) {
	out, err := h.consoleSettings(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type patchSettingsRequest struct {
	Defaults   *defaultsPatchJSON `json:"defaults"`
	RateLimits map[string]string  `json:"rate_limits"`
	Messages   *messagesJSON      `json:"messages"`
	SignIn     *signInPatchJSON   `json:"sign_in"`
	// HTTPS is "HTTPS only" (headers.go): on only from a page on HTTPS.
	HTTPS *struct {
		On bool `json:"on"`
	} `json:"https"`
}

// patchConsoleSettings changes the defaults, the rate limits, the message
// and sign-in settings and "HTTPS only"; each applies at once. The public
// address and the proxy stay on Diagnostics.
func (h *Handler) patchConsoleSettings(w http.ResponseWriter, r *http.Request, c caller) {
	var in patchSettingsRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	ctx := r.Context()
	var defaults settings.Defaults
	if in.Defaults != nil {
		var err error
		if defaults, err = in.Defaults.defaults(h.settings.Get().Defaults); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if in.Messages != nil {
		if err := settings.CheckMessages(in.Messages.settings()); err != nil {
			h.fail(w, r, errMessageSettingsInvalid)
			return
		}
	}
	if in.SignIn != nil && settings.CheckSignIn(in.SignIn.settings()) != nil {
		h.fail(w, r, errLockInvalid)
		return
	}
	if in.HTTPS != nil && in.HTTPS.On {
		if err := h.hstsHere(r); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	var limits ratelimit.Config
	if len(in.RateLimits) > 0 {
		if h.limits.Config().Disabled {
			h.fail(w, r, errRateLimitsLocked)
			return
		}
		current, err := h.consoleSettings(r)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		merged := current.RateLimits.Values
		for k, v := range in.RateLimits {
			if _, ok := merged[k]; !ok {
				h.fail(w, r, errRateLimitInvalid.with("unknown setting "+k))
				return
			}
			merged[k] = strings.TrimSpace(v)
		}
		if limits, err = ratelimit.FromSettings(merged); err != nil {
			h.fail(w, r, errRateLimitInvalid.with(err.Error()))
			return
		}
		for k, v := range in.RateLimits {
			if err := h.store.SetSetting(ctx, h.workspaceID, k, ratelimit.Stored(k, v)); err != nil {
				h.fail(w, r, err)
				return
			}
		}
		h.limits.SetConfig(limits)
		keys := make([]string, 0, len(in.RateLimits))
		for k := range in.RateLimits {
			keys = append(keys, k)
		}
		h.log.Info("rate limits changed", "settings", strings.Join(keys, ","), "by", c.id.User.Username)
	}
	if in.Defaults != nil {
		if err := h.settings.SetDefaults(ctx, defaults, c.id.User.Username); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if in.Messages != nil {
		if err := h.settings.SetMessages(ctx, in.Messages.settings(), c.id.User.Username); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if in.SignIn != nil {
		if err := h.settings.SetSignIn(ctx, in.SignIn.settings(), c.id.User.Username); err != nil {
			h.fail(w, r, err)
			return
		}
		// The streams check their sessions against the Lock after held in
		// memory, which changes after the database (whose change they may
		// have seen first): tell them again now (streams_access.go).
		h.hub.AccessChanged()
	}
	if in.HTTPS != nil {
		if err := h.settings.SetHSTS(ctx, in.HTTPS.On, h.hostOf(r), h.now(), c.id.User.Username); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	out, err := h.consoleSettings(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type adminTopicJSON struct {
	Name            string `json:"name"`
	DisplayName     string `json:"display_name"`
	Visibility      string `json:"visibility"`
	RetentionDays   int    `json:"retention_days"`
	CreatedBy       string `json:"created_by,omitempty"`
	Messages        int    `json:"messages"`
	Subscribers     int    `json:"subscribers"`
	LastMessageTime int64  `json:"last_message_time"`
}

// adminTopics lists every topic with its counts, for Admin → Topics.
func (h *Handler) adminTopics(w http.ResponseWriter, r *http.Request, _ caller) {
	topics, err := h.store.AdminTopics(r.Context(), h.workspaceID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]adminTopicJSON, 0, len(topics))
	for _, t := range topics {
		out = append(out, adminTopicJSON{Name: t.Name, DisplayName: t.DisplayName, Visibility: t.Visibility, RetentionDays: t.RetentionDays,
			CreatedBy: t.CreatedByName, Messages: t.Messages, Subscribers: t.Subscribers, LastMessageTime: t.LastMessageTime})
	}
	writeJSON(w, http.StatusOK, out)
}

// known is "" for a build detail the binary does not know (an image built
// without --build-arg DATE says "unknown"): the page then leaves it out.
func known(s string) string {
	if s == "unknown" {
		return ""
	}
	return s
}
