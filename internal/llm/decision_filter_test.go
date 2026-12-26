package llm

import (
	"context"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/cache"
	"github.com/peggco/pegg/internal/core/config"
)

func decodeCachedModels(t *testing.T, c cache.Cache, key string) []Model {
	t.Helper()
	raw, err := c.Get(key)
	if err != nil {
		t.Fatalf("cache %q: %v", key, err)
	}
	var models []Model
	if err := json.Unmarshal(raw, &models); err != nil {
		t.Fatalf("unmarshal cache %q: %v", key, err)
	}
	return models
}

func TestManagerFiltersDecisionModelsFromDiscovery(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	registerMockProvider(t, "decision-discover", []Model{
		{ID: "gpt-4o", Name: "GPT-4o"},
		{ID: "typesafe/jev-1.14", Name: "JEV", Config: &ModelConfig{BaseURL: "https://jev.example/v1"}},
		{ID: "clef-2", Name: "Clef"},
		{ID: "vendor/decision-mini", Name: "Decision Mini"},
	})

	cfg := config.LLMConfig{
		Provider: "decision-discover",
		APIKey:   "sk-test",
		BaseURL:  "https://provider.example/v1",
	}
	mgr.Sync(context.Background(), []config.LLMConfig{cfg})

	models, err := mgr.Models("decision-discover")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "gpt-4o" {
		t.Fatalf("models = %+v, want only gpt-4o", models)
	}

	candidates := mgr.DecisionModels()
	if len(candidates) != 3 {
		t.Fatalf("decision models = %+v, want 3 candidates", candidates)
	}
	wantIDs := []string{"typesafe/jev-1.14", "clef-2", "vendor/decision-mini"}
	for i, wantID := range wantIDs {
		cand := candidates[i]
		if cand.Provider != "decision-discover" {
			t.Fatalf("candidate %d provider = %q, want decision-discover", i, cand.Provider)
		}
		if cand.Model.ID != wantID {
			t.Fatalf("candidate %d model = %q, want %q", i, cand.Model.ID, wantID)
		}
		if cand.Config.Provider != cfg.Provider || cand.Config.APIKey != cfg.APIKey || cand.Config.BaseURL != cfg.BaseURL {
			t.Fatalf("candidate %d config = %+v, want provider config %+v", i, cand.Config, cfg)
		}
	}
	if got := candidates[0].Model.Config; got == nil || got.BaseURL != "https://jev.example/v1" {
		t.Fatalf("jev model config = %+v, want discovered base_url preserved", got)
	}

	cachedLLM := decodeCachedModels(t, c, "decision-discover")
	if len(cachedLLM) != 1 || cachedLLM[0].ID != "gpt-4o" {
		t.Fatalf("cached llm models = %+v, want only gpt-4o", cachedLLM)
	}
	cachedDecision := decodeCachedModels(t, c, "decision:decision-discover")
	if len(cachedDecision) != len(wantIDs) {
		t.Fatalf("cached decision models = %+v, want %d", cachedDecision, len(wantIDs))
	}
	for i, wantID := range wantIDs {
		if cachedDecision[i].ID != wantID {
			t.Fatalf("cached decision model %d = %q, want %q", i, cachedDecision[i].ID, wantID)
		}
	}
}

func TestManagerFiltersDecisionModelsFromCache(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	llmData, err := json.Marshal([]Model{{ID: "cached-llm"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set("decision-cache", llmData); err != nil {
		t.Fatal(err)
	}
	decisionData, err := json.Marshal([]Model{{ID: "typesafe/jev-1.14", Name: "JEV"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set("decision:decision-cache", decisionData); err != nil {
		t.Fatal(err)
	}
	rec := &recordingProvider{name: "decision-cache", models: []Model{{ID: "fresh-1"}}}
	RegisterProvider("decision-cache", func(config.LLMConfig) (Provider, error) {
		return rec, nil
	})

	mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "decision-cache"}})

	if rec.callCount != 0 {
		t.Fatalf("ListModels called %d times, want 0 (cache hit)", rec.callCount)
	}
	models, err := mgr.Models("decision-cache")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "cached-llm" {
		t.Fatalf("models = %+v, want only cached-llm", models)
	}
	candidates := mgr.DecisionModels()
	if len(candidates) != 1 {
		t.Fatalf("decision models = %+v, want 1 candidate", candidates)
	}
	if candidates[0].Provider != "decision-cache" || candidates[0].Model.ID != "typesafe/jev-1.14" {
		t.Fatalf("decision candidate = %+v, want cached jev model", candidates[0])
	}
	if cached := decodeCachedModels(t, c, "decision-cache"); len(cached) != 1 || cached[0].ID != "cached-llm" {
		t.Fatalf("cached llm models = %+v, want only cached-llm", cached)
	}
	if cached := decodeCachedModels(t, c, "decision:decision-cache"); len(cached) != 1 || cached[0].ID != "typesafe/jev-1.14" {
		t.Fatalf("cached decision models = %+v, want only jev", cached)
	}
}

func TestManagerRefetchesWhenCachedModelsAreAllDecision(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	data, err := json.Marshal([]Model{{ID: "typesafe/jev-1.14"}, {ID: "clef-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set("decision-only-cache", data); err != nil {
		t.Fatal(err)
	}
	rec := &recordingProvider{name: "decision-only-cache", models: []Model{{ID: "fresh-llm"}}}
	RegisterProvider("decision-only-cache", func(config.LLMConfig) (Provider, error) {
		return rec, nil
	})

	mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "decision-only-cache"}})

	if rec.callCount != 1 {
		t.Fatalf("ListModels called %d times, want 1 (decision-only cache is a miss)", rec.callCount)
	}
	models, err := mgr.Models("decision-only-cache")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "fresh-llm" {
		t.Fatalf("models = %+v, want fresh-llm", models)
	}
	if candidates := mgr.DecisionModels(); len(candidates) != 0 {
		t.Fatalf("decision models = %+v, want none for fresh-llm", candidates)
	}
	if cached := decodeCachedModels(t, c, "decision:decision-only-cache"); len(cached) != 0 {
		t.Fatalf("cached decision models = %+v, want empty list", cached)
	}
}

func TestManagerFiltersDeclaredDecisionModels(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	RegisterProvider("decision-declared", func(config.LLMConfig) (Provider, error) {
		return &declaredModelsProvider{models: []Model{{ID: "m1", Name: "M1"}}}, nil
	})

	mgr.Sync(context.Background(), []config.LLMConfig{{
		Provider: "decision-declared",
		Models: []config.Model{
			{ID: "m1", Name: "M1"},
			{ID: "typesafe/jev-1.14", Name: "JEV"},
		},
	}})

	models, err := mgr.Models("decision-declared")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "m1" {
		t.Fatalf("models = %+v, want only m1", models)
	}

	candidates := mgr.DecisionModels()
	if len(candidates) != 1 {
		t.Fatalf("decision models = %+v, want 1 candidate", candidates)
	}
	if candidates[0].Provider != "decision-declared" || candidates[0].Model.ID != "typesafe/jev-1.14" || candidates[0].Model.Name != "JEV" {
		t.Fatalf("decision candidate = %+v, want declared jev model", candidates[0])
	}
	if cached := decodeCachedModels(t, c, "decision-declared"); len(cached) != 1 || cached[0].ID != "m1" {
		t.Fatalf("cached llm models = %+v, want only m1", cached)
	}
	if cached := decodeCachedModels(t, c, "decision:decision-declared"); len(cached) != 1 || cached[0].ID != "typesafe/jev-1.14" {
		t.Fatalf("cached decision models = %+v, want only jev", cached)
	}
}

func TestManagerDecisionModelsExposeProviderConfigAndModelMetadata(t *testing.T) {
	mgr, _, _ := newTestManagerWithCache(t)
	registerMockProvider(t, "decision-zeta", []Model{
		{ID: "typesafe/jev-1.14", Name: "JEV", Config: &ModelConfig{BaseURL: "https://jev.example/v1"}},
	})
	registerMockProvider(t, "decision-alpha", []Model{
		{ID: "clef-2", Name: "Clef"},
	})

	mgr.Sync(context.Background(), []config.LLMConfig{
		{Provider: "decision-zeta", APIKey: "zeta-key", BaseURL: "https://zeta.example/v1"},
		{Provider: "decision-alpha", APIKey: "alpha-key", BaseURL: "https://alpha.example/v1"},
	})

	candidates := mgr.DecisionModels()
	if len(candidates) != 2 {
		t.Fatalf("decision models = %+v, want 2 candidates", candidates)
	}

	alpha := candidates[0]
	if alpha.Provider != "decision-alpha" ||
		alpha.Config.Provider != "decision-alpha" ||
		alpha.Config.APIKey != "alpha-key" ||
		alpha.Config.BaseURL != "https://alpha.example/v1" ||
		alpha.Model.ID != "clef-2" ||
		alpha.Model.Name != "Clef" {
		t.Fatalf("alpha candidate = %+v, want alpha provider/config/model metadata", alpha)
	}

	zeta := candidates[1]
	if zeta.Provider != "decision-zeta" ||
		zeta.Config.Provider != "decision-zeta" ||
		zeta.Config.APIKey != "zeta-key" ||
		zeta.Config.BaseURL != "https://zeta.example/v1" ||
		zeta.Model.ID != "typesafe/jev-1.14" ||
		zeta.Model.Name != "JEV" {
		t.Fatalf("zeta candidate = %+v, want zeta provider/config/model metadata", zeta)
	}
	if zeta.Model.Config == nil || zeta.Model.Config.BaseURL != "https://jev.example/v1" {
		t.Fatalf("zeta model config = %+v, want discovered base_url preserved", zeta.Model.Config)
	}
}

func TestManagerCacheHitRequiresBothLLMAndDecisionKeys(t *testing.T) {
	t.Run("missing decision cache triggers fetch", func(t *testing.T) {
		mgr, _, c := newTestManagerWithCache(t)
		llmData, err := json.Marshal([]Model{{ID: "cached-llm"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Set("decision-miss-a", llmData); err != nil {
			t.Fatal(err)
		}
		rec := &recordingProvider{name: "decision-miss-a", models: []Model{
			{ID: "fresh-llm"},
			{ID: "clef-fresh", Name: "Clef"},
		}}
		RegisterProvider("decision-miss-a", func(config.LLMConfig) (Provider, error) {
			return rec, nil
		})

		mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "decision-miss-a"}})

		if rec.callCount != 1 {
			t.Fatalf("ListModels called %d times, want 1 (decision cache miss)", rec.callCount)
		}
		models, err := mgr.Models("decision-miss-a")
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 1 || models[0].ID != "fresh-llm" {
			t.Fatalf("models = %+v, want only fresh-llm", models)
		}
		candidates := mgr.DecisionModels()
		if len(candidates) != 1 || candidates[0].Model.ID != "clef-fresh" {
			t.Fatalf("decision models = %+v, want clef-fresh", candidates)
		}
		if cached := decodeCachedModels(t, c, "decision-miss-a"); len(cached) != 1 || cached[0].ID != "fresh-llm" {
			t.Fatalf("cached llm models = %+v, want only fresh-llm", cached)
		}
		if cached := decodeCachedModels(t, c, "decision:decision-miss-a"); len(cached) != 1 || cached[0].ID != "clef-fresh" {
			t.Fatalf("cached decision models = %+v, want only clef-fresh", cached)
		}
	})

	t.Run("missing llm cache triggers fetch", func(t *testing.T) {
		mgr, _, c := newTestManagerWithCache(t)
		decisionData, err := json.Marshal([]Model{{ID: "clef-cached"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Set("decision:decision-miss-b", decisionData); err != nil {
			t.Fatal(err)
		}
		rec := &recordingProvider{name: "decision-miss-b", models: []Model{{ID: "fresh-llm"}}}
		RegisterProvider("decision-miss-b", func(config.LLMConfig) (Provider, error) {
			return rec, nil
		})

		mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "decision-miss-b"}})

		if rec.callCount != 1 {
			t.Fatalf("ListModels called %d times, want 1 (llm cache miss)", rec.callCount)
		}
		models, err := mgr.Models("decision-miss-b")
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 1 || models[0].ID != "fresh-llm" {
			t.Fatalf("models = %+v, want only fresh-llm", models)
		}
	})
}

func TestManagerCachesEmptyDecisionList(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	rec := &recordingProvider{name: "decision-empty", models: []Model{{ID: "plain-llm"}}}
	RegisterProvider("decision-empty", func(config.LLMConfig) (Provider, error) {
		return rec, nil
	})

	cfg := []config.LLMConfig{{Provider: "decision-empty"}}
	mgr.Sync(context.Background(), cfg)

	if rec.callCount != 1 {
		t.Fatalf("ListModels called %d times, want 1", rec.callCount)
	}
	raw, err := c.Get("decision:decision-empty")
	if err != nil {
		t.Fatalf("empty decision cache missing: %v", err)
	}
	if string(raw) != "[]" {
		t.Fatalf("cached decision payload = %q, want []", string(raw))
	}

	mgr.Sync(context.Background(), cfg)
	if rec.callCount != 1 {
		t.Fatalf("ListModels called %d times after second sync, want 1 (empty decision list is a cache hit)", rec.callCount)
	}
	models, err := mgr.Models("decision-empty")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "plain-llm" {
		t.Fatalf("models = %+v, want plain-llm", models)
	}
}

func TestManagerProviderRemovedDeletesDecisionCache(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	registerMockProvider(t, "decision-rm", []Model{
		{ID: "m1"},
		{ID: "typesafe/jev-1.14", Name: "JEV"},
	})
	mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "decision-rm"}})

	if _, err := c.Get("decision-rm"); err != nil {
		t.Fatalf("llm cache missing: %v", err)
	}
	if _, err := c.Get("decision:decision-rm"); err != nil {
		t.Fatalf("decision cache missing: %v", err)
	}

	mgr.handleProviderRemoved("decision-rm")

	if _, err := c.Get("decision-rm"); err != cache.ErrNotFound {
		t.Fatalf("llm cache not cleared: %v", err)
	}
	if _, err := c.Get("decision:decision-rm"); err != cache.ErrNotFound {
		t.Fatalf("decision cache not cleared: %v", err)
	}
}
