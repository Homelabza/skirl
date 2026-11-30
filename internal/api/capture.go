// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/time/rate"

	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// "Listen for a real message" (docs/specs/T1b.md, section 2). A topic's
// manager turns capture on for 15 minutes; while it is on, the webhook
// bodies sent to the topic (with any template, or none) are kept: the
// store.CaptureKeep most recent, at most store.CaptureMaxBody bytes each,
// the body and its content type and nothing else. They are deleted when a template is
// saved from them (PUT /api/v1/admin/templates/{name} with from_capture),
// when the manager forgets them, or after a day (the server's pruning).
// Only the topic's managers who may read it may turn it on or read what it
// caught; the bodies can hold secrets, so they are never logged.
//
//	GET    /api/v1/topics/{name}/capture          until when it listens, and what it caught
//	POST   /api/v1/topics/{name}/capture          listen for 15 minutes
//	DELETE /api/v1/topics/{name}/capture          stop, and forget what it caught
//	POST   /api/v1/topics/{name}/capture/preview  a template rendered against a body (as Admin → Templates' preview)

// listening is which topics capture, and until when: loaded from the
// store once, then kept as capture starts and stops, so a publish to a
// topic that is not listening never touches the store for it.
type listening struct {
	once  sync.Once
	mu    sync.Mutex
	until map[int64]int64
}

func (h *Handler) isListening(ctx context.Context, topicID, now int64) bool {
	h.listen.once.Do(func() {
		// Not the request's context: a cancelled publish must not leave the set empty.
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		m, err := h.store.CapturesOn(lctx, h.now().Unix())
		if err != nil {
			h.log.Warn("reading which topics capture webhook bodies failed", "err", err)
			m = map[int64]int64{}
		}
		h.listen.mu.Lock()
		if h.listen.until == nil {
			h.listen.until = m
		}
		h.listen.mu.Unlock()
	})
	h.listen.mu.Lock()
	defer h.listen.mu.Unlock()
	return h.listen.until[topicID] > now
}

func (h *Handler) setListening(topicID, until int64) {
	h.isListening(context.Background(), topicID, 0) // loaded first, so this is not overwritten
	h.listen.mu.Lock()
	defer h.listen.mu.Unlock()
	if until == 0 {
		delete(h.listen.until, topicID)
		return
	}
	h.listen.until[topicID] = until
}

// recorder keeps what a publish read of its body, up to one byte over the
// limit (then it is too large to keep).
type recorder struct {
	buf  bytes.Buffer
	over bool
}

func (rc *recorder) Write(p []byte) (int, error) {
	if left := store.CaptureMaxBody + 1 - rc.buf.Len(); left > 0 {
		rc.buf.Write(p[:min(len(p), left)])
	}
	if rc.buf.Len() > store.CaptureMaxBody {
		rc.over = true
	}
	return len(p), nil
}

// captureBody starts recording r's body when topic t listens; keep keeps
// it once the publish has read it (not a file upload, not too large).
func (h *Handler) captureBody(r *http.Request, t store.Topic, exists bool) (keep func(pr *publishRequest)) {
	now := h.now().Unix()
	if !exists || !h.isListening(r.Context(), t.ID, now) {
		return func(*publishRequest) {}
	}
	rc := &recorder{}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(r.Body, rc), r.Body}
	return func(pr *publishRequest) {
		if rc.over || rc.buf.Len() == 0 || pr.upload != nil {
			return
		}
		kept, err := h.store.AddCaptured(context.WithoutCancel(r.Context()), t.ID, now, r.Header.Get("Content-Type"), rc.buf.Bytes())
		if err != nil {
			h.log.Warn("keeping a captured webhook body failed", "topic", t.Name, "err", err)
			return
		}
		if kept {
			h.changed("capture", toTopic, 0, t.Name)
		}
	}
}

type capturedJSON struct {
	ID          int64      `json:"id"`
	ReceivedAt  int64      `json:"received_at"`
	ContentType string     `json:"content_type"`
	Body        string     `json:"body"`    // empty when it is not text
	Text        bool       `json:"text"`    // the body is UTF-8 text
	Guess       tmpl.Guess `json:"generic"` // what the generic template makes of it, and from where
	// Guessed is false when there was no time left to guess it (all of a
	// view's guesses share one render's deadline); generic is then empty.
	Guessed bool `json:"guessed"`
}

type captureJSON struct {
	ListeningUntil int64          `json:"listening_until"` // 0: not listening
	Keep           int            `json:"keep"`
	MaxBody        int            `json:"max_body"`
	Bodies         []capturedJSON `json:"bodies"`
}

// capturingTopic is the topic in the path, if c runs it and may read it:
// what capture keeps is what the topic receives, so only a reader of the
// topic sees it or turns it on (SEC3, AUTHZ5). Forgetting stays open to
// every manager.
func (h *Handler) capturingTopic(r *http.Request, c caller) (store.Topic, error) {
	t, err := h.managedTopic(r, c)
	if err != nil {
		return store.Topic{}, err
	}
	if _, _, err := h.auth.ReadTopic(r.Context(), c.id, t.Name); err != nil {
		return store.Topic{}, err
	}
	return t, nil
}

func (h *Handler) getCapture(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.capturingTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	until, bodies, err := h.store.Capture(r.Context(), t.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	now := h.now().Unix()
	if until <= now {
		until = 0
	}
	out := captureJSON{ListeningUntil: until, Keep: store.CaptureKeep, MaxBody: store.CaptureMaxBody, Bodies: []capturedJSON{}}
	var kept []tmpl.Captured
	for _, b := range bodies {
		if b.ReceivedAt < now-store.CaptureTTL {
			continue // the pruning deletes it soon
		}
		cj := capturedJSON{ID: b.ID, ReceivedAt: b.ReceivedAt, ContentType: b.ContentType, Text: utf8.Valid(b.Body)}
		if cj.Text {
			cj.Body = string(b.Body)
		}
		out.Bodies = append(out.Bodies, cj)
		kept = append(kept, tmpl.Captured{Body: b.Body, ContentType: b.ContentType})
	}
	// What generic makes of each, under a publish's limits: a render slot
	// shared fairly with publishes, and its deadline.
	if h.templates != nil && len(kept) > 0 {
		guesses, ok, err := h.templates.GuessBodies(templateSender(r), kept)
		if err != nil {
			h.fail(w, r, templateError(err))
			return
		}
		for i := range out.Bodies {
			out.Bodies[i].Guess, out.Bodies[i].Guessed = guesses[i], ok[i]
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) startCapture(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.capturingTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	until := h.now().Add(store.CaptureListen * time.Second).Unix()
	if err := h.store.StartCapture(r.Context(), t.ID, until, c.id.UserID()); err != nil {
		h.fail(w, r, err)
		return
	}
	h.setListening(t.ID, until)
	h.getCapture(w, r, c)
}

func (h *Handler) forgetCapture(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.managedTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.store.ForgetCapture(r.Context(), t.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.setListening(t.ID, 0)
	w.WriteHeader(http.StatusNoContent)
}

// forgetCaptureOf forgets what a topic caught once a template was saved
// from it (the caller, an admin, manages every topic).
func (h *Handler) forgetCaptureOf(ctx context.Context, topic string) {
	t, err := h.store.TopicByName(ctx, h.workspaceID, topic)
	if err != nil {
		return
	}
	if err := h.store.ForgetCapture(ctx, t.ID); err != nil {
		h.log.Warn("forgetting captured webhook bodies failed", "topic", t.Name, "err", err)
		return
	}
	h.setListening(t.ID, 0)
	h.changed("capture", toTopic, 0, t.Name)
}

// capturePreviewLimits: as Admin → Templates' preview, per user.
var capturePreviewLimits sync.Map

// previewCapture is the template preview for a topic's manager, who need
// not be an admin: what a template makes of a body.
func (h *Handler) previewCapture(w http.ResponseWriter, r *http.Request, c caller) {
	if _, err := h.managedTopic(r, c); err != nil {
		h.fail(w, r, err)
		return
	}
	l, _ := capturePreviewLimits.LoadOrStore(c.id.UserID(), rate.NewLimiter(rate.Every(2*time.Second), 30))
	if !l.(*rate.Limiter).Allow() {
		writeError(w, h.log, r, tooMany(errTooManyPreviews, 2*time.Second))
		return
	}
	var in previewRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if h.templates == nil {
		writeError(w, h.log, r, errTemplateNotFound)
		return
	}
	writeJSON(w, http.StatusOK, h.preview(r, in))
}
