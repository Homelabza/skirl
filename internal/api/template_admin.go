// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/homelabza/skirl/internal/emoji"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// Admin → Templates (docs/specs/M6c.md, sections 3 and 4):
//
//	GET    /api/v1/admin/templates          built-ins (with their text) and custom ones
//	PUT    /api/v1/admin/templates/{name}   create or replace a custom one
//	DELETE /api/v1/admin/templates/{name}   delete it (a built-in it replaced comes back)
//	POST   /api/v1/admin/templates/preview  render parts against a sample, as a publish would
//	POST   /api/v1/admin/templates/renamed/dismiss  take the note of what the upgrade renamed away

// templateParts is a template's parts as the API carries them; a null part
// is not set.
type templateParts struct {
	Title      *string          `json:"title"`
	Message    *string          `json:"message"`
	Priority   *string          `json:"priority"`
	Tags       *string          `json:"tags"`
	Click      *string          `json:"click"`
	SequenceID *string          `json:"sequence_id"`
	Event      *string          `json:"event"`
	Actions    []tmpl.Action    `json:"actions"`
	Events     []tmpl.EventKind `json:"events"`
	Reply      string           `json:"reply"`
}

func (p templateParts) file() *tmpl.File {
	return &tmpl.File{Title: p.Title, Message: p.Message, Priority: p.Priority, Tags: p.Tags, Click: p.Click,
		SequenceID: p.SequenceID, Event: p.Event, Actions: p.Actions, Events: p.Events, Reply: p.Reply}
}

func partsOf(f *tmpl.File) templateParts {
	p := templateParts{Title: f.Title, Message: f.Message, Priority: f.Priority, Tags: f.Tags, Click: f.Click,
		SequenceID: f.SequenceID, Event: f.Event, Actions: f.Actions, Events: f.Events, Reply: f.Reply}
	if p.Actions == nil {
		p.Actions = []tmpl.Action{}
	}
	if p.Events == nil {
		p.Events = []tmpl.EventKind{}
	}
	return p
}

type templateJSON struct {
	Name string `json:"name"`
	templateParts
	// Builtin: Skirl's own (its text is the built-in's); Replaced: a custom
	// template of the same name is in force instead. Custom: stored here;
	// Replaces: it takes a built-in's place.
	Builtin   bool     `json:"builtin"`
	Replaced  bool     `json:"replaced,omitempty"`
	Custom    bool     `json:"custom"`
	Replaces  bool     `json:"replaces,omitempty"`
	Aliases   []string `json:"aliases,omitempty"`
	Source    string   `json:"source,omitempty"`
	UpdatedAt int64    `json:"updated_at,omitempty"`
	UpdatedBy string   `json:"updated_by,omitempty"`
}

func (h *Handler) listTemplates(w http.ResponseWriter, r *http.Request, _ caller) {
	custom, err := h.store.Templates(r.Context(), h.workspaceID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	mine := map[string]bool{}
	for _, t := range custom {
		mine[t.Name] = true
	}
	out := []templateJSON{}
	for _, n := range tmpl.BuiltinNames() {
		f, src, _ := tmpl.Builtin(n)
		out = append(out, templateJSON{Name: n, templateParts: partsOf(f), Builtin: true, Replaced: mine[n], Aliases: tmpl.Aliases(n), Source: src})
	}
	for _, t := range custom {
		f, err := fileFromStore(t)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		_, _, builtin := tmpl.Builtin(t.Name)
		out = append(out, templateJSON{Name: t.Name, templateParts: partsOf(f), Custom: true, Replaces: builtin,
			Source: tmpl.FormatFile(f), UpdatedAt: t.UpdatedAt, UpdatedBy: t.UpdatedBy})
	}
	renamed, err := h.store.TemplateRenames(r.Context(), h.workspaceID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Templates []templateJSON `json:"templates"`
		// Renamed: templates the upgrade renamed (docs/specs/T4.md, item 4),
		// until an admin dismisses the note.
		Renamed []store.TemplateRename `json:"renamed"`
	}{out, renamed})
}

// dismissRenamed takes the note of the templates the upgrade renamed off
// Admin → Templates, for every admin.
func (h *Handler) dismissRenamed(w http.ResponseWriter, r *http.Request, c caller) {
	if err := h.store.DismissTemplateRenames(r.Context(), h.workspaceID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("template renames dismissed", "by", c.id.User.Username)
	w.WriteHeader(http.StatusNoContent)
}

var errTemplateInvalid = &apiError{Code: 40084, HTTP: http.StatusBadRequest, Message: "invalid request: template"}

func (h *Handler) putTemplate(w http.ResponseWriter, r *http.Request, c caller) {
	name := r.PathValue("name")
	if err := tmpl.ValidName(name); err != nil {
		writeError(w, h.log, r, errTemplateInvalid.with(err.Error()))
		return
	}
	var in struct {
		templateParts
		// FromCapture: the template was built from what this topic caught
		// (capture.go), which is then forgotten.
		FromCapture string `json:"from_capture"`
	}
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	f := in.file()
	if h.templates == nil {
		writeError(w, h.log, r, errTemplateNotFound)
		return
	}
	if part, err := h.templates.CheckFile(f); err != nil {
		if part != "" {
			writeError(w, h.log, r, errTemplateInvalid.with(part+": "+templateError(err).Error()))
			return
		}
		writeError(w, h.log, r, errTemplateInvalid.with(err.Error()))
		return
	}
	actions, _ := json.Marshal(partsOf(f).Actions)
	events, _ := json.Marshal(partsOf(f).Events)
	st := store.Template{Name: name, Title: f.Title, Message: f.Message, Priority: f.Priority, Tags: f.Tags, Click: f.Click,
		SequenceID: f.SequenceID, Event: f.Event, Actions: string(actions), Events: string(events), Reply: f.Reply}
	created, err := h.store.PutTemplate(r.Context(), h.workspaceID, st, c.id.UserID(), h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("template saved", "template", name, "created", created, "by", c.id.User.Username)
	if in.FromCapture != "" {
		h.forgetCaptureOf(r.Context(), in.FromCapture)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	_, _, builtin := tmpl.Builtin(name)
	writeJSON(w, status, templateJSON{Name: name, templateParts: partsOf(f), Custom: true, Replaces: builtin,
		Source: tmpl.FormatFile(f), UpdatedAt: h.now().Unix(), UpdatedBy: c.id.User.Username})
}

func (h *Handler) deleteTemplate(w http.ResponseWriter, r *http.Request, c caller) {
	name := r.PathValue("name")
	ok, err := h.store.DeleteTemplate(r.Context(), h.workspaceID, name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if !ok {
		writeError(w, h.log, r, errNoSuchThing)
		return
	}
	h.log.Info("template deleted", "template", name, "by", c.id.User.Username)
	w.WriteHeader(http.StatusNoContent)
}

// previewRequest is a template's parts and a sample: the JSON body, the
// request headers and the ?events= choice a sender would use.
type previewRequest struct {
	templateParts
	Body    json.RawMessage   `json:"body"`
	Headers map[string]string `json:"headers"`
	Events  string            `json:"events_param"`
}

// previewJSON is what the publish would store, or that it is dropped, or
// the error with the part and position it points at.
type previewJSON struct {
	Dropped    bool          `json:"dropped"`
	Event      string        `json:"event,omitempty"`
	Title      string        `json:"title"`
	Message    string        `json:"message"`
	Priority   int           `json:"priority"`
	Tags       []string      `json:"tags"`
	Emoji      []emoji.Tag   `json:"emoji"`
	Click      string        `json:"click,omitempty"`
	SequenceID string        `json:"sequence_id,omitempty"`
	Actions    []tmpl.Action `json:"actions"`
	Error      *previewError `json:"error,omitempty"`
}

type previewError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

// previewLimit: 30 previews a minute per admin (the editor previews as
// one types, debounced).
var previewLimits sync.Map // user id → *rate.Limiter

var errTooManyPreviews = &apiError{Code: 42973, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many template previews, please wait"}

func (h *Handler) previewTemplate(w http.ResponseWriter, r *http.Request, c caller) {
	l, _ := previewLimits.LoadOrStore(c.id.UserID(), rate.NewLimiter(rate.Every(2*time.Second), 30))
	if !l.(*rate.Limiter).Allow() {
		writeError(w, h.log, r, tooMany(errTooManyPreviews, 2*time.Second))
		return
	}
	var in previewRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if h.templates == nil {
		writeError(w, h.log, r, errTemplateNotFound)
		return
	}
	writeJSON(w, http.StatusOK, h.preview(r, in))
}

// preview renders as a named publish would, through the same steps.
func (h *Handler) preview(r *http.Request, in previewRequest) previewJSON {
	fail := func(err error) previewJSON {
		line, col := tmpl.Position(err)
		var ae *apiError
		if errors.As(templateError(err), &ae) {
			return previewJSON{Error: &previewError{Code: ae.Code, Message: ae.Message, Line: line, Column: col}}
		}
		return previewJSON{Error: &previewError{Code: errTemplateInvalid.Code, Message: err.Error()}}
	}
	f := in.file()
	if part, err := h.templates.CheckFile(f); err != nil {
		out := fail(err)
		if part != "" {
			out.Error.Message = part + ": " + out.Error.Message
		}
		return out
	}
	on, err := f.Selected(in.Events)
	if err != nil {
		return fail(err)
	}
	headers := http.Header{}
	for k, v := range in.Headers {
		headers.Set(k, v)
	}
	body := []byte(in.Body)
	if len(body) == 0 {
		body = []byte("{}")
	}
	rd, err := h.templates.Begin(templateSender(r), body, headers) // the same limits as a publish
	if err != nil {
		return fail(err)
	}
	defer rd.Close()
	// What the sample's headers state, as a publish reads it (X-Title, Priority, ...).
	p := params{h: headers, q: url.Values{}}
	pr := &publishRequest{template: "preview", title: p.get(pTitle), message: strings.ReplaceAll(p.get(pMessage), `\n`, "\n"),
		priorityText: p.get(pPriority), tags: parseTags(p.get(pTags)), click: p.get(pClick), sequenceID: p.get(pSequenceID)}
	rd.SetStated(pr.stated())
	if err := h.renderNamed(rd, pr, f, on); err != nil {
		if errors.Is(err, tmpl.ErrDropped) {
			return previewJSON{Dropped: true, Event: rd.Event(), Tags: []string{}, Emoji: []emoji.Tag{}, Actions: []tmpl.Action{}}
		}
		var ae *apiError
		if errors.As(err, &ae) {
			return previewJSON{Error: &previewError{Code: ae.Code, Message: ae.Message}}
		}
		return fail(err)
	}
	if len(pr.title) > tmpl.MaxMessageBytes || len(pr.message) > tmpl.MaxMessageBytes {
		return previewJSON{Error: &previewError{Code: errTemplateTooLargeAfter.Code, Message: errTemplateTooLargeAfter.Message}}
	}
	out := previewJSON{Event: rd.Event(), Title: pr.title, Message: pr.message, Priority: pr.priority, Tags: nonNil(pr.tags),
		Emoji: emoji.Tags(pr.tags), Click: pr.click, SequenceID: pr.sequenceID, Actions: []tmpl.Action{}}
	if out.Message == "" {
		out.Message = "triggered" // as the publish would store it
	}
	for _, a := range pr.actions {
		out.Actions = append(out.Actions, tmpl.Action{Label: a.Label, URL: a.URL})
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// listTemplateNames serves GET /api/v1/templates to anyone signed in: the
// names and the events each knows, for "Send to this topic" (no text).
func (h *Handler) listTemplateNames(w http.ResponseWriter, r *http.Request, _ caller) {
	type entry struct {
		Name    string           `json:"name"`
		Builtin bool             `json:"builtin"`
		Aliases []string         `json:"aliases,omitempty"`
		Events  []tmpl.EventKind `json:"events"`
	}
	custom, err := h.store.Templates(r.Context(), h.workspaceID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	mine := map[string]store.Template{}
	for _, t := range custom {
		mine[t.Name] = t
	}
	out := []entry{}
	for _, n := range tmpl.BuiltinNames() {
		if _, ok := mine[n]; ok {
			continue // listed below, as it is in force
		}
		f, _, _ := tmpl.Builtin(n)
		out = append(out, entry{Name: n, Builtin: true, Aliases: tmpl.Aliases(n), Events: partsOf(f).Events})
	}
	for _, t := range custom {
		f, err := fileFromStore(t)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		// A copy of a built-in answers to its other names too (forgejo is gitea).
		out = append(out, entry{Name: t.Name, Aliases: tmpl.Aliases(t.Name), Events: partsOf(f).Events})
	}
	writeJSON(w, http.StatusOK, struct {
		Templates []entry `json:"templates"`
	}{out})
}
