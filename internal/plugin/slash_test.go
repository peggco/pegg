package plugin

import (
	"errors"
	"testing"

	"github.com/peggco/pegg/internal/command"
	pkgplugin "github.com/peggco/pegg/pkg/plugin"
)

func TestRegisterSlashSpecMetadata(t *testing.T) {
	command.Reset()
	defer command.Reset()
	m := &Manager{}
	spec := pkgplugin.CommandSpec{
		Use:   "hello",
		Short: "Say hello",
		Slash: &pkgplugin.SlashSpec{
			RequiresSession: true,
			AllowRunning:    true,
		},
	}
	m.registerSlashSpec("demo", spec, []string{"hello"})
	c, ok := command.Get("hello")
	if !ok {
		t.Fatal("expected /hello registered")
	}
	if c.Source != "plugin:demo" || c.Description != "Say hello" {
		t.Fatalf("unexpected spec: %+v", c)
	}
	if !c.RequiresSession || c.AllowIdle || !c.AllowRunning {
		t.Fatalf("unexpected availability: %+v", c)
	}
}

func TestRegisterSlashSpecDefaultsBothStates(t *testing.T) {
	command.Reset()
	defer command.Reset()
	m := &Manager{}
	spec := pkgplugin.CommandSpec{
		Use:   "hello",
		Short: "Say hello",
		Slash: &pkgplugin.SlashSpec{Name: "hi", Description: "Hi"},
	}
	m.registerSlashSpec("demo", spec, []string{"hello"})
	c, ok := command.Get("hi")
	if !ok {
		t.Fatal("expected /hi registered")
	}
	if !c.AllowIdle || !c.AllowRunning || c.RequiresSession {
		t.Fatalf("unexpected availability: %+v", c)
	}
	if c.Description != "Hi" {
		t.Fatalf("description = %q, want Hi", c.Description)
	}
}

func TestParseSlashArgs(t *testing.T) {
	spec := pkgplugin.CommandSpec{
		Use:     "hello",
		MinArgs: 1,
		MaxArgs: 2,
		Flags: []pkgplugin.FlagSpec{
			{Name: "loud", Shorthand: "l", Bool: true},
			{Name: "name", Shorthand: "n", Default: "world"},
		},
	}
	args, flags, err := parseSlashArgs(spec, "one two --loud --name=pegg")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(args) != 2 || args[0] != "one" || args[1] != "two" {
		t.Fatalf("args = %v", args)
	}
	if flags["loud"] != "true" || flags["name"] != "pegg" {
		t.Fatalf("flags = %v", flags)
	}

	args, flags, err = parseSlashArgs(spec, "one -n pegg")
	if err != nil {
		t.Fatalf("parse shorthand: %v", err)
	}
	if len(args) != 1 || args[0] != "one" || flags["name"] != "pegg" || flags["loud"] != "" {
		t.Fatalf("args=%v flags=%v", args, flags)
	}

	if _, _, err := parseSlashArgs(spec, "one --bogus"); !errors.Is(err, command.ErrUsage) {
		t.Fatalf("unknown flag err = %v, want ErrUsage", err)
	}
	if _, _, err := parseSlashArgs(spec, "one --name"); !errors.Is(err, command.ErrUsage) {
		t.Fatalf("missing value err = %v, want ErrUsage", err)
	}
	if _, _, err := parseSlashArgs(spec, ""); !errors.Is(err, command.ErrUsage) {
		t.Fatalf("min args err = %v, want ErrUsage", err)
	}
	if _, _, err := parseSlashArgs(spec, "one two three"); !errors.Is(err, command.ErrUsage) {
		t.Fatalf("max args err = %v, want ErrUsage", err)
	}
}
