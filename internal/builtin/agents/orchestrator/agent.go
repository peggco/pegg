package orchestrator

import (
	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/agents"
	_ "github.com/peggco/pegg/internal/builtin/middlewares"
	"github.com/peggco/pegg/internal/builtin/tools/file"
	"github.com/peggco/pegg/internal/builtin/tools/plan"
	"github.com/peggco/pegg/internal/vfs"
)

func Register(fs *vfs.VFS) error {
	return agents.Register(func() (*agent.Agent, error) {
		return newOrchestratorAgent(fs)
	})
}

const (
	agentTemperature   = 0.2
	agentTopP          = 0.9
	agentMaxTokens     = 0
	agentMaxIterations = agent.UnlimitedIterations
)

func newOrchestratorAgent(fs *vfs.VFS) (*agent.Agent, error) {
	main := agent.New("orchestrator",
		agent.WithDescription("Coordinator agent that delegates work to specialized subagents and tracks progress with todos. Rarely needed as a subagent_type; prefer the specialized agents directly."),
		agent.WithSystemPromptFn(func(providerID, modelID string) string {
			sys, err := generateOrchestratorPrompt(providerID, modelID)
			if err != nil {
				return ""
			}
			return sys
		}),
		agent.WithTools(file.Tools(fs)...),
		agent.WithToolNames("askuserquestion", "bash", "sendfile", "task", "taskstatus", "todoread", "todowrite", "webfetch", "websearch", "searchskill", "loadskill", "enterplanmode", "exitplanmode", "mem-search", "mem-read", "schedule"),
		agent.WithMiddlewareNames("loop-detector", "retry", "stall", "permission", "compaction"),
		agent.WithTemperature(agentTemperature),
		agent.WithTopP(agentTopP),
		agent.WithMaxTokens(agentMaxTokens),
		agent.WithMaxIterations(agentMaxIterations),
		agent.WithModeController(func(a *agent.Agent, m agent.Mode) {
			plan.ApplyMode(a, fs, m)
		}),
		agent.WithModePrompt(func(m agent.Mode) string {
			if m == agent.ModeBuild {
				return "Build mode is active. Implement the user's request directly with the available tools: edit files, run commands and tests, and report what changed. Do not write a plan, call plan tools, or stop to wait for approval."
			}
			return ""
		}),
	)

	return main, nil
}
