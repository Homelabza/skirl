// SPDX-License-Identifier: AGPL-3.0-only

// Package tmpl renders message templates: Go text/template run against a
// publisher's JSON body (docs/specs/M6c.md). Every template is hostile
// input. The language, the functions, the limits and the error codes are
// ntfy v2.38.2's, so a template written for ntfy gives ntfy's output; the
// bounds go further where ntfy's left room (one deadline per publish, an
// allocation budget, at most four renders at once).
//
// The template package is internal/tmpl/gotext: Go's text/template with a
// render that stops when its context is done (the standard one cannot be
// interrupted) and hooks that vet printed values and function results.
package tmpl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/shorten"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
	"github.com/homelabza/skirl/internal/tmpl/gotext"
)

// Limits. The first five are ntfy v2.38.2's (server/server_template.go and
// server.go); the rest are Skirl's.
const (
	MaxTemplateBytes = 32 * 1024              // one template's source
	MaxBodyBytes     = 128 * 1024             // the JSON body (ntfy reads max(message limit, 128 KiB))
	MaxOutputBytes   = 1024 * 1024            // what one render may write
	MaxMessageBytes  = 4096                   // a rendered title or message
	Timeout          = 100 * time.Millisecond // all of a publish's renders together

	MaxRenders = 4               // renders at once, per server, shared fairly between senders (slots.go)
	QueueWait  = 2 * time.Second // how long a publish waits for one
	// Budget is the memory one publish's template functions may make, and
	// what its parts keep (funcs.Meter): every text, list and dict a call
	// makes counts, copies included.
	Budget = 4 << 20
)

// Error is a render that failed, with ntfy's error code.
type Error struct {
	Code int
	// Detail is ntfy's wrapped detail, if any: for a template that does not
	// parse or stops while it runs, Go's message, which quotes the
	// template's text where it stopped. Only whoever may read the template
	// sees it (Public is for the others).
	Detail string
	// Part is the part that failed ("github (message)", "message query
	// parameter"), and Line and Column where in it (1-based; 0 unknown),
	// for a template that does not parse or stops while it runs.
	Part         string
	Line, Column int
	err          error
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("template error %d", e.Code)
	}
	return fmt.Sprintf("template error %d: %s", e.Code, e.Detail)
}

func (e *Error) Unwrap() error { return e.err }

// Public is what may be told to a sender who cannot read the template, a
// saved one's (SEC1 TMPL4): the part that failed and where, and which of
// the engine's own limits stopped it, never Go's message, which quotes the
// template's text (a key or a gate's secret written into it). Admins see
// Detail in Admin → Templates' preview.
func (e *Error) Public() string {
	var b strings.Builder
	if e.Part != "" {
		b.WriteString("template " + e.Part)
	}
	if e.Line > 0 {
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "line %d", e.Line)
		if e.Column > 0 {
			fmt.Fprintf(&b, ", column %d", e.Column)
		}
	}
	if reason, ok := limitReason(e.err); ok {
		if b.Len() > 0 {
			b.WriteString(": ")
		}
		b.WriteString(reason)
	}
	return b.String()
}

// limitReason is the fixed text of one of the engine's limits in err's
// chain: words of Skirl's own, never the template's.
func limitReason(err error) (string, bool) {
	switch {
	case err == nil:
		return "", false
	case errors.Is(err, errOutputLimit):
		return errOutputLimit.Error(), true
	case errors.Is(err, funcs.ErrBudget):
		return fmt.Sprintf("%s (%d MB)", funcs.ErrBudget, Budget>>20), true
	}
	return funcs.LimitReason(err)
}

// failed is a template that did not parse (CodeParse) or stopped while it
// ran (CodeExecute), with the part and where Go's message points.
func failed(code int, part, detail string, err error) *Error {
	e := &Error{Code: code, Detail: detail, Part: part, err: err}
	if m := goPosition.FindStringSubmatch(err.Error()); m != nil {
		e.Line, _ = strconv.Atoi(m[1])
		e.Column, _ = strconv.Atoi(m[2])
	}
	return e
}

// goPosition is where Go's template errors start: "template: :3:14: …" or
// "template: :3: …" (the templates have no name).
var goPosition = regexp.MustCompile(`^template: [^:]*:(\d+)(?::(\d+))?:`)

// ntfy's codes (server/errors.go), and Skirl's.
const (
	CodeTooLarge         = 40041 // a rendered title or message over 4096 bytes
	CodeNotJSON          = 40042
	CodeParse            = 40043
	CodeDisallowed       = 40044
	CodeExecute          = 40045
	CodeNotFound         = 40047 // no template of that name
	CodeTimeout          = 40055
	CodeTemplateTooLarge = 40056
	CodeBodyTooLarge     = 41303 // 413: the JSON body over MaxBodyBytes
	CodeBusy             = 42915 // 429: no render slot within QueueWait (Skirl)
	CodeEventsInvalid    = 40083 // ?events= names an unknown event (Skirl)
)

// ErrDropped ends a publish that is accepted and dropped: the template called
// skip, its event is empty, or the sender switched that event off.
var ErrDropped = errors.New("dropped by the template")

// Funcs supplies a render's function map, bound to the publish's meter, and
// the check every printed value passes (funcs.Map and funcs.Printable in
// production).
type Funcs struct {
	Map       func(*funcs.Meter) map[string]any
	Printable func(*funcs.Meter, ...any) error
}

// Engine renders templates, at most MaxRenders at once.
type Engine struct {
	slots *slots
	funcs Funcs
	now   func() time.Time
}

// New returns an engine.
func New(f Funcs) *Engine {
	return &Engine{slots: newSlots(MaxRenders), funcs: f, now: time.Now}
}

// Render is one publish's renders: they share one deadline, one budget
// (its meter), one decoded body and one render slot. Close it when done.
type Render struct {
	e       *Engine
	ctx     context.Context
	cancel  context.CancelFunc
	meter   *funcs.Meter
	data    any
	body    []byte // as sent, for auto (generic.go)
	guess   *Guess
	stated  Stated
	headers http.Header
	event   string
	release func()
}

// Begin takes a render slot (waiting up to QueueWait; the sender is ctx's,
// WithSender) and decodes body. The deadline starts once the slot is held
// and the body decoded, as in ntfy, where a slow upload is not counted
// against it.
func (e *Engine) Begin(ctx context.Context, body []byte, headers http.Header) (*Render, error) {
	return e.begin(ctx, body, headers, false)
}

// BeginAny is Begin for a template that takes any body (File.AnyBody): one
// that is not JSON is its text.
func (e *Engine) BeginAny(ctx context.Context, body []byte, headers http.Header) (*Render, error) {
	return e.begin(ctx, body, headers, true)
}

func (e *Engine) begin(ctx context.Context, body []byte, headers http.Header, anyBody bool) (*Render, error) {
	if len(body) > MaxBodyBytes {
		return nil, &Error{Code: CodeBodyTooLarge}
	}
	release, err := e.take(ctx)
	if err != nil {
		return nil, err
	}
	var data any
	if err := json.Unmarshal(bytes.TrimSpace(body), &data); err != nil {
		if !anyBody {
			release()
			return nil, &Error{Code: CodeNotJSON, err: err}
		}
		data = strings.TrimSpace(string(body))
	}
	rctx, cancel := context.WithTimeout(ctx, Timeout)
	return &Render{e: e, ctx: rctx, cancel: cancel, meter: funcs.NewMeter(rctx, Budget), data: data, body: body,
		headers: headers, release: release}, nil
}

// Captured is a body to guess, and the type it was sent with.
type Captured struct {
	Body        []byte
	ContentType string
}

// GuessBodies is what the generic template makes of each of bodies ("Listen
// for a real message"), under a publish's limits: it takes a render slot
// for ctx's sender (waiting up to QueueWait) and stops at the deadline,
// Timeout for all of them. A body there was no time left for has no guess
// (ok is false for it).
func (e *Engine) GuessBodies(ctx context.Context, bodies []Captured) (guesses []Guess, ok []bool, err error) {
	release, err := e.take(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	gctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	guesses, ok = make([]Guess, len(bodies)), make([]bool, len(bodies))
	for i, b := range bodies {
		g, err := GuessBodyContext(gctx, b.Body, b.ContentType)
		if err != nil {
			break
		}
		guesses[i], ok[i] = g, true
	}
	return guesses, ok, nil
}

// take waits up to QueueWait for a render slot for ctx's sender, and gives
// the function that gives it back.
func (e *Engine) take(ctx context.Context) (func(), error) {
	sender := senderOf(ctx)
	if !e.slots.acquire(ctx, sender, QueueWait) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, &Error{Code: CodeBusy}
	}
	return func() { e.slots.release(sender) }, nil
}

// Stated is what a publish's sender stated outright, in headers or the
// address by ntfy's names (X-Title, ?t=, X-Priority, ...): auto gives it in
// place of its guess (docs/specs/T3.md, D8). Tags are comma-separated.
type Stated struct {
	Title, Message, Priority, Tags, Link, SequenceID string
}

// SetStated tells auto what the sender stated.
func (r *Render) SetStated(s Stated) { r.stated = s }

// Event is the event a named template saw (also when it was dropped).
func (r *Render) Event() string { return r.event }

// Close releases the render slot.
func (r *Render) Close() {
	r.cancel()
	r.meter.Close()
	if r.release != nil {
		r.release()
		r.release = nil
	}
}

// mode is how a template is read: ntfy's way exactly (inline), or Skirl's
// for named templates (a missing value prints as nothing, and the extra
// functions header, skip, event, auto and shorten exist).
type mode int

const (
	modeInline mode = iota
	modeNamed
)

// Inline renders one part of an inline template ("message query
// parameter", "title query parameter", "priority query parameter").
func (r *Render) Inline(name, src string) (string, error) {
	return r.render(name, src, modeInline)
}

func (r *Render) render(name, src string, m mode) (string, error) {
	if len(src) > MaxTemplateBytes {
		return "", &Error{Code: CodeTemplateTooLarge}
	}
	// The meter may have seen the deadline pass on the clock before the
	// context's timer fired: the publish's next part has no time left either.
	if r.meter.Stopped() {
		return "", &Error{Code: CodeTimeout, err: context.DeadlineExceeded}
	}
	var buf bytes.Buffer
	w := &capped{w: &buf, left: MaxOutputBytes}
	print := func(v any) error {
		// A text longer than the output has left is refused before fmt
		// copies it.
		if s, ok := v.(string); ok && len(s) > w.left {
			return errOutputLimit
		}
		return r.e.funcs.Printable(r.meter, v)
	}
	t := gotext.New("").Funcs(r.funcMap(m)).PrintCheck(print).ResultCheck(r.meter.Charge)
	if m == modeNamed {
		t = t.EmptyMissing()
	}
	t, err := t.Parse(src)
	if err != nil {
		return "", failed(CodeParse, name, err.Error(), err)
	}
	if disallowed(t) {
		return "", &Error{Code: CodeDisallowed}
	}
	if err := t.ExecuteContext(r.ctx, w, r.data); err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return "", &Error{Code: CodeTimeout, err: err}
		case errors.Is(err, errSkip):
			return "", ErrDropped
		}
		return "", failed(CodeExecute, name, fmt.Sprintf("template %s: %s", name, err.Error()), err)
	}
	// As ntfy: a "\n" left outside actions becomes a newline, then the
	// result is trimmed. What a part made is kept until the publish is
	// done, so it counts against the budget too.
	out := strings.TrimSpace(strings.ReplaceAll(buf.String(), `\n`, "\n"))
	if err := r.meter.Keep(int64(len(out))); err != nil {
		return "", failed(CodeExecute, name, fmt.Sprintf("template %s: %s", name, err.Error()), err)
	}
	return out, nil
}

// errSkip is what skip returns; the render becomes ErrDropped.
var errSkip = errors.New("skip")

// funcMap is the render's functions: ntfy's set, and for named templates
// header, skip, event, auto and shorten.
func (r *Render) funcMap(m mode) map[string]any {
	fm := r.e.funcs.Map(r.meter)
	fm["eq"] = r.eq
	if m == modeNamed {
		fm["header"] = r.header
		fm["skip"] = func() (string, error) { return "", errSkip }
		fm["event"] = func() string { return r.event }
		fm["auto"] = r.auto
		fm["shorten"] = func(n int, s string) string { return shorten.Runes(s, n) }
	}
	return fm
}

// auto is a part as the sender stated it, else as generic works it out
// from the body (generic.go): title, message, priority, tags, link or
// sequence_id. The guess runs under the render's deadline.
func (r *Render) auto(part string) (string, error) {
	pick := func(stated string, guessed func(*Guess) string) (string, error) {
		if stated != "" {
			return stated, nil
		}
		if r.guess == nil {
			g, err := GuessBodyContext(r.ctx, r.body, r.headers.Get("Content-Type"))
			if err != nil {
				return "", err
			}
			r.guess = &g
		}
		return guessed(r.guess), nil
	}
	switch part {
	case "title":
		return pick(r.stated.Title, func(g *Guess) string { return g.Title })
	case "message":
		return pick(r.stated.Message, func(g *Guess) string { return g.Message })
	case "priority":
		return pick(r.stated.Priority, func(g *Guess) string { return g.Priority })
	case "tags":
		return pick(r.stated.Tags, func(g *Guess) string { return g.Tags })
	case "link":
		return pick(r.stated.Link, func(g *Guess) string { return g.Click })
	case "sequence_id":
		return pick(r.stated.SequenceID, func(g *Guess) string { return g.SequenceID })
	}
	return "", fmt.Errorf("auto knows title, message, priority, tags, link and sequence_id, not %q", part)
}

// eq is the builtin eq, checking the deadline between its comparisons: it
// compares its first argument with each of the others, and a template of
// 32 KB can give it some 10,000 others, each a long text that differs only
// at its end. The answers are the builtin's: it stops at the first equal one
// or the first that cannot be compared.
func (r *Render) eq(arg1 reflect.Value, arg2 ...reflect.Value) (bool, error) {
	if len(arg2) == 0 {
		return gotext.Eq(arg1)
	}
	for _, a := range arg2 {
		r.meter.Check()
		if ok, err := gotext.Eq(arg1, a); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

// hidden headers read as empty: credentials, and what proxies add.
var hidden = map[string]bool{
	"Authorization": true, "Proxy-Authorization": true, "Cookie": true, "Forwarded": true, "Via": true,
	"X-Real-Ip": true, "True-Client-Ip": true, "Cf-Connecting-Ip": true, "X-Client-Ip": true,
}

// header is a request header of the publish, or "" (docs/specs/M6c.md, section 3).
func (r *Render) header(name string) string {
	k := http.CanonicalHeaderKey(strings.TrimSpace(name))
	if hidden[k] || strings.HasPrefix(k, "X-Forwarded-") || r.headers == nil {
		return ""
	}
	return r.headers.Get(k)
}

// capped writes at most left bytes, then fails, as ntfy's limit writer.
type capped struct {
	w    *bytes.Buffer
	left int
}

var errOutputLimit = errors.New("limit reached")

func (c *capped) Write(p []byte) (int, error) {
	if len(p) > c.left {
		return 0, errOutputLimit
	}
	c.left -= len(p)
	return c.w.Write(p)
}
