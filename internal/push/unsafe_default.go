// SPDX-License-Identifier: AGPL-3.0-only

//go:build !e2epush

package push

// buildUnsafe: the production binary never relaxes the endpoint checks.
func buildUnsafe() *Unsafe { return nil }
