package session

import (
	"time"

	"github.com/peggco/pegg/internal/llm"
)

const InterruptAutoRevertWindow = 10 * time.Second

func ShouldAutoRevertInterrupt(outputStarted bool, elapsed time.Duration) bool {
	if !outputStarted {
		return true
	}
	return elapsed <= InterruptAutoRevertWindow
}

func (m *Manager) UserMessageAfter(sessionID string, afterSeq int) (Message, bool) {
	if m == nil || sessionID == "" {
		return Message{}, false
	}
	msgs, err := m.Messages(sessionID)
	if err != nil {
		return Message{}, false
	}
	for _, msg := range msgs {
		if msg.Seq <= afterSeq {
			continue
		}
		if msg.Role == llm.RoleUser {
			return msg, true
		}
	}
	return Message{}, false
}

func (m *Manager) LastMessageSeq(sessionID string) int {
	if m == nil || sessionID == "" {
		return 0
	}
	msgs, err := m.Messages(sessionID)
	if err != nil {
		return 0
	}
	last := 0
	for _, msg := range msgs {
		if msg.Seq > last {
			last = msg.Seq
		}
	}
	return last
}
