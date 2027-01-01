package acp

import (
	"context"
	"errors"
	"strings"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
)

type commandsListResult struct {
	Commands []AvailableCommand `json:"commands"`
}

type commandParams struct {
	Meta      Meta   `json:"_meta,omitempty"`
	SessionId string `json:"sessionId"`
	Name      string `json:"name"`
	Args      string `json:"args"`
}

type commandResult struct {
	Output  string             `json:"output"`
	AgentID string             `json:"agentId"`
	Title   string             `json:"title"`
	Usage   *command.UsageCard `json:"usage,omitempty"`
	Copy    *string            `json:"copy,omitempty"`
}

func (s *Server) handleCommandsList(_ context.Context, _ json.RawMessage) (any, error) {
	return commandsListResult{Commands: availableCommands()}, nil
}

func (s *Server) handleCommand(ctx context.Context, params json.RawMessage) (any, error) {
	var req commandParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid _pegg/command params"}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "command name is required"}
	}
	acpSess, _ := s.getSession(req.SessionId)
	res, err := s.runACPCommand(ctx, acpSess, req.SessionId, name, req.Args)
	if err != nil {
		return nil, err
	}
	return commandResult{
		Output:  res.Output,
		AgentID: res.AgentID,
		Title:   res.Title,
		Usage:   res.Usage,
		Copy:    res.Copy,
	}, nil
}

func (s *Server) runACPCommand(ctx context.Context, acpSess *ACPSession, sessionID, name, args string) (command.Result, error) {
	env := s.commandEnv(acpSess, sessionID)
	res, err := command.Execute(ctx, env, name, args)
	if err != nil {
		return command.Result{}, slashCommandError(err)
	}
	if res.Title != "" {
		target := sessionID
		if acpSess != nil && acpSess.ID != "" {
			target = acpSess.ID
		}
		s.notify(target, SessionUpdate{
			SessionUpdate: "session_info_update",
			Title:         res.Title,
		})
	}
	return res, nil
}

func (s *Server) commandEnv(acpSess *ACPSession, sessionID string) command.Env {
	env := command.Env{
		SessionID: sessionID,
		Sessions:  s.sessions,
		Bus:       s.bus,
	}
	if s.llmMgr != nil {
		env.ResolveModel = func(provider, model string) (llm.Model, error) {
			res := s.llmMgr.SelectNow(llm.SelectRequest{Provider: provider, Model: model, Mode: llm.SelectModeExact})
			return res.Model, res.Err
		}
	}
	if s.cfg != nil {
		env.ProviderConfig = s.cfg.LLMProvider
	}
	if acpSess == nil {
		return env
	}
	if acpSess.PeggSessionID != "" {
		env.SessionID = acpSess.PeggSessionID
	} else {
		env.SessionID = acpSess.ID
	}
	env.Running = acpSess.IsRunning()
	if env.Running {
		env.Agent = acpSess.Agent
	}
	return env
}

func slashCommandError(err error) error {
	switch {
	case errors.Is(err, command.ErrUnknown),
		errors.Is(err, command.ErrNoSession),
		errors.Is(err, command.ErrRunning),
		errors.Is(err, command.ErrNotRunning),
		errors.Is(err, command.ErrUsage):
		return &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	default:
		return &RPCError{Code: ErrCodeInternal, Message: "command failed: " + err.Error()}
	}
}
