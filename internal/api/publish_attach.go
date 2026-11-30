// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/shorten"
	"github.com/homelabza/skirl/internal/store"
)

// Attachments on the publish path (docs/specs/M6b.md, section 1). The
// golden ntfy v2.38.2 decides as follows, and so does Skirl: a body becomes
// a file when a file name is given, when it is 4096 bytes or more, or when
// it is not valid UTF-8. Without a message the text is "You received a
// file: <name>"; without a name the file is "attachment.<ext>". With
// X-Attach (a file elsewhere) the file name names that link instead.

// receivedFile is ntfy's text for a message that is only a file.
const receivedFile = "You received a file: "

// maxFileName bounds a publisher's file name.
const maxFileName = 200

// readBody reads a PUT/POST body: the message text, or a file streamed to
// disk with the limits enforced as it is read.
func (h *Handler) readBody(r *http.Request, pr *publishRequest) error {
	head := make([]byte, maxMessageBytes)
	n, err := readUpTo(r.Body, head)
	if err != nil {
		// Cut at its deadline, or the client went away before the length
		// it announced: nothing is published (SEC2, INPUT4).
		return err
	}
	head = head[:n]
	// With X-Attach, a file name names the link, and a short body is the
	// message, as in ntfy.
	named := pr.filename != "" && pr.attachURL == ""
	if n == 0 || (!named && n < maxMessageBytes && utf8.Valid(head)) {
		// As in ntfy, a non-empty body wins over the Message parameter.
		if text := strings.TrimSpace(string(head)); text != "" {
			pr.message = text
		}
		return nil
	}
	return h.upload(r.Context(), callerOf(r), pr, io.MultiReader(bytes.NewReader(head), r.Body))
}

// readUpTo reads into buf until it is full or the body ends. Unlike
// io.ReadFull, a body that fails (ErrBodyIncomplete, ErrBodyTooSlow) is an
// error even when it fails after some bytes: only a real end is not.
func readUpTo(r io.Reader, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// upload stores a file for pr.
func (h *Handler) upload(ctx context.Context, c caller, pr *publishRequest, body io.Reader) error {
	if h.attach == nil {
		return errAttachmentsDisabled
	}
	u, err := h.attach.Save(ctx, ownerOf(c), body)
	if errors.Is(err, attach.ErrTooLarge) {
		return errAttachmentTooLarge
	}
	if err != nil {
		return err
	}
	pr.upload = u
	return nil
}

func ownerOf(c caller) attach.Owner {
	return attach.Owner{UserID: c.id.UserID(), Addr: c.addr}
}

// attachTo puts pr's attachment on m: an uploaded file, or a link.
func (h *Handler) attachTo(m *store.Message, pr *publishRequest, now int64) {
	switch {
	case pr.upload != nil:
		name := safeFileName(pr.filename)
		if name == "" {
			name = "attachment." + pr.upload.Ext
		}
		expires := now + int64(h.attach.Limits().AttachmentExpiry/time.Second)
		if m.Expires != 0 && m.Expires < expires {
			expires = m.Expires // never longer than the topic keeps the message
		}
		m.Attachment = &store.Attachment{Name: name, Type: pr.upload.Type, Size: pr.upload.Size, Expires: expires,
			FileID: pr.upload.Key, Link: pr.upload.ID, Ext: pr.upload.Ext}
		if m.Body == "" {
			m.Body = receivedFile + name
		}
	case pr.attachURL != "":
		name := safeFileName(pr.filename)
		if name == "" {
			name = linkName(pr.attachURL)
		}
		m.Attachment = &store.Attachment{Name: name, URL: pr.attachURL}
	}
}

// commitUpload records the uploaded file for m.
func (h *Handler) commitUpload(ctx context.Context, c caller, m *store.Message, pr *publishRequest) error {
	if pr.upload == nil {
		return nil
	}
	if err := h.attach.Commit(ctx, pr.upload, ownerOf(c), m.TopicID, m.ID, m.Attachment.Name, m.Attachment.Expires, pr.cache); err != nil {
		return err
	}
	pr.committed = true
	return nil
}

// validAttachURL: an absolute http or https URL, as ntfy requires.
func validAttachURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// linkName is the file name ntfy gives a link: the last part of its path,
// or "attachment".
func linkName(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return "attachment"
	}
	if name := safeFileName(path.Base(u.Path)); name != "" && name != "." && name != "/" {
		return name
	}
	return "attachment"
}

// safeFileName keeps a publisher's file name to printable characters
// without path separators, at most maxFileName bytes and its ending kept.
func safeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.TrimSpace(s)
	if len(s) <= maxFileName {
		return s
	}
	// Shortened at a character, with "…" before the ending, which stays
	// (docs/specs/T3.md, D12).
	if ext := path.Ext(s); len(ext) > 1 && len(ext) <= 16 {
		return shorten.Bytes(strings.TrimSuffix(s, ext), maxFileName-len(ext)) + ext
	}
	return shorten.Bytes(s, maxFileName)
}

// publicBase is the address file links are made with: the stored public
// address, else the address this request came to.
func (h *Handler) publicBase(r *http.Request) string {
	if h.settings != nil {
		if b := h.settings.Get().BaseURL; b != "" {
			return b
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
