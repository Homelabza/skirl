// SPDX-License-Identifier: AGPL-3.0-only

//go:build !race

package api

// raceDetector: no race detector in this run (race_on_test.go).
const raceDetector = false
