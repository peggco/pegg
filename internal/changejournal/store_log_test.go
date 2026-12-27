package changejournal

import (
	"os"
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func TestJournalLogReplaysAcrossManagers(t *testing.T) {
	cfg := config.ChangeJournalConfig{MaxFileSize: 1 << 20, Budget: 1 << 20, RetentionDays: 30}
	h := newHarness(t, cfg)
	h.seed(t, "base.txt", "base")
	msg := h.message(t, "call-1", "call-2")
	h.write(t, "call-1", "base.txt", []byte("agent"))
	h.write(t, "call-2", "added.txt", []byte("new"))

	reopened, err := New(Deps{Config: cfg, FS: h.fs, Sessions: h.sessions, Bus: h.bus, Dir: h.journal.Dir()})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := reopened.Entries(h.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("replayed entries = %d, want 2", len(entries))
	}

	if _, _, err := h.sessions.RevertFrom(h.sessionID, msg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.journal.logPath(h.sessionID)); !os.IsNotExist(err) {
		t.Fatalf("log file should be removed after full save: %v", err)
	}

	reopened2, err := New(Deps{Config: cfg, FS: h.fs, Sessions: h.sessions, Bus: h.bus, Dir: h.journal.Dir()})
	if err != nil {
		t.Fatal(err)
	}
	entries, err = reopened2.Entries(h.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries after save = %d, want 2", len(entries))
	}
	for _, e := range entries {
		if e.RevertedAt == nil {
			t.Fatalf("entry %s should stay reverted after reload", e.ID)
		}
	}
}
