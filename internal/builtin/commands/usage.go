package commands

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
	peggforever "github.com/peggco/pegg/internal/llm/providers/pegg-forever"
)

func usageCommand() command.Command {
	return command.Command{
		Name:            "usage",
		Description:     "Show token usage and context for the current session",
		Source:          "builtin",
		RequiresSession: true,
		AllowIdle:       true,
		AllowRunning:    true,
		Run: func(ctx context.Context, env command.Env, args string) (command.Result, error) {
			if env.SessionID == "" {
				return command.Result{}, command.ErrNoSession
			}
			if env.Sessions == nil {
				return command.Result{}, fmt.Errorf("command: session manager unavailable")
			}
			sess, err := env.Sessions.Get(env.SessionID)
			if err != nil {
				return command.Result{}, err
			}

			provider, model := sess.Provider, sess.Model
			window := 0
			if env.Agent != nil {
				if v := env.Agent.Model.MaxInputTokens(); v > 0 {
					window = v
				}
				if model == "" {
					model = env.Agent.Model.ID
				}
			}
			if window == 0 && env.ResolveModel != nil && model != "" {
				if resolved, err := env.ResolveModel(provider, model); err == nil {
					window = resolved.MaxInputTokens()
				}
			}

			card := &command.UsageCard{
				Provider:       provider,
				Model:          model,
				InputTokens:    sess.Usage.PromptTokens,
				OutputTokens:   sess.Usage.CompletionTokens,
				TotalTokens:    sess.Usage.TotalTokens,
				Cost:           sess.Usage.Cost,
				ContextUsed:    sess.Usage.TotalTokens,
				ContextWindow:  window,
				ContextPercent: sess.Usage.ContextPercent(window),
			}
			if provider == peggforever.ProviderName && env.ProviderConfig != nil {
				if cfg, ok := env.ProviderConfig(provider); ok && strings.TrimSpace(cfg.APIKey) != "" {
					if windows, err := peggforever.FetchUsage(ctx, cfg); err == nil && len(windows) > 0 {
						limits := &command.UsageLimits{Windows: make([]command.UsageLimitWindow, 0, len(windows))}
						for _, w := range windows {
							limits.Windows = append(limits.Windows, command.UsageLimitWindow{
								Window:  w.Window,
								Percent: w.Percent,
							})
						}
						card.Limits = limits
					}
				}
			}
			return command.Result{
				Output: formatUsageOutput(card),
				Usage:  card,
			}, nil
		},
	}
}

func formatUsageOutput(card *command.UsageCard) string {
	var b strings.Builder
	name := card.Model
	if card.Provider != "" && card.Model != "" {
		name = card.Provider + "/" + card.Model
	} else if name == "" {
		name = card.Provider
	}
	if name == "" {
		b.WriteString("Usage\n")
	} else {
		fmt.Fprintf(&b, "Usage · %s\n", name)
	}
	if card.ContextWindow > 0 {
		fmt.Fprintf(&b, "Context  %s / %s (%d%%)\n",
			llm.FormatTokens(card.ContextUsed),
			llm.FormatTokens(card.ContextWindow),
			int(math.Round(card.ContextPercent)))
	} else {
		fmt.Fprintf(&b, "Context  %s\n", llm.FormatTokens(card.ContextUsed))
	}
	fmt.Fprintf(&b, "Input    %s · Output %s · Total %s\n",
		llm.FormatTokens(card.InputTokens),
		llm.FormatTokens(card.OutputTokens),
		llm.FormatTokens(card.TotalTokens))
	fmt.Fprintf(&b, "Cost     $%.4f", card.Cost)
	if card.Limits != nil && len(card.Limits.Windows) > 0 {
		parts := make([]string, 0, len(card.Limits.Windows))
		for _, w := range card.Limits.Windows {
			parts = append(parts, usageLimitLabel(w.Window)+" "+formatUsagePercent(w.Percent))
		}
		fmt.Fprintf(&b, "\nPegg     %s", strings.Join(parts, " · "))
	}
	return b.String()
}

func usageLimitLabel(window string) string {
	switch window {
	case "5h":
		return "5h"
	case "1w":
		return "Weekly"
	case "1m":
		return "Monthly"
	default:
		return window
	}
}

func formatUsagePercent(v float64) string {
	rounded := math.Round(v*10) / 10
	return strings.TrimSuffix(fmt.Sprintf("%.1f", rounded), ".0") + "%"
}
