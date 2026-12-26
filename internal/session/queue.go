package session

import (
	"errors"
	"time"

	json "github.com/goccy/go-json"
	"github.com/google/uuid"
)

var (
	ErrQueueUnsupported  = errors.New("session: queue store not supported by driver")
	ErrQueueItemNotFound = errors.New("session: queue item not found")
)

type QueueAttachment struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType,omitempty"`
	Type      string `json:"type,omitempty"`
	Path      string `json:"path,omitempty"`
	Data      string `json:"data,omitempty"`
	Text      string `json:"text,omitempty"`
	Size      int    `json:"size,omitempty"`
}

type QueueItem struct {
	ID          string            `json:"id"`
	SessionID   string            `json:"sessionId,omitempty"`
	Position    int               `json:"position,omitempty"`
	Text        string            `json:"text"`
	Attachments []QueueAttachment `json:"attachments,omitempty"`
	CreatedAt   time.Time         `json:"createdAt,omitempty"`
	Prompt      json.RawMessage   `json:"prompt,omitempty"`
}

type QueueStore interface {
	ListQueue(sessionID string) ([]QueueItem, error)
	EnqueueQueueItem(sessionID string, item QueueItem) (QueueItem, error)
	RemoveQueueItem(sessionID, itemID string) (*QueueItem, error)
	PopQueueItem(sessionID string) (*QueueItem, error)
	ClearQueue(sessionID string) error
}

func (m *Manager) QueueStore() (QueueStore, error) {
	qs, ok := m.store.(QueueStore)
	if !ok {
		return nil, ErrQueueUnsupported
	}
	return qs, nil
}

func (m *Manager) Queue(sessionID string) ([]QueueItem, error) {
	qs, err := m.QueueStore()
	if err != nil {
		return nil, err
	}
	return qs.ListQueue(sessionID)
}

func (m *Manager) Enqueue(sessionID string, item QueueItem) (QueueItem, error) {
	qs, err := m.QueueStore()
	if err != nil {
		return QueueItem{}, err
	}
	item.SessionID = sessionID
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	saved, err := qs.EnqueueQueueItem(sessionID, item)
	if err != nil {
		return QueueItem{}, err
	}
	m.notifyQueueChanged(sessionID, "added")
	return saved, nil
}

func (m *Manager) RemoveQueued(sessionID, itemID string) (*QueueItem, error) {
	qs, err := m.QueueStore()
	if err != nil {
		return nil, err
	}
	item, err := qs.RemoveQueueItem(sessionID, itemID)
	if err != nil {
		return nil, err
	}
	m.notifyQueueChanged(sessionID, "removed")
	return item, nil
}

func (m *Manager) PopQueued(sessionID string) (*QueueItem, error) {
	qs, err := m.QueueStore()
	if err != nil {
		return nil, err
	}
	item, err := qs.PopQueueItem(sessionID)
	if err != nil {
		return nil, err
	}
	if item != nil {
		m.notifyQueueChanged(sessionID, "popped")
	}
	return item, nil
}

func (m *Manager) ClearQueue(sessionID string) error {
	if m == nil || sessionID == "" {
		return nil
	}
	qs, err := m.QueueStore()
	if err != nil {
		return err
	}
	if err := qs.ClearQueue(sessionID); err != nil {
		return err
	}
	m.notifyQueueChanged(sessionID, "cleared")
	return nil
}

func (m *Manager) ClearQueueIfIdle(sessionID string) error {
	if m == nil || sessionID == "" {
		return nil
	}
	active, err := m.ActiveRun(sessionID)
	if err == nil && active != nil {
		return nil
	}
	if err != nil && !errors.Is(err, ErrRunNotFound) && !errors.Is(err, ErrRunUnsupported) {
		return err
	}
	items, err := m.Queue(sessionID)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	return m.ClearQueue(sessionID)
}

func (m *Manager) notifyQueueChanged(sessionID, kind string) {
	m.publish(TopicSessionQueue, SessionQueueChanged{SessionID: sessionID})
	m.persistChange(SessionEventQueue, sessionID, map[string]any{"event": kind})
}

func queuePromptJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "[]"
	}
	return string(raw)
}

func encodeQueueAttachments(atts []QueueAttachment) string {
	if len(atts) == 0 {
		return "[]"
	}
	data, err := json.Marshal(atts)
	if err != nil {
		return "[]"
	}
	return string(data)
}
