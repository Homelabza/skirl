// SPDX-License-Identifier: AGPL-3.0-only

//go:build !race

package tmpl

// raceMargin: no race detector, no extra time (race_on_test.go).
const raceMargin = 0
