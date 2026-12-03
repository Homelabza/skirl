// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// RC6: a device's receipt for a push Skirl sent it, and that is not
// confirmed yet, is never refused by the request limit: four devices behind
// one address confirm every message of a burst, at the incident's rate and
// at ten a second. Such a receipt takes nothing from the address either.
// Anything else sent to the receipt routes (made-up, malformed or repeated
// tokens) is limited as before.

func TestABurstsReceiptsAreAllConfirmed(t *testing.T) {
	for _, r := range []struct {
		name string
		run  burstRun
	}{
		{"9 a minute for 10 minutes", burstRun{every: time.Minute / 9, messages: 90, confirm: phonesAtOnce, limits: ratelimit.DefaultConfig(), tick: time.Minute / 9}},
		{"10 a second for 10 seconds", burstRun{every: 100 * time.Millisecond, messages: 100, confirm: phonesAtOnce, limits: ratelimit.DefaultConfig()}},
	} {
		t.Run(r.name, func(t *testing.T) {
			res := runBurst(t, r.run)
			want := r.run.messages * len(r.run.confirm)
			if ok, refused := res.push.status(http.StatusNoContent), res.push.status(http.StatusTooManyRequests); ok < want || refused != 0 { // a push retried under load is confirmed twice
				t.Fatalf("receipts: %d answered 204 and %d refused, want all %d answered", ok, refused, want)
			}
			// Every device says it is receiving, with nothing waiting.
			var list struct {
				Rows []struct {
					State   string `json:"state"`
					Waiting int    `json:"waiting"`
				} `json:"rows"`
			}
			rec := res.hs.api(http.MethodGet, "/api/v1/admin/devices", "", res.hs.adminSession())
			if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != 200 || len(list.Rows) != len(r.run.confirm) {
				t.Fatalf("devices: %d %s", rec.Code, rec.Body)
			}
			for i, d := range list.Rows {
				if d.State != "receiving" || d.Waiting != 0 {
					t.Fatalf("device %d: %s with %d waiting, want receiving with none", i, d.State, d.Waiting)
				}
			}
		})
	}
}

// What a receipt route still limits: everything but the first word on a
// delivery Skirl is waiting to hear about.
func TestMadeUpReceiptsAreStillLimited(t *testing.T) {
	cfg := ratelimit.DefaultConfig()
	hs := newHarness(t, withPush(newFakePush(t)), withLimits(cfg)) // the clock stands still: nothing comes back
	admin := hs.adminSession()                                     // the address's first request
	d, code := hs.register(admin, "https://fcm.googleapis.com/fcm/send/rc6-receipts")
	if code != 201 {
		t.Fatalf("device: %d", code)
	}
	device := strconv.Itoa(int(d["id"].(float64)))
	var owed []string
	for range 70 {
		_, tok := sentDelivery(t, hs, device)
		owed = append(owed, tok)
	}

	// Receipts for deliveries Skirl sent: none is refused and none is
	// counted, so the address keeps its whole allowance but the sign-in's.
	for i, tok := range owed[:65] {
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok, `{"build":""}`, nil); rec.Code != 204 {
			t.Fatalf("receipt %d of a delivery Skirl sent: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	// The first report of a failed step on such a delivery is not counted either.
	if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+owed[65]+"/failure", `{"step":"image","error":"TypeError"}`, nil); rec.Code != 204 {
		t.Fatalf("first report: %d", rec.Code)
	}
	// Made-up tokens and malformed ones take from the address as before:
	// 59 left (60 less the sign-in).
	for i := range 59 {
		path := "/api/v1/receipts/" + receiptToken(t)
		switch i % 4 {
		case 1:
			path = "/api/v1/receipts/not-a-token"
		case 2:
			path += "/failure"
		case 3:
			path = "/api/v1/receipts/" + owed[0] // a receipt sent again: its delivery is confirmed
		}
		if rec := hs.api(http.MethodPost, path, `{"step":"show","error":"TypeError"}`, nil); rec.Code != 204 {
			t.Fatalf("request %d (%s): %d, want 204 within the address's 60", i+1, path, rec.Code)
		}
	}
	for _, path := range []string{
		"/api/v1/receipts/" + receiptToken(t),
		"/api/v1/receipts/" + receiptToken(t) + "/failure",
		"/api/v1/receipts/AAAA",
		"/api/v1/receipts/" + owed[1],               // repeated
		"/api/v1/receipts/" + owed[65] + "/failure", // a second report on the same delivery
		"/api/v1/receipts/" + owed[66] + "/key",     // moving to a new push key: as before
	} {
		assertError(t, hs.api(http.MethodPost, path, `{"step":"badge","error":"TypeError"}`, nil), 429, 42901)
	}
	// One owed token sent many times at once past the limit is owed once:
	// the others wait for nobody's claim and are counted (SEC2, AUTH1).
	codes := make(chan int, 40)
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+owed[69], strings.NewReader(`{"build":""}`))
			rec := httptest.NewRecorder()
			hs.srv.ServeHTTP(rec, req)
			codes <- rec.Code
		})
	}
	wg.Wait()
	close(codes)
	got := map[int]int{}
	for c := range codes {
		got[c]++
	}
	if got[204] != 1 || got[429] != 39 {
		t.Fatalf("one owed token 40 times at once: %v, want one 204 and 39 refused", got)
	}
	// A delivery still waiting is confirmed even now, and takes nothing.
	for _, tok := range owed[66:69] {
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok, "", nil); rec.Code != 204 {
			t.Fatalf("a receipt Skirl waits for, with the address's allowance used up: %d", rec.Code)
		}
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/setup/state", "", nil), 429, 42901)
	var log struct {
		Rows []struct {
			Status string `json:"status"`
		} `json:"rows"`
	}
	rec := hs.api(http.MethodGet, "/api/v1/admin/deliveries?limit=100", "", admin)
	if err := json.Unmarshal(rec.Body.Bytes(), &log); err != nil || rec.Code != 200 {
		t.Fatalf("delivery log: %d %s", rec.Code, rec.Body)
	}
	received := 0
	for _, r := range log.Rows {
		if r.Status == "received" {
			received++
		}
	}
	if received != 69 {
		t.Fatalf("%d deliveries received, want 69 (all but the one that only reported a failure)", received)
	}
}
