// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"testing"
)

// docs/help/listen.md: what was caught is deleted when a template is saved
// from it, on Forget, "or 24 hours after it arrived" (SEC3, the review's
// claims table). TestSEC1_DATA2_ForgottenCaptureStaysInDatabaseFile backs
// Forget (and saving, which forgets); this is the day's pruning: the body
// older than a day goes, from the tables and from the database files, and
// a younger one stays.
func TestCaptureIsDeletedADayAfterItArrived(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	ws, err := s.DefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topic, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "hooks", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	const now = 1_000_000
	if err := s.StartCapture(ctx, topic.ID, now+900, 0); err != nil {
		t.Fatal(err)
	}
	const old, young = "made-up-day-old-capture-secret-0001", "made-up-young-capture-secret-00002"
	for _, c := range []struct {
		at     int64
		secret string
	}{{now - CaptureTTL - 1, old}, {now - CaptureTTL + 60, young}} {
		if kept, err := s.AddCaptured(ctx, topic.ID, c.at, "application/json", []byte(`{"api_key":"`+c.secret+`"}`)); err != nil || !kept {
			t.Fatalf("AddCaptured: %v %v", kept, err)
		}
	}
	// What the server's pruning runs (internal/server, every few minutes).
	if n, err := s.DeleteOldCaptures(ctx, now-CaptureTTL, now); err != nil || n != 1 {
		t.Fatalf("DeleteOldCaptures = %d, %v", n, err)
	}
	if _, caught, err := s.Capture(ctx, topic.ID); err != nil || len(caught) != 1 {
		t.Fatalf("after a day: %d bodies, %v", len(caught), err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if in := fileHolds(t, old, path, path+"-wal", path+"-shm"); len(in) > 0 {
		t.Errorf("a capture deleted after a day (%q) is still in %v", old, in)
	}
	if in := fileHolds(t, young, path); len(in) == 0 {
		t.Errorf("the younger capture is not in the database (the check finds nothing?)")
	}
}
