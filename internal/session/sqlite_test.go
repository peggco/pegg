package session

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/utils/query"
	_ "modernc.org/sqlite"
)

func newTestSQLiteStore(t *testing.T) *SQLiteStore {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := newSQLiteStore(db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSQLiteStoreCreateGetUpdateDelete(t *testing.T) {
	s := newTestSQLiteStore(t)

	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(testSession("s1")); err == nil {
		t.Fatal("want duplicate error")
	}

	got, err := s.Get("s1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "s1" || got.Title != "test-s1" || got.Provider != "groq" {
		t.Fatalf("got %+v", got)
	}

	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}

	got.Title = "renamed"
	got.Usage = llm.Usage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8}
	if err := s.Update(*got); err != nil {
		t.Fatal(err)
	}
	again, _ := s.Get("s1")
	if again.Title != "renamed" || again.Usage.TotalTokens != 8 {
		t.Fatalf("got %+v", again)
	}

	if err := s.Delete("s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound after delete, got %v", err)
	}
}

func TestSQLiteStoreMessagesTruncate(t *testing.T) {
	s := newTestSQLiteStore(t)
	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		if err := s.InsertMessage(testMessage("s1", i, llm.RoleUser, "hi")); err != nil {
			t.Fatal(err)
		}
	}

	msgs, err := s.Messages("s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 || msgs[3].Seq != 4 {
		t.Fatalf("messages = %+v", msgs)
	}

	removed, err := s.TruncateAfter("s1", "s1-m2")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 || removed[0].Seq != 3 {
		t.Fatalf("removed = %+v", removed)
	}
	msgs, _ = s.Messages("s1")
	if len(msgs) != 2 {
		t.Fatalf("messages after truncate = %+v", msgs)
	}

	if _, err := s.TruncateAfter("s1", "nope"); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("want ErrMessageNotFound, got %v", err)
	}
}

func TestSQLiteStoreMessagesPage(t *testing.T) {
	s := newTestSQLiteStore(t)
	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		if err := s.InsertMessage(testMessage("s1", i, llm.RoleUser, "hi")); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name    string
		before  int
		limit   int
		want    []int
		hasMore bool
	}{
		{name: "newest page", before: 0, limit: 2, want: []int{4, 5}, hasMore: true},
		{name: "middle page", before: 4, limit: 2, want: []int{2, 3}, hasMore: true},
		{name: "oldest page", before: 2, limit: 2, want: []int{1}, hasMore: false},
		{name: "exhausted", before: 1, limit: 2, want: nil, hasMore: false},
		{name: "all without limit", before: 0, limit: 0, want: []int{1, 2, 3, 4, 5}, hasMore: false},
		{name: "all below before without limit", before: 4, limit: 0, want: []int{1, 2, 3}, hasMore: false},
		{name: "limit larger than set", before: 0, limit: 10, want: []int{1, 2, 3, 4, 5}, hasMore: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page, hasMore, err := s.MessagesPage("s1", tc.before, tc.limit)
			if err != nil {
				t.Fatal(err)
			}
			if hasMore != tc.hasMore {
				t.Fatalf("hasMore = %v, want %v", hasMore, tc.hasMore)
			}
			if len(page) != len(tc.want) {
				t.Fatalf("page = %+v, want seqs %v", page, tc.want)
			}
			for i, wantSeq := range tc.want {
				if page[i].Seq != wantSeq {
					t.Fatalf("page[%d].Seq = %d, want %d (page %+v)", i, page[i].Seq, wantSeq, page)
				}
			}
		})
	}
}

func TestSQLiteStoreMessagesTruncateFrom(t *testing.T) {
	s := newTestSQLiteStore(t)
	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		if err := s.InsertMessage(testMessage("s1", i, llm.RoleUser, "hi")); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := s.TruncateFrom("s1", "s1-m2")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 3 || removed[0].Seq != 2 {
		t.Fatalf("removed = %+v", removed)
	}
	msgs, _ := s.Messages("s1")
	if len(msgs) != 1 || msgs[0].Seq != 1 {
		t.Fatalf("messages after truncate-from = %+v", msgs)
	}

	if _, err := s.TruncateFrom("s1", "nope"); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("want ErrMessageNotFound, got %v", err)
	}
}

func TestSQLiteStoreToolCallsRoundTrip(t *testing.T) {
	s := newTestSQLiteStore(t)
	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	m := testMessage("s1", 1, llm.RoleAssistant, "")
	m.ToolCalls = []llm.ToolCall{{
		ID:   "call-1",
		Type: "function",
		Function: llm.Function{
			Name:      "echo",
			Arguments: `{"msg":"x"}`,
		},
	}}
	if err := s.InsertMessage(m); err != nil {
		t.Fatal(err)
	}
	msgs, err := s.Messages("s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || len(msgs[0].ToolCalls) != 1 || msgs[0].ToolCalls[0].Function.Name != "echo" {
		t.Fatalf("messages = %+v", msgs)
	}
}

func TestSQLiteStoreMessageDurationRoundTrip(t *testing.T) {
	s := newTestSQLiteStore(t)
	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	m := testMessage("s1", 1, llm.RoleTool, "ok")
	m.ToolCallID = "call-1"
	m.Duration = 1500 * time.Millisecond
	if err := s.InsertMessage(m); err != nil {
		t.Fatal(err)
	}
	msgs, err := s.Messages("s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Duration != 1500*time.Millisecond {
		t.Fatalf("duration = %v, want 1.5s", msgs[0].Duration)
	}
}

func TestSQLiteStoreSnapshotRestore(t *testing.T) {
	s := newTestSQLiteStore(t)
	if err := s.Create(testSession("s1")); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		_ = s.InsertMessage(testMessage("s1", i, llm.RoleUser, "hi"))
	}

	if _, err := s.TruncateAfter("s1", "s1-m1"); err != nil {
		t.Fatal(err)
	}

	snap := Snapshot{
		ID:            "snap1",
		SessionID:     "s1",
		HeadMessageID: "s1-m1",
		CreatedAt:     time.Now(),
		Messages:      []Message{testMessage("s1", 2, llm.RoleAssistant, "a"), testMessage("s1", 3, llm.RoleUser, "b")},
	}
	if err := s.SaveSnapshot(snap); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetSnapshot("snap1")
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != "s1" || len(got.Messages) != 2 {
		t.Fatalf("snapshot = %+v", got)
	}
	if _, err := s.GetSnapshot("nope"); !errors.Is(err, ErrSnapshotNotFound) {
		t.Fatalf("want ErrSnapshotNotFound, got %v", err)
	}

	all, err := s.Snapshots("s1")
	if err != nil || len(all) != 1 {
		t.Fatalf("snapshots = %+v, err = %v", all, err)
	}

	if err := s.RestoreSnapshot("s1", snap.Messages); err != nil {
		t.Fatal(err)
	}
	msgs, _ := s.Messages("s1")
	if len(msgs) != 3 || msgs[1].Seq != 2 || msgs[2].Seq != 3 {
		t.Fatalf("restored messages = %+v", msgs)
	}
}

func TestSQLiteStoreList(t *testing.T) {
	s := newTestSQLiteStore(t)
	created := time.Now().Add(-time.Hour)
	for i, id := range []string{"a", "b", "c", "d"} {
		sess := testSession(id)
		sess.CreatedAt = created.Add(time.Duration(i+1) * time.Minute)
		if err := s.Create(sess); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("default sort desc", func(t *testing.T) {
		all, total, err := s.List(query.Query{})
		if err != nil {
			t.Fatal(err)
		}
		if total != 4 || len(all) != 4 || all[0].ID != "d" {
			t.Fatalf("all = %+v, total = %d", all, total)
		}
	})

	t.Run("search", func(t *testing.T) {
		got, total, err := s.List(query.Query{
			Search:        "test-b",
			SearchColumns: []string{"title"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || got[0].ID != "b" {
			t.Fatalf("got = %+v, total = %d", got, total)
		}
	})

	t.Run("filter", func(t *testing.T) {
		got, total, err := s.List(query.Query{
			Filters: []query.Filter{{Column: "model", Operator: query.OpEqual, Value: "llama-3.3"}},
			Sort:    []query.Sort{{Column: "id", Dir: query.Asc}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if total != 4 || got[0].ID != "a" {
			t.Fatalf("got = %+v, total = %d", got, total)
		}
	})

	t.Run("filter by project dir", func(t *testing.T) {
		got, total, err := s.List(query.Query{
			Filters: []query.Filter{{Column: "project_dir", Operator: query.OpEqual, Value: "/proj/b"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || len(got) != 1 || got[0].ID != "b" {
			t.Fatalf("got = %+v, total = %d", got, total)
		}
	})

	t.Run("page", func(t *testing.T) {
		got, total, err := s.List(query.Query{Page: query.Page{Number: 2, Size: 2}})
		if err != nil {
			t.Fatal(err)
		}
		if total != 4 || len(got) != 2 || got[0].ID != "b" {
			t.Fatalf("got = %+v, total = %d", got, total)
		}
	})
}

func TestSQLiteStoreListExcludeEmpty(t *testing.T) {
	s := newTestSQLiteStore(t)

	for _, id := range []string{"empty", "with-msg"} {
		if err := s.Create(testSession(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertMessage(Message{
		ID:        "m1",
		SessionID: "with-msg",
		Seq:       1,
		Role:      llm.RoleUser,
		Content:   "hello",
		CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	all, total, err := s.List(query.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("without filter: got %d sessions, total %d", len(all), total)
	}

	got, total, err := s.List(query.Query{ExcludeEmpty: true})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(got) != 1 || got[0].ID != "with-msg" {
		t.Fatalf("with filter: got %+v, total %d", got, total)
	}
}

func TestSQLiteStoreMigratesModeColumn(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	_, err = db.Exec("CREATE TABLE sessions (" +
		"id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', provider TEXT NOT NULL DEFAULT '', " +
		"model TEXT NOT NULL DEFAULT '', reasoning_effort TEXT NOT NULL DEFAULT '', " +
		"project_dir TEXT NOT NULL DEFAULT '', parent_id TEXT NOT NULL DEFAULT '', " +
		"compaction_parent_id TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL, " +
		"updated_at DATETIME NOT NULL, usage TEXT NOT NULL DEFAULT '{}')")
	if err != nil {
		t.Fatal(err)
	}

	s, err := newSQLiteStore(db)
	if err != nil {
		t.Fatal(err)
	}
	sess := testSession("s1")
	sess.Mode = "plan"
	if err := s.Create(sess); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("s1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != "plan" {
		t.Fatalf("mode = %q, want plan", got.Mode)
	}

	list, _, err := s.List(query.Query{})
	if err != nil {
		t.Fatalf("list after migration: %v", err)
	}
	if len(list) != 1 || list[0].Mode != "plan" {
		t.Fatalf("list = %+v, want one session with mode plan", list)
	}
}

func TestSQLiteTouchUpdatesOnlyTimestamp(t *testing.T) {
	s := newTestSQLiteStore(t)
	sess := testSession("touch-1")
	sess.Title = "keep"
	sess.Mode = "plan"
	sess.Provider = "p"
	sess.Model = "m"
	old := time.Now().Add(-time.Hour)
	sess.UpdatedAt = old
	if err := s.Create(sess); err != nil {
		t.Fatal(err)
	}
	at := old.Add(time.Minute)
	if err := s.Touch(sess.ID, at); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "keep" || got.Mode != "plan" || got.Provider != "p" || got.Model != "m" {
		t.Fatalf("fields clobbered: %+v", got)
	}
	if !got.UpdatedAt.After(old) {
		t.Fatalf("updated_at = %v, want after %v", got.UpdatedAt, old)
	}
}

func TestSQLiteStoreIsBtwRoundTripAndFilter(t *testing.T) {
	s := newTestSQLiteStore(t)

	btw := testSession("btw-1")
	btw.IsSubagent = true
	btw.IsBtw = true
	if err := s.Create(btw); err != nil {
		t.Fatal(err)
	}
	normal := testSession("normal-1")
	normal.IsSubagent = true
	if err := s.Create(normal); err != nil {
		t.Fatal(err)
	}

	got, err := s.Get("btw-1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsBtw {
		t.Fatalf("IsBtw = false, want true")
	}
	gotNormal, err := s.Get("normal-1")
	if err != nil {
		t.Fatal(err)
	}
	if gotNormal.IsBtw {
		t.Fatalf("normal IsBtw = true, want false")
	}

	list, total, err := s.List(query.Query{
		Filters: []query.Filter{{Column: "is_btw", Operator: query.OpEqual, Value: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(list) != 1 || list[0].ID != "btw-1" {
		t.Fatalf("list = %+v, total = %d", list, total)
	}

	got.IsBtw = false
	if err := s.Update(*got); err != nil {
		t.Fatal(err)
	}
	updated, err := s.Get("btw-1")
	if err != nil {
		t.Fatal(err)
	}
	if updated.IsBtw {
		t.Fatalf("IsBtw after update = true, want false")
	}
}

func TestSQLiteStoreMigratesIsBtwColumn(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	_, err = db.Exec("CREATE TABLE sessions (" +
		"id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', provider TEXT NOT NULL DEFAULT '', " +
		"model TEXT NOT NULL DEFAULT '', reasoning_effort TEXT NOT NULL DEFAULT '', " +
		"project_dir TEXT NOT NULL DEFAULT '', parent_id TEXT NOT NULL DEFAULT '', " +
		"compaction_parent_id TEXT NOT NULL DEFAULT '', is_subagent INTEGER NOT NULL DEFAULT 0, " +
		"created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL, usage TEXT NOT NULL DEFAULT '{}', " +
		"mode TEXT NOT NULL DEFAULT '', archived_by_snapshot_id TEXT NOT NULL DEFAULT '')")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sessions (id, title, created_at, updated_at) VALUES ('old', 'old', ?, ?)", time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}

	s, err := newSQLiteStore(db)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.Get("old")
	if err != nil {
		t.Fatal(err)
	}
	if old.IsBtw {
		t.Fatalf("migrated old session IsBtw = true, want false")
	}

	btw := testSession("new-btw")
	btw.IsBtw = true
	if err := s.Create(btw); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("new-btw")
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsBtw {
		t.Fatalf("new-btw IsBtw = false, want true")
	}
}
