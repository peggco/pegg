package commands

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

func TestUsageCommand(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{Title: "Usage test"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := mgr.SetModel(sess.ID, "test-provider", "test-model"); err != nil {
		t.Fatalf("set model: %v", err)
	}
	if err := mgr.AccumulateUsage(sess.ID, llm.Usage{
		PromptTokens:     1200,
		CompletionTokens: 800,
		TotalTokens:      2000,
		Cost:             0.0123,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
		ResolveModel: func(provider, model string) (llm.Model, error) {
			if provider != "test-provider" || model != "test-model" {
				t.Fatalf("resolve model = %q/%q", provider, model)
			}
			return llm.Model{
				ID:     model,
				Config: &config.ModelConfig{MaxInputTokens: 10000},
			}, nil
		},
	}, "usage", "")
	if err != nil {
		t.Fatalf("execute usage: %v", err)
	}
	if res.Usage == nil {
		t.Fatal("usage card missing")
	}
	card := res.Usage
	if card.Provider != "test-provider" || card.Model != "test-model" {
		t.Fatalf("card model = %q/%q", card.Provider, card.Model)
	}
	if card.InputTokens != 1200 || card.OutputTokens != 800 || card.TotalTokens != 2000 {
		t.Fatalf("card tokens = %#v", card)
	}
	if card.ContextUsed != 2000 || card.ContextWindow != 10000 {
		t.Fatalf("card context = %d/%d", card.ContextUsed, card.ContextWindow)
	}
	if card.ContextPercent < 19.9 || card.ContextPercent > 20.1 {
		t.Fatalf("card percent = %v, want 20", card.ContextPercent)
	}
	if card.Cost != 0.0123 {
		t.Fatalf("card cost = %v", card.Cost)
	}
	for _, want := range []string{"Usage · test-provider/test-model", "Context  2.0K / 10.0K (20%)", "Cost     $0.0123"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("output = %q, want %q", res.Output, want)
		}
	}
	if strings.Contains(res.Output, "Context") == false {
		t.Fatalf("output missing context: %q", res.Output)
	}
}

func TestUsageCommandRunningAgentWindowAndFallback(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := mgr.AccumulateUsage(sess.ID, llm.Usage{
		PromptTokens:     500,
		CompletionTokens: 250,
		TotalTokens:      750,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	ag := &agent.Agent{Model: llm.Model{ID: "agent-model", Config: &config.ModelConfig{MaxInputTokens: 3000}}}
	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Running:   true,
		Agent:     ag,
		Sessions:  mgr,
		ResolveModel: func(string, string) (llm.Model, error) {
			t.Fatal("resolver must not be called while agent provides window")
			return llm.Model{}, nil
		},
	}, "usage", "")
	if err != nil {
		t.Fatalf("execute usage running: %v", err)
	}
	if res.Usage == nil || res.Usage.Model != "agent-model" || res.Usage.ContextWindow != 3000 {
		t.Fatalf("running card = %#v", res.Usage)
	}
	if res.Usage.ContextPercent < 24.9 || res.Usage.ContextPercent > 25.1 {
		t.Fatalf("percent = %v, want 25", res.Usage.ContextPercent)
	}

	res, err = command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
	}, "usage", "")
	if err != nil {
		t.Fatalf("execute usage fallback: %v", err)
	}
	if res.Usage == nil || res.Usage.ContextWindow != 0 || res.Usage.ContextPercent != 0 {
		t.Fatalf("fallback card = %#v", res.Usage)
	}
	if strings.Contains(res.Output, "/") && strings.Contains(res.Output, "Context  ") {
		t.Fatalf("fallback output should omit window: %q", res.Output)
	}

	if _, err := command.Execute(context.Background(), command.Env{Sessions: mgr}, "usage", ""); !errors.Is(err, command.ErrNoSession) {
		t.Fatalf("no session err = %v, want ErrNoSession", err)
	}
	if _, err := command.Execute(context.Background(), command.Env{SessionID: "missing", Sessions: mgr}, "usage", ""); err == nil {
		t.Fatal("expected error for missing session")
	}
}

func TestUsageCommandShowsPeggForeverLimits(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := mgr.SetModel(sess.ID, "pegg-forever", "test-model"); err != nil {
		t.Fatalf("set model: %v", err)
	}

	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"object":"usage","windows":[{"window":"5h","percent":50},{"window":"1w","percent":12.5},{"window":"1m","percent":80}]}`))
	}))
	defer srv.Close()

	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
		ProviderConfig: func(name string) (config.LLMConfig, bool) {
			if name != "pegg-forever" {
				t.Fatalf("provider config lookup = %q", name)
			}
			return config.LLMConfig{Provider: name, BaseURL: srv.URL, APIKey: "secret"}, true
		},
	}, "usage", "")
	if err != nil {
		t.Fatalf("execute usage: %v", err)
	}
	if gotPath != "/usage" || gotAuth != "Bearer secret" {
		t.Fatalf("usage request path=%q auth=%q", gotPath, gotAuth)
	}
	if res.Usage.Limits == nil || len(res.Usage.Limits.Windows) != 3 {
		t.Fatalf("limits = %#v", res.Usage.Limits)
	}
	if res.Usage.Limits.Windows[1].Window != "1w" || res.Usage.Limits.Windows[1].Percent != 12.5 {
		t.Fatalf("limits windows = %#v", res.Usage.Limits.Windows)
	}
	if !strings.Contains(res.Output, "Pegg     5h 50% · Weekly 12.5% · Monthly 80%") {
		t.Fatalf("output missing Pegg limits: %q", res.Output)
	}
}

func TestUsageCommandOmitsLimitsForOtherProviders(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	for _, provider := range []string{"openai", "pegg-team acme"} {
		if err := mgr.SetModel(sess.ID, provider, "test-model"); err != nil {
			t.Fatalf("set model: %v", err)
		}
		res, err := command.Execute(context.Background(), command.Env{
			SessionID: sess.ID,
			Sessions:  mgr,
			ProviderConfig: func(name string) (config.LLMConfig, bool) {
				t.Fatalf("provider config must not be read for %q", name)
				return config.LLMConfig{}, false
			},
		}, "usage", "")
		if err != nil {
			t.Fatalf("execute usage for %s: %v", provider, err)
		}
		if res.Usage.Limits != nil {
			t.Fatalf("%s limits = %#v, want nil", provider, res.Usage.Limits)
		}
		if strings.Contains(res.Output, "Pegg") {
			t.Fatalf("%s output should not show Pegg limits: %q", provider, res.Output)
		}
	}
}

func TestUsageCommandOmitsLimitsOnFetchFailure(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := mgr.SetModel(sess.ID, "pegg-forever", "test-model"); err != nil {
		t.Fatalf("set model: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
		ProviderConfig: func(name string) (config.LLMConfig, bool) {
			return config.LLMConfig{Provider: name, BaseURL: srv.URL, APIKey: "secret"}, true
		},
	}, "usage", "")
	if err != nil {
		t.Fatalf("execute usage: %v", err)
	}
	if res.Usage.Limits != nil {
		t.Fatalf("limits = %#v, want nil on fetch failure", res.Usage.Limits)
	}
	if strings.Contains(res.Output, "Pegg") {
		t.Fatalf("output should not show Pegg limits on failure: %q", res.Output)
	}

	res, err = command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
	}, "usage", "")
	if err != nil {
		t.Fatalf("execute usage without provider config: %v", err)
	}
	if res.Usage.Limits != nil {
		t.Fatalf("limits = %#v, want nil without provider config", res.Usage.Limits)
	}
}
