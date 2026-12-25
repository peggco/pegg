package changejournal

import (
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func TestLineDiffStats(t *testing.T) {
	cases := []struct {
		name           string
		before, after  string
		added, removed int
	}{
		{"empty to empty", "", "", 0, 0},
		{"add file", "", "one\ntwo\n", 2, 0},
		{"delete file", "one\ntwo\n", "", 0, 2},
		{"append line", "one\n", "one\ntwo\n", 1, 0},
		{"remove line", "one\ntwo\n", "one\n", 0, 1},
		{"modify line", "one\ntwo\n", "one\nchanged\n", 1, 1},
		{"no trailing newline", "one", "one\ntwo", 1, 0},
		{"blank line", "one\n", "one\n\n", 1, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			added, removed := lineDiffStats([]byte(tc.before), []byte(tc.after))
			if added != tc.added || removed != tc.removed {
				t.Fatalf("lineDiffStats = +%d -%d, want +%d -%d", added, removed, tc.added, tc.removed)
			}
		})
	}
}

func TestRevertReportsLineStats(t *testing.T) {
	h := newHarness(t, config.ChangeJournalConfig{})
	h.seed(t, "base.txt", "one\ntwo\n")
	h.seed(t, "old.txt", "old1\nold2\n")

	msg := h.message(t, "call-add", "call-mod", "call-del")
	h.write(t, "call-add", "created.txt", []byte("a\nb\n"))
	h.write(t, "call-mod", "base.txt", []byte("one\nTWO\nthree\n"))
	h.delete(t, "call-del", "old.txt")

	if _, _, err := h.sessions.RevertFrom(h.sessionID, msg.ID); err != nil {
		t.Fatal(err)
	}
	if len(h.reverted) != 1 {
		t.Fatalf("revert events = %d, want 1", len(h.reverted))
	}
	byPath := map[string]Change{}
	for _, c := range h.reverted[0].Files {
		byPath[c.Path] = c
	}
	if c := byPath["created.txt"]; c.Additions != 2 || c.Deletions != 0 {
		t.Fatalf("created.txt stats = %+v, want +2 -0", c)
	}
	if c := byPath["base.txt"]; c.Additions != 2 || c.Deletions != 1 {
		t.Fatalf("base.txt stats = %+v, want +2 -1", c)
	}
	if c := byPath["old.txt"]; c.Additions != 0 || c.Deletions != 2 {
		t.Fatalf("old.txt stats = %+v, want +0 -2", c)
	}
}
