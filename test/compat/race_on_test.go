// SPDX-License-Identifier: AGPL-3.0-only

//go:build race

package compat

// raceDetector: this run is under -race, which makes rendering about ten
// times slower.
const raceDetector = true
