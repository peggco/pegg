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
)

func TestCLIToolsSessionPersistence(t *testing.T) {
	ws := newWorkspace(t, nil)
	out := runScenario(t, ws, fixtures.ModelTools, "read the probe")
	assertContains(t, "e2e-tools output", out, fixtures.ProbeContent, "E2E tools read:")

	list := cliSessionList(t, ws)
	id := sessionIDFromList(t, list)
	assertContains(t, "sessions list", list, id)

	show := runCLI(t, ws, "sessions", "show", id)
	assertContains(t, "sessions show", show, fixtures.ProbeContent, "assistant", "tool")

	msgs := sessionMessages(t, ws, id)
	text := messagesText(msgs)
	assertContains(t, "persisted messages", text, fixtures.ProbeContent, "E2E tools read:")
}

func TestCLIToolScenarios(t *testing.T) {
	t.Run("edit", func(t *testing.T) {
		ws := newWorkspace(t, nil)
		out := runScenario(t, ws, fixtures.ModelEdit, "write the e2e file")
		assertContains(t, "e2e-edit output", out, "E2E edit complete")
		if got := ws.ReadFile(fixtures.EditedFileName); got != fixtures.EditedContent {
			t.Fatalf("%s = %q, want %q", fixtures.EditedFileName, got, fixtures.EditedContent)
		}
	})

	t.Run("shell", func(t *testing.T) {
		ws := newWorkspace(t, nil)
		out := runScenario(t, ws, fixtures.ModelShell, "run the shell marker")
		assertContains(t, "e2e-shell output", out, fixtures.ShellOutput, "E2E shell output:")
	})

	t.Run("full-tools", func(t *testing.T) {
		ws := newWorkspace(t, nil)
		out := runScenario(t, ws, fixtures.ModelFullTools, "exercise every tool")
		if got := ws.ReadFile(fixtures.FullToolsFile); got != fixtures.FullToolsContent {
			t.Fatalf("%s = %q, want %q", fixtures.FullToolsFile, got, fixtures.FullToolsContent)
		}
		assertContains(t, "e2e-full-tools output", out,
			"tool todowrite", "tool glob", "tool grep", "tool read", "tool write", "tool bash", "tool loadskill",
			fixtures.FullToolsBashOutput, "E2E skill marker", "E2E full tools complete")
	})
}

func TestCLIStdinPrompt(t *testing.T) {
	ws := newWorkspace(t, nil)
	out := runCLIInput(t, ws, "stdin prompt works\n")
	assertContains(t, "stdin prompt output", out, "E2E echo: stdin prompt works")
}

func TestCLIErrorRetry(t *testing.T) {
	ws := newInProcessWorkspace(t, nil)
	out := runScenario(t, ws, fixtures.ModelError, "retry this")
	assertContains(t, "e2e-error output", out, fixtures.RetrySuccessText)

	var chat []fixtures.RequestRecord
	for _, req := range ws.Server.Requests() {
		if req.Path == "/v1/chat/completions" {
			chat = append(chat, req)
		}
	}
	if len(chat) < 2 {
		t.Fatalf("recorded %d chat requests, want at least 2 retry attempts", len(chat))
	}
	var body struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(chat[0].Body, &body); err != nil {
		t.Fatalf("parse chat request: %v", err)
	}
	if body.Model != fixtures.ModelError {
		t.Fatalf("chat model = %q, want %q", body.Model, fixtures.ModelError)
	}
}

func TestCLISmokeCommands(t *testing.T) {
	ws := newWorkspace(t, func(cfg *config.Config) {
		fixture := harness.FixtureBinPath(t)
		cfg.MCPServers = map[string]config.MCPServerConfig{
			fixtures.MCPServerName: {Type: "stdio", Command: fixture, Args: []string{"mock-mcp"}},
		}
		cfg.LanguageServers = map[string]config.LanguageServerConfig{
			"mock": {
				Command:     fixture,
				Args:        []string{"mock-lsp"},
				FileTypes:   []string{"go"},
				RootMarkers: []string{"go.mod"},
			},
		}
	})

	version := runCLI(t, ws, "version")
	assertContains(t, "version", version, "pegg version", config.AppVersion)

	models := runCLI(t, ws, "models")
	assertContains(t, "models", models, "["+"e2e"+"]")
	for _, scenario := range scenarioModels() {
		assertContains(t, "models", models, scenario)
	}
	for _, excluded := range fixtures.ModelNames()[len(scenarioModels()):] {
		assertNotContains(t, "models decision filter", models, excluded)
	}

	configOut := runCLI(t, ws, "config", "show")
	assertContains(t, "config show", configOut, config.GlobalConfigFileName, `"providers"`, fixtures.ModelTools, "****")

	lspOut := runCLI(t, ws, "lsp", "list")
	assertContains(t, "lsp list", lspOut, "mock", "mock-lsp", "go")

	mcpOut := runCLI(t, ws, "mcp", "list")
	assertContains(t, "mcp list", mcpOut, "mock", "mock-mcp")

	skillsOut := runCLI(t, ws, "skills", "list")
	assertContains(t, "skills list", skillsOut, "e2e-skill")

	sessionsOut := runCLI(t, ws, "sessions", "list")
	assertContains(t, "sessions list", sessionsOut, "no sessions found")
}

func TestCLISessionCommands(t *testing.T) {
	ws := newWorkspace(t, nil)
	runScenario(t, ws, fixtures.ModelEcho, "cli session lifecycle")
	list := cliSessionList(t, ws)
	id := sessionIDFromList(t, list)
	assertContains(t, "sessions list", list, id, "e2e-echo")

	show := runCLI(t, ws, "sessions", "show", id)
	assertContains(t, "sessions show", show, id, "cli session lifecycle", "E2E echo: cli session lifecycle")

	stdout, stderr, code := ws.Run(t, "sessions", "cancel", id)
	if code == 0 {
		t.Fatalf("sessions cancel on idle session unexpectedly succeeded:\n%s\n%s", stdout, stderr)
	}
	assertContains(t, "sessions cancel idle", stdout+stderr, "not running")

	all := runCLI(t, ws, "sessions", "list", "--all")
	assertContains(t, "sessions list --all", all, id)
}

func TestCLIProjectContext(t *testing.T) {
	ws := newInProcessWorkspace(t, nil)
	out := runScenario(t, ws, fixtures.ModelEcho, "use /e2e-skill please")
	assertContains(t, "context output", out, "E2E echo: use /e2e-skill please")

	var chatBodies []string
	sawModels := false
	for _, req := range ws.Server.Requests() {
		switch req.Path {
		case "/v1/models":
			sawModels = true
		case "/v1/chat/completions":
			chatBodies = append(chatBodies, string(req.Body))
		}
	}
	if !sawModels {
		t.Fatal("expected /v1/models request during provider sync")
	}
	if len(chatBodies) == 0 {
		t.Fatal("expected at least one chat completion request")
	}
	joined := strings.Join(chatBodies, "\n")
	assertContains(t, "recorded chat requests", joined,
		"E2E agents marker",
		"E2E rule marker",
		"E2E skill marker",
		"e2e-skill",
	)
}

func TestCLIChangeJournalRecordsEdit(t *testing.T) {
	ws := newWorkspace(t, nil)
	runScenario(t, ws, fixtures.ModelEdit, "write the e2e file")
	if _, err := os.Stat(ws.Path(fixtures.EditedFileName)); err != nil {
		t.Fatalf("edited file missing: %v", err)
	}
	journalRoot := filepath.Join(ws.Home, config.GlobalConfigDirName, "changejournal")
	patterns := []string{
		filepath.Join(journalRoot, "*", "sessions", "*.json"),
		filepath.Join(journalRoot, "*", "sessions", "*", "journal.log"),
	}
	var found bool
	waitFor(t, 5*time.Second, "change journal session file", func() bool {
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(pattern)
			for _, path := range matches {
				data, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				if strings.Contains(string(data), fixtures.EditedFileName) && strings.Contains(string(data), `"tracked":true`) {
					found = true
					return true
				}
			}
		}
		return false
	})
	if !found {
		t.Fatal("change journal did not record tracked edit")
	}
}
