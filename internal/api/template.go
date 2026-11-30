// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/shorten"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// Publishing with a template (docs/specs/M6c.md, section 2). X-Template
// (Template, Tpl, ?template=, ?tpl=) set to yes/1 (any value ntfy reads as
// a boolean) makes the message, title and priority parameters templates,
// exactly as in ntfy; any other value names a custom or built-in template.
// The JSON body is the data. The result goes through the ordinary publish
// path. A file name or a link to a file elsewhere takes precedence, as in
// ntfy, and the body is then not a template's data.

var (
	pTemplate = []string{"X-Template", "Template", "Tpl"}
	pEvents   = []string{"X-Events", "Events"}
)

// ntfy's errors for templates (server/errors.go), and Skirl's.
var (
	errTemplateTooLargeAfter = &apiError{Code: 40041, HTTP: http.StatusBadRequest, Message: "invalid request: message or title is too large after replacing template", Link: linkTemplates}
	errTemplateNotJSON       = &apiError{Code: 40042, HTTP: http.StatusBadRequest, Message: "invalid request: message body must be JSON if templating is enabled", Link: linkTemplates}
	errTemplateParse         = &apiError{Code: 40043, HTTP: http.StatusBadRequest, Message: "invalid request: could not parse template", Link: linkTemplates}
	errTemplateDisallowed    = &apiError{Code: 40044, HTTP: http.StatusBadRequest, Message: "invalid request: template contains disallowed function calls, e.g. template, call, define, or block", Link: linkTemplates}
	errTemplateExecute       = &apiError{Code: 40045, HTTP: http.StatusBadRequest, Message: "invalid request: template execution failed", Link: linkTemplates}
	errTemplateNotFound      = &apiError{Code: 40047, HTTP: http.StatusBadRequest, Message: "invalid request: template file not found", Link: linkTemplates}
	errTemplateTimeout       = &apiError{Code: 40055, HTTP: http.StatusBadRequest, Message: "invalid request: template execution timed out", Link: linkTemplates}
	errTemplateTooLarge      = &apiError{Code: 40056, HTTP: http.StatusBadRequest, Message: "invalid request: template too large", Link: linkTemplates}
	errTemplateEvents        = &apiError{Code: 40083, HTTP: http.StatusBadRequest, Message: "invalid request: events"}
	errTemplatesBusy         = &apiError{Code: 42972, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many templates being rendered, try again"}
)

const linkTemplates = "https://ntfy.sh/docs/publish/#message-templating"

// templateSender is r's context naming who renders, for sharing the render
// slots fairly (tmpl.WithSender): the token that authenticated the request,
// else the person signed in, else the address it came from (an IPv6
// address by its /64, as the rate limits count it); in the group of the
// person the token or session is of, or of everyone who sends without one.
func templateSender(r *http.Request) context.Context {
	c := callerOf(r)
	s := tmpl.Sender{Group: "anonymous"}
	if c.id.User != nil {
		s.Group = "user:" + strconv.FormatInt(c.id.User.ID, 10)
	}
	switch {
	case c.id.Token != nil:
		s.Name = "token:" + strconv.FormatInt(c.id.Token.ID, 10)
	case c.id.User != nil:
		s.Name = s.Group
	default:
		a := c.addr.Unmap()
		if p, err := a.Prefix(64); a.Is6() && err == nil {
			s.Name = "addr:" + p.String()
		} else {
			s.Name = "addr:" + a.String()
		}
	}
	return tmpl.WithSender(r.Context(), s)
}

// templateError maps an engine error to the API's.
func templateError(err error) error {
	var e *tmpl.Error
	if !errors.As(err, &e) {
		return err
	}
	base := map[int]*apiError{
		tmpl.CodeTooLarge: errTemplateTooLargeAfter, tmpl.CodeNotJSON: errTemplateNotJSON, tmpl.CodeParse: errTemplateParse,
		tmpl.CodeDisallowed: errTemplateDisallowed, tmpl.CodeExecute: errTemplateExecute, tmpl.CodeNotFound: errTemplateNotFound,
		tmpl.CodeTimeout: errTemplateTimeout, tmpl.CodeTemplateTooLarge: errTemplateTooLarge, tmpl.CodeBodyTooLarge: errJSONBodyTooLarge,
		tmpl.CodeBusy: errTemplatesBusy, tmpl.CodeEventsInvalid: errTemplateEvents,
	}[e.Code]
	switch {
	case base == nil:
		return err
	case e.Code == tmpl.CodeBusy:
		return tooMany(base, time.Second) // a slot comes free within a render's deadline
	case e.Detail != "":
		return base.with(e.Detail)
	}
	return base
}

// savedTemplateError is templateError for a template named in the request,
// a saved or built-in one, whose text its sender may not read (SEC1 TMPL4):
// one that does not parse or stops while it runs is answered with the part
// that failed, where, and which of the engine's limits stopped it, never
// with Go's message, which quotes the template's text where it stopped (a
// key or a gate's secret written into it). An admin sees the whole message
// in Admin → Templates' preview, given the same body.
func savedTemplateError(err error) error {
	var e *tmpl.Error
	if !errors.As(err, &e) || (e.Code != tmpl.CodeParse && e.Code != tmpl.CodeExecute) {
		return templateError(err)
	}
	base := errTemplateExecute
	if e.Code == tmpl.CodeParse {
		base = errTemplateParse
	}
	if p := e.Public(); p != "" {
		return base.with(p + " (Admin → Templates' preview shows why)")
	}
	return base
}

// lookupTemplate is a named template: the workspace's own, else a built-in.
// Another name for a built-in (auto, forgejo) means that template, the
// workspace's copy of it included.
func (h *Handler) lookupTemplate(ctx context.Context, name string) (*tmpl.File, error) {
	if !tmpl.Requestable(name) {
		return nil, errTemplateNotFound
	}
	name = tmpl.Canonical(name)
	st, err := h.store.TemplateByName(ctx, h.workspaceID, name)
	switch {
	case err == nil:
		f, err := fileFromStore(st)
		if err != nil {
			return nil, err
		}
		tmpl.Adopt(name, f)
		return f, nil
	case !errors.Is(err, store.ErrNotFound):
		return nil, err
	}
	if f, _, ok := tmpl.Builtin(name); ok {
		return f, nil
	}
	return nil, errTemplateNotFound
}

func fileFromStore(st store.Template) (*tmpl.File, error) {
	f := &tmpl.File{Title: st.Title, Message: st.Message, Priority: st.Priority, Tags: st.Tags, Click: st.Click,
		SequenceID: st.SequenceID, Event: st.Event, Reply: st.Reply}
	if err := json.Unmarshal([]byte(st.Actions), &f.Actions); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(st.Events), &f.Events); err != nil {
		return nil, err
	}
	return f, nil
}

// applyTemplate renders pr's template against the request body and puts
// the result in pr. ErrDropped: answer as delivered, store nothing.
func (h *Handler) applyTemplate(r *http.Request, pr *publishRequest) error {
	if h.templates == nil {
		return errTemplateNotFound
	}
	var file *tmpl.File
	var on map[string]bool
	if !tmpl.IsInline(pr.template) {
		f, err := h.lookupTemplate(r.Context(), pr.template)
		if err != nil {
			return err
		}
		if on, err = f.Selected(pr.events); err != nil {
			return templateError(err)
		}
		file, pr.reply, pr.named = f, f.Reply, tmpl.Canonical(pr.template)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, tmpl.MaxBodyBytes+1))
	if err != nil {
		return err
	}
	begin := h.templates.Begin
	if file != nil && file.AnyBody {
		begin = h.templates.BeginAny // generic: a body that is not JSON is the message
	}
	rd, err := begin(templateSender(r), body, r.Header)
	if err != nil {
		return templateError(err)
	}
	defer rd.Close()
	rd.SetStated(pr.stated())
	if file == nil {
		err = h.renderInline(rd, pr)
	} else {
		err = h.renderNamed(rd, pr, file, on)
	}
	if err != nil {
		if errors.Is(err, tmpl.ErrDropped) {
			pr.dropped = rd.Event()
			return err
		}
		if file != nil {
			return savedTemplateError(err)
		}
		return templateError(err) // the sender's own text: Go's message, as ntfy answers
	}
	// As ntfy, after rendering: neither over the message limit, and the
	// text made valid UTF-8 without NULs. A built-in shortens what it made
	// to fit instead (docs/specs/T3.md, D12).
	if file != nil && file.Fit {
		pr.title = shorten.Bytes(sanitizeText(pr.title), tmpl.MaxMessageBytes)
		pr.message = shorten.Bytes(sanitizeText(pr.message), tmpl.MaxMessageBytes)
	}
	if len(pr.title) > tmpl.MaxMessageBytes || len(pr.message) > tmpl.MaxMessageBytes {
		return errTemplateTooLargeAfter
	}
	pr.title, pr.message, pr.click = sanitizeText(pr.title), sanitizeText(pr.message), sanitizeText(pr.click)
	for i, t := range pr.tags {
		pr.tags[i] = sanitizeText(t)
	}
	pr.template = "" // rendered: from here on an ordinary publish
	return nil
}

// stated is what the sender stated outright, which auto gives in place of
// generic's guess (docs/specs/T3.md, D8).
func (pr *publishRequest) stated() tmpl.Stated {
	return tmpl.Stated{Title: pr.title, Message: pr.message, Priority: pr.priorityText, Tags: strings.Join(pr.tags, ","),
		Link: pr.click, SequenceID: pr.sequenceID}
}

// sanitizeText is ntfy's: invalid UTF-8 becomes U+FFFD, NULs go.
func sanitizeText(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.ReplaceAll(s, "\x00", "")
}

// renderInline is ntfy's inline mode: message, then title, then priority.
func (h *Handler) renderInline(rd *tmpl.Render, pr *publishRequest) error {
	var err error
	if pr.message, err = rd.Inline("message query parameter", pr.message); err != nil {
		return err
	}
	if pr.title, err = rd.Inline("title query parameter", pr.title); err != nil {
		return err
	}
	if pr.priorityText != "" {
		p, err := rd.Inline("priority query parameter", pr.priorityText)
		if err != nil {
			return err
		}
		if pr.priority, err = parsePriority(p); err != nil {
			return err
		}
	}
	return nil
}

// renderNamed renders a named template, then takes what it set.
func (h *Handler) renderNamed(rd *tmpl.Render, pr *publishRequest, f *tmpl.File, on map[string]bool) error {
	out, err := rd.File(pr.template, f, on, pr.priorityText)
	if err != nil {
		return err
	}
	if f.Message != nil {
		pr.message = out.Message
	}
	if f.Title != nil {
		pr.title = out.Title
	}
	if out.Priority != "" {
		if pr.priority, err = parsePriority(out.Priority); err != nil {
			return err
		}
	}
	// The template's tags are added to the sender's; one the sender sent
	// already (as auto "tags" gives them) is not added twice.
	for _, t := range out.Tags {
		if !slices.Contains(pr.tags, t) {
			pr.tags = append(pr.tags, t)
		}
	}
	if err := checkTags(pr.tags); err != nil {
		return err
	}
	if out.Click != "" {
		pr.click = out.Click
	}
	if out.SequenceID != "" {
		if err := checkSequenceID(out.SequenceID); err != nil {
			return err
		}
		pr.sequenceID = out.SequenceID
	}
	// A button whose URL the web app would not link is dropped (the M3
	// allow-list); the request's own come first, three at most.
	for _, a := range out.Actions {
		if len(pr.actions) >= tmpl.MaxActions || !linkable(a.URL) {
			continue
		}
		pr.actions = append(pr.actions, action{ID: randomID(actionIDLen), Action: "view", Label: a.Label, URL: a.URL})
	}
	return nil
}

// linkable is the web app's link allow-list (web/src/lib/links.ts).
func linkable(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto", "tel", "geo":
		return true
	}
	return false
}

// writeReply answers a templated publish as its template asks: ok (the
// text ok), empty (204), or the message (wire; for a dropped one, a short
// JSON object saying so).
func writeReply(w http.ResponseWriter, reply string, wire *wireMessage, event string) {
	switch reply {
	case tmpl.ReplyOK:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok")
	case tmpl.ReplyEmpty:
		w.WriteHeader(http.StatusNoContent)
	default:
		if wire != nil {
			writeJSON(w, http.StatusOK, wire)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Dropped bool   `json:"dropped"`
			Event   string `json:"event,omitempty"`
		}{true, event})
	}
}
