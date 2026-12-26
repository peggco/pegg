package acp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/session"
)

const (
	permissionQuestionID = "decision"
	permissionTimeout    = 10 * time.Minute
	askTimeout           = 30 * time.Minute
)

type askParams struct {
	SessionID string              `json:"sessionId"`
	AgentID   string              `json:"agentId,omitempty"`
	AgentName string              `json:"agentName,omitempty"`
	Questions []agent.AskQuestion `json:"questions"`
}

type askResult struct {
	Answers map[string]string `json:"answers"`
}

type permissionRequestParams struct {
	Meta      Meta               `json:"_meta,omitempty"`
	SessionID SessionId          `json:"sessionId"`
	ToolCall  permissionToolCall `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type permissionToolCall struct {
	Meta       Meta       `json:"_meta,omitempty"`
	ToolCallID ToolCallId `json:"toolCallId"`
	Title      string     `json:"title,omitempty"`
	Kind       ToolKind   `json:"kind,omitempty"`
	RawInput   any        `json:"rawInput,omitempty"`
}

func (s *Server) subscribeAsk() {
	if s.bus == nil {
		return
	}
	_ = s.bus.Subscribe(agent.TopicAgentAsk, s.handleAgentAsk)
	_ = s.bus.Subscribe(agent.TopicAgentStarted, s.handleAgentStarted)
	_ = s.bus.Subscribe(session.TopicRunAskResolved, s.handleRunAskResolved)
	_ = s.bus.Subscribe(session.TopicSessionUpdated, s.handleSessionUpdated)
	_ = s.bus.Subscribe(session.TopicSessionCreated, s.handleSessionCreated)
	_ = s.bus.Subscribe(session.TopicSessionDeleted, s.handleSessionDeleted)
	_ = s.bus.Subscribe(session.TopicSessionQueue, s.handleSessionQueueChanged)
	s.subscribeChangeJournal()
	s.subscribeAgentRetryNotices()
	s.subscribeSubagents()
}

func (s *Server) handleSessionCreated(session.SessionCreated) {
	s.notifySessionsChanged()
}

func (s *Server) handleSessionDeleted(session.SessionDeleted) {
	s.notifySessionsChanged()
}

func (s *Server) handleAgentStarted(ev agent.AgentStarted) {
	if ev.AgentID == "" || ev.ParentAgentID == "" {
		return
	}
	s.mu.Lock()
	sessionID, ok := s.agents[ev.ParentAgentID]
	if ok {
		s.agents[ev.AgentID] = sessionID
	}
	if ev.DisplayName != "" {
		s.taskNames[ev.AgentID] = ev.DisplayName
	}
	s.subagentStart[ev.AgentID] = time.Now()
	s.mu.Unlock()
	if !ok {
		return
	}
	meta := Meta{"com.pegg/agentId": ev.AgentID, "com.pegg/agentName": ev.AgentName}
	if ev.DisplayName != "" {
		meta["com.pegg/taskName"] = ev.DisplayName
	}
	s.notifyPegg(sessionID, SessionUpdate{
		SessionUpdate: "subagent",
		Status:        "running",
		Meta:          meta,
	})
}

func (s *Server) handleAgentAsk(ev agent.AgentAsk) {
	acpSess, ok := s.sessionForAgent(ev.AgentID)
	if !ok {
		s.bus.Publish(agent.TopicAgentAskAnswer, agent.AgentAskAnswer{
			AgentID:   ev.AgentID,
			RequestID: ev.RequestID,
			Answers:   deniedAnswers(ev.Questions),
		})
		return
	}

	ctx, ok := acpSess.PromptContext()
	if !ok || ctx == nil {
		ctx = context.Background()
	}

	askCtx, cancel := context.WithCancel(ctx)
	key := "agent:" + ev.AgentID
	if s.runs != nil && acpSess.PeggSessionID != "" {
		if active, aerr := s.runs.Active(acpSess.PeggSessionID); aerr == nil && active != nil {
			key = "run:" + active.ID
		}
	}
	p := s.registerAsk(key, acpSess.ID, cancel)
	answers, err := s.askClient(askCtx, acpSess, ev)
	s.endAsk(key)
	if p.resolved.Load() {
		return
	}
	if err != nil {
		s.log.Fdebug("acp: ask failed: %v", err)
		answers = deniedAnswers(ev.Questions)
	}
	if answers == nil {
		answers = map[string]string{}
	}
	s.bus.Publish(agent.TopicAgentAskAnswer, agent.AgentAskAnswer{
		AgentID:   ev.AgentID,
		RequestID: ev.RequestID,
		Answers:   answers,
	})
}

type pendingAsk struct {
	acpSessionID string
	cancel       context.CancelFunc
	resolved     atomic.Bool
}

func (s *Server) registerAsk(key, acpSessionID string, cancel context.CancelFunc) *pendingAsk {
	p := &pendingAsk{acpSessionID: acpSessionID, cancel: cancel}
	s.askMu.Lock()
	s.pendingAsks[key] = p
	s.askMu.Unlock()
	return p
}

func (s *Server) endAsk(key string) {
	s.askMu.Lock()
	delete(s.pendingAsks, key)
	s.askMu.Unlock()
}

func (s *Server) resolveAsk(key, runID, agentID, fallbackSessionID string) {
	s.askMu.Lock()
	p := s.pendingAsks[key]
	if p != nil {
		delete(s.pendingAsks, key)
		p.resolved.Store(true)
		p.cancel()
		if fallbackSessionID == "" {
			fallbackSessionID = p.acpSessionID
		}
	}
	s.askMu.Unlock()
	if fallbackSessionID == "" {
		return
	}
	s.notifyPegg(fallbackSessionID, SessionUpdate{
		SessionUpdate: "run_ask_resolved",
		Meta:          Meta{"com.pegg/runId": runID, "com.pegg/agentId": agentID},
	})
}

func (s *Server) handleRunAskResolved(e session.RunAskResolved) {
	s.resolveAsk("agent:"+e.AgentID, e.RunID, e.AgentID, "")
	s.resolveAsk("run:"+e.RunID, e.RunID, e.AgentID, "")
}

func (s *Server) handleSessionUpdated(e session.SessionUpdated) {
	s.notifySessionsChanged()
	if s.sessions == nil {
		return
	}
	sess, err := s.sessions.Get(e.SessionID)
	if err != nil {
		return
	}
	if sess.Mode == "" {
		return
	}
	mode := agent.NormalizeMode(agent.Mode(sess.Mode))
	s.mu.RLock()
	var targets []*ACPSession
	for _, acpSess := range s.active {
		if acpSess.PeggSessionID == e.SessionID {
			targets = append(targets, acpSess)
		}
	}
	s.mu.RUnlock()
	for _, acpSess := range targets {
		changed := false
		if acpSess.Agent != nil && acpSess.Agent.CurrentMode() != mode {
			acpSess.Agent.SetMode(mode)
			changed = true
		}
		if changed {
			s.notifyMode(acpSess.ID, string(mode))
		}
	}
}

func (s *Server) askClient(ctx context.Context, acpSess *ACPSession, ev agent.AgentAsk) (map[string]string, error) {
	if len(ev.Questions) == 1 && isPermissionQuestion(ev.Questions[0]) {
		return s.askPermission(ctx, acpSess, ev)
	}
	if s.clientSupportsElicitation("form") {
		return s.askElicitation(ctx, acpSess, ev)
	}
	return s.askQuestions(ctx, acpSess, ev)
}

func (s *Server) askElicitation(ctx context.Context, acpSess *ACPSession, ev agent.AgentAsk) (map[string]string, error) {
	params := askToElicitation(acpSess.ID, ev)
	res, err := s.Elicit(ctx, params)
	if err != nil {
		return nil, err
	}
	if res.Action == "accept" {
		return elicitationAnswers(ev.Questions, res.Content), nil
	}
	return deniedAnswers(ev.Questions), nil
}

func isPermissionQuestion(q agent.AskQuestion) bool {
	return q.ID == permissionQuestionID
}

func planFilePath(cwd string) string {
	plansDir := filepath.Join(cwd, ".pegg", "plans")
	if root, _, err := config.ProjectRootFor(cwd); err == nil && root != "" {
		plansDir = filepath.Join(root, "plans")
	}
	if newest := newestPlanFile(plansDir); newest != "" {
		return newest
	}
	return filepath.Join(plansDir, "plan.md")
}

func newestPlanFile(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var (
		newest     string
		newestTime time.Time
	)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if newest == "" || info.ModTime().After(newestTime) {
			newest = filepath.Join(dir, entry.Name())
			newestTime = info.ModTime()
		}
	}
	return newest
}

func (s *Server) askPermission(ctx context.Context, acpSess *ACPSession, ev agent.AgentAsk) (map[string]string, error) {
	q := ev.Questions[0]
	question := q.Question
	if strings.Contains(question, "exitplanmode") {
		if data, err := os.ReadFile(planFilePath(acpSess.Cwd)); err == nil {
			question += "\n\nPlan file:\n" + truncate(string(data), 128*1024)
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, permissionTimeout)
	defer cancel()

	params := permissionRequestParams{
		SessionID: SessionId(acpSess.ID),
		Meta:      Meta{"com.pegg/question": question},
		ToolCall: permissionToolCall{
			ToolCallID: ToolCallId("perm-" + q.ID),
			Title:      q.Question,
			Kind:       ToolKindOther,
		},
		Options: []PermissionOption{
			{OptionId: "allow_once", Name: "Allow", Kind: PermAllowOnce},
			{OptionId: "allow_always", Name: "Allow All", Kind: PermAllowAlways},
			{OptionId: "reject_once", Name: "Reject", Kind: PermRejectOnce},
			{OptionId: "reject_always", Name: "Reject Always", Kind: PermRejectAlways},
		},
	}
	raw, err := s.client.call(callCtx, "session/request_permission", params, permissionTimeout)
	if err != nil {
		return nil, err
	}
	option, err := parsePermissionOutcome(raw)
	if err != nil {
		return nil, err
	}
	switch option {
	case "allow_once", "allow", "Allow":
		return map[string]string{"decision": "Allow"}, nil
	case "allow_always", "Allow All":
		return map[string]string{"decision": "Allow All"}, nil
	default:
		return map[string]string{"decision": "Reject"}, nil
	}
}

func (s *Server) askQuestions(ctx context.Context, acpSess *ACPSession, ev agent.AgentAsk) (map[string]string, error) {
	params := askParams{
		SessionID: acpSess.ID,
		AgentID:   ev.AgentID,
		AgentName: ev.AgentName,
		Questions: ev.Questions,
	}
	raw, err := s.client.call(ctx, "_pegg/ask", params, askTimeout)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result askResult `json:"result"`
		Error  *RPCError `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("acp: parse ask response: %w", err)
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	if resp.Result.Answers == nil {
		return map[string]string{}, nil
	}
	return resp.Result.Answers, nil
}

func parsePermissionOutcome(raw json.RawMessage) (string, error) {
	var resp struct {
		Result struct {
			Outcome any    `json:"outcome"`
			Option  string `json:"optionId,omitempty"`
		} `json:"result"`
		Error *RPCError `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("acp: parse permission response: %w", err)
	}
	if resp.Error != nil {
		return "", resp.Error
	}
	if resp.Result.Option != "" {
		return resp.Result.Option, nil
	}
	switch v := resp.Result.Outcome.(type) {
	case string:
		return v, nil
	case map[string]any:
		if id, _ := v["optionId"].(string); id != "" {
			return id, nil
		}
		if kind, _ := v["outcome"].(string); kind != "" {
			return kind, nil
		}
	}
	return "", fmt.Errorf("acp: permission response missing outcome")
}

func deniedAnswers(questions []agent.AskQuestion) map[string]string {
	if len(questions) == 0 {
		return map[string]string{}
	}
	if isPermissionQuestion(questions[0]) {
		return map[string]string{"decision": "Reject"}
	}
	out := make(map[string]string, len(questions))
	for _, q := range questions {
		if q.Type == "boolean" {
			out[q.ID] = "false"
			continue
		}
		out[q.ID] = ""
	}
	return out
}
