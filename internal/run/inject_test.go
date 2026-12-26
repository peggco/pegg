package run

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

func TestInjectLocalAndRemoteRunCommand(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sessions.db")
	log := logger.New(logger.LevelError)

	store, err := session.NewSQLiteStoreAt(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bus := event.New()
	mgr := session.NewManager(store, bus, log)
	sess, err := mgr.Create(session.CreateOptions{Provider: "p", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}

	owner := New(mgr, bus, log)
	t.Cleanup(owner.Stop)
	lease, err := owner.Claim(context.Background(), ClaimRequest{SessionID: sess.ID, AgentID: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var got []string
	lease.SetInjector(func(text string, _ []llm.Attachment) {
		mu.Lock()
		got = append(got, text)
		mu.Unlock()
	})

	if err := owner.Inject(sess.ID, "local inject", nil); err != nil {
		t.Fatalf("local inject: %v", err)
	}

	store2, err := session.NewSQLiteStoreAt(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store2.Close() })
	remote := New(session.NewManager(store2, event.New(), log), event.New(), log)
	t.Cleanup(remote.Stop)

	atts := []llm.Attachment{{Type: llm.AttachmentTypeFile, FileName: "a.txt", Data: "aGk="}}
	if err := remote.Inject(sess.ID, "remote inject", atts); err != nil {
		t.Fatalf("remote inject: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		count := len(got)
		mu.Unlock()
		if count >= 2 {
			break
		}
		if time.Now().After(deadline) {
			mu.Lock()
			t.Fatalf("injector calls = %v, want local + remote", got)
			mu.Unlock()
		}
		time.Sleep(20 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if got[0] != "local inject" || got[1] != "remote inject" {
		t.Fatalf("injector calls = %v, want [local inject remote inject]", got)
	}
	lease.Finish(session.RunStateDone, "")
}
