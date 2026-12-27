package middlewares

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/builtin/middlewares/compaction"
	"github.com/peggco/pegg/internal/builtin/middlewares/permission"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/llm"
)

func newBenchPermission(cfg *config.PermissionConfig) *permission.Middleware {
	return permission.New(permission.Deps{Config: cfg})
}

func benchAgentContext() context.Context {
	a := agent.New("bench", agent.WithModel(llm.Model{ID: "bench-model"}))
	return agent.WithAgent(context.Background(), a)
}

func benchNaturalText() string {
	var sb strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&sb, "The quick brown fox jumps over the lazy dog number %d while exploring the codebase carefully. ", i)
	}
	return sb.String()
}

func BenchmarkLoopDetectorAfterLLM(b *testing.B) {
	texts := make([]string, 16)
	for i := range texts {
		texts[i] = fmt.Sprintf("%s unique ending %d", benchNaturalText(), i)
	}
	callArgs := []string{`{"filePath":"pkg/main.go"}`, `{"filePath":"pkg/util.go"}`, `{"filePath":"internal/app.go"}`, `{"pattern":"TODO","path":"."}`}
	resps := make([]*llm.Response, len(texts))
	for i := range texts {
		msg := llm.AssistantMessage(texts[i])
		msg.ToolCalls = []llm.ToolCall{{ID: "call_1", Type: "function", Function: llm.Function{Name: "read", Arguments: callArgs[i%len(callArgs)]}}}
		fr := llm.FinishReasonStop
		resps[i] = &llm.Response{Choices: []llm.Choice{{Message: &msg, FinishReason: &fr}}}
	}
	ctx := benchAgentContext()
	req := llm.NewRequest("bench-model", nil)
	detector := NewLoopDetector()
	for b.Loop() {
		for _, resp := range resps {
			if err := detector.AfterLLM(ctx, req, resp); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkLoopDetectorStream(b *testing.B) {
	chunks := make([]llm.StreamChunk, 0, 200)
	for i := 0; i < 200; i++ {
		chunks = append(chunks, llm.StreamChunk{Content: fmt.Sprintf("token-%03d natural streamed content ", i)})
	}
	ctx := benchAgentContext()
	req := llm.NewRequest("bench-model", nil)
	detector := NewLoopDetector()
	handler := func(llm.StreamChunk) error { return nil }
	next := func(ctx context.Context, _ *llm.Request, h llm.StreamHandler) error {
		for _, chunk := range chunks {
			if err := h(chunk); err != nil {
				return err
			}
		}
		return nil
	}
	for b.Loop() {
		if err := detector.InvokeLLMStream(ctx, req, handler, next); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompactionBeforeLLM(b *testing.B) {
	cfg := config.DefaultConfig().Compaction
	mw := compaction.New(compaction.Deps{Config: cfg})
	ctx := benchAgentContext()
	history := make([]llm.Message, 0, 60)
	history = append(history, llm.SystemMessage("system prompt"))
	for i := 0; i < 50; i++ {
		if i%2 == 0 {
			history = append(history, llm.UserMessage(fmt.Sprintf("user message %d %s", i, strings.Repeat("request context ", 20))))
		} else {
			history = append(history, llm.ToolMessage(fmt.Sprintf("tool output %d %s", i, strings.Repeat("file content line ", 120)), fmt.Sprintf("call_%d", i)))
		}
	}
	req := llm.NewRequest("bench-model", history)
	for b.Loop() {
		if err := mw.BeforeLLM(ctx, req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompactionInvokeTool(b *testing.B) {
	cfg := config.DefaultConfig().Compaction
	mw := compaction.New(compaction.Deps{Config: cfg})
	ctx := benchAgentContext()
	call := llm.ToolCall{ID: "call_1", Function: llm.Function{Name: "read", Arguments: `{"filePath":"a.go"}`}}
	output := strings.Repeat("tool output line\n", 400)
	next := func(context.Context, llm.ToolCall) (string, error) { return output, nil }
	for b.Loop() {
		if _, err := mw.InvokeTool(ctx, call, next); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPermissionInvokeTool(b *testing.B) {
	cfg := config.DefaultConfig().Permission
	mw := newBenchPermission(cfg)
	ctx := benchAgentContext()
	call := llm.ToolCall{ID: "call_1", Function: llm.Function{Name: "read", Arguments: `{"filePath":"a.go"}`}}
	next := func(context.Context, llm.ToolCall) (string, error) { return "ok", nil }
	for b.Loop() {
		if _, err := mw.InvokeTool(ctx, call, next); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRedaction(b *testing.B) {
	r := NewRedaction()
	b.Run("plain_4KB", func(b *testing.B) {
		text := strings.Repeat("ordinary file content with words and numbers 1234567890\n", 80)
		for b.Loop() {
			if out := r.RedactString(text); out == "" {
				b.Fatal("empty")
			}
		}
	})
	b.Run("secrets_4KB", func(b *testing.B) {
		text := strings.Repeat("normal line\n", 40) + "api_key=sk-abcdefghijklmnopqrstuvwxyz123456\n" + strings.Repeat("more content\n", 40)
		for b.Loop() {
			if out := r.RedactString(text); !strings.Contains(out, RedactionToken) {
				b.Fatal("secret not redacted")
			}
		}
	})
}

func BenchmarkRedactionBeforeLLM(b *testing.B) {
	r := NewRedaction()
	msgs := make([]llm.Message, 0, 20)
	msgs = append(msgs, llm.SystemMessage("system prompt"))
	for i := 0; i < 9; i++ {
		msgs = append(msgs, llm.UserMessage(fmt.Sprintf("user %d %s", i, strings.Repeat("context word ", 30))))
		msgs = append(msgs, llm.ToolMessage(fmt.Sprintf("tool result %d %s", i, strings.Repeat("file output line ", 60)), fmt.Sprintf("call_%d", i)))
	}
	req := llm.NewRequest("bench-model", msgs)
	ctx := context.Background()
	for b.Loop() {
		if err := r.BeforeLLM(ctx, req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStallInvokeLLM(b *testing.B) {
	stall := NewStall()
	req := llm.NewRequest("bench-model", nil)
	next := func(context.Context, *llm.Request) (*llm.Response, error) {
		return &llm.Response{}, nil
	}
	for b.Loop() {
		if _, err := stall.InvokeLLM(context.Background(), req, next); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRetryInvokeLLM(b *testing.B) {
	retry := NewRetry()
	req := llm.NewRequest("bench-model", nil)
	next := func(context.Context, *llm.Request) (*llm.Response, error) {
		return &llm.Response{}, nil
	}
	for b.Loop() {
		if _, err := retry.InvokeLLM(context.Background(), req, next); err != nil {
			b.Fatal(err)
		}
	}
}
