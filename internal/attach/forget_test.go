// SPDX-License-Identifier: AGPL-3.0-only

package attach

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// Deleting a person keeps their files (docs/specs/T3.md, item 13), and
// what those hold counts against nobody's allowance: not the next person.
// The server's total still counts them.
func TestDeletedSenderFilesStayAndCountForNobody(t *testing.T) {
	f := newFixture(t, func(m *settings.Messages) { m.VisitorSizeLimit = 100 << 10; m.TotalSizeLimit = 250 << 10 })
	ctx := context.Background()
	admin := store.User{WorkspaceID: f.ws, Username: "ops", PasswordHash: "h", Role: store.RoleAdmin, CreatedAt: 1}
	if err := f.st.CreateUser(ctx, &admin); err != nil {
		t.Fatal(err)
	}
	ben := store.User{WorkspaceID: f.ws, Username: "ben", PasswordHash: "h", Role: store.RoleMember, CreatedAt: 1}
	if err := f.st.CreateUser(ctx, &ben); err != nil {
		t.Fatal(err)
	}
	up := f.store(t, Owner{UserID: ben.ID}, make([]byte, 90<<10)) // ben's allowance is nearly used
	if err := f.st.DeleteUser(ctx, f.ws, ben.ID); err != nil {
		t.Fatal(err)
	}
	f.s.Forget(ben.ID)
	// The next person gets an id of their own (ids are never given twice,
	// docs/specs/T4.md): their allowance is all theirs, before the hourly
	// sweep as after it.
	cat := store.User{WorkspaceID: f.ws, Username: "cat", PasswordHash: "h", Role: store.RoleMember, CreatedAt: 1}
	if err := f.st.CreateUser(ctx, &cat); err != nil {
		t.Fatal(err)
	}
	if cat.ID == ben.ID {
		t.Fatalf("cat was given ben's id %d", ben.ID)
	}
	if _, err := f.s.Save(ctx, Owner{UserID: cat.ID}, bytes.NewReader(make([]byte, 90<<10))); err != nil {
		t.Fatalf("cat's first file: %v", err)
	}
	// The server's total still holds ben's file: three of 90 KB are over 250 KB.
	if _, err := f.s.Save(ctx, Owner{UserID: admin.ID}, bytes.NewReader(make([]byte, 90<<10))); err == nil {
		t.Fatal("the server's total forgot ben's file")
	}
	// The file stays, through the sweep, until it expires.
	f.clock.add(2 * time.Hour)
	if err := f.s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Open(ctx, up.ID); err != nil {
		t.Fatalf("ben's file after ben was deleted: %v", err)
	}
}
