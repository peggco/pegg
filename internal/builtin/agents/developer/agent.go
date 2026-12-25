package developer

import (
	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/agents"
	_ "github.com/peggco/pegg/internal/builtin/middlewares"
	"github.com/peggco/pegg/internal/builtin/tools/file"
	"github.com/peggco/pegg/internal/vfs"
)

func Register(fs *vfs.VFS) error {
	return agents.Register(func() (*agent.Agent, error) {
		return newDeveloperAgent(fs)
	})
}

const (
	agentTemperature   = 0.2
	agentTopP          = 0.9
	agentMaxTokens     = 0
	agentMaxIterations = agent.UnlimitedIterations
)

func newDeveloperAgent(fs *vfs.VFS) (*agent.Agent, error) {
	main := agent.New("developer",
		agent.WithDescription("Implementation agent. Writes and edits files, runs shell commands and tests, and verifies changes. Use for actually building, modifying, or fixing code and running checks."),
		agent.WithSystemPromptFn(func(providerID, modelID string) string {
			sys, err := generateDeveloperPrompt(providerID, modelID)
			if err != nil {
				return ""
			}
			return sys
		}),
		agent.WithTools(file.Tools(fs)...),
		agent.WithToolNames("bash", "webfetch", "websearch", "todoread", "todowrite", "mem-search", "mem-read"),
		agent.WithMiddlewareNames("loop-detector", "retry", "stall", "permission", "compaction"),
		agent.WithTemperature(agentTemperature),
		agent.WithTopP(agentTopP),
		agent.WithMaxTokens(agentMaxTokens),
		agent.WithMaxIterations(agentMaxIterations),
	)

	return main, nil
}
