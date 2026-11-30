// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"fmt"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/store"
)

// Settings holding the VAPID key pair. Losing them invalidates every
// device's subscription: browsers subscribed with the public key. They can
// be replaced on purpose (rotate.go), which devices follow.
const (
	SettingPrivateKey = store.SettingPushPrivate
	SettingPublicKey  = store.SettingPushPublic
)

// LoadKeys returns the workspace's VAPID key pair, generating it on first
// start. EnsureSettings stores it only if it is still absent, so two
// processes starting at once agree on one pair.
func LoadKeys(ctx context.Context, st store.SettingStore, workspaceID int64) (*webpush.VAPIDKeys, error) {
	rows, err := st.Settings(ctx, workspaceID, "push.vapid_")
	if err != nil {
		return nil, fmt.Errorf("push keys: %w", err)
	}
	if rows[SettingPrivateKey] == "" {
		k, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return nil, fmt.Errorf("push keys: %w", err)
		}
		pem, err := pemOf(k)
		if err != nil {
			return nil, err
		}
		if err := st.EnsureSettings(ctx, workspaceID, map[string]string{
			SettingPrivateKey: pem, SettingPublicKey: k.PublicKeyString(),
		}); err != nil {
			return nil, fmt.Errorf("push keys: %w", err)
		}
		if rows, err = st.Settings(ctx, workspaceID, "push.vapid_"); err != nil {
			return nil, fmt.Errorf("push keys: %w", err)
		}
	}
	k, err := parsePEM(rows[SettingPrivateKey], SettingPrivateKey)
	if err != nil {
		return nil, err
	}
	if pub := rows[SettingPublicKey]; pub != k.PublicKeyString() {
		// Derived from the private key; a stale or missing copy is corrected.
		if err := st.SetSetting(ctx, workspaceID, SettingPublicKey, k.PublicKeyString()); err != nil {
			return nil, fmt.Errorf("push keys: %w", err)
		}
	}
	return k, nil
}
