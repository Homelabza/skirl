// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"strings"
	"testing"
)

// RC1 review, item 11: a delivery Microsoft's push service throttled at
// every try (406, push.FailureKind) is counted as the push service being
// busy, as a 429 is, not as a refusal for that device.
func TestRC1_11_DeliveriesCheckCountsMicrosoftsThrottleAsBusy(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	edge := f.device(t, ann, "Edge on Windows")
	f.failWith(t, edge, "push service refused: 406", 60)
	c := f.check(t)
	if c.Status != Warn || c.Counts["busy"] != 1 || c.Counts["refused"] != 0 ||
		!strings.Contains(c.Found, "The push service was busy or down for it at every try") {
		t.Fatalf("a 406 at every try: %+v", c)
	}
}
