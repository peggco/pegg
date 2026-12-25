package orchestrator

import (
	"context"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/builtin/middlewares"
	"github.com/peggco/pegg/internal/llm"
)

type modeTestProvider struct {
	reqs []*llm.Request
}

func (p *modeTestProvider) Name() string { return "mode-test" }

func (p *modeTestProvider) Chat(_ context.Context, req *llm.Request) (*llm.Response, error) {
	cp := *req
	cp.Messages = append([]llm.Message(nil), req.Messages...)
	p.reqs = append(p.reqs, &cp)
	return &llm.Response{Choices: []llm.Choice{{Message: &llm.Message{Role: llm.RoleAssistant, Content: "ok"}}}}, nil
}

func (p *modeTestProvider) ChatStream(_ context.Context, _ *llm.Request, _ llm.StreamHandler) error {
	return nil
}

func (p *modeTestProvider) ListModels(context.Context) ([]llm.Model, error) { return nil, nil }

func requestContains(req *llm.Request, text string) bool {
	if req == nil {
		return false
	}
	for _, msg := range req.Messages {
		if strings.Contains(llm.MessageText(msg), text) {
			return true
		}
	}
	return false
}

func TestModeSwitchReplacesPlanReminderWithBuildDirective(t *testing.T) {
	fs := newTestFS(t)
	middlewares.Create(fs, middlewares.Deps{})
	a, err := newOrchestratorAgent(fs)
	if err != nil {
		t.Fatal(err)
	}
	a.ToolNames = nil
	prov := &modeTestProvider{}
	a.SetModelProvider(llm.Model{ID: "test-model"}, prov)

	a.SetMode(agent.ModePlan)
	if _, err := a.Run(context.Background(), "plan this"); err != nil {
		t.Fatal(err)
	}
	if len(prov.reqs) != 1 || !requestContains(prov.reqs[0], "Plan Mode - System Reminder") {
		t.Fatalf("plan request missing reminder: %+v", prov.reqs)
	}
	if !strings.Contains(a.SystemPrompt, "In build mode, implement") {
		t.Fatalf("orchestrator prompt must describe build mode behavior")
	}

	a.SetMode(agent.ModeBuild)
	if _, err := a.Run(context.Background(), "implement this"); err != nil {
		t.Fatal(err)
	}
	if len(prov.reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(prov.reqs))
	}
	buildReq := prov.reqs[1]
	if requestContains(buildReq, "Plan Mode - System Reminder") {
		t.Fatalf("build request still includes the plan-mode reminder")
	}
	if !requestContains(buildReq, "Build mode is active") {
		t.Fatalf("build request missing build-mode directive")
	}
	if _, err := fs.Write("main.go", []byte("package main\n")); err != nil {
		t.Fatalf("writes must work in build mode: %v", err)
	}
}
