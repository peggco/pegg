package tool

import (
	"sort"
	"sync"

	"github.com/peggco/pegg/internal/llm"
)

type Registry struct {
	mu       sync.RWMutex
	tools    map[string]Tool
	version  uint64
	llmCache []llm.Tool
}

func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

func (r *Registry) Register(t Tool) error {
	if t == nil {
		return ErrNilTool
	}
	name := t.Name()
	if name == "" {
		return ErrEmptyName
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; ok {
		return ErrDuplicate
	}
	r.tools[name] = t
	r.version++
	r.llmCache = nil
	return nil
}

func (r *Registry) Unregister(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; !ok {
		return false
	}
	delete(r.tools, name)
	r.version++
	r.llmCache = nil
	return true
}

func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (r *Registry) LLMTools() []llm.Tool {
	r.mu.RLock()
	if r.llmCache != nil {
		out := cloneLLMTools(r.llmCache)
		r.mu.RUnlock()
		return out
	}
	version := r.version
	list := make([]Tool, 0, len(r.tools))
	dynamic := false
	for _, t := range r.tools {
		list = append(list, t)
		if d, ok := t.(Dynamic); ok && d.IsDynamic() {
			dynamic = true
		}
	}
	r.mu.RUnlock()

	tools := make([]llm.Tool, 0, len(list))
	for _, t := range list {
		tools = append(tools, llm.Tool{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        t.Name(),
				Description: t.Description(),
				Parameters:  t.Parameters(),
			},
		})
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Function.Name < tools[j].Function.Name })

	if dynamic {
		return cloneLLMTools(tools)
	}

	r.mu.Lock()
	if r.version == version {
		r.llmCache = tools
	}
	cached := r.llmCache
	if cached == nil {
		cached = tools
	}
	out := cloneLLMTools(cached)
	r.mu.Unlock()
	return out
}

func cloneLLMTools(tools []llm.Tool) []llm.Tool {
	out := make([]llm.Tool, len(tools))
	for i, t := range tools {
		t.Function.Parameters = cloneParameters(t.Function.Parameters)
		out[i] = t
	}
	return out
}

func cloneParameters(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = cloneParameters(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = cloneParameters(val)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(t))
		for k, val := range t {
			out[k] = val
		}
		return out
	case []string:
		out := make([]string, len(t))
		copy(out, t)
		return out
	default:
		return v
	}
}
