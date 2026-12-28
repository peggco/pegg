package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/session"
)

func testManager(t *testing.T) *session.Manager {
	t.Helper()
	store, err := session.NewJSONStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("json store: %v", err)
	}
	return session.NewManager(store, event.New(), nil)
}

func TestRenameCommand(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{Title: "Old title"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	for _, running := range []bool{false, true} {
		title := "New title"
		if running {
			title = "Running title"
		}
		res, err := command.Execute(context.Background(), command.Env{
			SessionID: sess.ID,
			Running:   running,
			Sessions:  mgr,
		}, "rename", title)
		if err != nil {
			t.Fatalf("rename running=%v: %v", running, err)
		}
		if res.Title != title {
			t.Fatalf("result title = %q, want %q", res.Title, title)
		}
		got, err := mgr.Get(sess.ID)
		if err != nil {
			t.Fatalf("get session: %v", err)
		}
		if got.Title != title {
			t.Fatalf("session title = %q, want %q", got.Title, title)
		}
	}

	if _, err := command.Execute(context.Background(), command.Env{SessionID: sess.ID, Sessions: mgr}, "rename", "   "); !errors.Is(err, command.ErrUsage) {
		t.Fatalf("empty title err = %v, want ErrUsage", err)
	}
	if _, err := command.Execute(context.Background(), command.Env{Sessions: mgr}, "rename", "x"); !errors.Is(err, command.ErrNoSession) {
		t.Fatalf("no session err = %v, want ErrNoSession", err)
	}
}
