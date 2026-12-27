package session

import (
	"errors"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/logger"
)

type flakyRunStore struct {
	RunStore
	failRemaining int
	events        []RunEvent
}

func (s *flakyRunStore) AppendRunEvents(events []RunEvent) error {
	if s.failRemaining > 0 {
		s.failRemaining--
		return errors.New("append failed")
	}
	s.events = append(s.events, events...)
	return nil
}

func TestRecorderRetriesFailedRunEventFlushInOrder(t *testing.T) {
	store := &flakyRunStore{failRemaining: 1}
	rec := NewRecorder(nil, logger.New(logger.LevelDebug, discardHandler{}))
	rec.runs = store

	for _, n := range []int{1, 2, 3} {
		rec.appendRunEventForRun("run-1", "sess-1", "a1", "", AgentEventInput, map[string]any{"n": n})
	}
	rec.flushEvents()

	if len(store.events) != 0 {
		t.Fatalf("events appended while store failing: %+v", store.events)
	}
	if len(rec.events) != 3 {
		t.Fatalf("pending events = %d, want 3", len(rec.events))
	}

	rec.appendRunEventForRun("run-1", "sess-1", "a1", "", AgentEventToken, map[string]any{"n": 4})
	rec.flushEvents()
	rec.flushEvents()

	if len(rec.events) != 0 {
		t.Fatalf("pending events after successful flush = %d, want 0", len(rec.events))
	}
	if len(store.events) != 4 {
		t.Fatalf("appended events = %d, want 4: %+v", len(store.events), store.events)
	}
	for i, e := range store.events {
		var data struct {
			N int `json:"n"`
		}
		if err := json.Unmarshal(e.Data, &data); err != nil {
			t.Fatal(err)
		}
		if data.N != i+1 {
			t.Fatalf("event %d has n=%d, want %d", i, data.N, i+1)
		}
	}
}
