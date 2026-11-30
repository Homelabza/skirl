// SPDX-License-Identifier: AGPL-3.0-only

package attach

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// logIDLen is how much of a file's id a log line shows.
const logIDLen = 6

// LogID is how a log line names a file: the first 6 characters of its id
// and "…". The id is all a download needs (/file/<id> takes no sign-in),
// so the whole of it never goes in a log (docs/specs/T3.md, item 2).
func LogID(id string) string {
	if len(id) > logIDLen {
		id = id[:logIDLen]
	}
	return id + "…"
}

// quiet is err with the files in its paths named by LogID: an os error's
// text holds the whole path, and whoever gets the error may log it.
func quiet(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return &fs.PathError{Op: pe.Op, Path: logPath(pe.Path), Err: pe.Err}
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return &os.LinkError{Op: le.Op, Old: logPath(le.Old), New: logPath(le.New), Err: le.Err}
	}
	return err
}

func logPath(p string) string {
	if dir, name := filepath.Split(p); ValidID(name) {
		return dir + LogID(name)
	}
	return p
}
