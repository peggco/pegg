package tui

import (
	"testing"
	"time"

	"github.com/peggco/pegg/internal/tui/components"
)

func TestNoticeDurationGivesReadableTime(t *testing.T) {
	if d := noticeDuration(components.NoticeError, "boom"); d < 10*time.Second {
		t.Fatalf("short error duration = %s, want at least 10s", d)
	}
	short := noticeDuration(components.NoticeWarning, "short")
	longText := "a long error message that needs more reading time than a tiny one"
	long := noticeDuration(components.NoticeWarning, longText)
	if long <= short || long > short+4500*time.Millisecond {
		t.Fatalf("long warning duration = %s, short = %s", long, short)
	}
	if d := noticeDuration(components.NoticeInfo, "info"); d < 4500*time.Millisecond {
		t.Fatalf("info duration = %s, want at least 4.5s", d)
	}
}

func TestNoticeCenterDedupesUpdatesAndDismisses(t *testing.T) {
	changed := 0
	c := newNoticeCenter(func() { changed++ })
	t.Cleanup(c.Close)

	c.Push(components.NoticeError, "first failure", "retry")
	c.Push(components.NoticeError, "second failure", "retry")
	snap := c.Snapshot()
	if len(snap) != 1 || snap[0].Text != "second failure" {
		t.Fatalf("deduped notices = %+v, want only second failure", snap)
	}
	id := snap[0].ID
	c.DismissKey("retry")
	if len(c.Snapshot()) != 0 {
		t.Fatal("DismissKey left the notice active")
	}
	c.Push(components.NoticeWarning, "warning", "")
	item := c.Snapshot()[0]
	if item.ID == id {
		t.Fatal("new notice reused a dismissed id")
	}
	c.Dismiss(item.ID)
	if len(c.Snapshot()) != 0 {
		t.Fatal("Dismiss left the notice active")
	}
	if changed < 5 {
		t.Fatalf("onChange called %d times, want at least 5", changed)
	}
}
