package middlewares

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
)

const stallTestTimeout = 50 * time.Millisecond

func TestStallStreamRetriesOnSilence(t *testing.T) {
	s := NewStall(WithStallTimeout(stallTestTimeout))
	req := llm.NewRequest("m", nil)

	var calls atomic.Int32
	var chunks []string
	err := s.InvokeLLMStream(context.Background(), req, func(chunk llm.StreamChunk) error {
		chunks = append(chunks, chunk.Content)
		return nil
	}, func(ctx context.Context, _ *llm.Request, handler llm.StreamHandler) error {
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return ctx.Err()
		}
		return handler(llm.StreamChunk{Content: "ok"})
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
	if len(chunks) != 1 || chunks[0] != "ok" {
		t.Fatalf("chunks = %v, want [ok]", chunks)
	}
}

func TestStallStreamMaxRetries(t *testing.T) {
	s := NewStall(WithStallTimeout(stallTestTimeout), WithStallMaxRetries(1))
	req := llm.NewRequest("m", nil)

	var calls atomic.Int32
	err := s.InvokeLLMStream(context.Background(), req, func(llm.StreamChunk) error { return nil }, func(ctx context.Context, _ *llm.Request, _ llm.StreamHandler) error {
		calls.Add(1)
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, errStallTimeout) {
		t.Fatalf("expected errStallTimeout, got %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestStallStreamNoRetryAfterOutput(t *testing.T) {
	s := NewStall(WithStallTimeout(stallTestTimeout))
	req := llm.NewRequest("m", nil)

	var calls atomic.Int32
	var chunks []string
	err := s.InvokeLLMStream(context.Background(), req, func(chunk llm.StreamChunk) error {
		chunks = append(chunks, chunk.Content)
		return nil
	}, func(ctx context.Context, _ *llm.Request, handler llm.StreamHandler) error {
		calls.Add(1)
		if err := handler(llm.StreamChunk{Content: "partial"}); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, errStallAfterOutput) {
		t.Fatalf("expected errStallAfterOutput, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
	if len(chunks) != 1 || chunks[0] != "partial" {
		t.Fatalf("chunks = %v, want [partial]", chunks)
	}
}

func TestStallStreamFinishedChunk(t *testing.T) {
	s := NewStall(WithStallTimeout(stallTestTimeout))
	req := llm.NewRequest("m", nil)

	var calls atomic.Int32
	err := s.InvokeLLMStream(context.Background(), req, func(llm.StreamChunk) error { return nil }, func(ctx context.Context, _ *llm.Request, handler llm.StreamHandler) error {
		calls.Add(1)
		if err := handler(llm.StreamChunk{Content: "done", IsDone: true}); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
}

func TestStallStreamNullFinishReasonIsNotDone(t *testing.T) {
	s := NewStall(WithStallTimeout(stallTestTimeout))
	req := llm.NewRequest("m", nil)

	var calls atomic.Int32
	err := s.InvokeLLMStream(context.Background(), req, func(llm.StreamChunk) error { return nil }, func(ctx context.Context, _ *llm.Request, handler llm.StreamHandler) error {
		if calls.Add(1) == 1 {
			if err := handler(llm.StreamChunk{FinishReason: llm.FinishReasonNull}); err != nil {
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		}
		return handler(llm.StreamChunk{Content: "ok", IsDone: true})
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestStallStreamContextCancel(t *testing.T) {
	s := NewStall(WithStallTimeout(time.Hour))
	req := llm.NewRequest("m", nil)

	ctx, cancel := context.WithCancel(context.Background())
	var calls atomic.Int32
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	err := s.InvokeLLMStream(ctx, req, func(llm.StreamChunk) error { return nil }, func(ctx context.Context, _ *llm.Request, _ llm.StreamHandler) error {
		calls.Add(1)
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
}

func TestStallStreamHandlerError(t *testing.T) {
	s := NewStall(WithStallTimeout(time.Hour))
	req := llm.NewRequest("m", nil)

	boom := errors.New("handler failed")
	var calls atomic.Int32
	err := s.InvokeLLMStream(context.Background(), req, func(llm.StreamChunk) error {
		return boom
	}, func(_ context.Context, _ *llm.Request, handler llm.StreamHandler) error {
		calls.Add(1)
		return handler(llm.StreamChunk{Content: "x"})
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected handler error, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
}

func TestStallInvokeLLMRetriesAndPublishesWarning(t *testing.T) {
	bus := event.New()
	a := agent.New("stall-sync-agent", agent.WithBus(bus))
	ctx := agent.WithAgent(context.Background(), a)

	var warnings atomic.Int32
	_ = bus.Subscribe(agent.TopicErrorMessage, func(ev agent.ErrorMessage) {
		if ev.AgentID == a.ID && strings.Contains(ev.Message, "stalled") {
			warnings.Add(1)
		}
	})

	s := NewStall(WithStallTimeout(stallTestTimeout))
	req := llm.NewRequest("m", nil)
	var calls atomic.Int32
	resp, err := s.InvokeLLM(ctx, req, func(ctx context.Context, _ *llm.Request) (*llm.Response, error) {
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &llm.Response{}, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp == nil {
		t.Fatal("want response after retry")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
	if warnings.Load() == 0 {
		t.Fatal("stall retry should publish an agent warning")
	}
}

func TestStallDisabledPassesThrough(t *testing.T) {
	s := NewStall(WithStallTimeout(stallTestTimeout), WithStallEnabled(false))
	req := llm.NewRequest("m", nil)
	calls := 0
	resp, err := s.InvokeLLM(context.Background(), req, func(ctx context.Context, _ *llm.Request) (*llm.Response, error) {
		calls++
		time.Sleep(3 * stallTestTimeout)
		return &llm.Response{}, nil
	})
	if err != nil || resp == nil {
		t.Fatalf("disabled stall should pass through: resp=%v err=%v", resp, err)
	}
	err = s.InvokeLLMStream(context.Background(), req, func(llm.StreamChunk) error { return nil }, func(ctx context.Context, _ *llm.Request, h llm.StreamHandler) error {
		calls++
		time.Sleep(3 * stallTestTimeout)
		return h(llm.StreamChunk{Content: "ok", IsDone: true})
	})
	if err != nil {
		t.Fatalf("disabled stall stream: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}
