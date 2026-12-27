//go:build e2e

package acpclient

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/e2e/harness"
)

const (
	e2eOpTimeout  = 60 * time.Second
	e2ePollWindow = 20 * time.Second
)

type collectedUpdate struct {
	sessionID string
	raw       json.RawMessage
}

type collectedNotification struct {
	method string
	params json.RawMessage
}

type collectedRequest struct {
	requestID string
	method    string
	params    json.RawMessage
}

type eventLog struct {
	mu            sync.Mutex
	updates       []collectedUpdate
	notifications []collectedNotification
	requests      []collectedRequest
	statuses      []Status
	signal        chan struct{}
}

func newEventLog() *eventLog {
	return &eventLog{signal: make(chan struct{}, 1)}
}

func (l *eventLog) poke() {
	select {
	case l.signal <- struct{}{}:
	default:
	}
}

func (l *eventLog) addUpdate(sessionID string, raw json.RawMessage) {
	cp := append(json.RawMessage(nil), raw...)
	l.mu.Lock()
	l.updates = append(l.updates, collectedUpdate{sessionID: sessionID, raw: cp})
	l.mu.Unlock()
	l.poke()
}

func (l *eventLog) addNotification(method string, params json.RawMessage) {
	cp := append(json.RawMessage(nil), params...)
	l.mu.Lock()
	l.notifications = append(l.notifications, collectedNotification{method: method, params: cp})
	l.mu.Unlock()
	l.poke()
}

func (l *eventLog) addRequest(requestID, method string, params json.RawMessage) {
	cp := append(json.RawMessage(nil), params...)
	l.mu.Lock()
	l.requests = append(l.requests, collectedRequest{requestID: requestID, method: method, params: cp})
	l.mu.Unlock()
	l.poke()
}

func (l *eventLog) addStatus(status Status) {
	l.mu.Lock()
	l.statuses = append(l.statuses, status)
	l.mu.Unlock()
	l.poke()
}

func (l *eventLog) updateSnapshot() []collectedUpdate {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]collectedUpdate(nil), l.updates...)
}

func (l *eventLog) requestSnapshot() []collectedRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]collectedRequest(nil), l.requests...)
}

func (l *eventLog) notificationSnapshot() []collectedNotification {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]collectedNotification(nil), l.notifications...)
}

type updateView struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content"`
	ToolCallID    string          `json:"toolCallId"`
	Title         string          `json:"title"`
	Name          string          `json:"name"`
	Status        string          `json:"status"`
	MessageID     string          `json:"messageId"`
	CurrentModeId string          `json:"currentModeId"`
	Meta          Meta            `json:"_meta"`
}

func (u updateView) contentText() string {
	if len(u.Content) == 0 || string(u.Content) == "null" {
		return ""
	}
	var block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(u.Content, &block); err == nil {
		return block.Text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(u.Content, &blocks); err == nil {
		var b strings.Builder
		for _, item := range blocks {
			if item.Type == "" || item.Type == "text" {
				b.WriteString(item.Text)
			}
		}
		return b.String()
	}
	return ""
}

func decodeUpdate(raw json.RawMessage) (updateView, bool) {
	var u updateView
	if err := json.Unmarshal(raw, &u); err != nil {
		return u, false
	}
	return u, true
}

func metaString(meta Meta, key string) string {
	if meta == nil {
		return ""
	}
	if v, ok := meta[key].(string); ok {
		return v
	}
	return ""
}

func metaBool(meta Meta, key string) bool {
	if meta == nil {
		return false
	}
	v, _ := meta[key].(bool)
	return v
}

func metaInt(meta Meta, key string) int {
	if meta == nil {
		return 0
	}
	switch v := meta[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

func waitUntil(t *testing.T, timeout time.Duration, log *eventLog, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("timed out after %s waiting for %s", timeout, desc)
		}
		if log != nil {
			select {
			case <-log.signal:
			case <-time.After(min(remaining, 25*time.Millisecond)):
			}
			continue
		}
		time.Sleep(min(remaining, 25*time.Millisecond))
	}
}

func updatesMatching(log *eventLog, pred func(sessionID string, u updateView) bool) []updateView {
	out := make([]updateView, 0)
	for _, item := range log.updateSnapshot() {
		u, ok := decodeUpdate(item.raw)
		if !ok {
			continue
		}
		if pred(item.sessionID, u) {
			out = append(out, u)
		}
	}
	return out
}

func assistantText(log *eventLog, sessionID string) string {
	var b strings.Builder
	for _, u := range updatesMatching(log, func(sid string, u updateView) bool {
		return sid == sessionID && u.SessionUpdate == "agent_message_chunk" && !metaBool(u.Meta, "com.pegg/historyPage")
	}) {
		b.WriteString(u.contentText())
	}
	return b.String()
}

func requestsMatching(log *eventLog, method string) []collectedRequest {
	out := make([]collectedRequest, 0)
	for _, req := range log.requestSnapshot() {
		if req.method == method {
			out = append(out, req)
		}
	}
	return out
}

func startRawClient(t *testing.T, ws *harness.Workspace) (*Client, *eventLog) {
	t.Helper()
	log := newEventLog()
	client := New(Options{
		Binary:  harness.BinaryPath(t),
		Cwd:     ws.Root,
		Env:     ws.Env(),
		Version: "e2e",
		Callbacks: Callbacks{
			OnUpdate:        log.addUpdate,
			OnNotification:  log.addNotification,
			OnServerRequest: log.addRequest,
			OnStatus:        log.addStatus,
			ReadTextFile: func(path string) (string, error) {
				data, err := os.ReadFile(path)
				if err != nil {
					return "", err
				}
				return string(data), nil
			},
		},
	})
	if err := client.Start(context.Background()); err != nil {
		t.Fatalf("start acp client: %v", err)
	}
	t.Cleanup(client.Close)
	return client, log
}

func request(t *testing.T, client *Client, timeout time.Duration, method string, params any) json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	raw, err := client.Request(ctx, method, params)
	if err != nil {
		t.Fatalf("acp %s: %v", method, err)
	}
	return raw
}

func initializeClient(t *testing.T, client *Client) InitializeResult {
	t.Helper()
	raw := request(t, client, e2eOpTimeout, "initialize", InitializeParams{
		ProtocolVersion: 1,
		ClientInfo:      ClientInfo{Name: "pegg-desktop-e2e", Title: "Pegg Desktop E2E", Version: "e2e"},
		ClientCapabilities: ClientCapabilities{
			FS:       &FSCapabilities{ReadTextFile: true},
			Terminal: true,
			Session: &ClientSessionCaps{
				Compaction: &struct{}{},
				Notices:    &struct{}{},
			},
		},
	})
	var res InitializeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode initialize: %v", err)
	}
	return res
}

type testSession struct {
	ACPID  string
	PeggID string
	Result SessionNewResult
}

func createSession(t *testing.T, client *Client, ws *harness.Workspace) testSession {
	t.Helper()
	raw := request(t, client, e2eOpTimeout, "session/new", SessionNewParams{Cwd: ws.Root})
	var res SessionNewResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode session/new: %v", err)
	}
	peggID := metaString(res.Meta, "com.pegg/sessionId")
	if res.SessionID == "" || peggID == "" {
		t.Fatalf("session/new result = %s", raw)
	}
	return testSession{ACPID: res.SessionID, PeggID: peggID, Result: res}
}

func setSessionModel(t *testing.T, client *Client, sessionID, modelID string) map[string]string {
	t.Helper()
	raw := request(t, client, e2eOpTimeout, "_pegg/session/set_model", SessionSetModelParams{
		SessionID: sessionID,
		Provider:  "e2e",
		Model:     modelID,
	})
	var res map[string]string
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode set_model: %v", err)
	}
	if res["model"] != modelID || res["provider"] == "" {
		t.Fatalf("set_model result = %v, want model %s", res, modelID)
	}
	return res
}

func sendPrompt(t *testing.T, client *Client, sessionID, text string) SessionPromptResult {
	t.Helper()
	raw := request(t, client, e2eOpTimeout, "session/prompt", SessionPromptParams{
		SessionID: sessionID,
		Prompt:    []ContentBlock{{Type: "text", Text: text}},
	})
	var res SessionPromptResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode session/prompt: %v", err)
	}
	return res
}

type promptOutcome struct {
	raw json.RawMessage
	err error
}

func startPrompt(client *Client, sessionID, text string) <-chan promptOutcome {
	done := make(chan promptOutcome, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), e2eOpTimeout)
		defer cancel()
		raw, err := client.Request(ctx, "session/prompt", SessionPromptParams{
			SessionID: sessionID,
			Prompt:    []ContentBlock{{Type: "text", Text: text}},
		})
		done <- promptOutcome{raw: raw, err: err}
	}()
	return done
}

func awaitPrompt(t *testing.T, done <-chan promptOutcome, timeout time.Duration) SessionPromptResult {
	t.Helper()
	select {
	case out := <-done:
		if out.err != nil {
			t.Fatalf("session/prompt: %v", out.err)
		}
		var res SessionPromptResult
		if err := json.Unmarshal(out.raw, &res); err != nil {
			t.Fatalf("decode session/prompt: %v", err)
		}
		return res
	case <-time.After(timeout):
		t.Fatalf("session/prompt did not return within %s", timeout)
	}
	return SessionPromptResult{}
}

func TestE2EClientInitializeAndModels(t *testing.T) {
	ws := harness.NewWorkspace(t)
	client, _ := startRawClient(t, ws)

	init := initializeClient(t, client)
	if init.ProtocolVersion != 1 {
		t.Fatalf("protocolVersion = %d, want 1", init.ProtocolVersion)
	}
	if init.AgentInfo == nil || init.AgentInfo.Name == "" || init.AgentInfo.Version == "" {
		t.Fatalf("agentInfo = %+v", init.AgentInfo)
	}
	if !init.AgentCapabilities.LoadSession {
		t.Fatalf("loadSession capability missing: %+v", init.AgentCapabilities)
	}
	if init.AgentCapabilities.SessionCaps == nil || init.AgentCapabilities.SessionCaps.List == nil {
		t.Fatalf("session list capability missing: %+v", init.AgentCapabilities.SessionCaps)
	}
	caps := init.Pegg()
	if caps == nil || !caps.Models || !caps.Permissions || !caps.Ask || !caps.History {
		t.Fatalf("pegg capabilities = %+v", caps)
	}

	raw := request(t, client, e2eOpTimeout, "_pegg/models", map[string]string{})
	var models ModelListResult
	if err := json.Unmarshal(raw, &models); err != nil {
		t.Fatalf("decode _pegg/models: %v", err)
	}
	seen := map[string]bool{}
	for _, entry := range models.Models {
		seen[entry.Model.ID] = true
		if strings.Contains(strings.ToLower(entry.Model.ID), "decision") {
			t.Fatalf("decision model leaked into LLM model list: %+v", entry)
		}
		if entry.Provider != "e2e" {
			t.Fatalf("model provider = %q, want e2e", entry.Provider)
		}
	}
	for _, id := range []string{fixtures.ModelEcho, fixtures.ModelTools, fixtures.ModelEdit, fixtures.ModelPermission, fixtures.ModelSlow} {
		if !seen[id] {
			t.Fatalf("_pegg/models missing scenario model %q", id)
		}
	}
	decisionSeen := map[string]bool{}
	for _, entry := range models.DecisionModels {
		decisionSeen[entry.Model.ID] = true
	}
	for _, id := range []string{fixtures.ModelDecisionAllow, fixtures.ModelDecisionDeny} {
		if !decisionSeen[id] {
			t.Fatalf("decisionModels missing %q: %+v", id, models.DecisionModels)
		}
		if seen[id] {
			t.Fatalf("decision model %q also listed in models", id)
		}
	}
	if models.Preferred == nil || models.Preferred.Model.ID == "" {
		t.Fatalf("preferred model missing: %+v", models.Preferred)
	}
}

func TestE2EClientPromptEditAndHistory(t *testing.T) {
	ws := harness.NewWorkspace(t)
	if ws.Server != nil {
		ws.Server.ResetRequests()
	}
	client, log := startRawClient(t, ws)
	initializeClient(t, client)
	sess := createSession(t, client, ws)
	setSessionModel(t, client, sess.ACPID, fixtures.ModelEdit)

	res := sendPrompt(t, client, sess.ACPID, "write the e2e file")
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}

	waitUntil(t, e2ePollWindow, log, "write tool call", func() bool {
		return len(updatesMatching(log, func(sid string, u updateView) bool {
			return sid == sess.ACPID && u.SessionUpdate == "tool_call" && u.Name == "write" && u.Status == "pending"
		})) > 0
	})
	waitUntil(t, e2ePollWindow, log, "write tool completion", func() bool {
		return len(updatesMatching(log, func(sid string, u updateView) bool {
			return sid == sess.ACPID && u.SessionUpdate == "tool_call_update" && u.ToolCallID == "call_e2e_write" && u.Status == "completed"
		})) > 0
	})
	waitUntil(t, e2ePollWindow, log, "final assistant text", func() bool {
		return strings.Contains(assistantText(log, sess.ACPID), "E2E edit complete")
	})

	if got := ws.ReadFile(fixtures.EditedFileName); got != fixtures.EditedContent {
		t.Fatalf("%s = %q, want %q", fixtures.EditedFileName, got, fixtures.EditedContent)
	}

	if ws.Server != nil {
		found := false
		for _, rec := range ws.Server.Requests() {
			if rec.Path == "/v1/chat/completions" && strings.Contains(string(rec.Body), `"model":"`+fixtures.ModelEdit+`"`) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("mock LLM request log has no chat completion for model %q", fixtures.ModelEdit)
		}
	}

	raw := request(t, client, e2eOpTimeout, "_pegg/session/history", SessionHistoryParams{
		SessionID: sess.PeggID,
		Limit:     100,
	})
	var hist SessionHistoryResult
	if err := json.Unmarshal(raw, &hist); err != nil {
		t.Fatalf("decode history result: %v", err)
	}
	if hist.OldestSeq == 0 {
		t.Fatalf("history oldestSeq = 0, want stored messages: %s", raw)
	}
	waitUntil(t, e2ePollWindow, log, "history page updates", func() bool {
		users := updatesMatching(log, func(sid string, u updateView) bool {
			return sid == sess.PeggID && u.SessionUpdate == "user_message_chunk" &&
				metaBool(u.Meta, "com.pegg/historyPage") &&
				strings.Contains(u.contentText(), "write the e2e file")
		})
		assistants := updatesMatching(log, func(sid string, u updateView) bool {
			return sid == sess.PeggID && u.SessionUpdate == "agent_message_chunk" &&
				metaBool(u.Meta, "com.pegg/historyPage") &&
				strings.Contains(u.contentText(), "E2E edit complete")
		})
		return len(users) > 0 && len(assistants) > 0
	})
}

func TestE2EClientPermissionApproveAndReject(t *testing.T) {
	cases := []struct {
		name     string
		option   string
		wantFile bool
	}{
		{name: "approve", option: "allow_once", wantFile: true},
		{name: "reject", option: "reject_once", wantFile: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := harness.SetupWorkspace(t, func(cfg *config.Config) {
				cfg.Permission = &config.PermissionConfig{
					Default: "allow",
					Rules:   map[string]string{"bash": "ask"},
				}
			})
			client, log := startRawClient(t, ws)
			initializeClient(t, client)
			sess := createSession(t, client, ws)
			setSessionModel(t, client, sess.ACPID, fixtures.ModelPermission)

			done := startPrompt(client, sess.ACPID, "run the permission probe")

			waitUntil(t, e2ePollWindow, log, "permission request", func() bool {
				return len(requestsMatching(log, "session/request_permission")) > 0
			})
			req := requestsMatching(log, "session/request_permission")[0]
			var params PermissionParams
			if err := json.Unmarshal(req.params, &params); err != nil {
				t.Fatalf("decode permission params: %v", err)
			}
			if params.SessionID != sess.ACPID {
				t.Fatalf("permission sessionId = %q, want %q", params.SessionID, sess.ACPID)
			}
			optionFound := false
			for _, opt := range params.Options {
				if opt.OptionID == tc.option {
					optionFound = true
					break
				}
			}
			if !optionFound {
				t.Fatalf("permission options = %+v, missing %q", params.Options, tc.option)
			}
			if err := client.Respond(req.requestID, map[string]any{
				"outcome": map[string]string{"outcome": "selected", "optionId": tc.option},
			}); err != nil {
				t.Fatalf("respond permission: %v", err)
			}

			deadline := time.Now().Add(e2ePollWindow)
			answeredAsks := map[string]bool{}
			var out promptOutcome
		waitPrompt:
			for {
				for _, askReq := range requestsMatching(log, "_pegg/ask") {
					if answeredAsks[askReq.requestID] {
						continue
					}
					answeredAsks[askReq.requestID] = true
					if err := client.Respond(askReq.requestID, map[string]any{
						"answers": map[string]string{"reason": "rejected by e2e"},
					}); err != nil {
						t.Fatalf("respond permission reason ask: %v", err)
					}
				}
				select {
				case out = <-done:
					break waitPrompt
				case <-time.After(25 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					t.Fatal("timed out waiting for prompt after permission response")
				}
			}
			if out.err != nil {
				t.Fatalf("session/prompt: %v", out.err)
			}
			var res SessionPromptResult
			if err := json.Unmarshal(out.raw, &res); err != nil {
				t.Fatalf("decode prompt result: %v", err)
			}
			if res.StopReason != "end_turn" {
				t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
			}

			waitUntil(t, e2ePollWindow, log, "permission final text", func() bool {
				return strings.Contains(assistantText(log, sess.ACPID), "E2E permission output")
			})
			path := ws.Path(fixtures.PermissionProbeFileName)
			data, err := os.ReadFile(path)
			if tc.wantFile {
				if err != nil {
					t.Fatalf("read %s: %v", fixtures.PermissionProbeFileName, err)
				}
				if string(data) != fixtures.PermissionOutput {
					t.Fatalf("%s = %q, want %q", fixtures.PermissionProbeFileName, string(data), fixtures.PermissionOutput)
				}
				if !strings.Contains(assistantText(log, sess.ACPID), "E2E permission output") {
					t.Fatalf("assistant text missing final output: %q", assistantText(log, sess.ACPID))
				}
			} else {
				if err == nil {
					t.Fatalf("%s exists after rejection: %q", fixtures.PermissionProbeFileName, string(data))
				}
				if !os.IsNotExist(err) {
					t.Fatalf("read %s: %v", fixtures.PermissionProbeFileName, err)
				}
				finalText := strings.ToLower(assistantText(log, sess.ACPID))
				if !strings.Contains(finalText, "permission denied") || !strings.Contains(finalText, "rejected by e2e") {
					t.Fatalf("assistant text missing rejection: %q", assistantText(log, sess.ACPID))
				}
			}
		})
	}
}

func TestE2EClientAskFlow(t *testing.T) {
	ws := harness.NewWorkspace(t)
	client, log := startRawClient(t, ws)
	initializeClient(t, client)
	sess := createSession(t, client, ws)
	setSessionModel(t, client, sess.ACPID, fixtures.ModelAsk)

	done := startPrompt(client, sess.ACPID, "ask the e2e question")

	waitUntil(t, e2ePollWindow, log, "_pegg/ask request", func() bool {
		return len(requestsMatching(log, "_pegg/ask")) > 0
	})
	req := requestsMatching(log, "_pegg/ask")[0]
	var params AskParams
	if err := json.Unmarshal(req.params, &params); err != nil {
		t.Fatalf("decode ask params: %v", err)
	}
	if params.SessionID != sess.ACPID {
		t.Fatalf("ask sessionId = %q, want %q", params.SessionID, sess.ACPID)
	}
	foundQuestion := false
	for _, q := range params.Questions {
		if q.ID == fixtures.AskQuestionID {
			foundQuestion = true
			if q.Question != fixtures.AskQuestionText {
				t.Fatalf("question text = %q, want %q", q.Question, fixtures.AskQuestionText)
			}
		}
	}
	if !foundQuestion {
		t.Fatalf("ask questions = %+v, missing %q", params.Questions, fixtures.AskQuestionID)
	}
	const answer = "E2E-ANSWER-42"
	if err := client.Respond(req.requestID, map[string]any{
		"answers": map[string]string{fixtures.AskQuestionID: answer},
	}); err != nil {
		t.Fatalf("respond ask: %v", err)
	}

	res := awaitPrompt(t, done, e2ePollWindow)
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}
	waitUntil(t, e2ePollWindow, log, "ask final text", func() bool {
		return strings.Contains(assistantText(log, sess.ACPID), answer)
	})
}

func TestE2EClientCancelAutoReverts(t *testing.T) {
	ws := harness.NewWorkspace(t)
	client, log := startRawClient(t, ws)
	initializeClient(t, client)
	sess := createSession(t, client, ws)
	setSessionModel(t, client, sess.ACPID, fixtures.ModelSlow)

	done := startPrompt(client, sess.ACPID, "start the slow prompt")
	waitUntil(t, e2ePollWindow, log, "slow initial content", func() bool {
		return strings.Contains(assistantText(log, sess.ACPID), fixtures.SlowInitialContent)
	})

	canceledAt := time.Now()
	if err := client.Notify("session/cancel", map[string]any{"sessionId": sess.ACPID}); err != nil {
		t.Fatalf("notify session/cancel: %v", err)
	}
	res := awaitPrompt(t, done, 3*time.Second)
	if elapsed := time.Since(canceledAt); elapsed >= 3*time.Second {
		t.Fatalf("cancel returned after %s, want promptly within 3s", elapsed)
	}
	if res.StopReason != "cancelled" {
		t.Fatalf("stopReason = %q, want cancelled", res.StopReason)
	}
	if _, ok := res.Meta["com.pegg/autoRevert"]; !ok {
		t.Fatalf("autoRevert meta missing: %+v", res.Meta)
	}

	raw := request(t, client, e2eOpTimeout, "_pegg/session/history", SessionHistoryParams{
		SessionID: sess.PeggID,
		Limit:     100,
	})
	var hist SessionHistoryResult
	if err := json.Unmarshal(raw, &hist); err != nil {
		t.Fatalf("decode history after cancel: %v", err)
	}
	if hist.OldestSeq != 0 || hist.HasMore {
		t.Fatalf("history after auto-revert = %s, want empty", raw)
	}

	raw = request(t, client, e2eOpTimeout, "session/list", SessionListParams{Cwd: ws.Root})
	var list SessionListResult
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode session/list: %v", err)
	}
	for _, item := range list.Sessions {
		if item.SessionID == sess.PeggID {
			t.Fatalf("auto-reverted session still listed: %+v", item)
		}
	}
}

func listSessions(t *testing.T, client *Client, cwd string) SessionListResult {
	t.Helper()
	raw := request(t, client, e2eOpTimeout, "session/list", SessionListParams{Cwd: cwd})
	var list SessionListResult
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode session/list: %v", err)
	}
	return list
}

func findListedSession(list SessionListResult, id string) (SessionInfo, bool) {
	for _, item := range list.Sessions {
		if item.SessionID == id {
			return item, true
		}
	}
	return SessionInfo{}, false
}

func TestE2EClientSessionOperations(t *testing.T) {
	ws := harness.NewWorkspace(t)
	client, log := startRawClient(t, ws)
	initializeClient(t, client)
	sess := createSession(t, client, ws)
	setSessionModel(t, client, sess.ACPID, fixtures.ModelEcho)

	res := sendPrompt(t, client, sess.ACPID, "remember this answer")
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}
	waitUntil(t, e2ePollWindow, log, "echo final text", func() bool {
		return strings.Contains(assistantText(log, sess.ACPID), "E2E echo: remember this answer")
	})
	res = sendPrompt(t, client, sess.ACPID, "second turn")
	if res.StopReason != "end_turn" {
		t.Fatalf("second stopReason = %q, want end_turn", res.StopReason)
	}
	waitUntil(t, e2ePollWindow, log, "second echo final text", func() bool {
		return strings.Contains(assistantText(log, sess.ACPID), "E2E echo: second turn")
	})

	request(t, client, e2eOpTimeout, "_pegg/session/rename", SessionRenameParams{
		SessionID: sess.ACPID,
		Title:     "Renamed E2E Session",
	})
	waitUntil(t, e2ePollWindow, log, "renamed session listed", func() bool {
		item, ok := findListedSession(listSessions(t, client, ws.Root), sess.PeggID)
		return ok && item.Title == "Renamed E2E Session"
	})

	setSessionModel(t, client, sess.ACPID, fixtures.ModelTools)
	request(t, client, e2eOpTimeout, "session/set_mode", SessionSetModeParams{
		SessionID: sess.ACPID,
		ModeID:    "plan",
	})
	waitUntil(t, e2ePollWindow, log, "mode update", func() bool {
		return len(updatesMatching(log, func(sid string, u updateView) bool {
			return sid == sess.ACPID && u.SessionUpdate == "current_mode_update" && u.CurrentModeId == "plan"
		})) > 0
	})
	item, ok := findListedSession(listSessions(t, client, ws.Root), sess.PeggID)
	if !ok {
		t.Fatal("session missing from list after model/mode change")
	}
	if got := metaString(item.Meta, "com.pegg/model"); got != fixtures.ModelTools {
		t.Fatalf("listed model = %q, want %q", got, fixtures.ModelTools)
	}
	if got := metaString(item.Meta, "com.pegg/mode"); got != "plan" {
		t.Fatalf("listed mode = %q, want plan", got)
	}

	raw := request(t, client, e2eOpTimeout, "_pegg/session/history", SessionHistoryParams{
		SessionID: sess.PeggID,
		Limit:     100,
	})
	var hist SessionHistoryResult
	if err := json.Unmarshal(raw, &hist); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if hist.OldestSeq == 0 {
		t.Fatalf("history missing stored messages: %s", raw)
	}
	waitUntil(t, e2ePollWindow, log, "history page chunks", func() bool {
		return len(updatesMatching(log, func(sid string, u updateView) bool {
			return sid == sess.PeggID && u.SessionUpdate == "user_message_chunk" &&
				metaBool(u.Meta, "com.pegg/historyPage") &&
				u.contentText() == "remember this answer"
		})) > 0
	})

	index := 1
	raw = request(t, client, e2eOpTimeout, "_pegg/session/fork", SessionForkParams{
		SessionID:        sess.ACPID,
		UserMessageIndex: &index,
	})
	var fork SessionForkResult
	if err := json.Unmarshal(raw, &fork); err != nil {
		t.Fatalf("decode fork: %v", err)
	}
	if fork.SessionID == "" || fork.SessionID == sess.PeggID {
		t.Fatalf("fork result = %s", raw)
	}
	if fork.ParentID != sess.PeggID {
		t.Fatalf("fork parentId = %q, want %q", fork.ParentID, sess.PeggID)
	}

	raw = request(t, client, e2eOpTimeout, "session/load", SessionLoadParams{
		SessionID:    fork.SessionID,
		Cwd:          ws.Root,
		HistoryLimit: 100,
	})
	var loaded SessionStateResult
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatalf("decode load: %v", err)
	}
	if got := metaInt(loaded.Meta, "com.pegg/oldestSeq"); got == 0 {
		t.Fatalf("loaded fork oldestSeq = 0: %s", raw)
	}
	waitUntil(t, e2ePollWindow, log, "fork history chunk", func() bool {
		return len(updatesMatching(log, func(sid string, u updateView) bool {
			return sid == fork.SessionID && u.SessionUpdate == "user_message_chunk" &&
				!metaBool(u.Meta, "com.pegg/historyPage") &&
				u.contentText() == "remember this answer"
		})) > 0
	})

	request(t, client, e2eOpTimeout, "session/delete", SessionIDParams{SessionID: fork.SessionID})
	waitUntil(t, e2ePollWindow, log, "fork removed from list", func() bool {
		_, ok := findListedSession(listSessions(t, client, ws.Root), fork.SessionID)
		return !ok
	})

	revertIndex := 0
	raw = request(t, client, e2eOpTimeout, "_pegg/session/revert", SessionForkParams{
		SessionID:        sess.ACPID,
		UserMessageIndex: &revertIndex,
	})
	var reverted SessionRevertResult
	if err := json.Unmarshal(raw, &reverted); err != nil {
		t.Fatalf("decode revert: %v", err)
	}
	if reverted.Removed == 0 || reverted.SnapshotID == "" {
		t.Fatalf("revert result = %s", raw)
	}
	raw = request(t, client, e2eOpTimeout, "_pegg/session/history", SessionHistoryParams{
		SessionID: sess.PeggID,
		Limit:     100,
	})
	if err := json.Unmarshal(raw, &hist); err != nil {
		t.Fatalf("decode history after revert: %v", err)
	}
	if hist.OldestSeq != 0 || hist.HasMore {
		t.Fatalf("history after revert = %s, want empty", raw)
	}
	raw = request(t, client, e2eOpTimeout, "_pegg/session/undo_revert", SessionUndoRevertParams{
		SessionID:  sess.ACPID,
		SnapshotID: reverted.SnapshotID,
	})
	var undo SessionUndoRevertResult
	if err := json.Unmarshal(raw, &undo); err != nil {
		t.Fatalf("decode undo revert: %v", err)
	}
	if !undo.Restored {
		t.Fatalf("undo revert result = %s", raw)
	}
	raw = request(t, client, e2eOpTimeout, "_pegg/session/history", SessionHistoryParams{
		SessionID: sess.PeggID,
		Limit:     100,
	})
	if err := json.Unmarshal(raw, &hist); err != nil {
		t.Fatalf("decode history after undo: %v", err)
	}
	if hist.OldestSeq == 0 {
		t.Fatalf("history after undo revert = %s, want restored messages", raw)
	}

	request(t, client, e2eOpTimeout, "session/delete", SessionIDParams{SessionID: sess.PeggID})
	waitUntil(t, e2ePollWindow, log, "deleted session removed from list", func() bool {
		_, ok := findListedSession(listSessions(t, client, ws.Root), sess.PeggID)
		return !ok
	})
	for _, notif := range log.notificationSnapshot() {
		if notif.method == "_pegg/sessions_changed" {
			return
		}
	}
	t.Fatal("no _pegg/sessions_changed notification observed")
}
