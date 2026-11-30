// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/homelabza/skirl/internal/store"
)

// Which senders send to each topic (SEC3, A3; store.SenderStore). A
// publish with a named template is recorded as that template's sender of
// the topic, so a sender's Help page can open the topic's own setup ("Open
// your setup") and the Send tab can say which revision the sender's files
// are and what to repeat if they are not the current one. Senders that speak
// plain ntfy name no template, so they are not recorded. Only people signed
// in, who may send to the topic, are shown it (topicJSON.Senders).

// filesAgent is how Skirl's own integration for a template says which
// revision its files are: the User-Agent product/revision, a number of the
// files' own (deploy/wazuh/custom-skirl.py: REVISION;
// web/src/topic/upgrades/wazuh.json).
type filesAgent struct {
	product string
	// named: what files from before the revisions sent in place of one, and
	// the revision those files are. 1.0.0-test.13's files named that build;
	// they are revision 5, the first to say (reports_from), and the files of
	// 1.0.0-rc.1 differ from them only in how they name themselves. Older
	// files send no version: unknown.
	named map[string]int
}

var filesAgents = map[string]filesAgent{
	"wazuh": {product: "wazuh-custom-skirl", named: map[string]int{"1.0.0-test.13": 5}},
}

// A revision: 1 to 9999, as the files write it.
var revisionName = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)

// revisionOf is the revision that v, as the template's files report it (or
// as an older Skirl stored it), names; 0 for none or anything else.
func revisionOf(template, v string) int {
	a, ok := filesAgents[template]
	if !ok {
		return 0
	}
	if revisionName.MatchString(v) {
		n, _ := strconv.Atoi(v)
		return n
	}
	return a.named[v]
}

// filesOf is the revision the sender's files report in its User-Agent, as
// it is stored ("5"), or "".
func filesOf(template, userAgent string) string {
	a, ok := filesAgents[template]
	if !ok {
		return ""
	}
	name, version, ok := strings.Cut(userAgent, "/")
	if !ok || name != a.product {
		return ""
	}
	if n := revisionOf(template, version); n > 0 {
		return strconv.Itoa(n)
	}
	return ""
}

// senderNoteEvery is how often one topic's sender is written, at most
// (seconds); a change of the revision its files report is written at once.
const senderNoteEvery = 5 * 60

// senderNoteMax bounds the memory of what was written (topics times
// templates); past it, it starts again.
const senderNoteMax = 4096

type topicSenderKey struct {
	topic    int64
	template string
}

type senderSeen struct {
	at    int64
	files string
}

// senderNotes remembers when each topic's sender was last written.
type senderNotes struct {
	mu   sync.Mutex
	seen map[topicSenderKey]senderSeen
}

// due reports whether to write k now, and if so takes note of it.
func (n *senderNotes) due(k topicSenderKey, files string, now int64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	s, ok := n.seen[k]
	if ok && now-s.at < senderNoteEvery && (files == "" || files == s.files) {
		return false
	}
	if n.seen == nil || (!ok && len(n.seen) >= senderNoteMax) {
		n.seen = make(map[topicSenderKey]senderSeen)
	}
	n.seen[k] = senderSeen{at: now, files: files}
	return true
}

// noteSender records pr's named template as a sender of the topic. A
// failure is logged and never fails the publish.
func (h *Handler) noteSender(r *http.Request, pr *publishRequest, topicID int64) {
	if pr.named == "" || topicID == 0 || h.store == nil {
		return
	}
	files := filesOf(pr.named, r.UserAgent())
	// Only a sender with a token or a password says what its files are: on a
	// topic anyone may send to, a stranger cannot steer what the Send tab
	// says to repeat (Skirl's own integration has a token).
	if c := callerOf(r); c.id.Token == nil && c.id.User == nil {
		files = ""
	}
	now := h.now().Unix()
	if !h.senders.due(topicSenderKey{topicID, pr.named}, files, now) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), storeTimeout)
	defer cancel()
	if err := h.store.NoteSender(ctx, topicID, pr.named, files, now); err != nil {
		h.log.Warn("could not record a topic's sender", "topic_id", topicID, "template", pr.named, "err", err)
	}
}

// replyDropped answers a publish its template dropped (an event the
// sender did not choose) as delivered; it was still the sender at work.
func (h *Handler) replyDropped(w http.ResponseWriter, r *http.Request, pr *publishRequest, t store.Topic, exists bool) {
	if exists {
		h.noteSender(r, pr, t.ID)
	}
	writeReply(w, pr.reply, nil, pr.dropped)
}

// senderJSON is one sender of a topic, as topicJSON.Senders lists it.
type senderJSON struct {
	Template string `json:"template"`
	// FilesRevision: the revision the sender's files reported, 0 (left
	// out) when they said none.
	FilesRevision int   `json:"files_revision,omitempty"`
	FirstAt       int64 `json:"first_at"`
	LastAt        int64 `json:"last_at"`
}

// mayKnowSenders: people signed in who may send to the topic (its Send
// tab's). A token learns nothing of how a topic is fed.
func mayKnowSenders(c caller, rights store.Grant) bool {
	return c.id.Token == nil && c.id.User != nil && rights.CanPublish
}

func toSendersJSON(list []store.TopicSender) []senderJSON {
	out := make([]senderJSON, 0, len(list))
	for _, s := range list {
		// What an older Skirl stored, the build 1.0.0-test.13's files named, is answered as their revision.
		out = append(out, senderJSON{Template: s.Template, FilesRevision: revisionOf(s.Template, s.Files), FirstAt: s.FirstAt, LastAt: s.LastAt})
	}
	return out
}
