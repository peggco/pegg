package agent

import (
	"context"
	"sync"
	"testing"

	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
)

func TestRunNormalizesEmptyAndDuplicateToolCallIDs(t *testing.T) {
	bus := event.New()
	var mu sync.Mutex
	var callEvents []AgentToolCall
	var resultEvents []AgentToolResult
	if err := bus.Subscribe(TopicAgentToolCall, func(e AgentToolCall) {
		mu.Lock()
		callEvents = append(callEvents, e)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	if err := bus.Subscribe(TopicAgentToolResult, func(e AgentToolResult) {
		mu.Lock()
		resultEvents = append(resultEvents, e)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}

	a, prov := newTestAgent(t, WithBus(bus), WithTool(echoTool()))
	prov.responses = []mockResponse{
		{calls: []llm.ToolCall{
			toolCall("", "echo", `{"n":"0"}`),
			toolCall("keep-me", "echo", `{"n":"1"}`),
			toolCall("dup", "echo", `{"n":"2"}`),
			toolCall("dup", "echo", `{"n":"3"}`),
		}},
		{calls: []llm.ToolCall{
			toolCall("keep-me", "echo", `{"n":"4"}`),
			toolCall("", "echo", `{"n":"5"}`),
		}},
		{content: "done"},
	}

	res, err := a.Run(context.Background(), "run tools")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "done" {
		t.Fatalf("output = %q, want done", res.Output)
	}

	mu.Lock()
	calls := append([]AgentToolCall{}, callEvents...)
	results := append([]AgentToolResult{}, resultEvents...)
	mu.Unlock()
	if len(calls) != 6 || len(results) != 6 {
		t.Fatalf("call events=%d result events=%d, want 6 each", len(calls), len(results))
	}
	if calls[0].Call.Function.Arguments != `{"n":"0"}` {
		t.Fatalf("first call event out of order: %+v", calls[0].Call)
	}

	seen := make(map[string]bool)
	for i := range calls {
		id := calls[i].Call.ID
		if id == "" {
			t.Fatalf("call event %d has empty ID", i)
		}
		if seen[id] {
			t.Fatalf("call event %d duplicates ID %q", i, id)
		}
		seen[id] = true
		if results[i].CallID != id {
			t.Fatalf("result %d call ID = %q, want %q", i, results[i].CallID, id)
		}
	}
	if calls[1].Call.ID != "keep-me" {
		t.Fatalf("unique provider ID keep-me was altered to %q", calls[1].Call.ID)
	}
	if calls[2].Call.ID != "dup" {
		t.Fatalf("first duplicate provider ID was altered to %q, want dup", calls[2].Call.ID)
	}
	if calls[4].Call.ID == "keep-me" {
		t.Fatalf("provider ID reused across iterations was not remapped")
	}

	var assistantCallIDs []string
	var toolMessageIDs []string
	for _, m := range res.History {
		if m.Role == llm.RoleAssistant {
			for _, tc := range m.ToolCalls {
				assistantCallIDs = append(assistantCallIDs, tc.ID)
			}
		}
		if m.Role == llm.RoleTool {
			toolMessageIDs = append(toolMessageIDs, m.ToolCallID)
		}
	}
	if len(assistantCallIDs) != 6 || len(toolMessageIDs) != 6 {
		t.Fatalf("assistant call IDs=%d tool message IDs=%d, want 6 each", len(assistantCallIDs), len(toolMessageIDs))
	}
	for i := range calls {
		if assistantCallIDs[i] != calls[i].Call.ID {
			t.Fatalf("history assistant call %d ID = %q, want %q", i, assistantCallIDs[i], calls[i].Call.ID)
		}
		if toolMessageIDs[i] != calls[i].Call.ID {
			t.Fatalf("history tool message %d ID = %q, want %q", i, toolMessageIDs[i], calls[i].Call.ID)
		}
	}
}

func TestRunStreamNormalizesMissingToolCallIDs(t *testing.T) {
	bus := event.New()
	var mu sync.Mutex
	var callEvents []AgentToolCall
	var resultEvents []AgentToolResult
	if err := bus.Subscribe(TopicAgentToolCall, func(e AgentToolCall) {
		mu.Lock()
		callEvents = append(callEvents, e)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	if err := bus.Subscribe(TopicAgentToolResult, func(e AgentToolResult) {
		mu.Lock()
		resultEvents = append(resultEvents, e)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}

	a, prov := newTestAgent(t, WithBus(bus), WithTool(echoTool()))
	prov.streams = [][]llm.StreamChunk{
		{
			{ToolCalls: []llm.ToolCall{{
				Index: 0, Type: "function",
				Function: llm.Function{Name: "echo", Arguments: `{"n":"0"}`},
			}}},
			{ToolCalls: []llm.ToolCall{{
				Index: 1, Type: "function",
				Function: llm.Function{Name: "echo", Arguments: `{"n":"1"}`},
			}}},
			{FinishReason: llm.FinishReasonToolCalls, IsDone: true},
		},
		{
			{Content: "ok"},
			{FinishReason: llm.FinishReasonStop, IsDone: true},
		},
	}

	var streamCallIDs []string
	var streamResultIDs []string
	res, err := a.RunStream(context.Background(), "stream tools", func(e StreamEvent) error {
		switch e.Type {
		case StreamToolCall:
			streamCallIDs = append(streamCallIDs, e.ToolCall.ID)
		case StreamToolResult:
			streamResultIDs = append(streamResultIDs, e.ToolCall.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "ok" {
		t.Fatalf("output = %q, want ok", res.Output)
	}

	mu.Lock()
	calls := append([]AgentToolCall{}, callEvents...)
	results := append([]AgentToolResult{}, resultEvents...)
	mu.Unlock()
	if len(calls) != 2 || len(results) != 2 {
		t.Fatalf("call events=%d result events=%d, want 2 each", len(calls), len(results))
	}
	if len(streamCallIDs) != 2 || len(streamResultIDs) != 2 {
		t.Fatalf("stream tool call IDs=%d tool result IDs=%d, want 2 each", len(streamCallIDs), len(streamResultIDs))
	}
	seen := map[string]bool{}
	for i := range calls {
		id := calls[i].Call.ID
		if id == "" || seen[id] {
			t.Fatalf("normalized stream call %d ID = %q, must be non-empty unique", i, id)
		}
		seen[id] = true
		if streamCallIDs[i] != id {
			t.Fatalf("stream tool call %d ID = %q, want %q", i, streamCallIDs[i], id)
		}
		if results[i].CallID != id {
			t.Fatalf("tool result %d ID = %q, want %q", i, results[i].CallID, id)
		}
		if streamResultIDs[i] != id {
			t.Fatalf("stream tool result %d ID = %q, want %q", i, streamResultIDs[i], id)
		}
	}
	var toolMessageIDs []string
	for _, m := range res.History {
		if m.Role == llm.RoleTool {
			toolMessageIDs = append(toolMessageIDs, m.ToolCallID)
		}
	}
	if len(toolMessageIDs) != 2 || toolMessageIDs[0] != calls[0].Call.ID || toolMessageIDs[1] != calls[1].Call.ID {
		t.Fatalf("history tool message IDs = %v, want %v", toolMessageIDs, []string{calls[0].Call.ID, calls[1].Call.ID})
	}
}
