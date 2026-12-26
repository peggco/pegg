package session

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
)

func newQueueTestStore(t *testing.T, kind string) Store {
	t.Helper()
	switch kind {
	case "sqlite":
		store, err := NewSQLiteStoreAt(filepath.Join(t.TempDir(), "sessions.db"))
		if err != nil {
			t.Fatal(err)
		}
		return store
	case "json":
		store, err := NewJSONStoreAt(filepath.Join(t.TempDir(), "sessions"))
		if err != nil {
			t.Fatal(err)
		}
		return store
	default:
		t.Fatalf("unknown store %q", kind)
		return nil
	}
}

func TestQueueFIFO(t *testing.T) {
	for _, kind := range []string{"sqlite", "json"} {
		t.Run(kind, func(t *testing.T) {
			store := newQueueTestStore(t, kind)
			t.Cleanup(func() { _ = store.Close() })
			bus := event.New()
			mgr := NewManager(store, bus, logger.New(logger.LevelError))
			sess, err := mgr.Create(CreateOptions{Provider: "p", Model: "m"})
			if err != nil {
				t.Fatal(err)
			}

			var events int
			if err := bus.Subscribe(TopicSessionQueue, func(SessionQueueChanged) { events++ }); err != nil {
				t.Fatal(err)
			}

			for _, text := range []string{"first", "second", "third"} {
				if _, err := mgr.Enqueue(sess.ID, QueueItem{
					Text:   text,
					Prompt: []byte(`[{"type":"text","text":"` + text + `"}]`),
				}); err != nil {
					t.Fatalf("enqueue %q: %v", text, err)
				}
			}
			if events != 3 {
				t.Fatalf("queue events after enqueue = %d, want 3", events)
			}

			items, err := mgr.Queue(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 3 {
				t.Fatalf("queue len = %d, want 3", len(items))
			}
			for i, want := range []string{"first", "second", "third"} {
				if items[i].Text != want {
					t.Fatalf("item %d = %q, want %q", i, items[i].Text, want)
				}
			}

			removed, err := mgr.RemoveQueued(sess.ID, items[1].ID)
			if err != nil {
				t.Fatal(err)
			}
			if removed.Text != "second" {
				t.Fatalf("removed = %q, want second", removed.Text)
			}
			if events != 4 {
				t.Fatalf("queue events after remove = %d, want 4", events)
			}

			for _, want := range []string{"first", "third"} {
				item, err := mgr.PopQueued(sess.ID)
				if err != nil {
					t.Fatal(err)
				}
				if item == nil || item.Text != want {
					t.Fatalf("popped = %#v, want %q", item, want)
				}
			}
			item, err := mgr.PopQueued(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if item != nil {
				t.Fatalf("expected empty queue, got %#v", item)
			}
			if events != 6 {
				t.Fatalf("queue events after pops = %d, want 6", events)
			}

			remaining, err := mgr.Queue(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(remaining) != 0 {
				t.Fatalf("remaining queue len = %d, want 0", len(remaining))
			}

			eventStore, ok := store.(SessionEventStore)
			if !ok {
				t.Fatalf("%s store does not implement SessionEventStore", kind)
			}
			sessionEvents, err := eventStore.SessionEvents(0, 100)
			if err != nil {
				t.Fatal(err)
			}
			queueEvents := 0
			for _, e := range sessionEvents {
				if e.Type == SessionEventQueue && e.SessionID == sess.ID {
					queueEvents++
				}
			}
			if queueEvents == 0 {
				t.Fatal("expected persisted queue session events")
			}
		})
	}
}

func TestClearQueueIfIdle(t *testing.T) {
	for _, kind := range []string{"sqlite", "json"} {
		t.Run(kind, func(t *testing.T) {
			store := newQueueTestStore(t, kind)
			t.Cleanup(func() { _ = store.Close() })
			bus := event.New()
			mgr := NewManager(store, bus, logger.New(logger.LevelError))
			sess, err := mgr.Create(CreateOptions{Provider: "p", Model: "m"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := mgr.Enqueue(sess.ID, QueueItem{Text: "stale"}); err != nil {
				t.Fatal(err)
			}

			runs, err := mgr.Runs()
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			if err := runs.CreateRun(Run{
				ID:            "run-1",
				SessionID:     sess.ID,
				State:         RunStateRunning,
				OwnerInstance: "test",
				StartedAt:     now,
				UpdatedAt:     now,
			}); err != nil {
				t.Fatal(err)
			}

			if err := mgr.ClearQueueIfIdle(sess.ID); err != nil {
				t.Fatal(err)
			}
			items, err := mgr.Queue(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 || items[0].Text != "stale" {
				t.Fatalf("queue while running = %#v, want [stale]", items)
			}

			if err := runs.FinishRun("run-1", RunStateDone, ""); err != nil {
				t.Fatal(err)
			}
			if err := mgr.ClearQueueIfIdle(sess.ID); err != nil {
				t.Fatal(err)
			}
			items, err = mgr.Queue(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 0 {
				t.Fatalf("queue after idle clear = %#v, want empty", items)
			}
		})
	}
}
