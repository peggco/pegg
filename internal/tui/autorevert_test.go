package tui

import (
	"errors"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
)

func TestRunOutputTrackingIgnoresNonOutputEvents(t *testing.T) {
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)
	app.chatMu.Lock()
	app.agentCancel = func() {}
	app.runOutput = false
	app.chatMu.Unlock()

	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{AgentID: orch.ID, AgentName: orch.Name})
	bus.Publish(agent.TopicAgentInput, agent.AgentInput{AgentID: orch.ID, AgentName: orch.Name, Input: "hello"})
	bus.Publish(agent.TopicAgentUsage, agent.AgentUsage{AgentID: orch.ID, AgentName: orch.Name, Usage: llm.Usage{TotalTokens: 1}})
	bus.Publish(agent.TopicAgentError, agent.AgentError{AgentID: orch.ID, AgentName: orch.Name, Err: errors.New("boom")})
	bus.Publish(agent.TopicErrorMessage, agent.ErrorMessage{AgentID: orch.ID, AgentName: orch.Name, Message: "notice"})

	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.runOutput {
		t.Fatal("non-output events must not mark run output")
	}
}

func TestRunOutputTrackingMarksOutputEvents(t *testing.T) {
	tests := []struct {
		name  string
		topic string
		event any
	}{
		{
			name:  "token content",
			topic: agent.TopicAgentToken,
			event: agent.AgentToken{Content: "hi"},
		},
		{
			name:  "token reasoning",
			topic: agent.TopicAgentToken,
			event: agent.AgentToken{Reasoning: "thinking"},
		},
		{
			name:  "tool call",
			topic: agent.TopicAgentToolCall,
			event: agent.AgentToolCall{Call: llm.ToolCall{ID: "c1", Function: llm.Function{Name: "read", Arguments: "{}"}}},
		},
		{
			name:  "tool output",
			topic: agent.TopicAgentToolOutput,
			event: agent.AgentToolOutput{CallID: "c1", Chunk: "out"},
		},
		{
			name:  "tool result",
			topic: agent.TopicAgentToolResult,
			event: agent.AgentToolResult{CallID: "c1", ToolName: "read", Output: "ok"},
		},
		{
			name:  "assistant message",
			topic: agent.TopicAgentMessage,
			event: agent.AgentMessage{Message: llm.Message{Role: llm.RoleAssistant, Content: "done"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
			app, bus := newChatApp(t, orch)
			app.chatMu.Lock()
			app.agentCancel = func() {}
			app.runOutput = false
			app.chatMu.Unlock()

			switch e := tt.event.(type) {
			case agent.AgentToken:
				e.AgentID = orch.ID
				e.AgentName = orch.Name
				tt.event = e
			case agent.AgentToolCall:
				e.AgentID = orch.ID
				e.AgentName = orch.Name
				tt.event = e
			case agent.AgentToolOutput:
				e.AgentID = orch.ID
				e.AgentName = orch.Name
				tt.event = e
			case agent.AgentToolResult:
				e.AgentID = orch.ID
				e.AgentName = orch.Name
				tt.event = e
			case agent.AgentMessage:
				e.AgentID = orch.ID
				e.AgentName = orch.Name
				tt.event = e
			}
			bus.Publish(tt.topic, tt.event)

			app.chatMu.Lock()
			defer app.chatMu.Unlock()
			if !app.runOutput {
				t.Fatalf("%s should mark run output", tt.name)
			}
		})
	}
}

func TestRunOutputTrackingIgnoresWhitespaceReasoningAndAttached(t *testing.T) {
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)
	app.chatMu.Lock()
	app.agentCancel = func() {}
	app.runOutput = false
	app.chatMu.Unlock()

	bus.Publish(agent.TopicAgentToken, agent.AgentToken{AgentID: orch.ID, AgentName: orch.Name, Reasoning: "  \n "})
	app.chatMu.Lock()
	got := app.runOutput
	app.agentCancel = nil
	app.chatMu.Unlock()
	if got {
		t.Fatal("whitespace-only reasoning must not mark run output")
	}

	bus.Publish(agent.TopicAgentToken, agent.AgentToken{AgentID: orch.ID, AgentName: orch.Name, Content: "attached"})
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.runOutput {
		t.Fatal("events without an owned run must not mark run output")
	}
}

func doubleEsc(a *App) {
	a.handleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
}

func TestDoubleEscSetsPendingAutoRevertForOwnRun(t *testing.T) {
	a := &App{screen: newTestScreen(t), chat: components.NewChat(), running: true}
	t.Cleanup(a.clearEscHint)
	canceled := 0
	a.agentCancel = func() { canceled++ }
	a.runStartedAt = time.Now()
	a.runSessionID = "s1"
	a.runBaseSeq = 7

	doubleEsc(a)

	if canceled != 1 {
		t.Fatalf("cancel called %d times, want 1", canceled)
	}
	if !a.pendingAutoRevert || a.pendingAutoRevertSession != "s1" || a.pendingAutoRevertBaseSeq != 7 {
		t.Fatalf("pending auto-revert = (%v,%q,%d), want (true,s1,7)",
			a.pendingAutoRevert, a.pendingAutoRevertSession, a.pendingAutoRevertBaseSeq)
	}
}

func TestDoubleEscSkipsPendingAutoRevertAfterWindow(t *testing.T) {
	a := &App{screen: newTestScreen(t), chat: components.NewChat(), running: true}
	t.Cleanup(a.clearEscHint)
	a.agentCancel = func() {}
	a.runStartedAt = time.Now().Add(-10 * time.Second)
	a.runOutput = true
	a.runSessionID = "s1"
	a.runBaseSeq = 3

	doubleEsc(a)

	if a.pendingAutoRevert {
		t.Fatal("interrupt after output window must not arm auto-revert")
	}
}

func TestDoubleEscDoesNotSetPendingForAttachedOnlyRun(t *testing.T) {
	a := &App{screen: newTestScreen(t), chat: components.NewChat(), running: true, attachRunID: "run-1"}
	t.Cleanup(a.clearEscHint)
	a.runStartedAt = time.Now()
	a.runSessionID = "s1"
	a.runBaseSeq = 2

	doubleEsc(a)

	if a.pendingAutoRevert {
		t.Fatal("attached-only run must not set TUI pending auto-revert")
	}
}

func TestTakeAutoRevert(t *testing.T) {
	tests := []struct {
		name      string
		cancelled bool
		setup     func(a *App)
		wantAuto  bool
		wantSID   string
		wantBase  int
	}{
		{
			name:      "consumes pending on cancellation",
			cancelled: true,
			setup: func(a *App) {
				a.pendingAutoRevert = true
				a.pendingAutoRevertSession = "s1"
				a.pendingAutoRevertBaseSeq = 4
			},
			wantAuto: true,
			wantSID:  "s1",
			wantBase: 4,
		},
		{
			name:      "successful run clears pending and never reverts",
			cancelled: false,
			setup: func(a *App) {
				a.pendingAutoRevert = true
				a.pendingAutoRevertSession = "s1"
				a.pendingAutoRevertBaseSeq = 4
			},
		},
		{
			name:      "external cancellation without output reverts",
			cancelled: true,
			setup: func(a *App) {
				a.runSessionID = "s2"
				a.runBaseSeq = 9
				a.runOutput = false
				a.runStartedAt = time.Now().Add(-time.Minute)
			},
			wantAuto: true,
			wantSID:  "s2",
			wantBase: 9,
		},
		{
			name:      "external cancellation within output window reverts",
			cancelled: true,
			setup: func(a *App) {
				a.runSessionID = "s3"
				a.runBaseSeq = 2
				a.runOutput = true
				a.runStartedAt = time.Now()
			},
			wantAuto: true,
			wantSID:  "s3",
			wantBase: 2,
		},
		{
			name:      "external cancellation after output window keeps message",
			cancelled: true,
			setup: func(a *App) {
				a.runSessionID = "s4"
				a.runOutput = true
				a.runStartedAt = time.Now().Add(-10 * time.Second)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &App{}
			tt.setup(a)
			sid, base, auto := a.takeAutoRevert(tt.cancelled)
			if auto != tt.wantAuto || sid != tt.wantSID || base != tt.wantBase {
				t.Fatalf("takeAutoRevert = (%q,%d,%v), want (%q,%d,%v)",
					sid, base, auto, tt.wantSID, tt.wantBase, tt.wantAuto)
			}
			if a.pendingAutoRevert || a.pendingAutoRevertSession != "" || a.pendingAutoRevertBaseSeq != 0 {
				t.Fatalf("pending state not cleared: %v %q %d",
					a.pendingAutoRevert, a.pendingAutoRevertSession, a.pendingAutoRevertBaseSeq)
			}
		})
	}
}

func TestAutoRevertRunRevertsLastUserMessageAndRestoresComposer(t *testing.T) {
	a, mgr := newSessionApp(t)
	sess, err := mgr.Create(session.CreateOptions{Title: "S", Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{Role: llm.RoleUser, Content: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{Role: llm.RoleAssistant, Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	info, ok := a.sessionInfoFor(sess.ID)
	if !ok {
		t.Fatal("session info not loaded")
	}
	a.activateSession(info)
	baseSeq := mgr.LastMessageSeq(sess.ID)

	if _, err := mgr.AppendMessage(sess.ID, llm.Message{Role: llm.RoleUser, Content: "second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{Role: llm.RoleAssistant, Content: "partial"}); err != nil {
		t.Fatal(err)
	}
	att := llm.Attachment{Type: llm.AttachmentTypeFile, FileName: "notes.txt"}
	a.chatMu.Lock()
	a.main.items = append(a.main.items, &components.ChatItem{
		Kind:        components.ItemUser,
		Text:        "second",
		Attachments: []llm.Attachment{att},
	})
	a.chatMu.Unlock()

	a.autoRevertRun(sess.ID, baseSeq)

	msgs, err := mgr.Messages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages after auto-revert = %d, want 2", len(msgs))
	}
	if got := a.home.Input().Value(); got != "second" {
		t.Fatalf("composer input = %q, want second", got)
	}
	if got := a.home.AttachmentBar().Count(); got != 1 {
		t.Fatalf("composer attachments = %d, want 1", got)
	}
	a.chatMu.Lock()
	revertPrompt := a.revertPrompt
	a.chatMu.Unlock()
	if revertPrompt != "second" {
		t.Fatalf("revertPrompt = %q, want second", revertPrompt)
	}
}

func TestAutoRevertRunFallsBackToSessionMessage(t *testing.T) {
	a, mgr := newSessionApp(t)
	sess, err := mgr.Create(session.CreateOptions{Title: "S", Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{Role: llm.RoleUser, Content: "first"}); err != nil {
		t.Fatal(err)
	}
	info, ok := a.sessionInfoFor(sess.ID)
	if !ok {
		t.Fatal("session info not loaded")
	}
	a.activateSession(info)
	baseSeq := mgr.LastMessageSeq(sess.ID)
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{Role: llm.RoleUser, Content: "second"}); err != nil {
		t.Fatal(err)
	}

	a.autoRevertRun(sess.ID, baseSeq)

	msgs, err := mgr.Messages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Role != llm.RoleUser {
		t.Fatalf("messages after auto-revert = %+v, want only first user message", msgs)
	}
	if got := a.home.Input().Value(); got != "second" {
		t.Fatalf("composer input = %q, want second", got)
	}
}
