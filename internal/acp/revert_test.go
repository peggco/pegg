package acp

import (
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/changejournal"
)

func TestChangeJournalRevertBroadcastsToActiveSessions(t *testing.T) {
	srv, tr := newSessionsChangedServer(t)
	srv.addSession(&ACPSession{ID: "acp-1", PeggSessionID: "pegg-1"})

	srv.bus.Publish(changejournal.TopicChangeJournalReverted, changejournal.Result{
		SessionID: "pegg-1",
		Action:    changejournal.ActionRevert,
		RevertID:  "snap-1",
		Restored:  1,
		Files: []changejournal.Change{{
			Path:      "main.go",
			Op:        changejournal.OpModify,
			Status:    changejournal.StatusRestored,
			Additions: 3,
			Deletions: 1,
		}},
	})

	tr.mu.Lock()
	sends := append([]string(nil), tr.sends...)
	tr.mu.Unlock()
	found := false
	for _, raw := range sends {
		if !strings.Contains(raw, `"sessionUpdate":"revert_changes"`) {
			continue
		}
		found = true
		for _, want := range []string{`"sessionId":"acp-1"`, `"revertId":"snap-1"`, `"path":"main.go"`, `"additions":3`, `"deletions":1`} {
			if !strings.Contains(raw, want) {
				t.Fatalf("broadcast missing %s: %s", want, raw)
			}
		}
	}
	if !found {
		t.Fatalf("revert_changes notification not sent: %v", sends)
	}
}
