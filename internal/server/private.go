// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The data directory is private to the user Skirl runs as (SEC2, DATA3):
// it holds every message, the password hashes, the push keys and the
// files. The directory and every directory in it are 0700, every file
// 0600, whatever the umask or the mode the directory had when it was
// mounted or made. Skirl creates what it writes that way, and at each start
// (of the server and of the commands that open the data directory) takes
// the group's and others' bits off whatever it finds. An install where
// that is not possible (a directory owned by another user, a volume whose
// owner is mapped) keeps working: the log says what could not be changed,
// and so does Diagnostics (PrivacyProblem).

// Privacy is what MakePrivate did in a data directory.
type Privacy struct {
	// Changed lists what was readable by others and no longer is, as
	// paths inside the directory ("." for the directory itself).
	Changed []string
	// Failed lists what others can still read, with why.
	Failed []string
}

// MakePrivate takes the group's and others' permission bits off dir and
// everything in it. It works through an os.Root of dir (dir itself may be
// a symbolic link): a link inside is not followed, and a name swapped for a
// link while it works cannot lead it out of dir. On Windows, where these
// bits mean nothing, it does nothing.
func MakePrivate(dir string) Privacy {
	var p Privacy
	if runtime.GOOS == "windows" {
		return p
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		p.Failed = append(p.Failed, fmt.Sprintf(".: %v", err))
		return p
	}
	defer func() { _ = root.Close() }()
	_ = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			p.Failed = append(p.Failed, fmt.Sprintf("%s: %v", path, err))
			return nil // what cannot be read is reported, the rest still done
		}
		if !d.Type().IsRegular() && !d.IsDir() {
			return nil // a link, or anything else that is not Skirl's
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // gone meanwhile (a -shm file, an upload finishing)
		}
		if err != nil {
			p.Failed = append(p.Failed, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		perm := info.Mode().Perm()
		if perm&0o077 == 0 {
			return nil
		}
		if err := root.Chmod(path, perm&^0o077); err != nil {
			p.Failed = append(p.Failed, fmt.Sprintf("%s is %v and cannot be changed: %v%s", path, info.Mode(), errors.Unwrap(err), owner(info)))
			if d.IsDir() && path != "." {
				return fs.SkipDir
			}
			return nil
		}
		p.Changed = append(p.Changed, path)
		return nil
	})
	return p
}

// makePrivate is MakePrivate with what it did logged: what it changed
// (once, as an install from before SEC2 is put right), and what it could
// not.
func makePrivate(dir string, log *slog.Logger) {
	p := MakePrivate(dir)
	if len(p.Changed) > 0 {
		log.Warn("the data directory was readable by other users: made it and its files readable by Skirl's user only (0700/0600)",
			"data_dir", dir, "changed", len(p.Changed), "paths", sample(p.Changed))
	}
	if len(p.Failed) > 0 {
		log.Error("the data directory is readable by other users and Skirl cannot change that: they can read every message, "+
			"the password hashes, the push keys and the files. Make the directory and everything in it belong to the user Skirl runs as, "+
			"or chmod 700 the directory yourself",
			"data_dir", dir, "user", userDesc(), "problems", sample(p.Failed))
	}
}

// PrivacyProblem says, changing nothing, what in dir others may read: the
// directory itself, the database's files and the directories Skirl keeps
// there (their own mode guards the files in them). "" when nothing.
func PrivacyProblem(dir string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	var open []string
	for _, name := range []string{".", DatabaseFile, DatabaseFile + "-wal", DatabaseFile + "-shm", AttachmentsDir, BackupsDir} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if info.Mode().Perm()&0o077 != 0 {
			open = append(open, fmt.Sprintf("%s is %v%s", name, info.Mode(), owner(info)))
		}
	}
	if len(open) == 0 {
		return ""
	}
	return fmt.Sprintf("In %s, readable by other users: %s (Skirl runs as %s).", dir, strings.Join(open, "; "), userDesc())
}

// sample is the first few of a list, for one log line.
func sample(s []string) string {
	const most = 5
	if len(s) <= most {
		return strings.Join(s, ", ")
	}
	return strings.Join(s[:most], ", ") + fmt.Sprintf(" and %d more", len(s)-most)
}
