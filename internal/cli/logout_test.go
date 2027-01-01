package cli

import (
	"bytes"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/cache"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
)

func seedLogoutConfig(t *testing.T) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Cache.Driver = "json"
	cfg.Providers = []config.LLMConfig{
		{Provider: "openai", APIKey: "sk-openai"},
		{Provider: "anthropic", APIKey: "sk-anthropic"},
		{Provider: "local", BaseURL: "http://localhost:11434/v1"},
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutRemovesSelectedProvider(t *testing.T) {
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
	if _, ok := cfg.LLMProvider("openai"); ok {
		t.Fatalf("openai provider still present: %+v", cfg.Providers)
	}
	if len(cfg.Providers) != 2 {
		t.Fatalf("providers = %+v, want 2 remaining", cfg.Providers)
	}
	if p, ok := cfg.LLMProvider("anthropic"); !ok || p.APIKey != "sk-anthropic" {
		t.Fatalf("anthropic provider = %+v, ok=%v", p, ok)
	}
	if p, ok := cfg.LLMProvider("local"); !ok || p.BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("local provider = %+v, ok=%v", p, ok)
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
	if _, ok := cfg.LLMProvider("anthropic"); ok {
		t.Fatalf("anthropic provider still present: %+v", cfg.Providers)
	}
	if p, ok := cfg.LLMProvider("openai"); !ok || p.APIKey != "sk-openai" {
		t.Fatalf("openai provider = %+v, ok=%v", p, ok)
	}
	if !strings.Contains(buf.String(), "Logged out of anthropic") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestLogoutRemovesProviderSTTConfig(t *testing.T) {
	newTestCLI(t)
	cfg := config.DefaultConfig()
	cfg.Cache.Driver = "json"
	cfg.Providers = []config.LLMConfig{{Provider: "pegg-forever", Driver: "openai", APIKey: "vsk-test"}}
	cfg.STT = &config.STTConfig{
		Provider:       "pegg-forever",
		Model:          "whisper",
		StreamingModel: "whisper-stream",
		APIKey:         "vsk-test",
		BaseURL:        "https://forever.pegg.dev/v1",
		StreamURL:      "wss://forever.pegg.dev/stream",
		Providers: []config.STTProviderConfig{{
			Provider: "pegg-forever",
			Driver:   "openai",
			APIKey:   "vsk-test",
		}},
	}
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
	if len(loaded.Providers) != 0 {
		t.Fatalf("providers = %+v, want none", loaded.Providers)
	}
	if loaded.STT == nil {
		t.Fatal("stt config = nil, want preserved with cleared active provider")
	}
	if len(loaded.STT.Providers) != 0 {
		t.Fatalf("stt providers = %+v, want none", loaded.STT.Providers)
	}
	if loaded.STT.Provider != "" || loaded.STT.Model != "" || loaded.STT.StreamingModel != "" ||
		loaded.STT.APIKey != "" || loaded.STT.BaseURL != "" || loaded.STT.StreamURL != "" {
		t.Fatalf("stt active config not cleared: %+v", loaded.STT)
	}
}

func TestLogoutRemovesProviderReferences(t *testing.T) {
	newTestCLI(t)
	cfg := config.DefaultConfig()
	cfg.Cache.Driver = "json"
	cfg.Providers = []config.LLMConfig{
		{Provider: "openai", APIKey: "sk-openai"},
		{Provider: "groq", APIKey: "gsk-groq"},
	}
	cfg.SmartRouter = &config.SmartRouterConfig{Enabled: true, Provider: "openai", Model: "gpt-4o"}
	cfg.AgentDefaults = map[string]config.AgentModelDefault{
		"dev":   {Provider: "openai", Model: "gpt-4o"},
		"other": {Provider: "groq", Model: "llama", FallbackProvider: "openai", FallbackModel: "gpt-4o"},
	}
	cfg.Compaction = &config.CompactionConfig{SummarizerProvider: "openai", SummarizerModel: "gpt-4o"}
	cfg.Memory = &config.MemoryConfig{
		Provider:  "openai",
		Model:     "gpt-4o",
		Observer:  &config.ModelRef{Provider: "openai", Model: "gpt-4o"},
		Relevance: &config.ModelRef{Provider: "groq", Model: "llama"},
	}
	cfg.Permission = &config.PermissionConfig{JudgeProvider: "openai", JudgeModel: "gpt-4o"}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	if err := (&CLI{}).runLogout(&bytes.Buffer{}, "openai", nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SmartRouter.Provider != "" || loaded.SmartRouter.Model != "" {
		t.Fatalf("smart router = %+v, want cleared provider", loaded.SmartRouter)
	}
	if _, ok := loaded.AgentDefaults["dev"]; ok {
		t.Fatalf("dev agent default = %+v, want removed", loaded.AgentDefaults["dev"])
	}
	other, ok := loaded.AgentDefaults["other"]
	if !ok || other.Provider != "groq" || other.FallbackProvider != "" || other.FallbackModel != "" {
		t.Fatalf("other agent default = %+v, ok=%v", other, ok)
	}
	if loaded.Compaction.SummarizerProvider != "" || loaded.Compaction.SummarizerModel != "" {
		t.Fatalf("compaction = %+v, want cleared summarizer", loaded.Compaction)
	}
	if loaded.Memory.Provider != "" || loaded.Memory.Model != "" || loaded.Memory.Observer != nil {
		t.Fatalf("memory = %+v, want cleared provider and observer", loaded.Memory)
	}
	if loaded.Memory.Relevance == nil || loaded.Memory.Relevance.Provider != "groq" {
		t.Fatalf("memory relevance = %+v, want untouched", loaded.Memory.Relevance)
	}
	if loaded.Permission.JudgeProvider != "" || loaded.Permission.JudgeModel != "" {
		t.Fatalf("permission = %+v, want cleared judge", loaded.Permission)
	}
}

func TestLogoutClearsCacheAndPublishesRemovedEvent(t *testing.T) {
	newTestCLI(t)
	seedLogoutConfig(t)

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	store, err := cache.CacheModule(cfg.Cache)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("openai", []byte(`[{"id":"gpt-4o"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("decision:openai", []byte(`[{"id":"o4-mini"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("anthropic", []byte(`[{"id":"claude"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	bus := event.New()
	removed := make(chan string, 1)
	if err := bus.Subscribe(event.TopicProviderRemoved, func(name string) { removed <- name }); err != nil {
		t.Fatal(err)
	}
	c := &CLI{bus: bus, log: testLogger()}

	if err := c.runLogout(&bytes.Buffer{}, "openai", nil); err != nil {
		t.Fatal(err)
	}

	select {
	case name := <-removed:
		if name != "openai" {
			t.Fatalf("removed = %q, want openai", name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("provider.removed event not published")
	}

	store, err = cache.CacheModule(cfg.Cache)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Get("openai"); !errors.Is(err, cache.ErrNotFound) {
		t.Fatalf("openai cache err = %v, want not found", err)
	}
	if _, err := store.Get("decision:openai"); !errors.Is(err, cache.ErrNotFound) {
		t.Fatalf("decision:openai cache err = %v, want not found", err)
	}
	if _, err := store.Get("anthropic"); err != nil {
		t.Fatalf("anthropic cache err = %v, want kept", err)
	}
}

func TestLogoutNoLoggedInProviders(t *testing.T) {
	newTestCLI(t)
	cfg := config.DefaultConfig()
	cfg.Cache.Driver = "json"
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
	if _, ok := cfg.LLMProvider("openai"); ok {
		t.Fatalf("openai provider still present: %+v", cfg.Providers)
	}
}
