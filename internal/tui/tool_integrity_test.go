package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

func configuredFollowApp(t *testing.T, sessionID string) *App {
	t.Helper()
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)
	app.chatMu.Lock()
	app.session = &activeSession{info: settings.SessionInfo{ID: sessionID}, viewID: sessionID}
	app.agentSessions = map[string]string{orch.ID: sessionID}
	app.attachCancel = func() {}
	app.followSessionID = sessionID
	app.chatMu.Unlock()
	app.followActive.Store(true)
	return app
}

func activeShellEntries(app *App) int {
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	n := 0
	for _, e := range app.activeWorkEntriesLocked() {
		if e.kind == activeWorkShell {
			n++
		}
	}
	return n
}

func bashCall(agentID, callID, cmd string) agent.AgentToolCall {
	return agent.AgentToolCall{
		AgentID:   agentID,
		AgentName: "orch",
		Call: llm.ToolCall{
			ID:       callID,
			Function: llm.Function{Name: "bash", Arguments: `{"command":"` + cmd + `"}`},
		},
	}
}

func TestDuplicateToolCallDirectAndAttachedSingleItem(t *testing.T) {
	app := configuredFollowApp(t, "s1")
	orch := app.agent
	call := bashCall(orch.ID, "c1", "sleep 1")

	app.onAgentToken(agent.AgentToken{AgentID: orch.ID, AgentName: "orch", Content: "direct-drop"})
	app.onAgentToolCall(call)
	app.onAgentToolCall(call, true)
	app.onAgentToolCall(call, true)

	app.chatMu.Lock()
	if app.main == nil || len(app.main.items) != 1 {
		app.chatMu.Unlock()
		t.Fatalf("items = %d, want 1", len(app.main.items))
	}
	if len(app.main.pendingTools) != 1 {
		app.chatMu.Unlock()
		t.Fatalf("pendingTools = %d, want 1", len(app.main.pendingTools))
	}
	app.chatMu.Unlock()
	if got := activeShellEntries(app); got != 1 {
		t.Fatalf("active shells = %d, want 1", got)
	}

	result := agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", CallID: "c1", ToolName: "bash", Output: "ok"}
	app.onAgentToolResult(result, true)
	app.onAgentToolResult(result, true)

	app.chatMu.Lock()
	if len(app.main.items) != 1 {
		app.chatMu.Unlock()
		t.Fatalf("items after duplicate result = %d, want 1", len(app.main.items))
	}
	it := app.main.items[0]
	if !it.ToolDone || it.ToolOutput != "ok" {
		app.chatMu.Unlock()
		t.Fatalf("tool item = done:%v output:%q", it.ToolDone, it.ToolOutput)
	}
	if len(app.main.pendingTools) != 0 {
		app.chatMu.Unlock()
		t.Fatalf("pendingTools after result = %d, want 0", len(app.main.pendingTools))
	}
	app.chatMu.Unlock()
	if got := activeShellEntries(app); got != 0 {
		t.Fatalf("active shells after result = %d, want 0", got)
	}
}

func TestAgentToolOutputUpdatesPendingWhileFollowing(t *testing.T) {
	app := configuredFollowApp(t, "s1")
	orch := app.agent
	call := bashCall(orch.ID, "c1", "ping")

	app.onAgentStarted(agent.AgentStarted{AgentID: orch.ID, AgentName: "orch"}, true)
	app.onAgentToolCall(call, true)
	app.onAgentToolCall(call)

	app.onAgentToolOutput(agent.AgentToolOutput{
		AgentID: orch.ID, AgentName: "orch", CallID: "c1", ToolName: "bash", Chunk: "first\n",
	})

	app.chatMu.Lock()
	if len(app.main.items) != 1 {
		app.chatMu.Unlock()
		t.Fatalf("items = %d, want 1", len(app.main.items))
	}
	it := app.main.items[0]
	if it.ToolPartial != "first\n" {
		app.chatMu.Unlock()
		t.Fatalf("ToolPartial = %q, want first\\n", it.ToolPartial)
	}
	app.chatMu.Unlock()

	app.onAgentFinished(agent.AgentFinished{AgentID: orch.ID, AgentName: "orch", Output: "done"}, true)
	if got := activeShellEntries(app); got != 0 {
		t.Fatalf("active shells after finish = %d, want 0", got)
	}
}

func TestEmptyCallIDsPairInOrder(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)

	app.onAgentToolCall(bashCall(orch.ID, "", "echo one"))
	app.onAgentToolCall(bashCall(orch.ID, "", "echo two"))

	app.chatMu.Lock()
	if len(app.main.items) != 2 || len(app.main.pendingTools) != 2 {
		app.chatMu.Unlock()
		t.Fatalf("items=%d pending=%d, want 2/2", len(app.main.items), len(app.main.pendingTools))
	}
	app.chatMu.Unlock()

	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", ToolName: "bash", Output: "one"})
	app.chatMu.Lock()
	if !app.main.items[0].ToolDone || app.main.items[0].ToolOutput != "one" {
		app.chatMu.Unlock()
		t.Fatalf("first item not paired: %+v", app.main.items[0])
	}
	if app.main.items[1].ToolDone {
		app.chatMu.Unlock()
		t.Fatal("second item should still be pending")
	}
	app.chatMu.Unlock()

	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", ToolName: "bash", Output: "two"})
	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", ToolName: "bash", Output: "dup"})

	app.chatMu.Lock()
	if len(app.main.items) != 2 {
		app.chatMu.Unlock()
		t.Fatalf("items = %d, want 2", len(app.main.items))
	}
	if app.main.items[1].ToolOutput != "two" || !app.main.items[1].ToolDone {
		app.chatMu.Unlock()
		t.Fatalf("second item = %+v", app.main.items[1])
	}
	app.chatMu.Unlock()
	if got := activeShellEntries(app); got != 0 {
		t.Fatalf("active shells = %d, want 0", got)
	}
}

func TestCollidingCallIDAcrossIterations(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)

	call := func(args string) agent.AgentToolCall {
		return agent.AgentToolCall{
			AgentID:   orch.ID,
			AgentName: "orch",
			Call: llm.ToolCall{
				ID:       "c1",
				Function: llm.Function{Name: "read", Arguments: args},
			},
		}
	}
	app.onAgentToolCall(call(`{"filePath":"a.go"}`))
	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", CallID: "c1", ToolName: "read", Output: "one"})
	app.onAgentToolCall(call(`{"filePath":"b.go"}`))
	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", CallID: "c1", ToolName: "read", Output: "two"})

	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if len(app.main.items) != 2 {
		t.Fatalf("items = %d, want 2", len(app.main.items))
	}
	if app.main.items[0].ToolOutput != "one" || !app.main.items[0].ToolDone {
		t.Fatalf("first item = %+v", app.main.items[0])
	}
	if app.main.items[1].ToolOutput != "two" || !app.main.items[1].ToolDone {
		t.Fatalf("second item = %+v", app.main.items[1])
	}
	if len(app.main.pendingTools) != 0 {
		t.Fatalf("pendingTools = %d, want 0", len(app.main.pendingTools))
	}
}

func TestDuplicateResultDoesNotConsumeOtherPendingCall(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)
	app.onAgentToolCall(bashCall(orch.ID, "c1", "echo one"))
	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", CallID: "c1", ToolName: "bash", Output: "one"})
	app.onAgentToolCall(bashCall(orch.ID, "c2", "echo two"))

	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", CallID: "c1", ToolName: "bash", Output: "dup"})

	app.chatMu.Lock()
	if len(app.main.items) != 2 {
		app.chatMu.Unlock()
		t.Fatalf("items = %d, want 2", len(app.main.items))
	}
	if app.main.items[1].ToolDone {
		app.chatMu.Unlock()
		t.Fatal("duplicate result consumed the other pending call")
	}
	app.chatMu.Unlock()

	app.onAgentToolResult(agent.AgentToolResult{AgentID: orch.ID, AgentName: "orch", CallID: "c2", ToolName: "bash", Output: "two"})
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if !app.main.items[1].ToolDone || app.main.items[1].ToolOutput != "two" {
		t.Fatalf("second call not completed: %+v", app.main.items[1])
	}
}

func TestAgentFinishedFinalizesPendingShells(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)

	app.onAgentStarted(agent.AgentStarted{AgentID: orch.ID, AgentName: "orch"})
	app.onAgentToolCall(bashCall(orch.ID, "c1", "sleep 1"))
	app.onAgentToolCall(agent.AgentToolCall{
		AgentID:   orch.ID,
		AgentName: "orch",
		Call: llm.ToolCall{
			ID:       "c2",
			Function: llm.Function{Name: "read", Arguments: `{"filePath":"a.go"}`},
		},
	})
	if got := activeShellEntries(app); got != 1 {
		t.Fatalf("active shells = %d, want 1", got)
	}

	app.onAgentFinished(agent.AgentFinished{AgentID: orch.ID, AgentName: "orch", Output: "done"})

	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if !app.main.done {
		t.Fatal("main transcript should be done")
	}
	for _, it := range app.main.items {
		if it.Kind == components.ItemTool && !it.ToolDone {
			t.Fatalf("tool item remained unfinished: %+v", it)
		}
	}
	if len(app.main.pendingTools) != 0 {
		t.Fatalf("pendingTools = %d, want 0", len(app.main.pendingTools))
	}
	if got := len(app.activeWorkEntriesLocked()); got != 0 {
		t.Fatalf("active work entries = %d, want 0", got)
	}
}

func TestAgentErrorFinalizesPendingShells(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "error", err: errors.New("boom"), want: "boom"},
		{name: "cancel", err: context.Canceled, want: "canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orch := agent.New("orch")
			app, _ := newChatApp(t, orch)
			app.onAgentStarted(agent.AgentStarted{AgentID: orch.ID, AgentName: "orch"})
			app.onAgentToolCall(bashCall(orch.ID, "c1", "sleep 1"))

			app.onAgentError(agent.AgentError{AgentID: orch.ID, AgentName: "orch", Err: tc.err})

			app.chatMu.Lock()
			defer app.chatMu.Unlock()
			if !app.main.done || app.main.err == "" {
				t.Fatalf("main done=%v err=%q", app.main.done, app.main.err)
			}
			var tool *components.ChatItem
			for _, it := range app.main.items {
				if it.Kind == components.ItemTool {
					tool = it
				}
			}
			if tool == nil || !tool.ToolDone {
				t.Fatalf("tool not finalized: %+v", tool)
			}
			if tool.ToolErr != tc.want {
				t.Fatalf("ToolErr = %q, want %q", tool.ToolErr, tc.want)
			}
			if got := len(app.activeWorkEntriesLocked()); got != 0 {
				t.Fatalf("active work entries = %d, want 0", got)
			}
		})
	}
}

func TestActiveWorkSkipsDoneTranscriptAndDedupesCallKeys(t *testing.T) {
	shell := &components.ChatItem{Kind: components.ItemTool, ID: "s1", ToolName: "bash:sleep 1"}
	dup := &components.ChatItem{Kind: components.ItemTool, ID: "s1", ToolName: "bash:sleep 1"}
	main := newTranscript("main", "orchestrator")
	main.items = []*components.ChatItem{shell, dup}
	sub := newTranscript("sub-1", "explorer")
	sub.items = []*components.ChatItem{{Kind: components.ItemTool, ID: "s2", ToolName: "bash:sleep 2"}}
	a := &App{
		main: main,
		subs: map[string]*agentTranscript{"sub-1": sub},
	}
	if got := len(a.activeWorkEntriesLocked()); got != 2 {
		t.Fatalf("active entries = %d, want 2", got)
	}
	sub.done = true
	if got := len(a.activeWorkEntriesLocked()); got != 1 {
		t.Fatalf("active entries with done sub = %d, want 1", got)
	}
	main.err = "boom"
	if got := len(a.activeWorkEntriesLocked()); got != 0 {
		t.Fatalf("active entries with errored main = %d, want 0", got)
	}
}

func TestCompactionRemapsSubagentAndResultFinalizesShell(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)
	app.chatMu.Lock()
	app.session = &activeSession{info: settings.SessionInfo{ID: "old"}, viewID: "old"}
	app.chatMu.Unlock()

	app.onAgentStarted(agent.AgentStarted{AgentID: orch.ID, AgentName: "orch"}, true)
	app.onAgentStarted(agent.AgentStarted{AgentID: "sub-1", AgentName: "explorer", ParentAgentID: orch.ID}, true)
	app.onAgentToolCall(agent.AgentToolCall{
		AgentID:   "sub-1",
		AgentName: "explorer",
		Call: llm.ToolCall{
			ID:       "shell-1",
			Function: llm.Function{Name: "bash", Arguments: `{"command":"sleep 99"}`},
		},
	}, true)

	app.chatMu.Lock()
	if got := app.agentSessions["sub-1"]; got != "old" {
		app.chatMu.Unlock()
		t.Fatalf("subagent session before compaction = %q, want old", got)
	}
	if app.subs["sub-1"] == nil {
		app.chatMu.Unlock()
		t.Fatal("subagent transcript missing")
	}
	app.chatMu.Unlock()
	if got := activeShellEntries(app); got != 1 {
		t.Fatalf("active shells before compaction = %d, want 1", got)
	}

	app.onSessionCompacted(session.SessionCompacted{ParentSessionID: "old", SessionID: "new"})

	app.chatMu.Lock()
	if app.session.info.ID != "new" {
		app.chatMu.Unlock()
		t.Fatalf("session id = %q, want new", app.session.info.ID)
	}
	for _, id := range []string{orch.ID, "sub-1"} {
		if got := app.agentSessions[id]; got != "new" {
			app.chatMu.Unlock()
			t.Fatalf("agentSessions[%s] = %q, want new", id, got)
		}
	}
	app.chatMu.Unlock()

	app.onAgentToolResult(agent.AgentToolResult{
		AgentID: "sub-1", AgentName: "explorer", CallID: "shell-1", ToolName: "bash", Output: "ok",
	})

	app.chatMu.Lock()
	sub := app.subs["sub-1"]
	if sub == nil || len(sub.items) != 1 || !sub.items[0].ToolDone {
		app.chatMu.Unlock()
		t.Fatalf("subagent shell not finalized: %+v", sub)
	}
	app.chatMu.Unlock()
	if got := activeShellEntries(app); got != 0 {
		t.Fatalf("active shells after result = %d, want 0", got)
	}
	app.onAgentFinished(agent.AgentFinished{AgentID: "sub-1", AgentName: "explorer", Output: "done"}, true)
	app.chatMu.Lock()
	if got := len(app.activeWorkEntriesLocked()); got != 0 {
		app.chatMu.Unlock()
		t.Fatalf("active work entries after finish = %d, want 0", got)
	}
	app.chatMu.Unlock()
}

func TestLoadSessionReconcilesOrphanSubagentTools(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)

	orphan := newTranscript("sub-orphan", "explorer")
	orphanShell := &components.ChatItem{Kind: components.ItemTool, ID: "s1", ToolName: "bash:sleep"}
	orphan.items = []*components.ChatItem{orphanShell}
	orphan.toolByID = map[string]*components.ChatItem{"s1": orphanShell}

	running := newTranscript("sub-running", "explorer")
	runningShell := &components.ChatItem{Kind: components.ItemTool, ID: "s2", ToolName: "bash:sleep"}
	running.items = []*components.ChatItem{runningShell}
	running.toolByID = map[string]*components.ChatItem{"s2": runningShell}

	task := &components.ChatItem{
		Kind: components.ItemTool, ID: "t1", ToolName: "task:bg",
		ToolTaskName: "bg", ToolTaskStatus: "running", ToolTaskAgentID: "sub-running",
	}

	app.chatMu.Lock()
	app.subs["sub-orphan"] = orphan
	app.subs["sub-running"] = running
	app.taskByAgent["sub-running"] = &taskLink{item: task, transcriptID: orch.ID}
	app.session = &activeSession{info: settings.SessionInfo{ID: "s1"}, viewID: "s1"}
	app.main = newTranscript(orch.ID, "orchestrator")
	app.main.items = []*components.ChatItem{task}
	app.loadSessionIntoChatLocked()
	app.chatMu.Unlock()

	if !orphanShell.ToolDone {
		t.Fatal("orphan subagent tool should be finalized on load")
	}
	if runningShell.ToolDone {
		t.Fatal("running background subagent tool must stay pending")
	}
	if len(orphan.items) != 1 || len(running.items) != 1 {
		t.Fatal("reconcile must not wipe transcript history")
	}
}

func TestPostUIQueueFullDrainsOnTick(t *testing.T) {
	s := newTestScreen(t)
	a := &App{screen: s}
	for i := 0; i < 10; i++ {
		if err := s.PostEvent(&tcell.EventTime{}); err != nil {
			t.Fatalf("fill event queue at %d: %v", i, err)
		}
	}
	ran := 0
	a.postUI(func() { ran++ })
	if !a.uiPending.Load() {
		t.Fatal("uiPending should remain set when PostEvent fails")
	}
	if ran != 0 {
		t.Fatalf("callback ran before drain: %d", ran)
	}
	a.drainUI()
	if ran != 1 {
		t.Fatalf("callback after drain = %d, want 1", ran)
	}
	if a.uiPending.Load() {
		t.Fatal("uiPending should clear after drain")
	}
}

func TestToolResultUnknownCallIDStillCreatesItem(t *testing.T) {
	orch := agent.New("orch")
	app, _ := newChatApp(t, orch)
	app.onAgentToolResult(agent.AgentToolResult{
		AgentID: orch.ID, AgentName: "orch", CallID: "missing", ToolName: "read", Output: strings.TrimSpace("ok"),
	})
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.main == nil || len(app.main.items) != 1 {
		t.Fatalf("items = %d, want result-only item", len(app.main.items))
	}
	it := app.main.items[0]
	if !it.ToolDone || it.ToolOutput != "ok" {
		t.Fatalf("result-only item = %+v", it)
	}
}
