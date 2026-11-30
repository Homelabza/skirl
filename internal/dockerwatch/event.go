// SPDX-License-Identifier: AGPL-3.0-only

// Package dockerwatch is the Docker companion (docs/specs/T1c.md): it
// follows a Docker daemon's container events, decides which are worth a
// message (rules.go) and posts those to a Skirl topic with ?template=docker.
// It only reads from Docker (client.go), and never sends environment
// variables, labels, command lines or anything else that could hold a
// secret: a Notice (notice.go) holds names, images, exit codes and times.
package dockerwatch

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Event is one container event from GET /events, as every API version from
// 1.41 to 1.57 writes it: Type, Action, Actor.ID, Actor.Attributes (which
// carry the name, the image, the labels, and per action exitCode, signal or
// execDuration), time and timeNano. The deprecated status, id and from of
// older versions are ignored.
type Event struct {
	Type   string `json:"Type"`
	Action string `json:"Action"`
	Actor  struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
	Time     int64 `json:"time"`
	TimeNano int64 `json:"timeNano"`
}

// ParseEvent reads one event of the stream.
func ParseEvent(b []byte) (Event, error) {
	var e Event
	err := json.Unmarshal(b, &e)
	return e, err
}

// When is the event's time (timeNano, or time on a daemon without it).
func (e Event) When() time.Time {
	if e.TimeNano > 0 {
		return time.Unix(0, e.TimeNano).UTC()
	}
	return time.Unix(e.Time, 0).UTC()
}

// Kind is the action without its detail: "health_status: unhealthy" is
// health_status, "exec_start: sh -c …" is exec_start (whose detail is a
// command line, which is never read).
func (e Event) Kind() string {
	k, _, _ := strings.Cut(e.Action, ":")
	return strings.TrimSpace(k)
}

// Health is a health_status event's new state: healthy, unhealthy or starting.
func (e Event) Health() string {
	if e.Kind() != "health_status" {
		return ""
	}
	_, s, _ := strings.Cut(e.Action, ":")
	return strings.TrimSpace(s)
}

// Name is the container's name, without Docker's leading slash.
func (e Event) Name() string { return strings.TrimPrefix(e.Actor.Attributes["name"], "/") }

// Image is the image as the container was created from it (nginx:1.30).
func (e Event) Image() string { return e.Actor.Attributes["image"] }

// ExitCode is a die event's exit code, or -1.
func (e Event) ExitCode() int {
	n, err := strconv.Atoi(e.Actor.Attributes["exitCode"])
	if err != nil {
		return -1
	}
	return n
}

// Ran is how long a die event's container ran (execDuration, whole
// seconds; 0 when the daemon does not say).
func (e Event) Ran() time.Duration {
	n, err := strconv.Atoi(e.Actor.Attributes["execDuration"])
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

// Notify is the container's skirl.notify label: "true", "false" or "".
// It is the one label read; none is ever sent.
func (e Event) Notify() string { return e.Actor.Attributes["skirl.notify"] }

// Actions are the container events the companion asks for (GET /events
// filters on event: health_status matches every health_status: state).
var Actions = []string{"create", "start", "kill", "oom", "die", "stop", "restart", "rename", "destroy", "health_status"}
