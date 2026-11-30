// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"regexp"
	"strings"
)

// maxTopicsPerSubscription matches ntfy: "up to 150 distinct topics".
const maxTopicsPerSubscription = 150

var topicName = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

// reservedTopics are first path segments that belong to the web app or the
// native API, so they can never be topics. The list is docs/specs/M0-M1.md's,
// plus the names ntfy reserves (docs, file, account, settings, login, signup,
// metrics) and the web app's own pages (admin, inbox, topics, search, install,
// connect, help): routes_reserved_test.go fails when a top-level page of
// web/src/router.tsx is missing, since an unreserved one is a topic to the
// server and a direct visit without an HTML Accept header gets 404. The
// ones with a dot already fail the name rule; they are listed for completeness.
var reservedTopics = map[string]bool{
	"api": true, "v1": true, "assets": true, "static": true, "setup": true, "m": true,
	"app": true, "fonts": true, "sw.js": true, "manifest.webmanifest": true,
	"favicon.ico": true, "robots.txt": true, "index.html": true,
	"docs": true, "file": true, "account": true, "settings": true, "login": true,
	"signup": true, "metrics": true, "admin": true, "inbox": true, "topics": true, "search": true,
	"install": true, "connect": true, "help": true,
}

func isReserved(name string) bool { return reservedTopics[strings.ToLower(name)] }

// checkTopic validates one topic name for publishing or subscribing.
func checkTopic(name string) error {
	if isReserved(name) {
		return errTopicDisallowed
	}
	if !topicName.MatchString(name) {
		return errTopicInvalid
	}
	return nil
}

// parseTopicList splits "a,b,c" from a subscribe URL. Names are checked one
// by one; duplicates (compared case-insensitively, as topics are) are
// dropped, keeping the first spelling.
func parseTopicList(raw string) ([]string, error) {
	var out []string
	seen := make(map[string]bool)
	for _, name := range strings.Split(raw, ",") {
		if err := checkTopic(name); err != nil {
			return nil, err
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	if len(out) > maxTopicsPerSubscription {
		return nil, errTooManyTopics
	}
	return out, nil
}
