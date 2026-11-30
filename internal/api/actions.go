// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const maxActions = 3

// action is one notification button, in ntfy's wire shape (field order as
// ntfy v2.38.2 emits it).
type action struct {
	ID      string            `json:"id"`
	Action  string            `json:"action"`
	Label   string            `json:"label"`
	Clear   bool              `json:"clear"`
	URL     string            `json:"url,omitempty"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	Intent  string            `json:"intent,omitempty"`
	Extras  map[string]string `json:"extras,omitempty"`
	Value   string            `json:"value,omitempty"`
}

// parseActions reads the X-Actions header: a JSON array, or ntfy's simple
// format ("view, Open, https://example.com; http, Close, https://..., method=PUT").
// The result is validated and carries fresh ids. Empty input returns nil.
func parseActions(s string) ([]action, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if strings.HasPrefix(s, "[") {
		return parseActionsJSON([]byte(s))
	}
	actions, err := parseActionsSimple(s)
	if err != nil {
		return nil, err
	}
	return finishActions(actions)
}

// parseActionsJSON reads a JSON array of action objects (header or JSON body).
func parseActionsJSON(raw []byte) ([]action, error) {
	var actions []action
	if err := json.Unmarshal(raw, &actions); err != nil {
		return nil, errActionsInvalid.with("JSON error: " + err.Error())
	}
	return finishActions(actions)
}

func finishActions(actions []action) ([]action, error) {
	if len(actions) > maxActions {
		return nil, errActionsInvalid.with(fmt.Sprintf("only %d actions allowed", maxActions))
	}
	for i := range actions {
		a := &actions[i]
		a.ID = randomID(actionIDLen)
		a.Action = strings.TrimSpace(a.Action)
		a.Label = strings.TrimSpace(a.Label)
		switch a.Action {
		case "view", "http", "broadcast", "copy":
		case "":
			return nil, errActionsInvalid.with("parameter 'action' is required")
		default:
			return nil, errActionsInvalid.with(fmt.Sprintf("action '%s' unknown", a.Action))
		}
		if a.Label == "" {
			return nil, errActionsInvalid.with("parameter 'label' is required")
		}
		if (a.Action == "view" || a.Action == "http") && a.URL == "" {
			return nil, errActionsInvalid.with(fmt.Sprintf("parameter 'url' is required for action '%s'", a.Action))
		}
		if a.Action == "copy" && a.Value == "" {
			return nil, errActionsInvalid.with("parameter 'value' is required for action 'copy'")
		}
	}
	return actions, nil
}

// A key in "key=value" terms. Anything else containing "=" (a URL with a
// query string, say) is a positional value.
var actionKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)

// parseActionsSimple parses ntfy's header format. Actions are separated by
// ";", terms by ","; values may be quoted with " or ' to contain either.
// Positional terms fill, in order, the action type, the label, and then the
// url (view, http) or value (copy).
func parseActionsSimple(s string) ([]action, error) {
	var out []action
	for _, def := range splitQuoted(s, ';') {
		if strings.TrimSpace(def) == "" {
			continue
		}
		var a action
		for _, term := range splitQuoted(def, ',') {
			term = strings.TrimSpace(term)
			if term == "" {
				continue
			}
			if key, value, ok := splitKeyValue(term); ok {
				if err := a.set(key, unquote(value)); err != nil {
					return nil, err
				}
				continue
			}
			value := unquote(term)
			switch {
			case a.Action == "":
				a.Action = value
			case a.Label == "":
				a.Label = value
			case (a.Action == "view" || a.Action == "http") && a.URL == "":
				a.URL = value
			case a.Action == "copy" && a.Value == "":
				a.Value = value
			default:
				return nil, errActionsInvalid.with(fmt.Sprintf("term '%s' unknown", value))
			}
		}
		out = append(out, a)
	}
	return out, nil
}

func (a *action) set(key, value string) error {
	lower := strings.ToLower(key)
	switch {
	case lower == "action":
		a.Action = value
	case lower == "label":
		a.Label = value
	case lower == "url":
		a.URL = value
	case lower == "method":
		a.Method = value
	case lower == "body":
		a.Body = value
	case lower == "intent":
		a.Intent = value
	case lower == "value":
		a.Value = value
	case lower == "clear":
		v, ok := parseBool(value)
		if !ok {
			return errActionsInvalid.with(fmt.Sprintf("parameter 'clear' must be true or false, not '%s'", value))
		}
		a.Clear = v
	case strings.HasPrefix(lower, "headers.") && len(key) > len("headers."):
		if a.Headers == nil {
			a.Headers = make(map[string]string)
		}
		a.Headers[key[len("headers."):]] = value
	case strings.HasPrefix(lower, "extras.") && len(key) > len("extras."):
		if a.Extras == nil {
			a.Extras = make(map[string]string)
		}
		a.Extras[key[len("extras."):]] = value
	default:
		return errActionsInvalid.with(fmt.Sprintf("key '%s' unknown", key))
	}
	return nil
}

// splitKeyValue splits "key=value" when the part before the first "=" is a
// plain key. A term that starts with a quote is always a value.
func splitKeyValue(term string) (key, value string, ok bool) {
	if term[0] == '"' || term[0] == '\'' {
		return "", "", false
	}
	i := strings.IndexByte(term, '=')
	if i <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(term[:i])
	if !actionKey.MatchString(key) {
		return "", "", false
	}
	return key, strings.TrimSpace(term[i+1:]), true
}

// splitQuoted splits s on sep, except inside a quoted value. A quote opens
// only where a value starts: at the start of a term or right after "=".
func splitQuoted(s string, sep byte) []string {
	var parts []string
	start := 0
	var quote byte
	atValueStart := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case (c == '"' || c == '\'') && atValueStart:
			quote = c
			atValueStart = false
		case c == sep:
			parts = append(parts, s[start:i])
			start = i + 1
			atValueStart = true
		case c == ',' || c == '=':
			// a term or a value starts after these
			atValueStart = true
		case c == ' ' || c == '\t':
			// whitespace keeps the current state
		default:
			atValueStart = false
		}
	}
	return append(parts, s[start:])
}

// unquote strips one pair of matching surrounding quotes.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
