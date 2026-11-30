// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"fmt"

	"modernc.org/sqlite"
)

// A stored file has two names (SEC2, DATA4). Its link is 160 random bits,
// the part of /file/<link>.<ext> that is the whole of the right to download
// it, and the name of the file in the attachments directory. Its key is
// FileKey(link): all the database holds, in attachments.id and in its
// message's attachment. Whoever has only the database (a backup made
// without --with-attachments, a copy of skirl.db) cannot turn a key back
// into a link, as a token's hash cannot be turned into the token. The
// server finds a key's link among the names of the files it has
// (attach.Service.Link); a file it does not have has no link to give.

// FileKey is what the database holds for the file whose link is link: the
// hex SHA-256 of it, 64 characters, so never a link itself.
func FileKey(link string) string {
	sum := sha256.Sum256([]byte(link))
	return hex.EncodeToString(sum[:])
}

// FileKeyLen is the length of a FileKey.
const FileKeyLen = 2 * sha256.Size

// skirl_file_key(link) is FileKey in SQL, for migration 0023, which keys
// the files stored before it. Registered for every connection this
// package's driver opens.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("skirl_file_key", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case nil:
			return nil, nil
		case string:
			return FileKey(v), nil
		case []byte:
			return FileKey(string(v)), nil
		default:
			return nil, fmt.Errorf("skirl_file_key: %T is not text", v)
		}
	})
}

// Attachment is what a message carries about its file (docs/specs/M6b.md,
// section 1): a file Skirl stores (FileID set) or a link to one elsewhere
// (URL set, nothing else known).
type Attachment struct {
	Name    string `json:"name"`
	Type    string `json:"type,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Expires int64  `json:"expires,omitempty"`
	// URL is the link of an attachment elsewhere (X-Attach).
	URL string `json:"url,omitempty"`
	// FileID is a file Skirl stores: its key (FileKey), as the database
	// holds it.
	FileID string `json:"file,omitempty"`
	Ext    string `json:"ext,omitempty"`
	// Link is the file's link, never stored: the store fills it in when it
	// reads a message whose file the server has (SQLite.SetFileLinks), and
	// the publish that made the file knows it. "" otherwise.
	Link string `json:"-"`
}

// Path is where a stored file is served: /file/<Link>.<Ext>. Without a
// link (the file is not on this server any more) it is a path of the same
// shape that answers 404, as the file's own would.
func (a *Attachment) Path() string {
	link := a.Link
	if link == "" {
		link = a.FileID // a key: no file answers to it
	}
	return "/file/" + link + "." + a.Ext
}

// File is a stored file's row. Its ID is the file's key (FileKey).
type File struct {
	ID          string
	WorkspaceID int64
	MessageID   string
	Cached      bool
	Owner       string
	UserID      int64
	Name        string
	Type        string
	Size        int64
	Expires     int64
	CreatedAt   int64
	// TopicID is the topic its message was sent to, kept by InsertFile
	// (SEC3, AUTHZ7); not read back.
	TopicID int64
}

// AttachmentStore keeps the rows of stored files.
type AttachmentStore interface {
	InsertFile(ctx context.Context, f File) error
	// FileByID returns a file that may be served now: not expired, and its
	// message still there (or sent with Cache: no). ErrNotFound otherwise.
	FileByID(ctx context.Context, workspaceID int64, id string, now int64) (File, error)
	// FileTopic is the topic of the file whose key is id: the one it was
	// sent to (File.TopicID), else its stored message's. ErrNotFound when
	// neither is known (a file of a message never stored, from before
	// 1.0.0-test.13).
	FileTopic(ctx context.Context, workspaceID int64, id string) (Topic, error)
	// FileUsage is the size of a visitor's unexpired files, and the server's.
	FileUsage(ctx context.Context, workspaceID int64, owner string, now int64) (visitor, total int64, err error)
	// DeadFiles lists files that have expired, or whose stored message is
	// gone (an hour after upload, so a publish in progress is not one).
	DeadFiles(ctx context.Context, now int64) ([]File, error)
	DeleteFiles(ctx context.Context, ids []string) error
	// FileIDs lists every stored file's id, for the sweep of the directory.
	FileIDs(ctx context.Context) (map[string]bool, error)
}
