// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/store"
)

// Replacing the push key pair (SEC3 DEV3). The private key is in the
// database in clear, so a copy of the database or of a backup lets its
// holder push to every device as Skirl. Replacing the pair ends that, once
// each device has made a new subscription with the new public key:
//
//   - RotateKeys makes a new pair current and keeps the old one as the
//     previous, for the devices still on it. Skirl signs their pushes with
//     it until they move (a push service takes a push only signed with the
//     key the subscription was made with).
//   - Each push to such a device says so (Data.Move). Its service worker
//     asks this server for the current key with the receipt token of that
//     push (MoveKey), subscribes again with it, and sends the new
//     subscription with the same token (Move). The token is inside the
//     encrypted push, so only the device has it, and a push someone forged
//     with the leaked key carries none this server knows: its worker gets
//     no key. Opening Skirl on the device moves it too (the page compares
//     its subscription's key with the server's).
//   - Once no device is on the previous pair, it is deleted. A second
//     replacement before every device moved leaves those still on the
//     first with no key to reach them: they turn failing and have to turn
//     notifications on again.

// ReasonOldKey is a device whose subscription was made with a push key
// this server no longer has.
const ReasonOldKey = "made with a push key this server no longer has"

// moveWindow is how long a push's receipt token can move its device: the
// longest a push service keeps a push.
const moveWindow = maxTTL

// ErrNoMove: the token is not one of a push to a device that has to move.
var ErrNoMove = errors.New("push: nothing to move")

// keysFor is the pair to sign a push to d with, and whether d has to move
// to the current one; nil when the server has no key d can be reached
// with.
func (s *Service) keysFor(d store.Device) (*webpush.VAPIDKeys, bool) {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	switch {
	case d.VAPIDKey == "" || d.VAPIDKey == s.cur.PublicKeyString():
		return s.cur, false
	case s.prev != nil && d.VAPIDKey == s.prev.PublicKeyString():
		return s.prev, true
	}
	return nil, false
}

// PreviousKey is the public key devices may still be on ("" for none).
func (s *Service) PreviousKey() string {
	if s == nil {
		return ""
	}
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	if s.prev == nil {
		return ""
	}
	return s.prev.PublicKeyString()
}

// KnownKey reports whether a subscription made with the public key can be
// pushed to: the current key or the previous one.
func (s *Service) KnownKey(public string) bool {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return public == s.cur.PublicKeyString() || (s.prev != nil && public == s.prev.PublicKeyString())
}

// Rotation is what replacing the pair did.
type Rotation struct {
	// Moving counts the devices still on the previous pair; Gone those
	// that were still on the one before it and now cannot be reached.
	Moving, Gone int
	At           int64
}

// RotateKeys replaces the push key pair.
func (s *Service) RotateKeys(ctx context.Context) (Rotation, error) {
	k, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return Rotation{}, fmt.Errorf("push keys: %w", err)
	}
	pem, err := pemOf(k)
	if err != nil {
		return Rotation{}, err
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	now := s.clock.Now().Unix()
	gone, err := s.cfg.Store.RotatePushKeys(ctx, s.cfg.WorkspaceID, pem, k.PublicKeyString(), ReasonOldKey, now)
	if err != nil {
		return Rotation{}, fmt.Errorf("push keys: %w", err)
	}
	s.prev, s.cur = s.cur, k
	s.log.Warn("the push key pair was replaced; devices move to the new one with their next notification", "devices_gone", gone)
	moving, err := s.retireLocked(ctx)
	if err != nil {
		return Rotation{}, err
	}
	return Rotation{Moving: moving, Gone: gone, At: now}, nil
}

// retireLocked deletes the previous pair once no device is on it, and
// returns how many still are. keyMu is held.
func (s *Service) retireLocked(ctx context.Context) (int, error) {
	if s.prev == nil {
		return 0, nil
	}
	n, err := s.cfg.Store.DevicesOnKey(ctx, s.cfg.WorkspaceID, s.prev.PublicKeyString())
	if err != nil || n > 0 {
		return n, err
	}
	ok, err := s.cfg.Store.RetirePushKey(ctx, s.cfg.WorkspaceID)
	if err != nil {
		return 0, err
	}
	if ok {
		s.prev = nil
		s.log.Info("every device moved to the new push key; the old pair was deleted")
	}
	return 0, nil
}

// moving is the device a receipt token was sent to, when that device has
// to move to the current key and the push is recent.
func (s *Service) moving(ctx context.Context, token string) (store.Device, error) {
	if s == nil || !validToken(token) {
		return store.Device{}, ErrNoMove
	}
	l, d, err := s.cfg.Store.DeviceByReceipt(ctx, HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return store.Device{}, ErrNoMove
	}
	if err != nil {
		return store.Device{}, err
	}
	if s.clock.Now().Unix()-l.CreatedAt > int64(moveWindow/time.Second) || d.SessionEnded(s.clock.Now().Unix()) {
		return store.Device{}, ErrNoMove
	}
	if _, move := s.keysFor(d); !move {
		return store.Device{}, ErrNoMove
	}
	return d, nil
}

// MoveKey is the public key the device a push's receipt token went to
// subscribes with to move; ErrNoMove when it has nothing to move.
func (s *Service) MoveKey(ctx context.Context, token string) (string, error) {
	if _, err := s.moving(ctx, token); err != nil {
		return "", err
	}
	return s.PublicKey(), nil
}

// Move gives the device a push's receipt token went to its new
// subscription, made with the current key: the same device, its history
// and its session kept. The endpoint and keys are checked as a
// registration's are.
func (s *Service) Move(ctx context.Context, token, endpoint, p256dh, auth string) (store.Device, error) {
	d, err := s.moving(ctx, token)
	if err != nil {
		return store.Device{}, err
	}
	if _, err := s.checkEP(endpoint); err != nil {
		return store.Device{}, err
	}
	if _, err := CheckKeys(p256dh, auth); err != nil {
		return store.Device{}, err
	}
	if err := s.cfg.Store.MoveDevice(ctx, d.ID, endpoint, p256dh, auth, s.PublicKey(), s.clock.Now().Unix()); err != nil {
		return store.Device{}, err
	}
	s.keyMu.Lock()
	_, err = s.retireLocked(ctx)
	s.keyMu.Unlock()
	if err != nil {
		s.log.Warn("could not delete the old push key pair", "err", err)
	}
	if s.cfg.DevicesChanged != nil {
		s.cfg.DevicesChanged(d.UserID)
	}
	return d, nil
}

// Retire deletes the previous pair if no device is on it any more (a
// device that moved by registering again from the page).
func (s *Service) Retire(ctx context.Context) {
	if s == nil {
		return
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if _, err := s.retireLocked(ctx); err != nil {
		s.log.Warn("could not delete the old push key pair", "err", err)
	}
}

// pemOf is the PKCS#8 PEM of a pair's private key, as the settings hold it.
func pemOf(k *webpush.VAPIDKeys) (string, error) {
	pemJSON, err := k.MarshalJSON() // a JSON string holding the PKCS#8 PEM
	if err != nil {
		return "", fmt.Errorf("push keys: %w", err)
	}
	var pem string
	if err := json.Unmarshal(pemJSON, &pem); err != nil {
		return "", fmt.Errorf("push keys: %w", err)
	}
	return pem, nil
}

// LoadPreviousKeys reads the previous pair, nil when there is none.
func LoadPreviousKeys(ctx context.Context, st store.SettingStore, workspaceID int64) (*webpush.VAPIDKeys, error) {
	rows, err := st.Settings(ctx, workspaceID, "push.vapid_")
	if err != nil {
		return nil, fmt.Errorf("push keys: %w", err)
	}
	pem := rows[store.SettingPushPreviousPrivate]
	if pem == "" {
		return nil, nil
	}
	return parsePEM(pem, store.SettingPushPreviousPrivate)
}

func parsePEM(pem, setting string) (*webpush.VAPIDKeys, error) {
	pemJSON, err := json.Marshal(pem)
	if err != nil {
		return nil, fmt.Errorf("push keys: %w", err)
	}
	var k webpush.VAPIDKeys
	if err := k.UnmarshalJSON(pemJSON); err != nil {
		// The error names the problem, never the key.
		return nil, fmt.Errorf("push keys: %s is not a P-256 private key in PEM: %w", setting, err)
	}
	return &k, nil
}
