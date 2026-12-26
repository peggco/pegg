package llm

import (
	"context"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
)

func TestManagerFiltersDecisionModelsFromDiscovery(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	registerMockProvider(t, "decision-discover", []Model{
		{ID: "gpt-4o", Name: "GPT-4o"},
		{ID: "typesafe/jev-1.14", Name: "JEV"},
		{ID: "clef-2", Name: "Clef"},
		{ID: "vendor/decision-mini", Name: "Decision Mini"},
	})

	mgr.Sync(context.Background(), []config.LLMConfig{{Provider: "decision-discover"}})

	models, err := mgr.Models("decision-discover")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "gpt-4o" {
		t.Fatalf("models = %+v, want only gpt-4o", models)
	}

	raw, err := c.Get("decision-discover")
	if err != nil {
		t.Fatalf("cache miss: %v", err)
	}
	var cached []Model
	if err := json.Unmarshal(raw, &cached); err != nil {
		t.Fatal(err)
	}
	if len(cached) != 1 || cached[0].ID != "gpt-4o" {
		t.Fatalf("cached models = %+v, want only gpt-4o", cached)
	}
}

func TestManagerFiltersDecisionModelsFromCache(t *testing.T) {
	mgr, _, c := newTestManagerWithCache(t)
	data, err := json.Marshal([]Model{
		{ID: "cached-llm"},
		{ID: "typesafe/jev-1.14", Name: "JEV"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set("decision-cache", data); err != nil {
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
	raw, err := c.Get("decision-cache")
	if err != nil {
		t.Fatal(err)
	}
	var cached []Model
	if err := json.Unmarshal(raw, &cached); err != nil {
		t.Fatal(err)
	}
	if len(cached) != 1 || cached[0].ID != "cached-llm" {
		t.Fatalf("cached models = %+v, want only cached-llm", cached)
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
}

func TestManagerFiltersDeclaredDecisionModels(t *testing.T) {
	mgr, _, _ := newTestManagerWithCache(t)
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
}
