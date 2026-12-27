package middleware

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/peggco/pegg/internal/llm"
)

type Chain struct {
	mu    sync.Mutex
	state atomic.Pointer[[]Middleware]
}

func NewChain(mws ...Middleware) *Chain {
	c := &Chain{}
	list := make([]Middleware, 0, len(mws))
	for _, m := range mws {
		if m != nil {
			list = append(list, m)
		}
	}
	c.state.Store(&list)
	return c
}

func (c *Chain) Append(mws ...Middleware) {
	if len(mws) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.list()
	next := make([]Middleware, len(current), len(current)+len(mws))
	copy(next, current)
	for _, m := range mws {
		if m != nil {
			next = append(next, m)
		}
	}
	c.state.Store(&next)
}

func (c *Chain) list() []Middleware {
	state := c.state.Load()
	if state == nil {
		return nil
	}
	return *state
}

func (c *Chain) Clone() *Chain {
	cloned := &Chain{}
	list := append([]Middleware(nil), c.list()...)
	cloned.state.Store(&list)
	return cloned
}

func (c *Chain) BeforeRun(ctx context.Context, agentName, input string) error {
	for _, m := range c.list() {
		if err := m.BeforeRun(ctx, agentName, input); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chain) AfterRun(ctx context.Context, agentName string, result *Result, runErr error) error {
	for _, m := range c.list() {
		if err := m.AfterRun(ctx, agentName, result, runErr); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chain) BeforeLLM(ctx context.Context, req *llm.Request) error {
	for _, m := range c.list() {
		if err := m.BeforeLLM(ctx, req); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chain) AfterLLM(ctx context.Context, req *llm.Request, resp *llm.Response) error {
	for _, m := range c.list() {
		if err := m.AfterLLM(ctx, req, resp); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chain) BeforeTool(ctx context.Context, call llm.ToolCall) error {
	for _, m := range c.list() {
		if err := m.BeforeTool(ctx, call); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chain) AfterTool(ctx context.Context, call llm.ToolCall, output string, toolErr error) error {
	for _, m := range c.list() {
		if err := m.AfterTool(ctx, call, output, toolErr); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chain) InvokeLLM(ctx context.Context, req *llm.Request, next LLMInvoker) (*llm.Response, error) {
	mws := c.list()
	invoke := next
	for i := len(mws) - 1; i >= 0; i-- {
		w, ok := mws[i].(InvokeLLM)
		if !ok {
			continue
		}
		w, prev := w, invoke
		invoke = func(ctx context.Context, req *llm.Request) (*llm.Response, error) {
			return w.InvokeLLM(ctx, req, prev)
		}
	}
	return invoke(ctx, req)
}

func (c *Chain) InvokeLLMStream(ctx context.Context, req *llm.Request, handler llm.StreamHandler, next LLMStreamInvoker) error {
	mws := c.list()
	invoke := next
	for i := len(mws) - 1; i >= 0; i-- {
		w, ok := mws[i].(InvokeLLMStream)
		if !ok {
			continue
		}
		w, prev := w, invoke
		invoke = func(ctx context.Context, req *llm.Request, h llm.StreamHandler) error {
			return w.InvokeLLMStream(ctx, req, h, prev)
		}
	}
	return invoke(ctx, req, handler)
}

func (c *Chain) InvokeTool(ctx context.Context, call llm.ToolCall, next ToolInvoker) (string, error) {
	mws := c.list()
	invoke := next
	for i := len(mws) - 1; i >= 0; i-- {
		w, ok := mws[i].(InvokeTool)
		if !ok {
			continue
		}
		w, prev := w, invoke
		invoke = func(ctx context.Context, call llm.ToolCall) (string, error) {
			return w.InvokeTool(ctx, call, prev)
		}
	}
	return invoke(ctx, call)
}

func (c *Chain) OnError(ctx context.Context, runErr error) error {
	var last error
	for _, m := range c.list() {
		if err := m.OnError(ctx, runErr); err != nil {
			last = err
		}
	}
	return last
}
