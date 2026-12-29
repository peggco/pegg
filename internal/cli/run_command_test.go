package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/builtin/commands"
	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

func resetCommandsWithBuiltins(t *testing.T) {
	t.Helper()
	command.Reset()
	t.Cleanup(command.Reset)
	if err := commands.Create(); err != nil {
		t.Fatalf("create builtin commands: %v", err)
	}
}

func TestChatInterceptsSlashCommand(t *testing.T) {
	resetCommandsWithBuiltins(t)
	c, _, _ := newRunTestCLI(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.sessions.Create(session.CreateOptions{
		Title:      "Old title",
		Provider:   "runprov",
		Model:      "m1",
		ProjectDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.sessions.AppendMessage(s.ID, llm.UserMessage("old question")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.sessions.AppendMessage(s.ID, llm.AssistantMessage("old answer")); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	c.root.SetIn(strings.NewReader("/rename Chat Title\nhello\nexit\n"))
	if err := c.Execute([]string{"run", "--chat", "--session", s.ID}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	for _, want := range []string{
		"> /rename Chat Title",
		"Session renamed to Chat Title",
		"> hello",
		"Hello world",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %q", want, out)
		}
	}
	if strings.Count(out, "Running orchestrator") != 1 {
		t.Fatalf("expected only the hello turn to run: %q", out)
	}
	got, err := c.sessions.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Chat Title" {
		t.Fatalf("session title = %q, want Chat Title", got.Title)
	}
	msgs, err := c.sessions.Messages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("messages = %d, want 4 (old pair + hello user/assistant)", len(msgs))
	}
}

func TestRunInterceptsSlashCommand(t *testing.T) {
	resetCommandsWithBuiltins(t)
	c, _, _ := newRunTestCLI(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.sessions.Create(session.CreateOptions{
		Title:      "Old title",
		Provider:   "runprov",
		Model:      "m1",
		ProjectDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"run", "--session", s.ID, "/rename Headless Title"}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "Session renamed to Headless Title") {
		t.Fatalf("output missing rename notice: %q", out)
	}
	if strings.Contains(out, "Running orchestrator") {
		t.Fatalf("command must not start an agent run: %q", out)
	}
	got, err := c.sessions.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Headless Title" {
		t.Fatalf("session title = %q, want Headless Title", got.Title)
	}
	msgs, err := c.sessions.Messages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %d, want 0", len(msgs))
	}
}

func TestRunUsageCommandPrintsCardSummary(t *testing.T) {
	resetCommandsWithBuiltins(t)
	c, _, _ := newRunTestCLI(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.sessions.Create(session.CreateOptions{
		Title:      "Usage session",
		Provider:   "runprov",
		Model:      "m1",
		ProjectDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.sessions.AccumulateUsage(s.ID, llm.Usage{
		PromptTokens:     1200,
		CompletionTokens: 800,
		TotalTokens:      2000,
		Cost:             0.0123,
	}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"run", "--session", s.ID, "/usage"}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	for _, want := range []string{
		"Usage · runprov/m1",
		"Context  2.0K",
		"Input    1.2K · Output 800 · Total 2.0K",
		"Cost     $0.0123",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %q", want, out)
		}
	}
	if strings.Contains(out, "Running orchestrator") {
		t.Fatalf("usage command must not start an agent run: %q", out)
	}
	msgs, err := c.sessions.Messages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %d, want 0", len(msgs))
	}
}

func TestRunSlashCommandErrorPrinted(t *testing.T) {
	resetCommandsWithBuiltins(t)
	c, _, _ := newRunTestCLI(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.sessions.Create(session.CreateOptions{
		Title:      "Old title",
		Provider:   "runprov",
		Model:      "m1",
		ProjectDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	c.root.SetOut(&buf)
	if err := c.Execute([]string{"run", "--session", s.ID, "/rename"}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "/rename <new title>") {
		t.Fatalf("output missing usage error: %q", out)
	}
	if strings.Contains(out, "Running orchestrator") {
		t.Fatalf("failed command must not start an agent run: %q", out)
	}
	got, err := c.sessions.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Old title" {
		t.Fatalf("session title = %q, want unchanged", got.Title)
	}
	msgs, err := c.sessions.Messages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %d, want 0", len(msgs))
	}
}
