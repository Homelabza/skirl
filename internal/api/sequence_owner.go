// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"strconv"
	"strings"

	"github.com/homelabza/skirl/internal/store"
)

// A sequence belongs to its sender (docs/specs/SEC2.md, AUTHZ2).
//
// The first to use a sequence id in a topic owns it: the person when
// signed in, with a password or with a token of theirs that may read and
// send on every topic they may (SEC3, B2: a tool that replaces its token
// still updates and clears what it sent); a token narrowed to a topic or
// to reading or sending only, itself; nobody in particular when sent
// without credentials (migration 0018). A message sent without a sequence
// id is a sequence of its own, its id. Who may act on a sequence:
//
//   - its owner; a person (signed in, with a password or a full-rights
//     token) also on the sequences of their own narrowed tokens, and on
//     those of their full-rights tokens from before 1.0.0-test.13;
//   - the topic's managers: admins, and the person who made the topic,
//     signed in or with their password (never with a token);
//   - on a sequence sent without credentials (a topic anyone may send to
//     keeps ntfy's behaviour): anyone who may send clears or deletes it,
//     and anyone sending without credentials adds to it. A token or person
//     who sends under its id gets a sequence of their own instead, so what
//     they send stays theirs and cannot be deleted by anyone;
//   - on a sequence stored before the upgrade, whose sender nobody
//     recorded: managers only.
//
// Anyone else who sends, clears or deletes under that sequence id gets a
// sequence of its own instead, as if the id were free: its message is
// stored and delivered, under an id made from the one it gave (the answer
// carries it), and its clear or delete answers as ntfy's does but takes
// nothing of the owner's. Nothing is refused, so nobody can stop another
// sender's alerts by using their sequence id first; and no ntfy client is
// sent an update, clear or delete under the owner's id, which it would act
// on (docs.ntfy.sh/publish/#updating-deleting-notifications). Only the
// app's own delete and cancel, which name one message, are refused (403
// 40371).
//
// Whoever acts first on an unused id, by a message or by a clear or a
// delete, owns it, in one statement (store.ClaimSequence): a delete sent at
// the moment someone else first sends under that id never takes it.

// asPerson reports whether c sends as its person: signed in, with a
// password, or with a token that may read and send on every topic its
// person may (auth.Identity.Unrestricted). A narrowed token is a sender of
// its own.
func asPerson(c caller) bool {
	return c.id.User != nil && c.id.Unrestricted()
}

// senderOf is who c sends as.
func senderOf(c caller) store.SequenceOwner {
	switch id := c.id; {
	case id.User == nil:
		return store.SequenceOwner{Kind: store.OwnerAnonymous}
	case !asPerson(c):
		return store.SequenceOwner{Kind: store.OwnerToken, UserID: id.Token.UserID, TokenID: id.Token.ID}
	default:
		return store.SequenceOwner{Kind: store.OwnerUser, UserID: id.User.ID}
	}
}

// sentBy reports whether o is c itself: the same narrowed token, or c's
// person (directly, through a full-rights token, or through one of their
// tokens' sequences). Anonymous senders are nobody in particular.
func sentBy(c caller, o store.SequenceOwner) bool {
	id := c.id
	if id.User == nil {
		return false
	}
	switch o.Kind {
	case store.OwnerToken:
		if !asPerson(c) {
			return id.Token.ID == o.TokenID
		}
		return id.User.ID == o.UserID
	case store.OwnerUser:
		return asPerson(c) && id.User.ID == o.UserID
	}
	return false
}

// managesSequences reports whether c may act on any sequence of t: an
// admin with full rights, or the person who runs t (its creator, until an
// admin took it from them) as themselves (not a token).
func managesSequences(c caller, t store.Topic) bool {
	id := c.id
	if id.Admin() {
		return true
	}
	return id.User != nil && id.Token == nil && t.RunBy != 0 && t.RunBy == id.User.ID
}

// mayAct reports whether c may clear or delete the sequence o owns in t
// (or cancel a scheduled message of it). c may send to t (checked before).
func mayAct(c caller, o store.SequenceOwner, t store.Topic) bool {
	return managesSequences(c, t) || o.Kind == store.OwnerAnonymous || sentBy(c, o)
}

// mayAdd reports whether a message c sends goes into the sequence o owns
// in t: as mayAct, except that on a sequence sent without credentials
// only another such message does.
func mayAdd(c caller, o store.SequenceOwner, t store.Topic) bool {
	return managesSequences(c, t) || sentBy(c, o) || o.Kind == store.OwnerAnonymous && c.id.User == nil
}

func senderKey(c caller) string {
	switch o := senderOf(c); o.Kind {
	case store.OwnerToken:
		return "t" + strconv.FormatInt(o.TokenID, 10)
	case store.OwnerUser:
		return "u" + strconv.FormatInt(o.UserID, 10)
	}
	return "a"
}

var sequenceTag = base32.StdEncoding.WithPadding(base32.NoPadding)

// separateSequence is c's own sequence for sid, which o owns: sid (cut to
// fit) and 12 characters that only the server can work out (o's salt), so
// nobody can take it before c uses it. The same for every message c sends
// under sid while o owns it.
func separateSequence(o store.SequenceOwner, c caller, sid string) string {
	sum := sha256.Sum256([]byte(o.Salt + "\x00" + senderKey(c) + "\x00" + sid))
	tag := strings.ToLower(sequenceTag.EncodeToString(sum[:]))[:12]
	const room = 64 - 1 - 12
	if len(sid) > room {
		sid = sid[:room]
	}
	return sid + "-" + tag
}

// pickSequence decides which sequence c's message or event under sid goes
// to: sid if may lets c in with its owner, else c's own separate one. With
// claim (something is stored until expires), a sequence with no owner
// becomes c's in the same statement, so two requests at the same moment
// agree on the owner, and the owner is kept at least that long; without,
// the owner is only looked up. ok is false when c's own one is taken too,
// which nobody can arrange (it cannot be guessed).
func (h *Handler) pickSequence(ctx context.Context, c caller, t store.Topic, sid string,
	may func(caller, store.SequenceOwner, store.Topic) bool, claim bool, expires, now int64) (string, bool, error) {
	owner := func(s string) (store.SequenceOwner, bool, error) {
		if claim {
			o, err := h.store.ClaimSequence(ctx, t.ID, s, senderOf(c), expires, now)
			return o, true, err
		}
		return h.store.SequenceOwner(ctx, t.ID, s, now)
	}
	o, ok, err := owner(sid)
	if err != nil || !ok || may(c, o, t) {
		return sid, err == nil, err
	}
	own := separateSequence(o, c, sid)
	o, ok, err = owner(own)
	if err != nil || !ok || may(c, o, t) {
		return own, err == nil, err
	}
	return "", false, nil
}

// sendSequence decides the sequence of a message c sends to t, and returns
// the sequence id it carries: the one it named, c's separate sequence, or
// "" (its own id: always new) when it named none or even c's own is taken.
// A stored message's sequence becomes c's if it has no owner.
func (h *Handler) sendSequence(ctx context.Context, c caller, t store.Topic, m *store.Message, stored bool, now int64) (string, error) {
	if m.SequenceID != "" {
		sid, ok, err := h.pickSequence(ctx, c, t, m.SequenceID, mayAdd, stored, m.Expires, now)
		if err != nil || ok {
			return sid, err
		}
	}
	if stored {
		if _, err := h.store.ClaimSequence(ctx, t.ID, m.ID, senderOf(c), m.Expires, now); err != nil {
			return "", err
		}
	}
	return "", nil
}

// eventSequence decides which sequence a clear or a delete by c under sid
// acts on: sid when c may act on it, else c's separate one. The event is
// stored until keep: an unused sid becomes c's, and the owner is kept that
// long, so it can send the sequence again after a delete and nobody else
// takes it meanwhile.
func (h *Handler) eventSequence(ctx context.Context, c caller, t store.Topic, sid string, now, keep int64) (string, error) {
	sid, ok, err := h.pickSequence(ctx, c, t, sid, mayAct, true, keep, now)
	if err == nil && !ok {
		err = errSequenceNotYours
	}
	return sid, err
}

// sequenceOwner is the owner of m's sequence; one with no owner row (which
// a stored message always has) counts as nobody's.
func (h *Handler) sequenceOwner(ctx context.Context, m *store.Message, now int64) (store.SequenceOwner, error) {
	o, ok, err := h.store.SequenceOwner(ctx, m.TopicID, m.Sequence(), now)
	if err == nil && !ok {
		o = store.SequenceOwner{Kind: store.OwnerUnknown}
	}
	return o, err
}
