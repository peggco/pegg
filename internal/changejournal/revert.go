package changejournal

import (
	"context"
	"errors"
	"os"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/vfs"
)

func restoreContext() context.Context {
	ctx := withSuppressed(context.Background())
	ctx = vfs.WithoutMutationHooks(ctx)
	return vfs.WithoutSync(ctx)
}

func (m *Manager) snapshots(sessionID string) ([]session.Snapshot, error) {
	if m.sessions == nil {
		return nil, nil
	}
	return m.sessions.Snapshots(sessionID)
}

func (m *Manager) snapshotByID(sessionID, snapshotID string) (*session.Snapshot, error) {
	if m.sessions == nil {
		return nil, nil
	}
	if getter, ok := m.sessions.(interface {
		GetSessionSnapshot(sessionID, id string) (*session.Snapshot, error)
	}); ok {
		snap, err := getter.GetSessionSnapshot(sessionID, snapshotID)
		if err != nil {
			if errors.Is(err, session.ErrSnapshotNotFound) {
				return nil, nil
			}
			return nil, err
		}
		if snap == nil || snap.SessionID != sessionID {
			return nil, nil
		}
		return snap, nil
	}
	if getter, ok := m.sessions.(interface {
		GetSnapshot(id string) (*session.Snapshot, error)
	}); ok {
		snap, err := getter.GetSnapshot(snapshotID)
		if err != nil {
			if errors.Is(err, session.ErrSnapshotNotFound) {
				return nil, nil
			}
			return nil, err
		}
		if snap == nil || snap.SessionID != sessionID {
			return nil, nil
		}
		return snap, nil
	}
	snaps, err := m.snapshots(sessionID)
	if err != nil {
		return nil, err
	}
	for i := range snaps {
		if snaps[i].ID == snapshotID {
			return &snaps[i], nil
		}
	}
	return nil, nil
}

func (m *Manager) RevertMessage(sessionID, messageID string) (Result, error) {
	res := Result{SessionID: sessionID, Action: ActionRevert, RevertID: "manual-" + uuid.NewString()}
	if messageID == "" {
		return res, errors.New("changejournal: message id is required")
	}
	msgs, err := m.messages(sessionID)
	if err != nil {
		return res, err
	}
	calls := callsForMessage(msgs, messageID)

	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.loadLocked(sessionID)
	var targets []*Entry
	for _, e := range j.Entries {
		if e.MessageID == messageID || (e.MessageID == "" && calls[e.ToolCallID]) {
			if e.MessageID == "" {
				e.MessageID = messageID
			}
			targets = append(targets, e)
		}
	}
	sort.Slice(targets, func(i, k int) bool { return targets[i].Seq > targets[k].Seq })
	res = m.revertEntriesLocked(j, res.RevertID, targets)
	if err := m.saveLocked(j); err != nil {
		return res, err
	}
	return res, nil
}

func (m *Manager) revertSnapshot(sessionID, snapshotID string) (Result, error) {
	res := Result{SessionID: sessionID, Action: ActionRevert, RevertID: snapshotID}
	if snapshotID == "" {
		return res, nil
	}
	snap, err := m.snapshotByID(sessionID, snapshotID)
	if err != nil {
		return res, err
	}
	if snap == nil {
		return res, nil
	}

	removed := make(map[string]bool, len(snap.Messages))
	calls := make(map[string]string)
	for _, msg := range snap.Messages {
		removed[msg.ID] = true
		for _, call := range msg.ToolCalls {
			if call.ID != "" {
				calls[call.ID] = msg.ID
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.loadLocked(sessionID)
	var targets []*Entry
	for _, e := range j.Entries {
		if e.MessageID != "" && removed[e.MessageID] {
			targets = append(targets, e)
			continue
		}
		if mid, ok := calls[e.ToolCallID]; ok {
			if e.MessageID == "" {
				e.MessageID = mid
			}
			targets = append(targets, e)
		}
	}
	sort.Slice(targets, func(i, k int) bool { return targets[i].Seq > targets[k].Seq })
	res = m.revertEntriesLocked(j, snapshotID, targets)
	if err := m.saveLocked(j); err != nil {
		return res, err
	}
	return res, nil
}

type restorePathState struct {
	rel           string
	loadErr       error
	loaded        bool
	exists        bool
	data          []byte
	hash          string
	initialExists bool
	initialHash   string
	touched       []touchedEntry
}

type oldEntryFields struct {
	revertedAt   *time.Time
	revertID     string
	restoredHash string
	conflict     string
	undoConflict string
}

func captureOldEntry(e *Entry) oldEntryFields {
	old := oldEntryFields{
		revertID:     e.RevertID,
		restoredHash: e.RestoredHash,
		conflict:     e.Conflict,
		undoConflict: e.UndoConflict,
	}
	if e.RevertedAt != nil {
		t := *e.RevertedAt
		old.revertedAt = &t
	}
	return old
}

func (o oldEntryFields) apply(e *Entry) {
	e.RevertedAt = o.revertedAt
	e.RevertID = o.revertID
	e.RestoredHash = o.restoredHash
	e.Conflict = o.conflict
	e.UndoConflict = o.undoConflict
}

type touchedEntry struct {
	entry    *Entry
	resIndex int
	status   Status
	old      oldEntryFields
}

func (st *restorePathState) dirty() bool {
	if !st.loaded || st.loadErr != nil {
		return false
	}
	if st.exists != st.initialExists {
		return true
	}
	return st.exists && st.hash != st.initialHash
}

func (m *Manager) loadRestorePath(rel string) *restorePathState {
	st := &restorePathState{rel: rel, loaded: true}
	phys, err := m.fs.Resolve(rel)
	if err != nil {
		st.loadErr = err
		return st
	}
	data, err := os.ReadFile(phys)
	if err != nil {
		if !os.IsNotExist(err) {
			st.loadErr = err
		}
		return st
	}
	st.exists = true
	st.data = data
	st.hash = hashBytes(data)
	st.initialExists = true
	st.initialHash = st.hash
	return st
}

func (r *Result) removeStatus(status Status) {
	switch status {
	case StatusRestored:
		r.Restored--
	case StatusDeleted:
		r.Deleted--
	case StatusConflict, StatusMissingBackup:
		r.Conflicts--
	default:
		r.Skipped--
	}
}

func (m *Manager) flushStates(order []string, states map[string]*restorePathState, res *Result, undo bool) {
	ctx := restoreContext()
	for _, rel := range order {
		st := states[rel]
		if !st.dirty() {
			continue
		}
		var err error
		if st.exists {
			_, err = m.fs.WriteCtx(ctx, st.rel, st.data)
		} else {
			err = m.fs.DeleteCtx(ctx, st.rel)
		}
		if err == nil {
			continue
		}
		msg := err.Error()
		for _, t := range st.touched {
			t.old.apply(t.entry)
			if undo {
				t.entry.UndoConflict = msg
			} else {
				t.entry.Conflict = msg
			}
			res.removeStatus(t.status)
			res.Conflicts++
			res.Files[t.resIndex] = changeFor(t.entry, StatusConflict, msg)
		}
	}
}

func (m *Manager) revertEntriesLocked(j *journal, revertID string, entries []*Entry) Result {
	res := Result{SessionID: j.SessionID, Action: ActionRevert, RevertID: revertID}
	states := make(map[string]*restorePathState)
	var order []string
	stateFor := func(rel string) *restorePathState {
		st := states[rel]
		if st == nil {
			st = m.loadRestorePath(rel)
			states[rel] = st
			order = append(order, rel)
		}
		return st
	}
	for _, e := range entries {
		if !e.Tracked {
			res.add(changeFor(e, StatusNotTracked, e.Reason))
			continue
		}
		if e.RevertedAt != nil {
			res.add(changeFor(e, StatusAlreadyReverted, ""))
			continue
		}
		st := stateFor(e.Path)
		old := captureOldEntry(e)
		conflict, changed := m.revertEntryState(st, e, revertID)
		if conflict != "" {
			e.Conflict = conflict
			res.add(changeFor(e, StatusConflict, conflict))
			continue
		}
		status := StatusRestored
		if e.Op == OpAdd {
			status = StatusDeleted
		}
		idx := len(res.Files)
		res.add(changeFor(e, status, ""))
		if changed {
			st.touched = append(st.touched, touchedEntry{entry: e, resIndex: idx, status: status, old: old})
		}
	}
	m.flushStates(order, states, &res, false)
	return res
}

func (m *Manager) revertEntryState(st *restorePathState, e *Entry, revertID string) (string, bool) {
	if st.loadErr != nil {
		return st.loadErr.Error(), false
	}
	switch e.Op {
	case OpAdd:
		if !st.exists {
			m.markReverted(e, revertID, "")
			return "", false
		}
		if st.hash != e.AfterHash {
			return "file changed after the agent wrote it", false
		}
		st.exists = false
		st.data = nil
		st.hash = ""
		m.markReverted(e, revertID, "")
		return "", true
	case OpModify:
		if !st.exists {
			return "file missing after the agent changed it", false
		}
		if st.hash != e.AfterHash {
			return "file changed after the agent wrote it", false
		}
		if e.BackupPath == "" {
			return "missing backup", false
		}
		data, err := m.readBackup(e.BackupPath)
		if err != nil {
			return "missing backup", false
		}
		st.exists = true
		st.data = data
		st.hash = hashBytes(data)
		m.markReverted(e, revertID, st.hash)
		return "", true
	case OpDelete:
		if st.exists {
			return "file changed after the agent deleted it", false
		}
		if e.BackupPath == "" {
			return "missing backup", false
		}
		data, err := m.readBackup(e.BackupPath)
		if err != nil {
			return "missing backup", false
		}
		st.exists = true
		st.data = data
		st.hash = hashBytes(data)
		m.markReverted(e, revertID, st.hash)
		return "", true
	default:
		return "unsupported operation", false
	}
}

func (m *Manager) markReverted(e *Entry, revertID, restoredHash string) {
	now := time.Now()
	e.RevertedAt = &now
	e.RevertID = revertID
	e.RestoredHash = restoredHash
	e.Conflict = ""
}

func (m *Manager) UndoRevert(sessionID, revertID string) (Result, error) {
	res := Result{SessionID: sessionID, Action: ActionUndo, RevertID: revertID}
	if revertID == "" {
		return res, errors.New("changejournal: revert id is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.loadLocked(sessionID)
	var targets []*Entry
	for _, e := range j.Entries {
		if e.RevertID == revertID && e.RevertedAt != nil {
			targets = append(targets, e)
		}
	}
	sort.Slice(targets, func(i, k int) bool { return targets[i].Seq < targets[k].Seq })

	states := make(map[string]*restorePathState)
	var order []string
	stateFor := func(rel string) *restorePathState {
		st := states[rel]
		if st == nil {
			st = m.loadRestorePath(rel)
			states[rel] = st
			order = append(order, rel)
		}
		return st
	}
	for _, e := range targets {
		st := stateFor(e.Path)
		old := captureOldEntry(e)
		conflict, changed := m.undoEntryState(st, e)
		if conflict != "" {
			e.UndoConflict = conflict
			res.add(changeFor(e, StatusConflict, conflict))
			continue
		}
		status := StatusRestored
		if e.Op == OpDelete {
			status = StatusDeleted
		}
		idx := len(res.Files)
		res.add(changeFor(e, status, ""))
		if changed {
			st.touched = append(st.touched, touchedEntry{entry: e, resIndex: idx, status: status, old: old})
		}
	}
	m.flushStates(order, states, &res, true)
	if err := m.saveLocked(j); err != nil {
		return res, err
	}
	return res, nil
}

func (m *Manager) undoEntryState(st *restorePathState, e *Entry) (string, bool) {
	if st.loadErr != nil {
		return st.loadErr.Error(), false
	}
	switch e.Op {
	case OpAdd:
		if st.exists {
			return "file changed since the revert", false
		}
		if e.ForwardBackup == "" {
			return "missing backup", false
		}
		data, err := m.readBackup(e.ForwardBackup)
		if err != nil {
			return "missing backup", false
		}
		st.exists = true
		st.data = data
		st.hash = hashBytes(data)
	case OpModify:
		if !st.exists || st.hash != e.RestoredHash {
			return "file changed since the revert", false
		}
		if e.ForwardBackup == "" {
			return "missing backup", false
		}
		data, err := m.readBackup(e.ForwardBackup)
		if err != nil {
			return "missing backup", false
		}
		st.exists = true
		st.data = data
		st.hash = hashBytes(data)
	case OpDelete:
		if !st.exists || st.hash != e.RestoredHash {
			return "file changed since the revert", false
		}
		st.exists = false
		st.data = nil
		st.hash = ""
	default:
		return "unsupported operation", false
	}

	e.RevertedAt = nil
	e.RevertID = ""
	e.RestoredHash = ""
	e.Conflict = ""
	e.UndoConflict = ""
	return "", true
}

func (m *Manager) readBackup(rel string) ([]byte, error) {
	if rel == "" {
		return nil, errors.New("changejournal: missing backup")
	}
	return os.ReadFile(m.backupAbs(rel))
}
