package command

import (
	"context"
	"errors"
	"testing"
)

func testCommand(name string, requiresSession, allowIdle, allowRunning bool) Command {
	return Command{
		Name:            name,
		Source:          "builtin",
		RequiresSession: requiresSession,
		AllowIdle:       allowIdle,
		AllowRunning:    allowRunning,
		Run: func(ctx context.Context, env Env, args string) (Result, error) {
			return Result{Output: name + ":" + args}, nil
		},
	}
}

func TestRegistryRegisterDuplicateAndInvalid(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(testCommand("rename", true, true, true)); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := r.Register(testCommand("rename", true, true, true)); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate err = %v, want %v", err, ErrDuplicate)
	}
	if err := r.Register(Command{Name: "Bad Name", Run: func(context.Context, Env, string) (Result, error) { return Result{}, nil }}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid name err = %v, want %v", err, ErrInvalid)
	}
	if err := r.Register(Command{Name: "nohandler"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil handler err = %v, want %v", err, ErrInvalid)
	}
}

func TestRegistryListOrdering(t *testing.T) {
	r := NewRegistry()
	for _, c := range []Command{
		{Name: "zskill", Source: "plugin:z", Run: testCommand("zskill", false, true, true).Run},
		{Name: "rename", Source: "builtin", Run: testCommand("rename", false, true, true).Run},
		{Name: "ask", Source: "plugin:a", Run: testCommand("ask", false, true, true).Run},
		{Name: "btw", Source: "builtin", Run: testCommand("btw", false, true, true).Run},
	} {
		if err := r.Register(c); err != nil {
			t.Fatalf("register %s: %v", c.Name, err)
		}
	}
	got := r.List()
	want := []string{"btw", "rename", "ask", "zskill"}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("list[%d] = %q, want %q", i, got[i].Name, name)
		}
	}
}

func TestRegistryParse(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(testCommand("rename", true, true, true)); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		input string
		name  string
		args  string
		ok    bool
	}{
		{"/rename new title", "rename", "new title", true},
		{"  /rename   spaced   title  ", "rename", "spaced   title", true},
		{"/rename", "rename", "", true},
		{"/rename/other", "", "", false},
		{"/renamefoo bar", "", "", false},
		{"/unknown x", "", "", false},
		{"rename x", "", "", false},
		{"", "", "", false},
		{"/", "", "", false},
	}
	for _, tt := range tests {
		name, args, ok := r.Parse(tt.input)
		if name != tt.name || args != tt.args || ok != tt.ok {
			t.Errorf("Parse(%q) = (%q,%q,%v), want (%q,%q,%v)", tt.input, name, args, ok, tt.name, tt.args, tt.ok)
		}
	}
}

func TestRegistryExecuteConstraints(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(testCommand("rename", true, true, true))
	_ = r.Register(testCommand("btw", true, false, true))
	_ = r.Register(testCommand("global", false, true, true))
	_ = r.Register(testCommand("idleonly", false, true, false))

	tests := []struct {
		name string
		env  Env
		cmd  string
		want error
	}{
		{"no session", Env{}, "rename", ErrNoSession},
		{"idle allowed", Env{SessionID: "s"}, "rename", nil},
		{"running allowed", Env{SessionID: "s", Running: true}, "rename", nil},
		{"btw idle", Env{SessionID: "s"}, "btw", ErrNotRunning},
		{"btw running", Env{SessionID: "s", Running: true}, "btw", nil},
		{"btw no session", Env{Running: true}, "btw", ErrNoSession},
		{"global idle", Env{}, "global", nil},
		{"global running", Env{Running: true}, "global", nil},
		{"idleonly running", Env{Running: true}, "idleonly", ErrRunning},
		{"unknown", Env{SessionID: "s"}, "missing", ErrUnknown},
	}
	for _, tt := range tests {
		_, err := r.Execute(context.Background(), tt.env, tt.cmd, "arg one")
		if tt.want == nil {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tt.name, err)
			}
			continue
		}
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}

	res, err := r.Execute(context.Background(), Env{SessionID: "s"}, "rename", "  hello  world ")
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if res.Output != "rename:hello  world" {
		t.Fatalf("output = %q, want %q", res.Output, "rename:hello  world")
	}
}

func TestDefaultRegistryReset(t *testing.T) {
	Reset()
	defer Reset()
	if err := Register(testCommand("rename", true, true, true)); err != nil {
		t.Fatal(err)
	}
	if _, ok := Get("rename"); !ok {
		t.Fatal("expected rename registered")
	}
	Reset()
	if _, ok := Get("rename"); ok {
		t.Fatal("expected rename removed after reset")
	}
}
