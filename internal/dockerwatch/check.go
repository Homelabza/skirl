// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Check is skirl-docker check: the settings, Docker, Skirl and what it would
// watch, sending nothing (docs/help/docker.md shows what it prints). It
// returns an error when something is wrong, after printing the line that
// says so.
func Check(ctx context.Context, s Settings, docker *Client, self string, out io.Writer) error {
	fail := func(what string, err error) error {
		_, _ = fmt.Fprintf(out, "Wrong: %s: %v\n", what, err)
		return fmt.Errorf("%s: %w", what, err)
	}
	_, _ = fmt.Fprintln(out, "Settings: fine")
	d, err := docker.Negotiate(ctx)
	if err != nil {
		return fail("Docker at "+s.DockerHost, err)
	}
	host := s.Host
	if host == "" {
		if host, err = docker.HostName(ctx); err != nil {
			return fail("Docker's host name (or set HOST_NAME)", err)
		}
	}
	_, _ = fmt.Fprintf(out, "Docker: %s (API %s), on %s\n", d.Version, d.Asked, host)
	if err := skirlHealth(ctx, s.Server()); err != nil {
		return fail("Skirl at "+s.Server(), err)
	}
	_, _ = fmt.Fprintf(out, "Skirl: %s answers; messages go to the topic %s\n", s.Server(), s.Topic)
	_, _ = fmt.Fprintf(out, "Events: %s\n", strings.Join(s.Events, ", "))
	list, err := docker.Running(ctx)
	if err != nil {
		return fail("the containers", err)
	}
	w := Watcher{Settings: s, Self: self}
	var watched, left []string
	for _, c := range list {
		switch {
		case self != "" && (c.ID == self || strings.HasPrefix(c.ID, self) || strings.HasPrefix(self, c.ID)):
			left = append(left, c.Name+" (itself)")
		case w.watches(c.ID, c.Name, c.Notify):
			watched = append(watched, c.Name)
		case c.Notify == "false":
			left = append(left, c.Name+" (skirl.notify=false)")
		default:
			left = append(left, c.Name+" (INCLUDE or EXCLUDE)")
		}
	}
	slices.Sort(watched)
	slices.Sort(left)
	_, _ = fmt.Fprintf(out, "Watching %d running %s: %s\n", len(watched), plural(len(watched), "container", "containers"), orNothing(watched))
	if len(left) > 0 {
		_, _ = fmt.Fprintf(out, "Leaving out %d: %s\n", len(left), strings.Join(left, ", "))
	}
	_, _ = fmt.Fprintln(out, "OK")
	return nil
}

func plural(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

func orNothing(names []string) string {
	if len(names) == 0 {
		return "none yet"
	}
	return strings.Join(names, ", ")
}

// healthClient follows no redirect, as the sender does not (NewSender): the
// check talks to SKIRL_URL's server and nowhere else, and fails where the
// messages would.
var healthClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// skirlHealth is GET /v1/health: Skirl is there, without sending anything.
// (A publish-only token cannot be checked without publishing; Skirl checks
// it on the first message, and the log says so if it is refused.)
func skirlHealth(ctx context.Context, server string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server+"/v1/health", nil)
	if err != nil {
		return err
	}
	res, err := healthClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return fmt.Errorf("SKIRL_URL answered with a redirect (HTTP %d), which is not followed: set SKIRL_URL to the address it points to", res.StatusCode)
	}
	var h struct {
		Healthy bool `json:"healthy"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&h); err != nil || res.StatusCode != http.StatusOK || !h.Healthy {
		return fmt.Errorf("it answered %d, not Skirl's health", res.StatusCode)
	}
	return nil
}
