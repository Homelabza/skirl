// SPDX-License-Identifier: AGPL-3.0-only

// Package backup makes and restores copies of a Skirl data directory
// (docs/specs/R1.md, section 2): skirl backup and skirl restore.
//
// A backup is either the database alone (a SQLite file) or, with the
// attachments, a gzipped tar archive holding skirl.db, the attachments
// directory and a small manifest. Either holds everything in the database:
// accounts with their password hashes, tokens (hashed), the push keys
// (VAPID), settings and history. Treat it like the data directory itself.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/store"
)

// Manifest is skirl-backup.json in an archive.
type Manifest struct {
	Format      int    `json:"format"`
	CreatedAt   string `json:"created_at"`
	Version     string `json:"skirl_version"`
	Schema      int    `json:"schema"`
	Attachments int    `json:"attachments"`
}

const manifestName = "skirl-backup.json"

// Summary says what a backup or restore did.
type Summary struct {
	Path        string
	Schema      int
	Archive     bool
	Attachments int
	// LeftOut: restore left out this many files the database does not
	// record (uploaded after it was copied; the server would remove them).
	LeftOut int
	// Unrestorable: backup's database is not one restore takes (its schema
	// is not what the migrations make), and why. The backup is written all
	// the same.
	Unrestorable string
}

// Create writes a backup of dataDir to dest, which must not exist. It is
// consistent while a server is writing: the database is one snapshot
// (VACUUM INTO), taken before the attachments are copied, so every file a
// row names is there (a file uploaded after the snapshot may come along
// unreferenced, and is dropped by the server's sweep).
func Create(ctx context.Context, dataDir, dest, version string, withAttachments bool) (Summary, error) {
	db := filepath.Join(dataDir, server.DatabaseFile)
	if _, err := os.Stat(db); err != nil {
		return Summary{}, fmt.Errorf("no database in %s: %w", dataDir, err)
	}
	if _, err := os.Stat(dest); err == nil {
		return Summary{}, fmt.Errorf("%s already exists; choose a new name", dest)
	}
	if !withAttachments {
		if err := store.BackupDatabase(ctx, db, dest); err != nil {
			return Summary{}, err
		}
		schema, unrestorable, err := checkSnapshot(ctx, dest)
		return Summary{Path: dest, Schema: schema, Unrestorable: unrestorable}, err
	}

	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".skirl-backup-*")
	if err != nil {
		return Summary{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	snapshot := filepath.Join(tmp, server.DatabaseFile)
	if err := store.BackupDatabase(ctx, db, snapshot); err != nil {
		return Summary{}, err
	}
	schema, unrestorable, err := checkSnapshot(ctx, snapshot)
	if err != nil {
		return Summary{}, err
	}
	partial := filepath.Join(tmp, "archive.tar.gz")
	n, err := writeArchive(partial, snapshot, filepath.Join(dataDir, server.AttachmentsDir), Manifest{
		Format: 1, CreatedAt: time.Now().UTC().Format(time.RFC3339), Version: version, Schema: schema,
	})
	if err != nil {
		return Summary{}, err
	}
	if err := os.Rename(partial, dest); err != nil {
		return Summary{}, err
	}
	return Summary{Path: dest, Schema: schema, Archive: true, Attachments: n, Unrestorable: unrestorable}, nil
}

// checkSnapshot is the copy's schema version, and why restore would not
// take it, if it would not: a database whose schema is not what Skirl's
// migrations make (someone added an index, say) is backed up all the same,
// and the command says so, so it is not found out on the day of a restore.
func checkSnapshot(ctx context.Context, path string) (schema int, unrestorable string, err error) {
	schema, err = store.CheckBackup(ctx, path)
	var mismatch *store.SchemaMismatchError
	if !errors.As(err, &mismatch) {
		return schema, "", err
	}
	// Sound, all the same?
	if schema, err = store.InspectDatabase(ctx, path); err != nil {
		return 0, "", err
	}
	return schema, mismatch.Error(), nil
}

func writeArchive(dest, db, attachments string, m Manifest) (int, error) {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a path the user chose
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	add := func(name, src string, mode int64) error {
		in, err := os.Open(src) //nolint:gosec // G304: files of the data directory
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		info, err := in.Stat()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: info.Size(), ModTime: info.ModTime(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err = io.Copy(tw, in)
		return err
	}
	if err := add(server.DatabaseFile, db, 0o600); err != nil {
		return 0, err
	}
	var files []string
	err = filepath.WalkDir(attachments, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == attachments {
			return filepath.SkipDir
		}
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, p := range files {
		rel, err := filepath.Rel(attachments, p)
		if err != nil {
			return 0, err
		}
		if err := add(server.AttachmentsDir+"/"+filepath.ToSlash(rel), p, 0o600); err != nil {
			return 0, err
		}
	}
	m.Attachments = len(files)
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := tw.WriteHeader(&tar.Header{Name: manifestName, Mode: 0o600, Size: int64(len(b)), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
		return 0, err
	}
	if _, err := tw.Write(b); err != nil {
		return 0, err
	}
	if err := tw.Close(); err != nil {
		return 0, err
	}
	if err := gz.Close(); err != nil {
		return 0, err
	}
	return len(files), f.Close()
}

// ErrNotEmpty: the data directory holds data and --force was not given.
var ErrNotEmpty = errors.New("the data directory is not empty")

// Restore puts a backup into dataDir. It refuses while a server is using
// dataDir (and holds the server's lock while it works, so none can start),
// and refuses a data directory with data in it unless force. The backup is
// checked before anything of the data directory is touched: that it holds
// what Skirl's own backup holds and nothing else, its database exactly the
// schema the migrations make and sound, and not newer than this binary
// (restore_check.go, SEC1 DATA5).
// With force, the database is replaced, and so are the attachments when
// the backup has them; the pre-migration copies in backups/ are kept.
func Restore(ctx context.Context, src, dataDir string, force bool) (Summary, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return Summary{}, err
	}
	release, err := server.LockDataDir(dataDir)
	if err != nil {
		return Summary{}, fmt.Errorf("%w: stop the server before restoring", err)
	}
	defer func() { _ = release() }()
	if !force {
		if used, err := inUse(dataDir); err != nil {
			return Summary{}, err
		} else if used != "" {
			return Summary{}, fmt.Errorf("%s holds %s: %w; restore into an empty directory, or add --force to replace its database", dataDir, used, ErrNotEmpty)
		}
	}
	tmp, err := os.MkdirTemp(dataDir, ".restore-*")
	if err != nil {
		return Summary{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	kind, err := sniff(src)
	if err != nil {
		return Summary{}, err
	}
	sum := Summary{Path: src, Archive: kind == "archive"}
	db := filepath.Join(tmp, server.DatabaseFile)
	// Only what Skirl's own backup holds (restore_check.go, SEC1 DATA5).
	switch kind {
	case "sqlite":
		if sum.Schema, err = restoreDatabase(ctx, src, db); err != nil {
			return Summary{}, err
		}
	case "archive":
		res, err := extract(ctx, src, tmp)
		if err != nil {
			return Summary{}, err
		}
		sum.Schema, sum.Attachments, sum.LeftOut = res.schema, res.restored, res.left
	}

	// The old database goes, with its WAL: a stale WAL beside a new file
	// would be replayed into it.
	live := filepath.Join(dataDir, server.DatabaseFile)
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Remove(live + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Summary{}, err
		}
	}
	if err := os.Rename(db, live); err != nil {
		return Summary{}, err
	}
	if sum.Archive {
		att := filepath.Join(dataDir, server.AttachmentsDir)
		if err := os.RemoveAll(att); err != nil {
			return Summary{}, err
		}
		if _, err := os.Stat(filepath.Join(tmp, server.AttachmentsDir)); err == nil {
			if err := os.Rename(filepath.Join(tmp, server.AttachmentsDir), att); err != nil {
				return Summary{}, err
			}
		}
	}
	// What was restored is 0600 already; a directory that existed keeps
	// its mode otherwise (SEC2 DATA3). What cannot be changed, the server
	// says when it starts.
	server.MakePrivate(dataDir)
	return sum, nil
}

// inUse names what makes dataDir not empty: anything but the lock file and
// the pre-migration copies.
func inUse(dataDir string) (string, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		switch {
		case e.Name() == server.LockFile, e.Name() == server.BackupsDir, strings.HasPrefix(e.Name(), ".restore-"):
		default:
			return e.Name(), nil
		}
	}
	return "", nil
}

// sniff tells a database from an archive by their first bytes.
func sniff(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the backup the user named
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	switch {
	case bytes.HasPrefix(head[:n], []byte("SQLite format 3\x00")):
		return "sqlite", nil
	case n >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		return "archive", nil
	}
	return "", fmt.Errorf("%s is neither a Skirl database nor a skirl backup archive", path)
}

func copyFile(from, to string) error {
	in, err := os.Open(from) //nolint:gosec // G304: the backup the user named
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a temp file in the data dir
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
