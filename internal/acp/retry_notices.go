package acp

import "github.com/peggco/pegg/internal/agent"

func (s *Server) subscribeAgentRetryNotices() {
	if s.bus == nil {
		return
	}
	_ = s.bus.Subscribe(agent.TopicErrorMessage, s.handleAgentRetryError)
}

func (s *Server) handleAgentRetryError(ev agent.ErrorMessage) {
	if ev.Message == "" {
		return
	}
	acpSess, ok := s.sessionForAgent(ev.AgentID)
	if !ok {
		return
	}
	s.notifyNotice(acpSess.ID, NoticeWarning, "Agent warning", ev.Message)
}
