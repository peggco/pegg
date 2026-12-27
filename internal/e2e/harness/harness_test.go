package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
)

func loadWorkspaceConfig(t *testing.T, ws *Workspace) *config.Config {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ws.Home, config.GlobalConfigDirName, config.GlobalConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	var cfg config.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return &cfg
}

func TestWorkspaceWithEnvURL(t *testing.T) {
	t.Setenv("PEGG_E2E_LLM_URL", "http://127.0.0.1:19999/")
	ws := NewWorkspace(t)
	if ws.Server != nil {
		t.Fatal("Server should be nil when PEGG_E2E_LLM_URL is set")
	}
	if ws.URL != "http://127.0.0.1:19999" {
		t.Fatalf("URL = %q", ws.URL)
	}
	if ws.ChatURL() != "http://127.0.0.1:19999/v1" {
		t.Fatalf("ChatURL = %q", ws.ChatURL())
	}
	if ws.DecisionURL() != "http://127.0.0.1:19999/decisions" {
		t.Fatalf("DecisionURL = %q", ws.DecisionURL())
	}
	if got := ws.ReadFile(fixtures.ProbeFileName); got != fixtures.ProbeContent {
		t.Fatalf("probe.txt = %q", got)
	}
	if ws.Root == ws.Home {
		t.Fatal("workspace root and home must differ")
	}

	cfg := loadWorkspaceConfig(t, ws)
	if len(cfg.Providers) != 1 || cfg.Providers[0].Provider != "e2e" || cfg.Providers[0].Driver != "openai" {
		t.Fatalf("providers = %+v", cfg.Providers)
	}
	if cfg.Providers[0].BaseURL != "http://127.0.0.1:19999/v1" {
		t.Fatalf("provider base_url = %q", cfg.Providers[0].BaseURL)
	}
	if len(cfg.Providers[0].Models) != len(fixtures.ModelNames()) {
		t.Fatalf("provider models = %d, want %d", len(cfg.Providers[0].Models), len(fixtures.ModelNames()))
	}
	if cfg.Permission == nil || cfg.Permission.Default != "allow" {
		t.Fatalf("permission = %+v", cfg.Permission)
	}
	if cfg.Scheduler.Enabled || cfg.Plugins.Enabled || cfg.Connect.Enabled || cfg.Notification.Enabled {
		t.Fatalf("optional subsystems should be disabled: scheduler=%v plugins=%v connect=%v notifications=%v",
			cfg.Scheduler.Enabled, cfg.Plugins.Enabled, cfg.Connect.Enabled, cfg.Notification.Enabled)
	}
	if cfg.Logger.Driver != "console" || cfg.Logger.Level != "error" {
		t.Fatalf("logger = %+v", cfg.Logger)
	}
	if cfg.Cache.Driver != "sqlite" || cfg.Session.Driver != "sqlite" {
		t.Fatalf("cache/session = %+v / %+v", cfg.Cache, cfg.Session)
	}

	env := ws.Env("PEGG_EXTRA_TEST=1")
	envMap := map[string]string{}
	for _, kv := range env {
		if i := strings.IndexByte(kv, '='); i > 0 {
			envMap[kv[:i]] = kv[i+1:]
		}
	}
	if envMap["HOME"] != ws.Home {
		t.Fatalf("HOME = %q, want %q", envMap["HOME"], ws.Home)
	}
	if envMap["PEGG_SCHEDULER"] != "0" {
		t.Fatalf("PEGG_SCHEDULER = %q", envMap["PEGG_SCHEDULER"])
	}
	if envMap["PEGG_EXTRA_TEST"] != "1" {
		t.Fatalf("extra env missing: %q", envMap["PEGG_EXTRA_TEST"])
	}

	ws2 := SetupWorkspace(t, func(c *config.Config) {
		c.Permission = &config.PermissionConfig{Default: "ask"}
	})
	if cfg2 := loadWorkspaceConfig(t, ws2); cfg2.Permission == nil || cfg2.Permission.Default != "ask" {
		t.Fatalf("mutated permission = %+v", cfg2.Permission)
	}
}

func TestWorkspaceInProcessServer(t *testing.T) {
	t.Setenv("PEGG_E2E_LLM_URL", "")
	ws := NewWorkspace(t)
	if ws.Server == nil {
		t.Fatal("Server should be started in-process")
	}
	resp, err := http.Get(ws.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}
}
