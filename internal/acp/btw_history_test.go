package acp

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

func newBtwHistoryServer(t *testing.T) (*Server, *bufferTransport, *session.Manager) {
	t.Helper()
	store, err := session.NewSQLiteStoreAt(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bus := event.New()
	mgr := session.NewManager(store, bus, &logger.Logger{})
	srv := New(config.DefaultConfig(), bus, &logger.Logger{}, nil, mgr, nil, nil, nil)
	srv.newAgentFn = mockAgentFn()
	bt := newBufferTransport()
	srv.transport = bt
	return srv, bt, mgr
}

func TestSessionLoadReplaysBtwHistory(t *testing.T) {
	srv, bt, mgr := newBtwHistoryServer(t)

	parent, err := mgr.Create(session.CreateOptions{Title: "Parent", ProjectDir: "/tmp"})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if _, err := mgr.AppendMessage(parent.ID, llm.UserMessage("hello")); err != nil {
		t.Fatalf("append parent user: %v", err)
	}
	if _, err := mgr.AppendMessage(parent.ID, llm.AssistantMessage("parent answer")); err != nil {
		t.Fatalf("append parent assistant: %v", err)
	}
	child, err := mgr.Create(session.CreateOptions{
		Title:      "Parent - btw",
		ParentID:   parent.ID,
		IsSubagent: true,
		IsBtw:      true,
		ProjectDir: "/tmp",
	})
	if err != nil {
		t.Fatalf("create btw child: %v", err)
	}
	if _, err := mgr.AppendMessage(child.ID, llm.UserMessage("status?")); err != nil {
		t.Fatalf("append child user: %v", err)
	}
	if _, err := mgr.AppendMessage(child.ID, llm.AssistantMessage("all good")); err != nil {
		t.Fatalf("append child assistant: %v", err)
	}

	if _, err := srv.handleSessionLoad(context.Background(), toJSON(t, SessionLoadParams{
		SessionId: SessionId(parent.ID),
		Cwd:       "/tmp",
	})); err != nil {
		t.Fatalf("session load: %v", err)
	}

	frames := decodeFrames(t, bt)
	var replay []SessionUpdate
	for _, u := range frames {
		if u.Meta == nil {
			continue
		}
		if meta, _ := u.Meta["com.pegg/historyReplay"].(bool); meta {
			replay = append(replay, u)
		}
	}
	if len(replay) != 3 {
		t.Fatalf("replay updates = %d, want 3: %#v", len(replay), replay)
	}
	if replay[0].SessionUpdate != "subagent" || replay[0].Status != "running" || replay[0].Title != "status?" {
		t.Fatalf("running subagent update = %#v", replay[0])
	}
	if replay[1].SessionUpdate != "agent_message_chunk" || contentTextOf(replay[1].Content) != "all good" {
		t.Fatalf("child message update = %#v", replay[1])
	}
	if replay[2].SessionUpdate != "subagent" || replay[2].Status != "finished" || replay[2].RawOutput != "all good" {
		t.Fatalf("finished subagent update = %#v", replay[2])
	}
	for _, u := range replay {
		if got := updateMeta(u, "com.pegg/agentId"); got != child.ID {
			t.Fatalf("%s agentId = %q, want %q", u.SessionUpdate, got, child.ID)
		}
		if got := updateMeta(u, "com.pegg/agentName"); got != "btw" {
			t.Fatalf("%s agentName = %q, want btw", u.SessionUpdate, got)
		}
	}
	for _, u := range frames {
		if u.SessionUpdate == "user_message_chunk" && updateMeta(u, "com.pegg/agentId") == child.ID {
			t.Fatal("btw history replay should not emit the child user message")
		}
	}

	parentMsgs, err := mgr.Messages(parent.ID)
	if err != nil {
		t.Fatalf("parent messages: %v", err)
	}
	if len(parentMsgs) != 2 {
		t.Fatalf("parent messages = %d, want 2", len(parentMsgs))
	}

	bt.mu.Lock()
	before := len(bt.sends)
	bt.mu.Unlock()
	if _, err := srv.handleSessionHistory(context.Background(), toJSON(t, SessionHistoryParams{
		SessionId: SessionId(parent.ID),
		Cwd:       "/tmp",
		Limit:     50,
	})); err != nil {
		t.Fatalf("session history: %v", err)
	}
	bt.mu.Lock()
	after := append([]string(nil), bt.sends[before:]...)
	bt.mu.Unlock()
	for _, raw := range after {
		if strings.Contains(raw, "com.pegg/historyReplay") {
			t.Fatalf("history pagination re-emitted btw history: %s", raw)
		}
	}
}

func TestSessionLoadInterleavesBtwHistoryChronologically(t *testing.T) {
	srv, bt, mgr := newBtwHistoryServer(t)

	parent, err := mgr.Create(session.CreateOptions{Title: "Parent", ProjectDir: "/tmp"})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if _, err := mgr.AppendMessage(parent.ID, llm.UserMessage("before question")); err != nil {
		t.Fatalf("append before question: %v", err)
	}
	if _, err := mgr.AppendMessage(parent.ID, llm.AssistantMessage("before answer")); err != nil {
		t.Fatalf("append before answer: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	child, err := mgr.Create(session.CreateOptions{
		Title:      "Parent - btw",
		ParentID:   parent.ID,
		IsSubagent: true,
		IsBtw:      true,
		ProjectDir: "/tmp",
	})
	if err != nil {
		t.Fatalf("create btw child: %v", err)
	}
	if _, err := mgr.AppendMessage(child.ID, llm.UserMessage("side question")); err != nil {
		t.Fatalf("append child question: %v", err)
	}
	if _, err := mgr.AppendMessage(child.ID, llm.AssistantMessage("side answer")); err != nil {
		t.Fatalf("append child answer: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	if _, err := mgr.AppendMessage(parent.ID, llm.UserMessage("after question")); err != nil {
		t.Fatalf("append after question: %v", err)
	}
	if _, err := mgr.AppendMessage(parent.ID, llm.AssistantMessage("after answer")); err != nil {
		t.Fatalf("append after answer: %v", err)
	}

	if _, err := srv.handleSessionLoad(context.Background(), toJSON(t, SessionLoadParams{
		SessionId: SessionId(parent.ID),
		Cwd:       "/tmp",
	})); err != nil {
		t.Fatalf("session load: %v", err)
	}

	frames := decodeFrames(t, bt)
	beforeIdx, afterIdx := -1, -1
	replayFirst, replayLast := -1, -1
	for i, u := range frames {
		isReplay := false
		if u.Meta != nil {
			isReplay, _ = u.Meta["com.pegg/historyReplay"].(bool)
		}
		if isReplay {
			if replayFirst < 0 {
				replayFirst = i
			}
			replayLast = i
			continue
		}
		switch contentTextOf(u.Content) {
		case "before answer":
			beforeIdx = i
		case "after question":
			afterIdx = i
		}
	}
	if replayFirst < 0 || beforeIdx < 0 || afterIdx < 0 {
		t.Fatalf("missing positions: replay=%d before=%d after=%d frames=%#v", replayFirst, beforeIdx, afterIdx, frames)
	}
	if !(beforeIdx < replayFirst && replayLast < afterIdx) {
		t.Fatalf("btw replay not interleaved: before=%d replay=%d..%d after=%d", beforeIdx, replayFirst, replayLast, afterIdx)
	}
}

type acpFrame struct {
	Method string `json:"method"`
	Params struct {
		SessionId string        `json:"sessionId"`
		Update    SessionUpdate `json:"update"`
	} `json:"params"`
}

func contentTextOf(v any) string {
	switch c := v.(type) {
	case *ContentBlock:
		if c != nil {
			return c.Text
		}
	case map[string]any:
		text, _ := c["text"].(string)
		return text
	}
	return ""
}

func decodeFrames(t *testing.T, bt *bufferTransport) []SessionUpdate {
	t.Helper()
	bt.mu.Lock()
	sends := append([]string(nil), bt.sends...)
	bt.mu.Unlock()
	out := make([]SessionUpdate, 0, len(sends))
	for _, raw := range sends {
		var frame acpFrame
		if err := json.Unmarshal([]byte(raw), &frame); err != nil {
			continue
		}
		if frame.Method == "session/update" || frame.Method == "_pegg/update" {
			out = append(out, frame.Params.Update)
		}
	}
	return out
}
