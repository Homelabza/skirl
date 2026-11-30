// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/homelabza/skirl/internal/shorten"
)

// The built-in template generic (alias auto, docs/specs/T1b.md, section 1)
// works a readable message out of any JSON body, with no template written:
// the title, the text, the priority, a tag, the link, and a sequence id that
// lets a recovery replace its alert. Its parts call auto (a function of
// saved templates), which runs Guess on the publish's body. The names it
// looks for are here, in one place; internal/tmpl/testdata/generic/ is the
// corpus they were chosen from.

// guessNames are the field names Guess reads, matched without regard to
// case, in the order given: the first that holds something wins.
var guessNames = struct {
	// wrappers are looked inside, one level down, after the top level.
	wrappers []string
	title    []string
	message  []string
	priority []string
	link     []string
	// id: something that stays the same between an alert and its recovery.
	id []string
	// state: whether it is firing or resolved.
	state []string
}{
	wrappers: []string{"data", "event", "alert", "payload", "attributes", "object_attributes", "issue", "monitor", "check", "incident", "notification", "object", "push_data", "repository"},
	title: []string{"title", "subject", "summary", "alertname", "alert_name", "description_title", "full_name", "repo_name", "name", "alert", "host",
		"event", "eventType", "event_type", "type", "action"},
	message:  []string{"message", "text", "body", "description", "description_text", "content", "msg", "details", "reason", "output", "log", "desc"},
	priority: []string{"priority", "severity", "level", "status", "state", "urgency", "action"},
	link: []string{"url", "link", "html_url", "href", "web_url", "permalink", "dashboardURL", "panelURL", "generatorURL", "uri", "absolute_url",
		"alert_url", "repo_url"},
	id:    []string{"id", "uuid", "alert_id", "alertId", "incident_id", "incidentId", "monitor_id", "monitorID", "check_id", "fingerprint", "groupKey"},
	state: []string{"status", "state", "action"},
}

// levelWords are the priorities the usual words mean (1 min … 5 urgent).
var levelWords = map[string]int{
	"critical": 5, "crit": 5, "fatal": 5, "emergency": 5, "emerg": 5, "panic": 5, "disaster": 5, "urgent": 5,
	"error": 4, "err": 4, "failed": 4, "failure": 4, "fail": 4, "down": 4, "high": 4, "major": 4, "firing": 4, "problem": 4, "alerting": 4,
	"warning": 3, "warn": 3, "degraded": 3, "average": 3, "medium": 3, "moderate": 3,
	"info": 2, "information": 2, "informational": 2, "notice": 2, "low": 2, "minor": 2,
	"ok": 2, "resolved": 2, "up": 2, "success": 2, "succeeded": 2, "successful": 2, "recovered": 2, "passed": 2, "healthy": 2, "clear": 2, "cleared": 2,
	"unhealthy": 4, "unreachable": 4,
	"debug": 1, "trace": 1,
}

// goodWords and badWords decide the tag: a tick or a warning sign.
var (
	goodWords = []string{"ok", "resolved", "up", "success", "succeeded", "successful", "recovered", "passed", "healthy", "clear", "cleared"}
	badWords  = []string{"critical", "crit", "fatal", "emergency", "emerg", "panic", "disaster", "error", "err", "failed", "failure", "fail", "down", "firing", "problem", "alerting", "warning", "warn", "degraded", "unhealthy", "unreachable"}
	// recoveryWords in the name of what happened say it is over, whatever
	// level it repeats (Sonarr's eventType HealthRestored, at level error).
	recoveryWords = []string{"resolved", "recovered", "restored", "cleared"}
	eventFields   = []string{"eventType", "event_type", "event", "type", "action", "alert_event", "notification_type"}
	// notTitles are words a payload uses for its format, never a title
	// (a Slack-style body's "type": "mrkdwn").
	notTitles = []string{"mrkdwn", "markdown", "plain_text", "plain", "text", "html", "json"}
	// alertStates are the states of something that fires and recovers:
	// only these let a recovery replace its alert.
	alertStates = []string{"firing", "resolved", "down", "up", "problem", "ok", "recovered", "alerting", "triggered"}
)

// Limits of what Guess writes.
const (
	guessValueRunes = 200 // a value listed as name: value
	guessLines      = 12  // name: value lines when there is no text
	guessItems      = 5   // items of a list at the top level
	guessTitleRunes = 250
)

// Guess is what generic makes of a body, and where each part came from:
// paths into the JSON such as "data.title" (for the template builder,
// which starts from it).
type Guess struct {
	Title      string    `json:"title"`
	Message    string    `json:"message"`
	Priority   string    `json:"priority"` // "1"…"5", or empty: the default
	Tags       string    `json:"tags"`
	Click      string    `json:"click"`
	SequenceID string    `json:"sequence_id"`
	From       GuessFrom `json:"from"`
}

// GuessFrom is where Guess found each part (empty: worked out, or none).
type GuessFrom struct {
	Title    string `json:"title,omitempty"`
	Message  string `json:"message,omitempty"`
	Priority string `json:"priority,omitempty"`
	Link     string `json:"link,omitempty"`
	ID       string `json:"id,omitempty"`
	State    string `json:"state,omitempty"`
}

// GuessBody works out a message from a body: JSON as above; a form
// (application/x-www-form-urlencoded, as Home Assistant's REST notify and
// Zabbix's example webhook post) as its fields, a field holding JSON as that
// JSON; anything else as its text.
//
// It takes time in proportion to the body's size whatever its shape: every
// value of the body is looked at a bounded number of times (a list's first
// guessItems items, each once; the wrappers of an object, two levels down).
func GuessBody(body []byte, contentType string) Guess {
	g, _ := GuessBodyContext(context.Background(), body, contentType)
	return g
}

// GuessBodyContext is GuessBody that stops with ctx's error once ctx is done:
// it checks as it reads the body and as it walks it.
func GuessBodyContext(ctx context.Context, body []byte, contentType string) (g Guess, err error) {
	defer func() {
		if r := recover(); r != nil {
			stop, ok := r.(guessStop)
			if !ok {
				panic(r)
			}
			g, err = Guess{}, stop.err
		}
	}()
	w := &walker{ctx: ctx}
	if n, err := w.decodeOrdered(body); err == nil {
		return w.guessNode(n), nil
	}
	if n, ok := w.decodeForm(body, contentType); ok {
		return w.guessNode(n), nil
	}
	return Guess{Message: shorten.Bytes(strings.TrimSpace(strings.ToValidUTF8(string(body), "\uFFFD")), MaxMessageBytes)}, nil
}

// walker reads and walks one body, checking its context every so often.
type walker struct {
	ctx   context.Context
	steps int
}

// guessStop carries the context's error out of a walk.
type guessStop struct{ err error }

func (w *walker) step() {
	if w.steps++; w.steps&255 == 0 {
		if err := w.ctx.Err(); err != nil {
			panic(guessStop{err})
		}
	}
}

// decodeForm reads a form body as an object, its fields in order. Without
// a content type, a body that looks like one (name=value&…, no spaces) is
// read as one too.
func (w *walker) decodeForm(body []byte, contentType string) (*jnode, bool) {
	mt, _, _ := mime.ParseMediaType(contentType)
	text := strings.TrimSpace(string(body))
	looks := text != "" && !strings.ContainsAny(text, " \t\r\n") && strings.Contains(strings.SplitN(text, "&", 2)[0], "=")
	if mt != "application/x-www-form-urlencoded" && (mt != "" || !looks) {
		return nil, false
	}
	n := &jnode{kind: kindObject, obj: map[string]*jnode{}, fold: map[string]string{}}
	for _, pair := range strings.Split(text, "&") {
		w.step()
		k, v, _ := strings.Cut(pair, "=")
		key, err1 := url.QueryUnescape(k)
		val, err2 := url.QueryUnescape(v)
		if err1 != nil || err2 != nil || key == "" {
			return nil, false
		}
		c := &jnode{kind: kindString, str: val}
		if t := strings.TrimSpace(val); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			if j, err := w.decodeOrdered([]byte(t)); err == nil {
				c = j
			}
		}
		c.key = key
		if _, dup := n.obj[key]; !dup {
			n.keys = append(n.keys, key)
			n.fold[strings.ToLower(key)] = key
		}
		n.obj[key] = c
	}
	return n, len(n.keys) > 0
}

func (w *walker) guessNode(n *jnode) Guess {
	w.step()
	switch n.kind {
	case kindArray:
		return w.guessList(n)
	case kindObject:
		return w.guessObject(n)
	}
	return Guess{Message: shorten.Bytes(n.text(), MaxMessageBytes)}
}

// guessList is a list at the top level: its first items in one message.
// Each item is guessed once: a list of one item is that item (guessing it
// twice, as Skirl once did, doubled the work with each level of nesting).
func (w *walker) guessList(n *jnode) Guess {
	switch len(n.arr) {
	case 0:
		return Guess{Message: "An empty list."}
	case 1:
		one := w.guessNode(n.arr[0])
		one.SequenceID, one.From = "", GuessFrom{}
		return one
	}
	var g Guess
	var lines []string
	best := 0
	for i, it := range n.arr {
		if i == guessItems {
			lines = append(lines, fmt.Sprintf("…and %d more", len(n.arr)-guessItems))
			break
		}
		one := w.guessNode(it)
		head := one.Title
		first := ""
		if one.From.Message != "" || one.Title == "" {
			first, _, _ = strings.Cut(one.Message, "\n") // its text, not its listed fields
		}
		switch {
		case head == "":
			head = first
		case first != "" && first != head:
			head += " — " + shorten.Runes(first, 140)
		}
		lines = append(lines, "• "+head)
		if g.Click == "" {
			g.Click = one.Click
		}
		if p, _ := strconv.Atoi(one.Priority); p > best {
			best, g.Tags = p, one.Tags
		}
		if i == 0 {
			g.Title = one.Title
		}
	}
	if g.Title == "" {
		g.Title = fmt.Sprintf("%d items", len(n.arr))
	} else {
		g.Title = fmt.Sprintf("%s · %d items", g.Title, len(n.arr))
	}
	if best > 0 {
		g.Priority = strconv.Itoa(best)
	}
	g.Message = shorten.Bytes(strings.Join(lines, "\n"), MaxMessageBytes)
	return g
}

func (w *walker) guessObject(n *jnode) Guess {
	var g Guess
	places := n.places()
	if v, at := find(places, guessNames.title, titleText); v != "" {
		g.Title, g.From.Title = shorten.Runes(oneLine(v), guessTitleRunes), at
	}
	if v, at := find(places, guessNames.message, plainText); v != "" && at != g.From.Title {
		g.Message, g.From.Message = unfence(v), at
	} else if g.Message = w.listFields(n, g.From.Title); g.Message == "" {
		// Nothing but the title: it is the message.
		g.Message, g.Title, g.From.Message, g.From.Title = g.Title, "", g.From.Title, ""
	}
	g.Message = shorten.Bytes(g.Message, MaxMessageBytes)
	lvl, at, word := priorityOf(places)
	if lvl > 0 {
		g.Priority, g.From.Priority = strconv.Itoa(lvl), at
	}
	if at := recovery(places); at != "" {
		g.Priority, g.From.Priority, word = "2", at, "resolved"
	}
	// The tag: from the word the priority came from, else a state field's.
	if word == "" {
		for _, p := range places {
			for _, name := range guessNames.state {
				if v := p.obj.get(name); v != nil && v.kind == kindString {
					word = strings.ToLower(strings.TrimSpace(v.str))
				}
			}
		}
	}
	switch {
	case slices.Contains(goodWords, word):
		g.Tags = "white_check_mark"
	case slices.Contains(badWords, word):
		g.Tags = "warning"
	}
	if v, at := find(places, guessNames.link, webAddress); v != "" {
		g.Click, g.From.Link = v, at
	}
	g.SequenceID, g.From.ID, g.From.State = sequence(places)
	return g
}

// priorityOf is the first priority field that says something known: its
// level, where it is, and the word it was (empty for a number).
func priorityOf(places []place) (int, string, string) {
	for _, name := range guessNames.priority {
		for _, p := range places {
			if v := p.obj.get(name); v != nil {
				if lvl, w := level(name, v); lvl > 0 {
					return lvl, p.join(v.key), w
				}
			}
		}
	}
	return 0, "", ""
}

// recovery is where the name of what happened says it is over (one of
// recoveryWords, as a word of it: HealthRestored, ALERT_RESOLVED), or "".
func recovery(places []place) string {
	for _, name := range eventFields {
		for _, p := range places {
			v := p.obj.get(name)
			if v == nil || v.kind != kindString {
				continue
			}
			for _, w := range words(v.str) {
				if slices.Contains(recoveryWords, w) {
					return p.join(v.key)
				}
			}
		}
	}
	return ""
}

// words are a name's words, lower case: camelCase, snake_case, dots and spaces split.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	prev := rune(0)
	for _, r := range s {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
		prev = r
	}
	flush()
	return out
}

// place is an object Guess reads: the top level, or a wrapper in it.
type place struct {
	path string
	obj  *jnode
}

func (p place) join(name string) string {
	if p.path == "" {
		return name
	}
	return p.path + "." + name
}

// places are the top level, its wrappers, and the wrappers in those (a
// PagerDuty event's event.data), in that order.
func (n *jnode) places() []place {
	out := []place{{"", n}}
	level := out
	for range 2 {
		var next []place
		for _, p := range level {
			for _, w := range guessNames.wrappers {
				if v := p.obj.get(w); v != nil && v.kind == kindObject {
					next = append(next, place{p.join(v.key), v})
				}
			}
		}
		out, level = append(out, next...), next
	}
	return out
}

// find is the value of the first of names, looked for place by place,
// that ok accepts: a better name deeper down wins over a worse one at the
// top (a PagerDuty event's event.data.title over its event.event_type).
func find(places []place, names []string, ok func(*jnode) string) (string, string) {
	for _, name := range names {
		for _, p := range places {
			if v := p.obj.get(name); v != nil {
				if s := ok(v); s != "" {
					return s, p.join(v.key)
				}
			}
		}
	}
	return "", ""
}

// titleText is plain text that is not a format word.
func titleText(v *jnode) string {
	s := plainText(v)
	if slices.Contains(notTitles, strings.ToLower(s)) {
		return ""
	}
	return s
}

// plainText is a string or a number, as text; anything else is nothing.
func plainText(v *jnode) string {
	switch v.kind {
	case kindString:
		return strings.TrimSpace(v.str)
	case kindNumber:
		return v.str
	}
	return ""
}

// webAddress is an http(s) address, else nothing.
func webAddress(v *jnode) string {
	if v.kind != kindString {
		return ""
	}
	s := strings.TrimSpace(v.str)
	l := strings.ToLower(s)
	if (strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")) && !strings.ContainsAny(s, " \n\r\t") {
		return s
	}
	return ""
}

// level is the priority a field's value means, and the word it was.
// Numbers count only in priority, severity, level and urgency, and only
// 1 to 5: a status of 0 or 1 means up or down, not a priority.
func level(field string, v *jnode) (int, string) {
	numeric := !strings.EqualFold(field, "status") && !strings.EqualFold(field, "state")
	switch v.kind {
	case kindNumber:
		if n, err := strconv.ParseFloat(v.str, 64); err == nil && numeric && n == float64(int(n)) && n >= 1 && n <= 5 {
			return int(n), ""
		}
	case kindString:
		w := strings.ToLower(strings.TrimSpace(v.str))
		if n, err := strconv.Atoi(w); err == nil && numeric && n >= 1 && n <= 5 {
			return n, ""
		}
		if lvl, ok := levelWords[w]; ok {
			return lvl, w
		}
	}
	return 0, ""
}

// sequence is the id a recovery shares with its alert, when there is one
// id and one state that fires and recovers; otherwise none (two messages).
func sequence(places []place) (seq, idAt, stateAt string) {
	var ids, states []string
	var id string
	for _, p := range places {
		for _, name := range guessNames.id {
			if v := p.obj.get(name); v != nil {
				if s := plainText(v); s != "" && !slices.Contains(ids, s) {
					ids, id, idAt = append(ids, s), s, p.join(v.key)
				}
			}
		}
		for _, name := range guessNames.state {
			if v := p.obj.get(name); v != nil && v.kind == kindString {
				w := strings.ToLower(strings.TrimSpace(v.str))
				if slices.Contains(alertStates, w) && !slices.Contains(states, w) {
					states, stateAt = append(states, w), p.join(v.key)
				}
			}
		}
	}
	if len(ids) != 1 || len(states) != 1 {
		return "", "", ""
	}
	sum := sha256.Sum256([]byte(idAt + "\x00" + id))
	return "auto-" + hex.EncodeToString(sum[:])[:20], idAt, stateAt
}

// listFields is the text when no field holds it: the plain values, one a
// line as name: value, of the wrappers deepest first (where an envelope
// keeps what it is about) and then of the top level. An address (the link
// has one) and a value of many lines are left out. Empty: there is nothing
// but skip (the title).
func (w *walker) listFields(n *jnode, skip string) string {
	var lines []string
	more := 0
	places := n.places()
	slices.SortStableFunc(places, func(a, b place) int { return depth(b) - depth(a) })
	for _, p := range places {
		prefix := ""
		if p.path != "" {
			prefix = p.path + "."
		}
		for _, k := range p.obj.keys {
			w.step()
			v := p.obj.obj[k]
			if v.kind != kindString && v.kind != kindNumber && v.kind != kindBool {
				continue
			}
			text := strings.TrimSpace(v.text())
			if text == "" || prefix+k == skip || webAddress(v) != "" || strings.ContainsAny(text, "\n\r") {
				continue
			}
			if len(lines) == guessLines {
				more++
				continue
			}
			lines = append(lines, prefix+k+": "+shorten.Runes(oneLine(text), guessValueRunes))
		}
	}
	if len(lines) == 0 {
		switch {
		case skip != "":
			return ""
		case len(n.keys) == 0:
			return "An empty message."
		}
		return "Fields: " + shorten.Runes(strings.Join(n.keys, ", "), 400)
	}
	if more > 0 {
		lines = append(lines, fmt.Sprintf("…and %d more", more))
	}
	return strings.Join(lines, "\n")
}

// depth is how many wrappers down a place is.
func depth(p place) int {
	if p.path == "" {
		return 0
	}
	return strings.Count(p.path, ".") + 1
}

// unfence is a text without the code fence a Slack-style body wraps all
// of it in (Proxmox's example bodies: "``` …```").
func unfence(s string) string {
	t := strings.TrimSpace(s)
	if len(t) < 7 || !strings.HasPrefix(t, "```") || !strings.HasSuffix(t, "```") || strings.Count(t, "```") != 2 {
		return s
	}
	t = strings.TrimSuffix(strings.TrimPrefix(t, "```"), "```")
	if first, rest, ok := strings.Cut(t, "\n"); ok && !strings.ContainsAny(strings.TrimSpace(first), " \t") {
		t = rest // the opening line names the language, or is empty
	}
	return strings.TrimSpace(t)
}

// The body as JSON with its keys in their order: listed fields read as
// the tool wrote them.

type jkind byte

const (
	kindNull jkind = iota
	kindBool
	kindNumber
	kindString
	kindArray
	kindObject
)

type jnode struct {
	kind jkind
	key  string // its name in its parent object, as written
	str  string // a string, a number's text, true or false
	arr  []*jnode
	keys []string // an object's keys, in order
	obj  map[string]*jnode
	// fold: lower-cased key → the key as written (the first of them).
	fold map[string]string
}

// get is the value of key, matched without regard to case.
func (n *jnode) get(key string) *jnode {
	if n == nil || n.kind != kindObject {
		return nil
	}
	if v, ok := n.obj[key]; ok {
		return v
	}
	if k, ok := n.fold[strings.ToLower(key)]; ok {
		return n.obj[k]
	}
	return nil
}

func (n *jnode) text() string {
	switch n.kind {
	case kindString, kindNumber, kindBool:
		return n.str
	}
	return ""
}

func (w *walker) decodeOrdered(body []byte) (*jnode, error) {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(body)))
	d.UseNumber()
	n, err := w.decodeValue(d, 0)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("more than one JSON value")
	}
	return n, nil
}

// maxDepth bounds the nesting decoded (the body is at most MaxBodyBytes).
const maxDepth = 64

func (w *walker) decodeValue(d *json.Decoder, depth int) (*jnode, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("nested deeper than %d", maxDepth)
	}
	w.step()
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch v := t.(type) {
	case json.Delim:
		switch v {
		case '{':
			n := &jnode{kind: kindObject, obj: map[string]*jnode{}, fold: map[string]string{}}
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				c, err := w.decodeValue(d, depth+1)
				if err != nil {
					return nil, err
				}
				c.key = k
				if _, dup := n.obj[k]; !dup {
					n.keys = append(n.keys, k)
				}
				n.obj[k] = c
				if _, ok := n.fold[strings.ToLower(k)]; !ok {
					n.fold[strings.ToLower(k)] = k
				}
			}
			_, err := d.Token()
			return n, err
		case '[':
			n := &jnode{kind: kindArray}
			for d.More() {
				c, err := w.decodeValue(d, depth+1)
				if err != nil {
					return nil, err
				}
				n.arr = append(n.arr, c)
			}
			_, err := d.Token()
			return n, err
		}
	case string:
		return &jnode{kind: kindString, str: v}, nil
	case json.Number:
		return &jnode{kind: kindNumber, str: v.String()}, nil
	case bool:
		return &jnode{kind: kindBool, str: strconv.FormatBool(v)}, nil
	case nil:
		return &jnode{kind: kindNull}, nil
	}
	return nil, fmt.Errorf("unexpected %v", t)
}
