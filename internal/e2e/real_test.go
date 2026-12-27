//go:build e2e

package e2e_test

import (
	"os"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func TestRealProviderSmoke(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv("PEGG_E2E_REAL_LLM_URL"))
	model := strings.TrimSpace(os.Getenv("PEGG_E2E_REAL_LLM_MODEL"))
	apiKey := strings.TrimSpace(os.Getenv("PEGG_E2E_REAL_LLM_API_KEY"))
	if baseURL == "" || model == "" || apiKey == "" {
		t.Skip("set PEGG_E2E_REAL_LLM_URL, PEGG_E2E_REAL_LLM_MODEL and PEGG_E2E_REAL_LLM_API_KEY to run the real-provider smoke")
	}
	baseURL = strings.TrimRight(baseURL, "/")
	ws := newWorkspace(t, func(cfg *config.Config) {
		cfg.Providers = []config.LLMConfig{{
			Provider: "real",
			Driver:   "openai",
			BaseURL:  baseURL,
			APIKey:   apiKey,
			Models: []config.Model{{
				ID:   model,
				Name: model,
				Config: &config.ModelConfig{
					BaseURL:  baseURL,
					ToolCall: true,
				},
			}},
		}}
	})
	stdout, stderr, code := ws.Run(t, "run", "--provider", "real", "--model", model, "Reply with OK")
	if code != 0 {
		t.Fatalf("real provider run exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if strings.TrimSpace(stdout+stderr) == "" {
		t.Fatal("real provider run produced empty output")
	}
}
