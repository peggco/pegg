package session

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/utils/query"
)

func newBenchSQLiteStore(b *testing.B) *SQLiteStore {
	b.Helper()
	dbPath := filepath.Join(b.TempDir(), "sessions.db")
	s, err := NewSQLiteStoreAt(dbPath)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.db.Close() })
	return s
}

func benchSession(id string) Session {
	now := time.Now()
	return Session{
		ID:         id,
		Title:      "benchmark " + id,
		Provider:   "mock",
		Model:      "bench-model",
		Mode:       "build",
		ProjectDir: "/tmp/bench",
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

func BenchmarkSQLiteCreate(b *testing.B) {
	s := newBenchSQLiteStore(b)
	for i := 0; b.Loop(); i++ {
		if err := s.Create(benchSession(fmt.Sprintf("s-%d", i))); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteGet(b *testing.B) {
	s := newBenchSQLiteStore(b)
	if err := s.Create(benchSession("s1")); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := s.Get("s1"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteInsertMessage(b *testing.B) {
	s := newBenchSQLiteStore(b)
	if err := s.Create(benchSession("s1")); err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	for i := 0; b.Loop(); i++ {
		msg := Message{
			ID:        fmt.Sprintf("m-%d", i),
			SessionID: "s1",
			Seq:       i + 1,
			Role:      llm.RoleAssistant,
			Content:   strings.Repeat("assistant content ", 20),
			CreatedAt: now,
		}
		if err := s.InsertMessage(msg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteMessages100(b *testing.B) {
	s := newBenchSQLiteStore(b)
	if err := s.Create(benchSession("s1")); err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < 100; i++ {
		msg := Message{
			ID:        fmt.Sprintf("m-%d", i),
			SessionID: "s1",
			Seq:       i + 1,
			Role:      llm.RoleUser,
			Content:   strings.Repeat("message content ", 15),
			CreatedAt: now,
		}
		if err := s.InsertMessage(msg); err != nil {
			b.Fatal(err)
		}
	}

	for b.Loop() {
		msgs, err := s.Messages("s1")
		if err != nil {
			b.Fatal(err)
		}
		if len(msgs) != 100 {
			b.Fatalf("messages = %d, want 100", len(msgs))
		}
	}
}

func newBenchManager(b *testing.B) *Manager {
	b.Helper()
	store := newBenchSQLiteStore(b)
	mgr := NewManager(store, event.New(), logger.New(logger.LevelInfo, discardHandler{}))
	return mgr
}

func BenchmarkManagerCreate(b *testing.B) {
	mgr := newBenchManager(b)
	for b.Loop() {
		if _, err := mgr.Create(CreateOptions{Title: "bench", Provider: "mock", Model: "bench-model", ProjectDir: "/tmp/bench"}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkManagerAppendMessage(b *testing.B) {
	for _, tc := range []struct {
		name string
		seed int
	}{
		{name: "empty_session", seed: 0},
		{name: "hundred_existing", seed: 100},
	} {
		b.Run(tc.name, func(b *testing.B) {
			mgr := newBenchManager(b)
			sess, err := mgr.Create(CreateOptions{Title: "bench", Provider: "mock", Model: "bench-model", ProjectDir: "/tmp/bench"})
			if err != nil {
				b.Fatal(err)
			}
			for i := 0; i < tc.seed; i++ {
				if _, err := mgr.AppendMessage(sess.ID, llm.UserMessage("seed message")); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				if _, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage("benchmark reply")); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSQLiteAppendSessionEvent(b *testing.B) {
	s := newBenchSQLiteStore(b)
	for i := 0; b.Loop(); i++ {
		ev := SessionEvent{
			Type:      SessionEventUpdated,
			SessionID: "s1",
			Data:      []byte(`{"id":"s1","reason":"benchmark"}`),
			Origin:    "bench",
		}
		if err := s.AppendSessionEvent(ev); err != nil {
			b.Fatal(err)
		}
		_ = i
	}
}

func BenchmarkSQLiteSessionEventsPage(b *testing.B) {
	s := newBenchSQLiteStore(b)
	for i := 0; i < 200; i++ {
		ev := SessionEvent{
			Type:      SessionEventUpdated,
			SessionID: "s1",
			Data:      []byte(`{"id":"s1","reason":"benchmark"}`),
			Origin:    "bench",
		}
		if err := s.AppendSessionEvent(ev); err != nil {
			b.Fatal(err)
		}
	}

	for b.Loop() {
		events, err := s.SessionEvents(0, 100)
		if err != nil {
			b.Fatal(err)
		}
		if len(events) != 100 {
			b.Fatalf("events = %d, want 100", len(events))
		}
	}
}

func seedBenchSessions(b *testing.B, store *SQLiteStore, sessions, messagesPer int) {
	b.Helper()
	tx, err := store.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	sessStmt, err := tx.Prepare("INSERT INTO sessions (id, title, provider, model, reasoning_effort, mode, project_dir, parent_id, compaction_parent_id, archived_by_snapshot_id, is_subagent, created_at, updated_at, usage) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		b.Fatal(err)
	}
	msgStmt, err := tx.Prepare("INSERT INTO session_messages (id, session_id, seq, role, content, reasoning, name, tool_call_id, tool_calls, created_at, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		b.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := 0; i < sessions; i++ {
		id := fmt.Sprintf("s-%05d", i)
		updated := base.Add(time.Duration(i) * time.Millisecond)
		project := fmt.Sprintf("/projects/p%02d", i%10)
		if _, err := sessStmt.Exec(id, fmt.Sprintf("Session %d", i), "mock", "bench-model", "", "build", project, "", "", "", 0, updated, updated, `{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}`); err != nil {
			b.Fatal(err)
		}
		for m := 0; m < messagesPer; m++ {
			if _, err := msgStmt.Exec(fmt.Sprintf("%s-m-%03d", id, m), id, m+1, "user", `"hello world"`, "", "", "", "", updated, 0); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := sessStmt.Close(); err != nil {
		b.Fatal(err)
	}
	if err := msgStmt.Close(); err != nil {
		b.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
}

func benchSessionListQuery(project string) query.Query {
	filters := []query.Filter{
		MainSessionsFilter(),
		{Column: "compaction_parent_id", Operator: query.OpEqual, Value: ""},
	}
	if project != "" {
		filters = append(filters, query.Filter{Column: "project_dir", Operator: query.OpEqual, Value: project})
	}
	return query.Query{
		Page:         query.Page{Number: 1, Size: 200},
		Sort:         []query.Sort{{Column: "updated_at", Dir: query.Desc}},
		Filters:      filters,
		ExcludeEmpty: true,
	}
}

func BenchmarkSQLiteListSessions(b *testing.B) {
	for _, n := range []int{200, 1000, 5000} {
		b.Run(fmt.Sprintf("sessions_%d", n), func(b *testing.B) {
			store := newBenchSQLiteStore(b)
			seedBenchSessions(b, store, n, 10)
			q := benchSessionListQuery("")
			b.ResetTimer()
			for b.Loop() {
				sessions, _, err := store.List(q)
				if err != nil {
					b.Fatal(err)
				}
				if len(sessions) == 0 {
					b.Fatal("no sessions")
				}
			}
		})
	}
}

func BenchmarkSQLiteListSessionsProject(b *testing.B) {
	store := newBenchSQLiteStore(b)
	seedBenchSessions(b, store, 5000, 10)
	q := benchSessionListQuery("/projects/p03")
	b.ResetTimer()
	for b.Loop() {
		sessions, _, err := store.List(q)
		if err != nil {
			b.Fatal(err)
		}
		if len(sessions) == 0 {
			b.Fatal("no sessions")
		}
	}
}

func BenchmarkSQLiteListSessionsProjectNoCount(b *testing.B) {
	store := newBenchSQLiteStore(b)
	seedBenchSessions(b, store, 5000, 10)
	q := benchSessionListQuery("/projects/p03")
	b.ResetTimer()
	for b.Loop() {
		sessions, err := store.ListWithoutCount(q)
		if err != nil {
			b.Fatal(err)
		}
		if len(sessions) == 0 {
			b.Fatal("no sessions")
		}
	}
}
