// SPDX-License-Identifier: AGPL-3.0-only

// Command skirl-docker is Skirl's optional Docker companion
// (docs/specs/T1c.md, docs/help/docker.md): it follows a Docker daemon's
// container events and posts the ones worth knowing about (a crash, an
// out-of-memory kill, a failing health check, a restart loop, and their
// recovery) to a Skirl topic, where the built-in docker template turns
// them into messages. Settings come from the environment only.
//
//	skirl-docker           watch (the image's default)
//	skirl-docker check     the settings, Docker, Skirl and what it would watch; sends nothing
//	skirl-docker version   the version
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/homelabza/skirl/internal/dockerwatch"
)

// Set at build time from the VERSION file (CONTRIBUTING.md, "Versions"):
//
//	-ldflags "-X main.version=... -X main.commit=... -X main.date=..."
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "version":
		_, _ = fmt.Fprintf(stdout, "skirl-docker %s\ncommit %s\nbuilt %s\n", version, commit, date)
		return 0
	case "", "check":
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(stdout, "usage: skirl-docker [check | version]; settings in the environment: docs/help/docker.md")
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "skirl-docker: unknown command %q (check, version)\n", cmd)
		return 2
	}
	s, err := dockerwatch.Load(getenv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "skirl-docker: %v\n", err)
		return 2
	}
	docker, err := dockerwatch.NewClient(s.DockerHost)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "skirl-docker: %v\n", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	self := dockerwatch.SelfID()
	if cmd == "check" {
		if dockerwatch.Check(ctx, s, docker, self, stdout) != nil {
			return 1
		}
		return 0
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	d, err := docker.Negotiate(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "skirl-docker: cannot reach Docker at %s: %v (is the socket mounted, or the proxy running?)\n", s.DockerHost, err)
		return 1
	}
	host := s.Host
	if host == "" {
		if host, err = docker.HostName(ctx); err != nil {
			_, _ = fmt.Fprintf(stderr, "skirl-docker: cannot read Docker's host name: %v (set HOST_NAME)\n", err)
			return 1
		}
	}
	sender := dockerwatch.NewSender(s, log, version)
	log.Info("skirl-docker started", "version", version, "docker", d.Version, "api", d.Asked, "host", host,
		"skirl", s.Server(), "topic", s.Topic, "events", fmt.Sprint(s.Events))
	go sender.Run(ctx)
	w := &dockerwatch.Watcher{Docker: docker, Settings: s, Sender: sender, Log: log, Self: self}
	if err := w.Run(ctx, host); err != nil {
		_, _ = fmt.Fprintf(stderr, "skirl-docker: %v\n", err)
		return 1
	}
	// Stopping (docker stop, the daemon shutting down): what is queued gets 5 s.
	sender.Flush(5 * time.Second)
	log.Info("skirl-docker stopped", "unsent", sender.Pending())
	return 0
}
