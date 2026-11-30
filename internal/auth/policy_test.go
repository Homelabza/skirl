// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"fmt"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// The truth table of docs/specs/M2.md section 5, row by row: admin, member,
// token, anonymous; columns read, publish, create by publishing.

const topicT = 7

var (
	admin      = Actor{UserID: 1, Admin: true}
	member     = Actor{UserID: 2, CanCreateTopics: true}
	noCreate   = Actor{UserID: 3}
	anonymous  = Actor{}
	withToken  = func(a Actor, s Scope) Actor { a.Token = &s; return a }
	rw         = Scope{Read: true, Publish: true}
	readOnly   = Scope{Read: true}
	publishTo  = Scope{TopicID: topicT, Publish: true}
	readFromT  = Scope{TopicID: topicT, Read: true}
	everything = []string{store.VisibilityPrivate, store.VisibilityPublicRead, store.VisibilityPublicWrite, store.VisibilityPublic}
)

func facts(vis string, g store.Grant) TopicFacts {
	return TopicFacts{Exists: true, ID: topicT, Visibility: vis, Grant: g}
}

var (
	noGrant   = store.Grant{}
	readGrant = store.Grant{CanRead: true}
	pubGrant  = store.Grant{CanPublish: true}
	bothGrant = store.Grant{CanRead: true, CanPublish: true}
	missing   = TopicFacts{}
)

func TestPolicyAdmin(t *testing.T) {
	for _, vis := range everything {
		for _, op := range []Op{Read, Publish} {
			if !admin.May(op, facts(vis, noGrant)) {
				t.Errorf("admin %v on %s: refused", op, vis)
			}
		}
	}
	if !admin.May(Read, missing) {
		t.Error("admin cannot wait for a topic that does not exist yet")
	}
	if admin.May(Publish, missing) {
		t.Error("publishing to a missing topic must go through MayCreate")
	}
	if !admin.MayCreate() {
		t.Error("admin may not create")
	}
	if !(Actor{UserID: 1, Admin: true, CanCreateTopics: false}).MayCreate() {
		t.Error("admins create topics whatever can_create_topics says")
	}
}

func TestPolicyMember(t *testing.T) {
	cases := []struct {
		vis   string
		grant store.Grant
		read  bool
		pub   bool
	}{
		{store.VisibilityPrivate, noGrant, false, false},
		{store.VisibilityPrivate, readGrant, true, false},
		{store.VisibilityPrivate, pubGrant, false, true},
		{store.VisibilityPrivate, bothGrant, true, true},
		{store.VisibilityPublicRead, noGrant, true, false},
		{store.VisibilityPublicRead, pubGrant, true, true},
		{store.VisibilityPublicWrite, noGrant, false, true},
		{store.VisibilityPublicWrite, readGrant, true, true},
		{store.VisibilityPublic, noGrant, true, true},
	}
	for _, c := range cases {
		f := facts(c.vis, c.grant)
		if got := member.May(Read, f); got != c.read {
			t.Errorf("member read %s %+v = %v", c.vis, c.grant, got)
		}
		if got := member.May(Publish, f); got != c.pub {
			t.Errorf("member publish %s %+v = %v", c.vis, c.grant, got)
		}
	}
	if member.May(Read, missing) || member.May(Publish, missing) {
		t.Error("member may use a topic that does not exist")
	}
	if !member.MayCreate() || noCreate.MayCreate() {
		t.Error("creation must follow can_create_topics")
	}
}

func TestPolicyAnonymous(t *testing.T) {
	want := map[string][2]bool{ // read, publish
		store.VisibilityPrivate:     {false, false},
		store.VisibilityPublicRead:  {true, false},
		store.VisibilityPublicWrite: {false, true},
		store.VisibilityPublic:      {true, true},
	}
	for vis, w := range want {
		// A grant row for user 0 cannot exist, but even if it did it must not count.
		f := facts(vis, bothGrant)
		if anonymous.May(Read, f) != w[0] || anonymous.May(Publish, f) != w[1] {
			t.Errorf("anonymous on %s: read %v publish %v, want %v", vis, anonymous.May(Read, f), anonymous.May(Publish, f), w)
		}
	}
	if anonymous.May(Read, missing) || anonymous.MayCreate() {
		t.Error("anonymous may never use a missing topic or create one")
	}
}

func TestPolicyTokens(t *testing.T) {
	cases := []struct {
		name   string
		actor  Actor
		f      TopicFacts
		read   bool
		pub    bool
		create bool
	}{
		{"admin unscoped rw", withToken(admin, rw), facts(store.VisibilityPrivate, noGrant), true, true, true},
		{"admin read-only", withToken(admin, readOnly), facts(store.VisibilityPrivate, noGrant), true, false, false},
		{"admin publish to T, on T", withToken(admin, publishTo), facts(store.VisibilityPrivate, noGrant), false, true, false},
		{"admin publish to T, on another", withToken(admin, publishTo), TopicFacts{Exists: true, ID: 8, Visibility: store.VisibilityPublic}, false, false, false},
		{"admin read T, missing topic", withToken(admin, readFromT), missing, false, false, false},
		{"admin unscoped, missing topic", withToken(admin, rw), missing, true, false, true},
		{"member rw, granted read", withToken(member, rw), facts(store.VisibilityPrivate, readGrant), true, false, true},
		{"member rw, no grant", withToken(member, rw), facts(store.VisibilityPrivate, noGrant), false, false, true},
		{"member read T, granted both", withToken(member, readFromT), facts(store.VisibilityPrivate, bothGrant), true, false, false},
		{"member publish T, granted read only", withToken(member, publishTo), facts(store.VisibilityPrivate, readGrant), false, false, false},
		{"member read-only on public", withToken(member, readOnly), facts(store.VisibilityPublic, noGrant), true, false, false},
		{"member without creation, rw token", withToken(noCreate, rw), facts(store.VisibilityPrivate, bothGrant), true, true, false},
	}
	for _, c := range cases {
		if got := c.actor.May(Read, c.f); got != c.read {
			t.Errorf("%s: read = %v", c.name, got)
		}
		if got := c.actor.May(Publish, c.f); got != c.pub {
			t.Errorf("%s: publish = %v", c.name, got)
		}
		if got := c.actor.MayCreate(); got != c.create {
			t.Errorf("%s: create = %v", c.name, got)
		}
	}
}

// A token never does more than its owner: for every owner, scope, topic
// and grant, token rights are a subset of the owner's.
func TestTokenNeverExceedsOwner(t *testing.T) {
	owners := []Actor{admin, member, noCreate}
	scopes := []Scope{rw, readOnly, {Publish: true}, publishTo, readFromT, {TopicID: topicT, Read: true, Publish: true}, {TopicID: 9, Read: true, Publish: true}}
	grants := []store.Grant{noGrant, readGrant, pubGrant, bothGrant}
	for _, o := range owners {
		for _, s := range scopes {
			tok := withToken(o, s)
			if tok.MayCreate() && !o.MayCreate() {
				t.Errorf("token %+v of %+v creates topics", s, o)
			}
			for _, vis := range everything {
				for _, g := range grants {
					for _, f := range []TopicFacts{facts(vis, g), missing} {
						for _, op := range []Op{Read, Publish} {
							if tok.May(op, f) && !o.May(op, f) {
								t.Errorf("%s: token %+v exceeds owner %+v on %+v", fmt.Sprint(op), s, o, f)
							}
						}
					}
				}
			}
		}
	}
}
