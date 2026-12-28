package btw

import (
	"context"
	"fmt"
	"strings"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

const Name = "btw"

var disabledTools = []string{
	"write",
	"edit",
	"bash",
	"task",
	"taskstatus",
	"todowrite",
	"enterplanmode",
	"exitplanmode",
	"askuserquestion",
	"sendfile",
}

type Options struct {
	Parent          *agent.Agent
	ParentSessionID string
	Sessions        *session.Manager
	Question        string
	Bus             event.Bus
}

func Start(ctx context.Context, opts Options) (string, error) {
	if opts.Parent == nil {
		return "", fmt.Errorf("btw: no parent agent")
	}
	if opts.Parent.Provider == nil {
		return "", fmt.Errorf("btw: parent agent has no provider configured")
	}
	question := strings.TrimSpace(opts.Question)
	if question == "" {
		return "", fmt.Errorf("btw: empty question")
	}
	if strings.TrimSpace(opts.ParentSessionID) == "" {
		return "", fmt.Errorf("btw: no active session")
	}
	if opts.Sessions == nil {
		return "", fmt.Errorf("btw: session manager unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	side := opts.Parent.Clone(Name)
	side.ParentAgentID = opts.Parent.ID
	side.Name = Name
	side.DisplayName = Name
	side.DisableTools(disabledTools...)
	if opts.Bus != nil {
		side.Bus = opts.Bus
	}

	history, err := parentHistory(opts.Parent, opts.Sessions, opts.ParentSessionID)
	if err != nil {
		return "", err
	}

	go func() {
		_, _ = side.ResumeStream(ctx, question, history, func(agent.StreamEvent) error { return nil })
	}()

	return side.ID, nil
}

func parentHistory(parent *agent.Agent, sessions *session.Manager, sessionID string) ([]llm.Message, error) {
	msgs, err := sessions.Messages(sessionID)
	if err != nil {
		return nil, fmt.Errorf("btw: read parent history: %w", err)
	}
	var history []llm.Message
	if parent != nil && parent.SystemPrompt != "" {
		history = append(history, llm.SystemMessage(parent.SystemPrompt))
	}
	if len(msgs) > 0 {
		history = append(history, session.MessagesToLLM(msgs)...)
	}
	return history, nil
}
