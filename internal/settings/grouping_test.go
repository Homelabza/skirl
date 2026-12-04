// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// The admin's default grouping of repeats for new topics (RC7): on, 15
// minutes, until changed; kept in the database; the quiet time 5 to 60.
func TestDefaultGroupingIsKeptAndChecked(t *testing.T) {
	ctx := context.Background()
	st, ws := openStore(t)
	l, err := Load(ctx, st, ws, Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g := l.Get().Grouping; g != store.DefaultGrouping {
		t.Fatalf("built in: %+v", g)
	}
	d := l.Get().Defaults
	for _, quiet := range []int{0, 4, 61} {
		d.Grouping = store.Grouping{Repeats: true, QuietMinutes: quiet}
		if err := l.SetDefaults(ctx, d, "test"); !errors.Is(err, ErrGroupQuiet) {
			t.Errorf("quiet %d: %v", quiet, err)
		}
	}
	d.Grouping = store.Grouping{Repeats: false, QuietMinutes: 30}
	if err := l.SetDefaults(ctx, d, "test"); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.Settings(ctx, ws, "topics.")
	if rows[KeyDefaultGroupRepeats] != "false" || rows[KeyDefaultGroupQuiet] != "30" {
		t.Fatalf("stored %v", rows)
	}
	again, err := Load(ctx, st, ws, Overrides{}, nil)
	if err != nil || again.Get().Grouping != d.Grouping {
		t.Fatalf("after a restart: %+v %v", again.Get().Grouping, err)
	}
	// A value that is not one is not taken quietly.
	if err := st.SetSetting(ctx, ws, KeyDefaultGroupQuiet, "90"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(ctx, st, ws, Overrides{}, nil); !errors.Is(err, ErrGroupQuiet) {
		t.Fatalf("a stored quiet time of 90: %v", err)
	}
}
