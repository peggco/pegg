package agent

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/peggco/pegg/internal/agent/tool"
	"github.com/peggco/pegg/internal/llm"
)

func TestInjectUserMessageAtToolBoundary(t *testing.T) {
	a, prov := newTestAgent(t)
	prov.streams = [][]llm.StreamChunk{
		{{ToolCalls: []llm.ToolCall{toolCall("call-1", "echo", `{"text":"x"}`)}, FinishReason: llm.FinishReasonToolCalls}},
		{{Content: "done after inject"}},
	}

	a.Tools.Register(tool.NewSpec("echo", "echoes the input", nil, func(_ context.Context, _ string) (string, error) {
		a.InjectUserMessage("change of plan", nil)
		return "ok", nil
	}))

	var mu sync.Mutex
	var events []StreamEvent
	result, err := a.RunStream(context.Background(), "start", func(ev StreamEvent) error {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	var userTexts []string
	for _, m := range result.History {
		if m.Role == llm.RoleUser {
			userTexts = append(userTexts, llm.MessageText(m))
		}
	}
	if len(userTexts) != 2 || userTexts[0] != "start" || userTexts[1] != "change of plan" {
		t.Fatalf("user messages = %#v, want [start, change of plan]", userTexts)
	}

	toolIdx, injectedIdx, finalIdx := -1, -1, -1
	for i, m := range result.History {
		switch {
		case m.Role == llm.RoleTool:
			toolIdx = i
		case m.Role == llm.RoleUser && strings.Contains(llm.MessageText(m), "change of plan"):
			injectedIdx = i
		case m.Role == llm.RoleAssistant && strings.Contains(llm.MessageText(m), "done after inject"):
			finalIdx = i
		}
	}
	if !(toolIdx >= 0 && injectedIdx > toolIdx && finalIdx > injectedIdx) {
		t.Fatalf("unexpected history ordering: tool=%d injected=%d final=%d history=%#v", toolIdx, injectedIdx, finalIdx, result.History)
	}

	found := false
	for _, ev := range events {
		if ev.Type == StreamUserMessage && ev.Content == "change of plan" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected StreamUserMessage event, got %#v", events)
	}

	if prov.lastReq == nil {
		t.Fatal("expected provider request")
	}
	lastUser := ""
	for _, m := range prov.lastReq.Messages {
		if m.Role == llm.RoleUser {
			lastUser = llm.MessageText(m)
		}
	}
	if lastUser != "change of plan" {
		t.Fatalf("last provider user message = %q, want injected message", lastUser)
	}
}
