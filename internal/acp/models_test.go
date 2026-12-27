package acp

import (
	"context"
	"testing"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

type listModelsProvider struct {
	name   string
	models []llm.Model
}

func (p *listModelsProvider) Name() string { return p.name }

func (p *listModelsProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{}, nil
}

func (p *listModelsProvider) ChatStream(context.Context, *llm.Request, llm.StreamHandler) error {
	return nil
}

func (p *listModelsProvider) ListModels(context.Context) ([]llm.Model, error) {
	return p.models, nil
}

func TestHandleListModelsReloadsConfiguredProviders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const providerName = "acp-reload-test"
	llm.RegisterProvider(providerName, func(config.LLMConfig) (llm.Provider, error) {
		return &listModelsProvider{name: providerName, models: []llm.Model{{ID: "team-model", Name: "Team Model"}}}, nil
	})

	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: providerName}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	bus := event.New()
	log := logger.New(logger.LevelError)
	mgr := llm.NewManager(bus, log, nil)
	if err := mgr.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	mgr.Sync(context.Background(), nil)

	sessMgr := session.NewManager(newMockStore(), bus, log)
	s := New(config.DefaultConfig(), bus, log, nil, sessMgr, mgr, nil, nil)

	result, err := s.handleListModels(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	models, ok := result.(modelListResult)
	if !ok {
		t.Fatalf("result = %T, want modelListResult", result)
	}
	if len(models.Models) != 1 || models.Models[0].Provider != providerName || models.Models[0].Model.ID != "team-model" {
		t.Fatalf("models = %+v", models.Models)
	}
	if models.Preferred == nil || models.Preferred.Model.ID != "team-model" {
		t.Fatalf("preferred = %+v", models.Preferred)
	}
}

func TestHandleListModelsLoadsProviderAddedAfterStartup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const providerName = "acp-late-test"
	llm.RegisterProvider(providerName, func(config.LLMConfig) (llm.Provider, error) {
		return &listModelsProvider{name: providerName, models: []llm.Model{{ID: "late-model", Name: "Late Model"}}}, nil
	})

	cfg := config.DefaultConfig()
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	bus := event.New()
	log := logger.New(logger.LevelError)
	mgr := llm.NewManager(bus, log, nil)
	if err := mgr.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	mgr.Sync(context.Background(), nil)

	sessMgr := session.NewManager(newMockStore(), bus, log)
	s := New(cfg, bus, log, nil, sessMgr, mgr, nil, nil)

	late := config.DefaultConfig()
	late.Providers = []config.LLMConfig{{Provider: providerName}}
	if err := config.Save(late); err != nil {
		t.Fatal(err)
	}

	result, err := s.handleListModels(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	models, ok := result.(modelListResult)
	if !ok {
		t.Fatalf("result = %T, want modelListResult", result)
	}
	if len(models.Models) != 1 || models.Models[0].Provider != providerName || models.Models[0].Model.ID != "late-model" {
		t.Fatalf("models = %+v", models.Models)
	}
}

func TestHandleListModelsReturnsDecisionModelsSeparately(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const providerName = "acp-decision-models-test"
	llm.RegisterProvider(providerName, func(config.LLMConfig) (llm.Provider, error) {
		return &listModelsProvider{name: providerName, models: []llm.Model{
			{ID: "chat-model", Name: "Chat Model"},
			{ID: "jev-1.14", Name: "Jev 1.14", Config: &llm.ModelConfig{BaseURL: "https://decision.example/v1"}},
		}}, nil
	})

	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: providerName, APIKey: "sk-test"}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	bus := event.New()
	log := logger.New(logger.LevelError)
	mgr := llm.NewManager(bus, log, nil)
	if err := mgr.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	mgr.Sync(context.Background(), nil)

	sessMgr := session.NewManager(newMockStore(), bus, log)
	s := New(cfg, bus, log, nil, sessMgr, mgr, nil, nil)

	result, err := s.handleListModels(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	models, ok := result.(modelListResult)
	if !ok {
		t.Fatalf("result = %T, want modelListResult", result)
	}
	if len(models.Models) != 1 || models.Models[0].Model.ID != "chat-model" {
		t.Fatalf("models = %+v, want only chat-model", models.Models)
	}
	if len(models.DecisionModels) != 1 {
		t.Fatalf("decisionModels = %+v, want 1 entry", models.DecisionModels)
	}
	got := models.DecisionModels[0]
	if got.Provider != providerName || got.Model.ID != "jev-1.14" || got.Model.Name != "Jev 1.14" {
		t.Fatalf("decision model = %+v, want jev-1.14 from %s", got, providerName)
	}
}
