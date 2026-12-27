package tool

import (
	"context"
	"sync"

	"github.com/peggco/pegg/internal/llm"
)

type callIDKey struct{}
type runtimeKey struct{}

type Runtime struct {
	CallID string
	emit   OutputFunc

	mu          sync.Mutex
	attachments []llm.Attachment

	outMu sync.Mutex
	out   *OutputSink
}

func WithRuntime(ctx context.Context, callID string, emit OutputFunc) (context.Context, *Runtime) {
	rt := &Runtime{CallID: callID, emit: emit}
	return context.WithValue(ctx, runtimeKey{}, rt), rt
}

func runtimeFrom(ctx context.Context) *Runtime {
	if ctx == nil {
		return nil
	}
	rt, _ := ctx.Value(runtimeKey{}).(*Runtime)
	return rt
}

func (r *Runtime) AddAttachment(att llm.Attachment) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.attachments = append(r.attachments, att)
	r.mu.Unlock()
}

func (r *Runtime) Attachments() []llm.Attachment {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.attachments) == 0 {
		return nil
	}
	out := make([]llm.Attachment, len(r.attachments))
	copy(out, r.attachments)
	return out
}

func (r *Runtime) OutputSink() *OutputSink {
	if r == nil {
		return nil
	}
	r.outMu.Lock()
	defer r.outMu.Unlock()
	if r.out == nil {
		r.out = NewOutputSink(r.emit)
	}
	return r.out
}

func (r *Runtime) Close() {
	if r == nil {
		return
	}
	r.outMu.Lock()
	out := r.out
	r.outMu.Unlock()
	if out != nil {
		out.Close()
	}
}

func WithCallID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, callIDKey{}, id)
}

func CallIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(callIDKey{}).(string); ok && id != "" {
		return id
	}
	if rt := runtimeFrom(ctx); rt != nil {
		return rt.CallID
	}
	return ""
}
