// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package server

import "io/fs"

func owner(fs.FileInfo) string { return "" }

func userDesc() string { return "this user" }
