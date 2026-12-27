package acp

import (
	"context"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/decision"
	"github.com/peggco/pegg/internal/llm"
)

type modelListParams struct {
	Provider string `json:"provider,omitempty"`
}

type modelListResult struct {
	Models         []modelEntry `json:"models"`
	Preferred      *modelEntry  `json:"preferred,omitempty"`
	DecisionModels []modelEntry `json:"decisionModels,omitempty"`
}

type modelEntry struct {
	Provider         string    `json:"provider"`
	Model            llm.Model `json:"model"`
	ReasoningEfforts []string  `json:"reasoningEfforts,omitempty"`
}

type sessionSetModelParams struct {
	SessionId       SessionId `json:"sessionId"`
	Provider        string    `json:"provider,omitempty"`
	Model           string    `json:"model,omitempty"`
	ModelId         string    `json:"modelId,omitempty"`
	ReasoningEffort string    `json:"reasoningEffort,omitempty"`
	ClearEffort     bool      `json:"clearReasoningEffort,omitempty"`
}

func (s *Server) handleListModels(ctx context.Context, params json.RawMessage) (any, error) {
	var req modelListParams
	if len(params) > 0 {
		_ = json.Unmarshal(params, &req)
	}
	if s.llmMgr == nil {
		return nil, ErrModelUnavailable
	}
	if s.cfg == nil {
		return nil, &RPCError{Code: ErrCodeInternal, Message: "config unavailable"}
	}
	s.llmMgr.WaitUntilReady()

	cfg := s.cfg
	if fresh, err := config.Load(); err == nil {
		cfg = fresh
	}
	s.llmMgr.EnsureProviders(ctx, cfg.Providers)
	s.llmMgr.RefreshEmptyProviders(ctx, cfg.Providers)

	providers := make([]string, 0, len(cfg.Providers))
	seen := make(map[string]bool, len(cfg.Providers))
	for _, p := range cfg.Providers {
		name := p.Provider
		if name == "" {
			name = p.Driver
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		providers = append(providers, name)
	}

	out := make([]modelEntry, 0)
	for _, name := range providers {
		if req.Provider != "" && req.Provider != name {
			continue
		}
		models, err := s.llmMgr.Models(name)
		if err != nil {
			continue
		}
		for _, mdl := range models {
			out = append(out, modelEntry{Provider: name, Model: mdl, ReasoningEfforts: reasoningEffortsOf(mdl)})
		}
	}
	decisionModels := make([]modelEntry, 0)
	for _, info := range decision.NewManager(s.log, s.llmMgr).Models() {
		if req.Provider != "" && info.Provider != req.Provider {
			continue
		}
		decisionModels = append(decisionModels, modelEntry{
			Provider: info.Provider,
			Model:    llm.Model{ID: info.ID, Name: info.Name},
		})
	}
	return modelListResult{Models: out, Preferred: preferredModelEntry(cfg, s.llmMgr, out), DecisionModels: decisionModels}, nil
}

func reasoningEffortsOf(mdl llm.Model) []string {
	if mdl.Config == nil {
		return nil
	}
	return mdl.Config.ReasoningEfforts()
}

func preferredModelEntry(cfg *config.Config, mgr *llm.Manager, out []modelEntry) *modelEntry {
	if cfg == nil || mgr == nil {
		return nil
	}
	find := func(provider, id string) *modelEntry {
		for i := range out {
			if out[i].Provider == provider && out[i].Model.ID == id {
				return &out[i]
			}
		}
		return nil
	}
	try := func(provider, model string) *modelEntry {
		if model == "" {
			return nil
		}
		res := mgr.Select(llm.SelectRequest{Mode: llm.SelectModeExact, Provider: provider, Model: model})
		if res.Err != nil {
			return nil
		}
		if entry := find(res.Provider, res.Model.ID); entry != nil {
			return entry
		}
		return &modelEntry{Provider: res.Provider, Model: res.Model, ReasoningEfforts: reasoningEffortsOf(res.Model)}
	}
	if def, ok := cfg.AgentDefaults["orchestrator"]; ok {
		if entry := try(def.Provider, def.Model); entry != nil {
			return entry
		}
		if entry := try(def.FallbackProvider, def.FallbackModel); entry != nil {
			return entry
		}
	}
	res := mgr.Select(llm.SelectRequest{Mode: llm.SelectModePreferred})
	if res.Err != nil {
		return nil
	}
	if entry := find(res.Provider, res.Model.ID); entry != nil {
		return entry
	}
	return &modelEntry{Provider: res.Provider, Model: res.Model}
}

func (s *Server) handleSessionSetModel(ctx context.Context, params json.RawMessage) (any, error) {
	var req sessionSetModelParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid session/set_model params"}
	}
	model := req.Model
	if model == "" {
		model = req.ModelId
	}
	if model == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "model is required"}
	}
	acpSess, ok := s.getSession(string(req.SessionId))
	if !ok {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "session not found"}
	}
	if acpSess.IsRunning() {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "cannot change model while a prompt is running"}
	}
	prov, mdl, err := s.resolveModel(req.Provider, model)
	if err != nil {
		return nil, err
	}
	if acpSess.Agent != nil {
		acpSess.Agent.SetModelProvider(mdl, prov)
		if req.ClearEffort {
			acpSess.Agent.ReasoningEffort = ""
		} else if req.ReasoningEffort != "" {
			acpSess.Agent.ReasoningEffort = req.ReasoningEffort
		}
	}
	acpSess.Provider = prov.Name()
	acpSess.Model = mdl.ID
	if acpSess.PeggSessionID != "" {
		_ = s.sessions.SetModel(acpSess.PeggSessionID, acpSess.Provider, acpSess.Model)
	}
	s.notifyConfigOptions(acpSess)
	return map[string]string{"provider": acpSess.Provider, "model": acpSess.Model}, nil
}
