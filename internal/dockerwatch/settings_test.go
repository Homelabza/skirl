// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"slices"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
)

const fakeToken = "tk_exampleexampleexampleexample1"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadGood(t *testing.T) {
	s, err := Load(env(map[string]string{"SKIRL_URL": "https://notify.example.com/docker", "SKIRL_TOKEN": fakeToken}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Target() != "https://notify.example.com/docker?template=docker&events=crash,oom,unhealthy,recovered,restart_loop" || s.Server() != "https://notify.example.com" || s.Topic != "docker" {
		t.Errorf("%s %s %s", s.Target(), s.Server(), s.Topic)
	}
	if !slices.Equal(s.Events, DefaultKinds) || s.DockerHost != DefaultDockerHost {
		t.Errorf("%v %s", s.Events, s.DockerHost)
	}
	s, err = Load(env(map[string]string{
		"SKIRL_URL": "http://10.0.0.5:8080/ops/?template=docker", "SKIRL_TOKEN": fakeToken, "EVENTS": "crash, stopped,crash",
		"HOST_NAME": "pve01", "INCLUDE": "web-*,db", "EXCLUDE": "web-test", "DOCKER_HOST": "tcp://socket-proxy:2375",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Target() != "http://10.0.0.5:8080/ops?template=docker&events=crash,stopped" || !slices.Equal(s.Events, []string{"crash", "stopped"}) || s.Host != "pve01" {
		t.Errorf("%s %v %s", s.Target(), s.Events, s.Host)
	}
	for name, want := range map[string]bool{"web-1": true, "db": true, "web-test": false, "cache": false} {
		if s.Watches(name) != want {
			t.Errorf("Watches(%s) != %v", name, want)
		}
	}
}

// Each wrong setting stops it with one line naming the setting, and never
// the token.
func TestLoadWrong(t *testing.T) {
	base := map[string]string{"SKIRL_URL": "https://notify.example.com/docker", "SKIRL_TOKEN": fakeToken}
	for change, says := range map[[2]string]string{
		{"SKIRL_URL", ""}:                                 "SKIRL_URL is not set",
		{"SKIRL_URL", "notify.example.com/docker"}:        "SKIRL_URL is not an address",
		{"SKIRL_URL", "https://notify.example.com"}:       "SKIRL_URL names no topic",
		{"SKIRL_URL", "https://notify.example.com/a/b"}:   "SKIRL_URL names no topic",
		{"SKIRL_URL", "https://u:p@notify.example.com/x"}: "user name or password",
		{"SKIRL_URL", "https://notify.example.com/x?a=1"}: "has a query",
		{"SKIRL_TOKEN", ""}:                               "SKIRL_TOKEN is not set",
		{"SKIRL_TOKEN", "tk_••••••••••••"}:                "placeholder",
		{"SKIRL_TOKEN", "tk_short"}:                       "8 characters",
		{"EVENTS", "crash,reboot"}:                        `"reboot", which is not one of`,
		{"EVENTS", " , "}:                                 "EVENTS names nothing",
		{"INCLUDE", "web-["}:                              "INCLUDE has",
		{"DOCKER_HOST", "ssh://host"}:                     "use unix://",
		{"DOCKER_HOST", "unix://var/run/docker.sock"}:     "full path",
		{"DOCKER_HOST", "tcp://socket-proxy"}:             "host and port",
		{"HOST_NAME", strings.Repeat("h", 65)}:            "HOST_NAME is too long",
	} {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		m[change[0]] = change[1]
		_, err := Load(env(m))
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s=%q: %v, want it to say %q", change[0], change[1], err, says)
		}
		if err != nil && (strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), fakeToken)) {
			t.Errorf("%s: not one line without the token: %q", change[0], err)
		}
	}
}

func TestTokenShapeIsSkirls(t *testing.T) {
	for _, tok := range []string{fakeToken, "skl_" + strings.Repeat("aB3", 14) + "x", "tk_" + strings.Repeat("a", 28), "tk_EXAMPLEexampleexampleexample1", "tk_••••••••4f2a", ""} {
		if tokenShape.MatchString(tok) != auth.LooksLikeToken(tok) {
			t.Errorf("%q: the companion says %v, the server %v", tok, tokenShape.MatchString(tok), auth.LooksLikeToken(tok))
		}
	}
}
