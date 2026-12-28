package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/peggco/pegg/internal/btw"
	"github.com/peggco/pegg/internal/command"
)

func btwCommand() command.Command {
	return command.Command{
		Name:            "btw",
		Description:     "Ask the running agent a side question without interrupting it",
		Usage:           "<question>",
		Source:          "builtin",
		RequiresSession: true,
		AllowIdle:       false,
		AllowRunning:    true,
		Run: func(ctx context.Context, env command.Env, args string) (command.Result, error) {
			question := strings.TrimSpace(args)
			if question == "" {
				return command.Result{}, fmt.Errorf("%w: /btw <question>", command.ErrUsage)
			}
			if env.Agent == nil {
				return command.Result{}, command.ErrNotRunning
			}
			id, err := btw.Start(ctx, btw.Options{
				Parent:          env.Agent,
				ParentSessionID: env.SessionID,
				Sessions:        env.Sessions,
				Question:        question,
				Bus:             env.Bus,
			})
			if err != nil {
				return command.Result{}, err
			}
			return command.Result{AgentID: id}, nil
		},
	}
}
