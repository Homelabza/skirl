// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Settings are the companion's, from the environment only
// (docs/specs/T1c.md, section 3).
type Settings struct {
	// URL is the topic's address (SKIRL_URL); Target adds ?template=docker.
	URL   *url.URL
	Topic string
	// Token is a publish-only token for the topic (SKIRL_TOKEN). Never
	// logged or printed.
	Token string
	// Events are the kinds that are on (EVENTS).
	Events []string
	// Host is shown in every message (HOST_NAME); empty: the daemon's name.
	Host string
	// Include and Exclude are container names or patterns (path.Match).
	Include, Exclude []string
	// DockerHost is unix:///path or tcp://host:port (DOCKER_HOST).
	DockerHost string
}

// DefaultDockerHost is the socket a compose file mounts.
const DefaultDockerHost = "unix:///var/run/docker.sock"

// The shape of a Skirl token (internal/auth.LooksLikeToken, which the
// companion does not import: it would bring the server's database with
// it; settings_test.go checks the two agree).
var tokenShape = regexp.MustCompile(`\A(?:tk_[a-z0-9]{29}|skl_[0-9A-Za-z]{43})\z`)

// A topic's name, as Skirl's are.
var topicName = regexp.MustCompile(`\A[A-Za-z0-9_-]{1,64}\z`)

// Load reads the settings; the error is one line saying which is wrong and
// how it should look.
func Load(getenv func(string) string) (Settings, error) {
	var s Settings
	raw := strings.TrimSpace(getenv("SKIRL_URL"))
	if raw == "" {
		return s, errors.New("SKIRL_URL is not set: the topic's address, such as https://notify.example.com/docker")
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
		return s, fmt.Errorf("SKIRL_URL is not an address: give the topic's, such as https://notify.example.com/docker")
	case u.User != nil:
		return s, errors.New("SKIRL_URL has a user name or password in it: the token goes in SKIRL_TOKEN")
	case u.RawQuery != "" && u.RawQuery != "template=docker":
		return s, errors.New("SKIRL_URL has a query (?…): give the topic's address only, such as https://notify.example.com/docker")
	}
	topic := strings.Trim(u.Path, "/")
	if !topicName.MatchString(topic) {
		return s, fmt.Errorf("SKIRL_URL names no topic after the server: add it, as in %s://%s/docker", u.Scheme, u.Host)
	}
	u.RawQuery, u.Fragment, u.Path = "", "", "/"+topic
	s.URL, s.Topic = u, topic

	s.Token = strings.TrimSpace(getenv("SKIRL_TOKEN"))
	switch {
	case s.Token == "":
		return s, errors.New("SKIRL_TOKEN is not set: a publish-only token for the topic, from its Send to this topic tab")
	case strings.Contains(s.Token, "\u2022"):
		return s, errors.New("SKIRL_TOKEN is the placeholder Skirl shows before a token is made (tk_ and dots): make one with New token on the topic's Send to this topic tab")
	case !tokenShape.MatchString(s.Token):
		return s, fmt.Errorf("SKIRL_TOKEN is not a Skirl token (%d characters; a token is tk_ and 29 letters and digits): copy it again", len(s.Token))
	}

	s.Events = DefaultKinds
	if ev := strings.TrimSpace(getenv("EVENTS")); ev != "" {
		s.Events = nil
		for _, k := range strings.Split(ev, ",") {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if k == "restart-loop" { // as docs/specs/T1c.md writes it; template ids have no hyphen
				k = RestartLoop
			}
			if !slices.Contains(Kinds, k) {
				return s, fmt.Errorf("EVENTS has %q, which is not one of %s", k, strings.Join(Kinds, ", "))
			}
			if !slices.Contains(s.Events, k) {
				s.Events = append(s.Events, k)
			}
		}
		if len(s.Events) == 0 {
			return s, fmt.Errorf("EVENTS names nothing: leave it out for %s, or name some of %s", strings.Join(DefaultKinds, ","), strings.Join(Kinds, ", "))
		}
	}

	s.Host = strings.TrimSpace(getenv("HOST_NAME"))
	if len(s.Host) > 64 || strings.ContainsAny(s.Host, "\n\r\t") {
		return s, errors.New("HOST_NAME is too long or has a line break: at most 64 characters on one line")
	}
	for _, v := range []struct {
		name string
		to   *[]string
	}{{"INCLUDE", &s.Include}, {"EXCLUDE", &s.Exclude}} {
		for _, p := range strings.Split(getenv(v.name), ",") {
			if p = strings.TrimSpace(p); p == "" {
				continue
			}
			if _, err := path.Match(p, ""); err != nil {
				return s, fmt.Errorf("%s has %q, which is not a name or a pattern such as backup-*", v.name, p)
			}
			*v.to = append(*v.to, p)
		}
	}

	s.DockerHost = strings.TrimSpace(getenv("DOCKER_HOST"))
	if s.DockerHost == "" {
		s.DockerHost = DefaultDockerHost
	}
	if _, _, err := dockerAddress(s.DockerHost); err != nil {
		return s, err
	}
	return s, nil
}

// Target is where notices go: the topic, with the docker template and
// ?events= saying exactly the kinds that are on, so Skirl keeps what the
// companion sends (the template's own defaults are the default kinds).
func (s Settings) Target() string {
	return s.URL.String() + "?template=docker&events=" + strings.Join(s.Events, ",")
}

// Server is Skirl's address without the topic.
func (s Settings) Server() string {
	return s.URL.Scheme + "://" + s.URL.Host
}

// Watches says whether a container of this name is watched by name: INCLUDE
// (everything when empty), then EXCLUDE. Its skirl.notify label, read by
// the watcher, comes first.
func (s Settings) Watches(name string) bool {
	if len(s.Include) > 0 && !matchAny(s.Include, name) {
		return false
	}
	return !matchAny(s.Exclude, name)
}

func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

// dockerAddress splits DOCKER_HOST into a network and an address.
func dockerAddress(host string) (network, addr string, err error) {
	switch {
	case strings.HasPrefix(host, "unix://"):
		p := strings.TrimPrefix(host, "unix://")
		if !strings.HasPrefix(p, "/") {
			return "", "", fmt.Errorf("DOCKER_HOST is %s: a socket is unix:// and its full path, such as %s", host, DefaultDockerHost)
		}
		return "unix", p, nil
	case strings.HasPrefix(host, "tcp://"):
		a := strings.TrimSuffix(strings.TrimPrefix(host, "tcp://"), "/")
		if a == "" || !strings.Contains(a, ":") || strings.ContainsAny(a, "/?#") {
			return "", "", fmt.Errorf("DOCKER_HOST is %s: give the host and port, such as tcp://socket-proxy:2375", host)
		}
		return "tcp", a, nil
	}
	return "", "", fmt.Errorf("DOCKER_HOST is %s: use unix:// (the socket, such as %s) or tcp:// (a socket proxy, such as tcp://socket-proxy:2375)", host, DefaultDockerHost)
}
