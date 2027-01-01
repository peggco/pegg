package command

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

type Command struct {
	Name            string
	Description     string
	Usage           string
	Source          string
	RequiresSession bool
	AllowIdle       bool
	AllowRunning    bool
	Run             func(ctx context.Context, env Env, args string) (Result, error)
}

type State struct {
	HasSession bool
	Running    bool
}

type Env struct {
	SessionID      string
	Running        bool
	Agent          *agent.Agent
	Sessions       *session.Manager
	Bus            event.Bus
	ResolveModel   func(provider, model string) (llm.Model, error)
	ProviderConfig func(provider string) (config.LLMConfig, bool)
}

type Result struct {
	Output  string
	AgentID string
	Title   string
	Usage   *UsageCard
	Copy    *string
}

var (
	ErrUnknown    = errors.New("command: unknown command")
	ErrDuplicate  = errors.New("command: already registered")
	ErrInvalid    = errors.New("command: invalid command")
	ErrNoSession  = errors.New("no active session")
	ErrRunning    = errors.New("this command is not available while the agent is running")
	ErrNotRunning = errors.New("this command is only available while the agent is running")
	ErrUsage      = errors.New("invalid command usage")
)

var nameRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

const maxNameLen = 64

func validateName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty name", ErrInvalid)
	}
	if len(name) > maxNameLen || !nameRe.MatchString(name) {
		return fmt.Errorf("%w: name %q must be 1-%d lowercase alphanumeric characters or hyphens", ErrInvalid, name, maxNameLen)
	}
	return nil
}

type Registry struct {
	mu       sync.RWMutex
	commands map[string]Command
}

func NewRegistry() *Registry {
	return &Registry{commands: make(map[string]Command)}
}

func (r *Registry) Register(c Command) error {
	if err := validateName(c.Name); err != nil {
		return err
	}
	if c.Run == nil {
		return fmt.Errorf("%w: %q has no handler", ErrInvalid, c.Name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.commands[c.Name]; ok {
		return fmt.Errorf("%w: %q", ErrDuplicate, c.Name)
	}
	r.commands[c.Name] = c
	return nil
}

func (r *Registry) Get(name string) (Command, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.commands[name]
	return c, ok
}

func (r *Registry) List() []Command {
	r.mu.RLock()
	out := make([]Command, 0, len(r.commands))
	for _, c := range r.commands {
		out = append(out, c)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		bi := out[i].Source == "builtin"
		bj := out[j].Source == "builtin"
		if bi != bj {
			return bi
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (r *Registry) Execute(ctx context.Context, env Env, name, args string) (Result, error) {
	c, ok := r.Get(name)
	if !ok {
		return Result{}, fmt.Errorf("%w: %q", ErrUnknown, name)
	}
	state := State{
		HasSession: env.SessionID != "",
		Running:    env.Running,
	}
	if err := Check(c, state); err != nil {
		return Result{}, err
	}
	return c.Run(ctx, env, strings.TrimSpace(args))
}

func (r *Registry) Parse(input string) (name string, args string, ok bool) {
	s := strings.TrimSpace(input)
	if len(s) < 2 || s[0] != '/' {
		return "", "", false
	}
	body := s[1:]
	if idx := strings.IndexFunc(body, unicode.IsSpace); idx >= 0 {
		name = body[:idx]
		args = strings.TrimSpace(body[idx:])
	} else {
		name = body
	}
	if name == "" {
		return "", "", false
	}
	if _, found := r.Get(name); !found {
		return "", "", false
	}
	return name, args, true
}

func Check(c Command, state State) error {
	if c.RequiresSession && !state.HasSession {
		return ErrNoSession
	}
	if state.Running && !c.AllowRunning {
		return ErrRunning
	}
	if !state.Running && !c.AllowIdle {
		return ErrNotRunning
	}
	return nil
}

var defaultRegistry = NewRegistry()

func Register(c Command) error { return defaultRegistry.Register(c) }

func Get(name string) (Command, bool) { return defaultRegistry.Get(name) }

func List() []Command { return defaultRegistry.List() }

func Parse(input string) (string, string, bool) { return defaultRegistry.Parse(input) }

func Execute(ctx context.Context, env Env, name, args string) (Result, error) {
	return defaultRegistry.Execute(ctx, env, name, args)
}

func Reset() {
	defaultRegistry.mu.Lock()
	defaultRegistry.commands = make(map[string]Command)
	defaultRegistry.mu.Unlock()
}
