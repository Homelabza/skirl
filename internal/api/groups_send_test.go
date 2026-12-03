// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// Repeats at publish (RC7): who sent a message decides its group as much
// as what it says, and the sender sees nothing of it.

// groupOf is the seq of the group of message id as the store has it, 0
// for none.
func (hs *harness) groupOf(id string) int64 {
	hs.t.Helper()
	m, err := hs.store.MessageByID(context.Background(), hs.ws, id, testNow.Unix())
	if err != nil {
		hs.t.Fatalf("message %s: %v", id, err)
	}
	if m.Group == nil {
		return 0
	}
	return m.Group.Seq
}

// alert publishes the Wazuh title with text through the ntfy route.
func (hs *harness) alert(topic, text string, header map[string]string) string {
	hs.t.Helper()
	h := map[string]string{"X-Title": "Integrity checksum changed."}
	for k, v := range header {
		h[k] = v
	}
	id, _ := hs.publish(topic, text, h)["id"].(string)
	return id
}

func (hs *harness) narrowToken(u store.User, topic string) string {
	hs.t.Helper()
	tok, _, err := hs.h.auth.CreateToken(context.Background(), auth.NewToken{UserID: u.ID, Name: "wazuh", Topic: topic, Publish: true})
	if err != nil {
		hs.t.Fatal(err)
	}
	return tok
}

// The same subject from narrowed tokens of two people is two groups; from
// a person's session and their full-rights token, one; from two senders
// without credentials on a public topic, one (they are one sender, as
// for sequences).
func TestRepeatsAreTheSendersOwn(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	ann, annTok := hs.member("ann", auth.NewUser{})
	bob, _ := hs.member("bob", auth.NewUser{})
	hs.publish("wazuh", "made", nil)
	wazuh := mustTopic(t, hs, "wazuh")
	for _, u := range []store.User{ann, bob} {
		if err := hs.store.SetGrant(ctx, wazuh.ID, u.ID, store.Grant{CanRead: true, CanPublish: true}); err != nil {
			t.Fatal(err)
		}
	}

	a1 := hs.alert("wazuh", "File /etc/a", bearer(hs.narrowToken(ann, "wazuh")))
	b1 := hs.alert("wazuh", "File /etc/b", bearer(hs.narrowToken(bob, "wazuh")))
	if hs.groupOf(a1) == 0 || hs.groupOf(a1) == hs.groupOf(b1) {
		t.Fatalf("two people's tokens: groups %d and %d, want two", hs.groupOf(a1), hs.groupOf(b1))
	}

	// Ann herself: her session (the app's compose) and her full-rights
	// token are one sender.
	rec := hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"wazuh","title":"Integrity checksum changed.","message":"File /etc/c"}`,
		hs.session("ann"))
	if rec.Code != 200 {
		t.Fatalf("compose: %d %s", rec.Code, rec.Body)
	}
	c1, _ := decode(t, rec.Body.Bytes())["id"].(string)
	c2 := hs.alert("wazuh", "File /etc/d", bearer(annTok))
	if g := hs.groupOf(c1); g == 0 || g != hs.groupOf(c2) || g == hs.groupOf(a1) {
		t.Fatalf("ann's session and token: groups %d and %d (her narrowed token's %d)", g, hs.groupOf(c2), hs.groupOf(a1))
	}

	// Without credentials, on a public topic: one sender.
	hs.publish("open", "made", nil)
	hs.setVisibility("open", store.VisibilityPublic)
	o1 := hs.alert("open", "File /etc/e", noAuth)
	o2 := hs.alert("open", "File /etc/f", noAuth)
	if g := hs.groupOf(o1); g == 0 || g != hs.groupOf(o2) {
		t.Fatalf("anonymous: groups %d and %d, want one", g, hs.groupOf(o2))
	}
}

// A repeat is answered exactly as a first message is: the publish answer
// and every ntfy route carry no trace of the group, and each message has
// its own id.
func TestARepeatIsAnsweredAsAnyMessage(t *testing.T) {
	hs := newHarness(t)
	first := hs.publish("alerts", "File /etc/a", map[string]string{"X-Title": "Integrity checksum changed."})
	second := hs.publish("alerts", "File /etc/b", map[string]string{"X-Title": "Integrity checksum changed."})
	id1, _ := first["id"].(string)
	id2, _ := second["id"].(string)
	if id1 == "" || id1 == id2 || hs.groupOf(id1) == 0 || hs.groupOf(id1) != hs.groupOf(id2) {
		t.Fatalf("ids %q %q, groups %d %d", id1, id2, hs.groupOf(id1), hs.groupOf(id2))
	}
	keys := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(keys(first), keys(second)) || second["group"] != nil {
		t.Fatalf("publish answers: %v and %v", keys(first), keys(second))
	}
	rec := hs.do(http.MethodGet, "/alerts/json?poll=1", "", nil)
	polled := lines(t, rec.Body.String())
	if len(polled) != 2 || !slices.Equal(keys(polled[0]), keys(polled[1])) || polled[1]["group"] != nil {
		t.Fatalf("poll: %v", polled)
	}
}
