// SPDX-License-Identifier: AGPL-3.0-only

//go:build e2epush

package push

import (
	"context"
	"net"
	"testing"
)

// RC1 review, item 12: in the browser tests' build, Diagnostics' reach
// check tries the fake push service for each push service it names, and
// nothing outside; it passes while the fake listens and fails when it is
// gone. A host it does not name is left to the real check.
func TestRC1_12_TheE2EBuildReachesTheStandIn(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	t.Setenv("SKIRL_E2E_PUSH_HOST", ln.Addr().String())
	s := New(Config{})
	for _, h := range ReachHosts {
		if at := s.reachAt(h); at != ln.Addr().String() {
			t.Fatalf("%s: tried %q", h, at)
		}
		if err := s.Reach(context.Background(), h); err != nil {
			t.Fatalf("%s with the stand-in listening: %v", h, err)
		}
	}
	if at := s.reachAt("wns2-par02p.notify.windows.com"); at != "" {
		t.Fatalf("a host Diagnostics does not try went to %q", at)
	}
	_ = ln.Close()
	err = s.Reach(context.Background(), ReachHosts[0])
	if err == nil || ReachError(err) != "the connection was refused or dropped" {
		t.Fatalf("with the stand-in gone: %v (%s)", err, ReachError(err))
	}
}
