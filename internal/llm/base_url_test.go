package llm

import (
	"context"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
)

func TestEnrichWithConfigPreservesDiscoveredBaseURL(t *testing.T) {
	mgr, _, store := newTestManagerWithCache(t)
	prices := map[string]ModelConfig{
		"base-enrich/m1": {BaseURL: "https://prices.example/v1", MaxInputTokens: 4096},
		"base-enrich/m2": {BaseURL: "https://price-fallback.example/v1", MaxInputTokens: 8192},
	}
	data, err := json.Marshal(prices)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(PricesCacheKey, data); err != nil {
		t.Fatal(err)
	}

	models := mgr.enrichWithConfig("base-enrich", []Model{
		{ID: "m1", Config: &ModelConfig{BaseURL: "https://discovered.example/v1"}},
		{ID: "m2"},
	})

	if models[0].Config == nil {
		t.Fatal("m1 config is nil")
	}
	if models[0].Config.BaseURL != "https://discovered.example/v1" {
		t.Fatalf("m1 base_url = %q, want discovered base_url preserved", models[0].Config.BaseURL)
	}
	if models[0].Config.MaxInputTokens != 4096 {
		t.Fatalf("m1 max_input_tokens = %d, want 4096 from prices", models[0].Config.MaxInputTokens)
	}
	if models[1].Config == nil {
		t.Fatal("m2 config is nil")
	}
	if models[1].Config.BaseURL != "https://price-fallback.example/v1" {
		t.Fatalf("m2 base_url = %q, want base_url from prices when none was discovered", models[1].Config.BaseURL)
	}
}

func TestMergeDeclaredModelsPreservesDiscoveredBaseURL(t *testing.T) {
	mgr, _, _ := newTestManagerWithCache(t)

	discovered := []Model{
		{ID: "m1", Name: "M1", Config: &ModelConfig{BaseURL: "https://discovered.example/v1", MaxInputTokens: 2048}},
		{ID: "m2", Name: "M2 discovered", Config: &ModelConfig{BaseURL: "https://discovered-2.example/v1", MaxInputTokens: 1024}},
	}
	declared := []config.Model{
		{ID: "m1", Name: "M1 declared", Config: &config.ModelConfig{MaxOutputTokens: 512}},
		{ID: "m2"},
		{ID: "m3", Name: "M3 declared", Config: &config.ModelConfig{BaseURL: "https://declared.example/v1"}},
	}

	merged := mgr.mergeDeclaredModels("base-merge", discovered, declared)
	if len(merged) != 3 {
		t.Fatalf("merged models = %d, want 3: %+v", len(merged), merged)
	}

	byID := make(map[string]Model, len(merged))
	for _, m := range merged {
		byID[m.ID] = m
	}

	m1 := byID["m1"]
	if m1.Config == nil || m1.Config.BaseURL != "https://discovered.example/v1" {
		t.Fatalf("m1 config = %+v, want discovered base_url preserved", m1.Config)
	}
	if m1.Name != "M1 declared" || m1.Config.MaxOutputTokens != 512 {
		t.Fatalf("m1 = %+v, want declared name and config fields", m1)
	}

	m2 := byID["m2"]
	if m2.Config == nil || m2.Config.BaseURL != "https://discovered-2.example/v1" {
		t.Fatalf("m2 config = %+v, want discovered config preserved", m2.Config)
	}
	if m2.Config.MaxInputTokens != 1024 || m2.Name != "M2 discovered" {
		t.Fatalf("m2 = %+v, want discovered metadata preserved", m2)
	}

	m3 := byID["m3"]
	if m3.Config == nil || m3.Config.BaseURL != "https://declared.example/v1" {
		t.Fatalf("m3 config = %+v, want declared base_url kept", m3.Config)
	}
}

func TestSyncPreservesDiscoveredBaseURLWithDeclaredModels(t *testing.T) {
	mgr, _, _ := newTestManagerWithCache(t)
	RegisterProvider("base-sync", func(config.LLMConfig) (Provider, error) {
		return &declaredModelsProvider{models: []Model{
			{ID: "m1", Name: "M1", Config: &ModelConfig{BaseURL: "https://discovered.example/v1"}},
		}}, nil
	})

	mgr.Sync(context.Background(), []config.LLMConfig{{
		Provider: "base-sync",
		Models: []config.Model{{
			ID:     "m1",
			Config: &config.ModelConfig{MaxOutputTokens: 512},
		}},
	}})

	models, err := mgr.Models("base-sync")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v, want one model", models)
	}
	if models[0].Config == nil {
		t.Fatal("config is nil")
	}
	if models[0].Config.BaseURL != "https://discovered.example/v1" {
		t.Fatalf("base_url = %q, want discovered base_url preserved", models[0].Config.BaseURL)
	}
	if models[0].Config.MaxOutputTokens != 512 {
		t.Fatalf("max_output_tokens = %d, want 512 from declared config", models[0].Config.MaxOutputTokens)
	}
}
