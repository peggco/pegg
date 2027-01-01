package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/pegglogin"
)

func stubForeverVerify(t *testing.T, fn func(context.Context, string, string, *http.Client) error) {
	t.Helper()
	original := foreverVerify
	foreverVerify = fn
	t.Cleanup(func() { foreverVerify = original })
}

func stubForeverDefaults(t *testing.T, fn func(context.Context, string, *http.Client) (*pegglogin.Defaults, error)) {
	t.Helper()
	original := foreverDefaults
	foreverDefaults = fn
	t.Cleanup(func() { foreverDefaults = original })
}

func TestForeverTokenSavesProviderAndPublishesEvent(t *testing.T) {
	c, bus := newTestCLI(t)
	registerTestProvider(t, pegglogin.ProviderName, llm.Model{ID: "pegg-test-model"})
	stubForeverVerify(t, func(context.Context, string, string, *http.Client) error { return nil })
	stubForeverDefaults(t, func(context.Context, string, *http.Client) (*pegglogin.Defaults, error) {
		return nil, errors.New("no defaults in test")
	})

	added := make(chan config.LLMConfig, 1)
	if err := bus.Subscribe(event.TopicProviderAdded, func(cfg config.LLMConfig) { added <- cfg }); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"login", "--provider", pegglogin.ProviderName, "--api-key", "vsk_live_test"}); err != nil {
		t.Fatal(err)
	}

	select {
	case cfg := <-added:
		if cfg.Provider != pegglogin.ProviderName || cfg.APIKey != "vsk_live_test" {
			t.Fatalf("unexpected event cfg: %+v", cfg)
		}
	default:
		t.Fatal("provider.added event not published")
	}

	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	provider := lookupProvider(loaded, pegglogin.ProviderName)
	if provider == nil {
		t.Fatalf("pegg-forever provider not saved: %+v", loaded.Providers)
	}
	if provider.APIKey != "vsk_live_test" {
		t.Fatalf("api key = %q, want vsk_live_test", provider.APIKey)
	}
	if provider.Driver != "openai" {
		t.Fatalf("driver = %q, want openai", provider.Driver)
	}
	if provider.BaseURL != pegglogin.DefaultBaseURL {
		t.Fatalf("base url = %q, want %q", provider.BaseURL, pegglogin.DefaultBaseURL)
	}
	if provider.Timeout != pegglogin.DefaultTimeout {
		t.Fatalf("timeout = %d, want %d", provider.Timeout, pegglogin.DefaultTimeout)
	}

	out := buf.String()
	if !strings.Contains(out, pegglogin.ProviderName) || !strings.Contains(out, pegglogin.DefaultBaseURL) {
		t.Fatalf("output = %q, want provider name and base URL", out)
	}
}

func TestForeverVerificationFailureStillSaves(t *testing.T) {
	c, _ := newTestCLI(t)
	registerTestProvider(t, pegglogin.ProviderName, llm.Model{ID: "pegg-test-model"})
	stubForeverVerify(t, func(context.Context, string, string, *http.Client) error {
		return errors.New("invalid api key")
	})
	stubForeverDefaults(t, func(context.Context, string, *http.Client) (*pegglogin.Defaults, error) {
		return nil, errors.New("no defaults in test")
	})

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"login", "--provider", pegglogin.ProviderName, "--api-key", "vsk_live_bad"}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "Warning") || !strings.Contains(out, "invalid api key") {
		t.Fatalf("output = %q, want verification warning", out)
	}

	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	provider := lookupProvider(loaded, pegglogin.ProviderName)
	if provider == nil {
		t.Fatalf("pegg-forever provider not saved: %+v", loaded.Providers)
	}
	if provider.APIKey != "vsk_live_bad" {
		t.Fatalf("api key = %q, want vsk_live_bad", provider.APIKey)
	}
}

func TestLoginPeggForeverCommandFlagsAndNoLoginPegg(t *testing.T) {
	c, _ := newTestCLI(t)

	var login *cobra.Command
	for _, cmd := range c.commands.Apply(nil) {
		if cmd.Name() == "login-pegg" || cmd.Name() == "forever" || cmd.Name() == "pegg-login" {
			t.Fatalf("legacy login command %q is still registered", cmd.Name())
		}
		if cmd.Name() == "login" {
			login = cmd
		}
	}
	if login == nil {
		t.Fatal("login command not registered")
	}
	for _, flag := range []string{"provider", "api-key", "no-browser", "port", "device", "defaults", "no-defaults", "defaults-url"} {
		if login.Flags().Lookup(flag) == nil {
			t.Fatalf("login flag --%s not registered", flag)
		}
	}
}
func TestForeverNoDefaultsSkips(t *testing.T) {
	c, _ := newTestCLI(t)
	registerTestProvider(t, pegglogin.ProviderName, llm.Model{ID: "pegg-test-model"})
	stubForeverVerify(t, func(context.Context, string, string, *http.Client) error { return nil })
	called := false
	stubForeverDefaults(t, func(context.Context, string, *http.Client) (*pegglogin.Defaults, error) {
		called = true
		return nil, errors.New("should not be called")
	})

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"login", "--provider", pegglogin.ProviderName, "--api-key", "vsk_live_test", "--no-defaults"}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("defaults should not be fetched with --no-defaults")
	}
	if !strings.Contains(buf.String(), "Skipped recommended defaults.") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestForeverDefaultsApplied(t *testing.T) {
	c, _ := newTestCLI(t)
	registerTestProvider(t, pegglogin.ProviderName, llm.Model{ID: "pegg-test-model"})
	stubForeverVerify(t, func(context.Context, string, string, *http.Client) error { return nil })
	stubForeverDefaults(t, func(context.Context, string, *http.Client) (*pegglogin.Defaults, error) {
		return &pegglogin.Defaults{
			Version: 1,
			Agents: map[string]pegglogin.AgentDefaults{
				"orchestrator": {Model: "deepseek-v4-flash", Fallback: "deepseek-v4-lite"},
			},
			Judge: &pegglogin.JudgeDefaults{Model: "typesafe/jev-1.13"},
		}, nil
	})

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"login", "--provider", pegglogin.ProviderName, "--api-key", "vsk_live_test", "--defaults"}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "Recommended defaults:") || !strings.Contains(out, "Applied recommended defaults.") {
		t.Fatalf("output = %q", out)
	}

	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	agent := loaded.AgentDefaults["orchestrator"]
	if agent.Provider != pegglogin.ProviderName || agent.Model != "deepseek-v4-flash" || agent.FallbackModel != "deepseek-v4-lite" {
		t.Fatalf("unexpected agent defaults: %#v", agent)
	}
	if loaded.Permission == nil || loaded.Permission.JudgeProvider != pegglogin.ProviderName || loaded.Permission.JudgeModel != "typesafe/jev-1.13" {
		t.Fatalf("unexpected judge defaults: %#v", loaded.Permission)
	}
}

func TestForeverDefaultsFetchWarningKeepsLogin(t *testing.T) {
	c, _ := newTestCLI(t)
	registerTestProvider(t, pegglogin.ProviderName, llm.Model{ID: "pegg-test-model"})
	stubForeverVerify(t, func(context.Context, string, string, *http.Client) error { return nil })
	stubForeverDefaults(t, func(context.Context, string, *http.Client) (*pegglogin.Defaults, error) {
		return nil, errors.New("cdn unavailable")
	})

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"login", "--provider", pegglogin.ProviderName, "--api-key", "vsk_live_test", "--defaults"}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "Warning: could not load recommended defaults: cdn unavailable") {
		t.Fatalf("output = %q", out)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if lookupProvider(loaded, pegglogin.ProviderName) == nil {
		t.Fatal("provider should still be saved when defaults fail")
	}
}

func TestLoginPeggForeverBrowserFlow(t *testing.T) {
	c, _ := newTestCLI(t)
	registerTestProvider(t, pegglogin.ProviderName, llm.Model{ID: "pegg-test-model"})
	stubForeverVerify(t, func(context.Context, string, string, *http.Client) error { return nil })
	stubForeverDefaults(t, func(context.Context, string, *http.Client) (*pegglogin.Defaults, error) {
		return nil, errors.New("no defaults in test")
	})

	oldLogin := foreverLogin
	foreverLogin = func(_ context.Context, opts pegglogin.Options) (*pegglogin.Config, error) {
		if opts.Device != "test-device" {
			t.Fatalf("device = %q, want test-device", opts.Device)
		}
		if opts.OnURL != nil {
			opts.OnURL("https://pegg.dev/app/pegg-forever?state=test")
		}
		return &pegglogin.Config{
			Name:    pegglogin.ProviderName,
			Driver:  "openai",
			BaseURL: pegglogin.DefaultBaseURL,
			APIKey:  "vsk_browser_test",
			Timeout: pegglogin.DefaultTimeout,
		}, nil
	}
	t.Cleanup(func() { foreverLogin = oldLogin })

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"login", "--provider", pegglogin.ProviderName, "--no-browser", "--device", "test-device"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "https://pegg.dev/app/pegg-forever?state=test") {
		t.Fatalf("output = %q, want browser approval URL", buf.String())
	}
	if !strings.Contains(buf.String(), "Logged in to Pegg") {
		t.Fatalf("output = %q, want login confirmation", buf.String())
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	provider := lookupProvider(loaded, pegglogin.ProviderName)
	if provider == nil || provider.APIKey != "vsk_browser_test" {
		t.Fatalf("provider = %#v, want saved browser API key", provider)
	}
}

func lookupProvider(cfg *config.Config, name string) *config.LLMConfig {
	for i := range cfg.Providers {
		if cfg.Providers[i].Provider == name {
			return &cfg.Providers[i]
		}
	}
	return nil
}
