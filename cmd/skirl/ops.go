// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/backup"
	"github.com/homelabza/skirl/internal/durations"
	"github.com/homelabza/skirl/internal/store"
)

// dataDirFlag adds --data-dir, defaulting to SKIRL_DATA_DIR, else ./data,
// as serve and the account commands read it.
func dataDirFlag(fs *flag.FlagSet, getenv func(string) string) *string {
	def := "./data"
	if v := getenv("SKIRL_DATA_DIR"); v != "" {
		def = v
	}
	return fs.String("data-dir", def, "data directory (env SKIRL_DATA_DIR)")
}

const backupUsage = `Usage: skirl backup [--data-dir DIR] [--with-attachments] FILE

Writes a consistent copy of the database to FILE while the server runs.
With --with-attachments, FILE is one archive (tar.gz) holding the database
and the attachments directory. The copy holds the password hashes, the
hashed tokens and the push keys: keep it as safe as the data directory.
`

func backupFlagSet(getenv func(string) string) (fs *flag.FlagSet, dataDir *string, withAttachments *bool) {
	fs = flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataDir = dataDirFlag(fs, getenv)
	withAttachments = fs.Bool("with-attachments", false, "also the attachments: FILE is then one archive (tar.gz)")
	return fs, dataDir, withAttachments
}

func runBackup(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs, dataDir, withAttachments := backupFlagSet(getenv)
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, backupUsage+"\nFlags:\n")
		printFlags(stdout, fs)
		return 0
	}
	if err != nil || len(pos) != 1 {
		fmt.Fprint(stderr, backupUsage)
		return 2
	}
	sum, err := backup.Create(context.Background(), *dataDir, pos[0], version, *withAttachments)
	if err != nil {
		fmt.Fprintf(stderr, "skirl backup: %v\n", err)
		return 1
	}
	if sum.Archive {
		fmt.Fprintf(stdout, "Backed up the database (schema %d) and %d attachment files to %s.\n", sum.Schema, sum.Attachments, sum.Path)
	} else {
		fmt.Fprintf(stdout, "Backed up the database (schema %d) to %s. The attached files are not in it, nor their links: add --with-attachments for them.\n", sum.Schema, sum.Path)
	}
	fmt.Fprintln(stdout, "It holds every message, the password hashes, the hashed tokens and the push keys: keep it as safe as the data directory.")
	if sum.Unrestorable != "" {
		fmt.Fprintf(stderr, "Warning: skirl restore will refuse this backup: the database %s. Something other than Skirl changed it; remove what it added, or restore an older backup.\n",
			strings.TrimPrefix(sum.Unrestorable, "its "))
	}
	return 0
}

const restoreUsage = `Usage: skirl restore [--data-dir DIR] [--force] FILE

Puts a backup made by skirl backup into the data directory. The server must
be stopped. A data directory that already holds a database is replaced only
with --force. A backup from an older release is migrated when the server
starts; one from a newer release is refused.

It takes only what skirl backup writes, and checks it before it touches the
data directory: a database whose tables, indexes, triggers and views are
exactly what Skirl's migrations make, and sound; in an archive, files the
database records, of the sizes it records. Anything else (another trigger, an
extra file, an entry larger than the disk has room for) is refused.
`

func restoreFlagSet(getenv func(string) string) (fs *flag.FlagSet, dataDir *string, force *bool) {
	fs = flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataDir = dataDirFlag(fs, getenv)
	force = fs.Bool("force", false, "replace the database in a data directory that has one")
	return fs, dataDir, force
}

func runRestore(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs, dataDir, force := restoreFlagSet(getenv)
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, restoreUsage+"\nFlags:\n")
		printFlags(stdout, fs)
		return 0
	}
	if err != nil || len(pos) != 1 {
		fmt.Fprint(stderr, restoreUsage)
		return 2
	}
	sum, err := backup.Restore(context.Background(), pos[0], *dataDir, *force)
	if err != nil {
		fmt.Fprintf(stderr, "skirl restore: %v\n", err)
		return 1
	}
	what := "the database"
	if sum.Archive {
		what = fmt.Sprintf("the database and %d attachment files", sum.Attachments)
	}
	fmt.Fprintf(stdout, "Restored %s (schema %d) into %s. Start the server on it: skirl serve --data-dir %s\n", what, sum.Schema, *dataDir, *dataDir)
	if sum.LeftOut > 0 {
		fmt.Fprintf(stdout, "Left out %d files the database does not know (sent while the backup was made); the server would remove them.\n", sum.LeftOut)
	}
	return 0
}

const healthUsage = `Usage: skirl health [--listen ADDR]

Exits 0 when the server on this machine answers its health route
(/v1/health), 1 otherwise. ADDR is serve's --listen (env SKIRL_LISTEN,
default :8080); an empty or wildcard host means this machine. For the
container image's HEALTHCHECK, which has no shell or curl.
`

func healthFlagSet(getenv func(string) string) (fs *flag.FlagSet, listen *string, timeout *time.Duration) {
	fs = flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	def := ":8080"
	if v := getenv("SKIRL_LISTEN"); v != "" {
		def = v
	}
	listen = fs.String("listen", def, "the address serve listens on (env SKIRL_LISTEN)")
	timeout = new(time.Duration)
	durations.Var(fs, timeout, "timeout", 5*time.Second, "how long to wait for the answer, such as 5 seconds or 500 ms")
	return fs, listen, timeout
}

func runHealth(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs, listen, timeout := healthFlagSet(getenv)
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, healthUsage+"\nFlags:\n")
		printFlags(stdout, fs)
		return 0
	} else if err != nil || fs.NArg() > 0 {
		fmt.Fprint(stderr, healthUsage)
		return 2
	}
	host, port, err := net.SplitHostPort(*listen)
	if err != nil {
		fmt.Fprintf(stderr, "skirl health: --listen %q: want host:port\n", *listen)
		return 2
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	url := "http://" + net.JoinHostPort(host, port) + "/v1/health"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "skirl health: %s: %v\n", url, err)
		return 1
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "skirl health: %s answered %d\n", url, res.StatusCode)
		return 1
	}
	fmt.Fprintln(stdout, "healthy")
	return 0
}

func printVersionFull(w io.Writer) {
	b := buildInfo()
	fmt.Fprintf(w, "skirl %s\ncommit %s\nbuilt  %s\ngo     %s\nschema %d\n", b.Version, b.Commit, b.Date, runtime.Version(), store.SchemaVersion())
}
