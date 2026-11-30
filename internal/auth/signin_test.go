// SPDX-License-Identifier: AGPL-3.0-only

package auth

// Failed sign-ins (docs/specs/T3.md, A1): bad tokens and wrong passwords
// are counted apart.

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestFailureLimitRefusesEvenGoodCredentials(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tok := e.token(NewToken{UserID: e.member.ID, Name: "ci", Read: true, Publish: true})
	e.lim.max = 2
	for range 2 {
		_, _ = e.ntfy(basic("OPS", "wrong-password"), "")
	}
	var le *LimitError
	if _, err := e.ntfy(basic("ops", "admin-password"), ""); !errors.As(err, &le) {
		t.Fatalf("good password after the limit: %v, want LimitError", err)
	}
	if _, err := e.svc.Login(ctx, "Ops", "admin-password", addr); !errors.As(err, &le) {
		t.Fatalf("login after the limit: %v", err)
	}
	if err := e.svc.VerifyPassword(ctx, e.admin, "admin-password", addr); !errors.As(err, &le) {
		t.Fatalf("current password after the limit: %v", err)
	}
	// As in ntfy, the address's tokens wait too.
	if _, err := e.ntfy("Bearer "+tok, ""); !errors.As(err, &le) {
		t.Fatalf("token after the limit: %v, want LimitError", err)
	}
	// Another name's password does not (docs/specs/T3.md, item 1).
	if _, err := e.svc.Login(ctx, "ann", "member-password", addr); err != nil {
		t.Fatalf("another user name at the address: %v", err)
	}
	if id, err := e.ntfy("", ""); err != nil || !id.Anonymous() {
		t.Fatalf("no credentials must still work: %v", err)
	}
	other := netip.MustParseAddr("198.51.100.1")
	if _, err := e.svc.Login(ctx, "ops", "admin-password", other); err != nil {
		t.Fatalf("another address is not limited: %v", err)
	}
}

// Bad tokens pause the address's tokens, never a password.
func TestBadTokensCountApartFromPasswords(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tok := e.token(NewToken{UserID: e.admin.ID, Name: "ci", Read: true, Publish: true})
	e.lim.max = 2
	for _, h := range []string{"Bearer tk_" + strings.Repeat("x", 29), "Basic !!!"} { // a bad token, unreadable credentials
		if _, err := e.ntfy(h, ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("%s: %v", h, err)
		}
	}
	var le *LimitError
	if _, err := e.ntfy("Bearer "+tok, ""); !errors.As(err, &le) {
		t.Fatalf("good token after the limit: %v, want LimitError", err)
	}
	if _, err := e.ntfy(basic("", tok), ""); !errors.As(err, &le) {
		t.Fatalf("good token as Basic after the limit: %v, want LimitError", err)
	}
	if id, err := e.ntfy(basic("ops", "admin-password"), ""); err != nil || id.UserID() != e.admin.ID {
		t.Fatalf("password after bad tokens: %v", err)
	}
	if _, err := e.svc.Login(ctx, "ops", "admin-password", addr); err != nil {
		t.Fatalf("login after bad tokens: %v", err)
	}
}
