package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	agentmw "github.com/peggco/pegg/internal/agent/middleware"
	"github.com/peggco/pegg/internal/agent/tool"
	"github.com/peggco/pegg/internal/builtin/middlewares/compaction"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/live"
	"github.com/peggco/pegg/internal/llm"
	runpkg "github.com/peggco/pegg/internal/run"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

type compactOnceMiddleware struct {
	agentmw.BaseMiddleware
	armed bool
	fired bool
}

func (m *compactOnceMiddleware) AfterLLM(context.Context, *llm.Request, *llm.Response) error {
	m.armed = true
	return nil
}

func (m *compactOnceMiddleware) BeforeLLM(ctx context.Context, _ *llm.Request) error {
	if !m.armed || m.fired {
		return nil
	}
	m.fired = true
	time.Sleep(200 * time.Millisecond)
	a := agent.FromContext(ctx)
	if a == nil || a.Bus == nil {
		return nil
	}
	a.Bus.Publish(compaction.TopicCompactionFinished, compaction.Event{
		AgentID:           a.ID,
		AgentName:         a.Name,
		Strategy:          "summarization",
		Messages:          1,
		Tokens:            10,
		CompactedMessages: []llm.Message{llm.SystemMessage("[context compacted]")},
	})
	return nil
}

type compactingToolProvider struct {
	step int
}

func (p *compactingToolProvider) Name() string { return "compaction-provider" }

func (p *compactingToolProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{Choices: []llm.Choice{{Message: &llm.Message{Role: llm.RoleAssistant, Content: "answer-once"}}}}, nil
}

func (p *compactingToolProvider) ChatStream(_ context.Context, _ *llm.Request, handler llm.StreamHandler) error {
	p.step++
	switch p.step {
	case 1:
		if err := handler(llm.StreamChunk{ToolCalls: []llm.ToolCall{{
			Index: 0, ID: "call-1", Type: "function",
			Function: llm.Function{Name: "echo", Arguments: `{"value":"one"}`},
		}}}); err != nil {
			return err
		}
		return handler(llm.StreamChunk{FinishReason: llm.FinishReasonToolCalls, IsDone: true})
	case 2:
		if err := handler(llm.StreamChunk{ToolCalls: []llm.ToolCall{{
			Index: 0, ID: "call-2", Type: "function",
			Function: llm.Function{Name: "echo", Arguments: `{"value":"two"}`},
		}}}); err != nil {
			return err
		}
		return handler(llm.StreamChunk{FinishReason: llm.FinishReasonToolCalls, IsDone: true})
	}
	if err := handler(llm.StreamChunk{Content: "answer-once"}); err != nil {
		return err
	}
	return handler(llm.StreamChunk{FinishReason: llm.FinishReasonStop, IsDone: true})
}

func (p *compactingToolProvider) ListModels(context.Context) ([]llm.Model, error) { return nil, nil }

func TestCompactionDoesNotDuplicateLiveEvents(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := session.NewSQLiteStore()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bus := event.New()
	log := logger.New(logger.LevelError)
	mgr := session.NewManager(store, bus, log)
	coord := runpkg.New(mgr, bus, log)
	t.Cleanup(coord.Stop)
	hub := live.New(coord, mgr, bus, log)
	t.Cleanup(hub.Close)
	rec := session.NewRecorder(mgr, log)
	if err := rec.Start(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Stop(bus) })

	sess, err := mgr.Create(session.CreateOptions{Provider: "compaction-provider", Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	echo := tool.NewSpec("echo", "", map[string]any{"type": "object"}, func(_ context.Context, args string) (string, error) {
		if strings.Contains(args, "two") {
			return "tool-output-two", nil
		}
		return "tool-output-one", nil
	})
	orch := agent.New("orch",
		agent.WithProvider(&compactingToolProvider{}),
		agent.WithModel(llm.Model{ID: "model"}),
		agent.WithTool(echo),
		agent.WithMiddleware(&compactOnceMiddleware{}),
	)
	app := &App{
		bus: bus, deps: settings.Deps{Sessions: mgr, Runs: coord, Live: hub, Agent: orch, Bus: bus},
		agent: orch, chat: components.NewChat(), ctx: context.Background(), mode: agent.ModeAuto,
		subs: map[string]*agentTranscript{}, subItemByID: map[string]*components.ChatItem{},
	}
	t.Cleanup(app.stopAttach)
	if err := app.subscribeChat(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.unsubscribeChat(bus) })

	msgs, _ := mgr.Messages(sess.ID)
	app.activateSession(settings.SessionInfo{ID: sess.ID, Title: sess.Title, Provider: sess.Provider, Model: sess.Model, Messages: msgs})

	go app.runAgentWithAttachments("prompt-once", nil)
	waitFor(t, 5*time.Second, func() bool {
		text, _ := transcriptText(app)
		app.chatMu.Lock()
		running := app.running
		attached := app.attachRunID != ""
		app.chatMu.Unlock()
		return strings.Contains(text, "answer-once") && !running && !attached
	})
	time.Sleep(200 * time.Millisecond)

	_, items := transcriptText(app)
	var all strings.Builder
	for _, it := range items {
		all.WriteString(it.Text)
		all.WriteString("\n")
		all.WriteString(it.ToolOutput)
		all.WriteString("\n")
		all.WriteString(it.ToolArgs)
		all.WriteString("\n")
	}
	text := all.String()
	if got := strings.Count(text, "prompt-once"); got != 1 {
		t.Fatalf("user prompt rendered %d times: %q", got, text)
	}
	if got := strings.Count(text, "tool-output-one"); got != 1 {
		t.Fatalf("first tool output rendered %d times: %q", got, text)
	}
	if got := strings.Count(text, "tool-output-two"); got != 1 {
		t.Fatalf("tool output after compaction rendered %d times: %q", got, text)
	}
	assistantCount := 0
	for _, it := range items {
		if it.Kind == components.ItemAssistant {
			assistantCount += strings.Count(it.Text, "answer-once")
		}
	}
	if assistantCount != 1 {
		t.Fatalf("assistant answer rendered %d times: %q", assistantCount, text)
	}
	compactions, toolItems := 0, 0
	for _, it := range items {
		switch it.Kind {
		case components.ItemCompaction:
			compactions++
		case components.ItemTool:
			toolItems++
		}
	}
	if compactions != 1 {
		t.Fatalf("compaction notice rendered %d times, want 1", compactions)
	}
	if toolItems != 2 {
		t.Fatalf("tool cards rendered %d times, want 2", toolItems)
	}
}

func TestAppRevertBeforeCompactionDetachesChain(t *testing.T) {
	a, mgr := newSessionApp(t)
	dir, _ := os.Getwd()
	src, err := mgr.Create(session.CreateOptions{Title: "S", Provider: "p", Model: "m", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(src.ID, llm.Message{Role: llm.RoleUser, Content: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(src.ID, llm.Message{Role: llm.RoleAssistant, Content: "reply"}); err != nil {
		t.Fatal(err)
	}
	targetMsg, err := mgr.AppendMessage(src.ID, llm.Message{Role: llm.RoleUser, Content: "second"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(src.ID, llm.Message{Role: llm.RoleAssistant, Content: "reply2"}); err != nil {
		t.Fatal(err)
	}
	child, err := mgr.CompactSession(src.ID, []llm.Message{
		llm.SystemMessage("summary"),
		llm.UserMessage("second"),
	}, "summarization")
	if err != nil {
		t.Fatal(err)
	}

	info, ok := a.sessionInfoFor(child.ID)
	if !ok {
		t.Fatal("child session info not loaded")
	}
	a.activateSession(info)

	a.loadMore()

	var target *components.ChatItem
	for _, it := range a.chat.Items() {
		if it.Kind == components.ItemUser && it.Text == "second" && it.MsgSessionID == src.ID {
			target = it
			break
		}
	}
	if target == nil {
		t.Fatal("pre-compaction user message not loaded")
	}
	sid, mid, ok := a.resolveUserMessage(target)
	if !ok || sid != src.ID || mid != targetMsg.ID {
		t.Fatalf("resolveUserMessage = (%q,%q,%v), want (%q,%q,true)", sid, mid, ok, src.ID, targetMsg.ID)
	}
	a.doRevert(sid, mid, target)

	a.chatMu.Lock()
	activeID := ""
	if a.session != nil {
		activeID = a.session.info.ID
	}
	a.chatMu.Unlock()
	if activeID != src.ID {
		t.Fatalf("active session = %q, want %q", activeID, src.ID)
	}
	latest, err := mgr.LatestInChain(src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.ID != src.ID {
		t.Fatalf("latest in chain = %q, want %q", latest.ID, src.ID)
	}
	gotChild, err := mgr.Get(child.ID)
	if err != nil {
		t.Fatalf("archived child missing: %v", err)
	}
	if gotChild.ArchivedBySnapshotID == "" {
		t.Fatal("compacted child was not detached by revert")
	}
	if got := a.home.Input().Value(); got != "second" {
		t.Fatalf("input = %q, want second", got)
	}
	msgs, _ := mgr.Messages(src.ID)
	if len(msgs) != 2 {
		t.Fatalf("source messages after revert = %d, want 2", len(msgs))
	}
	if childMsgs, _ := mgr.Messages(child.ID); len(childMsgs) != 2 {
		t.Fatalf("child messages after revert = %d, want 2 (preserved)", len(childMsgs))
	}
}
