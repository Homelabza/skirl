// SPDX-License-Identifier: AGPL-3.0-only

//go:build race

package api

// raceDetector: this run is under -race, which makes every request many
// times slower. Tests that only walk a long table of requests one after
// another (no concurrency for the detector to look at) skip their walk.
const raceDetector = true
