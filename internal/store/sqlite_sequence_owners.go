// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

// Who a sequence belongs to (SEC2, AUTHZ2; migration 0018). The API layer
// decides who may act on it (internal/api/sequence_owner.go); the store
// keeps the owner while anything of the sequence may be stored.

// Kinds of sequence owner.
const (
	OwnerToken     = "token"     // sent with a token: TokenID, and UserID its person
	OwnerUser      = "user"      // sent by a person signed in or with a password: UserID
	OwnerAnonymous = "anonymous" // sent with no credentials: anyone who may send shares it
	OwnerUnknown   = "unknown"   // stored before 1.0.0-test.12: nobody recorded who
)

// SequenceOwner is who sent the first message of a sequence.
type SequenceOwner struct {
	Kind    string
	UserID  int64
	TokenID int64
	// Salt makes the ids of other senders' separate sequences unguessable.
	Salt string
}

// SequenceStore keeps sequence owners (sqlite_sequence_owners.go).
type SequenceStore interface {
	// ClaimSequence makes o the owner of the sequence unless it has a live
	// one (expires after now), and returns the owner it has. Either way the
	// row lasts until at least expires: a row of the sequence, or of the
	// caller's own beside it, is stored until then (keeping an owner longer
	// only ever protects it).
	ClaimSequence(ctx context.Context, topicID int64, sequence string, o SequenceOwner, expires, now int64) (SequenceOwner, error)
	// SequenceOwner returns the live owner of a sequence; false if it has
	// none (never used, or everything of it expired).
	SequenceOwner(ctx context.Context, topicID int64, sequence string, now int64) (SequenceOwner, bool, error)
}

func newSalt() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return hex.EncodeToString(b)
}

// ClaimSequence implements SequenceStore, in one statement, so two first
// senders at the same moment get the same owner. An owner row that expired
// is replaced, as if it were not there.
func (s *SQLite) ClaimSequence(ctx context.Context, topicID int64, sequence string, o SequenceOwner, expires, now int64) (SequenceOwner, error) {
	var got SequenceOwner
	err := s.writer.QueryRowContext(ctx, `
		INSERT INTO sequence_owners (topic_id, sequence_id, kind, user_id, token_id, salt, expires)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (topic_id, sequence_id) DO UPDATE SET
			kind     = iif(sequence_owners.expires <= $8, excluded.kind, sequence_owners.kind),
			user_id  = iif(sequence_owners.expires <= $8, excluded.user_id, sequence_owners.user_id),
			token_id = iif(sequence_owners.expires <= $8, excluded.token_id, sequence_owners.token_id),
			salt     = iif(sequence_owners.expires <= $8, excluded.salt, sequence_owners.salt),
			expires  = iif(sequence_owners.expires <= $8, excluded.expires, max(sequence_owners.expires, excluded.expires))
		RETURNING kind, user_id, token_id, salt`,
		topicID, sequence, o.Kind, o.UserID, o.TokenID, newSalt(), expires, now).Scan(&got.Kind, &got.UserID, &got.TokenID, &got.Salt)
	return got, err
}

// SequenceOwner implements SequenceStore.
func (s *SQLite) SequenceOwner(ctx context.Context, topicID int64, sequence string, now int64) (SequenceOwner, bool, error) {
	var o SequenceOwner
	err := s.reader.QueryRowContext(ctx, `SELECT kind, user_id, token_id, salt FROM sequence_owners
		WHERE topic_id = $1 AND sequence_id = $2 AND expires > $3`, topicID, sequence, now).Scan(&o.Kind, &o.UserID, &o.TokenID, &o.Salt)
	if errors.Is(err, sql.ErrNoRows) {
		return SequenceOwner{}, false, nil
	}
	return o, err == nil, err
}

// moveSequences hands the sequences of token from to token to: a rotated
// token is the same sender (RotateToken).
func moveSequences(ctx context.Context, q queryer, from, to int64) error {
	_, err := q.ExecContext(ctx, `UPDATE sequence_owners SET token_id = $2 WHERE token_id = $1 AND kind = 'token'`, from, to)
	return err
}
