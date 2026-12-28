package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/peggco/pegg/internal/command"
)

func TestBtwCommandValidation(t *testing.T) {
	cmd := btwCommand()
	if _, err := cmd.Run(context.Background(), command.Env{SessionID: "s"}, "   "); !errors.Is(err, command.ErrUsage) {
		t.Fatalf("empty question err = %v, want ErrUsage", err)
	}
	if _, err := cmd.Run(context.Background(), command.Env{SessionID: "s"}, "status?"); !errors.Is(err, command.ErrNotRunning) {
		t.Fatalf("missing agent err = %v, want ErrNotRunning", err)
	}
	if err := command.Check(cmd, command.State{HasSession: true, Running: false}); !errors.Is(err, command.ErrNotRunning) {
		t.Fatalf("idle check err = %v, want ErrNotRunning", err)
	}
	if err := command.Check(cmd, command.State{HasSession: true, Running: true}); err != nil {
		t.Fatalf("running check err = %v, want nil", err)
	}
}
