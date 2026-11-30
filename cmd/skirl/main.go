// SPDX-License-Identifier: AGPL-3.0-only

// Command skirl is the Skirl notification server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/textsafe"
	"github.com/homelabza/skirl/web"
)

// defaultTrustedProxies is this machine only (ratelimit.DefaultTrusted). A
// proxy elsewhere is trusted by its own address: the setup wizard's "Trust
// this proxy" records it (docs/specs/SEC2.md, AUTH2).
const defaultTrustedProxies = "127.0.0.0/8,::1/128"

// Set at build time:
//
//	-ldflags "-X main.version=... -X main.commit=... -X main.date=..."
//
// When unset, commit and date fall back to the VCS stamp Go embeds.
var (
	version = "dev"
	commit  = ""
	date    = ""
)

const usageText = `skirl is a self-hosted notification server.

Usage:
  skirl serve [flags]   start the server (skirl serve -h lists the flags)
  skirl user ...        add, list, change, disable and delete users
  skirl token ...       create, list and revoke access tokens
  skirl topic ...       list topics, set visibility and retention, grant access
  skirl template ...    list, show, set and delete message templates
  skirl backup FILE     a consistent copy of the database (--with-attachments: and the files)
  skirl restore FILE    put a backup into the data directory (the server stopped)
  skirl health          exit 0 when the server on this machine answers
  skirl version         print version, commit, build date, Go version and schema

Run 'skirl user help' for the account and topic commands.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}

// run is every command. Whatever it prints passes through a textsafe.Writer
// (SEC1 XSS5): names, labels, messages and errors come from people, the
// database or a backup, and no control character or bidirectional override
// among them reaches the terminal; each command also shows the values it
// prints with textsafe.Quote, so one cannot break a line or a table.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	out, errOut := textsafe.NewWriter(stdout), textsafe.NewWriter(stderr)
	defer func() { _, _ = out.Flush(), errOut.Flush() }()
	return runCommand(args, stdin, out, errOut, getenv)
}

func runCommand(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "serve":
		return serve(args[1:], stdout, stderr, getenv)
	case "user", "token", "topic", "template":
		return newConsole(stdin, stdout, stderr, getenv).runAdmin(args[0], args[1:])
	case "backup":
		return runBackup(args[1:], stdout, stderr, getenv)
	case "restore":
		return runRestore(args[1:], stdout, stderr, getenv)
	case "health":
		return runHealth(args[1:], stdout, stderr, getenv)
	case "version":
		if rest := args[1:]; len(rest) > 0 {
			if len(rest) == 1 && isHelp(rest[0]) {
				fmt.Fprint(stdout, versionUsage)
				return 0
			}
			fmt.Fprintf(stderr, "skirl version: unexpected argument %q\n", rest[0])
			return 2
		}
		printVersionFull(stdout)
		return 0
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	default:
		fmt.Fprintf(stderr, "skirl: unknown command %q\n\n%s", args[0], usageText)
		return 2
	}
}

const versionUsage = `Usage: skirl version

Prints the version, the commit it was built from, when, the Go version and
the database schema version this skirl carries. It takes no flags.
`

func serve(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	opts, err := parseServeFlags(args, getenv, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "skirl serve: %v\nRun 'skirl serve -h' for usage.\n", err)
		return 2
	}

	log := newLogger(opts.logFormat, stderr)
	opts.cfg.Build = buildInfo()

	webFS, err := web.Dist()
	if err != nil {
		log.Error("embedded web app unreadable", "err", err)
		return 1
	}
	srv, err := server.New(opts.cfg, webFS, log)
	if err != nil {
		log.Error("cannot start", "err", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop() // restore default handling: a second signal exits immediately
	}()

	if err := srv.Run(ctx); err != nil {
		log.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

type serveOptions struct {
	cfg       server.Config
	logFormat string
}

// parseServeFlags reads flags, then fills every flag not given on the command
// line from its SKIRL_* environment variable. Flags win over the environment.
func parseServeFlags(args []string, getenv func(string) string, usageOut io.Writer) (serveOptions, error) {
	var listen, dataDir, databaseURL, baseURL, mode, logFormat, devWeb, trusted string
	var behindProxy, noRateLimit bool
	fs := serveFlagSet(&listen, &dataDir, &databaseURL, &baseURL, &mode, &logFormat, &devWeb, &trusted, &behindProxy, &noRateLimit)

	// flag prints its own errors to Output; discard them and report once, in
	// serve. Only -h prints the usage, to usageOut.
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(usageOut)
			fmt.Fprint(usageOut, "Usage: skirl serve [flags]\n\nFlags win over environment variables. There is no config file.\n"+
				"SKIRL_SETUP_TOKEN (environment only): the setup token the wizard asks for before it creates the first admin;\n"+
				"unset, Skirl makes a new one at every start until an admin exists and prints it in its log.\n\n")
			fs.PrintDefaults()
			fs.SetOutput(io.Discard)
		}
		return serveOptions{}, err
	}
	if fs.NArg() > 0 {
		return serveOptions{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	fromEnv, err := applyEnv(fs, getenv)
	if err != nil {
		return serveOptions{}, err
	}
	// Given on the command line or in the environment: such a setting wins
	// over the stored one and is locked in the web app, which says where
	// it was given so it can be changed there.
	given := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	lockedBy := map[string]string{}
	for key, name := range map[string]string{"base_url": "base-url", "proxy_enabled": "behind-proxy", "proxy_trusted": "trusted-proxies", "rate_limits": "no-rate-limit"} {
		switch {
		case fromEnv[name]:
			lockedBy[key] = envName(name)
		case given[name]:
			lockedBy[key] = "--" + name
		}
	}

	if _, _, err := net.SplitHostPort(listen); err != nil {
		return serveOptions{}, fmt.Errorf("--listen %q: want host:port, e.g. :8080", listen)
	}
	if strings.TrimSpace(dataDir) == "" {
		return serveOptions{}, errors.New("--data-dir must not be empty")
	}
	m, err := server.ParseMode(mode)
	if err != nil {
		return serveOptions{}, fmt.Errorf("--mode: %w", err)
	}
	if logFormat != "text" && logFormat != "json" {
		return serveOptions{}, fmt.Errorf("--log-format %q: want text or json", logFormat)
	}
	base, err := parseBaseURL(baseURL)
	if err != nil {
		return serveOptions{}, err
	}
	dev, err := parseHTTPURL("--dev-web", devWeb)
	if err != nil {
		return serveOptions{}, err
	}
	trustedProxies, err := ratelimit.ParsePrefixes(trusted)
	if err != nil {
		return serveOptions{}, fmt.Errorf("--trusted-proxies: %w", err)
	}

	return serveOptions{
		cfg: server.Config{
			Listen:      listen,
			DataDir:     dataDir,
			DatabaseURL: databaseURL,
			BaseURL:     base,
			Mode:        m,
			DevWeb:      dev,
			// Not a flag: secrets do not belong in process listings.
			SetupToken:        getenv("SKIRL_SETUP_TOKEN"),
			BehindProxy:       behindProxy,
			BehindProxySet:    given["behind-proxy"],
			TrustedProxies:    trustedProxies,
			TrustedProxiesSet: given["trusted-proxies"],
			NoRateLimit:       noRateLimit,
			LockedBy:          lockedBy,
		},
		logFormat: logFormat,
	}, nil
}

// envOnly are the settings read only from the environment.
var envOnly = []struct{ Name, Usage string }{
	{"SKIRL_SETUP_TOKEN", "the setup token the wizard asks for before it creates the first admin, at least 24 random characters. Unset, Skirl makes a new one at every start until an admin exists and prints it in its log"},
}

// serveFlagSet defines serve's flags (docs/help/configuration.md is made from it).
func serveFlagSet(listen, dataDir, databaseURL, baseURL, mode, logFormat, devWeb, trusted *string, behindProxy, noRateLimit *bool) *flag.FlagSet {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(listen, "listen", ":8080", "address to listen on")
	fs.StringVar(dataDir, "data-dir", "./data", "directory for the database, attachments and generated secrets")
	fs.StringVar(databaseURL, "database-url", "", "PostgreSQL connection URL (empty: SQLite in the data dir)")
	fs.StringVar(baseURL, "base-url", "", "public address of this server, e.g. https://notify.example.com; given here it cannot be changed in the web app")
	fs.StringVar(mode, "mode", string(server.ModeSelfHosted), "selfhosted or cloud")
	fs.StringVar(logFormat, "log-format", "text", "log format: text or json")
	fs.StringVar(devWeb, "dev-web", "", "development only: proxy the web app to this Vite dev server, e.g. http://localhost:5173")
	fs.BoolVar(behindProxy, "behind-proxy", false, "read client addresses from X-Forwarded-For sent by --trusted-proxies; given here it cannot be changed in the web app")
	fs.StringVar(trusted, "trusted-proxies", defaultTrustedProxies, "comma-separated addresses and CIDRs of proxies whose forwarded headers are believed; given here it cannot be changed in the web app")
	fs.BoolVar(noRateLimit, "no-rate-limit", false, "turn off every rate limit except failed logins")
	fs.VisitAll(func(f *flag.Flag) { f.Usage += " (env " + envName(f.Name) + ")" })
	return fs
}

func envName(flagName string) string {
	return "SKIRL_" + strings.ToUpper(strings.ReplaceAll(flagName, "-", "_"))
}

// applyEnv sets every flag not given on the command line from its
// environment variable, and returns the names of the flags it set.
func applyEnv(fs *flag.FlagSet, getenv func(string) string) (map[string]bool, error) {
	explicit := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	set := make(map[string]bool)
	var err error
	fs.VisitAll(func(f *flag.Flag) {
		if err != nil || explicit[f.Name] {
			return
		}
		if v := getenv(envName(f.Name)); v != "" {
			if setErr := fs.Set(f.Name, v); setErr != nil {
				err = fmt.Errorf("%s: %w", envName(f.Name), setErr)
				return
			}
			set[f.Name] = true
		}
	})
	return set, err
}

// parseBaseURL returns nil for an empty value, or the public address as
// the web app would store it (settings.ParseBaseURL).
func parseBaseURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	norm, err := settings.ParseBaseURL(raw)
	if err != nil {
		return nil, fmt.Errorf("--base-url %q: want http:// or https:// and a host, without a path", raw)
	}
	return url.Parse(norm)
}

// parseHTTPURL returns nil for an empty value, or an absolute http(s) URL.
func parseHTTPURL(flagName, raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%s %q: want an absolute http:// or https:// URL", flagName, raw)
	}
	return u, nil
}

func newLogger(format string, w io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

func buildInfo() server.BuildInfo {
	b := server.BuildInfo{Version: version, Commit: commit, Date: date}
	if info, ok := debug.ReadBuildInfo(); ok && (b.Commit == "" || b.Date == "") {
		var rev, vcsTime string
		var dirty bool
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.time":
				vcsTime = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if b.Commit == "" && rev != "" {
			b.Commit = rev[:min(len(rev), 12)]
			if dirty {
				b.Commit += "-dirty"
			}
		}
		if b.Date == "" {
			b.Date = vcsTime
		}
	}
	if b.Commit == "" {
		b.Commit = "unknown"
	}
	if b.Date == "" {
		b.Date = "unknown"
	}
	return b
}
