package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/peggco/pegg/internal/command"
)

func renameCommand() command.Command {
	return command.Command{
		Name:            "rename",
		Description:     "Rename the current session",
		Usage:           "<new title>",
		Source:          "builtin",
		RequiresSession: true,
		AllowIdle:       true,
		AllowRunning:    true,
		Run: func(ctx context.Context, env command.Env, args string) (command.Result, error) {
			title := strings.TrimSpace(args)
			if title == "" {
				return command.Result{}, fmt.Errorf("%w: /rename <new title>", command.ErrUsage)
			}
			if env.SessionID == "" {
				return command.Result{}, command.ErrNoSession
			}
			if env.Sessions == nil {
				return command.Result{}, fmt.Errorf("command: session manager unavailable")
			}
			if err := env.Sessions.SetTitle(env.SessionID, title); err != nil {
				return command.Result{}, err
			}
			return command.Result{
				Title:  title,
				Output: "Session renamed to " + title,
			}, nil
		},
	}
}
