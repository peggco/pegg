package acp

import (
	"testing"

	"github.com/peggco/pegg/internal/agent"
)

func TestAgentRetryNoticesAreStreamedLive(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport
	srv.setClientCapabilities(&ClientCapabilities{
		Session: &ClientSessionCaps{Notices: &struct{}{}},
	})

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})

	srv.bus.Publish(agent.TopicErrorMessage, agent.ErrorMessage{
		AgentID:   orch.ID,
		AgentName: orch.Name,
		Message:   "Request failed (attempt 1): connection reset — retrying in 1s",
	})

	updates := collectUpdates(t, transport)
	if len(updates) != 1 {
		t.Fatalf("updates = %d, want 1: %+v", len(updates), updates)
	}
	if updates[0].SessionUpdate != "notice" || updates[0].Severity != NoticeWarning || updates[0].Title != "Agent warning" {
		t.Fatalf("warning update = %+v", updates[0])
	}
	if updates[0].Description != "Request failed (attempt 1): connection reset — retrying in 1s" {
		t.Fatalf("warning description = %q", updates[0].Description)
	}
}

func TestAgentRetryNoticesIncludeSubagents(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport
	srv.setClientCapabilities(&ClientCapabilities{
		Session: &ClientSessionCaps{Notices: &struct{}{}},
	})

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})
	srv.handleAgentStarted(agent.AgentStarted{
		AgentID: "sub-1", AgentName: "explorer", ParentAgentID: orch.ID,
	})

	srv.bus.Publish(agent.TopicErrorMessage, agent.ErrorMessage{
		AgentID: "sub-1", AgentName: "explorer", Message: "retrying subagent request",
	})

	updates := collectUpdates(t, transport)
	found := false
	for _, update := range updates {
		if update.SessionUpdate == "notice" && update.Description == "retrying subagent request" {
			found = true
		}
	}
	if !found {
		t.Fatalf("subagent warning not emitted: %+v", updates)
	}
}
