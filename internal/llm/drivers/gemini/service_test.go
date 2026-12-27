package gemini

import (
	"encoding/json"
	"testing"

	"github.com/peggco/pegg/internal/llm"
)

func geminiCall(name string, args map[string]any) geminiPart {
	return geminiPart{FunctionCall: &geminiFuncCall{Name: name, Args: args}}
}

func checkCall(t *testing.T, tc llm.ToolCall, name, path string) {
	t.Helper()
	if tc.Function.Name != name {
		t.Fatalf("call name = %q, want %q", tc.Function.Name, name)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		t.Fatalf("unmarshal args %q: %v", tc.Function.Arguments, err)
	}
	if args["path"] != path {
		t.Fatalf("call args = %+v, want path=%q", args, path)
	}
}

func assertUniqueIDs(t *testing.T, calls []llm.ToolCall) map[string]bool {
	t.Helper()
	seen := make(map[string]bool, len(calls))
	for _, c := range calls {
		if c.ID == "" {
			t.Fatalf("empty call ID for %q", c.Function.Name)
		}
		if seen[c.ID] {
			t.Fatalf("duplicate call ID %q", c.ID)
		}
		seen[c.ID] = true
	}
	return seen
}

func TestToLLMResponseUniqueToolCallIDs(t *testing.T) {
	s := NewService("gemini", ServiceConfig{})
	resp := geminiResponse{Candidates: []geminiCandidate{{
		Content: geminiContent{Parts: []geminiPart{
			geminiCall("read", map[string]any{"path": "a.go"}),
			geminiCall("read", map[string]any{"path": "b.go"}),
		}},
	}}}

	first := s.toLLMResponse("m", resp)
	calls := first.Choices[0].Message.ToolCalls
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(calls))
	}
	seen := assertUniqueIDs(t, calls)
	checkCall(t, calls[0], "read", "a.go")
	checkCall(t, calls[1], "read", "b.go")

	for i := 0; i < 2; i++ {
		again := s.toLLMResponse("m", resp)
		if len(again.Choices[0].Message.ToolCalls) != 2 {
			t.Fatalf("expected two calls on repeated response %d", i)
		}
		for _, c := range again.Choices[0].Message.ToolCalls {
			if seen[c.ID] {
				t.Fatalf("call ID %q reused across responses", c.ID)
			}
			seen[c.ID] = true
		}
	}
}

func TestToStreamChunkUniqueToolCallIDs(t *testing.T) {
	s := NewService("gemini", ServiceConfig{})
	firstChunk := s.toStreamChunk(geminiResponse{Candidates: []geminiCandidate{{
		Content: geminiContent{Parts: []geminiPart{
			geminiCall("read", map[string]any{"path": "a.go"}),
			geminiCall("read", map[string]any{"path": "b.go"}),
		}},
	}}})
	secondChunk := s.toStreamChunk(geminiResponse{Candidates: []geminiCandidate{{
		Content: geminiContent{Parts: []geminiPart{
			geminiCall("write", map[string]any{"path": "c.go"}),
		}},
	}}})
	if len(firstChunk.ToolCalls) != 2 || len(secondChunk.ToolCalls) != 1 {
		t.Fatalf("chunk calls = %d, %d, want 2, 1", len(firstChunk.ToolCalls), len(secondChunk.ToolCalls))
	}
	all := append(append([]llm.ToolCall{}, firstChunk.ToolCalls...), secondChunk.ToolCalls...)
	assertUniqueIDs(t, all)
	checkCall(t, all[0], "read", "a.go")
	checkCall(t, all[1], "read", "b.go")
	checkCall(t, all[2], "write", "c.go")

	thirdChunk := s.toStreamChunk(geminiResponse{Candidates: []geminiCandidate{{
		Content: geminiContent{Parts: []geminiPart{
			geminiCall("read", map[string]any{"path": "d.go"}),
		}},
	}}})
	if len(thirdChunk.ToolCalls) != 1 {
		t.Fatalf("third chunk calls = %d, want 1", len(thirdChunk.ToolCalls))
	}
	seen := assertUniqueIDs(t, all)
	if seen[thirdChunk.ToolCalls[0].ID] {
		t.Fatalf("stream call ID %q reused across chunks", thirdChunk.ToolCalls[0].ID)
	}
}
