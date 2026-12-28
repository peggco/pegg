package session

import (
	"testing"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/utils/query"
)

func TestManagerCreateStoresParentID(t *testing.T) {
	mgr, _, _ := newTestRecorder(t)
	sess, err := mgr.Create(CreateOptions{Title: "child", ParentID: "parent-id", IsSubagent: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := mgr.Get(sess.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ParentID != "parent-id" || !got.IsSubagent {
		t.Fatalf("session = %+v, want parent-id subagent", got)
	}
}

func TestRecorderSetsParentIDForSubagentSessions(t *testing.T) {
	mgr, _, bus := newTestRecorder(t)

	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:   "parent-agent",
		AgentName: "orchestrator",
		Model:     llm.Model{ID: "m"},
		Provider:  stubProvider{name: "p"},
	})
	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:       "child-agent",
		AgentName:     "btw",
		DisplayName:   "btw",
		ParentAgentID: "parent-agent",
		Model:         llm.Model{ID: "m"},
		Provider:      stubProvider{name: "p"},
	})
	bus.Publish(agent.TopicAgentInput, agent.AgentInput{AgentID: "parent-agent", Input: "hello"})

	sessions, _, err := mgr.List(query.Query{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions))
	}
	var parent, child *Session
	for i := range sessions {
		if !sessions[i].IsSubagent {
			parent = &sessions[i]
		} else {
			child = &sessions[i]
		}
	}
	if parent == nil || child == nil {
		t.Fatalf("sessions = %+v, want parent and child", sessions)
	}
	if child.ParentID != parent.ID {
		t.Fatalf("child.ParentID = %q, want %q", child.ParentID, parent.ID)
	}
	if child.Title == "" || child.Title == parent.Title {
		t.Fatalf("child title = %q, parent title = %q", child.Title, parent.Title)
	}
}
