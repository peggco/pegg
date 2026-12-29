package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
)

func copyCommand() command.Command {
	return command.Command{
		Name:            "copy",
		Description:     "Copy the last assistant outputs to the clipboard",
		Usage:           "[n]",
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
			count, err := parseCopyCount(args)
			if err != nil {
				return command.Result{}, err
			}
			msgs, err := env.Sessions.Messages(env.SessionID)
			if err != nil {
				return command.Result{}, err
			}
			streaming := env.Sessions.StreamingMessageIDs(env.SessionID)
			outputs := make([]string, 0, count)
			for i := len(msgs) - 1; i >= 0 && len(outputs) < count; i-- {
				m := msgs[i]
				if m.Role != llm.RoleAssistant {
					continue
				}
				if _, busy := streaming[m.ID]; busy {
					continue
				}
				text := strings.TrimSpace(assistantOutputText(m.Content))
				if text == "" {
					continue
				}
				outputs = append(outputs, text)
			}
			if len(outputs) == 0 {
				return command.Result{Output: "No assistant messages to copy"}, nil
			}
			for i, j := 0, len(outputs)-1; i < j; i, j = i+1, j-1 {
				outputs[i], outputs[j] = outputs[j], outputs[i]
			}
			text := strings.Join(outputs, "\n")
			return command.Result{
				Output: copyConfirmation(len(outputs)),
				Copy:   &text,
			}, nil
		},
	}
}

func parseCopyCount(args string) (int, error) {
	s := strings.TrimSpace(args)
	if s == "" {
		return 1, nil
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, copyUsageError()
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, copyUsageError()
	}
	return n, nil
}

func copyUsageError() error {
	return fmt.Errorf("%w: /copy [n] (n must be a positive number)", command.ErrUsage)
}

func copyConfirmation(n int) string {
	if n == 1 {
		return "Copied 1 assistant message"
	}
	return fmt.Sprintf("Copied %d assistant messages", n)
}

func assistantOutputText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case llm.Content:
		return c.Text
	case *llm.Content:
		if c == nil {
			return ""
		}
		return c.Text
	case map[string]any:
		if text, ok := c["text"].(string); ok {
			return text
		}
	case []any:
		var parts []string
		for _, item := range c {
			switch v := item.(type) {
			case string:
				if v != "" {
					parts = append(parts, v)
				}
			case map[string]any:
				if kind, _ := v["type"].(string); kind == "text" {
					if text, ok := v["text"].(string); ok && text != "" {
						parts = append(parts, text)
					}
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
