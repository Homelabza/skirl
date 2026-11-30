// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// RC1 review, item 12: no test contacts anything outside the machine. In
// a test binary the guard (offline.go) is on with nothing to set, and a
// test that tries ends the run with status 3, saying what it tried.
//
// Each attempt runs in a copy of this test binary (offlineHelper), so the
// run that ends is the copy's. None can leave the machine even with the
// guard broken: the name is looked up with a resolver that asks no one,
// and 0.0.0.0 is this machine. The copy says so and exits 0 if the guard
// let it through.
func TestRC1_12_TheGuardEndsARunThatReachesOut(t *testing.T) {
	if !guard.on || !guard.exit {
		t.Fatal("the guard is off in a test binary")
	}
	for _, c := range []struct{ name, want string }{
		{"reach", "refused to look up fcm.googleapis.com: outside this machine"},
		{"dial", "refused to connect to 0.0.0.0:9: outside this machine"},
		{"http", "refused to connect to 0.0.0.0: outside this machine"},
		{"http-name", "refused to look up example.com: outside this machine"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestRC1_12_OfflineHelper$", "-test.count=1")
			cmd.Env = append(os.Environ(), "SKIRL_OFFLINE_HELPER="+c.name)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 3 {
				t.Fatalf("the run went on (%v):\n%s", err, out)
			}
			for _, w := range []string{c.want, "No test may contact anything outside this machine", "Tests running: TestRC1_12_OfflineHelper"} {
				if !strings.Contains(string(out), w) {
					t.Errorf("no %q in:\n%s", w, out)
				}
			}
		})
	}
}

// TestRC1_12_OfflineHelper is the copy's side of the test above; it does
// nothing in a run of its own.
func TestRC1_12_OfflineHelper(t *testing.T) {
	what := os.Getenv("SKIRL_OFFLINE_HELPER")
	if what == "" {
		t.Skip("run by TestRC1_12_TheGuardEndsARunThatReachesOut")
	}
	// Were the guard to let a name through, this resolver asks no one.
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("the helper's resolver asks no one")
	}}
	ctx := context.Background()
	var err error
	switch what {
	case "reach": // what Diagnostics does, asked by an admin
		err = (&Service{checkAddr: func(netip.Addr) error { return nil }}).Reach(ctx, "fcm.googleapis.com")
	case "dial": // a push, whatever the address check allows
		var c net.Conn
		if c, err = newDialer(func(netip.Addr) error { return nil }).DialContext(ctx, "tcp", "0.0.0.0:9"); err == nil {
			_ = c.Close()
		}
	case "http", "http-name": // a test's own request with Go's default client
		url := map[string]string{"http": "http://0.0.0.0:9/", "http-name": "http://example.com/"}[what]
		var res *http.Response
		if res, err = http.Get(url); err == nil { //nolint:noctx // the guard ends it before any context matters
			_ = res.Body.Close()
		}
	}
	t.Fatalf("the guard let %s through: %v", what, err)
}

// What stays allowed: loopback, by address and as localhost, through the
// push dialer and Go's default client.
func TestRC1_12_TheGuardLetsLoopbackThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	for _, host := range []string{"127.0.0.1", "localhost"} {
		c, err := newDialer(func(netip.Addr) error { return nil }).DialContext(context.Background(), "tcp", net.JoinHostPort(host, port))
		if err != nil {
			t.Fatalf("%s through the push dialer: %v", host, err)
		}
		_ = c.Close()
		res, err := http.Get("http://" + net.JoinHostPort(host, port) + "/") //nolint:noctx // a test's plain request
		if err != nil {
			t.Fatalf("%s through Go's default client: %v", host, err)
		}
		_ = res.Body.Close()
	}
}

// The e2epush build's guard refuses without ending the server, and writes
// each attempt, without anything but the host, to the file the browser
// tests read.
func TestRC1_12_TheBrowserTestsGuardWritesEachAttempt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outside.log")
	g := &offlineGuard{on: true, path: path}
	if err := g.lookup("web.push.apple.com"); !errors.Is(err, errOffline) {
		t.Fatalf("lookup: %v", err)
	}
	if err := g.addr(netip.MustParseAddrPort("17.57.144.10:443")); !errors.Is(err, errOffline) {
		t.Fatalf("connect: %v", err)
	}
	for _, ok := range []error{g.lookup("localhost"), g.lookup("::1"), g.addr(netip.MustParseAddrPort("127.0.0.1:18491")), g.addr(netip.MustParseAddrPort("[::ffff:127.0.0.1]:1"))} {
		if ok != nil {
			t.Fatalf("loopback refused: %v", ok)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "refused to look up web.push.apple.com: outside this machine") ||
		!strings.HasSuffix(lines[1], "refused to connect to 17.57.144.10:443: outside this machine") {
		t.Fatalf("the record:\n%s", b)
	}
}
