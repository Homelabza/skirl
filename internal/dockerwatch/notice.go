// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"fmt"
	"time"

	"github.com/homelabza/skirl/internal/durations"
)

// The kinds of message (docs/specs/T1c.md, section 2), each on or off by
// name (EVENTS). The built-in docker template's ?events= has the same ids.
const (
	Crash       = "crash"
	OOM         = "oom"
	Unhealthy   = "unhealthy"
	Recovered   = "recovered"
	RestartLoop = "restart_loop"
	Stopped     = "stopped"
	Started     = "started"
	Restarted   = "restarted"
	Updated     = "updated"
)

// Kinds are every kind, in the order the docs and the sender page list them.
var Kinds = []string{Crash, OOM, Unhealthy, Recovered, RestartLoop, Stopped, Started, Restarted, Updated}

// DefaultKinds are those on when EVENTS is not set.
var DefaultKinds = []string{Crash, OOM, Unhealthy, Recovered, RestartLoop}

// Notice is what the companion posts to Skirl, as JSON, for the docker
// template to read. Nothing in it comes from a container's environment,
// labels or command: the name, the image as it was asked for, exit codes,
// durations, the memory limit and the health check's last output.
type Notice struct {
	Event       string `json:"event"`
	Host        string `json:"host"`
	Container   string `json:"container"`
	ContainerID string `json:"container_id"`
	Image       string `json:"image,omitempty"`
	Time        string `json:"time"`

	ExitCode   *int   `json:"exit_code,omitempty"`
	RanFor     string `json:"ran_for,omitempty"`
	RanSeconds *int64 `json:"ran_seconds,omitempty"`
	// OOM: the limit the container had, if any.
	MemoryLimit string `json:"memory_limit,omitempty"`
	// Unhealthy: the health check's last output, cut short.
	HealthOutput string `json:"health_output,omitempty"`
	// Restart loop: how many crashes, in how long.
	Restarts int    `json:"restarts,omitempty"`
	Window   string `json:"window,omitempty"`
	// Recovered: what it had (crash, oom, unhealthy, restart_loop), and how
	// it is now (running again, healthy again).
	Was string `json:"was,omitempty"`
	Now string `json:"now,omitempty"`
	// Stopped: on purpose (docker stop, compose down…) or by itself (exit 0).
	OnPurpose *bool `json:"on_purpose,omitempty"`
	// Updated: the image IDs before and after (short).
	OldImageID string `json:"old_image_id,omitempty"`
	NewImageID string `json:"new_image_id,omitempty"`
}

// healthOutputMax is how much of a health check's output a message keeps.
const healthOutputMax = 300

// Duration in words, to the second and the two largest units, as the
// server writes them (internal/durations): 4 seconds, 3 minutes 12 seconds,
// 2 hours 5 minutes, 3 days 4 hours.
func Duration(d time.Duration) string { return durations.Approx(d) }

// Bytes in IEC units for a memory limit: 512 MiB, 2 GiB.
func Bytes(n int64) string {
	const k = 1024
	switch {
	case n >= k*k*k && n%(k*k*k) == 0:
		return fmt.Sprintf("%d GiB", n/(k*k*k))
	case n >= k*k*k:
		return fmt.Sprintf("%.1f GiB", float64(n)/(k*k*k))
	case n >= k*k:
		return fmt.Sprintf("%d MiB", n/(k*k))
	case n >= k:
		return fmt.Sprintf("%d KiB", n/k)
	}
	return fmt.Sprintf("%d B", n)
}

// short cuts an ID to the 12 characters Docker shows.
func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// cut keeps the first n runes of s, marking a cut with …
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
