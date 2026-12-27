package hook

import (
	"context"
	"testing"
)

type benchValue struct {
	Path    string
	Content string
}

func BenchmarkApplyFilterNoHooks(b *testing.B) {
	b.Cleanup(ResetDefault)
	SetDefault(NewBus())
	ctx := context.Background()
	val := benchValue{Path: "a/b.go", Content: "package main"}

	for b.Loop() {
		out, errs := ApplyFilter(ctx, "bench.missing", val)
		if len(errs) > 0 || out.Path != val.Path {
			b.Fatal("unexpected filter result")
		}
	}
}

func BenchmarkApplyFilterWithHook(b *testing.B) {
	b.Cleanup(ResetDefault)
	bus := NewBus()
	SetDefault(bus)
	bus.Registry().AddFilter("bench.filter", 10, func(_ context.Context, value any) (any, error) {
		return value, nil
	})
	ctx := context.Background()
	val := benchValue{Path: "a/b.go", Content: "package main"}

	for b.Loop() {
		if _, errs := ApplyFilter(ctx, "bench.filter", val); len(errs) > 0 {
			b.Fatal(errs)
		}
	}
}

func BenchmarkRegistryApplyFiltersDirect(b *testing.B) {
	reg := NewRegistry()
	reg.AddFilter("bench.filter", 10, func(_ context.Context, value any) (any, error) {
		return value, nil
	})
	ctx := context.Background()
	val := benchValue{Path: "a/b.go", Content: "package main"}

	for b.Loop() {
		if _, errs := reg.ApplyFilters(ctx, "bench.filter", val); len(errs) > 0 {
			b.Fatal(errs)
		}
	}
}

func BenchmarkRegistryHas(b *testing.B) {
	reg := NewRegistry()
	reg.AddFilter("bench.filter", 10, func(_ context.Context, value any) (any, error) {
		return value, nil
	})
	for b.Loop() {
		if !reg.Has("bench.filter", Filter) {
			b.Fatal("missing filter")
		}
	}
}
