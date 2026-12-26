package session

import "time"

func copyQueueItem(item QueueItem) QueueItem {
	if len(item.Attachments) > 0 {
		item.Attachments = append([]QueueAttachment(nil), item.Attachments...)
	}
	return item
}

func (s *JSONStore) ListQueue(sessionID string) ([]QueueItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, err := s.loadRuns()
	if err != nil {
		return nil, err
	}
	var items []QueueItem
	for _, item := range f.Queue {
		if item.SessionID != sessionID {
			continue
		}
		items = append(items, copyQueueItem(item))
	}
	for i := range items {
		items[i].Position = i + 1
	}
	return items, nil
}

func (s *JSONStore) EnqueueQueueItem(sessionID string, item QueueItem) (QueueItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadRuns()
	if err != nil {
		return QueueItem{}, err
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	pos := 0
	for _, existing := range f.Queue {
		if existing.SessionID == sessionID {
			pos++
		}
	}
	item.SessionID = sessionID
	item.Position = pos + 1
	f.Queue = append(f.Queue, copyQueueItem(item))
	if err := s.persistRuns(f); err != nil {
		return QueueItem{}, err
	}
	return item, nil
}

func (s *JSONStore) RemoveQueueItem(sessionID, itemID string) (*QueueItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadRuns()
	if err != nil {
		return nil, err
	}
	for i, item := range f.Queue {
		if item.SessionID == sessionID && item.ID == itemID {
			removed := copyQueueItem(item)
			f.Queue = append(f.Queue[:i], f.Queue[i+1:]...)
			if err := s.persistRuns(f); err != nil {
				return nil, err
			}
			return &removed, nil
		}
	}
	return nil, ErrQueueItemNotFound
}

func (s *JSONStore) PopQueueItem(sessionID string) (*QueueItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadRuns()
	if err != nil {
		return nil, err
	}
	for i, item := range f.Queue {
		if item.SessionID == sessionID {
			removed := copyQueueItem(item)
			f.Queue = append(f.Queue[:i], f.Queue[i+1:]...)
			if err := s.persistRuns(f); err != nil {
				return nil, err
			}
			return &removed, nil
		}
	}
	return nil, nil
}

func (s *JSONStore) ClearQueue(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadRuns()
	if err != nil {
		return err
	}
	kept := make([]QueueItem, 0, len(f.Queue))
	for _, item := range f.Queue {
		if item.SessionID == sessionID {
			continue
		}
		kept = append(kept, item)
	}
	f.Queue = kept
	return s.persistRuns(f)
}
