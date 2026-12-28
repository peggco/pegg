package session

import (
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/utils/query"
)

func TestManagerCreateStoresParentID(t *testing.T) {
	mgr, _, _ := newTestRecorder(t)
	sess, err := mgr.Create(CreateOptions{Title: "child", ParentID: "parent-id", IsSubagent: true, IsBtw: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := mgr.Get(sess.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ParentID != "parent-id" || !got.IsSubagent || !got.IsBtw {
		t.Fatalf("session = %+v, want parent-id subagent btw", got)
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
	if !child.IsBtw {
		t.Fatalf("btw child IsBtw = false, want true")
	}
	if parent.IsBtw {
		t.Fatalf("parent IsBtw = true, want false")
	}
}

func TestRecorderNormalSubagentIsNotBtw(t *testing.T) {
	mgr, _, bus := newTestRecorder(t)

	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:   "parent-agent",
		AgentName: "orchestrator",
		Model:     llm.Model{ID: "m"},
		Provider:  stubProvider{name: "p"},
	})
	bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID:       "child-agent",
		AgentName:     "explorer",
		DisplayName:   "explorer",
		ParentAgentID: "parent-agent",
		Model:         llm.Model{ID: "m"},
		Provider:      stubProvider{name: "p"},
	})

	sessions, _, err := mgr.List(query.Query{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, sess := range sessions {
		if sess.IsSubagent && sess.IsBtw {
			t.Fatalf("normal subagent marked IsBtw: %+v", sess)
		}
	}
}

func TestManagerBtwChildrenSortsAndFilters(t *testing.T) {
	mgr, _ := newTestManager(t)

	parent, err := mgr.Create(CreateOptions{Title: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	otherParent, err := mgr.Create(CreateOptions{Title: "other-parent"})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Now().Add(-time.Hour)
	create := func(title, parentID string, isBtw bool, offset time.Duration) *Session {
		sess, err := mgr.Create(CreateOptions{
			Title:      title,
			ParentID:   parentID,
			IsSubagent: parentID != "",
			IsBtw:      isBtw,
		})
		if err != nil {
			t.Fatal(err)
		}
		sess.CreatedAt = base.Add(offset)
		sess.UpdatedAt = sess.CreatedAt
		if err := mgr.store.Update(*sess); err != nil {
			t.Fatal(err)
		}
		return sess
	}

	later := create("btw-later", parent.ID, true, 2*time.Minute)
	earlier := create("btw-earlier", parent.ID, true, time.Minute)
	create("normal-child", parent.ID, false, time.Minute)
	create("other-btw", otherParent.ID, true, time.Minute)

	children, err := mgr.BtwChildren(parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 2 || children[0].ID != earlier.ID || children[1].ID != later.ID {
		t.Fatalf("children = %+v, want [%s %s]", children, earlier.ID, later.ID)
	}
	for _, child := range children {
		if child.ParentID != parent.ID || !child.IsBtw {
			t.Fatalf("unexpected child: %+v", child)
		}
	}

	empty, err := mgr.BtwChildren("")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty parent = %+v, err = %v", empty, err)
	}
}
