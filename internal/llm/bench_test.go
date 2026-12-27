package llm

import (
	"fmt"
	"strings"
	"testing"

	json "github.com/goccy/go-json"
)

func benchRequest() *Request {
	msgs := make([]Message, 0, 24)
	msgs = append(msgs, SystemMessage(strings.Repeat("system instruction ", 40)))
	for i := 0; i < 20; i++ {
		if i%2 == 0 {
			msgs = append(msgs, UserMessage(fmt.Sprintf("user message %d: %s", i, strings.Repeat("payload ", 20))))
			continue
		}
		msgs = append(msgs, AssistantMessage(fmt.Sprintf("assistant reply %d: %s", i, strings.Repeat("answer ", 30))))
	}
	msgs = append(msgs, ToolMessage(strings.Repeat("file content ", 80), "call_1"))

	tools := make([]Tool, 0, 12)
	for i := 0; i < 12; i++ {
		tools = append(tools, Tool{
			Type: "function",
			Function: ToolFunction{
				Name:        fmt.Sprintf("tool_%02d", i),
				Description: strings.Repeat("tool description ", 10),
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"filePath": map[string]any{"type": "string", "description": "path"},
						"content":  map[string]any{"type": "string", "description": "content"},
					},
					"required": []string{"filePath"},
				},
			},
		})
	}

	req := NewRequest("bench-model", msgs).
		WithTemperature(0.7).
		WithMaxTokens(4096).
		WithTools(tools)
	return req
}

func BenchmarkRequestMarshal(b *testing.B) {
	req := benchRequest()
	b.ReportAllocs()
	for b.Loop() {
		data, err := json.Marshal(req)
		if err != nil {
			b.Fatal(err)
		}
		if len(data) == 0 {
			b.Fatal("empty payload")
		}
	}
}

func BenchmarkResponseUnmarshal(b *testing.B) {
	payload := []byte(`{
		"id":"chatcmpl-1","object":"chat.completion","created":1700000000,"model":"bench-model",
		"choices":[{"index":0,"message":{"role":"assistant","content":"` + strings.Repeat("answer ", 100) + `"},"finish_reason":"stop"}],
		"usage":{"prompt_tokens":1200,"completion_tokens":300,"total_tokens":1500}
	}`)
	var resp Response
	b.ReportAllocs()
	for b.Loop() {
		resp = Response{}
		if err := json.Unmarshal(payload, &resp); err != nil {
			b.Fatal(err)
		}
		if resp.GetContent() == "" {
			b.Fatal("missing content")
		}
	}
}

func BenchmarkStreamResponseDecode(b *testing.B) {
	payload := []byte(`{
		"id":"chatcmpl-1","object":"chat.completion.chunk","created":1700000000,"model":"bench-model",
		"choices":[{"index":0,"delta":{"role":"assistant","content":"streamed token "},"finish_reason":null}]
	}`)
	b.ReportAllocs()
	for b.Loop() {
		var sr StreamResponse
		if err := json.Unmarshal(payload, &sr); err != nil {
			b.Fatal(err)
		}
		chunk := sr.ToChunk()
		if chunk.Content == "" {
			b.Fatal("missing content chunk")
		}
	}
}

func BenchmarkStreamResponseDecodeToolCalls(b *testing.B) {
	payload := []byte(`{
		"id":"chatcmpl-1","object":"chat.completion.chunk","created":1700000000,"model":"bench-model",
		"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"filePath\":\"a.go\"}"}},{"index":1,"id":"call_2","type":"function","function":{"name":"read","arguments":"{\"filePath\":\"b.go\"}"}}]},"finish_reason":null}]
	}`)
	b.ReportAllocs()
	for b.Loop() {
		var sr StreamResponse
		if err := json.Unmarshal(payload, &sr); err != nil {
			b.Fatal(err)
		}
		chunk := sr.ToChunk()
		if len(chunk.ToolCalls) != 2 {
			b.Fatalf("tool calls = %d, want 2", len(chunk.ToolCalls))
		}
	}
}
