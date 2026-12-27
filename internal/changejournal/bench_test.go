package changejournal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/agent/tool"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/vfs"
)

type benchJournal struct {
	b         *testing.B
	root      string
	fs        *vfs.VFS
	sessions  *session.Manager
	journal   *Manager
	ctx       context.Context
	sessionID string
}

func newBenchJournal(b *testing.B) *benchJournal {
	b.Helper()
	root := b.TempDir()
	fs, err := vfs.New(root, vfs.Options{})
	if err != nil {
		b.Fatal(err)
	}
	store, err := session.NewSQLiteStoreAt(filepath.Join(b.TempDir(), "sessions.db"))
	if err != nil {
		b.Fatal(err)
	}
	bus := event.New()
	sessions := session.NewManager(store, bus, nil)
	sess, err := sessions.Create(session.CreateOptions{Title: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	deps := Deps{
		Config: config.ChangeJournalConfig{
			MaxFileSize:   1 << 20,
			Budget:        64 << 20,
			RetentionDays: 30,
		},
		FS:       fs,
		Sessions: sessions,
		Bus:      bus,
		Dir:      b.TempDir(),
	}
	journal, err := New(deps)
	if err != nil {
		b.Fatal(err)
	}
	if err := journal.Start(); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		_ = journal.Close()
		_ = sessions.Close()
	})
	return &benchJournal{
		b:         b,
		root:      root,
		fs:        fs,
		sessions:  sessions,
		journal:   journal,
		ctx:       llm.WithSessionID(context.Background(), sess.ID),
		sessionID: sess.ID,
	}
}

func (h *benchJournal) seed(path, content string) {
	full := filepath.Join(h.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		h.b.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		h.b.Fatal(err)
	}
}

func (h *benchJournal) write(callID, path string, data []byte) {
	ctx := tool.WithCallID(h.ctx, callID)
	if _, err := h.fs.WriteCtx(ctx, path, data); err != nil {
		h.b.Fatal(err)
	}
}

func (h *benchJournal) addMessage(callIDs ...string) string {
	calls := make([]llm.ToolCall, 0, len(callIDs))
	for _, id := range callIDs {
		calls = append(calls, llm.ToolCall{
			ID:       id,
			Type:     "function",
			Function: llm.Function{Name: "write"},
		})
	}
	msg, err := h.sessions.AppendMessage(h.sessionID, llm.Message{
		Role:      llm.RoleAssistant,
		Content:   "working",
		ToolCalls: calls,
	})
	if err != nil {
		h.b.Fatal(err)
	}
	return msg.ID
}

func contentWithVersion(version, lines int) string {
	var b strings.Builder
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&b, "line %03d version %d %s\n", i, version, strings.Repeat("x", 48))
	}
	return b.String()
}

func cloneEntries(entries []*Entry) []*Entry {
	out := make([]*Entry, len(entries))
	for i, e := range entries {
		cp := *e
		if e.RevertedAt != nil {
			t := *e.RevertedAt
			cp.RevertedAt = &t
		}
		out[i] = &cp
	}
	return out
}

type fileState struct {
	path   string
	exists bool
	data   []byte
}

func (h *benchJournal) captureWorkspace(paths []string) []fileState {
	states := make([]fileState, 0, len(paths))
	seen := make(map[string]bool)
	for _, rel := range paths {
		if seen[rel] {
			continue
		}
		seen[rel] = true
		full := filepath.Join(h.root, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			states = append(states, fileState{path: full})
			continue
		}
		states = append(states, fileState{path: full, exists: true, data: data})
	}
	return states
}

func restoreWorkspace(b *testing.B, states []fileState) {
	for _, st := range states {
		if !st.exists {
			if err := os.Remove(st.path); err != nil && !os.IsNotExist(err) {
				b.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(st.path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(st.path, st.data, 0o644); err != nil {
			b.Fatal(err)
		}
	}
}

func (h *benchJournal) captureJournal() ([]*Entry, int64, int64, []byte) {
	h.journal.mu.Lock()
	defer h.journal.mu.Unlock()
	j := h.journal.loadLocked(h.sessionID)
	entries := cloneEntries(j.Entries)
	seq := j.Seq
	bytes := j.Bytes
	raw, err := os.ReadFile(j.path)
	if err != nil && !os.IsNotExist(err) {
		h.b.Fatal(err)
	}
	return entries, seq, bytes, raw
}

func (h *benchJournal) restoreJournal(entries []*Entry, seq, bytes int64, raw []byte) {
	h.journal.mu.Lock()
	defer h.journal.mu.Unlock()
	j := h.journal.loadLocked(h.sessionID)
	j.Entries = cloneEntries(entries)
	j.Seq = seq
	j.Bytes = bytes
	_ = os.Remove(h.journal.logPath(h.sessionID))
	if raw == nil {
		_ = os.Remove(j.path)
		return
	}
	if err := os.WriteFile(j.path, raw, 0o600); err != nil {
		h.b.Fatal(err)
	}
}

func benchRevertMessage(b *testing.B, setup func(*benchJournal) (string, []string)) {
	h := newBenchJournal(b)
	msgID, paths := setup(h)
	states := h.captureWorkspace(paths)
	entries, seq, bytes, raw := h.captureJournal()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		b.StopTimer()
		restoreWorkspace(b, states)
		h.restoreJournal(entries, seq, bytes, raw)
		b.StartTimer()

		if _, err := h.journal.RevertMessage(h.sessionID, msgID); err != nil {
			b.Fatal(err)
		}
	}
}

func setupDistinctFiles100(h *benchJournal) (string, []string) {
	const n = 100
	calls := make([]string, 0, n)
	paths := make([]string, 0, n)
	for i := 0; i < n; i++ {
		rel := fmt.Sprintf("pkg/file%03d.go", i)
		h.seed(rel, contentWithVersion(i, 30))
		callID := fmt.Sprintf("call-%d", i)
		calls = append(calls, callID)
		paths = append(paths, rel)
		h.write(callID, rel, []byte(contentWithVersion(i+1000, 30)))
	}
	return h.addMessage(calls...), paths
}

func BenchmarkChangeJournalRevertMessage(b *testing.B) {
	b.Run("distinct_files_100", func(b *testing.B) {
		benchRevertMessage(b, setupDistinctFiles100)
	})

	b.Run("same_file_100_edits", func(b *testing.B) {
		benchRevertMessage(b, func(h *benchJournal) (string, []string) {
			const n = 100
			rel := "pkg/hot.go"
			h.seed(rel, contentWithVersion(0, 30))
			calls := make([]string, 0, n)
			for i := 0; i < n; i++ {
				callID := fmt.Sprintf("call-%d", i)
				calls = append(calls, callID)
				h.write(callID, rel, []byte(contentWithVersion(i+1, 30)))
			}
			return h.addMessage(calls...), []string{rel}
		})
	})

	b.Run("mixed_100", func(b *testing.B) {
		benchRevertMessage(b, func(h *benchJournal) (string, []string) {
			calls := make([]string, 0, 100)
			paths := make([]string, 0, 100)
			for i := 0; i < 100; i++ {
				rel := fmt.Sprintf("pkg/mix%03d.txt", i)
				callID := fmt.Sprintf("call-%d", i)
				calls = append(calls, callID)
				paths = append(paths, rel)
				switch i % 3 {
				case 0:
					h.write(callID, rel, []byte(contentWithVersion(i, 10)))
				case 1:
					h.seed(rel, contentWithVersion(i, 20))
					h.write(callID, rel, []byte(contentWithVersion(i+500, 20)))
				default:
					h.seed(rel, contentWithVersion(i, 15))
					if err := h.fs.DeleteCtx(tool.WithCallID(h.ctx, callID), rel); err != nil {
						b.Fatal(err)
					}
				}
			}
			return h.addMessage(calls...), paths
		})
	})
}

func BenchmarkChangeJournalRevertSnapshot(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup func(*benchJournal) (string, []string)
	}{
		{name: "distinct_files_100", setup: setupDistinctFiles100},
	} {
		b.Run(tc.name, func(b *testing.B) {
			h := newBenchJournal(b)
			msgID, _ := tc.setup(h)
			snapshotID, _, err := h.sessions.RevertFrom(h.sessionID, msgID)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				if _, err := h.journal.UndoRevert(h.sessionID, snapshotID); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				if _, err := h.journal.revertSnapshot(h.sessionID, snapshotID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkChangeJournalUndoRevert(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup func(*benchJournal) (string, []string)
	}{
		{name: "distinct_files_100", setup: setupDistinctFiles100},
	} {
		b.Run(tc.name, func(b *testing.B) {
			h := newBenchJournal(b)
			msgID, _ := tc.setup(h)
			snapshotID, _, err := h.sessions.RevertFrom(h.sessionID, msgID)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				if _, err := h.journal.revertSnapshot(h.sessionID, snapshotID); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				if _, err := h.journal.UndoRevert(h.sessionID, snapshotID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkChangeJournalRecord(b *testing.B) {
	for _, existing := range []int{0, 100, 500} {
		b.Run(fmt.Sprintf("existing_%d", existing), func(b *testing.B) {
			h := newBenchJournal(b)
			for i := 0; i < existing; i++ {
				rel := fmt.Sprintf("existing%04d.txt", i)
				callID := fmt.Sprintf("existing-call-%d", i)
				h.write(callID, rel, []byte("data"))
			}
			callID := "bench-call"
			target := "recorded.txt"
			fullTarget := filepath.Join(h.root, target)

			h.journal.mu.Lock()
			j := h.journal.loadLocked(h.sessionID)
			baseEntries := cloneEntries(j.Entries)
			baseSeq := j.Seq
			baseBytes := j.Bytes
			baseRaw, err := os.ReadFile(j.path)
			if err != nil && !os.IsNotExist(err) {
				h.journal.mu.Unlock()
				b.Fatal(err)
			}
			h.journal.mu.Unlock()
			journalPath := h.journal.indexPath(h.sessionID)
			sessionDir := h.journal.sessionDir(h.sessionID)
			baseBackups := make(map[string]bool)
			if entries, err := os.ReadDir(sessionDir); err == nil {
				for _, de := range entries {
					baseBackups[de.Name()] = true
				}
			}
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				b.StopTimer()
				_ = os.Remove(fullTarget)
				h.journal.mu.Lock()
				j := h.journal.loadLocked(h.sessionID)
				j.Entries = cloneEntries(baseEntries)
				j.Seq = baseSeq
				j.Bytes = baseBytes
				_ = os.Remove(h.journal.logPath(h.sessionID))
				if baseRaw == nil {
					_ = os.Remove(journalPath)
				} else {
					_ = os.WriteFile(journalPath, baseRaw, 0o600)
				}
				h.journal.mu.Unlock()
				if entries, err := os.ReadDir(sessionDir); err == nil {
					for _, de := range entries {
						if !baseBackups[de.Name()] {
							_ = os.Remove(filepath.Join(sessionDir, de.Name()))
						}
					}
				}
				b.StartTimer()

				h.write(callID, target, []byte("recorded payload"))
			}
		})
	}
}
