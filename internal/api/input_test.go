// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
)

// INPUT1 (low; fixed for free by SEC2's INPUT3 search change). Attacker 3,
// any member with a session: a search containing a NUL byte
// (GET /api/v1/messages?q=a%00b) reached SQLite's FTS5 query parser as the
// inside of a quoted phrase; FTS5 stops reading the string at the NUL
// ("unterminated string"), so the store returned an SQL error, the API
// answered 500 and logged it at error level with SQLite's message. Passing
// means the search answers 200 (no match) or 400, and logs no error.
func TestSEC1_INPUT1_SearchWithNULIs500(t *testing.T) {
	var logged bytes.Buffer
	hs := newHarness(t, withLog(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn}))))
	hs.member("ann", auth.NewUser{})
	sess := hs.session("ann")
	if rec := hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"anns","message":"disk full"}`, sess); rec.Code != http.StatusOK {
		t.Fatalf("compose: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{"a%00b", "disk%00", "%00x"} {
		rec := hs.api(http.MethodGet, "/api/v1/messages?q="+q, "", sess)
		if rec.Code >= 500 {
			t.Errorf("GET /api/v1/messages?q=%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	if strings.Contains(logged.String(), "unterminated string") || strings.Contains(logged.String(), "level=ERROR") {
		t.Errorf("the SQLite error reached the log: %s", strings.TrimSpace(logged.String()))
	}
}

// INPUT3: a search that reaches its bounds says so (cut_short) and gives a
// cursor that goes on where it stopped; one that does not, does not.
func TestSearchCutShortIsSaid(t *testing.T) {
	old := searchRows
	searchRows = 3
	t.Cleanup(func() { searchRows = old })
	hs := newHarness(t)
	hs.member("ann", auth.NewUser{})
	sess := hs.session("ann")
	for range 7 {
		if rec := hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"anns","message":"deploy done"}`, sess); rec.Code != http.StatusOK {
			t.Fatalf("compose: %d %s", rec.Code, rec.Body)
		}
	}
	type page struct {
		Messages []map[string]any `json:"messages"`
		Next     string           `json:"next"`
		CutShort bool             `json:"cut_short"`
	}
	get := func(path string) page {
		rec := hs.api(http.MethodGet, path, "", sess)
		var p page
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return p
	}
	seen := 0
	path := "/api/v1/messages?q=deploy"
	for i := 0; ; i++ {
		p := get(path)
		seen += len(p.Messages)
		if !p.CutShort {
			if p.Next != "" {
				t.Errorf("a last page with a next cursor: %+v", p)
			}
			break
		}
		if p.Next == "" || i > 5 {
			t.Fatalf("cut short without a way on: %+v", p)
		}
		path = "/api/v1/messages?q=deploy&before=" + p.Next
	}
	if seen != 7 {
		t.Errorf("paging a cut-short search found %d of 7", seen)
	}
	// Listing without a search is never cut short, and says nothing of it.
	rec := hs.api(http.MethodGet, "/api/v1/messages", "", sess)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "cut_short") {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
}

// INPUT3: one search at a time per person, and searchSlots at once on the
// server; a search that cannot get its turn in searchWait is refused with
// 42991, and a search that ends gives its turn back.
func TestSearchesWaitTheirTurn(t *testing.T) {
	old := searchWait
	searchWait = 50 * time.Millisecond
	t.Cleanup(func() { searchWait = old })
	g := newSearchGate(2)
	ctx := context.Background()
	leaveAnn, err := g.enter(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.enter(ctx, 1); !isAPIError(err, 42991) {
		t.Errorf("ann's second search at once: %v, want 42991", err)
	}
	leaveBob, err := g.enter(ctx, 2)
	if err != nil {
		t.Fatalf("bob's search beside ann's: %v", err)
	}
	if _, err := g.enter(ctx, 3); !isAPIError(err, 42991) {
		t.Errorf("a third search while both slots are taken: %v, want 42991", err)
	}
	// A search that waits gets the turn as soon as it is free.
	got := make(chan error, 1)
	searchWait = 2 * time.Second
	go func() {
		leave, err := g.enter(ctx, 1)
		if err == nil {
			leave()
		}
		got <- err
	}()
	time.Sleep(20 * time.Millisecond)
	leaveAnn()
	if err := <-got; err != nil {
		t.Errorf("ann's next search after the first ended: %v", err)
	}
	// A caller that has gone, or goes while it waits, leaves nothing held.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := g.enter(cancelled, 3); err == nil {
		t.Error("a cancelled search got in")
	}
	leaveCarl, err := g.enter(ctx, 4) // both slots taken again: bob and carl
	if err != nil {
		t.Fatal(err)
	}
	waiting, stop := context.WithCancel(ctx)
	time.AfterFunc(20*time.Millisecond, stop)
	if _, err := g.enter(waiting, 3); err == nil {
		t.Error("a search whose caller went away while it waited got in")
	}
	leaveCarl()
	leaveBob()
	if len(g.slots) != 0 || len(g.people) != 0 {
		t.Errorf("after every search ended: %d slots, %d people held", len(g.slots), len(g.people))
	}

	// Through the API: ann's search while one of hers runs is 429 42991.
	hs := newHarness(t)
	ann, _ := hs.member("ann", auth.NewUser{})
	sess := hs.session("ann")
	searchWait = 50 * time.Millisecond
	leave, err := hs.h.searches.enter(ctx, ann.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages?q=disk", "", sess), 429, 42991)
	if rec := hs.api(http.MethodGet, "/api/v1/messages", "", sess); rec.Code != 200 {
		t.Errorf("listing (not a search) waits for nothing: %d %s", rec.Code, rec.Body)
	}
	leave()
	if rec := hs.api(http.MethodGet, "/api/v1/messages?q=disk", "", sess); rec.Code != 200 {
		t.Errorf("after the other search: %d %s", rec.Code, rec.Body)
	}
}

func isAPIError(err error, code int) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Code == code
}

// INPUT5 (attackers 1 and 2): X-Delay (its aliases At and In, the query
// parameters and the JSON field) had no length cap before the
// natural-language scheduler parsed it. A publisher could send a delay
// string up to the header limit (~1 MB) and the server spent it all in
// when.EN.Parse, ~0.5 s of CPU per request, measured against a release
// server: `curl -H "X-Delay: <988 KB of 'next monday at 3pm '>" --data x
// http://127.0.0.1:19600/pub` -> status=200 time=0.51s. With the request
// burst (60) that was ~30 CPU-seconds from one address. Passing means an
// over-long delay is refused before it is parsed, with ntfy's answer for a
// delay it cannot read (400 40004).
//
// SEC3 changed how this is checked: not a bare "under 10 ms" (a loaded CI
// runner misses that), but what the answer is, that a delay the parser
// would accept is refused once it is too long (so the parser never saw
// it), and that refusing a long one costs no more than reading one at the
// limit (medians, measured in turn).
func TestSEC1_INPUT5_LongDelayStringIsParsedExpensively(t *testing.T) {
	now := testNow
	long := strings.Repeat("next monday at 3pm ", 6000) // ~114 KB
	if _, err := parseDelay(long, "", now, 72*time.Hour); !isAPIError(err, 40004) {
		t.Errorf("parseDelay of %d bytes: %v, want 40004", len(long), err)
	}
	// "tomorrow, 3pm" is read from a text that carries it, as ntfy reads it
	// (a sentence of 153 bytes is fine); padded past the limit, it is
	// refused, so it was not read.
	readable := "tomorrow, 3pm"
	for _, s := range []string{readable, readable + strings.Repeat(" please", 20)} {
		if _, err := parseDelay(s, "", now, 72*time.Hour); err != nil {
			t.Fatalf("%d bytes: %v", len(s), err)
		}
	}
	padded := readable + " " + strings.Repeat("x", maxDelayBytes)
	if _, err := parseDelay(padded, "", now, 72*time.Hour); !isAPIError(err, 40004) {
		t.Errorf("parseDelay of a readable delay padded to %d bytes: %v, want 40004 before it is read", len(padded), err)
	}
	// Spaces around a delay are not counted: they are trimmed first, as
	// before.
	spaced := strings.Repeat(" ", 4*maxDelayBytes) + "30m" + strings.Repeat(" ", 4*maxDelayBytes)
	if _, err := parseDelay(spaced, "", now, 72*time.Hour); err != nil {
		t.Errorf("a 30m with spaces around it: %v", err)
	}
	// Refusing the long one costs no more than reading one at the limit.
	atLimit := strings.Repeat("x", maxDelayBytes)
	median := func(s string) time.Duration {
		var ds []time.Duration
		for range 31 {
			start := time.Now()
			_, _ = parseDelay(s, "", now, 72*time.Hour)
			ds = append(ds, time.Since(start))
		}
		slices.Sort(ds)
		return ds[len(ds)/2]
	}
	var longD, limitD time.Duration
	for range 3 { // in turn, so load hits both alike
		longD += median(long)
		limitD += median(atLimit)
	}
	t.Logf("median: %d bytes refused in %v, %d bytes read in %v", len(long), longD/3, len(atLimit), limitD/3)
	if longD > 2*limitD+time.Millisecond {
		t.Errorf("refusing a %d-byte delay took %v, reading a %d-byte one %v: the long one is still read", len(long), longD/3, len(atLimit), limitD/3)
	}
	// Every way a delay is given, over HTTP: refused with ntfy's answer.
	hs := newHarness(t)
	for _, h := range []map[string]string{{"X-Delay": long}, {"At": padded}, {"In": padded}, {"X-At": long}} {
		assertError(t, hs.do(http.MethodPost, "/t", "x", h), 400, 40004)
	}
	assertError(t, hs.do(http.MethodPost, "/t?delay="+strings.ReplaceAll(padded, " ", "+"), "x", nil), 400, 40004)
	body, _ := json.Marshal(map[string]string{"topic": "t", "message": "j", "delay": padded})
	assertError(t, hs.do(http.MethodPost, "/", string(body), nil), 400, 40004)
}
