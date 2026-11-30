// SPDX-License-Identifier: AGPL-3.0-only

//go:build race

package tmpl

import "time"

// raceMargin is how much later than its deadline a render may end in this
// run: the race detector makes every step several times slower, so a
// render stops further past its deadline than without it.
const raceMargin = 100 * time.Millisecond
