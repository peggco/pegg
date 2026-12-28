//go:build e2e

package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/e2e/harness"
	"github.com/peggco/pegg/internal/lsp"
	"github.com/peggco/pegg/internal/memory"
)

func TestMCPIntegration(t *testing.T) {
	ws := newWorkspace(t, func(cfg *config.Config) {
		fixture := harness.FixtureBinPath(t)
		cfg.MCPServers = map[string]config.MCPServerConfig{
			fixtures.MCPServerName: {
				Type:    "stdio",
				Command: fixture,
				Args:    []string{"mock-mcp"},
			},
		}
	})
	out := runScenario(t, ws, fixtures.ModelMCP, "call the mock mcp tool")
	assertContains(t, "e2e-mcp output", out, fixtures.MCPOutput, "E2E mcp result:")
}

func TestLSPIntegration(t *testing.T) {
	markerDir := t.TempDir()
	marker := filepath.Join(markerDir, "lsp-shutdown.marker")
	t.Setenv("PEGG_E2E_LSP_MARKER", marker)

	ws := newWorkspace(t, func(cfg *config.Config) {
		fixture := harness.FixtureBinPath(t)
		if cfg.LanguageServers == nil {
			cfg.LanguageServers = map[string]config.LanguageServerConfig{}
		}
		disabled := false
		for name := range lsp.Registered() {
			cfg.LanguageServers[name] = config.LanguageServerConfig{Enabled: &disabled}
		}
		cfg.LanguageServers["mock"] = config.LanguageServerConfig{
			Command:      fixture,
			Args:         []string{"mock-lsp"},
			FileTypes:    []string{"go"},
			RootMarkers:  []string{"go.mod"},
			IdleMessages: 2,
		}
	})
	out := runScenario(t, ws, fixtures.ModelLSP, "write the lsp probe")
	assertContains(t, "e2e-lsp output", out, "e2e fake diagnostic", "E2E lsp complete")
	if got := ws.ReadFile(fixtures.LSPProbeFileName); got != fixtures.LSPProbeContent {
		t.Fatalf("%s = %q, want %q", fixtures.LSPProbeFileName, got, fixtures.LSPProbeContent)
	}
	waitFor(t, 5*time.Second, "lsp shutdown marker", func() bool {
		data, err := os.ReadFile(marker)
		return err == nil && strings.Contains(string(data), "shutdown")
	})
}

func TestDecisionJudgeAllowAndDeny(t *testing.T) {
	for _, tc := range []struct {
		name    string
		model   string
		allow   bool
		maxWait time.Duration
	}{
		{name: "allow", model: fixtures.ModelDecisionAllow, allow: true},
		{name: "deny", model: fixtures.ModelDecisionDeny, allow: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t, func(cfg *config.Config) {
				cfg.Permission = &config.PermissionConfig{
					Default:       "allow",
					JudgeProvider: "e2e",
					JudgeModel:    tc.model,
					Rules:         map[string]string{"bash": "semi-judge"},
				}
			})
			out := runScenario(t, ws, fixtures.ModelPermission, "write the permission probe")
			file := ws.Path(fixtures.PermissionProbeFileName)
			if tc.allow {
				waitFor(t, 2*time.Second, "judge-approved file", func() bool {
					data, err := os.ReadFile(file)
					return err == nil && strings.Contains(string(data), fixtures.PermissionOutput)
				})
				assertContains(t, "judge allow output", out, "E2E permission output:")
			} else {
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatalf("judge-denied call wrote %s (err=%v)", file, err)
				}
				assertContains(t, "judge deny output", out, "permission denied")
			}
		})
	}
}

func TestSmartRouterUsesDecisionModel(t *testing.T) {
	ws := newInProcessWorkspace(t, func(cfg *config.Config) {
		cfg.SmartRouter = &config.SmartRouterConfig{
			Enabled:  true,
			Provider: "e2e",
			Model:    fixtures.ModelDecisionAllow,
			Agents:   map[string]config.RouterAgentConfig{},
		}
	})

	modelsOut := runCLI(t, ws, "models")
	assertContains(t, "models with router", modelsOut, "Smart Router", fixtures.ModelTools)
	assertNotContains(t, "models with router decision filter", modelsOut, fixtures.ModelDecisionAllow)

	ws.Server.ResetRequests()
	out := runCLIInput(t, ws, "e2e-answer\n", "run", "--model", "smart-router", "route this task")
	assertContains(t, "smart router run output", out, "E2E ask answer:", "e2e-answer")

	var decisionReqs, chatReqs []fixtures.RequestRecord
	for _, req := range ws.Server.Requests() {
		switch req.Path {
		case "/decisions":
			decisionReqs = append(decisionReqs, req)
		case "/v1/chat/completions":
			chatReqs = append(chatReqs, req)
		}
	}
	if len(decisionReqs) == 0 {
		t.Fatal("smart router did not call /decisions")
	}
	decisionBody := string(decisionReqs[0].Body)
	assertContains(t, "router decision request", decisionBody, fixtures.ModelDecisionAllow, "best_model")
	if len(chatReqs) == 0 {
		t.Fatal("smart router run made no chat requests")
	}
	for _, req := range chatReqs {
		var payload struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(req.Body, &payload); err != nil {
			t.Fatalf("parse chat request: %v", err)
		}
		if payload.Model != fixtures.ModelAsk {
			t.Fatalf("routed model = %q, want %q (body=%s)", payload.Model, fixtures.ModelAsk, req.Body)
		}
	}
}

func TestMemoryEnabledStoresSummary(t *testing.T) {
	noConsolidate := false
	ws := newWorkspace(t, func(cfg *config.Config) {
		cfg.Memory = &config.MemoryConfig{
			Enabled:     true,
			Observer:    &config.ModelRef{Provider: "e2e", Model: fixtures.ModelEcho},
			Consolidate: &noConsolidate,
		}
	})
	base := startHTTPServer(t, ws)
	message := "remember this <summary><request>remember e2e</request><learned>memory works</learned><completed>stored</completed></summary>"
	status, body := httpJSON(t, "POST", base+"/api/run", nil, map[string]any{
		"message":  message,
		"provider": "e2e",
		"model":    fixtures.ModelEcho,
	})
	if status != 200 {
		t.Fatalf("memory run status = %d: %s", status, body)
	}
	var runRes struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal(body, &runRes); err != nil {
		t.Fatalf("parse memory run: %v (%s)", err, body)
	}
	assertContains(t, "memory run output", runRes.Output, "E2E echo:")

	memoryRoot := ws.Path(config.ProjectConfigDirName)
	waitFor(t, 10*time.Second, "memory summary stored", func() bool {
		count, _, _ := memory.ReadStats(memoryRoot)
		return count >= 1
	})
	count, lastDate, lastFile := memory.ReadStats(memoryRoot)
	if count < 1 || lastDate == "" || lastFile == "" {
		t.Fatalf("memory ReadStats = %d/%q/%q", count, lastDate, lastFile)
	}
	indexData, err := os.ReadFile(filepath.Join(memoryRoot, "memory", "index.md"))
	if err != nil {
		t.Fatalf("read memory index: %v", err)
	}
	assertContains(t, "memory index", string(indexData), "sum-", "Session summary")
	dailyData, err := os.ReadFile(filepath.Join(memoryRoot, "memory", "sessions", lastFile))
	if err != nil {
		t.Fatalf("read memory session file %s: %v", lastFile, err)
	}
	assertContains(t, "memory session block", string(dailyData), "request: remember e2e", "memory works")
	globalDir := filepath.Join(ws.Home, config.GlobalConfigDirName, "memory")
	if info, err := os.Stat(globalDir); err != nil || !info.IsDir() {
		t.Fatalf("global memory dir %s: %v", globalDir, err)
	}
}

func TestCompactionLowThresholdCompletes(t *testing.T) {
	ws := newWorkspace(t, func(cfg *config.Config) {
		cfg.Compaction = &config.CompactionConfig{
			Enabled:            true,
			Strategy:           []string{"sliding-window"},
			Threshold:          0.0001,
			MaxMessages:        1,
			MaxToolOutputChars: 4000,
		}
	})
	out := runScenario(t, ws, fixtures.ModelTools, "read the probe for compaction")
	assertContains(t, "compacted run output", out, "Context compacted", "sliding-window", "E2E tools read:", fixtures.ProbeContent)
}
