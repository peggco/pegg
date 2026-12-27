//go:build e2e

package sdk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/e2e/harness"
)

func waitSDK(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func openSDKEngineForWorkspace(t *testing.T, ws *harness.Workspace, cfg *config.Config, recorder bool) *Engine {
	t.Helper()
	if cfg == nil {
		cfg = ws.BaseConfig()
		ws.WriteConfig(cfg)
	}
	eng, err := Open(context.Background(), Options{
		Config:           cfg,
		ConfigDir:        filepath.Join(ws.Home, config.GlobalConfigDirName),
		Workspace:        ws.Root,
		SessionDB:        filepath.Join(ws.Home, "sdk-e2e-sessions.db"),
		Logger:           logger.New(logger.LevelError),
		DisableRecorder:  !recorder,
		DisableScheduler: true,
	})
	if err != nil {
		t.Fatalf("sdk.Open: %v", err)
	}
	return eng
}

func TestSDKE2E(t *testing.T) {
	ws := harness.NewWorkspace(t)
	t.Setenv("HOME", ws.Home)
	t.Setenv("PEGG_SCHEDULER", "0")

	eng := openSDKEngineForWorkspace(t, ws, nil, true)
	closed := false
	closeEng := func() {
		if closed {
			return
		}
		closed = true
		if err := eng.Close(); err != nil {
			t.Errorf("engine close: %v", err)
		}
	}
	t.Cleanup(closeEng)

	t.Run("ChatToolLoopAndEvents", func(t *testing.T) {
		ws.WriteFile(fixtures.ProbeFileName, fixtures.ProbeContent)

		var toolCalls atomic.Int32
		var finished atomic.Int32
		unsubTool, err := eng.OnAgentToolCall(func(AgentToolCall) { toolCalls.Add(1) })
		if err != nil {
			t.Fatalf("OnAgentToolCall: %v", err)
		}
		defer unsubTool()
		unsubDone, err := eng.OnAgentFinished(func(AgentFinished) { finished.Add(1) })
		if err != nil {
			t.Fatalf("OnAgentFinished: %v", err)
		}
		defer unsubDone()

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := eng.Chat(ctx, ChatRequest{
			Input:    "read the probe file",
			Provider: "e2e",
			Model:    fixtures.ModelTools,
		})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if !strings.Contains(resp.Output, "E2E tools read:") {
			t.Fatalf("Output = %q, want E2E tools read prefix", resp.Output)
		}
		if !strings.Contains(resp.Output, strings.TrimSpace(fixtures.ProbeContent)) {
			t.Fatalf("Output = %q, want probe content %q", resp.Output, strings.TrimSpace(fixtures.ProbeContent))
		}
		if resp.SessionID == "" {
			t.Fatal("expected persisted session id")
		}
		if len(resp.History) == 0 {
			t.Fatal("expected response history")
		}
		if resp.Usage.TotalTokens == 0 {
			t.Fatal("expected usage tokens")
		}
		msgs, err := eng.SessionMessages(resp.SessionID)
		if err != nil {
			t.Fatalf("SessionMessages: %v", err)
		}
		if len(msgs) < 2 {
			t.Fatalf("persisted messages = %d, want at least 2", len(msgs))
		}
		waitSDK(t, 2*time.Second, func() bool {
			return toolCalls.Load() >= 1 && finished.Load() >= 1
		}, "expected agent tool-call and finished events")
	})

	t.Run("ChatStreamEdit", func(t *testing.T) {
		_ = os.Remove(ws.Path(fixtures.EditedFileName))
		var events []ChatEvent
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := eng.ChatStream(ctx, ChatRequest{
			Input:    "write the edit file",
			Provider: "e2e",
			Model:    fixtures.ModelEdit,
		}, func(ev ChatEvent) error {
			events = append(events, ev)
			return nil
		})
		if err != nil {
			t.Fatalf("ChatStream: %v", err)
		}
		content, err := os.ReadFile(ws.Path(fixtures.EditedFileName))
		if err != nil {
			t.Fatalf("read edited file: %v", err)
		}
		if string(content) != fixtures.EditedContent {
			t.Fatalf("edited file = %q, want %q", string(content), fixtures.EditedContent)
		}
		if !strings.Contains(resp.Output, "E2E edit complete:") {
			t.Fatalf("Output = %q, want edit complete text", resp.Output)
		}
		if resp.SessionID == "" {
			t.Fatal("expected persisted session id")
		}

		toolCallIdx, toolResultIdx := -1, -1
		tokenFound := false
		lastType := ChatEventType("")
		for i, ev := range events {
			if ev.Type == EventToolCall && toolCallIdx == -1 && ev.ToolCall != nil &&
				ev.ToolCall.Function.Name == "write" {
				toolCallIdx = i
			}
			if ev.Type == EventToolResult && toolResultIdx == -1 {
				if ev.ToolCall != nil && ev.ToolCall.Function.Name == "write" {
					toolResultIdx = i
				} else if ev.ToolName == "write" {
					toolResultIdx = i
				}
			}
			if ev.Type == EventToken && strings.Contains(ev.Content, "E2E edit complete:") {
				tokenFound = true
			}
			lastType = ev.Type
		}
		if toolCallIdx < 0 {
			t.Fatalf("missing write tool_call event; events=%v", eventTypes(events))
		}
		if toolResultIdx < 0 {
			t.Fatalf("missing write tool_result event; events=%v", eventTypes(events))
		}
		if toolResultIdx <= toolCallIdx {
			t.Fatalf("tool_result index %d must follow tool_call index %d; events=%v",
				toolResultIdx, toolCallIdx, eventTypes(events))
		}
		if !tokenFound {
			t.Fatalf("missing final token event; events=%v", eventTypes(events))
		}
		if lastType != EventDone {
			t.Fatalf("last event type = %q, want %q; events=%v", lastType, EventDone, eventTypes(events))
		}
	})

	t.Run("CustomTool", func(t *testing.T) {
		var called atomic.Bool
		var lastArgs atomic.Value
		lastArgs.Store("")
		tool := NewTool(fixtures.MCPFullToolName, "E2E custom tool", map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text": map[string]any{"type": "string"},
			},
		}, func(ctx context.Context, args string) (string, error) {
			called.Store(true)
			lastArgs.Store(args)
			return "custom tool marker: " + args, nil
		})
		if err := eng.RegisterTool(tool); err != nil {
			t.Fatalf("RegisterTool: %v", err)
		}
		t.Cleanup(func() { eng.UnregisterTool(fixtures.MCPFullToolName) })

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := eng.Chat(ctx, ChatRequest{
			Input:    "call the custom e2e tool",
			Provider: "e2e",
			Model:    fixtures.ModelMCP,
			Tools:    []string{fixtures.MCPFullToolName},
		})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if !called.Load() {
			t.Fatal("custom tool handler was not called")
		}
		if args, _ := lastArgs.Load().(string); !strings.Contains(args, fixtures.MCPInput) {
			t.Fatalf("custom tool args = %q, want %q", args, fixtures.MCPInput)
		}
		if !strings.Contains(resp.Output, "E2E mcp result:") {
			t.Fatalf("Output = %q, want E2E mcp result prefix", resp.Output)
		}
		if !strings.Contains(resp.Output, "custom tool marker:") {
			t.Fatalf("Output = %q, want custom tool marker", resp.Output)
		}
	})

	t.Run("FilesAPI", func(t *testing.T) {
		name := "sdk_e2e_files.txt"
		if _, err := eng.WriteFile(name, []byte("hello sdk")); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		got, err := eng.ReadFile(name)
		if err != nil || !strings.Contains(got, "hello sdk") {
			t.Fatalf("ReadFile = %q err=%v", got, err)
		}
		if _, err := eng.EditFile(name, "hello", "hi", false); err != nil {
			t.Fatalf("EditFile: %v", err)
		}
		got, err = eng.ReadFile(name)
		if err != nil || !strings.Contains(got, "hi sdk") {
			t.Fatalf("ReadFile after edit = %q err=%v", got, err)
		}
		if fi, err := eng.StatFile(name); err != nil || fi.Size == 0 {
			t.Fatalf("StatFile = %+v err=%v", fi, err)
		}
		if _, err := eng.ListFiles("."); err != nil {
			t.Fatalf("ListFiles: %v", err)
		}
		if err := eng.DeleteFile(name); err != nil {
			t.Fatalf("DeleteFile: %v", err)
		}
	})

	t.Run("SessionLifecycle", func(t *testing.T) {
		sess, err := eng.CreateSession(CreateSessionOptions{
			Title:    "SDK E2E Lifecycle",
			Provider: "e2e",
			Model:    fixtures.ModelEcho,
			Mode:     ModePlan,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if sess.Mode != string(ModePlan) {
			t.Fatalf("created mode = %q, want plan", sess.Mode)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp1, err := eng.Chat(ctx, ChatRequest{
			Input:     "first turn",
			SessionID: sess.ID,
			Provider:  "e2e",
			Model:     fixtures.ModelEcho,
		})
		if err != nil {
			t.Fatalf("Chat turn 1: %v", err)
		}
		if resp1.SessionID != sess.ID {
			t.Fatalf("turn 1 session = %q, want %q", resp1.SessionID, sess.ID)
		}
		if !strings.Contains(resp1.Output, "E2E echo: first turn") {
			t.Fatalf("turn 1 Output = %q", resp1.Output)
		}
		resp2, err := eng.Chat(ctx, ChatRequest{
			Input:     "second turn",
			SessionID: sess.ID,
			Provider:  "e2e",
			Model:     fixtures.ModelEcho,
		})
		if err != nil {
			t.Fatalf("Chat turn 2: %v", err)
		}
		if !strings.Contains(resp2.Output, "E2E echo: second turn") {
			t.Fatalf("turn 2 Output = %q", resp2.Output)
		}

		msgs, err := eng.SessionMessages(sess.ID)
		if err != nil {
			t.Fatalf("SessionMessages: %v", err)
		}
		if len(msgs) != 4 {
			t.Fatalf("messages after 2 turns = %d, want 4", len(msgs))
		}
		if msgs[0].Role != RoleUser || msgs[1].Role != RoleAssistant ||
			msgs[2].Role != RoleUser || msgs[3].Role != RoleAssistant {
			t.Fatalf("message roles = %q,%q,%q,%q want user,assistant,user,assistant",
				msgs[0].Role, msgs[1].Role, msgs[2].Role, msgs[3].Role)
		}

		list, total, err := eng.ListSessions(1, 20)
		if err != nil {
			t.Fatalf("ListSessions: %v", err)
		}
		if total < 1 || len(list) == 0 {
			t.Fatalf("ListSessions total=%d len=%d, want non-empty", total, len(list))
		}
		foundMain := false
		for _, it := range list {
			if it.ID == sess.ID {
				foundMain = true
				break
			}
		}
		if !foundMain {
			t.Fatalf("session %s not in ListSessions", sess.ID)
		}

		fork, err := eng.ForkSession(sess.ID, msgs[1].ID)
		if err != nil {
			t.Fatalf("ForkSession: %v", err)
		}
		if fork.ID == sess.ID || fork.ParentID != sess.ID {
			t.Fatalf("fork = id %q parent %q, want new id with parent %q", fork.ID, fork.ParentID, sess.ID)
		}
		if !strings.Contains(fork.Title, "fork") {
			t.Fatalf("fork title = %q, want derived title", fork.Title)
		}
		forkMsgs, err := eng.SessionMessages(fork.ID)
		if err != nil {
			t.Fatalf("fork SessionMessages: %v", err)
		}
		if len(forkMsgs) != 2 {
			t.Fatalf("fork messages = %d, want 2", len(forkMsgs))
		}
		if err := eng.SetSessionMode(fork.ID, ModeBuild); err != nil {
			t.Fatalf("SetSessionMode: %v", err)
		}
		forkGot, err := eng.GetSession(fork.ID)
		if err != nil {
			t.Fatalf("GetSession fork: %v", err)
		}
		if forkGot.Mode != string(ModeBuild) {
			t.Fatalf("fork mode = %q, want build", forkGot.Mode)
		}

		if _, _, err := eng.sessions.RevertFrom(sess.ID, msgs[2].ID); err != nil {
			t.Fatalf("revert from second user message: %v", err)
		}
		reverted, err := eng.SessionMessages(sess.ID)
		if err != nil {
			t.Fatalf("SessionMessages after revert: %v", err)
		}
		if len(reverted) != 2 {
			t.Fatalf("messages after revert = %d, want 2", len(reverted))
		}
		snaps, err := eng.SessionSnapshots(sess.ID)
		if err != nil {
			t.Fatalf("SessionSnapshots: %v", err)
		}
		if len(snaps) != 1 {
			t.Fatalf("snapshots after revert = %d, want 1", len(snaps))
		}

		if err := eng.DeleteSession(fork.ID); err != nil {
			t.Fatalf("DeleteSession: %v", err)
		}
		if _, err := eng.GetSession(fork.ID); !Is(err, ErrNoSession) {
			t.Fatalf("GetSession after delete err = %v, want ErrNoSession", err)
		}
	})

	closeEng()

	t.Run("ErrorRetry", func(t *testing.T) {
		ws2 := harness.NewWorkspace(t)
		t.Setenv("HOME", ws2.Home)
		srv := fixtures.NewServer()
		t.Cleanup(srv.Close)
		ws2.URL = srv.URL()
		ws2.Server = nil
		cfg := ws2.BaseConfig()
		ws2.WriteConfig(cfg)

		eng2 := openSDKEngineForWorkspace(t, ws2, cfg, false)
		defer eng2.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := eng2.Chat(ctx, ChatRequest{
			Input:    "trigger retry",
			Provider: "e2e",
			Model:    fixtures.ModelError,
		})
		if err != nil {
			t.Fatalf("Chat should retry transient 429 and succeed: %v", err)
		}
		if !strings.Contains(resp.Output, fixtures.RetrySuccessText) {
			t.Fatalf("Output = %q, want %q", resp.Output, fixtures.RetrySuccessText)
		}
		waitSDK(t, 2*time.Second, func() bool {
			n := 0
			for _, rec := range srv.Requests() {
				if rec.Path == "/v1/chat/completions" {
					n++
				}
			}
			return n >= 2
		}, "expected at least two chat completion requests (429 then retry success)")
	})
}

func eventTypes(events []ChatEvent) []ChatEventType {
	out := make([]ChatEventType, len(events))
	for i, ev := range events {
		out[i] = ev.Type
	}
	return out
}
