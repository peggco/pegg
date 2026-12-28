package acp

import (
	"testing"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/llm"
)

func collectUpdates(t *testing.T, transport *bufferTransport) []SessionUpdate {
	t.Helper()
	transport.mu.Lock()
	defer transport.mu.Unlock()
	out := make([]SessionUpdate, 0, len(transport.sends))
	for _, raw := range transport.sends {
		var envelope struct {
			Params struct {
				Update SessionUpdate `json:"update"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			t.Fatalf("decode notification: %v", err)
		}
		out = append(out, envelope.Params.Update)
	}
	return out
}

func TestSubagentLifecycleNotifications(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})

	srv.bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID: "sub-1", AgentName: "explorer", ParentAgentID: orch.ID,
	})
	srv.bus.Publish(agent.TopicAgentInput, agent.AgentInput{
		AgentID: "sub-1", AgentName: "explorer", Input: "find the auth code",
	})
	srv.bus.Publish(agent.TopicAgentFinished, agent.AgentFinished{
		AgentID: "sub-1", AgentName: "explorer", Output: "found it",
	})

	updates := collectUpdates(t, transport)
	if len(updates) != 3 {
		t.Fatalf("updates = %d, want 3: %+v", len(updates), updates)
	}
	for _, update := range updates {
		if update.SessionUpdate != "subagent" {
			t.Fatalf("update type = %q", update.SessionUpdate)
		}
		if updateMeta(update, "com.pegg/agentId") != "sub-1" || updateMeta(update, "com.pegg/agentName") != "explorer" {
			t.Fatalf("update = %+v", update)
		}
	}
	if updates[0].Status != "running" {
		t.Fatalf("started status = %q", updates[0].Status)
	}
	if updates[1].Title != "find the auth code" || updates[1].Status != "running" {
		t.Fatalf("input update = %+v", updates[1])
	}
	if updates[2].Status != "finished" || updates[2].RawOutput != "found it" {
		t.Fatalf("finished update = %+v", updates[2])
	}
}

func TestSubagentErrorNotification(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})

	srv.bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID: "sub-1", AgentName: "planner", ParentAgentID: orch.ID,
	})
	srv.bus.Publish(agent.TopicAgentError, agent.AgentError{
		AgentID: "sub-1", AgentName: "planner", Err: errTestSubagent,
	})

	updates := collectUpdates(t, transport)
	last := updates[len(updates)-1]
	errMsg, _ := last.Meta["com.pegg/error"].(string)
	if last.Status != "error" || errMsg != errTestSubagent.Error() {
		t.Fatalf("error update = %+v", last)
	}
}

func TestOrchestratorIsNotASubagent(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})

	srv.bus.Publish(agent.TopicAgentFinished, agent.AgentFinished{
		AgentID: orch.ID, AgentName: "orchestrator", Output: "done",
	})

	if updates := collectUpdates(t, transport); len(updates) != 0 {
		t.Fatalf("orchestrator must not emit subagent updates: %+v", updates)
	}
}

var errTestSubagent = &subagentTestError{}

type subagentTestError struct{}

func (e *subagentTestError) Error() string { return "subagent failed: boom" }

type chunkUpdate struct {
	SessionUpdate string
	MessageID     string
	Text          string
	Meta          Meta
}

func collectChunkUpdates(t *testing.T, transport *bufferTransport) []chunkUpdate {
	t.Helper()
	transport.mu.Lock()
	defer transport.mu.Unlock()
	out := make([]chunkUpdate, 0, len(transport.sends))
	for _, raw := range transport.sends {
		var envelope struct {
			Params struct {
				Update struct {
					SessionUpdate string `json:"sessionUpdate"`
					MessageID     string `json:"messageId"`
					Content       *struct {
						Text string `json:"text"`
					} `json:"content"`
					Meta Meta `json:"_meta"`
				} `json:"update"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			t.Fatalf("decode notification: %v", err)
		}
		u := envelope.Params.Update
		if u.SessionUpdate != "agent_message_chunk" && u.SessionUpdate != "agent_thought_chunk" {
			continue
		}
		chunk := chunkUpdate{
			SessionUpdate: u.SessionUpdate,
			MessageID:     u.MessageID,
			Meta:          u.Meta,
		}
		if u.Content != nil {
			chunk.Text = u.Content.Text
		}
		out = append(out, chunk)
	}
	return out
}

func TestSubagentStreamForwardsTokens(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})
	srv.bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID: "sub-1", AgentName: "explorer", ParentAgentID: orch.ID,
	})

	srv.bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID: orch.ID, AgentName: "orchestrator", Content: "main token",
	})
	srv.bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID: "sub-1", AgentName: "explorer", Reasoning: "plan ",
	})
	srv.bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID: "sub-1", AgentName: "explorer", Reasoning: "more",
	})
	srv.bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID: "sub-1", AgentName: "explorer", Content: "Hel",
	})
	srv.bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID: "sub-1", AgentName: "explorer", Content: "lo ",
	})
	srv.bus.Publish(agent.TopicAgentToken, agent.AgentToken{
		AgentID: "sub-1", AgentName: "explorer", Content: "world",
	})
	srv.bus.Publish(agent.TopicAgentMessage, agent.AgentMessage{
		AgentID:   "sub-1",
		AgentName: "explorer",
		Message: llm.Message{
			Role:      llm.RoleAssistant,
			Content:   "Hello world",
			Reasoning: "plan more",
		},
	})

	chunks := collectChunkUpdates(t, transport)
	var thoughts, texts []chunkUpdate
	for _, chunk := range chunks {
		agentID, _ := chunk.Meta["com.pegg/agentId"].(string)
		if agentID == orch.ID {
			t.Fatalf("main agent token must not be forwarded: %+v", chunk)
		}
		if agentID != "sub-1" {
			continue
		}
		if name, _ := chunk.Meta["com.pegg/agentName"].(string); name != "explorer" {
			t.Fatalf("chunk meta agentName = %q, want explorer", name)
		}
		switch chunk.SessionUpdate {
		case "agent_thought_chunk":
			thoughts = append(thoughts, chunk)
		case "agent_message_chunk":
			texts = append(texts, chunk)
		}
	}

	if len(thoughts) != 2 {
		t.Fatalf("thought chunks = %d, want 2: %+v", len(thoughts), thoughts)
	}
	if thoughts[0].MessageID == "" || thoughts[0].MessageID != thoughts[1].MessageID {
		t.Fatalf("thought message ids = %q, %q", thoughts[0].MessageID, thoughts[1].MessageID)
	}
	if got := thoughts[0].Text + thoughts[1].Text; got != "plan more" {
		t.Fatalf("thought text = %q, want plan more", got)
	}

	if len(texts) != 3 {
		t.Fatalf("text chunks = %d, want 3: %+v", len(texts), texts)
	}
	if texts[0].MessageID == "" {
		t.Fatal("text chunk missing message id")
	}
	for _, chunk := range texts[1:] {
		if chunk.MessageID != texts[0].MessageID {
			t.Fatalf("text message ids = %q, %q", texts[0].MessageID, chunk.MessageID)
		}
	}
	if got := texts[0].Text + texts[1].Text + texts[2].Text; got != "Hello world" {
		t.Fatalf("text = %q, want Hello world", got)
	}
}

func TestSubagentStreamFallsBackToFinalMessage(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})
	srv.bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID: "sub-1", AgentName: "explorer", ParentAgentID: orch.ID,
	})
	srv.bus.Publish(agent.TopicAgentMessage, agent.AgentMessage{
		AgentID:   "sub-1",
		AgentName: "explorer",
		Message: llm.Message{
			Role:      llm.RoleAssistant,
			Content:   "final answer",
			Reasoning: "reason",
		},
	})

	chunks := collectChunkUpdates(t, transport)
	if len(chunks) != 2 {
		t.Fatalf("chunks = %d, want 2: %+v", len(chunks), chunks)
	}
	if chunks[0].SessionUpdate != "agent_thought_chunk" || chunks[0].Text != "reason" {
		t.Fatalf("thought chunk = %+v", chunks[0])
	}
	if chunks[1].SessionUpdate != "agent_message_chunk" || chunks[1].Text != "final answer" {
		t.Fatalf("message chunk = %+v", chunks[1])
	}
	for _, chunk := range chunks {
		if chunk.MessageID == "" {
			t.Fatalf("missing message id: %+v", chunk)
		}
		if got, _ := chunk.Meta["com.pegg/agentId"].(string); got != "sub-1" {
			t.Fatalf("agentId = %q, want sub-1", got)
		}
		if got, _ := chunk.Meta["com.pegg/agentName"].(string); got != "explorer" {
			t.Fatalf("agentName = %q, want explorer", got)
		}
	}
}

func TestSubagentStreamIsForwarded(t *testing.T) {
	srv := newTestServer(t)
	transport := newBufferTransport()
	srv.transport = transport

	orch, err := srv.newAgentFn()
	if err != nil {
		t.Fatal(err)
	}
	srv.addSession(&ACPSession{ID: "acp-1", Agent: orch, Cwd: "/tmp", PeggSessionID: "pegg-1"})
	srv.bus.Publish(agent.TopicAgentStarted, agent.AgentStarted{
		AgentID: "sub-1", AgentName: "explorer", ParentAgentID: orch.ID,
	})

	srv.bus.Publish(agent.TopicAgentMessage, agent.AgentMessage{
		AgentID: "sub-1", AgentName: "explorer", Message: llm.AssistantMessage("did the thing"),
	})
	srv.bus.Publish(agent.TopicAgentToolCall, agent.AgentToolCall{
		AgentID: "sub-1", AgentName: "explorer",
		Call: llm.ToolCall{ID: "c1", Type: "function", Function: llm.Function{Name: "bash", Arguments: `{"command":"echo hi"}`}},
	})
	srv.bus.Publish(agent.TopicAgentToolOutput, agent.AgentToolOutput{
		AgentID: "sub-1", AgentName: "explorer", CallID: "c1", ToolName: "bash", Chunk: "hi\n",
	})
	srv.bus.Publish(agent.TopicAgentToolResult, agent.AgentToolResult{
		AgentID: "sub-1", AgentName: "explorer", CallID: "c1", ToolName: "bash", Output: "Exit code: 0\nstdout:\nhi\n",
	})

	srv.bus.Publish(agent.TopicAgentMessage, agent.AgentMessage{
		AgentID: orch.ID, AgentName: "orchestrator", Message: llm.AssistantMessage("main answer"),
	})

	var sawMessage, sawToolCall, sawToolStream, sawToolResult, sawMain bool
	for _, update := range collectUpdates(t, transport) {
		agentID, _ := update.Meta["com.pegg/agentId"].(string)
		switch update.SessionUpdate {
		case "agent_message_chunk":
			if agentID == "sub-1" {
				sawMessage = true
				if update.MessageID == "" {
					t.Fatal("the subagent message needs an id")
				}
			}
			if agentID == orch.ID {
				sawMain = true
			}
		case "tool_call":
			if agentID == "sub-1" && update.Name == "bash" && update.ToolCallID == "c1" {
				sawToolCall = true
			}
		case "tool_call_update":
			if agentID == "sub-1" && update.Status == string(ToolCallInProgress) && update.RawOutput == "hi\n" {
				sawToolStream = true
			}
			if agentID == "sub-1" && update.RawOutput == "Exit code: 0\nstdout:\nhi\n" {
				sawToolResult = true
			}
		}
	}
	if !sawMessage {
		t.Fatal("the subagent message was not forwarded")
	}
	if !sawToolCall {
		t.Fatal("the subagent tool call was not forwarded")
	}
	if !sawToolStream {
		t.Fatal("the subagent tool output stream was not forwarded")
	}
	if !sawToolResult {
		t.Fatal("the subagent tool result was not forwarded")
	}
	if sawMain {
		t.Fatal("the orchestrator message must not be forwarded twice")
	}
}
