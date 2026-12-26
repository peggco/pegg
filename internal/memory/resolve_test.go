package memory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	decisionapi "github.com/peggco/pegg/internal/decision"
	"github.com/peggco/pegg/internal/llm"
)

type resolveLLMProvider struct {
	name   string
	models []llm.Model
}

func (p *resolveLLMProvider) Name() string { return p.name }

func (p *resolveLLMProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{}, nil
}

func (p *resolveLLMProvider) ChatStream(context.Context, *llm.Request, llm.StreamHandler) error {
	return nil
}

func (p *resolveLLMProvider) ListModels(context.Context) ([]llm.Model, error) {
	return p.models, nil
}

func newResolveLLM(t *testing.T, providers map[string][]string) *llm.Manager {
	t.Helper()
	bus := event.New()
	mgr := llm.NewManager(bus, testLogger(), testCache(t))
	if err := mgr.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	var cfgs []config.LLMConfig
	for name, ids := range providers {
		models := make([]llm.Model, 0, len(ids))
		for _, id := range ids {
			models = append(models, llm.Model{ID: id})
		}
		llm.RegisterProvider(name, func(cfg config.LLMConfig) (llm.Provider, error) {
			return &resolveLLMProvider{name: cfg.Provider, models: models}, nil
		})
		cfgs = append(cfgs, config.LLMConfig{Provider: name})
	}
	mgr.Sync(context.Background(), cfgs)
	return mgr
}

type testDecisionCatalog struct {
	candidates []decisionapi.Candidate
}

func (c testDecisionCatalog) DecisionModels() []decisionapi.Candidate {
	return c.candidates
}

type decisionRecorder struct {
	mu   sync.Mutex
	reqs []decisionapi.Request
}

func (r *decisionRecorder) add(req decisionapi.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
}

func (r *decisionRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reqs)
}

func newDecisionHTTPServer(t *testing.T, provider string, respond func(*decisionapi.Request) map[string]decisionapi.Answer) (*httptest.Server, *decisionRecorder) {
	t.Helper()
	rec := &decisionRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req decisionapi.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rec.add(req)
		answers := map[string]decisionapi.Answer{}
		if respond != nil {
			if got := respond(&req); got != nil {
				answers = got
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(decisionapi.Response{
			Model:    req.Model,
			Provider: provider,
			Answers:  answers,
		})
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func decisionCandidate(provider, modelID, baseURL string) decisionapi.Candidate {
	return decisionapi.Candidate{
		Provider: provider,
		Config:   config.LLMConfig{Provider: provider, APIKey: "k"},
		Model: config.Model{
			ID:     modelID,
			Config: &config.ModelConfig{BaseURL: baseURL},
		},
	}
}

func newResolveDecision(t *testing.T, loaded []string) (*decisionapi.Manager, map[string]*decisionRecorder) {
	t.Helper()
	recs := make(map[string]*decisionRecorder, len(loaded))
	candidates := make([]decisionapi.Candidate, 0, len(loaded)*3)
	for _, name := range loaded {
		srv, rec := newDecisionHTTPServer(t, name, nil)
		recs[name] = rec
		for _, id := range []string{"judge", "legacy", "typesafe/jev-1.14"} {
			candidates = append(candidates, decisionCandidate(name, id, srv.URL))
		}
	}
	return decisionapi.NewManager(testLogger(), testDecisionCatalog{candidates: candidates}), recs
}

func assertDecisionProvider(t *testing.T, recs map[string]*decisionRecorder, prov decisionapi.Provider, model, wantProvider string) {
	t.Helper()
	if _, ok := recs[wantProvider]; !ok {
		t.Fatalf("no recorder for provider %q", wantProvider)
	}
	if _, err := prov.Decide(context.Background(), &decisionapi.Request{Model: model}); err != nil {
		t.Fatalf("decision call: %v", err)
	}
	for name, rec := range recs {
		got := rec.count()
		if name == wantProvider {
			if got != 1 {
				t.Fatalf("provider %s received %d decision requests, want 1", name, got)
			}
		} else if got != 0 {
			t.Fatalf("provider %s received %d decision requests, want 0", name, got)
		}
	}
}

func TestObserverModelPrefersConfiguredObserver(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	llmMgr := newResolveLLM(t, map[string][]string{"mem-res-a": {"m1", "m2"}})
	cfg := defaultCfg()
	cfg.Observer = &config.ModelRef{Provider: "mem-res-a", Model: "m2"}
	m := newManager(Deps{Config: cfg, LLM: llmMgr}, t.TempDir())

	prov, model, err := m.observerModel()
	if err != nil {
		t.Fatal(err)
	}
	if prov.Name() != "mem-res-a" || model.ID != "m2" {
		t.Fatalf("observer = %s/%s, want mem-res-a/m2", prov.Name(), model.ID)
	}
}

func TestObserverModelInfersProviderFromModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	llmMgr := newResolveLLM(t, map[string][]string{
		"mem-res-b": {"b1"},
		"mem-res-c": {"c1", "c2"},
	})
	cfg := defaultCfg()
	cfg.Observer = &config.ModelRef{Model: "c2"}
	m := newManager(Deps{Config: cfg, LLM: llmMgr}, t.TempDir())

	prov, model, err := m.observerModel()
	if err != nil {
		t.Fatal(err)
	}
	if prov.Name() != "mem-res-c" || model.ID != "c2" {
		t.Fatalf("observer = %s/%s, want mem-res-c/c2", prov.Name(), model.ID)
	}
}

func TestObserverModelLegacyFallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	llmMgr := newResolveLLM(t, map[string][]string{"mem-res-d": {"d1"}})
	cfg := defaultCfg()
	cfg.Provider = "mem-res-d"
	cfg.Model = "d1"
	m := newManager(Deps{Config: cfg, LLM: llmMgr}, t.TempDir())

	prov, model, err := m.observerModel()
	if err != nil {
		t.Fatal(err)
	}
	if prov.Name() != "mem-res-d" || model.ID != "d1" {
		t.Fatalf("observer = %s/%s, want mem-res-d/d1", prov.Name(), model.ID)
	}
}

func TestDeciderPrefersConfiguredRelevance(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	decMgr, recs := newResolveDecision(t, []string{"mem-res-dec-a", "mem-res-dec-b"})
	cfg := defaultCfg()
	cfg.Relevance = &config.ModelRef{Provider: "mem-res-dec-b", Model: "judge"}
	m := newManager(Deps{Config: cfg, Decision: decMgr}, t.TempDir())

	prov, model, ok := m.decider()
	if !ok {
		t.Fatal("decider unavailable")
	}
	if model != "judge" {
		t.Fatalf("decider model = %q, want judge", model)
	}
	assertDecisionProvider(t, recs, prov, model, "mem-res-dec-b")
}

func TestDeciderLegacyFallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	decMgr, recs := newResolveDecision(t, []string{"mem-res-dec-c"})
	cfg := defaultCfg()
	cfg.Provider = "mem-res-dec-c"
	cfg.Model = "typesafe/jev-1.14"
	m := newManager(Deps{Config: cfg, Decision: decMgr}, t.TempDir())

	prov, model, ok := m.decider()
	if !ok {
		t.Fatal("decider unavailable")
	}
	if model != "typesafe/jev-1.14" {
		t.Fatalf("decider model = %q, want typesafe/jev-1.14", model)
	}
	assertDecisionProvider(t, recs, prov, model, "mem-res-dec-c")
}

func TestDeciderUnavailableRelevanceFallsBackToPreferred(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	decMgr, recs := newResolveDecision(t, []string{"mem-res-dec-d"})
	cfg := defaultCfg()
	cfg.Relevance = &config.ModelRef{Provider: "mem-res-dec-missing", Model: "judge"}
	m := newManager(Deps{Config: cfg, Decision: decMgr}, t.TempDir())

	prov, model, ok := m.decider()
	if !ok {
		t.Fatal("decider unavailable")
	}
	if model != "" {
		t.Fatalf("decider model = %q, want empty", model)
	}
	assertDecisionProvider(t, recs, prov, model, "mem-res-dec-d")
}

func TestResolveObserverAndRelevanceTogether(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	llmMgr := newResolveLLM(t, map[string][]string{"mem-res-e": {"e1", "e2"}})
	decMgr, recs := newResolveDecision(t, []string{"mem-res-dec-e"})
	cfg := defaultCfg()
	cfg.Provider = "mem-res-legacy"
	cfg.Model = "legacy-model"
	cfg.Observer = &config.ModelRef{Provider: "mem-res-e", Model: "e2"}
	cfg.Relevance = &config.ModelRef{Provider: "mem-res-dec-e", Model: "judge"}
	m := newManager(Deps{Config: cfg, LLM: llmMgr, Decision: decMgr}, t.TempDir())

	prov, model, err := m.observerModel()
	if err != nil {
		t.Fatal(err)
	}
	if prov.Name() != "mem-res-e" || model.ID != "e2" {
		t.Fatalf("observer = %s/%s, want mem-res-e/e2", prov.Name(), model.ID)
	}

	dprov, dmodel, ok := m.decider()
	if !ok {
		t.Fatal("decider unavailable")
	}
	if dmodel != "judge" {
		t.Fatalf("decider model = %q, want judge", dmodel)
	}
	assertDecisionProvider(t, recs, dprov, dmodel, "mem-res-dec-e")
}
