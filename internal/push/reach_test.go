// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestReachUsesTheDialChecks(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("Reach sent a request")
	}))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())

	// The release dialer refuses loopback, as it does for pushes.
	s := &Service{checkAddr: blockedAddr}
	err := s.Reach(context.Background(), host)
	if err == nil || ReachError(err) != "it resolves to a private address" {
		t.Fatalf("loopback reached: %v (%s)", err, ReachError(err))
	}

	// With loopback allowed, the handshake happens (and fails here only
	// on the test certificate, so the connection was made).
	s = &Service{checkAddr: func(netip.Addr) error { return nil }}
	ctx := context.Background()
	conn, err := newDialer(s.checkAddr).dialTLS(ctx, net.JoinHostPort(host, port), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = conn.Close()
	var cert *tls.CertificateVerificationError
	if _, err := newDialer(s.checkAddr).dialTLS(ctx, net.JoinHostPort(host, port), &tls.Config{ServerName: "example.com"}); !errors.As(err, &cert) ||
		ReachError(err) != "its certificate is not trusted here" {
		t.Fatalf("untrusted certificate: %v", err)
	}
}

func TestReachErrorWording(t *testing.T) {
	for err, want := range map[error]string{
		context.DeadlineExceeded:                       "no answer within 5 seconds",
		&net.DNSError{Err: "no such host"}:             "the name does not resolve",
		&net.OpError{Op: "dial", Err: errors.New("x")}: "the connection was refused or dropped",
		errors.New("tls: handshake failure"):           "the secure connection failed",
	} {
		if got := ReachError(err); got != want || strings.Contains(got, "127.0.0.1") {
			t.Errorf("%v: %q", err, got)
		}
	}
}

func TestCheckVAPID(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if err := CheckVAPID(ctx, e.st, e.ws); err != nil {
		t.Fatalf("fresh pair: %v", err)
	}
	_ = e.st.SetSetting(ctx, e.ws, SettingPublicKey, "BAAA")
	if err := CheckVAPID(ctx, e.st, e.ws); !errors.Is(err, ErrKeysMismatch) {
		t.Fatalf("mismatch: %v", err)
	}
	_ = e.st.SetSetting(ctx, e.ws, SettingPrivateKey, "not a key")
	if err := CheckVAPID(ctx, e.st, e.ws); !errors.Is(err, ErrKeysBroken) {
		t.Fatalf("broken: %v", err)
	}
	_ = e.st.SetSetting(ctx, e.ws, SettingPrivateKey, "")
	if err := CheckVAPID(ctx, e.st, e.ws); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("none: %v", err)
	}
}
