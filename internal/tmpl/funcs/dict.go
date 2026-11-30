// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: dict.go and url.go. Changed for
// Skirl: keys is bounded, pluck and values return nil when empty, and the
// functions that need mergo or copystructure are left out (ntfy has none of
// them); the functions run on a Meter (meter.go), so each counts what it
// makes and checks the deadline in its loops.
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"fmt"
	"net/url"
	"reflect"
)

// get returns d[key], or "" if there is none.
func get(d map[string]any, key string) any {
	if v, ok := d[key]; ok {
		return v
	}
	return ""
}

// set stores value in d, in place, and returns d.
func set(d map[string]any, key string, value any) map[string]any {
	d[key] = value
	return d
}

// unset deletes key from d, in place, and returns d.
func unset(d map[string]any, key string) map[string]any {
	delete(d, key)
	return d
}

func hasKey(d map[string]any, key string) bool {
	_, ok := d[key]
	return ok
}

// pluck returns the value of key in each dict that has it.
func pluck(key string, d ...map[string]any) []any {
	var out []any
	for _, m := range d {
		if v, ok := m[key]; ok {
			out = append(out, v)
		}
	}
	return out
}

// keys returns the keys of all the dicts, at most 10,000, unsorted.
func (m *Meter) keys(dicts ...map[string]any) []string {
	total := 0
	for _, d := range dicts {
		total += len(d)
	}
	if total > sliceLimit {
		panic(fmt.Sprintf("keys result size %d exceeds limit of %d", total, sliceLimit))
	}
	m.reserve(int64(total) * 16)
	out := make([]string, 0, total)
	for _, d := range dicts {
		for k := range d {
			out = append(out, k)
		}
	}
	return out
}

// pick returns a new dict of the given keys of d.
func pick(d map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := d[k]; ok {
			out[k] = v
		}
	}
	return out
}

// omit returns a new dict of the keys of d other than the given ones.
func (m *Meter) omit(d map[string]any, keys ...string) map[string]any {
	m.reserve(int64(len(d)) * 64)
	skip := make(map[string]bool, len(keys))
	for _, k := range keys {
		skip[k] = true
	}
	out := map[string]any{}
	n := 0
	for k, v := range d {
		if n++; n&1023 == 0 {
			m.check()
		}
		if !skip[k] {
			out[k] = v
		}
	}
	return out
}

// dict builds a dict from key, value pairs; keys are strval'd, and a key
// without a value gets "".
func (m *Meter) dict(v ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(v); i += 2 {
		k := m.strval(v[i])
		if _, isText := v[i].(string); !isText {
			m.add(int64(len(k)) + 16) // a key made from a value that is not a text
		}
		if i+1 >= len(v) {
			out[k] = ""
			continue
		}
		out[k] = v[i+1]
	}
	return out
}

// values returns the values of d, unsorted.
func (m *Meter) values(d map[string]any) []any {
	m.reserve(int64(len(d)) * 16)
	var out []any
	for _, v := range d {
		if len(out)&1023 == 0 {
			m.check()
		}
		out = append(out, v)
	}
	return out
}

// dig follows the keys (all but the last two arguments) through nested dicts
// (the last argument) and returns the value found, or the default (the
// argument before the last).
func dig(ps ...any) (any, error) {
	if len(ps) < 3 {
		panic("dig needs at least three arguments")
	}
	d := ps[len(ps)-1].(map[string]any)
	def := ps[len(ps)-2]
	ks := make([]string, len(ps)-2)
	for i := range ks {
		ks[i] = ps[i].(string)
	}
	return digFromDict(d, def, ks)
}

func digFromDict(d map[string]any, def any, ks []string) (any, error) {
	step, ok := d[ks[0]]
	if !ok {
		return def, nil
	}
	if len(ks) == 1 {
		return step, nil
	}
	return digFromDict(step.(map[string]any), def, ks[1:])
}

// dictString returns d[key], which must be a string if present.
func dictString(d map[string]any, key string) string {
	v, ok := d[key]
	if !ok {
		return ""
	}
	if k := reflect.TypeOf(v).Kind(); k != reflect.String {
		panic(fmt.Sprintf("unable to parse %s key, must be of type string, but %s found", key, k))
	}
	return reflect.ValueOf(v).String()
}

// urlParse splits a URL into a dict of scheme, host, hostname, path, query,
// opaque, fragment and userinfo.
func (m *Meter) urlParse(v string) map[string]any {
	m.reserve(4 * int64(len(v)))
	u, err := url.Parse(v)
	if err != nil {
		panic(fmt.Sprintf("unable to parse url: %s", err))
	}
	userinfo := ""
	if u.User != nil {
		userinfo = u.User.String()
	}
	// The texts the dict holds, which its result does not show.
	m.add(int64(len(u.Scheme)+len(u.Host)+len(u.Path)+len(u.RawQuery)+len(u.Opaque)+len(u.Fragment)+len(userinfo)) + 8*16)
	return map[string]any{
		"scheme":   u.Scheme,
		"host":     u.Host,
		"hostname": u.Hostname(),
		"path":     u.Path,
		"query":    u.RawQuery,
		"opaque":   u.Opaque,
		"fragment": u.Fragment,
		"userinfo": userinfo,
	}
}

// urlJoin builds a URL from a dict like the one urlParse returns.
func (m *Meter) urlJoin(d map[string]any) string {
	n := 0
	for _, k := range []string{"scheme", "host", "path", "query", "opaque", "fragment", "userinfo"} {
		if s, ok := d[k].(string); ok {
			n += len(s)
		}
	}
	m.reserve(3*int64(n) + 16)
	u := url.URL{
		Scheme:   dictString(d, "scheme"),
		Host:     dictString(d, "host"),
		Path:     dictString(d, "path"),
		RawQuery: dictString(d, "query"),
		Opaque:   dictString(d, "opaque"),
		Fragment: dictString(d, "fragment"),
	}
	if userinfo := dictString(d, "userinfo"); userinfo != "" {
		tmp, err := url.Parse(fmt.Sprintf("proto://%s@host", userinfo))
		if err != nil {
			panic(fmt.Sprintf("unable to parse userinfo in dict: %s", err))
		}
		u.User = tmp.User
	}
	return u.String()
}
