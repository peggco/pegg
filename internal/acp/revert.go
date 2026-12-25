package acp

import "github.com/peggco/pegg/internal/changejournal"

func (s *Server) subscribeChangeJournal() {
	if s.bus == nil {
		return
	}
	_ = s.bus.Subscribe(changejournal.TopicChangeJournalReverted, s.handleChangeJournalReverted)
	_ = s.bus.Subscribe(changejournal.TopicChangeJournalRestored, s.handleChangeJournalRestored)
}

func (s *Server) handleChangeJournalReverted(res changejournal.Result) {
	s.broadcastRevert("reverted", res)
}

func (s *Server) handleChangeJournalRestored(res changejournal.Result) {
	s.broadcastRevert("restored", res)
}

func (s *Server) broadcastRevert(action string, res changejournal.Result) {
	if res.SessionID == "" {
		return
	}
	s.mu.RLock()
	targets := make([]string, 0, 1)
	for id, acpSess := range s.active {
		if acpSess != nil && acpSess.PeggSessionID == res.SessionID {
			targets = append(targets, id)
		}
	}
	s.mu.RUnlock()
	if len(targets) == 0 {
		return
	}
	state := revertState(action, res)
	for _, id := range targets {
		s.notifyPegg(id, SessionUpdate{
			SessionUpdate: "revert_changes",
			Revert:        &state,
		})
	}
}

func revertState(action string, res changejournal.Result) RevertState {
	out := RevertState{
		Action:    action,
		RevertId:  res.RevertID,
		Restored:  res.Restored,
		Deleted:   res.Deleted,
		Conflicts: res.Conflicts,
		Skipped:   res.Skipped,
	}
	for _, change := range res.Files {
		out.Files = append(out.Files, RevertChange{
			Path:      change.Path,
			Op:        string(change.Op),
			Status:    string(change.Status),
			Reason:    change.Reason,
			Additions: change.Additions,
			Deletions: change.Deletions,
		})
	}
	return out
}
