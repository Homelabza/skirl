// SPDX-License-Identifier: AGPL-3.0-only

// Package relay is the release-2 hook for native apps (docs/SPEC.md,
// section 9.4): pushes to a native app go through Skirl's relay service,
// already encrypted to the device's key. v1 ships the interface and a
// no-op; nothing calls it yet.
package relay

import (
	"context"
	"time"
)

// Meta is what the relay may see about a push: nothing of its content.
type Meta struct {
	MessageID string
	Priority  int
	TTL       time.Duration
}

// Relay delivers an encrypted payload to a native app's device token.
type Relay interface {
	Send(ctx context.Context, deviceToken string, ciphertext []byte, meta Meta) error
}

// Noop is the v1 relay: it accepts and drops everything.
type Noop struct{}

// Send does nothing.
func (Noop) Send(context.Context, string, []byte, Meta) error { return nil }

var _ Relay = Noop{}
