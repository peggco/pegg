package decision

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/logger"
)

type Candidate struct {
	Provider string
	Config   config.LLMConfig
	Model    config.Model
}

type ModelCatalog interface {
	DecisionModels() []Candidate
}

type ModelInfo struct {
	Provider string
	ID       string
	Name     string
	BaseURL  string
}

type Manager struct {
	log     *logger.Logger
	catalog ModelCatalog
}

func NewManager(log *logger.Logger, catalog ModelCatalog) *Manager {
	return &Manager{log: log, catalog: catalog}
}

type resolvedCandidate struct {
	Candidate
	BaseURL string
}

func (m *Manager) resolvedCandidates(provider string, requireKey bool) []resolvedCandidate {
	if m == nil || m.catalog == nil {
		return nil
	}
	raw := m.catalog.DecisionModels()
	out := make([]resolvedCandidate, 0, len(raw))
	for _, c := range raw {
		if provider != "" && c.Provider != provider {
			continue
		}
		if requireKey && c.Config.APIKey == "" {
			continue
		}
		endpoint, ok := resolveEndpoint(c)
		if !ok {
			continue
		}
		out = append(out, resolvedCandidate{Candidate: c, BaseURL: endpoint})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Model.ID < out[j].Model.ID
	})
	return out
}

func (m *Manager) Models() []ModelInfo {
	candidates := m.resolvedCandidates("", true)
	out := make([]ModelInfo, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, ModelInfo{
			Provider: c.Provider,
			ID:       c.Model.ID,
			Name:     c.Model.Name,
			BaseURL:  c.BaseURL,
		})
	}
	return out
}

func (m *Manager) HasProvider(name string) bool {
	if name == "" {
		return false
	}
	return len(m.resolvedCandidates(name, false)) > 0
}

func (m *Manager) DefaultModel(provider string) string {
	candidates := m.resolvedCandidates(provider, false)
	if len(candidates) == 0 {
		return ""
	}
	return defaultCandidate(candidates).Model.ID
}

func (m *Manager) Provider(name string) (Provider, error) {
	if m == nil || m.catalog == nil {
		return nil, errors.New("decision: model catalog unavailable")
	}
	if name == "" {
		return nil, errors.New("decision: empty provider name")
	}
	if len(m.resolvedCandidates(name, false)) == 0 {
		return nil, fmt.Errorf("decision: no decision models for provider %q", name)
	}
	return &client{mgr: m, provider: name}, nil
}

func (m *Manager) Preferred() (Provider, error) {
	if m == nil || m.catalog == nil {
		return nil, errors.New("decision: model catalog unavailable")
	}
	if len(m.resolvedCandidates("", true)) == 0 {
		return nil, errors.New("decision: no decision models with an api key available")
	}
	return &client{mgr: m, requireKey: true}, nil
}

func (m *Manager) resolve(provider string, requireKey bool, wantModel string) (resolvedCandidate, error) {
	candidates := m.resolvedCandidates(provider, requireKey)
	if len(candidates) == 0 {
		if provider != "" {
			return resolvedCandidate{}, fmt.Errorf("decision: no decision models for provider %q", provider)
		}
		return resolvedCandidate{}, errors.New("decision: no decision models available")
	}
	if wantModel == "" {
		return defaultCandidate(candidates), nil
	}
	if c, ok := matchCandidate(candidates, wantModel); ok {
		return c, nil
	}
	return resolvedCandidate{}, fmt.Errorf("decision: model %q not found", wantModel)
}

func defaultCandidate(candidates []resolvedCandidate) resolvedCandidate {
	for _, c := range candidates {
		if c.Model.ID == "typesafe/jev-1.14" {
			return c
		}
	}
	for _, c := range candidates {
		if baseModelID(c.Model.ID) == "jev-1.14" {
			return c
		}
	}
	for _, c := range candidates {
		if strings.Contains(strings.ToLower(c.Model.ID), "jev") {
			return c
		}
	}
	return candidates[0]
}

func matchCandidate(candidates []resolvedCandidate, want string) (resolvedCandidate, bool) {
	for _, c := range candidates {
		if c.Model.ID == want {
			return c, true
		}
	}
	for _, c := range candidates {
		if c.Model.Name == want {
			return c, true
		}
	}
	base := baseModelID(want)
	if base != "" {
		for _, c := range candidates {
			if strings.EqualFold(baseModelID(c.Model.ID), base) {
				return c, true
			}
		}
	}
	return resolvedCandidate{}, false
}

func baseModelID(id string) string {
	if i := strings.LastIndex(id, "/"); i >= 0 {
		return id[i+1:]
	}
	return id
}

func (m *Manager) logf(format string, args ...any) {
	if m != nil && m.log != nil {
		m.log.Fdebug(format, args...)
	}
}

type client struct {
	mgr        *Manager
	provider   string
	requireKey bool
}

func (c *client) Decide(ctx context.Context, req *Request) (*Response, error) {
	if req == nil {
		return nil, errors.New("decision: nil request")
	}
	target, err := c.mgr.resolve(c.provider, c.requireKey, req.Model)
	if err != nil {
		return nil, err
	}
	return c.mgr.decide(ctx, target, req)
}
