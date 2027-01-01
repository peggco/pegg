package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
)

const (
	AgentsFile            = "AGENTS.md"
	AgentsContent         = "# E2E test workspace\n\nE2E agents marker\n"
	RuleFile              = ".pegg/rules/e2e-rule.md"
	RuleContent           = "E2E rule marker\n"
	SkillFile             = ".pegg/skills/e2e-skill/SKILL.md"
	SkillContent          = "---\nname: e2e-skill\ndescription: E2E test skill\nwhen_to_use: Use during E2E tests\n---\n\n# E2E Test Skill\n\nE2E skill marker\n"
	DefaultCommandTimeout = 60 * time.Second
)

var (
	binaryOnce  sync.Once
	binaryPath  string
	binaryErr   error
	fixtureOnce sync.Once
	fixturePath string
	fixtureErr  error
)

func moduleRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func binaryName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func buildBinary(pkg, name string) (string, error) {
	dir, err := os.MkdirTemp("", "pegg-e2e-"+name+"-")
	if err != nil {
		return "", err
	}
	out := filepath.Join(dir, binaryName(name))
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = moduleRoot()
	combined, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("go build %s: %w: %s", pkg, err, strings.TrimSpace(string(combined)))
	}
	return out, nil
}

func BinaryPath(t testing.TB) string {
	t.Helper()
	if p := strings.TrimSpace(os.Getenv("PEGG_TEST_BINARY")); p != "" {
		return p
	}
	binaryOnce.Do(func() {
		binaryPath, binaryErr = buildBinary("./cmd/pegg", "pegg")
	})
	if binaryErr != nil {
		t.Fatalf("harness: build pegg binary: %v", binaryErr)
	}
	return binaryPath
}

func FixtureBinPath(t testing.TB) string {
	t.Helper()
	if p := strings.TrimSpace(os.Getenv("PEGG_E2E_FIXTURE_BIN")); p != "" {
		return p
	}
	fixtureOnce.Do(func() {
		fixturePath, fixtureErr = buildBinary("./internal/e2e/fixtures/cmd/pegg-e2e-fixture", "pegg-e2e-fixture")
	})
	if fixtureErr != nil {
		t.Fatalf("harness: build fixture binary: %v", fixtureErr)
	}
	return fixturePath
}

type Workspace struct {
	Root   string
	Home   string
	URL    string
	Server *fixtures.Server

	t testing.TB
}

func NewWorkspace(t testing.TB) *Workspace {
	t.Helper()
	ws := &Workspace{
		Root: t.TempDir(),
		Home: t.TempDir(),
		t:    t,
	}
	if u := strings.TrimSpace(os.Getenv("PEGG_E2E_LLM_URL")); u != "" {
		ws.URL = strings.TrimRight(u, "/")
	} else {
		srv := fixtures.NewServer()
		ws.Server = srv
		ws.URL = strings.TrimRight(srv.URL(), "/")
		t.Cleanup(srv.Close)
	}

	ws.writeBaseFixtures()
	ws.SetDefaultConfig()
	return ws
}

func SetupWorkspace(t testing.TB, mutate func(*config.Config)) *Workspace {
	t.Helper()
	ws := NewWorkspace(t)
	cfg := ws.BaseConfig()
	if mutate != nil {
		mutate(cfg)
	}
	ws.WriteConfig(cfg)
	return ws
}

func (w *Workspace) writeBaseFixtures() {
	w.WriteFile(fixtures.ProbeFileName, fixtures.ProbeContent)
	w.WriteFile("go.mod", "module e2e-workspace\n\ngo 1.22\n")
	w.WriteFile("main.go", "package main\n\nfunc main() {}\n")
	w.WriteFile(AgentsFile, AgentsContent)
	w.WriteFile(RuleFile, RuleContent)
	w.WriteFile(SkillFile, SkillContent)
}

func (w *Workspace) ChatURL() string {
	return strings.TrimRight(w.URL, "/") + "/v1"
}

func (w *Workspace) DecisionURL() string {
	return strings.TrimRight(w.URL, "/") + "/decisions"
}

func (w *Workspace) modelConfigs() []config.Model {
	names := fixtures.ModelNames()
	out := make([]config.Model, 0, len(names))
	for _, id := range names {
		model := config.Model{ID: id, Name: id, Object: "model"}
		if strings.Contains(strings.ToLower(id), "decision") {
			model.Config = &config.ModelConfig{BaseURL: w.DecisionURL()}
		} else {
			model.Config = &config.ModelConfig{BaseURL: w.ChatURL(), ToolCall: true, SupportsReasoning: true}
		}
		out = append(out, model)
	}
	return out
}

func (w *Workspace) BaseConfig() *config.Config {
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{
		{
			Provider: "e2e",
			Driver:   "openai",
			BaseURL:  w.ChatURL(),
			APIKey:   "e2e",
			Models:   w.modelConfigs(),
		},
	}
	cfg.Logger = config.LoggerConfig{Driver: "console", Level: "error"}
	cfg.Cache = config.CacheConfig{Driver: "sqlite"}
	cfg.Session = config.SessionConfig{Driver: "sqlite"}
	cfg.Notification = config.NotificationConfig{Enabled: false}
	cfg.Plugins = config.PluginConfig{Enabled: false}
	if cfg.Connect == nil {
		cfg.Connect = &config.ConnectConfig{}
	}
	cfg.Connect.Enabled = false
	if cfg.Scheduler == nil {
		cfg.Scheduler = &config.SchedulerConfig{}
	}
	cfg.Scheduler.Enabled = false
	if cfg.Memory == nil {
		cfg.Memory = &config.MemoryConfig{}
	}
	cfg.Memory.Enabled = false
	if cfg.SmartRouter == nil {
		cfg.SmartRouter = &config.SmartRouterConfig{}
	}
	cfg.SmartRouter.Enabled = false
	if cfg.SmartRouter.Agents == nil {
		cfg.SmartRouter.Agents = map[string]config.RouterAgentConfig{}
	}
	cfg.Permission = &config.PermissionConfig{
		Default: "allow",
		Rules:   map[string]string{},
	}
	cfg.Onboarding = &config.OnboardingConfig{ProviderSetupDismissed: true}
	return cfg
}

func (w *Workspace) SetDefaultConfig() {
	w.WriteConfig(w.BaseConfig())
}

func (w *Workspace) WriteConfig(cfg *config.Config) {
	w.t.Helper()
	if cfg == nil {
		cfg = w.BaseConfig()
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		w.t.Fatalf("harness: marshal config: %v", err)
	}
	path := filepath.Join(w.Home, config.GlobalConfigDirName, config.GlobalConfigFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatalf("harness: create config dir: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		w.t.Fatalf("harness: write config: %v", err)
	}
}

func (w *Workspace) Path(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(w.Root, filepath.FromSlash(rel))
}

func (w *Workspace) WriteFile(rel, content string) {
	w.t.Helper()
	path := w.Path(rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatalf("harness: create dir for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatalf("harness: write %s: %v", rel, err)
	}
}

func (w *Workspace) ReadFile(rel string) string {
	w.t.Helper()
	data, err := os.ReadFile(w.Path(rel))
	if err != nil {
		w.t.Fatalf("harness: read %s: %v", rel, err)
	}
	return string(data)
}

func (w *Workspace) Env(extra ...string) []string {
	env := make(map[string]string, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			env[kv[:i]] = kv[i+1:]
		}
	}
	env["HOME"] = w.Home
	env["USERPROFILE"] = w.Home
	env["PEGG_SCHEDULER"] = "0"
	env["PEGG_MODELS_DATA_URL"] = strings.TrimRight(w.URL, "/") + "/models-v2.json"
	for _, kv := range extra {
		if i := strings.IndexByte(kv, '='); i > 0 {
			env[kv[:i]] = kv[i+1:]
		}
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+env[k])
	}
	return out
}

func (w *Workspace) Run(t testing.TB, args ...string) (string, string, int) {
	t.Helper()
	return w.run(t, "", args...)
}

func (w *Workspace) RunInput(input string, args ...string) (string, string, int) {
	w.t.Helper()
	return w.run(w.t, input, args...)
}

func (w *Workspace) run(t testing.TB, input string, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), DefaultCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, BinaryPath(t), args...)
	cmd.Dir = w.Root
	cmd.Env = w.Env()
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	code := 0
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("harness: pegg %v timed out after %s\nstdout:\n%s\nstderr:\n%s",
				args, DefaultCommandTimeout, stdout.String(), stderr.String())
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("harness: run pegg %v: %v", args, err)
		}
	}
	return stdout.String(), stderr.String(), code
}
