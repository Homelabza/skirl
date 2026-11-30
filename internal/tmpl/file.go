// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// File is a named template (docs/specs/M6c.md, section 3): ntfy's title,
// message and priority, and Skirl's tags, click, sequence_id and up to
// three actions, each a template; the kinds of event it knows and the one
// it saw; and what the sender gets back. A nil part is not set.
type File struct {
	Title, Message, Priority *string
	Tags, Click, SequenceID  *string
	Actions                  []Action
	Events                   []EventKind
	Event                    *string
	Reply                    string // ReplyJSON (default), ReplyOK or ReplyEmpty
	// AnyBody: a body that is not JSON is rendered as its text (generic
	// only; Engine.BeginAny). Fit: a rendered title or message over
	// MaxMessageBytes is shortened to fit, not refused (the built-ins).
	// Both go with the name, not the parts: Adopt.
	AnyBody, Fit bool
}

// Action is a button: a label and a URL, each a template.
type Action struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// EventKind is an event a template knows, which a sender may switch off.
type EventKind struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}

// Replies (reply:).
const (
	ReplyJSON  = "json"  // the message, as any publish answers
	ReplyOK    = "ok"    // the text ok, as Slack-style senders expect
	ReplyEmpty = "empty" // 204, as Discord-style senders expect
)

// MaxActions is how many buttons a template may set (ntfy's limit).
const MaxActions = 3

var eventIDPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// ParseFile reads a template file: YAML with ntfy's keys and Skirl's.
func ParseFile(src string) (*File, error) {
	top, err := parseYAML(src)
	if err != nil {
		return nil, err
	}
	f := &File{}
	str := func(k string) (*string, error) {
		n, ok := top[k]
		if !ok {
			return nil, nil
		}
		if n.scalar == nil {
			return nil, fmt.Errorf("%s must be text", k)
		}
		return n.scalar, nil
	}
	for k, n := range top {
		switch k {
		case "title", "message", "priority", "tags", "click", "sequence_id", "event", "reply":
			if n.scalar == nil {
				return nil, fmt.Errorf("%s must be text", k)
			}
		case "actions":
			for _, m := range n.list {
				if err := onlyKeys(m, "label", "url"); err != nil {
					return nil, fmt.Errorf("actions: %w", err)
				}
				f.Actions = append(f.Actions, Action{Label: m["label"], URL: m["url"]})
			}
		case "events":
			for _, m := range n.list {
				if err := onlyKeys(m, "id", "label", "default"); err != nil {
					return nil, fmt.Errorf("events: %w", err)
				}
				d := m["default"]
				if d != "" && d != "true" && d != "false" {
					return nil, fmt.Errorf("events: default is true or false, not %q", d)
				}
				f.Events = append(f.Events, EventKind{ID: m["id"], Label: m["label"], Default: d != "false"})
			}
		default:
			return nil, fmt.Errorf("unknown key %q", k)
		}
	}
	for _, p := range []struct {
		k   string
		dst **string
	}{{"title", &f.Title}, {"message", &f.Message}, {"priority", &f.Priority}, {"tags", &f.Tags},
		{"click", &f.Click}, {"sequence_id", &f.SequenceID}, {"event", &f.Event}} {
		if *p.dst, err = str(p.k); err != nil {
			return nil, err
		}
	}
	if r, _ := str("reply"); r != nil {
		f.Reply = strings.TrimSpace(*r)
	}
	return f, f.Validate()
}

func onlyKeys(m map[string]string, keys ...string) error {
	for k := range m {
		if !slices.Contains(keys, k) {
			return fmt.Errorf("unknown key %q", k)
		}
	}
	return nil
}

// Validate checks a file's shape (not its templates, which are parsed when
// they render).
func (f *File) Validate() error {
	if f.Reply != "" && f.Reply != ReplyJSON && f.Reply != ReplyOK && f.Reply != ReplyEmpty {
		return fmt.Errorf("reply is json, ok or empty, not %q", f.Reply)
	}
	if len(f.Actions) > MaxActions {
		return fmt.Errorf("at most %d actions", MaxActions)
	}
	for _, a := range f.Actions {
		if strings.TrimSpace(a.Label) == "" || strings.TrimSpace(a.URL) == "" {
			return fmt.Errorf("an action needs a label and a url")
		}
	}
	seen := map[string]bool{}
	for _, e := range f.Events {
		if !eventIDPattern.MatchString(e.ID) {
			return fmt.Errorf("event id %q: use a-z, 0-9 and _, at most 32", e.ID)
		}
		if seen[e.ID] {
			return fmt.Errorf("event %q given twice", e.ID)
		}
		seen[e.ID] = true
	}
	if len(f.Events) > 0 && f.Event == nil {
		return fmt.Errorf("events are declared, so event must say which one happened")
	}
	for _, s := range f.templates() {
		if len(s) > MaxTemplateBytes {
			return &Error{Code: CodeTemplateTooLarge}
		}
	}
	return nil
}

func (f *File) templates() []string {
	var out []string
	for _, p := range []*string{f.Title, f.Message, f.Priority, f.Tags, f.Click, f.SequenceID, f.Event} {
		if p != nil {
			out = append(out, *p)
		}
	}
	for _, a := range f.Actions {
		out = append(out, a.Label, a.URL)
	}
	return out
}

// Selected is the events a sender wants: the file's defaults, or exactly
// those listed in ?events= (comma-separated). An unknown id is an error
// naming the valid ones.
func (f *File) Selected(param string) (map[string]bool, error) {
	on := map[string]bool{}
	if strings.TrimSpace(param) == "" {
		for _, e := range f.Events {
			if e.Default {
				on[e.ID] = true
			}
		}
		return on, nil
	}
	valid := make([]string, 0, len(f.Events))
	for _, e := range f.Events {
		valid = append(valid, e.ID)
	}
	for _, id := range strings.Split(param, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !slices.Contains(valid, id) {
			if len(valid) == 0 {
				return nil, &Error{Code: CodeEventsInvalid, Detail: "this template has no events to choose"}
			}
			return nil, &Error{Code: CodeEventsInvalid, Detail: fmt.Sprintf("unknown event %q; valid: %s", id, strings.Join(valid, ", "))}
		}
		on[id] = true
	}
	return on, nil
}

// Rendered is what a named template made. Priority is the text to read
// (empty: not set); empty Click, SequenceID, tags and action URLs are not
// set. The caller validates the values as for any publish.
type Rendered struct {
	Title, Message, Priority string
	Tags                     []string
	Click, SequenceID        string
	Actions                  []Action
	Event                    string
}

// File renders a named template. on is from Selected; priority is the
// request's priority parameter, used (as a template) when the file sets
// none, as ntfy does. ErrDropped: nothing is to be stored or sent.
func (r *Render) File(name string, f *File, on map[string]bool, priority string) (*Rendered, error) {
	out := &Rendered{}
	if f.Event != nil {
		ev, err := r.render(name+" (event)", *f.Event, modeNamed)
		if err != nil {
			return nil, err
		}
		ev = oneLine(ev)
		r.event = ev
		if ev == "" || (len(f.Events) > 0 && !on[ev]) {
			return nil, ErrDropped
		}
		out.Event = ev
	}
	part := func(label string, src *string, one bool) (string, error) {
		if src == nil {
			return "", nil
		}
		s, err := r.render(name+" ("+label+")", *src, modeNamed)
		if one {
			s = oneLine(s)
		}
		return s, err
	}
	var err error
	if out.Message, err = part("message", f.Message, false); err != nil {
		return nil, err
	}
	if out.Title, err = part("title", f.Title, false); err != nil {
		return nil, err
	}
	p := f.Priority
	if p == nil && priority != "" {
		p = &priority
	}
	if out.Priority, err = part("priority", p, true); err != nil {
		return nil, err
	}
	tags, err := part("tags", f.Tags, true)
	if err != nil {
		return nil, err
	}
	for _, t := range strings.Split(tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out.Tags = append(out.Tags, t)
		}
	}
	if out.Click, err = part("click", f.Click, true); err != nil {
		return nil, err
	}
	if out.SequenceID, err = part("sequence_id", f.SequenceID, true); err != nil {
		return nil, err
	}
	for i, a := range f.Actions {
		label, err := part(fmt.Sprintf("action %d label", i+1), &a.Label, true)
		if err != nil {
			return nil, err
		}
		url, err := part(fmt.Sprintf("action %d url", i+1), &a.URL, true)
		if err != nil {
			return nil, err
		}
		if label != "" && url != "" {
			out.Actions = append(out.Actions, Action{Label: label, URL: url})
		}
	}
	return out, nil
}

// oneLine is a field that must fit on one line: its lines, trimmed and
// joined by a space.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return strings.TrimSpace(s)
	}
	var parts []string
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if l = strings.TrimSpace(l); l != "" {
			parts = append(parts, l)
		}
	}
	return strings.Join(parts, " ")
}

// CheckFile checks every part of a file; part names the one that failed.
func (e *Engine) CheckFile(f *File) (part string, err error) {
	if err := f.Validate(); err != nil {
		return "", err
	}
	parts := []struct {
		name string
		src  *string
	}{{"event", f.Event}, {"message", f.Message}, {"title", f.Title}, {"priority", f.Priority}, {"tags", f.Tags}, {"click", f.Click}, {"sequence_id", f.SequenceID}}
	for i := range f.Actions {
		parts = append(parts, struct {
			name string
			src  *string
		}{"action " + strconv.Itoa(i+1) + " label", &f.Actions[i].Label}, struct {
			name string
			src  *string
		}{"action " + strconv.Itoa(i+1) + " url", &f.Actions[i].URL})
	}
	for _, p := range parts {
		if p.src == nil {
			continue
		}
		if err := e.Check(*p.src); err != nil {
			return p.name, err
		}
	}
	return "", nil
}
