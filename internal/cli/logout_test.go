package cli

import (
	"bytes"
	"sort"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func seedLogoutConfig(t *testing.T) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{
		{Provider: "openai", APIKey: "sk-openai"},
		{Provider: "anthropic", APIKey: "sk-anthropic"},
		{Provider: "local", BaseURL: "http://localhost:11434/v1"},
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutClearsSelectedProviderAPIKey(t *testing.T) {
	newTestCLI(t)
	seedLogoutConfig(t)

	var buf bytes.Buffer
	if err := (&CLI{}).runLogout(&buf, "openai", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Logged out of openai") {
		t.Fatalf("output = %q", buf.String())
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.Providers {
		switch p.Provider {
		case "openai":
			if p.APIKey != "" {
				t.Fatalf("openai api key = %q, want empty", p.APIKey)
			}
			if p.Provider != "openai" {
				t.Fatalf("provider = %+v", p)
			}
		case "anthropic":
			if p.APIKey != "sk-anthropic" {
				t.Fatalf("anthropic api key = %q, want unchanged", p.APIKey)
			}
		}
	}
}

func TestLogoutInteractiveListsOnlyLoggedInProviders(t *testing.T) {
	newTestCLI(t)
	seedLogoutConfig(t)

	var names []string
	selectProvider := func(providers []config.LLMConfig) (string, error) {
		for _, p := range providers {
			names = append(names, p.Provider)
		}
		return "anthropic", nil
	}
	var buf bytes.Buffer
	if err := (&CLI{}).runLogout(&buf, "", selectProvider); err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "anthropic,openai" {
		t.Fatalf("selectable providers = %v, want anthropic,openai", names)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.Providers {
		if p.Provider == "anthropic" && p.APIKey != "" {
			t.Fatalf("anthropic api key = %q, want empty", p.APIKey)
		}
	}
	if !strings.Contains(buf.String(), "Logged out of anthropic") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestLogoutClearsProviderSTTAPIKey(t *testing.T) {
	newTestCLI(t)
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: "pegg-forever", Driver: "openai", APIKey: "vsk-test"}}
	cfg.STT = &config.STTConfig{Providers: []config.STTProviderConfig{{
		Provider: "pegg-forever",
		Driver:   "openai",
		APIKey:   "vsk-test",
	}}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := (&CLI{}).runLogout(&buf, "pegg-forever", nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Providers[0].APIKey != "" {
		t.Fatalf("provider key = %q, want empty", loaded.Providers[0].APIKey)
	}
	if len(loaded.STT.Providers) != 1 || loaded.STT.Providers[0].APIKey != "" {
		t.Fatalf("stt providers = %+v, want cleared key", loaded.STT.Providers)
	}
}

func TestLogoutNoLoggedInProviders(t *testing.T) {
	newTestCLI(t)
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: "local"}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	called := false
	var buf bytes.Buffer
	if err := (&CLI{}).runLogout(&buf, "", func([]config.LLMConfig) (string, error) {
		called = true
		return "", nil
	}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("selector should not be called when no providers are logged in")
	}
	if !strings.Contains(buf.String(), "No logged-in providers") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestLogoutUnknownOrNotLoggedInProvider(t *testing.T) {
	newTestCLI(t)
	seedLogoutConfig(t)

	if err := (&CLI{}).runLogout(&bytes.Buffer{}, "missing", nil); err == nil {
		t.Fatal("expected error for unknown provider")
	}
	if err := (&CLI{}).runLogout(&bytes.Buffer{}, "local", nil); err == nil {
		t.Fatal("expected error for provider without API key")
	}
}

func TestLogoutCommandWithProviderFlag(t *testing.T) {
	c, _ := newTestCLI(t)
	seedLogoutConfig(t)

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"logout", "--provider", "openai"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.Providers {
		if p.Provider == "openai" && p.APIKey != "" {
			t.Fatalf("openai api key = %q, want empty", p.APIKey)
		}
	}
}
