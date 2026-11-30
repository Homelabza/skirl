// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/homelabza/skirl/internal/durations"
)

// Sign-in settings (docs/specs/SEC2.md, lock after inactivity), edited in
// Admin → Settings → Sign-in.
const (
	// KeySignInLockAfter is "Lock after" in seconds: how long a session in
	// a browser tab may go without use before Skirl asks for the password
	// again, the longest anyone may choose for themselves. 0 is never, the
	// default, so no working install changes. The installed app never
	// locks, whatever this says.
	KeySignInLockAfter = "signin.lock_after"
)

// ErrSignIn: "Lock after" is not one of the choices.
var ErrSignIn = errors.New("sign-in settings: lock after must be never, 15 minutes, 1 hour, 8 hours, 1 day or 7 days")

// SignIn are the sign-in settings.
type SignIn struct {
	// LockAfter: 0 is never.
	LockAfter time.Duration
}

// LockChoices are what "Lock after" may be besides never (as the auth
// package offers them).
var LockChoices = []time.Duration{15 * time.Minute, time.Hour, 8 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// CheckSignIn validates the sign-in settings.
func CheckSignIn(s SignIn) error {
	if s.LockAfter == 0 {
		return nil
	}
	for _, c := range LockChoices {
		if s.LockAfter == c {
			return nil
		}
	}
	return ErrSignIn
}

func (s *SignIn) read(rows map[string]string) error {
	v, ok := rows[KeySignInLockAfter]
	if !ok {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || CheckSignIn(SignIn{LockAfter: time.Duration(n) * time.Second}) != nil {
		return fmt.Errorf("setting %s %q: %w", KeySignInLockAfter, v, ErrSignIn)
	}
	s.LockAfter = time.Duration(n) * time.Second
	return nil
}

// SetSignIn stores the sign-in settings; they apply at once (an open tab
// learns of a shorter lock at its next request; an open stream is checked
// again at once, internal/api/streams_access.go).
func (l *Live) SetSignIn(ctx context.Context, s SignIn, by string) error {
	if err := CheckSignIn(s); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.save(ctx, map[string]string{KeySignInLockAfter: strconv.FormatInt(int64(s.LockAfter/time.Second), 10)}); err != nil {
		return err
	}
	l.stored.SignIn = s
	l.publish()
	lockAfter := "never"
	if s.LockAfter > 0 {
		lockAfter = durations.Format(s.LockAfter) // "15 minutes", not Go's "15m0s"
	}
	l.log.Info("sign-in settings changed", "lock_after", lockAfter, "by", by)
	return nil
}
