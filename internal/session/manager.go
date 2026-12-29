package session

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/peggco/pegg/internal/core/event"
	corehook "github.com/peggco/pegg/internal/core/hook"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/utils/query"
)

type Manager struct {
	store   Store
	bus     event.Bus
	log     *logger.Logger
	mu      sync.RWMutex
	current string
	origin  string

	streamingMu sync.Mutex
	streaming   map[string]map[string]struct{}
}

func NewManager(store Store, bus event.Bus, log *logger.Logger) *Manager {
	return &Manager{store: store, bus: bus, log: log, origin: uuid.NewString()}
}

func (m *Manager) Create(opts CreateOptions) (*Session, error) {
	if opts.Title == "" {
		opts.Title = defaultSessionTitle()
	}
	if hooked, errs := corehook.ApplyFilter(context.Background(), HookCreate, createHookFromOptions(opts)); len(errs) == 0 {
		opts = hooked.applyTo(opts)
	}
	if opts.Title == "" {
		opts.Title = defaultSessionTitle()
	}
	now := time.Now()
	s := &Session{
		ID:              uuid.NewString(),
		Title:           opts.Title,
		Provider:        opts.Provider,
		Model:           opts.Model,
		ReasoningEffort: opts.ReasoningEffort,
		Mode:            opts.Mode,
		ProjectDir:      opts.ProjectDir,
		ParentID:        opts.ParentID,
		IsSubagent:      opts.IsSubagent,
		IsBtw:           opts.IsBtw,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := m.store.Create(*s); err != nil {
		return nil, err
	}
	m.publish(TopicSessionCreated, SessionCreated{SessionID: s.ID})
	m.persistChange(SessionEventCreated, s.ID, map[string]any{"id": s.ID})
	return s, nil
}

func MainSessionsFilter() query.Filter {
	return query.Filter{Column: "is_subagent", Operator: query.OpEqual, Value: 0}
}

func (m *Manager) Get(id string) (*Session, error) {
	return m.store.Get(id)
}

func (m *Manager) List(q query.Query) ([]Session, int, error) {
	return m.store.List(q)
}

func (m *Manager) ListWithoutCount(q query.Query) ([]Session, error) {
	if lister, ok := m.store.(interface {
		ListWithoutCount(query.Query) ([]Session, error)
	}); ok {
		return lister.ListWithoutCount(q)
	}
	sessions, _, err := m.store.List(q)
	return sessions, err
}

func (m *Manager) Delete(id string) error {
	if rs, err := m.Runs(); err == nil {
		if active, aerr := rs.ActiveRun(id); aerr == nil && active != nil {
			_ = rs.RequestRunCancel(active.ID)
		}
	}
	children, err := m.store.CompactionChildren(id)
	if err != nil {
		return err
	}
	for _, c := range children {
		if err := m.Delete(c.ID); err != nil {
			return err
		}
	}
	if err := m.store.Delete(id); err != nil {
		return err
	}
	m.mu.Lock()
	if m.current == id {
		m.current = ""
	}
	m.mu.Unlock()
	m.publish(TopicSessionDeleted, SessionDeleted{SessionID: id})
	m.persistChange(SessionEventDeleted, id, map[string]any{"id": id})
	corehook.ApplyAction(context.Background(), HookDelete, DeleteHook{SessionID: id})
	return nil
}

func (m *Manager) SetSubagent(id string, subagent bool) error {
	s, err := m.store.Get(id)
	if err != nil {
		return err
	}
	if s.IsSubagent == subagent {
		return nil
	}
	s.IsSubagent = subagent
	s.UpdatedAt = time.Now()
	return m.store.Update(*s)
}

func (m *Manager) MarkSubagents(ids map[string]struct{}) error {
	for id := range ids {
		if err := m.SetSubagent(id, true); err != nil && err != ErrNotFound {
			return err
		}
	}
	return nil
}

func (m *Manager) SetTitle(id, title string) error {
	if title == "" {
		return ErrEmptyTitle
	}
	s, err := m.store.Get(id)
	if err != nil {
		return err
	}
	if hooked, errs := corehook.ApplyFilter(context.Background(), HookTitle, TitleHook{SessionID: id, Title: title}); len(errs) == 0 && hooked.Title != "" {
		title = hooked.Title
	}
	s.Title = title
	s.UpdatedAt = time.Now()
	if err := m.store.Update(*s); err != nil {
		return err
	}
	m.publish(TopicSessionUpdated, SessionUpdated{SessionID: id})
	m.persistChange(SessionEventUpdated, id, map[string]any{"id": id})
	return nil
}

func (m *Manager) SetMode(id, mode string) error {
	s, err := m.store.Get(id)
	if err != nil {
		return err
	}
	s.Mode = mode
	s.UpdatedAt = time.Now()
	if err := m.store.Update(*s); err != nil {
		return err
	}
	m.publish(TopicSessionUpdated, SessionUpdated{SessionID: id})
	m.persistChange(SessionEventUpdated, id, map[string]any{"id": id})
	return nil
}

func (m *Manager) SetModel(id, provider, model string) error {
	s, err := m.store.Get(id)
	if err != nil {
		return err
	}
	if s.Provider == provider && s.Model == model {
		return nil
	}
	s.Provider = provider
	s.Model = model
	s.UpdatedAt = time.Now()
	if err := m.store.Update(*s); err != nil {
		return err
	}
	m.publish(TopicSessionUpdated, SessionUpdated{SessionID: id})
	m.persistChange(SessionEventUpdated, id, map[string]any{"id": id})
	return nil
}

func (m *Manager) AppendMessage(sessionID string, msg llm.Message) (*Message, error) {
	return m.AppendMessageWithDuration(sessionID, msg, 0)
}

func (m *Manager) AppendMessageWithDuration(sessionID string, msg llm.Message, duration time.Duration) (*Message, error) {
	_, err := m.store.Get(sessionID)
	if err != nil {
		return nil, err
	}
	if hooked, errs := corehook.ApplyFilter(context.Background(), HookMessageAppend, MessageAppendHook{SessionID: sessionID, Message: msg}); len(errs) == 0 {
		msg = hooked.Message
		msg.Normalize()
	}
	seq := 0
	if seqStore, ok := m.store.(interface{ LastMessageSeq(string) (int, error) }); ok {
		seq, err = seqStore.LastMessageSeq(sessionID)
		if err != nil {
			return nil, err
		}
	} else {
		msgs, err := m.store.Messages(sessionID)
		if err != nil {
			return nil, err
		}
		for _, mm := range msgs {
			if mm.Seq > seq {
				seq = mm.Seq
			}
		}
	}
	rec := Message{
		ID:         uuid.NewString(),
		SessionID:  sessionID,
		Seq:        seq + 1,
		Role:       msg.Role,
		Content:    msg.Content,
		Reasoning:  msg.Reasoning,
		Name:       msg.Name,
		ToolCallID: msg.ToolCallID,
		ToolCalls:  msg.ToolCalls,
		CreatedAt:  time.Now(),
		Duration:   duration,
	}
	if err := m.store.InsertMessage(rec); err != nil {
		return nil, err
	}
	_ = m.store.Touch(sessionID, rec.CreatedAt)
	m.publish(TopicSessionMessageAdded, SessionMessageAdded{SessionID: sessionID, Message: rec})
	return &rec, nil
}

func (m *Manager) UpdateMessage(msg Message) error {
	if msg.ID == "" {
		return ErrMessageNotFound
	}
	return m.store.UpdateMessage(msg)
}

func (m *Manager) AccumulateUsage(sessionID string, u llm.Usage) error {
	s, err := m.store.Get(sessionID)
	if err != nil {
		return err
	}
	s.Usage.PromptTokens = u.PromptTokens
	s.Usage.CompletionTokens = u.CompletionTokens
	s.Usage.TotalTokens = u.TotalTokens
	s.Usage.Cost += u.Cost
	s.UpdatedAt = time.Now()
	return m.store.Update(*s)
}

func (m *Manager) Fork(sourceID, atMessageID string) (*Session, error) {
	src, err := m.store.Get(sourceID)
	if err != nil {
		return nil, err
	}
	msgs, err := m.store.Messages(sourceID)
	if err != nil {
		return nil, err
	}
	idx := -1
	for i, mm := range msgs {
		if mm.ID == atMessageID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, ErrMessageNotFound
	}

	now := time.Now()
	fork := *src
	fork.ID = uuid.NewString()
	fork.Title = src.Title + " - forked"
	fork.ParentID = src.ID
	fork.CreatedAt = now
	fork.UpdatedAt = now
	fork.Usage = llm.Usage{}
	fork.ArchivedBySnapshotID = ""
	if err := m.store.Create(fork); err != nil {
		return nil, err
	}
	for i, mm := range msgs[:idx+1] {
		cp := mm
		cp.ID = uuid.NewString()
		cp.SessionID = fork.ID
		cp.Seq = i + 1
		cp.CreatedAt = now
		if err := m.store.InsertMessage(cp); err != nil {
			return nil, err
		}
	}
	m.publish(TopicSessionForked, SessionForked{
		SessionID:       fork.ID,
		ParentID:        src.ID,
		ParentMessageID: atMessageID,
	})
	m.persistChange(SessionEventCreated, fork.ID, map[string]any{"id": fork.ID, "parent_id": src.ID})
	corehook.ApplyAction(context.Background(), HookFork, ForkHook{SourceID: src.ID, NewID: fork.ID, AtMessageID: atMessageID})
	return &fork, nil
}

func (m *Manager) ForkBefore(sourceID, atMessageID string) (*Session, error) {
	src, err := m.store.Get(sourceID)
	if err != nil {
		return nil, err
	}
	msgs, err := m.store.Messages(sourceID)
	if err != nil {
		return nil, err
	}
	idx := -1
	for i, mm := range msgs {
		if mm.ID == atMessageID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, ErrMessageNotFound
	}

	now := time.Now()
	fork := *src
	fork.ID = uuid.NewString()
	fork.Title = src.Title + " - fork"
	fork.ParentID = src.ID
	fork.CreatedAt = now
	fork.UpdatedAt = now
	fork.Usage = llm.Usage{}
	fork.ArchivedBySnapshotID = ""
	if err := m.store.Create(fork); err != nil {
		return nil, err
	}
	for i, mm := range msgs[:idx] {
		cp := mm
		cp.ID = uuid.NewString()
		cp.SessionID = fork.ID
		cp.Seq = i + 1
		cp.CreatedAt = now
		if err := m.store.InsertMessage(cp); err != nil {
			return nil, err
		}
	}
	m.publish(TopicSessionForked, SessionForked{
		SessionID:       fork.ID,
		ParentID:        src.ID,
		ParentMessageID: atMessageID,
	})
	m.persistChange(SessionEventCreated, fork.ID, map[string]any{"id": fork.ID, "parent_id": src.ID})
	corehook.ApplyAction(context.Background(), HookFork, ForkHook{SourceID: src.ID, NewID: fork.ID, AtMessageID: atMessageID, BeforeMessage: true})
	return &fork, nil
}

func (m *Manager) Revert(sessionID, toMessageID string) (string, error) {
	sess, err := m.store.Get(sessionID)
	if err != nil {
		return "", err
	}
	removed, err := m.store.TruncateAfter(sessionID, toMessageID)
	if err != nil {
		return "", err
	}
	if len(removed) == 0 {
		return "", nil
	}

	snap := Snapshot{
		ID:            uuid.NewString(),
		SessionID:     sessionID,
		HeadMessageID: toMessageID,
		CreatedAt:     time.Now(),
		Messages:      removed,
	}
	if err := m.store.SaveSnapshot(snap); err != nil {
		return "", err
	}

	sess.UpdatedAt = snap.CreatedAt
	_ = m.store.Update(*sess)
	if err := m.archiveCompactionDescendants(sessionID, snap.ID); err != nil {
		return "", err
	}
	m.publish(TopicSessionReverted, SessionReverted{
		SessionID:   sessionID,
		ToMessageID: toMessageID,
		SnapshotID:  snap.ID,
	})
	return snap.ID, nil
}

func (m *Manager) RevertFrom(sessionID, fromMessageID string) (string, []Message, error) {
	sess, err := m.store.Get(sessionID)
	if err != nil {
		return "", nil, err
	}
	removed, err := m.store.TruncateFrom(sessionID, fromMessageID)
	if err != nil {
		return "", nil, err
	}
	if len(removed) == 0 {
		return "", nil, nil
	}

	snap := Snapshot{
		ID:            uuid.NewString(),
		SessionID:     sessionID,
		HeadMessageID: fromMessageID,
		CreatedAt:     time.Now(),
		Messages:      removed,
	}
	if err := m.store.SaveSnapshot(snap); err != nil {
		return "", nil, err
	}

	sess.UpdatedAt = snap.CreatedAt
	_ = m.store.Update(*sess)
	if err := m.archiveCompactionDescendants(sessionID, snap.ID); err != nil {
		return "", nil, err
	}
	m.publish(TopicSessionReverted, SessionReverted{
		SessionID:   sessionID,
		ToMessageID: fromMessageID,
		SnapshotID:  snap.ID,
	})
	return snap.ID, removed, nil
}

func (m *Manager) UndoRevert(sessionID, snapshotID string) error {
	snap, err := m.store.GetSnapshot(snapshotID)
	if err != nil {
		return err
	}
	if snap.SessionID != sessionID {
		return ErrSnapshotNotFound
	}
	if err := m.store.RestoreSnapshot(sessionID, snap.Messages); err != nil {
		return err
	}
	sess, err := m.store.Get(sessionID)
	if err != nil {
		return err
	}
	sess.UpdatedAt = time.Now()
	_ = m.store.Update(*sess)
	if err := m.restoreArchivedCompactionDescendants(sessionID, snapshotID); err != nil {
		return err
	}
	m.publish(TopicSessionRestored, SessionRestored{SessionID: sessionID, SnapshotID: snapshotID})
	return nil
}

func (m *Manager) archiveCompactionDescendants(sessionID, snapshotID string) error {
	children, err := m.store.CompactionChildren(sessionID)
	if err != nil {
		return err
	}
	for _, child := range children {
		if child.ArchivedBySnapshotID == "" {
			child.ArchivedBySnapshotID = snapshotID
			if err := m.store.Update(child); err != nil {
				return err
			}
		}
		if err := m.archiveCompactionDescendants(child.ID, snapshotID); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) restoreArchivedCompactionDescendants(sessionID, snapshotID string) error {
	children, err := m.store.CompactionChildren(sessionID)
	if err != nil {
		return err
	}
	for _, child := range children {
		if child.ArchivedBySnapshotID == snapshotID {
			child.ArchivedBySnapshotID = ""
			if err := m.store.Update(child); err != nil {
				return err
			}
		}
		if err := m.restoreArchivedCompactionDescendants(child.ID, snapshotID); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) Snapshots(sessionID string) ([]Snapshot, error) {
	return m.store.Snapshots(sessionID)
}

func (m *Manager) GetSnapshot(id string) (*Snapshot, error) {
	return m.store.GetSnapshot(id)
}

func (m *Manager) GetSessionSnapshot(sessionID, id string) (*Snapshot, error) {
	if scoped, ok := m.store.(interface {
		GetSessionSnapshot(sessionID, id string) (*Snapshot, error)
	}); ok {
		return scoped.GetSessionSnapshot(sessionID, id)
	}
	snap, err := m.store.GetSnapshot(id)
	if err != nil {
		return nil, err
	}
	if snap == nil || snap.SessionID != sessionID {
		return nil, ErrSnapshotNotFound
	}
	return snap, nil
}

func (m *Manager) Messages(sessionID string) ([]Message, error) {
	return m.store.Messages(sessionID)
}

func (m *Manager) MessagesPage(sessionID string, beforeSeq, limit int) ([]Message, bool, error) {
	return m.store.MessagesPage(sessionID, beforeSeq, limit)
}

func (m *Manager) MarkStreamingMessage(sessionID, messageID string, streaming bool) {
	if sessionID == "" || messageID == "" {
		return
	}
	m.streamingMu.Lock()
	defer m.streamingMu.Unlock()
	if !streaming {
		if ids, ok := m.streaming[sessionID]; ok {
			delete(ids, messageID)
			if len(ids) == 0 {
				delete(m.streaming, sessionID)
			}
		}
		return
	}
	if m.streaming == nil {
		m.streaming = make(map[string]map[string]struct{})
	}
	ids := m.streaming[sessionID]
	if ids == nil {
		ids = make(map[string]struct{})
		m.streaming[sessionID] = ids
	}
	ids[messageID] = struct{}{}
}

func (m *Manager) StreamingMessageIDs(sessionID string) map[string]struct{} {
	if sessionID == "" {
		return nil
	}
	m.streamingMu.Lock()
	defer m.streamingMu.Unlock()
	ids := m.streaming[sessionID]
	if len(ids) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(ids))
	for id := range ids {
		out[id] = struct{}{}
	}
	return out
}

func (m *Manager) CompactionChildren(sessionID string) ([]Session, error) {
	return m.store.CompactionChildren(sessionID)
}

func (m *Manager) BtwChildren(parentSessionID string) ([]Session, error) {
	if parentSessionID == "" {
		return nil, nil
	}
	sessions, _, err := m.List(query.Query{
		Page: query.Page{Number: 1, Size: 1000},
		Sort: []query.Sort{{Column: "created_at", Dir: query.Asc}},
		Filters: []query.Filter{
			{Column: "parent_id", Operator: query.OpEqual, Value: parentSessionID},
			{Column: "is_btw", Operator: query.OpEqual, Value: 1},
		},
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func (m *Manager) LatestInChain(sessionID string) (*Session, error) {
	return m.store.LatestInChain(sessionID)
}

func (m *Manager) CompactSession(sourceID string, compactedMessages []llm.Message, strategy string) (*Session, error) {
	src, err := m.store.Get(sourceID)
	if err != nil {
		return nil, err
	}
	if hooked, errs := corehook.ApplyFilter(context.Background(), HookCompact, CompactHook{SourceID: sourceID, Messages: compactedMessages, Strategy: strategy}); len(errs) == 0 {
		compactedMessages = hooked.Messages
		for i := range compactedMessages {
			compactedMessages[i].Normalize()
		}
	}

	now := time.Now()
	newSess := *src
	newSess.ID = uuid.NewString()
	newSess.CompactionParentID = src.ID
	newSess.Title = compactedTitle(src.Title)
	newSess.CreatedAt = now
	newSess.UpdatedAt = now
	newSess.Usage = llm.Usage{}
	newSess.ArchivedBySnapshotID = ""
	if err := m.store.Create(newSess); err != nil {
		return nil, err
	}

	for i, msg := range compactedMessages {
		rec := Message{
			ID:         uuid.NewString(),
			SessionID:  newSess.ID,
			Seq:        i + 1,
			Role:       msg.Role,
			Content:    msg.Content,
			Reasoning:  msg.Reasoning,
			Name:       msg.Name,
			ToolCallID: msg.ToolCallID,
			ToolCalls:  msg.ToolCalls,
			CreatedAt:  now,
		}
		if err := m.store.InsertMessage(rec); err != nil {
			return nil, err
		}
	}

	m.persistChange(SessionEventCreated, newSess.ID, map[string]any{"id": newSess.ID, "compaction_parent_id": src.ID})
	m.publish(TopicSessionCompacted, SessionCompacted{
		SessionID:       newSess.ID,
		ParentSessionID: src.ID,
		Strategy:        strategy,
		MessageCount:    len(compactedMessages),
	})
	return &newSess, nil
}

func (m *Manager) Bus() event.Bus {
	return m.bus
}

func (m *Manager) SetCurrent(id string) error {
	if id != "" {
		if _, err := m.store.Get(id); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.current = id
	m.mu.Unlock()
	m.publish(TopicSessionCurrentChanged, SessionCurrentChanged{SessionID: id})
	if id != "" {
		corehook.ApplyAction(context.Background(), HookOpen, OpenHook{SessionID: id})
	}
	return nil
}

func (m *Manager) Current() (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current, m.current != ""
}

func (m *Manager) Close() error {
	return m.store.Close()
}

func (m *Manager) publish(topic string, payload any) {
	if m.bus == nil {
		return
	}
	m.bus.Publish(topic, payload)
}
