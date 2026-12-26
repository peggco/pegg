package session

import (
	"database/sql"
	"time"

	json "github.com/goccy/go-json"
)

const queueSelectColumns = "id, session_id, position, text, prompt, attachments, created_at"

func scanQueueItem(row interface{ Scan(...any) error }) (*QueueItem, error) {
	var (
		item   QueueItem
		prompt string
		atts   string
	)
	if err := row.Scan(&item.ID, &item.SessionID, &item.Position, &item.Text, &prompt, &atts, &item.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrQueueItemNotFound
		}
		return nil, err
	}
	item.Prompt = rawJSON(prompt)
	if atts != "" {
		_ = json.Unmarshal([]byte(atts), &item.Attachments)
	}
	return &item, nil
}

func (s *SQLiteStore) ListQueue(sessionID string) ([]QueueItem, error) {
	rows, err := s.db.Query(
		"SELECT "+queueSelectColumns+" FROM session_queue WHERE session_id = ? ORDER BY position ASC",
		sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []QueueItem
	for rows.Next() {
		item, err := scanQueueItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (s *SQLiteStore) EnqueueQueueItem(sessionID string, item QueueItem) (QueueItem, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return QueueItem{}, err
	}
	defer tx.Rollback()

	var maxPos int
	if err := tx.QueryRow(
		"SELECT COALESCE(MAX(position), 0) FROM session_queue WHERE session_id = ?",
		sessionID,
	).Scan(&maxPos); err != nil {
		return QueueItem{}, err
	}
	item.SessionID = sessionID
	item.Position = maxPos + 1
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	if _, err := tx.Exec(
		"INSERT INTO session_queue (id, session_id, position, text, prompt, attachments, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		item.ID, sessionID, item.Position, item.Text,
		queuePromptJSON(item.Prompt), encodeQueueAttachments(item.Attachments), item.CreatedAt,
	); err != nil {
		return QueueItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return QueueItem{}, err
	}
	return item, nil
}

func (s *SQLiteStore) RemoveQueueItem(sessionID, itemID string) (*QueueItem, error) {
	item, err := scanQueueItem(s.db.QueryRow(
		"SELECT "+queueSelectColumns+" FROM session_queue WHERE session_id = ? AND id = ?",
		sessionID, itemID,
	))
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec("DELETE FROM session_queue WHERE session_id = ? AND id = ?", sessionID, itemID); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *SQLiteStore) PopQueueItem(sessionID string) (*QueueItem, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	item, err := scanQueueItem(tx.QueryRow(
		"SELECT "+queueSelectColumns+" FROM session_queue WHERE session_id = ? ORDER BY position ASC LIMIT 1",
		sessionID,
	))
	if err != nil {
		if err == ErrQueueItemNotFound {
			return nil, nil
		}
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM session_queue WHERE session_id = ? AND id = ?", sessionID, item.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *SQLiteStore) ClearQueue(sessionID string) error {
	_, err := s.db.Exec("DELETE FROM session_queue WHERE session_id = ?", sessionID)
	return err
}
