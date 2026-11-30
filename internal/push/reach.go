// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"crypto/ecdh"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"strings"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/store"
)

// ReachHosts are the push services the Diagnostics page tries: Google's
// (Chrome, Android), Mozilla's (Firefox) and Apple's (Safari). Microsoft's,
// which Edge on a computer uses, gives each device a host of its own
// (*.notify.windows.com), so there is none to try in advance.
var ReachHosts = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com"}

// Reach opens a TLS connection to host on port 443 through the push
// client's dialer, so the same address checks apply. It sends no request
// and no credentials, and closes the connection at once.
//
// In the browser tests' build the host's stand-in is tried instead
// (Unsafe.ReachAt, unsafe_e2e.go): a TCP connection to the fake push
// service, so the check passes while it listens and fails ("the connection
// was refused or dropped") when the test has stopped it.
func (s *Service) Reach(ctx context.Context, host string) error {
	d := newDialer(s.checkAddr)
	if s.reachAt != nil {
		if at := s.reachAt(host); at != "" {
			conn, err := d.DialContext(ctx, "tcp", at)
			if err != nil {
				return err
			}
			return conn.Close()
		}
	}
	conn, err := d.dialTLS(ctx, net.JoinHostPort(host, "443"), &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return err
	}
	return conn.Close()
}

// ReachError says in a few words why a push service could not be reached,
// without addresses.
func ReachError(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var op *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "no answer within 5 seconds"
	case errors.As(err, &dns):
		return "the name does not resolve"
	case errors.As(err, &cert):
		return "its certificate is not trusted here"
	case err != nil && strings.Contains(err.Error(), "not a public address"):
		return "it resolves to a private address"
	case errors.As(err, &op) && op.Op == "dial":
		return "the connection was refused or dropped"
	}
	return "the secure connection failed"
}

// Errors of CheckVAPID.
var (
	ErrNoKeys       = errors.New("no push key pair is stored")
	ErrKeysMismatch = errors.New("the stored public key does not match the private key")
	ErrKeysBroken   = errors.New("the stored private key cannot be read")
)

// CheckVAPID reports whether the stored VAPID pair exists and its public
// key is the one derived from the private key.
func CheckVAPID(ctx context.Context, st store.SettingStore, workspaceID int64) error {
	rows, err := st.Settings(ctx, workspaceID, "push.vapid_")
	if err != nil {
		return err
	}
	if rows[SettingPrivateKey] == "" || rows[SettingPublicKey] == "" {
		return ErrNoKeys
	}
	pemJSON, err := json.Marshal(rows[SettingPrivateKey])
	if err != nil {
		return ErrKeysBroken
	}
	var k webpush.VAPIDKeys
	if err := k.UnmarshalJSON(pemJSON); err != nil {
		return ErrKeysBroken
	}
	if k.PublicKeyString() != rows[SettingPublicKey] {
		return ErrKeysMismatch
	}
	if _, err := ecdh.P256().NewPublicKey(mustDecode(rows[SettingPublicKey])); err != nil {
		return ErrKeysMismatch
	}
	return nil
}

func mustDecode(s string) []byte {
	b, _ := decodeKey(s)
	return b
}
