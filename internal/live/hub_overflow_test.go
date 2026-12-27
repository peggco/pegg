package live

import (
	"container/list"
	"testing"

	"github.com/peggco/pegg/internal/session"
)

func newOverflowSubscriber() (*Hub, *subscriber) {
	h := &Hub{}
	s := &subscriber{
		hub:          h,
		includeLocal: true,
		queue:        list.New(),
		tokens:       list.New(),
		out:          make(chan Event, 1),
		signal:       make(chan struct{}, 1),
		done:         make(chan struct{}),
	}
	return h, s
}

func overflowTokenEvent(seq int64) Event {
	return Event{
		Type:  EventRunEvent,
		Seq:   seq,
		Local: true,
		Journal: session.RunEvent{
			Type:      session.AgentEventToken,
			SessionID: "sess",
		},
	}
}

func overflowStructuralEvent(seq int64, typ string) Event {
	return Event{
		Type:  EventRunEvent,
		Seq:   seq,
		Local: true,
		Journal: session.RunEvent{
			Type:      typ,
			SessionID: "sess",
		},
	}
}

func queuedEvents(s *subscriber) []Event {
	out := make([]Event, 0, s.queue.Len())
	for e := s.queue.Front(); e != nil; e = e.Next() {
		out = append(out, e.Value.(*queuedEvent).event)
	}
	return out
}

func TestSubscriberOverflowPrefersEvictingTokenDeltas(t *testing.T) {
	hub, sub := newOverflowSubscriber()

	seq := int64(0)
	push := func(e Event) {
		seq++
		e.Seq = seq
		sub.push(e)
	}
	for i := 0; i < 50; i++ {
		push(overflowTokenEvent(0))
	}
	structural := []string{
		session.AgentEventToolCall,
		session.AgentEventToolResult,
		session.AgentEventFinished,
		session.AgentEventAsk,
		session.RunEventState,
	}
	for _, typ := range structural {
		push(overflowStructuralEvent(0, typ))
	}
	for i := 0; i < queueLimit+100; i++ {
		push(overflowTokenEvent(0))
	}

	events := queuedEvents(sub)
	if len(events) != queueLimit {
		t.Fatalf("queue len = %d, want %d", len(events), queueLimit)
	}
	if got := hub.DroppedEvents(); got != int64(155) {
		t.Fatalf("dropped events = %d, want 155", got)
	}
	if got := hub.DroppedStructuralEvents(); got != 0 {
		t.Fatalf("dropped structural events = %d, want 0", got)
	}

	seenStructural := make(map[string]bool)
	var lastSeq int64
	for i, e := range events {
		if e.Seq <= lastSeq {
			t.Fatalf("event %d seq=%d not ordered after %d", i, e.Seq, lastSeq)
		}
		lastSeq = e.Seq
		if isTokenDelta(e) {
			if e.Seq <= 50 {
				t.Fatalf("old token seq=%d survived overflow", e.Seq)
			}
			continue
		}
		seenStructural[e.Journal.Type] = true
	}
	for _, typ := range structural {
		if !seenStructural[typ] {
			t.Fatalf("structural event %q was evicted", typ)
		}
	}
}

func TestSubscriberOverflowRetainsStructuralQueue(t *testing.T) {
	hub, sub := newOverflowSubscriber()

	seq := int64(0)
	for i := 0; i < queueLimit; i++ {
		seq++
		sub.push(overflowStructuralEvent(seq, session.AgentEventToolResult))
	}
	seq++
	sub.push(overflowTokenEvent(seq))

	if got := sub.queue.Len(); got != queueLimit {
		t.Fatalf("queue len = %d, want %d after token when structural-only", got, queueLimit)
	}
	if got := hub.DroppedEvents(); got != 1 {
		t.Fatalf("dropped events = %d, want 1", got)
	}
	if got := hub.DroppedStructuralEvents(); got != 0 {
		t.Fatalf("dropped structural events = %d, want 0", got)
	}

	for i := 0; i < 10; i++ {
		seq++
		sub.push(overflowStructuralEvent(seq, session.AgentEventToolCall))
	}
	if got := sub.queue.Len(); got != queueLimit+10 {
		t.Fatalf("queue len = %d, want %d (structural events may grow past limit)", got, queueLimit+10)
	}

	events := queuedEvents(sub)
	var lastSeq int64
	for i, e := range events {
		if e.Seq <= lastSeq {
			t.Fatalf("event %d seq=%d not ordered after %d", i, e.Seq, lastSeq)
		}
		lastSeq = e.Seq
		if isTokenDelta(e) {
			t.Fatal("token event should have been dropped while structural queue was full")
		}
	}
}
