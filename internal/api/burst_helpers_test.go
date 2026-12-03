// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/hkdf"

	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/push"
)

// What the RC6 burst tests (burst_test.go) are made of: a clock the test
// moves, a push service whose devices confirm what they are sent, as a
// phone's worker does, and event streams that count what they hear.

// simClock is a clock the test moves: Now, and timers that fire when it
// passes them (liveNotifier.after).
type simClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []simTimer
}

type simTimer struct {
	at time.Time
	f  func()
}

func newSimClock(at time.Time) *simClock { return &simClock{now: at} }

func (c *simClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *simClock) after(d time.Duration, f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timers = append(c.timers, simTimer{at: c.now.Add(d), f: f})
}

// advance moves the clock by d, firing each timer due on the way at its
// own time, in order (a timer may set another).
func (c *simClock) advance(d time.Duration) {
	c.mu.Lock()
	end := c.now.Add(d)
	for {
		sort.SliceStable(c.timers, func(i, j int) bool { return c.timers[i].at.Before(c.timers[j].at) })
		if len(c.timers) == 0 || c.timers[0].at.After(end) {
			break
		}
		t := c.timers[0]
		c.timers = c.timers[1:]
		c.now = t.at
		c.mu.Unlock()
		t.f()
		c.mu.Lock()
	}
	c.now = end
	c.mu.Unlock()
}

// phone is a browser's side of a push subscription: the keys only it
// holds, so the fake push service can read the push as the browser does.
type phone struct {
	priv *ecdh.PrivateKey
	auth [16]byte
}

func newPhone(t *testing.T) *phone {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := &phone{priv: priv}
	_, _ = rand.Read(p.auth[:])
	return p
}

func (p *phone) keys() (string, string) {
	return base64.RawURLEncoding.EncodeToString(p.priv.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(p.auth[:])
}

// open undoes RFC 8291 (aes128gcm, one record).
func (p *phone) open(body []byte) ([]byte, error) {
	if len(body) < 86 {
		return nil, errors.New("short body")
	}
	salt, idLen := body[:16], int(body[20])
	serverKey, err := ecdh.P256().NewPublicKey(body[21 : 21+idLen])
	if err != nil {
		return nil, err
	}
	secret, err := p.priv.ECDH(serverKey)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), p.priv.PublicKey().Bytes()...), serverKey.Bytes()...)
	ikm, cek, nonce := make([]byte, 32), make([]byte, 16), make([]byte, 12)
	_, _ = io.ReadFull(hkdf.New(sha256.New, secret, p.auth[:], info), ikm)
	_, _ = io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("Content-Encoding: aes128gcm\x00")), cek)
	_, _ = io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("Content-Encoding: nonce\x00")), nonce)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idLen:], nil)
	if err != nil {
		return nil, err
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		return nil, errors.New("no padding delimiter")
	}
	return plain[:len(plain)-1], nil
}

// confirmingPush is a push service that accepts every push (201) and has
// its device confirm it: the receipt the worker sends to the server at
// target, with no cookie (web/src/sw/report.ts), at once or a while later
// by the test's clock.
type confirmingPush struct {
	*httptest.Server
	mu     sync.Mutex
	clock  *simClock
	target string
	phones map[string]*phone        // by path
	after  map[string]time.Duration // how long the path's device takes to confirm
	held   []heldReceipt
	sent   int
	// answers counts the receipts' answers by status.
	answers map[int]int
	wg      sync.WaitGroup
}

type heldReceipt struct {
	at    time.Time
	token string
}

func newConfirmingPush(t *testing.T, clock *simClock) *confirmingPush {
	f := &confirmingPush{clock: clock, phones: map[string]*phone{}, after: map[string]time.Duration{}, answers: map[int]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		p, d := f.phones[r.URL.Path], f.after[r.URL.Path]
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		if p == nil {
			return
		}
		plain, err := p.open(body)
		var pl push.Payload
		if err != nil || json.Unmarshal(plain, &pl) != nil || pl.Notification.Data.Skirl.Receipt == "" {
			return // a withdrawal: nothing to confirm
		}
		tok := pl.Notification.Data.Skirl.Receipt
		if d == 0 {
			f.confirm(tok)
			return
		}
		f.mu.Lock()
		f.held = append(f.held, heldReceipt{at: f.clock.Now().Add(d), token: tok})
		f.mu.Unlock()
	}))
	t.Cleanup(func() {
		f.wg.Wait()
		f.Close()
	})
	return f
}

func (f *confirmingPush) add(path string, p *phone, after time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.phones[path], f.after[path] = p, after
}

// confirm sends a receipt as the worker does.
func (f *confirmingPush) confirm(tok string) {
	f.mu.Lock()
	f.sent++
	f.mu.Unlock()
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		resp, err := http.Post(f.target+"/api/v1/receipts/"+tok, "application/json", strings.NewReader(`{"build":""}`))
		code := 0
		if err == nil {
			code = resp.StatusCode
			_ = resp.Body.Close()
		}
		f.mu.Lock()
		f.answers[code]++
		f.mu.Unlock()
	}()
}

// release sends the held receipts that are due by the test's clock, and
// says how many receipts have been sent in all.
func (f *confirmingPush) release() int {
	f.mu.Lock()
	now := f.clock.Now()
	var due []string
	kept := f.held[:0]
	for _, h := range f.held {
		if h.at.After(now) {
			kept = append(kept, h)
		} else {
			due = append(due, h.token)
		}
	}
	f.held = kept
	f.mu.Unlock()
	for _, tok := range due {
		f.confirm(tok)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent
}

func (f *confirmingPush) answered() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.answers {
		n += c
	}
	return n
}

func (f *confirmingPush) status(code int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.answers[code]
}

// tally is what one event stream heard, per minute of the test's clock:
// "message", and "changed:<what>" for each change.
type tally struct {
	mu       sync.Mutex
	clock    *simClock
	start    time.Time
	byMinute []map[string]int
	sentinel int
}

func (s *tally) add(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := int(s.clock.Now().Sub(s.start) / time.Minute)
	for len(s.byMinute) <= m {
		s.byMinute = append(s.byMinute, map[string]int{})
	}
	s.byMinute[m][name]++
}

func (s *tally) total(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.byMinute {
		n += m[name]
	}
	return n
}

// most is the most of name heard in any one minute.
func (s *tally) most(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.byMinute {
		n = max(n, m[name])
	}
	return n
}

func (s *tally) seen(n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sentinel >= n
}

// sentinelEvent is published to the person after each step of a run: a
// stream that has heard it has heard everything before it.
const sentinelEvent = "sentinel"

// listen opens an event stream with sess and tallies what it hears.
func listen(t *testing.T, srv *httptest.Server, sess map[string]string, clock *simClock) *tally {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	req.Header.Set("Cookie", sess["Cookie"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events: %d", resp.StatusCode)
	}
	s := &tally{clock: clock, start: clock.Now()}
	go func() {
		r := bufio.NewReader(resp.Body)
		var event string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\n")
			data, isData := strings.CutPrefix(line, "data: ")
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case line == "":
				event = ""
			case !isData, event == eventHello:
			case event == eventChanged:
				var c changedJSON
				_ = json.Unmarshal([]byte(data), &c)
				s.add("changed:" + c.What)
			case event == sentinelEvent:
				s.mu.Lock()
				s.sentinel++
				s.mu.Unlock()
			default:
				s.add(event)
			}
		}
	}()
	return s
}

// hearAll waits until every stream has heard everything published before
// it: it sends the workspace's streams the next sentinel.
func hearAll(t *testing.T, hs *harness, round *int, streams ...*tally) {
	t.Helper()
	*round++
	hs.hub.PublishWorkspace(hs.ws, hub.Event{Name: sentinelEvent, Data: *round})
	deadline := time.Now().Add(10 * time.Second)
	for _, s := range streams {
		for !s.seen(*round) {
			if time.Now().After(deadline) {
				t.Fatal("a stream did not hear the sentinel")
			}
			time.Sleep(time.Millisecond)
		}
	}
}
