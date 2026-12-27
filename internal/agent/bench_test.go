package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/agent/tool"
	filetools "github.com/peggco/pegg/internal/builtin/tools/file"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/vfs"
)

type benchProvider struct {
	name       string
	mode       string
	calls      []llm.ToolCall
	iterations int
	chunks     int
	content    string
}

func (p *benchProvider) Name() string { return p.name }

func (p *benchProvider) ListModels(_ context.Context) ([]llm.Model, error) {
	return []llm.Model{{ID: "bench-model"}}, nil
}

func lastMessageRole(req *llm.Request) llm.Role {
	if len(req.Messages) == 0 {
		return ""
	}
	return req.Messages[len(req.Messages)-1].Role
}

func toolResultCount(req *llm.Request) int {
	n := 0
	for _, m := range req.Messages {
		if m.Role == llm.RoleTool {
			n++
		}
	}
	return n
}

func (p *benchProvider) Chat(_ context.Context, req *llm.Request) (*llm.Response, error) {
	switch p.mode {
	case "calls":
		if lastMessageRole(req) == llm.RoleTool {
			return responseOf(mockResponse{content: "done"}), nil
		}
		return responseOf(mockResponse{calls: p.calls}), nil
	case "iterations":
		if n := toolResultCount(req); n < p.iterations {
			return responseOf(mockResponse{calls: []llm.ToolCall{
				toolCall(fmt.Sprintf("seq_%d", n), "echo", fmt.Sprintf(`{"n":%d}`, n)),
			}}), nil
		}
		return responseOf(mockResponse{content: "done"}), nil
	default:
		return responseOf(mockResponse{content: p.content}), nil
	}
}

func (p *benchProvider) ChatStream(_ context.Context, _ *llm.Request, handler llm.StreamHandler) error {
	for i := 0; i < p.chunks; i++ {
		if err := handler(llm.StreamChunk{Content: "tok "}); err != nil {
			return err
		}
	}
	return handler(llm.StreamChunk{FinishReason: llm.FinishReasonStop, IsDone: true})
}

func newBenchAgent(b *testing.B, prov llm.Provider, opts ...Option) *Agent {
	b.Helper()
	all := append([]Option{
		WithModel(llm.Model{ID: "bench-model"}),
		WithProvider(prov),
		WithLogger(logger.New(logger.LevelInfo, discardHandler{})),
	}, opts...)
	return New("bench-agent", all...)
}

func benchFileVFS(b *testing.B, files int) (*vfs.VFS, []string) {
	b.Helper()
	root := b.TempDir()
	paths := make([]string, 0, files)
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("pkg/mod%d/file%d.go", i%3, i)
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		var sb strings.Builder
		sb.WriteString("package bench\n")
		for line := 0; line < 80; line++ {
			fmt.Fprintf(&sb, "// line %d %s\n", line, strings.Repeat("x", 32))
		}
		if err := os.WriteFile(full, []byte(sb.String()), 0o644); err != nil {
			b.Fatal(err)
		}
		paths = append(paths, rel)
	}
	fs, err := vfs.New(root, vfs.Options{})
	if err != nil {
		b.Fatal(err)
	}
	return fs, paths
}

func BenchmarkAgentRun(b *testing.B) {
	b.Run("simple_text", func(b *testing.B) {
		prov := &benchProvider{name: "mock", content: "hello world"}
		a := newBenchAgent(b, prov)

		for b.Loop() {
			if _, err := a.Run(b.Context(), "say hello"); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("single_tool_call", func(b *testing.B) {
		prov := &benchProvider{
			name:  "mock",
			mode:  "calls",
			calls: []llm.ToolCall{toolCall("call_1", "echo", `{"value":"hello"}`)},
		}
		a := newBenchAgent(b, prov, WithTool(echoTool()))

		for b.Loop() {
			if _, err := a.Run(b.Context(), "use echo"); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ten_parallel_echo_calls", func(b *testing.B) {
		calls := make([]llm.ToolCall, 0, 10)
		for i := 0; i < 10; i++ {
			calls = append(calls, toolCall(fmt.Sprintf("call_%d", i), "echo", fmt.Sprintf(`{"i":%d}`, i)))
		}
		prov := &benchProvider{name: "mock", mode: "calls", calls: calls}
		a := newBenchAgent(b, prov, WithTool(echoTool()))

		for b.Loop() {
			if _, err := a.Run(b.Context(), "run ten tools"); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ten_parallel_read_calls", func(b *testing.B) {
		fs, paths := benchFileVFS(b, 10)
		calls := make([]llm.ToolCall, 0, 10)
		for i, p := range paths {
			calls = append(calls, toolCall(fmt.Sprintf("call_%d", i), "read", fmt.Sprintf(`{"filePath":%q}`, p)))
		}
		prov := &benchProvider{name: "mock", mode: "calls", calls: calls}
		a := newBenchAgent(b, prov, WithTools(filetools.Tools(fs)...))

		for b.Loop() {
			if _, err := a.Run(b.Context(), "read ten files"); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ten_sequential_iterations", func(b *testing.B) {
		prov := &benchProvider{name: "mock", mode: "iterations", iterations: 10}
		a := newBenchAgent(b, prov, WithTool(echoTool()))

		for b.Loop() {
			if _, err := a.Run(b.Context(), "ten steps"); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("stream_50_chunks", func(b *testing.B) {
		prov := &benchProvider{name: "mock", chunks: 50}
		a := newBenchAgent(b, prov)
		handler := func(StreamEvent) error { return nil }

		for b.Loop() {
			if _, err := a.RunStream(b.Context(), "stream", handler); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkAgentVisibleTools(b *testing.B) {
	fs, _ := benchFileVFS(b, 2)
	a := newBenchAgent(b, &benchProvider{name: "mock"}, WithTools(filetools.Tools(fs)...))
	for i := 0; i < 20; i++ {
		name := fmt.Sprintf("echo-%02d", i)
		t := tool.NewSpec(name, "echoes the input", map[string]any{"type": "object"}, func(_ context.Context, args string) (string, error) {
			return "echo:" + args, nil
		})
		if err := a.Tools.Register(t); err != nil {
			b.Fatal(err)
		}
	}

	for b.Loop() {
		if tools := a.visibleTools(); len(tools) == 0 {
			b.Fatal("no visible tools")
		}
	}
}
