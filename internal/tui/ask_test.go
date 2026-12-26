package tui

import (
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

func TestCurrentSessionAskNotDismissedWhileFollowing(t *testing.T) {
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)
	app.chatMu.Lock()
	app.session = &activeSession{info: settings.SessionInfo{ID: "sess"}, viewID: "sess"}
	app.agentSessions = map[string]string{orch.ID: "sess"}
	app.attachCancel = func() {}
	app.followSessionID = "sess"
	app.chatMu.Unlock()

	dismissed := make(chan agent.AgentAskAnswer, 1)
	if err := bus.Subscribe(agent.TopicAgentAskAnswer, func(e agent.AgentAskAnswer) {
		if e.AgentID == orch.ID {
			dismissed <- e
		}
	}); err != nil {
		t.Fatal(err)
	}

	questions := []agent.AskQuestion{{
		ID:       "q1",
		Question: "Pick one",
		Type:     "select",
		Options:  []string{"a", "b"},
	}}
	app.onAgentAsk(agent.AgentAsk{
		AgentID:   orch.ID,
		AgentName: "orch",
		RequestID: "req-1",
		Questions: questions,
	})
	select {
	case got := <-dismissed:
		t.Fatalf("current-session ask was auto-dismissed: %+v", got)
	case <-time.After(100 * time.Millisecond):
	}

	app.chatMu.Lock()
	app.handlingAttached = true
	app.chatMu.Unlock()
	app.onAgentAsk(agent.AgentAsk{
		AgentID:   orch.ID,
		AgentName: "orch",
		RequestID: "req-1",
		Questions: questions,
	})
	app.chatMu.Lock()
	app.handlingAttached = false
	app.chatMu.Unlock()
	app.runUIQueue()

	if !app.home.AskOpen() {
		t.Fatal("ask picker did not open for the followed current-session ask")
	}
}
