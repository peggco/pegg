package acp

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
)

func TestHandleStreamEventMarksOutput(t *testing.T) {
	srv := newTestServer(t)
	bt := newBufferTransport()
	srv.transport = bt

	newState := func() *promptState {
		return &promptState{
			sessionID:  "sess-1",
			textIDs:    make(map[string]string),
			thoughtID:  make(map[string]string),
			oldFiles:   make(map[string]string),
			toolOutput: make(map[string]*strings.Builder),
		}
	}

	st := newState()
	srv.handleStreamEvent(st, &ACPSession{}, agent.StreamEvent{Type: agent.StreamReasoning, Reasoning: "   "})
	if st.output {
		t.Fatal("whitespace reasoning must not mark output")
	}
	srv.handleStreamEvent(st, &ACPSession{}, agent.StreamEvent{Type: agent.StreamReasoning, Reasoning: "thinking"})
	if !st.output {
		t.Fatal("reasoning must mark output")
	}

	st = newState()
	srv.handleStreamEvent(st, &ACPSession{}, agent.StreamEvent{Type: agent.StreamToken, Content: "hello"})
	if !st.output {
		t.Fatal("token content must mark output")
	}

	st = newState()
	srv.handleStreamEvent(st, &ACPSession{}, agent.StreamEvent{
		Type:     agent.StreamToolCall,
		ToolCall: &llm.ToolCall{ID: "call-1", Function: llm.Function{Name: "bash"}},
	})
	if !st.output {
		t.Fatal("tool call must mark output")
	}

	st = newState()
	srv.handleStreamEvent(st, &ACPSession{}, agent.StreamEvent{Type: agent.StreamToolOutput, ToolCallID: "call-1", ToolChunk: "out"})
	if !st.output {
		t.Fatal("tool output must mark output")
	}

	st = newState()
	srv.handleStreamEvent(st, &ACPSession{}, agent.StreamEvent{
		Type:     agent.StreamToolResult,
		ToolCall: &llm.ToolCall{ID: "call-1", Function: llm.Function{Name: "bash"}},
	})
	if !st.output {
		t.Fatal("tool result must mark output")
	}
}

func TestPromptCancelWithoutOutputAutoReverts(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)

	prov := &queueProvider{scripts: []queueScript{{
		onStart: func() { close(started) },
		release: release,
	}}}
	srv, _, mgr := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	newResult := res.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	done := make(chan any, 1)
	go func() {
		out, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
			SessionId: acpID,
			Prompt:    []ContentBlock{{Type: "text", Text: "cancel me"}},
		}), "req-1")
		if err != nil {
			t.Errorf("prompt: %v", err)
		}
		done <- out
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("prompt did not start")
	}

	if err := srv.handleSessionCancel(context.Background(), toJSON(t, SessionCancelParams{SessionId: acpID})); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	var out any
	select {
	case out = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("prompt did not finish after cancel")
	}
	result, ok := out.(SessionPromptResult)
	if !ok {
		t.Fatalf("prompt result = %#v", out)
	}
	if result.StopReason != StopReasonCancelled {
		t.Fatalf("stopReason = %q, want cancelled", result.StopReason)
	}
	info, ok := result.Meta["com.pegg/autoRevert"].(*AutoRevertInfo)
	if !ok {
		t.Fatalf("autoRevert meta missing: %#v", result.Meta)
	}
	if info.MessageID == "" || info.Removed == 0 || info.SnapshotID == "" {
		t.Fatalf("autoRevert info = %+v, want message id, removed count, and snapshot", info)
	}
	msgs, err := mgr.Messages(peggID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages after auto-revert = %#v, want empty", msgs)
	}
}

type emitThenBlockProvider struct {
	started chan struct{}
	text    string
	once    sync.Once
}

func (p *emitThenBlockProvider) Name() string { return "emit-then-block" }

func (p *emitThenBlockProvider) ListModels(context.Context) ([]llm.Model, error) {
	return []llm.Model{{ID: "mock-model"}}, nil
}

func (p *emitThenBlockProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{Model: "mock-model"}, nil
}

func (p *emitThenBlockProvider) ChatStream(ctx context.Context, _ *llm.Request, handler llm.StreamHandler) error {
	if err := handler(llm.StreamChunk{Content: p.text}); err != nil {
		return err
	}
	p.once.Do(func() { close(p.started) })
	<-ctx.Done()
	return ctx.Err()
}

func TestPromptCancelAfterOutputWithinWindowAutoReverts(t *testing.T) {
	prov := &emitThenBlockProvider{started: make(chan struct{}), text: "partial answer"}
	srv, _, mgr := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	newResult := res.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	done := make(chan any, 1)
	go func() {
		out, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
			SessionId: acpID,
			Prompt:    []ContentBlock{{Type: "text", Text: "quick cancel"}},
		}), "req-1")
		if err != nil {
			t.Errorf("prompt: %v", err)
		}
		done <- out
	}()

	select {
	case <-prov.started:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not emit output")
	}

	if err := srv.handleSessionCancel(context.Background(), toJSON(t, SessionCancelParams{SessionId: acpID})); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	var out any
	select {
	case out = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("prompt did not finish after cancel")
	}
	result, ok := out.(SessionPromptResult)
	if !ok {
		t.Fatalf("prompt result = %#v", out)
	}
	if result.StopReason != StopReasonCancelled {
		t.Fatalf("stopReason = %q, want cancelled", result.StopReason)
	}
	if _, ok := result.Meta["com.pegg/autoRevert"].(*AutoRevertInfo); !ok {
		t.Fatalf("autoRevert meta missing: %#v", result.Meta)
	}
	msgs, err := mgr.Messages(peggID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages after auto-revert = %#v, want empty", msgs)
	}
}
