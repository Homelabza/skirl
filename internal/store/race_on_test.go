// SPDX-License-Identifier: AGPL-3.0-only

//go:build race

package store

// raceDetector: this run is under -race, which makes SQLite (compiled Go)
// many times slower, so tests that time a query skip.
const raceDetector = true
