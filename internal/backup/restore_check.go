// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// What restore takes from a backup (SEC1 DATA5): what Skirl's own backup
// holds, and nothing else. A backup is the database (store.CheckBackup: its
// schema exactly what the migrations make, and sound), or an archive that
// writeArchive made:
//   - skirl.db first, once, no larger than the space left on the data
//     directory's disk, and checked before anything else is written;
//   - then regular files directly in attachments/: a file the database
//     records, of the size it records, is restored; one it does not record
//     (a file uploaded after the database was copied, or an upload still
//     being written, .upload-…) is left out, as the server would remove
//     it, and may be no larger than a file may be;
//   - skirl-backup.json last, at most 64 KB, what Skirl writes and saying
//     what the archive holds;
//   - nothing after it: no other entry, no directory, link or device, and
//     no data after the archive's end.
//
// So a crafted archive cannot fill the disk from a small file (a gzip
// bomb): every entry's size is known before it is written, and none is
// larger than what the database or the disk allows.

const (
	maxManifestBytes = 64 << 10
	// spareBytes is what restoring leaves free on the disk, at the least.
	spareBytes = 64 << 20
	// maxTrailingZeros is the padding a tar writer may add after the end.
	maxTrailingZeros = 16 << 10
)

// ErrNotABackup: the file holds something Skirl's own backup would not.
var ErrNotABackup = errors.New("not a backup skirl made")

func refuse(src, format string, a ...any) error {
	return fmt.Errorf("%s: refusing it, %w: %s", src, ErrNotABackup, fmt.Sprintf(format, a...))
}

// fits fails when n more bytes would leave less than spareBytes free on
// dir's disk (when that can be known).
func fits(dir string, n int64, what string) error {
	free, ok := freeSpace(dir)
	if !ok || n < 0 {
		return nil
	}
	if uint64(n)+spareBytes > free {
		return fmt.Errorf("not restoring: %s is %s, and only %s is free on the data directory's disk (restore keeps %s free)",
			what, size(uint64(n)), size(free), size(spareBytes))
	}
	return nil
}

func size(n uint64) string {
	switch {
	case n >= 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	}
	return strconv.FormatUint(n, 10) + " bytes"
}

// restoreDatabase checks a database-only backup and copies it to db.
func restoreDatabase(ctx context.Context, src, db string) (int, error) {
	info, err := os.Stat(src)
	if err != nil {
		return 0, err
	}
	if err := fits(filepath.Dir(db), info.Size(), "the database"); err != nil {
		return 0, err
	}
	if err := copyFile(src, db); err != nil {
		return 0, err
	}
	return checkDatabase(ctx, db)
}

func checkDatabase(ctx context.Context, db string) (int, error) {
	schema, err := store.CheckBackup(ctx, db)
	if err != nil {
		return schema, fmt.Errorf("not restoring: %w", err)
	}
	return schema, nil
}

// archiveResult is what extract found.
type archiveResult struct {
	schema   int
	restored int // attachment files written
	left     int // attachment entries left out: not in the database
}

// extract unpacks an archive into dir as the rules above say.
func extract(ctx context.Context, src, dir string) (archiveResult, error) {
	var res archiveResult
	f, err := os.Open(src) //nolint:gosec // G304: the backup the user named
	if err != nil {
		return res, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return res, fmt.Errorf("%s: %w", src, err)
	}
	tr := tar.NewReader(gz)
	next := func() (*tar.Header, error) {
		h, err := tr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, err
			}
			return nil, fmt.Errorf("%s: %w", src, err)
		}
		name := h.Name
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
		if !fs.ValidPath(name) || clean != name || strings.Contains(name, "\\") {
			return nil, fmt.Errorf("%s: refusing the entry %q: not a plain relative path", src, name)
		}
		if h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("%s: refusing the entry %q: only regular files are restored", src, name)
		}
		return h, nil
	}

	// The database, first.
	h, err := next()
	if errors.Is(err, io.EOF) {
		return res, fmt.Errorf("%s has no %s", src, server.DatabaseFile)
	}
	if err != nil {
		return res, err
	}
	if h.Name != server.DatabaseFile {
		return res, refuse(src, "its first entry is %q, not %s", h.Name, server.DatabaseFile)
	}
	if err := fits(dir, h.Size, "the backup's database"); err != nil {
		return res, err
	}
	db := filepath.Join(dir, server.DatabaseFile)
	if err := writeEntry(tr, db); err != nil {
		return res, err
	}
	if res.schema, err = checkDatabase(ctx, db); err != nil {
		return res, err
	}
	files, limit, err := recordedFiles(ctx, db)
	if err != nil {
		return res, err
	}

	// The files, then the manifest, then the end.
	entries := 0
	for {
		h, err := next()
		if errors.Is(err, io.EOF) {
			return res, refuse(src, "it has no %s", manifestName)
		}
		if err != nil {
			return res, err
		}
		switch {
		case h.Name == server.DatabaseFile:
			return res, refuse(src, "it holds %s twice", server.DatabaseFile)
		case h.Name == manifestName:
			if err := checkManifest(src, tr, h, res.schema, entries); err != nil {
				return res, err
			}
			return res, checkEnd(src, tr, gz)
		case strings.HasPrefix(h.Name, server.AttachmentsDir+"/"):
			entries++
			restored, err := attachment(src, tr, h, dir, files, limit)
			if err != nil {
				return res, err
			}
			if restored {
				res.restored++
			} else {
				res.left++
			}
		default:
			return res, refuse(src, "the entry %q is not part of a skirl backup", h.Name)
		}
	}
}

// recordedFiles is the size of every file the database records, by its
// key (and, in a database from before 1.0.0-test.12, by its link), and
// the largest a file may be there.
func recordedFiles(ctx context.Context, path string) (map[string]int64, int64, error) {
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)")
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = db.Close() }()
	files := map[string]int64{}
	limit := settings.DefaultMessages().FileSizeLimit
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'attachments'`).Scan(&tables); err != nil {
		return nil, 0, err
	}
	if tables == 0 {
		return files, limit, nil // a database from before files
	}
	rows, err := db.QueryContext(ctx, `SELECT id, size FROM attachments WHERE cached = 1`)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		files[id] = n
	}
	if err := rows.Close(); err != nil {
		return nil, 0, err
	}
	var v string
	err = db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = $1 ORDER BY workspace_id LIMIT 1`, settings.KeyFileSizeLimit).Scan(&v)
	switch {
	case err == nil:
		if n, perr := strconv.ParseInt(v, 10, 64); perr == nil && n > 0 {
			limit = n
		}
	case !errors.Is(err, sql.ErrNoRows):
		return nil, 0, err
	}
	return files, limit, nil
}

// attachment restores one attachments/ entry, or leaves it out (false).
func attachment(src string, tr *tar.Reader, h *tar.Header, dir string, files map[string]int64, limit int64) (bool, error) {
	name := strings.TrimPrefix(h.Name, server.AttachmentsDir+"/")
	recorded, known := files[store.FileKey(name)]
	if !known {
		recorded, known = files[name] // a database from before 1.0.0-test.12 holds the link
	}
	switch {
	case strings.Contains(name, "/") || name == "":
		return false, refuse(src, "the entry %q is not a file Skirl keeps (attachments are not in folders)", h.Name)
	case attach.ValidID(name) && known:
		if h.Size != recorded {
			return false, refuse(src, "the file %q is %d bytes, but the database says %d", h.Name, h.Size, recorded)
		}
		if err := fits(dir, h.Size, "a file"); err != nil {
			return false, err
		}
		return true, writeEntry(tr, filepath.Join(dir, server.AttachmentsDir, name))
	case attach.ValidID(name), strings.HasPrefix(name, ".upload-"):
		// Not in the database: uploaded after it was copied, or still being
		// written. The server would remove it; it is left out.
		if h.Size > limit {
			return false, refuse(src, "the file %q is %d bytes, more than a file may be (%d)", h.Name, h.Size, limit)
		}
		return false, nil
	}
	return false, refuse(src, "the entry %q is not a file Skirl keeps", h.Name)
}

func writeEntry(tr *tar.Reader, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: checked to stay inside the restore's folder
	if err != nil {
		return err
	}
	_, err = io.Copy(out, tr) // the entry's size was checked against the disk and the database
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// checkManifest reads skirl-backup.json: what writeArchive writes, about
// this archive.
func checkManifest(src string, tr *tar.Reader, h *tar.Header, schema, entries int) error {
	if h.Size > maxManifestBytes {
		return refuse(src, "%s is %d bytes", manifestName, h.Size)
	}
	raw, err := io.ReadAll(tr)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return refuse(src, "%s: %v", manifestName, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return refuse(src, "%s holds more than its object", manifestName)
	}
	if _, err := time.Parse(time.RFC3339, m.CreatedAt); err != nil || m.Format != 1 || m.Version == "" {
		return refuse(src, "%s is not one skirl wrote", manifestName)
	}
	if m.Schema != schema || m.Attachments != entries {
		return refuse(src, "%s says schema %d and %d files, but it holds schema %d and %d files", manifestName, m.Schema, m.Attachments, schema, entries)
	}
	return nil
}

// checkEnd fails when anything follows the manifest: another entry, or
// data after the archive's end (beyond a tar writer's zero padding).
func checkEnd(src string, tr *tar.Reader, gz *gzip.Reader) error {
	if h, err := tr.Next(); !errors.Is(err, io.EOF) {
		if err != nil {
			return fmt.Errorf("%s: %w", src, err)
		}
		return refuse(src, "the entry %q follows %s", h.Name, manifestName)
	}
	rest, err := io.ReadAll(io.LimitReader(gz, maxTrailingZeros+1))
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	if len(rest) > maxTrailingZeros || bytes.ContainsFunc(rest, func(r rune) bool { return r != 0 }) {
		return refuse(src, "it holds data after the archive's end")
	}
	return nil
}
