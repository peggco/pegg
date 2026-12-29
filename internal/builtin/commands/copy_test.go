package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

func seedCopyMessages(t *testing.T, mgr *session.Manager, sessionID string) {
	t.Helper()
	msgs := []llm.Message{
		llm.UserMessage("question"),
		llm.AssistantMessage("first"),
		llm.AssistantMessage("   "),
		llm.Message{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{{
				ID:       "call-1",
				Type:     "function",
				Function: llm.Function{Name: "bash", Arguments: "{}"},
			}},
		},
		llm.AssistantMessage(""),
		llm.AssistantMessage("second"),
		llm.UserMessage("another"),
	}
	for _, m := range msgs {
		if _, err := mgr.AppendMessage(sessionID, m); err != nil {
			t.Fatalf("append message: %v", err)
		}
	}
}

func TestCopyCommandLatestAndMultiple(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{Title: "Copy test"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	seedCopyMessages(t, mgr, sess.ID)

	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
	}, "copy", "")
	if err != nil {
		t.Fatalf("copy default: %v", err)
	}
	if res.Copy == nil || *res.Copy != "second" {
		t.Fatalf("copy default = %#v", res.Copy)
	}
	if res.Output != "Copied 1 assistant message" {
		t.Fatalf("output = %q", res.Output)
	}

	res, err = command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
	}, "copy", "2")
	if err != nil {
		t.Fatalf("copy 2: %v", err)
	}
	if res.Copy == nil || *res.Copy != "first\nsecond" {
		t.Fatalf("copy 2 = %#v", res.Copy)
	}
	if res.Output != "Copied 2 assistant messages" {
		t.Fatalf("output = %q", res.Output)
	}

	res, err = command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
	}, "copy", "5")
	if err != nil {
		t.Fatalf("copy 5: %v", err)
	}
	if res.Copy == nil || *res.Copy != "first\nsecond" {
		t.Fatalf("copy 5 = %#v", res.Copy)
	}
	if res.Output != "Copied 2 assistant messages" {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestCopyCommandSkipsStreamingAndEmptyOutputs(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	first, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage("first"))
	if err != nil {
		t.Fatalf("append first: %v", err)
	}
	_ = first
	if _, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage("streaming")); err != nil {
		t.Fatalf("append streaming: %v", err)
	}
	msgs, err := mgr.Messages(sess.ID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	mgr.MarkStreamingMessage(sess.ID, msgs[len(msgs)-1].ID, true)

	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Running:   true,
		Sessions:  mgr,
	}, "copy", "")
	if err != nil {
		t.Fatalf("copy while running: %v", err)
	}
	if res.Copy == nil || *res.Copy != "first" {
		t.Fatalf("copy should skip streaming message: %#v", res.Copy)
	}

	empty, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create empty: %v", err)
	}
	res, err = command.Execute(context.Background(), command.Env{
		SessionID: empty.ID,
		Sessions:  mgr,
	}, "copy", "")
	if err != nil {
		t.Fatalf("copy empty: %v", err)
	}
	if res.Copy != nil || res.Output != "No assistant messages to copy" {
		t.Fatalf("empty copy = %#v", res)
	}
}

func TestCopyCommandValidation(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	for _, args := range []string{"0", "-1", "abc", "1 2", "+2", "1.5"} {
		if _, err := command.Execute(context.Background(), command.Env{
			SessionID: sess.ID,
			Sessions:  mgr,
		}, "copy", args); !errors.Is(err, command.ErrUsage) {
			t.Fatalf("copy %q err = %v, want ErrUsage", args, err)
		}
	}
	if _, err := command.Execute(context.Background(), command.Env{Sessions: mgr}, "copy", ""); !errors.Is(err, command.ErrNoSession) {
		t.Fatalf("no session err = %v, want ErrNoSession", err)
	}
}

func TestCopyCommandExtractsContentShapes(t *testing.T) {
	command.Reset()
	defer command.Reset()
	if err := Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	mgr := testManager(t)
	sess, err := mgr.Create(session.CreateOptions{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage(llm.TextContent("content struct"))); err != nil {
		t.Fatalf("append content: %v", err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{
		Role: llm.RoleAssistant,
		Content: []any{
			map[string]any{"type": "text", "text": "part one"},
			map[string]any{"type": "image"},
			map[string]any{"type": "text", "text": "part two"},
		},
	}); err != nil {
		t.Fatalf("append blocks: %v", err)
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.Message{
		Role:    llm.RoleAssistant,
		Content: map[string]any{"text": "map text"},
	}); err != nil {
		t.Fatalf("append map: %v", err)
	}
	res, err := command.Execute(context.Background(), command.Env{
		SessionID: sess.ID,
		Sessions:  mgr,
	}, "copy", "3")
	if err != nil {
		t.Fatalf("copy shapes: %v", err)
	}
	if res.Copy == nil || *res.Copy != "content struct\npart one\npart two\nmap text" {
		t.Fatalf("copy shapes = %#v", res.Copy)
	}
}
