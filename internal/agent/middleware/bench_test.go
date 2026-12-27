package middleware

import (
	"context"
	"testing"

	"github.com/peggco/pegg/internal/llm"
)

var benchSink int

type benchPassMW struct {
	BaseMiddleware
}

func (m *benchPassMW) BeforeLLM(context.Context, *llm.Request) error { benchSink++; return nil }
func (m *benchPassMW) AfterLLM(context.Context, *llm.Request, *llm.Response) error {
	benchSink++
	return nil
}
func (m *benchPassMW) BeforeTool(context.Context, llm.ToolCall) error { benchSink++; return nil }
func (m *benchPassMW) AfterTool(context.Context, llm.ToolCall, string, error) error {
	benchSink++
	return nil
}

type benchInvokeMW struct {
	benchPassMW
}

func (m *benchInvokeMW) InvokeLLM(ctx context.Context, req *llm.Request, next LLMInvoker) (*llm.Response, error) {
	benchSink++
	return next(ctx, req)
}

func (m *benchInvokeMW) InvokeTool(ctx context.Context, call llm.ToolCall, next ToolInvoker) (string, error) {
	benchSink++
	return next(ctx, call)
}

func benchChain(n int) *Chain {
	mws := make([]Middleware, 0, n)
	for i := 0; i < n; i++ {
		m := &benchInvokeMW{}
		mws = append(mws, m)
	}
	return NewChain(mws...)
}

func BenchmarkChainBeforeLLM(b *testing.B) {
	for _, tc := range []struct {
		name string
		mws  int
	}{
		{name: "empty", mws: 0},
		{name: "five", mws: 5},
	} {
		b.Run(tc.name, func(b *testing.B) {
			chain := benchChain(tc.mws)
			req := llm.NewRequest("model", nil)
			for b.Loop() {
				if err := chain.BeforeLLM(context.Background(), req); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkChainAfterLLM(b *testing.B) {
	chain := benchChain(5)
	req := llm.NewRequest("model", nil)
	resp := &llm.Response{}
	for b.Loop() {
		if err := chain.AfterLLM(context.Background(), req, resp); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkChainBeforeTool(b *testing.B) {
	chain := benchChain(5)
	call := llm.ToolCall{ID: "call_1", Function: llm.Function{Name: "read", Arguments: `{"filePath":"a.go"}`}}
	for b.Loop() {
		if err := chain.BeforeTool(context.Background(), call); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkChainAfterTool(b *testing.B) {
	chain := benchChain(5)
	call := llm.ToolCall{ID: "call_1", Function: llm.Function{Name: "read", Arguments: `{"filePath":"a.go"}`}}
	for b.Loop() {
		if err := chain.AfterTool(context.Background(), call, "output", nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkChainInvokeLLM(b *testing.B) {
	chain := benchChain(5)
	req := llm.NewRequest("model", nil)
	next := func(context.Context, *llm.Request) (*llm.Response, error) {
		return &llm.Response{}, nil
	}
	for b.Loop() {
		if _, err := chain.InvokeLLM(context.Background(), req, next); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkChainInvokeTool(b *testing.B) {
	chain := benchChain(5)
	call := llm.ToolCall{ID: "call_1", Function: llm.Function{Name: "read", Arguments: `{"filePath":"a.go"}`}}
	next := func(context.Context, llm.ToolCall) (string, error) {
		return "ok", nil
	}
	for b.Loop() {
		if _, err := chain.InvokeTool(context.Background(), call, next); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkChainInvokeLLMStream(b *testing.B) {
	chain := benchChain(5)
	req := llm.NewRequest("model", nil)
	handler := func(llm.StreamChunk) error { return nil }
	next := func(context.Context, *llm.Request, llm.StreamHandler) error { return nil }
	for b.Loop() {
		if err := chain.InvokeLLMStream(context.Background(), req, handler, next); err != nil {
			b.Fatal(err)
		}
	}
}
