package board

import (
	"path/filepath"
	"testing"
	"time"
)

func TestTheFeedOutlivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "activity.json")
	now := time.Now()
	one := &Live{}
	if err := one.Remember(path); err != nil {
		t.Fatal(err)
	}
	if days, saved := one.KeepDays(); days != DefaultDays || !saved {
		t.Errorf("at first: %d days, saved %v", days, saved)
	}
	one.feed = addEvents(nil, []Event{
		{Time: now.AddDate(0, 0, -20), Kind: "commit", Text: "old"},
		{Time: now, Kind: "doc-changed", Repo: "r", Doc: "a.md", Text: "new"},
	}, &one.lastID, MaxKept)
	if err := one.save(); err != nil {
		t.Fatal(err)
	}

	two := &Live{}
	if err := two.Remember(path); err != nil {
		t.Fatal(err)
	}
	if len(two.feed) != 2 || two.feed[0].Text != "new" || two.lastID != 2 {
		t.Fatalf("after a restart: %+v", two.feed)
	}
	// an edit that goes on after the restart is still one event
	two.feed = addEvents(two.feed, []Event{{Time: now.Add(time.Minute), Kind: "doc-changed", Repo: "r", Doc: "a.md"}}, &two.lastID, MaxKept)
	if len(two.feed) != 2 {
		t.Errorf("the same edit became %d events", len(two.feed))
	}
	if two.SetKeepDays(8) == nil {
		t.Error("8 days isn't a choice")
	}
	if err := two.SetKeepDays(7); err != nil || len(two.feed) != 1 {
		t.Errorf("7 days: %v, %d events", err, len(two.feed))
	}

	three := &Live{}
	if err := three.Remember(path); err != nil {
		t.Fatal(err)
	}
	if days, _ := three.KeepDays(); days != 7 || len(three.feed) != 1 {
		t.Errorf("the choice wasn't kept: %d days, %d events", days, len(three.feed))
	}
	if !three.expire(now.AddDate(0, 0, 8)) || len(three.feed) != 0 {
		t.Error("an event outlived its days")
	}
}
