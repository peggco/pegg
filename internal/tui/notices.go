package tui

import (
	"strings"
	"sync"
	"time"

	"github.com/peggco/pegg/internal/tui/components"
)

const (
	noticeMaxItems     = 4
	noticeErrorBase    = 10 * time.Second
	noticeWarningBase  = 6500 * time.Millisecond
	noticeInfoBase     = 4500 * time.Millisecond
	noticeErrorExtra   = 6 * time.Second
	noticeWarningExtra = 4500 * time.Millisecond
	noticeInfoExtra    = 3500 * time.Millisecond
)

type noticeItem struct {
	id        uint64
	level     components.NoticeLevel
	text      string
	key       string
	expiresAt time.Time
}

type noticeCenter struct {
	mu       sync.Mutex
	nextID   uint64
	items    []*noticeItem
	timers   map[uint64]*time.Timer
	onChange func()
}

func newNoticeCenter(onChange func()) *noticeCenter {
	return &noticeCenter{timers: make(map[uint64]*time.Timer), onChange: onChange}
}

// noticeDuration keeps errors readable long enough to be understood and
// stretches longer messages without letting notifications linger forever.
func noticeDuration(level components.NoticeLevel, text string) time.Duration {
	base := noticeInfoBase
	extraCap := noticeInfoExtra
	perChar := 25 * time.Millisecond
	switch level {
	case components.NoticeError:
		base = noticeErrorBase
		extraCap = noticeErrorExtra
		perChar = 45 * time.Millisecond
	case components.NoticeWarning:
		base = noticeWarningBase
		extraCap = noticeWarningExtra
		perChar = 35 * time.Millisecond
	}
	extra := time.Duration(len([]rune(strings.TrimSpace(text)))) * perChar
	if extra > extraCap {
		extra = extraCap
	}
	return base + extra
}

func (c *noticeCenter) Push(level components.NoticeLevel, text, key string) uint64 {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	now := time.Now()
	duration := noticeDuration(level, text)
	c.mu.Lock()
	var existing *noticeItem
	for _, it := range c.items {
		if key != "" {
			if it.key == key {
				existing = it
				break
			}
		} else if it.key == "" && it.level == level && it.text == text {
			existing = it
			break
		}
	}
	if existing != nil {
		existing.level = level
		existing.text = text
		existing.expiresAt = now.Add(duration)
		c.scheduleLocked(existing)
		id := existing.id
		c.mu.Unlock()
		c.changed()
		return id
	}
	c.nextID++
	item := &noticeItem{
		id:        c.nextID,
		level:     level,
		text:      text,
		key:       key,
		expiresAt: now.Add(duration),
	}
	c.items = append(c.items, item)
	for len(c.items) > noticeMaxItems {
		old := c.items[0]
		c.stopTimerLocked(old.id)
		c.items = c.items[1:]
	}
	c.scheduleLocked(item)
	id := item.id
	c.mu.Unlock()
	c.changed()
	return id
}

func (c *noticeCenter) scheduleLocked(item *noticeItem) {
	if timer := c.timers[item.id]; timer != nil {
		timer.Stop()
	}
	delay := time.Until(item.expiresAt)
	if delay < time.Millisecond {
		delay = time.Millisecond
	}
	id := item.id
	expected := item.expiresAt
	c.timers[id] = time.AfterFunc(delay, func() {
		c.expire(id, expected)
	})
}

func (c *noticeCenter) expire(id uint64, expected time.Time) {
	c.mu.Lock()
	index := -1
	for i, item := range c.items {
		if item.id == id {
			index = i
			break
		}
	}
	if index < 0 {
		delete(c.timers, id)
		c.mu.Unlock()
		return
	}
	item := c.items[index]
	if time.Now().Before(item.expiresAt) || !item.expiresAt.Equal(expected) {
		c.scheduleLocked(item)
		c.mu.Unlock()
		return
	}
	delete(c.timers, id)
	c.items = append(c.items[:index], c.items[index+1:]...)
	c.mu.Unlock()
	c.changed()
}

func (c *noticeCenter) stopTimerLocked(id uint64) {
	if timer := c.timers[id]; timer != nil {
		timer.Stop()
		delete(c.timers, id)
	}
}

func (c *noticeCenter) Dismiss(id uint64) {
	c.mu.Lock()
	index := -1
	for i, item := range c.items {
		if item.id == id {
			index = i
			break
		}
	}
	if index < 0 {
		c.mu.Unlock()
		return
	}
	c.stopTimerLocked(id)
	c.items = append(c.items[:index], c.items[index+1:]...)
	c.mu.Unlock()
	c.changed()
}

func (c *noticeCenter) DismissKey(key string) {
	if key == "" {
		return
	}
	c.mu.Lock()
	var kept []*noticeItem
	changed := false
	for _, item := range c.items {
		if item.key == key {
			c.stopTimerLocked(item.id)
			changed = true
			continue
		}
		kept = append(kept, item)
	}
	if changed {
		c.items = kept
	}
	c.mu.Unlock()
	if changed {
		c.changed()
	}
}

func (c *noticeCenter) Snapshot() []components.Notice {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]components.Notice, 0, len(c.items))
	for _, item := range c.items {
		out = append(out, components.Notice{ID: item.id, Level: item.level, Text: item.text})
	}
	return out
}

func (c *noticeCenter) Close() {
	c.mu.Lock()
	for id, timer := range c.timers {
		timer.Stop()
		delete(c.timers, id)
	}
	c.items = nil
	c.mu.Unlock()
}

func (c *noticeCenter) changed() {
	if c.onChange != nil {
		c.onChange()
	}
}
