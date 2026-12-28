package btw

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/utils/query"
)

type discardHandler struct{}

func (discardHandler) Write(logger.Record) error { return nil }
func (discardHandler) Close() error              { return nil }

type captureProvider struct {
	mu       sync.Mutex
	requests []*llm.Request
}

func (p *captureProvider) Name() string { return "mock" }

func (p *captureProvider) ListModels(context.Context) ([]llm.Model, error) {
	return []llm.Model{{ID: "mock-model"}}, nil
}

func (p *captureProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return nil, errors.New("unexpected non-stream chat")
}

func (p *captureProvider) ChatStream(_ context.Context, req *llm.Request, handler llm.StreamHandler) error {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	p.mu.Unlock()
	if err := handler(llm.StreamChunk{Content: "side answer"}); err != nil {
		return err
	}
	return handler(llm.StreamChunk{FinishReason: llm.FinishReasonStop, IsDone: true})
}

func (p *captureProvider) lastRequest() *llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		return nil
	}
	return p.requests[len(p.requests)-1]
}

func newTestSessionManager(t *testing.T, bus event.Bus) *session.Manager {
	t.Helper()
	store, err := session.NewJSONStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("json store: %v", err)
	}
	return session.NewManager(store, bus, logger.New(logger.LevelDebug, discardHandler{}))
}

func TestStartRequiresValidOptions(t *testing.T) {
	parent := agent.New("orchestrator", agent.WithProvider(&captureProvider{}))
	if _, err := Start(context.Background(), Options{}); err == nil {
		t.Fatal("expected error for nil parent")
	}
	if _, err := Start(context.Background(), Options{Parent: parent, ParentSessionID: "s", Sessions: newTestSessionManager(t, event.New()), Question: " "}); err == nil {
		t.Fatal("expected error for empty question")
	}
	if _, err := Start(context.Background(), Options{Parent: parent, Question: "q"}); err == nil {
		t.Fatal("expected error for missing session")
	}
}

func TestStartRunsForkedSideAgentWithParentHistory(t *testing.T) {
	bus := event.New()
	mgr := newTestSessionManager(t, bus)
	rec := session.NewRecorder(mgr, logger.New(logger.LevelDebug, discardHandler{}))
	if err := rec.Start(bus); err != nil {
		t.Fatalf("recorder start: %v", err)
	}
	defer rec.Stop(bus)

	provider := &captureProvider{}
	parent := agent.New("orchestrator",
		agent.WithModel(llm.Model{ID: "mock-model"}),
		agent.WithProvider(provider),
		agent.WithSystemPrompt("parent system prompt"),
		agent.WithBus(bus),
	)
	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:   parent.ID,
		AgentName: parent.Name,
		Model:     llm.Model{ID: "mock-model"},
		Provider:  provider,
		Agent:     parent,
	})
	parentSessionID := parent.SessionID()
	if parentSessionID == "" {
		t.Fatal("recorder did not bind parent session")
	}
	if _, err := mgr.AppendMessage(parentSessionID, llm.UserMessage("parent question")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if _, err := mgr.AppendMessage(parentSessionID, llm.AssistantMessage("parent answer")); err != nil {
		t.Fatalf("append assistant: %v", err)
	}

	started := make(chan agent.AgentStarted, 1)
	_ = bus.Subscribe(agent.TopicAgentStarted, func(e agent.AgentStarted) {
		if e.ParentAgentID == parent.ID {
			started <- e
		}
	})
	finished := make(chan agent.AgentFinished, 1)
	_ = bus.Subscribe(agent.TopicAgentFinished, func(e agent.AgentFinished) {
		finished <- e
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	agentID, err := Start(ctx, Options{
		Parent:          parent,
		ParentSessionID: parentSessionID,
		Sessions:        mgr,
		Question:        "what is the status?",
		Bus:             bus,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	var startedEvent agent.AgentStarted
	select {
	case startedEvent = <-started:
	case <-ctx.Done():
		t.Fatal("timed out waiting for side agent to start")
	}
	if startedEvent.AgentID != agentID {
		t.Fatalf("started agent id = %q, want %q", startedEvent.AgentID, agentID)
	}
	if startedEvent.ParentAgentID != parent.ID || startedEvent.AgentName != Name || startedEvent.DisplayName != Name {
		t.Fatalf("unexpected started event: %+v", startedEvent)
	}
	side := startedEvent.Agent
	if side == nil {
		t.Fatal("started event missing agent")
	}
	for _, name := range disabledTools {
		if !side.IsToolDisabled(name) {
			t.Errorf("side agent tool %q is not disabled", name)
		}
	}

	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal("timed out waiting for side agent to finish")
	}

	req := provider.lastRequest()
	if req == nil {
		t.Fatal("provider did not receive request")
	}
	if len(req.Messages) < 4 {
		t.Fatalf("messages = %d, want system + 2 history + question", len(req.Messages))
	}
	if req.Messages[0].Role != llm.RoleSystem || req.Messages[0].Content != "parent system prompt" {
		t.Fatalf("system message = %+v", req.Messages[0])
	}
	if req.Messages[1].Role != llm.RoleUser || req.Messages[2].Role != llm.RoleAssistant {
		t.Fatalf("history messages = %+v", req.Messages[1:3])
	}
	last := req.Messages[len(req.Messages)-1]
	if last.Role != llm.RoleUser || !strings.Contains(messageText(last.Content), "what is the status?") {
		t.Fatalf("last message = %+v", last)
	}

	parentMsgs, err := mgr.Messages(parentSessionID)
	if err != nil {
		t.Fatalf("parent messages: %v", err)
	}
	if len(parentMsgs) != 2 {
		t.Fatalf("parent messages = %d, want 2 (unchanged)", len(parentMsgs))
	}
	childSess, err := findChildSession(mgr, parentSessionID)
	if err != nil {
		t.Fatalf("find child session: %v", err)
	}
	if !childSess.IsSubagent || childSess.ParentID != parentSessionID {
		t.Fatalf("child session = %+v", childSess)
	}
	if !strings.HasSuffix(childSess.Title, Name) {
		t.Fatalf("child title = %q, want suffix %q", childSess.Title, Name)
	}
	childMsgs, err := mgr.Messages(childSess.ID)
	if err != nil {
		t.Fatalf("child messages: %v", err)
	}
	if len(childMsgs) == 0 {
		t.Fatal("expected side question/answer persisted in child session")
	}
}

func findChildSession(mgr *session.Manager, parentID string) (*session.Session, error) {
	all, _, err := mgr.List(query.Query{})
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ParentID == parentID && all[i].IsSubagent {
			return &all[i], nil
		}
	}
	return nil, errors.New("child session not found")
}

func messageText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case llm.Content:
		return v.Text
	default:
		return ""
	}
}
