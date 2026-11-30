// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Sender posts notices to Skirl in the order they came, one at a time. While
// Skirl cannot be reached it keeps the last QueueMax and tries again after a
// growing wait (1 s, doubling, at most MaxWait), so they arrive once it is
// back, in order, each once.
type Sender struct {
	Target, Token string
	Log           *slog.Logger
	HTTP          *http.Client
	QueueMax      int
	FirstWait     time.Duration
	MaxWait       time.Duration

	mu      sync.Mutex
	queue   []queued
	next    uint64
	wake    chan struct{}
	dropped int
}

// queued is a notice with a number of its own, so the one sent is the one
// taken off, even if the oldest were dropped meanwhile.
type queued struct {
	id uint64
	n  Notice
}

// NewSender for the settings.
func NewSender(s Settings, log *slog.Logger, version string) *Sender {
	return &Sender{
		Target: s.Target(), Token: s.Token, Log: log,
		HTTP: &http.Client{Timeout: 10 * time.Second, Transport: userAgent{"skirl-docker/" + version},
			// No redirect is followed: one would turn the POST into a GET and
			// could take the token to another address (as SEC1 COMP3 found
			// in the Wazuh script). post says where it pointed instead.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		QueueMax: 100, FirstWait: time.Second, MaxWait: time.Minute,
		wake: make(chan struct{}, 1),
	}
}

type userAgent struct{ ua string }

func (u userAgent) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Header.Set("User-Agent", u.ua)
	return http.DefaultTransport.RoundTrip(r)
}

// Add queues a notice; the oldest goes when the queue is full.
func (s *Sender) Add(n Notice) {
	s.mu.Lock()
	s.next++
	s.queue = append(s.queue, queued{s.next, n})
	if len(s.queue) > s.QueueMax {
		s.queue = s.queue[1:]
		s.dropped++
	}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Pending is how many are waiting.
func (s *Sender) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// Run sends until ctx ends.
func (s *Sender) Run(ctx context.Context) {
	wait := s.FirstWait
	failing := false
	for {
		s.mu.Lock()
		var head *queued
		if len(s.queue) > 0 {
			h := s.queue[0]
			head = &h
		}
		dropped := s.dropped
		s.dropped = 0
		s.mu.Unlock()
		if dropped > 0 {
			s.Log.Warn("Skirl could not be reached for long: the oldest messages were dropped", "dropped", dropped, "kept", s.QueueMax)
		}
		if head == nil {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}
		err := s.post(ctx, head.n)
		if err == nil {
			s.take(head.id)
			if failing {
				s.Log.Info("Skirl can be reached again", "waiting", s.Pending())
			}
			wait, failing = s.FirstWait, false
			continue
		}
		var p permanent
		if errors.As(err, &p) {
			s.Log.Error("Skirl refused a message; it is dropped", "event", head.n.Event, "container", head.n.Container, "reason", p.Error())
			s.take(head.id)
			continue
		}
		if !failing {
			s.Log.Warn("cannot send to Skirl; trying again", "reason", err.Error(), "waiting", s.Pending())
		}
		failing = true
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait *= 2; wait > s.MaxWait {
			wait = s.MaxWait
		}
	}
}

// take removes the queued notice id, if it is still first.
func (s *Sender) take(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) > 0 && s.queue[0].id == id {
		s.queue = s.queue[1:]
	}
}

// Flush tries to send what is queued, for at most d (at shutdown).
func (s *Sender) Flush(d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for s.Pending() > 0 && ctx.Err() == nil {
		s.mu.Lock()
		head := s.queue[0]
		s.mu.Unlock()
		var p permanent
		if err := s.post(ctx, head.n); err != nil && !errors.As(err, &p) {
			return
		}
		s.take(head.id)
	}
}

// permanent is a refusal that trying again cannot change: the message
// itself is wrong (400, 413, 422).
type permanent struct{ error }

func (s *Sender) post(ctx context.Context, n Notice) error {
	body, err := json.Marshal(n)
	if err != nil {
		return permanent{err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Target, bytes.NewReader(body))
	if err != nil {
		return permanent{err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.Token)
	res, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	_ = res.Body.Close()
	switch {
	case res.StatusCode < 300:
		return nil
	case res.StatusCode < 400:
		// Kept and tried again: the address may be fixed.
		return fmt.Errorf("SKIRL_URL answered with a redirect (HTTP %d), which is not followed: set SKIRL_URL to the address it points to", res.StatusCode)
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		// Kept and tried again: the token may be given access in Skirl.
		return fmt.Errorf("the token was refused (HTTP %d): check SKIRL_TOKEN is the topic's publish token", res.StatusCode)
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusRequestEntityTooLarge || res.StatusCode == http.StatusUnprocessableEntity:
		return permanent{fmt.Errorf("HTTP %d", res.StatusCode)}
	}
	return fmt.Errorf("HTTP %d", res.StatusCode)
}
