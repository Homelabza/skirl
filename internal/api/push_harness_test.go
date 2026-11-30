// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/push"
)

// fakePush is a push service that records requests and answers 201 (or
// what the test queued).
type fakePush struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
	codes []int
}

func newFakePush(t *testing.T) *fakePush {
	f := &fakePush{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.URL.Path)
		code := http.StatusCreated
		if len(f.codes) > 0 {
			code, f.codes = f.codes[0], f.codes[1:]
		}
		f.mu.Unlock()
		w.WriteHeader(code)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakePush) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paths)
}

func withPush(f *fakePush) option {
	return func(c *harnessConfig) { c.pushTo = strings.TrimPrefix(f.URL, "http://") }
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time                         { return c.now }
func (c fixedClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// newTestPush starts a push service that may send to the fake push
// service at host (and to the real ones), through push.Unsafe. changed and
// deliveries are its DevicesChanged and DeliveriesChanged.
func newTestPush(t *testing.T, cfg *Config, host string, changed, deliveries func(int64)) *push.Service {
	t.Helper()
	keys, err := push.LoadKeys(context.Background(), cfg.Store, cfg.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	svc := push.New(push.Config{
		Store: cfg.Store, Auth: cfg.Auth, Keys: keys, WorkspaceID: cfg.WorkspaceID, Log: cfg.Log,
		Clock: fixedClock{testNow}, DevicesChanged: changed, DeliveriesChanged: deliveries,
		AccessGeneration: cfg.Hub.Generation, // as internal/server wires it
		Unsafe: &push.Unsafe{
			CheckEndpoint: func(u *url.URL) error {
				if u.Host == host {
					return nil
				}
				_, err := push.CheckEndpoint(u.String())
				return err
			},
			CheckAddr: func(netip.Addr) error { return nil },
		},
	})
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	return svc
}

// subKeys are a browser's subscription keys, base64url.
func subKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(a)
}
