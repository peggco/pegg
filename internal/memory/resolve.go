package memory

import (
	"errors"

	"github.com/peggco/pegg/internal/core/config"
	decisionapi "github.com/peggco/pegg/internal/decision"
	"github.com/peggco/pegg/internal/llm"
)

var (
	errNoLLM   = errors.New("memory: no llm manager available")
	errNoModel = errors.New("memory: no model available")
)

func (m *Manager) observerModel() (llm.Provider, llm.Model, error) {
	if m.deps.LLM == nil {
		return nil, llm.Model{}, errNoLLM
	}
	cfg := m.cfg
	if cfg != nil && cfg.Observer != nil && cfg.Observer.Model != "" {
		res := m.deps.LLM.Select(llm.SelectRequest{
			Mode:     llm.SelectModeExact,
			Provider: cfg.Observer.Provider,
			Model:    cfg.Observer.Model,
		})
		if res.Err == nil && res.Model.ID != "" {
			if prov, err := m.deps.LLM.Provider(res.Provider); err == nil {
				return prov, res.Model, nil
			}
		}
	}
	if cfg != nil && cfg.Provider != "" && cfg.Model != "" && !m.legacyDecision(cfg.Provider, cfg.Model) {
		prov, err := m.deps.LLM.Provider(cfg.Provider)
		if err == nil {
			res := m.deps.LLM.Select(llm.SelectRequest{
				Mode:     llm.SelectModeExact,
				Provider: cfg.Provider,
				Model:    cfg.Model,
			})
			if res.Err == nil && res.Model.ID != "" {
				return prov, res.Model, nil
			}
		}
	}
	res := m.deps.LLM.Select(llm.SelectRequest{Mode: llm.SelectModePreferred})
	if res.Err != nil || res.Model.ID == "" {
		return nil, llm.Model{}, errNoModel
	}
	prov, err := m.deps.LLM.Provider(res.Provider)
	if err != nil {
		return nil, llm.Model{}, errNoModel
	}
	return prov, res.Model, nil
}

func (m *Manager) relevanceLLMModel() (llm.Provider, llm.Model, error) {
	if m.deps.LLM == nil {
		return nil, llm.Model{}, errNoLLM
	}
	cfg := m.cfg
	if cfg != nil && cfg.Relevance != nil && cfg.Relevance.Model != "" {
		res := m.deps.LLM.Select(llm.SelectRequest{
			Mode:     llm.SelectModeExact,
			Provider: cfg.Relevance.Provider,
			Model:    cfg.Relevance.Model,
		})
		if res.Err == nil && res.Model.ID != "" {
			if prov, err := m.deps.LLM.Provider(res.Provider); err == nil {
				return prov, res.Model, nil
			}
		}
	}
	return m.observerModel()
}

func (m *Manager) decider() (decisionapi.Provider, string, bool) {
	if m.deps.Decision == nil {
		return nil, "", false
	}
	cfg := m.cfg
	if cfg != nil && cfg.Relevance != nil && cfg.Relevance.Provider != "" {
		prov, err := m.deps.Decision.Provider(cfg.Relevance.Provider)
		if err == nil {
			return prov, cfg.Relevance.Model, true
		}
		prov, err = m.deps.Decision.Preferred()
		if err != nil {
			return nil, "", false
		}
		return prov, "", true
	}
	if cfg != nil && cfg.Provider != "" && m.legacyDecision(cfg.Provider, cfg.Model) {
		prov, err := m.deps.Decision.Provider(cfg.Provider)
		if err != nil {
			return nil, "", false
		}
		return prov, cfg.Model, true
	}
	prov, err := m.deps.Decision.Preferred()
	if err != nil {
		return nil, "", false
	}
	return prov, "", true
}

func (m *Manager) legacyDecision(provider, model string) bool {
	if decisionapi.IsDecisionModel(model, "") {
		return true
	}
	return model == "" && provider != "" && m.deps.Decision != nil && m.deps.Decision.HasProvider(provider)
}

func defaultCfg() *config.MemoryConfig {
	return &config.MemoryConfig{
		Enabled:       true,
		ContextBudget: config.DefaultMemoryBudget,
		MaxResults:    config.DefaultMemoryMaxResults,
	}
}
