package commands

import (
	"github.com/peggco/pegg/internal/command"
)

func Create() error {
	for _, c := range builtins() {
		if err := command.Register(c); err != nil {
			return err
		}
	}
	return nil
}

func builtins() []command.Command {
	return []command.Command{
		renameCommand(),
		btwCommand(),
		usageCommand(),
		copyCommand(),
	}
}
