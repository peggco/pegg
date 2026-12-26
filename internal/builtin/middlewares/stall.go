package middlewares

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/peggco/pegg/internal/agent"
	agentmw "github.com/peggco/pegg/internal/agent/middleware"
	"github.com/peggco/pegg/internal/llm"
)

const (
	DefaultStallTimeout = 30 * time.Second
	stallCancelGrace    = time.Second
)

var (
	errStallTimeout     = errors.New("provider request stalled: no response within the idle window")
	errStallAfterOutput = errors.New("provider stream stalled after partial output; not retrying to avoid duplicate content")
)

type StallOption func(*Stall)

func WithStallTimeout(d time.Duration) StallOption {
	return func(s *Stall) {
		if d > 0 {
			s.timeout = d
		}
	}
}

func WithStallMaxRetries(n int) StallOption {
	return func(s *Stall) {
		if n >= 0 {
			s.maxRetries = n
		}
	}
}

func WithStallEnabled(enabled bool) StallOption {
	return func(s *Stall) { s.enabled = enabled }
}

type Stall struct {
	agentmw.BaseMiddleware
	timeout    time.Duration
	maxRetries int
	enabled    bool
}

func NewStall(opts ...StallOption) *Stall {
	s := &Stall{timeout: DefaultStallTimeout, enabled: true}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Stall) InvokeLLMStream(ctx context.Context, req *llm.Request, handler llm.StreamHandler, next agentmw.LLMStreamInvoker) error {
	if !s.enabled {
		return next(ctx, req, handler)
	}
	retried := false
	for attempt := 0; ; attempt++ {
		err, stalled := s.runStream(ctx, req, handler, next)
		if !stalled {
			if retried {
				s.publishFinished(ctx)
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.maxRetries > 0 && attempt >= s.maxRetries {
			if retried {
				s.publishFinished(ctx)
			}
			return err
		}
		retried = true
		s.publishRetry(ctx, attempt+1, err)
	}
}

func (s *Stall) InvokeLLM(ctx context.Context, req *llm.Request, next agentmw.LLMInvoker) (*llm.Response, error) {
	if !s.enabled {
		return next(ctx, req)
	}
	retried := false
	for attempt := 0; ; attempt++ {
		resp, err, stalled := s.runSync(ctx, req, next)
		if !stalled {
			if retried {
				s.publishFinished(ctx)
			}
			return resp, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if s.maxRetries > 0 && attempt >= s.maxRetries {
			if retried {
				s.publishFinished(ctx)
			}
			return nil, err
		}
		retried = true
		s.publishRetry(ctx, attempt+1, err)
	}
}

func (s *Stall) runSync(ctx context.Context, req *llm.Request, next agentmw.LLMInvoker) (*llm.Response, error, bool) {
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type result struct {
		resp *llm.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := next(attemptCtx, req)
		done <- result{resp: resp, err: err}
	}()

	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	select {
	case r := <-done:
		return r.resp, r.err, false
	case <-timer.C:
		cancel()
		waitFor(done, stallCancelGrace)
		return nil, errStallTimeout, true
	case <-ctx.Done():
		cancel()
		waitFor(done, stallCancelGrace)
		return nil, ctx.Err(), false
	}
}

func (s *Stall) publishRetry(ctx context.Context, attempt int, err error) {
	a := agent.FromContext(ctx)
	if a == nil || a.Bus == nil {
		return
	}
	msg := fmt.Sprintf("Provider request stalled (attempt %d): %v — retrying", attempt, err)
	a.Bus.Publish(agent.TopicErrorMessage, agent.ErrorMessage{
		AgentID:   a.ID,
		AgentName: a.Name,
		Message:   msg,
	})
}

func (s *Stall) publishFinished(ctx context.Context) {
	a := agent.FromContext(ctx)
	if a == nil || a.Bus == nil {
		return
	}
	a.Bus.Publish(agent.TopicErrorMessageFinished, agent.ErrorMessageFinished{
		AgentID:   a.ID,
		AgentName: a.Name,
	})
}

func (s *Stall) runStream(ctx context.Context, req *llm.Request, handler llm.StreamHandler, next agentmw.LLMStreamInvoker) (error, bool) {
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var mu sync.Mutex
	lastActivity := time.Now()
	anyDelivered := false
	finished := false
	abandoned := false

	wrapped := func(chunk llm.StreamChunk) error {
		mu.Lock()
		if abandoned {
			mu.Unlock()
			return nil
		}
		lastActivity = time.Now()
		if chunk.Content != "" || chunk.Reasoning != "" || len(chunk.ToolCalls) > 0 {
			anyDelivered = true
		}
		if chunk.IsDone || (chunk.FinishReason != "" && chunk.FinishReason != llm.FinishReasonNull) {
			finished = true
		}
		mu.Unlock()
		return handler(chunk)
	}

	done := make(chan error, 1)
	go func() {
		done <- next(attemptCtx, req, wrapped)
	}()

	ticker := time.NewTicker(stallTick(s.timeout))
	defer ticker.Stop()

	for {
		select {
		case err := <-done:
			return err, false
		case <-ticker.C:
			mu.Lock()
			if finished {
				abandoned = true
				mu.Unlock()
				cancel()
				waitFor(done, stallCancelGrace)
				return nil, false
			}
			if time.Since(lastActivity) < s.timeout {
				mu.Unlock()
				continue
			}
			if anyDelivered {
				abandoned = true
				mu.Unlock()
				cancel()
				waitFor(done, stallCancelGrace)
				return errStallAfterOutput, false
			}
			abandoned = true
			mu.Unlock()
			cancel()
			waitFor(done, stallCancelGrace)
			return errStallTimeout, true
		case <-ctx.Done():
			cancel()
			waitFor(done, stallCancelGrace)
			return ctx.Err(), false
		}
	}
}

func stallTick(timeout time.Duration) time.Duration {
	tick := timeout / 10
	if tick < 100*time.Millisecond {
		tick = 100 * time.Millisecond
	}
	if tick > time.Second {
		tick = time.Second
	}
	return tick
}

func waitFor[T any](done <-chan T, grace time.Duration) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}
