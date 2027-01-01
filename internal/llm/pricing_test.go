package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
)

func TestLookupModelConfig(t *testing.T) {
	prices := map[string]ModelConfig{
		"openai/gpt-4o":      {MaxInputTokens: 128000, Family: "gpt"},
		"gpt-4o-mini":        {Family: "gpt"},
		"groq/llama-3.3-70b": {Family: "llama"},
	}

	t.Run("provider/model exact", func(t *testing.T) {
		cfg, err := lookupModelConfig(prices, "openai", "gpt-4o")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.MaxInputTokens != 128000 {
			t.Fatalf("cfg = %+v", cfg)
		}
	})

	t.Run("model exact", func(t *testing.T) {
		cfg, err := lookupModelConfig(prices, "openai", "gpt-4o-mini")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Family != "gpt" {
			t.Fatalf("cfg = %+v", cfg)
		}
	})

	t.Run("contains fallback", func(t *testing.T) {
		cfg, err := lookupModelConfig(prices, "openai", "llama-3.3-70b")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Family != "llama" {
			t.Fatalf("cfg = %+v", cfg)
		}
	})

	t.Run("not found", func(t *testing.T) {
		if _, err := lookupModelConfig(prices, "openai", "nope-model"); !errors.Is(err, ErrModelConfigNotFound) {
			t.Fatalf("want ErrModelConfigNotFound, got %v", err)
		}
	})
}

func TestFetchPricesFrom(t *testing.T) {
	body := `{
		"gpt-4o": {
			"id": "gpt-4o",
			"name": "GPT-4o",
			"description": "Omni GPT",
			"family": "gpt",
			"reasoning": false,
			"tool_call": true,
			"structured_output": true,
			"temperature": true,
			"open_weights": false,
			"limit": {"context": 128000, "input": 128000, "output": 16384},
			"cost": {"input": 2.5, "output": 10, "cache_read": 1.25, "cache_write": 3.75}
		},
		"o1": {
			"id": "o1",
			"name": "o1",
			"description": "Reasoning model",
			"family": "o-series",
			"reasoning": true,
			"reasoning_options": [{"type": "effort", "values": ["low", "medium", "high"]}],
			"tool_call": true,
			"temperature": false,
			"open_weights": false,
			"limit": {"context": 200000, "output": 100000},
			"cost": {"input": 15, "output": 60, "cache_read": 7.5}
		}
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	prices, err := fetchPricesFrom(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != 2 {
		t.Fatalf("prices = %+v, want 2 flat model entries", prices)
	}
	cfg, ok := prices["gpt-4o"]
	if !ok || cfg.MaxInputTokens != 128000 {
		t.Fatalf("gpt-4o cfg = %+v", cfg)
	}
	if cfg.InputCostPerToken != 2.5/1_000_000 {
		t.Fatalf("gpt-4o input cost = %v, want %v", cfg.InputCostPerToken, 2.5/1_000_000)
	}
	if cfg.CacheWriteCostPerToken != 3.75/1_000_000 {
		t.Fatalf("gpt-4o cache write cost = %v, want %v", cfg.CacheWriteCostPerToken, 3.75/1_000_000)
	}
	o1, ok := prices["o1"]
	if !ok {
		t.Fatal("o1 missing")
	}
	if !o1.SupportsReasoning {
		t.Fatal("o1 should support reasoning")
	}
	if !reflect.DeepEqual(o1.ReasoningOptions, []ReasoningOption{{Type: "effort", Values: []string{"low", "medium", "high"}}}) {
		t.Fatalf("o1 reasoning_options = %v", o1.ReasoningOptions)
	}

	if _, err := fetchPricesFrom(context.Background(), "http://127.0.0.1:1/nope"); err == nil {
		t.Fatal("want error for unreachable url")
	}
}

func TestFetchPricesHonorsEnvOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/custom-models.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"m1":{"id":"m1","limit":{"context":42}}}`))
	}))
	defer srv.Close()

	t.Setenv("PEGG_MODELS_DATA_URL", srv.URL+"/custom-models.json")
	prices, err := FetchPrices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if prices["m1"].MaxTokens != 42 {
		t.Fatalf("m1 = %+v, want max tokens 42", prices["m1"])
	}
}

func TestFetchPricesFromBadJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"openai": {`))
	}))
	defer srv.Close()

	if _, err := fetchPricesFrom(context.Background(), srv.URL); err == nil {
		t.Fatal("want error for malformed json")
	}
}

func TestFlatCatalogEnrichesAcrossProviders(t *testing.T) {
	mgr, _, store := newTestManagerWithCache(t)
	prices := map[string]ModelConfig{
		"gpt-4o": {MaxInputTokens: 128000, MaxOutputTokens: 16384, Family: "gpt", InputCostPerToken: 2.5 / 1_000_000},
	}
	data, err := json.Marshal(prices)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(PricesCacheKey, data); err != nil {
		t.Fatal(err)
	}
	RegisterProvider("flat-prov-a", func(config.LLMConfig) (Provider, error) {
		return &declaredModelsProvider{models: []Model{{ID: "gpt-4o"}}}, nil
	})
	RegisterProvider("flat-prov-b", func(config.LLMConfig) (Provider, error) {
		return &declaredModelsProvider{models: []Model{{ID: "gpt-4o"}}}, nil
	})
	mgr.Sync(context.Background(), []config.LLMConfig{
		{Provider: "flat-prov-a"},
		{Provider: "flat-prov-b"},
	})
	for _, name := range []string{"flat-prov-a", "flat-prov-b"} {
		models, err := mgr.Models(name)
		if err != nil {
			t.Fatalf("%s models: %v", name, err)
		}
		if len(models) != 1 || models[0].Config == nil || models[0].Config.MaxInputTokens != 128000 {
			t.Fatalf("%s models = %+v, want flat catalog metadata", name, models)
		}
		if models[0].Config.InputCostPerToken != 2.5/1_000_000 {
			t.Fatalf("%s cost = %v", name, models[0].Config.InputCostPerToken)
		}
	}
	cfg, err := mgr.ModelConfigFor("any-provider", "gpt-4o")
	if err != nil {
		t.Fatalf("ModelConfigFor: %v", err)
	}
	if cfg.MaxInputTokens != 128000 {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestDeclaredModelUsesAndOverridesFlatCatalog(t *testing.T) {
	mgr, _, store := newTestManagerWithCache(t)
	prices := map[string]ModelConfig{
		"gpt-4o": {MaxInputTokens: 128000, MaxOutputTokens: 16384, Family: "gpt", InputCostPerToken: 2.5 / 1_000_000},
	}
	data, _ := json.Marshal(prices)
	if err := store.Set(PricesCacheKey, data); err != nil {
		t.Fatal(err)
	}
	RegisterProvider("flat-declared", func(config.LLMConfig) (Provider, error) {
		return &declaredModelsProvider{err: errors.New("no models endpoint")}, nil
	})
	mgr.Sync(context.Background(), []config.LLMConfig{{
		Provider: "flat-declared",
		Models: []config.Model{
			{ID: "gpt-4o", Name: "Custom GPT-4o"},
			{ID: "gpt-4o-mini", Name: "Mini", Config: &config.ModelConfig{MaxInputTokens: 4096}},
		},
	}})
	models, err := mgr.Models("flat-declared")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v, want 2", models)
	}
	if models[0].Name != "Custom GPT-4o" || models[0].Config == nil || models[0].Config.MaxInputTokens != 128000 {
		t.Fatalf("declared model without config should keep flat catalog metadata: %+v", models[0])
	}
	if models[1].Config == nil || models[1].Config.MaxInputTokens != 4096 {
		t.Fatalf("declared model config should override catalog metadata: %+v", models[1])
	}
}

func TestManagerPricesCachedAndLookup(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	prices := map[string]ModelConfig{
		"openai/gpt-4o":                {MaxInputTokens: 128000, Family: "gpt"},
		"groq/llama-3.3-70b-versatile": {Family: "llama"},
	}
	data, err := json.Marshal(prices)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set(PricesCacheKey, data); err != nil {
		t.Fatal(err)
	}

	cfg, err := mgr.ModelConfigFor("openai", "gpt-4o")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxInputTokens != 128000 {
		t.Fatalf("cfg = %+v", cfg)
	}
	if _, err := mgr.ModelConfigFor("openai", "nope"); !errors.Is(err, ErrModelConfigNotFound) {
		t.Fatalf("want ErrModelConfigNotFound, got %v", err)
	}
}

func TestManagerEnrichesModelsWithConfig(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	prices := map[string]ModelConfig{
		"openai/gpt-4o": {MaxInputTokens: 128000, Family: "gpt"},
		"openai/o1":     {SupportsReasoning: true, Family: "o-series"},
	}
	data, _ := json.Marshal(prices)
	if err := c.Set(PricesCacheKey, data); err != nil {
		t.Fatal(err)
	}

	registerMockProvider(t, "enrich-prov", []Model{{ID: "gpt-4o"}, {ID: "o1"}, {ID: "unknown-model"}})
	mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "enrich-prov"}})

	models, err := mgr.Models("enrich-prov")
	if err != nil {
		t.Fatal(err)
	}
	if models[0].Config == nil || models[0].Config.MaxInputTokens != 128000 {
		t.Fatalf("models[0] = %+v", models[0])
	}
	if models[1].Config == nil || !models[1].Config.SupportsReasoning {
		t.Fatalf("models[1] = %+v", models[1])
	}
	if models[2].Config != nil {
		t.Fatalf("models[2] = %+v, want no config", models[2])
	}

	reloaded, ok := mgr.loadCachedModels("enrich-prov")
	if !ok || len(reloaded) != 3 || reloaded[0].Config == nil {
		t.Fatalf("reloaded = %+v", reloaded)
	}
}

func TestFetchPricesUsesEmbeddedModelsWithoutNetwork(t *testing.T) {
	prev := embeddedModels
	embeddedModels = func() []byte {
		return []byte(`{"embedded-model":{"id":"embedded-model","limit":{"context":4096,"input":2048},"cost":{"input":3}}}`)
	}
	defer func() { embeddedModels = prev }()

	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"network-model":{"id":"network-model","limit":{"context":1}}}`))
	}))
	defer srv.Close()
	t.Setenv("PEGG_MODELS_DATA_URL", srv.URL+"/models-v2.json")

	prices, err := FetchPrices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 {
		t.Fatalf("embedded prices must not perform HTTP requests, got %d", hits.Load())
	}
	if len(prices) != 1 || prices["embedded-model"].MaxInputTokens != 2048 {
		t.Fatalf("prices = %+v", prices)
	}
}

func TestEnsurePricesCachedUsesEmbeddedModels(t *testing.T) {
	prev := embeddedModels
	embeddedModels = func() []byte {
		return []byte(`{"embedded-model":{"id":"embedded-model","limit":{"context":4096,"input":2048},"cost":{"input":3}}}`)
	}
	defer func() { embeddedModels = prev }()

	mgr, _, store := newTestManagerWithCache(t)
	if err := store.Set(PricesCacheKey, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := mgr.EnsurePricesCached(context.Background()); err != nil {
		t.Fatalf("EnsurePricesCached: %v", err)
	}
	cfg, err := mgr.ModelConfigFor("any", "embedded-model")
	if err != nil {
		t.Fatalf("ModelConfigFor: %v", err)
	}
	if cfg.MaxInputTokens != 2048 || cfg.InputCostPerToken != 3.0/1_000_000 {
		t.Fatalf("cfg = %+v", cfg)
	}
}
