package tui

import (
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/components"
)

func findSubagentCard(items []*components.ChatItem, agentID string) *components.ChatItem {
	for _, it := range items {
		if it.Kind == components.ItemSubagent && it.AgentID == agentID {
			return it
		}
	}
	return nil
}

func TestChatBtwChildAutoOpensTranscript(t *testing.T) {
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)

	mainMsg := &components.ChatItem{Kind: components.ItemUser, ID: "m1", Text: "main history"}
	app.chatMu.Lock()
	app.main = newTranscript(orch.ID, "orchestrator")
	app.main.items = []*components.ChatItem{mainMsg}
	app.chat.SetItems(app.main.items)
	app.viewID = orch.ID
	app.chatMu.Unlock()

	childID := "btw-child-1"
	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:       childID,
		AgentName:     "btw",
		DisplayName:   "btw",
		ParentAgentID: orch.ID,
	})

	waitFor(t, 2*time.Second, func() bool {
		app.chatMu.Lock()
		defer app.chatMu.Unlock()
		return app.viewID == childID
	})

	bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID:   childID,
		AgentName: "btw",
		Content:   "side answer",
	})
	waitFor(t, 2*time.Second, func() bool {
		app.chatMu.Lock()
		defer app.chatMu.Unlock()
		if app.subs[childID] == nil {
			return false
		}
		for _, it := range app.subs[childID].items {
			if it.Text == "side answer" {
				return true
			}
		}
		return false
	})

	app.chatMu.Lock()
	if app.viewID != childID {
		t.Fatalf("viewID = %q, want btw child %q", app.viewID, childID)
	}
	if !app.chat.HasBack() {
		t.Error("btw child transcript should enable back navigation")
	}
	var mainCard *components.ChatItem
	if app.main != nil {
		mainCard = findSubagentCard(app.main.items, childID)
	}
	if mainCard == nil || mainCard.SubagentName != "btw" {
		t.Errorf("main subagent card = %+v, want btw card", mainCard)
	}
	if len(app.main.items) != 2 {
		t.Errorf("main items = %d, want 2 (existing history + btw card)", len(app.main.items))
	}
	for _, it := range app.chat.Items() {
		if it.Text == "main history" {
			t.Error("btw transcript view must not show main history")
		}
	}
	app.chatMu.Unlock()

	app.backFromSubagent()

	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.viewID != orch.ID {
		t.Errorf("after back viewID = %q, want main %q", app.viewID, orch.ID)
	}
	if app.chat.HasBack() {
		t.Error("back navigation should be cleared after returning to main")
	}
	if len(app.chat.Items()) != 2 || app.chat.Items()[0].Text != "main history" {
		t.Errorf("main chat items after back = %+v, want preserved history + btw card", app.chat.Items())
	}
	if findSubagentCard(app.chat.Items(), childID) == nil {
		t.Error("main view lost the btw subagent card after back")
	}
}

func TestChatNonChildBtwDoesNotAutoOpen(t *testing.T) {
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)
	app.chatMu.Lock()
	app.main = newTranscript(orch.ID, "orchestrator")
	app.chat.SetItems(app.main.items)
	app.viewID = orch.ID
	app.chatMu.Unlock()

	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:   "btw-root",
		AgentName: "btw",
	})

	waitFor(t, 2*time.Second, func() bool {
		app.chatMu.Lock()
		defer app.chatMu.Unlock()
		return findSubagentCard(app.main.items, "btw-root") != nil
	})

	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.viewID != orch.ID {
		t.Fatalf("viewID = %q, want main %q for non-child btw", app.viewID, orch.ID)
	}
	if app.chat.HasBack() {
		t.Error("back navigation should stay disabled")
	}
}
