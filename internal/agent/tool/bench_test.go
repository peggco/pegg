package tool

import (
	"context"
	"fmt"
	"testing"
)

type benchTool struct {
	name string
}

func (t benchTool) Name() string        { return t.name }
func (t benchTool) Description() string { return "benchmark tool" }
func (t benchTool) Parameters() any {
	return map[string]any{"type": "object"}
}
func (t benchTool) Execute(context.Context, string) (string, error) { return "ok", nil }

func newBenchRegistry(b *testing.B, n int) *Registry {
	b.Helper()
	r := NewRegistry()
	for i := 0; i < n; i++ {
		if err := r.Register(benchTool{name: fmt.Sprintf("tool_%02d", i)}); err != nil {
			b.Fatal(err)
		}
	}
	return r
}

func BenchmarkRegistryGet(b *testing.B) {
	r := newBenchRegistry(b, 12)
	for b.Loop() {
		if _, ok := r.Get("tool_06"); !ok {
			b.Fatal("missing tool")
		}
	}
}

func BenchmarkRegistryList(b *testing.B) {
	r := newBenchRegistry(b, 12)
	for b.Loop() {
		if len(r.List()) != 12 {
			b.Fatal("wrong tool count")
		}
	}
}

func BenchmarkRegistryLLMTools(b *testing.B) {
	r := newBenchRegistry(b, 12)
	for b.Loop() {
		if len(r.LLMTools()) != 12 {
			b.Fatal("wrong tool count")
		}
	}
}

func BenchmarkSpecExecute(b *testing.B) {
	spec := NewSpec("echo", "echoes", map[string]any{"type": "object"}, func(_ context.Context, args string) (string, error) {
		return args, nil
	})
	for b.Loop() {
		if _, err := spec.Execute(b.Context(), `{"value":"hello"}`); err != nil {
			b.Fatal(err)
		}
	}
}
