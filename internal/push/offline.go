// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// No test may contact anything outside the machine (RC1 review, item 12):
// not a push service, not a DNS server. The guard sits at the two places
// where Skirl's own code leaves the machine, the dialer's lookup and its
// socket (dial.go): Diagnostics' reach check, every push, and so every
// test helper's push service, whatever its address check, go through them.
// A name other than localhost is refused before it is looked up, so not
// even a DNS question goes out, and an address that is not loopback before
// a socket is opened.
//
// It is on in every Go test binary (testing.Testing), with no setting to
// forget, and in the e2epush build when SKIRL_TEST_OFFLINE names a file
// (unsafe_e2e.go; the browser tests set it). A release build has neither:
// testing.Testing is false there and nothing reads the variable.
//
// In a test binary a refusal ends the run at once: it says what was tried,
// the stack that tried it and the tests running, and exits with status 3,
// so no test can pass by tolerating a failed dial and no recover can hide
// it. In the e2epush build the dial fails, and the attempt is written to
// the file and to the log; the browser tests' global teardown fails the
// run when the file is not empty (web/e2e/offline.ts).
//
// In test binaries the guard also wraps http.DefaultTransport's dialer, so
// a test's own request with Go's default client is held to it too.
//
// What it cannot see: connections opened by other code than these two
// dialers (a test or a library with its own net.Dial or http.Transport,
// UDP, the Docker companion's client), lookups made directly with net's
// resolver, and the programs a test starts that are not test binaries (a
// release build of skirl serve, git, sh).
var guard = &offlineGuard{exit: testing.Testing(), on: testing.Testing()}

func init() {
	if guard.on {
		guardDefaultTransport()
	}
}

type offlineGuard struct {
	on   bool   // refuse what leaves the machine
	exit bool   // end the process at the first attempt (a test binary)
	path string // where the e2epush build writes each attempt

	mu sync.Mutex
}

// errOffline is the e2epush build's refusal.
var errOffline = errors.New("the test build contacts nothing outside this machine (SKIRL_TEST_OFFLINE)")

// lookup checks a host before it is looked up: an IP address asks nobody,
// "localhost" is the hosts file's, and any other name is refused.
func (g *offlineGuard) lookup(host string) error {
	if !g.on {
		return nil
	}
	if _, err := netip.ParseAddr(host); err == nil || strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return nil
	}
	return g.refuse("look up " + host)
}

// name checks a host that is dialled by name, looked up and connected to
// at once: an IP address is checked as an address, a name as a lookup.
func (g *offlineGuard) name(host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		return g.addr(netip.AddrPortFrom(ip, 0))
	}
	return g.lookup(host)
}

// addr checks an address before a socket is opened to it.
func (g *offlineGuard) addr(ap netip.AddrPort) error {
	if !g.on || ap.Addr().Unmap().IsLoopback() {
		return nil
	}
	if ap.Port() == 0 {
		return g.refuse("connect to " + ap.Addr().String())
	}
	return g.refuse("connect to " + ap.String())
}

func (g *offlineGuard) refuse(what string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	line := fmt.Sprintf("%s skirl (pid %d): refused to %s: outside this machine", time.Now().UTC().Format(time.RFC3339), os.Getpid(), what)
	if g.path != "" {
		if f, err := os.OpenFile(g.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(f, line)
			_ = f.Close()
		}
	}
	if !g.exit {
		_, _ = fmt.Fprintln(os.Stderr, line)
		return errOffline
	}
	_, _ = fmt.Fprintf(os.Stderr, "\n%s.\nNo test may contact anything outside this machine (internal/push/offline.go).\n"+
		"Tests running: %s\n\n%s\n", line, strings.Join(runningTests(), ", "), debug.Stack())
	os.Exit(3)
	return nil
}

// closures is the end of a function literal's name in a stack frame.
var closures = regexp.MustCompile(`(\.func\d+)+$`)

// runningTests names the tests running: in a dump of every goroutine, the
// function each testing.tRunner frame runs (the frame above it).
func runningTests() []string {
	buf := make([]byte, 4<<20)
	lines := strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n")
	var names []string
	for i, l := range lines {
		if !strings.HasPrefix(l, "testing.tRunner(") || i < 2 {
			continue
		}
		fn := lines[i-2] // each frame is its function's line, then its file's
		if j := strings.LastIndexByte(fn, '('); j > 0 {
			fn = fn[:j]
		}
		fn = fn[strings.LastIndexByte(fn, '/')+1:]
		if pkg, name, ok := strings.Cut(fn, "."); ok && pkg != "testing" { // testing's own: the runner of them all
			if name = closures.ReplaceAllString(name, ""); !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return []string{"(none found)"}
	}
	return names
}

// guardDefaultTransport holds net/http's default client to the guard.
func guardDefaultTransport() {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return
	}
	dial := tr.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err == nil {
			if err := guard.name(host); err != nil {
				return nil, &net.OpError{Op: "dial", Net: network, Err: err}
			}
		}
		return dial(ctx, network, address)
	}
}
