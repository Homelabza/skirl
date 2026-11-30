// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// setupToken is what the server knows of the setup token at start
// (docs/specs/SEC2.md, AUTH4; docs/specs/SEC3.md, B3).
type setupToken struct {
	// hash is the token's hash while the first admin may still be made,
	// nil once anyone has had an account.
	hash []byte
	// made is the token this start made, to be printed once by Run; ""
	// otherwise. Nothing else ever holds it.
	made string
}

// prepareSetup decides the setup token: none once anyone has had an
// account (the step is closed for good, and a token kept from before is
// forgotten); else SKIRL_SETUP_TOKEN, refused when it is no secret; else a
// new one at every start, whose hash alone is stored (SEC3, B3). The one
// an earlier start printed stops working then: it is never shown again,
// so a lost log line is mended by starting Skirl again.
func prepareSetup(ctx context.Context, st store.Store, ws int64, fromEnv string, now time.Time) (setupToken, error) {
	n, err := st.CountUsers(ctx, ws)
	if err != nil {
		return setupToken{}, fmt.Errorf("setup token: %w", err)
	}
	rows, err := st.Settings(ctx, ws, "setup.")
	if err != nil {
		return setupToken{}, fmt.Errorf("setup token: %w", err)
	}
	// forget drops the hash of a token an earlier start made.
	forget := func() error {
		if rows[settings.KeySetupTokenHash] == "" {
			return nil
		}
		if err := st.SetSetting(ctx, ws, settings.KeySetupTokenHash, ""); err != nil {
			return fmt.Errorf("setup token: %w", err)
		}
		return nil
	}
	_, closed := rows[settings.KeySetupClosed]
	if n > 0 || closed {
		return setupToken{}, forget()
	}
	if fromEnv != "" {
		if err := auth.CheckSetupToken(fromEnv); err != nil {
			return setupToken{}, err
		}
		// A token an earlier start made is not the one in use.
		return setupToken{hash: auth.HashSetupToken(fromEnv)}, forget()
	}
	tok := auth.NewSetupToken()
	hash := auth.HashSetupToken(tok)
	for k, v := range map[string]string{settings.KeySetupTokenHash: hex.EncodeToString(hash), settings.KeySetupTokenAt: strconv.FormatInt(now.Unix(), 10)} {
		if err := st.SetSetting(ctx, ws, k, v); err != nil {
			return setupToken{}, fmt.Errorf("setup token: %w", err)
		}
	}
	return setupToken{hash: hash, made: tok}, nil
}

// logSetup says, once the server listens, how the first admin is made.
// A token this start made is printed here, this once, on one line that
// says what it is for.
func logSetup(log *slog.Logger, t setupToken, fromEnv bool) {
	switch {
	case t.hash == nil:
	case t.made != "":
		log.Warn("no admin account yet: the setup wizard asks for this setup token before it creates one; each start makes a new one until then, and only the newest works (or create the admin on this machine: skirl user add --admin)",
			"setup_token", t.made)
	case fromEnv:
		log.Warn("no admin account yet: the setup wizard asks for the setup token in SKIRL_SETUP_TOKEN (or create the admin on this machine: skirl user add --admin)")
	}
}
