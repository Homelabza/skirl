// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// Browsers as they register a device (docs/specs/T4.md, item 2).
const (
	uaChromeMac      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	uaFirefoxAndroid = "Mozilla/5.0 (Android 15; Mobile; rv:145.0) Gecko/145.0 Firefox/145.0"
	uaSafariMac      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
	uaIPhoneApp      = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148"
)

// registerAs registers a device from this browser and system.
func (hs *harness) registerAs(sess map[string]string, endpoint, platform, ua string) {
	hs.t.Helper()
	p, a := subKeys(hs.t)
	body := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q},"label":"x","platform":%q,"installed":false}`, endpoint, p, a, platform)
	h := map[string]string{"Origin": local, "User-Agent": ua}
	for k, v := range sess {
		h[k] = v
	}
	if rec := hs.api(http.MethodPost, local+"/api/v1/devices", body, h); rec.Code != http.StatusCreated {
		hs.t.Fatalf("register %s: %d %s", endpoint, rec.Code, rec.Body)
	}
}

// since is the paths pushed to after the first n, sorted.
func (f *fakePush) since(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.paths[n:])
	slices.Sort(out)
	return out
}

func (hs *harness) drainPush() {
	hs.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.h.push.Drain(ctx); err != nil {
		hs.t.Fatal(err)
	}
}

// A delete (from the app or ntfy's routes) and a clear send a withdrawal
// to the devices that were sent a version, where a push may show nothing:
// Chromium-based browsers and Firefox. Never to Safari, an iPhone or an
// unknown browser, where every push must show something, and never to a
// device that was not sent the message.
func TestDeleteAndClearWithdrawTheNotification(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	admin := hs.adminSession()
	hs.publish("seq", "makes the topic", nil)
	if rec := hs.api(http.MethodPut, "/api/v1/topics/seq/subscription", "", admin); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body)
	}
	for _, d := range []struct{ name, platform, ua string }{
		{"chrome-mac", "macOS", uaChromeMac},
		{"firefox-android", "Android", uaFirefoxAndroid},
		{"safari-mac", "macOS", uaSafariMac},
		{"iphone", "iOS", uaIPhoneApp},
		{"unknown", "Unknown", "curl/8.5.0"},
	} {
		hs.registerAs(admin, fake.URL+"/push/"+d.name, d.platform, d.ua)
	}
	hs.publish("seq", "v1", map[string]string{"SID": "job"})
	v2 := hs.publish("seq", "v2", map[string]string{"SID": "job"})
	hs.drainPush()
	// Registered after: never sent a version of job.
	hs.registerAs(admin, fake.URL+"/push/late-chrome", "macOS", uaChromeMac)
	before := fake.count()
	if rec := hs.api(http.MethodDelete, "/api/v1/messages/"+v2["id"].(string), "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	hs.drainPush()
	if got, want := fake.since(before), []string{"/push/chrome-mac", "/push/firefox-android"}; !slices.Equal(got, want) {
		t.Fatalf("a delete in the app withdrew from %v, want %v", got, want)
	}

	// ntfy's clear and delete, now that late-chrome was sent one too.
	hs.publish("seq", "nightly ran", map[string]string{"SID": "nightly"})
	hs.drainPush()
	before = fake.count()
	if rec := hs.do(http.MethodPut, "/seq/nightly/clear", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body)
	}
	hs.drainPush()
	want := []string{"/push/chrome-mac", "/push/firefox-android", "/push/late-chrome"}
	if got := fake.since(before); !slices.Equal(got, want) {
		t.Fatalf("a clear withdrew from %v, want %v", got, want)
	}
	before = fake.count()
	if rec := hs.do(http.MethodDelete, "/seq/nightly", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	hs.drainPush()
	if got := fake.since(before); !slices.Equal(got, want) {
		t.Fatalf("ntfy's delete withdrew from %v, want %v", got, want)
	}
	// A sequence nobody was sent: nothing to withdraw.
	before = fake.count()
	if rec := hs.do(http.MethodDelete, "/seq/never-sent", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	hs.drainPush()
	if got := fake.since(before); len(got) != 0 {
		t.Fatalf("an unknown sequence withdrew from %v", got)
	}
}

// The app asks which of the messages its notifications show are still
// there, and closes the others' (POST /api/v1/messages/existing).
func TestExistingMessages(t *testing.T) {
	hs := newHarness(t)
	ann, _ := hs.member("ann", auth.NewUser{})
	mine := hs.publish("ann-reads", "here", nil)["id"].(string)
	gone := hs.publish("ann-reads", "deleted", nil)["id"].(string)
	other := hs.publish("not-anns", "secret", nil)["id"].(string)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "ann-reads").ID, ann.ID, store.Grant{CanRead: true})
	if rec := hs.do(http.MethodDelete, "/ann-reads/"+gone, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d", rec.Code)
	}
	sess := hs.session("ann")
	body := fmt.Sprintf(`{"ids":[%q,%q,%q,%q,"not an id",%q]}`, other, gone, mine, "AAAAAAAAAAAA", mine)
	rec := hs.api(http.MethodPost, "/api/v1/messages/existing", body, sess)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != fmt.Sprintf(`{"ids":[%q]}`, mine) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/messages/existing", `{"ids":[]}`, sess); strings.TrimSpace(rec.Body.String()) != `{"ids":[]}` {
		t.Fatalf("none: %s", rec.Body)
	}
	many := `{"ids":["` + strings.Repeat(`AAAAAAAAAAAA","`, 100) + `AAAAAAAAAAAA"]}`
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages/existing", many, sess), 400, 40099)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages/existing", `{"id":"x"}`, sess), 400, 40024)
	_, tok := hs.member("bot", auth.NewUser{})
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages/existing", `{"ids":[]}`, bearer(tok)), 403, 40301)
}
