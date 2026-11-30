// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"context"
	"testing"
	"time"
)

func TestNoopAcceptsEverything(t *testing.T) {
	var r Relay = Noop{}
	if err := r.Send(context.Background(), "token", []byte{1, 2, 3}, Meta{MessageID: "m", Priority: 5, TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
}
