// SPDX-License-Identifier: AGPL-3.0-only

package auth

import "github.com/homelabza/skirl/internal/store"

// Op is what a caller wants to do with a topic.
type Op int

const (
	Read    Op = iota + 1 // subscribe
	Publish               // publish
)

// Actor is the caller, reduced to what access decisions need.
type Actor struct {
	UserID          int64 // 0: anonymous
	Admin           bool
	CanCreateTopics bool
	// Token is set when an access token authenticated the request; it
	// narrows the owner's rights and never widens them.
	Token *Scope
}

// Scope is what a token allows on top of its owner's rights.
type Scope struct {
	TopicID int64 // 0: any topic the owner can use
	Read    bool
	Publish bool
}

func (s *Scope) allows(op Op, topicID int64) bool {
	if s.TopicID != 0 && s.TopicID != topicID {
		return false
	}
	if op == Read {
		return s.Read
	}
	return s.Publish
}

// TopicFacts is what a decision needs to know about one topic.
type TopicFacts struct {
	Exists     bool
	ID         int64
	Visibility string
	Grant      store.Grant // the caller's topic_access row
}

// PublicAllows reports whether a topic's visibility lets anyone, signed in
// or not, do op.
func PublicAllows(visibility string, op Op) bool {
	switch visibility {
	case store.VisibilityPublic:
		return true
	case store.VisibilityPublicRead:
		return op == Read
	case store.VisibilityPublicWrite:
		return op == Publish
	}
	return false
}

// May decides one operation on one topic (docs/specs/M2.md, section 5).
//
//   - Admins may do anything, and may subscribe to a topic that does not
//     exist yet (it starts receiving once someone creates it).
//   - Members may use topics they hold a grant on, plus public ones.
//   - Anonymous callers may use public topics only.
//   - A token's rights are its owner's, narrowed by its scope.
//
// Publishing to a topic that does not exist is a creation; see MayCreate.
func (a Actor) May(op Op, t TopicFacts) bool {
	if a.Token != nil && !a.Token.allows(op, t.ID) {
		return false
	}
	if !t.Exists {
		return op == Read && a.Admin
	}
	if a.Admin || PublicAllows(t.Visibility, op) {
		return true
	}
	if a.UserID == 0 {
		return false
	}
	if op == Read {
		return t.Grant.CanRead
	}
	return t.Grant.CanPublish
}

// MayCreate decides whether publishing to a topic that does not exist may
// create it: admins, members allowed to create topics, and tokens of either
// that are unscoped and may publish. Anonymous callers never can.
func (a Actor) MayCreate() bool {
	if a.UserID == 0 {
		return false
	}
	if a.Token != nil && (a.Token.TopicID != 0 || !a.Token.Publish) {
		return false
	}
	return a.Admin || a.CanCreateTopics
}
