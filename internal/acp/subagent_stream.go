package acp

import (
	"os"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
)

type subagentEdit struct {
	path string
	old  string
}

type subagentStreamState struct {
	mu         sync.Mutex
	edits      map[string]subagentEdit
	partial    map[string]*strings.Builder
	textIDs    map[string]string
	thoughtIDs map[string]string
	callAgents map[string]string
}

func (st *subagentStreamState) textID(agentID string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.textIDs == nil {
		st.textIDs = make(map[string]string)
	}
	id := st.textIDs[agentID]
	if id == "" {
		id = uuid.NewString()
		st.textIDs[agentID] = id
	}
	return id
}

func (st *subagentStreamState) thoughtID(agentID string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.thoughtIDs == nil {
		st.thoughtIDs = make(map[string]string)
	}
	id := st.thoughtIDs[agentID]
	if id == "" {
		id = "thought-" + uuid.NewString()
		st.thoughtIDs[agentID] = id
	}
	return id
}

func (st *subagentStreamState) takeText(agentID string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	_, ok := st.textIDs[agentID]
	delete(st.textIDs, agentID)
	return ok
}

func (st *subagentStreamState) takeThought(agentID string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	_, ok := st.thoughtIDs[agentID]
	delete(st.thoughtIDs, agentID)
	return ok
}

func (st *subagentStreamState) bindCall(agentID, callID string) {
	if agentID == "" || callID == "" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.callAgents == nil {
		st.callAgents = make(map[string]string)
	}
	st.callAgents[callID] = agentID
}

func (st *subagentStreamState) resetAgent(agentID string) {
	if agentID == "" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.textIDs, agentID)
	delete(st.thoughtIDs, agentID)
	for callID, owner := range st.callAgents {
		if owner != agentID {
			continue
		}
		delete(st.partial, callID)
		delete(st.edits, callID)
		delete(st.callAgents, callID)
	}
}

func (st *subagentStreamState) appendOutput(callID, chunk string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.partial == nil {
		st.partial = make(map[string]*strings.Builder)
	}
	buf := st.partial[callID]
	if buf == nil {
		buf = &strings.Builder{}
		st.partial[callID] = buf
	}
	buf.WriteString(chunk)
	return buf.String()
}

func (st *subagentStreamState) clearOutput(callID string) {
	st.mu.Lock()
	delete(st.partial, callID)
	delete(st.callAgents, callID)
	st.mu.Unlock()
}

func (st *subagentStreamState) remember(call llm.ToolCall, path string) {
	if path == "" {
		return
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.edits == nil {
		st.edits = make(map[string]subagentEdit)
	}
	st.edits[call.ID] = subagentEdit{path: path, old: string(content)}
}

func (st *subagentStreamState) take(callID string) (subagentEdit, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	edit, ok := st.edits[callID]
	delete(st.edits, callID)
	return edit, ok
}

func (s *Server) subscribeSubagentStream() {
	if s.bus == nil {
		return
	}
	s.subStreams = &subagentStreamState{
		edits:      make(map[string]subagentEdit),
		partial:    make(map[string]*strings.Builder),
		textIDs:    make(map[string]string),
		thoughtIDs: make(map[string]string),
		callAgents: make(map[string]string),
	}
	_ = s.bus.Subscribe(agent.TopicAgentToken, s.handleSubagentToken)
	_ = s.bus.Subscribe(agent.TopicAgentMessage, s.handleSubagentMessage)
	_ = s.bus.Subscribe(agent.TopicAgentToolCall, s.handleSubagentToolCall)
	_ = s.bus.Subscribe(agent.TopicAgentToolOutput, s.handleSubagentToolOutput)
	_ = s.bus.Subscribe(agent.TopicAgentToolResult, s.handleSubagentToolResult)
}

func (s *Server) handleSubagentToken(ev agent.AgentToken) {
	acpSess, ok := s.subagentSession(ev.AgentID)
	if !ok || s.subStreams == nil {
		return
	}
	meta := Meta{"com.pegg/agentId": ev.AgentID, "com.pegg/agentName": ev.AgentName}
	if ev.Reasoning != "" {
		s.notify(acpSess.ID, SessionUpdate{
			SessionUpdate: "agent_thought_chunk",
			MessageID:     MessageId(s.subStreams.thoughtID(ev.AgentID)),
			Content:       &ContentBlock{Type: "text", Text: ev.Reasoning},
			Meta:          meta,
		})
	}
	if ev.Content != "" {
		s.notify(acpSess.ID, SessionUpdate{
			SessionUpdate: "agent_message_chunk",
			MessageID:     MessageId(s.subStreams.textID(ev.AgentID)),
			Content:       &ContentBlock{Type: "text", Text: ev.Content},
			Meta:          meta,
		})
	}
}

func (s *Server) handleSubagentMessage(ev agent.AgentMessage) {
	acpSess, ok := s.subagentSession(ev.AgentID)
	if !ok {
		return
	}
	meta := Meta{"com.pegg/agentId": ev.AgentID, "com.pegg/agentName": ev.AgentName}
	textStreamed := s.subStreams != nil && s.subStreams.takeText(ev.AgentID)
	thoughtStreamed := s.subStreams != nil && s.subStreams.takeThought(ev.AgentID)
	msg := ev.Message
	if reasoning, ok := msg.Reasoning.(string); ok && strings.TrimSpace(reasoning) != "" && !thoughtStreamed {
		s.notify(acpSess.ID, SessionUpdate{
			SessionUpdate: "agent_thought_chunk",
			MessageID:     MessageId("thought-" + uuid.NewString()),
			Content:       &ContentBlock{Type: "text", Text: reasoning},
			Meta:          meta,
		})
	}
	text := llm.MessageText(msg)
	if strings.TrimSpace(text) == "" || textStreamed {
		return
	}
	s.notify(acpSess.ID, SessionUpdate{
		SessionUpdate: "agent_message_chunk",
		MessageID:     MessageId(uuid.NewString()),
		Content:       &ContentBlock{Type: "text", Text: text},
		Meta:          meta,
	})
}

func (s *Server) handleSubagentToolCall(ev agent.AgentToolCall) {
	acpSess, ok := s.subagentSession(ev.AgentID)
	if !ok {
		return
	}
	call := ev.Call
	args := parseArgs(call.Function.Arguments)
	if s.subStreams != nil {
		s.subStreams.bindCall(ev.AgentID, call.ID)
	}
	if path, ok := toolPath(args); ok && isEditTool(call.Function.Name) && s.subStreams != nil {
		s.subStreams.remember(call, absPath(acpSess.Cwd, path))
	}
	s.notify(acpSess.ID, SessionUpdate{
		SessionUpdate: "tool_call",
		ToolCallID:    ToolCallId(call.ID),
		Title:         toolTitle(call.Function.Name, args),
		Name:          call.Function.Name,
		Kind:          toolKind(call.Function.Name),
		Status:        string(ToolCallPending),
		RawInput:      args,
		Locations:     toolLocations(acpSess.Cwd, args),
		Meta:          Meta{"com.pegg/agentId": ev.AgentID, "com.pegg/agentName": ev.AgentName},
	})
}

func (s *Server) handleSubagentToolOutput(ev agent.AgentToolOutput) {
	acpSess, ok := s.subagentSession(ev.AgentID)
	if !ok || ev.CallID == "" || ev.Chunk == "" || s.subStreams == nil {
		return
	}
	s.subStreams.bindCall(ev.AgentID, ev.CallID)
	raw := truncate(s.subStreams.appendOutput(ev.CallID, ev.Chunk), 128*1024)
	s.notify(acpSess.ID, SessionUpdate{
		SessionUpdate: "tool_call_update",
		ToolCallID:    ToolCallId(ev.CallID),
		Name:          ev.ToolName,
		Status:        string(ToolCallInProgress),
		RawOutput:     raw,
		Meta:          Meta{"com.pegg/agentId": ev.AgentID, "com.pegg/agentName": ev.AgentName},
	})
}

func (s *Server) handleSubagentToolResult(ev agent.AgentToolResult) {
	acpSess, ok := s.subagentSession(ev.AgentID)
	if !ok {
		return
	}
	if s.subStreams != nil {
		s.subStreams.clearOutput(ev.CallID)
	}
	status := ToolCallCompleted
	errText := ""
	if ev.Err != nil {
		status = ToolCallFailed
		errText = ev.Err.Error()
	}
	m := Meta{"com.pegg/agentId": ev.AgentID, "com.pegg/agentName": ev.AgentName}
	if errText != "" {
		m["com.pegg/error"] = errText
	}
	if atts := fileAttachments(ev.Attachments); len(atts) > 0 {
		m["com.pegg/attachments"] = atts
	}
	update := SessionUpdate{
		SessionUpdate: "tool_call_update",
		ToolCallID:    ToolCallId(ev.CallID),
		Name:          ev.ToolName,
		Status:        string(status),
		RawOutput:     truncate(ev.Output, 128*1024),
		Meta:          m,
	}
	if status == ToolCallCompleted && s.subStreams != nil && isEditTool(ev.ToolName) {
		if edit, ok := s.subStreams.take(ev.CallID); ok {
			content, err := os.ReadFile(edit.path)
			if err == nil {
				old := truncate(edit.old, 2*1024*1024)
				update.Content = []ToolCallContent{{
					Type: "diff",
					Diff: &Diff{
						Path:    edit.path,
						OldText: &old,
						NewText: truncate(string(content), 2*1024*1024),
					},
				}}
				update.Locations = []ToolCallLocation{{Path: edit.path}}
			}
		}
	}
	s.notify(acpSess.ID, update)
}
