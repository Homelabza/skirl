// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"
	jwt "github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/hkdf"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// subscription is a browser's side of a push subscription: the keys only
// it holds, so a test can decrypt what was sent.
type subscription struct {
	priv     *ecdh.PrivateKey
	auth     [16]byte
	endpoint string
}

func newSubscription(t *testing.T, endpoint string) *subscription {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s := &subscription{priv: priv, endpoint: endpoint}
	_, _ = rand.Read(s.auth[:])
	return s
}

func (s *subscription) p256dh() string {
	return base64.RawURLEncoding.EncodeToString(s.priv.PublicKey().Bytes())
}
func (s *subscription) authKey() string { return base64.RawURLEncoding.EncodeToString(s.auth[:]) }

// decrypt undoes RFC 8291 (aes128gcm, one record), as the browser does.
func (s *subscription) decrypt(body []byte) ([]byte, error) {
	if len(body) < 86 {
		return nil, errors.New("short body")
	}
	salt := body[:16]
	idLen := int(body[20])
	serverKey, err := ecdh.P256().NewPublicKey(body[21 : 21+idLen])
	if err != nil {
		return nil, err
	}
	ct := body[21+idLen:]
	secret, err := s.priv.ECDH(serverKey)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), s.priv.PublicKey().Bytes()...), serverKey.Bytes()...)
	ikm := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, secret, s.auth[:], info), ikm); err != nil {
		return nil, err
	}
	cek := make([]byte, 16)
	nonce := make([]byte, 12)
	_, _ = io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("Content-Encoding: aes128gcm\x00")), cek)
	_, _ = io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("Content-Encoding: nonce\x00")), nonce)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, err
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		return nil, errors.New("no padding delimiter")
	}
	_ = binary.BigEndian
	return plain[:len(plain)-1], nil
}

// received is one push as the fake push service saw it.
type received struct {
	path    string
	header  http.Header
	body    []byte
	payload Payload
	raw     []byte
}

// fakePushService answers with the queued statuses (then 201) and decrypts
// every push with the subscription its path names.
type fakePushService struct {
	*httptest.Server
	mu       sync.Mutex
	subs     map[string]*subscription
	statuses map[string][]int
	headers  map[string]http.Header
	got      chan received
	inflight int
	maxSeen  int
	hold     chan struct{} // when set, each request waits on it
	// keyOf is the push public key a path's subscription was made with:
	// a push signed with another gets 403 as FCM answers it (SEC3 DEV3).
	keyOf map[string]string
	// bodies is what a path's answers say, with whatever status (SEC3 E3).
	bodies map[string]string
	// answerWith, when set, answers every push the fake takes, in place
	// of the queued statuses and bodies, and the push is not put on got.
	// It sees what was sent, and may hold its answer back: a push service
	// that answers one push late while it answers another at once.
	answerWith func(received) (int, string)
	// service is the push service the fake stands for, which decides what
	// it refuses (refusal): "fcm" (Chrome's, the default), "apple",
	// "mozilla" or "wns" (Microsoft's: Edge on a computer).
	service string
	// wnsLimit, for "wns": how many pushes it takes in a wnsWindow before
	// it answers 406 Not Acceptable, with Retry-After until the window is
	// over, as Microsoft's service does to a sender over its throttle limit
	// (throttled). 0: no limit. Microsoft publishes neither number.
	wnsLimit int
	wnsTaken int
	wnsSince time.Time
	// now is the time VAPID expiries are judged by: the server's clock.
	now func() time.Time
	// t fails the test that sent a VAPID token less than an hour after
	// the one before it for the same push service, key and subject
	// (tokens): Apple asks for no more than once an hour (RC1, item 1.4).
	// Apple documents no answer to it, so the fake gives none either.
	t      *testing.T
	tokens map[string]seenToken
	// newTokens counts the different tokens taken, for tests.
	newTokens int
}

// seenToken is the token a push service, key and subject were last sent
// with, and when it was first.
type seenToken struct {
	jwt   string
	since time.Time
}

// appleRefresh is how often Apple lets a sender change its VAPID token
// ("Don't refresh your JWT more frequently than once per hour.").
const appleRefresh = time.Hour

// checkRefresh records the token a push was signed with and fails the
// test when it replaced another for the same aud, key and subject less
// than appleRefresh before.
func (f *fakePushService) checkRefresh(aud, sub, auth string) {
	jwt, key, _ := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ", k=")
	k := aud + " " + key + " " + sub
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	last, ok := f.tokens[k]
	if ok && last.jwt == jwt {
		return
	}
	if ok && now.Sub(last.since) < appleRefresh {
		f.t.Errorf("a new VAPID token for %s %s after %s: Apple asks for one an hour at most", aud, sub, now.Sub(last.since))
	}
	f.tokens[k] = seenToken{jwt: jwt, since: now}
	f.newTokens++
}

// What the real push services answer to what they refuse (T6). FCM's
// answer to "Urgency: very-low" is the one Chrome's push service gives
// (reported 2022-06-20, https://zenn.dev/tomokisato/articles/f82dcf5a4850a1,
// and the owner's server on 1.0.0-test.13); Apple's are its documented
// reasons (developer.apple.com, "Sending web push notifications in web
// apps and browsers"); Mozilla's autopush reads no Urgency at all
// (autopush-rs, autoendpoint/src/extractors/notification_headers.rs).
const (
	fcmBadUrgency = "invalid urgency header defined. Valid options are: high, normal and low."
)

// refusal is what the push service the fake stands for refuses before
// looking at the subscription: a header or a claim out of its limits.
func (f *fakePushService) refusal(r *http.Request, body []byte) (int, string) {
	h := r.Header
	urgency := h.Get("Urgency")
	switch {
	case len(h.Values("Urgency")) > 1:
		return http.StatusBadRequest, `{"reason":"BadUrgency"}` // RFC 8030 5.3, every service
	case f.service == "fcm" && urgency == "very-low":
		return http.StatusBadRequest, fcmBadUrgency
	case f.service != "mozilla" && urgency != "" && urgency != "very-low" && urgency != "low" && urgency != "normal" && urgency != "high":
		if f.service == "fcm" {
			return http.StatusBadRequest, fcmBadUrgency
		}
		return http.StatusBadRequest, `{"reason":"BadUrgency"}`
	}
	ttl, err := strconv.Atoi(h.Get("TTL"))
	switch {
	case err != nil || ttl < 0:
		return http.StatusBadRequest, `{"reason":"BadTtl"}`
	case ttl == 0 && f.service == "apple": // "isn't a positive number"
		return http.StatusBadRequest, `{"reason":"BadTtl"}`
	}
	if t := h.Get("Topic"); t != "" && (len(t) > 32 || strings.Trim(t, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "") {
		return http.StatusBadRequest, `{"reason":"BadWebPushTopic"}`
	}
	if len(body) > 0 && h.Get("Content-Encoding") != "aes128gcm" {
		return http.StatusBadRequest, `{"reason":"BadWebPushRequest"}`
	}
	if len(body) > 4096 {
		return http.StatusRequestEntityTooLarge, `{"reason":"PayloadTooLarge"}`
	}
	// VAPID (RFC 8292): exp at most a day ahead, aud this service's origin,
	// and a subject, which Mozilla requires and Apple wants a URL or mailto.
	auth := h.Get("Authorization")
	jwt, _, _ := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ",")
	parts := strings.Split(jwt, ".")
	if !strings.HasPrefix(auth, "vapid t=") || len(parts) != 3 {
		return http.StatusUnauthorized, `{"reason":"BadAuthorizationHeader"}`
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err != nil || json.Unmarshal(raw, &claims) != nil {
		return http.StatusUnauthorized, `{"reason":"BadJwtToken"}`
	}
	// A token past its exp is invalid too (RFC 8292, 4.2).
	if claims.Aud != "http://"+r.Host || claims.Exp > f.now().Add(24*time.Hour).Unix()+60 || claims.Exp <= f.now().Unix() ||
		(!strings.HasPrefix(claims.Sub, "mailto:") && !strings.HasPrefix(claims.Sub, "https://") && !strings.HasPrefix(claims.Sub, "http://")) {
		return http.StatusForbidden, `{"reason":"BadJwtToken"}`
	}
	f.checkRefresh(claims.Aud, claims.Sub, auth)
	return 0, ""
}

// wnsWindow is the fake Microsoft service's throttle window (wnsLimit).
const wnsWindow = time.Minute

// throttled is how long Microsoft's push service asks a sender over its
// limit to wait, judged by the server's clock: "406 Not Acceptable: The
// cloud service exceeded its throttle limit. Please send your request
// after the Retry-After header value in the response"
// (https://learn.microsoft.com/en-us/windows/apps/develop/notifications/push-notifications/push-request-response-headers).
// A throttled push is not taken.
func (f *fakePushService) throttled() (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.service != "wns" || f.wnsLimit <= 0 {
		return 0, false
	}
	now := f.now()
	if now.Sub(f.wnsSince) >= wnsWindow {
		f.wnsSince, f.wnsTaken = now, 0
	}
	if f.wnsTaken >= f.wnsLimit {
		return f.wnsSince.Add(wnsWindow).Sub(now), true
	}
	f.wnsTaken++
	return 0, false
}

// fcmKeyMismatch is FCM's answer to a push signed with another key than the
// subscription's.
const fcmKeyMismatch = "the key in the authorization header does not correspond to the sender ID used to subscribe this user. Please ensure you use the correct sender ID and server Key from the Firebase console."

func newFakePushService(t *testing.T) *fakePushService {
	f := &fakePushService{subs: map[string]*subscription{}, statuses: map[string][]int{}, headers: map[string]http.Header{},
		got: make(chan received, 256), keyOf: map[string]string{}, bodies: map[string]string{}, service: "fcm", now: time.Now,
		t: t, tokens: map[string]seenToken{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.inflight++
		f.maxSeen = max(f.maxSeen, f.inflight)
		hold := f.hold
		sub := f.subs[r.URL.Path]
		status := http.StatusCreated
		if q := f.statuses[r.URL.Path]; len(q) > 0 {
			status, f.statuses[r.URL.Path] = q[0], q[1:]
		}
		extra := f.headers[r.URL.Path]
		madeWith := f.keyOf[r.URL.Path]
		answer := f.bodies[r.URL.Path]
		answerWith := f.answerWith
		f.mu.Unlock()
		mismatch := madeWith != "" && !strings.HasSuffix(r.Header.Get("Authorization"), ", k="+madeWith)
		if mismatch {
			status = http.StatusForbidden
		}
		defer func() { f.mu.Lock(); f.inflight--; f.mu.Unlock() }()
		if hold != nil {
			<-hold
		}
		body, _ := io.ReadAll(r.Body)
		if code, why := f.refusal(r, body); code != 0 {
			// Refused before the subscription is looked at, as the real
			// services do: no queued answer is used up, and it is still
			// seen (got) so a test can tell what was sent.
			f.got <- received{path: r.URL.Path, header: r.Header.Clone(), body: body}
			w.WriteHeader(code)
			_, _ = io.WriteString(w, why)
			return
		}
		if wait, ok := f.throttled(); ok {
			f.got <- received{path: r.URL.Path, header: r.Header.Clone(), body: body}
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Round(time.Second)/time.Second)))
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		rec := received{path: r.URL.Path, header: r.Header.Clone(), body: body}
		if sub != nil {
			if plain, err := sub.decrypt(body); err == nil {
				rec.raw = plain
				_ = json.Unmarshal(plain, &rec.payload)
			}
		}
		if answerWith != nil {
			status, answer = answerWith(rec)
		} else {
			f.got <- rec
		}
		for k, vs := range extra {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(status)
		switch {
		case mismatch:
			_, _ = io.WriteString(w, fcmKeyMismatch)
		case answer != "" && status >= 300:
			_, _ = io.WriteString(w, answer)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakePushService) answer(path string, statuses ...int) {
	f.mu.Lock()
	f.statuses[path] = append(f.statuses[path], statuses...)
	f.mu.Unlock()
}

func (f *fakePushService) next(t *testing.T) received {
	t.Helper()
	select {
	case r := <-f.got:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no push arrived")
		return received{}
	}
}

func (f *fakePushService) none(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case r := <-f.got:
		t.Fatalf("unexpected push to %s", r.path)
	case <-time.After(d):
	}
}

// fakeClock hands every wait to the test, which decides when it fires.
type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	waits chan fakeWait
}

type fakeWait struct {
	d time.Duration
	c chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1_800_000_000, 0), waits: make(chan fakeWait, 64)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.waits <- fakeWait{d: d, c: ch}
	return ch
}

// fire waits for the next wait, advances the clock by it and fires it.
func (c *fakeClock) fire(t *testing.T) time.Duration {
	t.Helper()
	select {
	case w := <-c.waits:
		c.mu.Lock()
		c.now = c.now.Add(w.d)
		now := c.now
		c.mu.Unlock()
		w.c <- now
		return w.d
	case <-time.After(5 * time.Second):
		t.Fatal("nothing is waiting")
		return 0
	}
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// env is a push service on a real SQLite store, sending to a fake push
// service, with a user subscribed to a topic.
type env struct {
	t     *testing.T
	st    *store.SQLite
	auth  *auth.Service
	svc   *Service
	fake  *fakePushService
	clock *fakeClock
	ws    int64
	user  store.User
	topic store.Topic
	logw  *lockedWriter
	keys  *webpush.VAPIDKeys
	devCh chan int64
	n     int
	// path is the database's file; raw opens it for what no store method
	// writes (groups_helpers_test.go).
	path string
	db   *sql.DB
}

func newEnv(t *testing.T, opts ...func(*Config)) *env {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skirl.db")
	if err := copyFile(migratedDB(t), path); err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, _ := st.DefaultWorkspace(ctx)
	clock := newFakeClock()
	a := auth.NewService(auth.Config{Store: st, WorkspaceID: ws.ID, Now: clock.Now})
	keys, err := LoadKeys(ctx, st, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakePushService(t)
	fake.now = clock.Now
	fakeHost := strings.TrimPrefix(fake.URL, "http://")
	logw := &lockedWriter{w: &bytes.Buffer{}}
	e := &env{t: t, st: st, auth: a, fake: fake, clock: clock, ws: ws.ID, logw: logw, keys: keys, devCh: make(chan int64, 16), path: path}
	cfg := Config{
		Store: st, Auth: a, Keys: keys, WorkspaceID: ws.ID, Clock: clock,
		Log:            slog.New(slog.NewTextHandler(logw, &slog.HandlerOptions{Level: slog.LevelDebug})),
		DevicesChanged: func(id int64) { e.devCh <- id },
		Unsafe: &Unsafe{
			CheckEndpoint: func(u *url.URL) error {
				if u.Host == fakeHost {
					return nil
				}
				_, err := CheckEndpoint(u.String())
				return err
			},
			CheckAddr: func(netip.Addr) error { return nil },
		},
	}
	for _, o := range opts {
		o(&cfg)
	}
	e.svc = New(cfg)
	u := store.User{WorkspaceID: ws.ID, Username: "ann", PasswordHash: "h", Role: store.RoleMember, CanCreateTopics: true, CreatedAt: 1}
	if err := st.CreateUser(ctx, &u); err != nil {
		t.Fatal(err)
	}
	e.user = u
	e.topic, _, _ = st.CreateTopic(ctx, store.Topic{WorkspaceID: ws.ID, Name: "alerts", CreatedAt: 1}, u.ID)
	// The tests from before 1.0.0-rc.7 push every message they publish,
	// some with one title many times: their topic does not group repeats.
	// The repeats tests turn it on (groups_helpers_test.go).
	e.setGrouping(false, store.DefaultGroupQuiet)
	return e
}

// migrated is a database every migration has run on, made once per test
// binary: each env starts from a copy of it. Migrating takes a third of a
// second under the race detector, which CI's repeated runs pay per env.
var migrated struct {
	once sync.Once
	dir  string
	err  error
}

func migratedDB(t *testing.T) string {
	t.Helper()
	migrated.once.Do(func() {
		if migrated.dir, migrated.err = os.MkdirTemp("", "skirl-push-test-"); migrated.err != nil {
			return
		}
		st, err := store.OpenSQLite(context.Background(), filepath.Join(migrated.dir, "skirl.db"))
		if err != nil {
			migrated.err = err
			return
		}
		migrated.err = st.Close() // checkpointed: the one file holds it all
	})
	if migrated.err != nil {
		t.Fatal(migrated.err)
	}
	return filepath.Join(migrated.dir, "skirl.db")
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

// TestMain removes the migrated database once every test has run.
func TestMain(m *testing.M) {
	code := m.Run()
	if migrated.dir != "" {
		_ = os.RemoveAll(migrated.dir)
	}
	os.Exit(code)
}

func (e *env) start() {
	e.t.Helper()
	if err := e.svc.Start(); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(e.svc.Stop)
}

// device registers a device whose endpoint is on the fake push service.
func (e *env) device(u store.User) (store.Device, *subscription) {
	e.t.Helper()
	e.n++
	path := fmt.Sprintf("/push/%d", e.n)
	sub := newSubscription(e.t, e.fake.URL+path)
	e.fake.mu.Lock()
	e.fake.subs[path] = sub
	e.fake.mu.Unlock()
	d := &store.Device{WorkspaceID: e.ws, UserID: u.ID, Label: "Test", Origin: "https://notify.example.com",
		Endpoint: sub.endpoint, P256dh: sub.p256dh(), Auth: sub.authKey(), CreatedAt: 1, LastSeenAt: 1}
	if _, err := e.st.RegisterDevice(context.Background(), d, MaxDevices); err != nil {
		e.t.Fatal(err)
	}
	return *d, sub
}

// publish stores a message in the topic and notifies the service.
func (e *env) publish(title, body string, priority int) *store.Message {
	e.t.Helper()
	e.n++
	m := &store.Message{ID: fmt.Sprintf("msg%09d", e.n), WorkspaceID: e.ws, TopicID: e.topic.ID, Topic: e.topic.Name,
		Time: e.clock.Now().Unix(), Expires: e.clock.Now().Unix() + 30*86400, Title: title, Body: body, Priority: priority}
	if err := e.st.InsertMessage(context.Background(), m); err != nil {
		e.t.Fatal(err)
	}
	e.svc.Notify(m, e.topic)
	return m
}

// rows lists a message's deliveries as "status:reason" per device.
func (e *env) rows(m *store.Message, u store.User) []store.DeliveryView {
	e.t.Helper()
	vs, err := e.st.DeliveriesForMessage(context.Background(), u.ID, m.Seq)
	if err != nil {
		e.t.Fatal(err)
	}
	return vs
}

// waitFor polls a condition the senders reach asynchronously.
func (e *env) waitFor(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *env) deviceState(id int64) store.Device {
	e.t.Helper()
	ds, _ := e.st.ListDevices(context.Background(), e.ws, e.user.ID)
	for _, d := range ds {
		if d.ID == id {
			return d
		}
	}
	return store.Device{}
}

type lockedWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

// logs is everything logged so far.
func (e *env) logs() string {
	e.logw.mu.Lock()
	defer e.logw.mu.Unlock()
	return e.logw.w.String()
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// vapidClaims checks the Authorization header the way a push service
// does and returns the token's claims. Its expiry is judged at now, the
// clock the server signed it by (the env's): judged by the real one, every
// token signed at the fake clock's 2027-01-15 08:00 UTC would have run out
// from 20:00 that day on, and the tests with it (RC1, 1.3).
func vapidClaims(t *testing.T, header string, keys *webpush.VAPIDKeys, now func() time.Time) jwt.MapClaims {
	t.Helper()
	if !strings.HasPrefix(header, "vapid t=") || !strings.Contains(header, ", k="+keys.PublicKeyString()) {
		t.Fatalf("authorization header %q", header)
	}
	raw := strings.TrimPrefix(strings.SplitN(header, ",", 2)[0], "vapid t=")
	pub := keys.PrivateKey().Public().(*ecdsa.PublicKey)
	tok, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return pub, nil }, jwt.WithValidMethods([]string{"ES256"}), jwt.WithTimeFunc(now))
	if err != nil {
		t.Fatalf("VAPID token: %v", err)
	}
	return tok.Claims.(jwt.MapClaims)
}
