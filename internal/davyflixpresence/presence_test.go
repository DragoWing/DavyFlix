package davyflixpresence

import (
	"testing"
	"time"
)

func TestStoreOnlineSinceAndLeave(t *testing.T) {
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	s := New()
	s.now = func() time.Time { return now }

	s.Touch(Report{UserID: 1, DeviceID: "tv", Activity: "home", Label: "Op het startscherm", ProfileID: "p", ProfileName: "Davy"})
	now = now.Add(15 * time.Second)
	s.Touch(Report{UserID: 1, DeviceID: "tv", Activity: "home", Label: "Op het startscherm", ProfileID: "p"})
	got := s.Snapshot()
	if len(got) != 1 || !got[0].Online(now) {
		t.Fatalf("want one online entry, got %+v", got)
	}
	if !got[0].Since.Equal(now.Add(-15 * time.Second)) {
		t.Fatalf("an unchanged status keeps its start, got %v", got[0].Since)
	}
	if got[0].ProfileName != "Davy" {
		t.Fatalf("profile name is kept across heartbeats, got %q", got[0].ProfileName)
	}

	now = now.Add(5 * time.Second)
	s.Touch(Report{UserID: 1, DeviceID: "tv", Activity: "watching", Label: "Kijkt nu: Dune", ProfileID: "p"})
	if got := s.Snapshot()[0]; !got.Since.Equal(now) || got.Activity != "watching" {
		t.Fatalf("a new status starts now, got %+v", got)
	}

	s.Leave(1, "tv")
	if s.Snapshot()[0].Online(now) {
		t.Fatal("a device that left is offline at once")
	}

	s.Touch(Report{UserID: 2, DeviceID: "web", Activity: "nonsense"})
	now = now.Add(OnlineWindow + time.Second)
	for _, e := range s.Snapshot() {
		if e.Online(now) {
			t.Fatalf("no heartbeat for longer than the window is offline: %+v", e)
		}
		if e.UserID == 2 && e.Activity != "other" {
			t.Fatalf("unknown activity becomes other, got %q", e.Activity)
		}
	}
}
