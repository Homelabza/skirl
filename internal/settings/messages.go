// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Message settings (docs/specs/M6b.md): attachments, scheduled delivery and
// pictures from other sites, edited in Admin → Settings.
const (
	KeyFileSizeLimit     = "messages.attachment_file_size_limit"
	KeyTotalSizeLimit    = "messages.attachment_total_size_limit"
	KeyVisitorSizeLimit  = "messages.attachment_visitor_size_limit"
	KeyVisitorDailyBytes = "messages.attachment_visitor_daily_download"
	KeyAttachmentExpiry  = "messages.attachment_expiry_hours"
	KeyMaxDelay          = "messages.max_delay_hours"
	KeyExternalImages    = "messages.load_external_images"
)

// ErrMessages: a limit that is not a positive number, or out of range.
var ErrMessages = errors.New("message settings: sizes are bytes above 0; the attachment expiry is 1 to 87600 hours; the longest delay 1 to 720 hours")

// Messages are the limits and choices for message features.
type Messages struct {
	FileSizeLimit     int64 // bytes per file
	TotalSizeLimit    int64 // bytes for the whole server
	VisitorSizeLimit  int64 // bytes of unexpired files per visitor
	VisitorDailyBytes int64 // bytes a visitor may download per day
	// AttachmentExpiry is how long a file is kept (never longer than its
	// topic keeps the message). ntfy's default is 3 hours; Skirl keeps
	// messages for 30 days, so it keeps files for 7.
	AttachmentExpiry time.Duration
	MaxDelay         time.Duration // the longest scheduled delivery
	// ExternalImages lets readers' browsers load publisher icons and images
	// from other sites (https only).
	ExternalImages bool
}

// DefaultMessages are the values before an admin changes them.
func DefaultMessages() Messages {
	return Messages{
		FileSizeLimit: 15 << 20, TotalSizeLimit: 5 << 30, VisitorSizeLimit: 100 << 20, VisitorDailyBytes: 500 << 20,
		AttachmentExpiry: 7 * 24 * time.Hour, MaxDelay: 3 * 24 * time.Hour,
	}
}

// CheckMessages validates message settings.
func CheckMessages(m Messages) error {
	if m.FileSizeLimit <= 0 || m.TotalSizeLimit <= 0 || m.VisitorSizeLimit <= 0 || m.VisitorDailyBytes <= 0 ||
		m.AttachmentExpiry < time.Hour || m.AttachmentExpiry > 87600*time.Hour || m.AttachmentExpiry%time.Hour != 0 ||
		m.MaxDelay < time.Hour || m.MaxDelay > 720*time.Hour || m.MaxDelay%time.Hour != 0 {
		return ErrMessages
	}
	return nil
}

func (m *Messages) read(rows map[string]string) error {
	ints := map[string]*int64{KeyFileSizeLimit: &m.FileSizeLimit, KeyTotalSizeLimit: &m.TotalSizeLimit,
		KeyVisitorSizeLimit: &m.VisitorSizeLimit, KeyVisitorDailyBytes: &m.VisitorDailyBytes}
	for k, dst := range ints {
		if s, ok := rows[k]; ok {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return fmt.Errorf("setting %s %q: %w", k, s, err)
			}
			*dst = n
		}
	}
	hours := map[string]*time.Duration{KeyAttachmentExpiry: &m.AttachmentExpiry, KeyMaxDelay: &m.MaxDelay}
	for k, dst := range hours {
		if s, ok := rows[k]; ok {
			n, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("setting %s %q: %w", k, s, err)
			}
			*dst = time.Duration(n) * time.Hour
		}
	}
	if s, ok := rows[KeyExternalImages]; ok {
		m.ExternalImages = s == "true"
	}
	return nil
}

// SetMessages stores the message settings; they apply at once.
func (l *Live) SetMessages(ctx context.Context, m Messages, by string) error {
	if err := CheckMessages(m); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	rows := map[string]string{
		KeyFileSizeLimit: strconv.FormatInt(m.FileSizeLimit, 10), KeyTotalSizeLimit: strconv.FormatInt(m.TotalSizeLimit, 10),
		KeyVisitorSizeLimit: strconv.FormatInt(m.VisitorSizeLimit, 10), KeyVisitorDailyBytes: strconv.FormatInt(m.VisitorDailyBytes, 10),
		KeyAttachmentExpiry: strconv.Itoa(int(m.AttachmentExpiry / time.Hour)), KeyMaxDelay: strconv.Itoa(int(m.MaxDelay / time.Hour)),
		KeyExternalImages: strconv.FormatBool(m.ExternalImages),
	}
	if err := l.save(ctx, rows); err != nil {
		return err
	}
	l.stored.Messages = m
	l.publish()
	l.log.Info("message settings changed", "file_size_limit", m.FileSizeLimit, "total_size_limit", m.TotalSizeLimit,
		"visitor_size_limit", m.VisitorSizeLimit, "visitor_daily_download", m.VisitorDailyBytes,
		"attachment_expiry", m.AttachmentExpiry, "max_delay", m.MaxDelay, "external_images", m.ExternalImages, "by", by)
	return nil
}
