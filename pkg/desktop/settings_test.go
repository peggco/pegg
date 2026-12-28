//go:build gui

package main

import (
	"slices"
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func TestProviderDriversIncludesBuiltins(t *testing.T) {
	drivers := (&App{}).ProviderDrivers()
	for _, want := range []string{"claude", "gemini", "openai"} {
		if !slices.Contains(drivers, want) {
			t.Fatalf("drivers %v missing %q", drivers, want)
		}
	}
}

func TestSaveLanguage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	a := &App{}
	if err := a.SaveLanguage("tr"); err != nil {
		t.Fatalf("save language: %v", err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Language != "tr" {
		t.Fatalf("language = %q, want tr", cfg.Language)
	}
	if err := a.SaveLanguage("klingon"); err == nil {
		t.Fatal("SaveLanguage accepted an unsupported language")
	}
	if err := a.SaveLanguage(""); err == nil {
		t.Fatal("SaveLanguage accepted an empty language")
	}
}

func TestSaveGeneralSettingsPersistsLanguage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	a := &App{}
	if err := a.SaveGeneralSettings(GeneralSettings{Language: "tr"}); err != nil {
		t.Fatalf("save general settings: %v", err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Language != "tr" {
		t.Fatalf("language = %q, want tr", cfg.Language)
	}
	if err := a.SaveGeneralSettings(GeneralSettings{Language: "klingon"}); err == nil {
		t.Fatal("SaveGeneralSettings accepted an unsupported language")
	}
}

func TestCurrentLanguageUnset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if got := currentLanguage(); got != "" {
		t.Fatalf("currentLanguage() = %q, want empty", got)
	}
	if err := config.SaveLanguage("tr"); err != nil {
		t.Fatalf("save language: %v", err)
	}
	if got := currentLanguage(); got != "tr" {
		t.Fatalf("currentLanguage() = %q, want tr", got)
	}
}

func TestAddCustomProvider(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	a := &App{}
	if err := a.AddCustomProvider("my-gateway", "openai", "sk-test", "https://example.com/v1"); err != nil {
		t.Fatalf("add custom provider: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(cfg.Providers) != 1 {
		t.Fatalf("providers = %+v", cfg.Providers)
	}
	provider := cfg.Providers[0]
	if provider.Provider != "my-gateway" || provider.Driver != "openai" {
		t.Fatalf("provider = %+v", provider)
	}
	if provider.APIKey != "sk-test" || provider.BaseURL != "https://example.com/v1" {
		t.Fatalf("provider credentials = %+v", provider)
	}
}

func TestAddCustomProviderValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	a := &App{}
	cases := []struct {
		name    string
		driver  string
		apiKey  string
		baseURL string
		wantErr bool
	}{
		{name: "", driver: "openai", apiKey: "k", baseURL: "https://example.com/v1", wantErr: true},
		{name: "openai", driver: "openai", apiKey: "k", baseURL: "https://example.com/v1", wantErr: true},
		{name: "my-gateway", driver: "missing", apiKey: "k", baseURL: "https://example.com/v1", wantErr: true},
		{name: "my-gateway", driver: "openai", apiKey: "k", baseURL: "", wantErr: true},
		{name: "my-gateway", driver: "openai", apiKey: "", baseURL: "http://localhost:1234/v1", wantErr: false},
	}
	for _, tc := range cases {
		err := a.AddCustomProvider(tc.name, tc.driver, tc.apiKey, tc.baseURL)
		if tc.wantErr && err == nil {
			t.Fatalf("AddCustomProvider(%q, %q, %q, %q) succeeded, want error", tc.name, tc.driver, tc.apiKey, tc.baseURL)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("AddCustomProvider(%q, %q, %q, %q): %v", tc.name, tc.driver, tc.apiKey, tc.baseURL, err)
		}
	}
}

func TestAddCustomProviderPreservesModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := config.UpsertProvider(config.LLMConfig{
		Provider: "my-gateway",
		Driver:   "openai",
		Models:   []config.Model{{ID: "local-model"}},
	}); err != nil {
		t.Fatalf("seed provider: %v", err)
	}

	a := &App{}
	if err := a.AddCustomProvider("my-gateway", "claude", "sk-new", "https://new.example/v1"); err != nil {
		t.Fatalf("add custom provider: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	provider := cfg.Providers[0]
	if provider.Driver != "claude" || provider.BaseURL != "https://new.example/v1" {
		t.Fatalf("provider = %+v", provider)
	}
	if len(provider.Models) != 1 || provider.Models[0].ID != "local-model" {
		t.Fatalf("models = %+v", provider.Models)
	}
}

func TestBuildMemorySettingsMigratesLegacyFields(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Memory.Provider = "openai"
	cfg.Memory.Model = "gpt-5"
	got := buildMemorySettings(cfg, t.TempDir())
	if got.Observer == nil || got.Observer.Provider != "openai" || got.Observer.Model != "gpt-5" {
		t.Fatalf("observer = %+v, want migrated legacy LLM", got.Observer)
	}
	if got.Relevance != nil {
		t.Fatalf("relevance = %+v, want nil", got.Relevance)
	}

	cfg2 := config.DefaultConfig()
	cfg2.Memory.Provider = "openrouter"
	cfg2.Memory.Model = "typesafe/jev-1.14"
	got2 := buildMemorySettings(cfg2, t.TempDir())
	if got2.Observer != nil {
		t.Fatalf("observer = %+v, want nil", got2.Observer)
	}
	if got2.Relevance == nil || got2.Relevance.Provider != "openrouter" || got2.Relevance.Model != "typesafe/jev-1.14" {
		t.Fatalf("relevance = %+v, want migrated legacy decision", got2.Relevance)
	}
}

func TestSaveMemorySettingsPersistsObserverRelevanceAndGate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Memory.SkipTools = []string{"websearch"}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	a := &App{}
	if err := a.SaveMemorySettings(MemorySettings{
		Enabled:       true,
		Observer:      &MemoryModelRef{Provider: "openai", Model: "gpt-5"},
		Relevance:     &MemoryModelRef{Provider: "opencode-go", Model: "jev-1.16"},
		Gate:          config.GateLLM,
		Threshold:     0.7,
		ContextBudget: 9000,
		MaxResults:    6,
		Consolidate:   true,
	}); err != nil {
		t.Fatal(err)
	}

	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := loaded.Memory
	if m == nil || m.Observer == nil || m.Observer.Provider != "openai" || m.Observer.Model != "gpt-5" {
		t.Fatalf("observer = %+v", m)
	}
	if m.Relevance == nil || m.Relevance.Provider != "opencode-go" || m.Relevance.Model != "jev-1.16" {
		t.Fatalf("relevance = %+v", m.Relevance)
	}
	if m.Gate != config.GateLLM || m.Provider != "" || m.Model != "" {
		t.Fatalf("gate/legacy = %q %q/%q", m.Gate, m.Provider, m.Model)
	}
	if len(m.SkipTools) != 1 || m.SkipTools[0] != "websearch" {
		t.Fatalf("skip_tools lost: %+v", m.SkipTools)
	}
	if m.ThresholdValue() != 0.7 || m.BudgetValue() != 9000 || m.MaxResultsValue() != 6 {
		t.Fatalf("memory values lost: %+v", m)
	}

	if err := a.SaveMemorySettings(MemorySettings{
		Enabled:       true,
		Observer:      &MemoryModelRef{Provider: "openai", Model: "gpt-5"},
		Relevance:     &MemoryModelRef{Provider: "opencode-go", Model: "jev-1.16"},
		Gate:          config.GateScore,
		Threshold:     0.7,
		ContextBudget: 9000,
		MaxResults:    6,
		Consolidate:   true,
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Memory.Gate != config.GateScore || loaded.Memory.Relevance != nil {
		t.Fatalf("score gate = %q relevance=%+v, want relevance cleared", loaded.Memory.Gate, loaded.Memory.Relevance)
	}
}

func TestSlashCommandsFallbackIncludesBuiltinMetadata(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	got := NewApp().SlashCommands()
	for _, cmd := range got {
		if cmd.Name != "rename" {
			continue
		}
		if cmd.Meta["com.pegg/command"] != true {
			t.Fatalf("rename meta = %+v, want com.pegg/command=true", cmd.Meta)
		}
		if cmd.Meta["com.pegg/source"] != "builtin" {
			t.Fatalf("rename source = %v, want builtin", cmd.Meta["com.pegg/source"])
		}
		if cmd.Meta["com.pegg/requiresSession"] != true {
			t.Fatalf("rename meta = %+v, want requiresSession=true", cmd.Meta)
		}
		return
	}
	t.Fatalf("rename missing from slash commands: %+v", got)
}
