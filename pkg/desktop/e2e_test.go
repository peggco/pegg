//go:build e2e && gui

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/e2e/harness"
	"github.com/peggco/pegg/pkg/desktop/internal/acpclient"
)

const appE2EPoll = 20 * time.Second

type emittedEvent struct {
	name string
	data any
	raw  json.RawMessage
}

type eventSink struct {
	mu     sync.Mutex
	events []emittedEvent
	signal chan struct{}
}

func newEventSink() *eventSink {
	return &eventSink{signal: make(chan struct{}, 1)}
}

func (s *eventSink) emit(name string, data any) {
	var raw json.RawMessage
	if data != nil {
		if b, err := json.Marshal(data); err == nil {
			raw = append(json.RawMessage(nil), b...)
		}
	}
	s.mu.Lock()
	s.events = append(s.events, emittedEvent{name: name, data: data, raw: raw})
	s.mu.Unlock()
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

func (s *eventSink) snapshot() []emittedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]emittedEvent(nil), s.events...)
}

func waitForEvent(t *testing.T, timeout time.Duration, sink *eventSink, desc string, pred func(emittedEvent) bool) emittedEvent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for _, ev := range sink.snapshot() {
			if pred(ev) {
				return ev
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("timed out after %s waiting for %s", timeout, desc)
		}
		select {
		case <-sink.signal:
		case <-time.After(min(remaining, 25*time.Millisecond)):
		}
	}
}

type desktopUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content"`
	ToolCallID    string          `json:"toolCallId"`
	Title         string          `json:"title"`
	Name          string          `json:"name"`
	Status        string          `json:"status"`
	MessageID     string          `json:"messageId"`
	CurrentModeId string          `json:"currentModeId"`
	Meta          map[string]any  `json:"_meta"`
}

func (u desktopUpdate) contentText() string {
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

type flatUpdate struct {
	sessionID string
	update    desktopUpdate
}

func updatesFromEvent(ev emittedEvent) []flatUpdate {
	if ev.name != "acp:update" {
		return nil
	}
	raw, ok := ev.data.(string)
	if !ok {
		return nil
	}
	var batch struct {
		SessionID string            `json:"sessionId"`
		Updates   []json.RawMessage `json:"updates"`
	}
	if err := json.Unmarshal([]byte(raw), &batch); err != nil {
		return nil
	}
	out := make([]flatUpdate, 0, len(batch.Updates))
	for _, rawUpdate := range batch.Updates {
		var u desktopUpdate
		if err := json.Unmarshal(rawUpdate, &u); err != nil {
			continue
		}
		out = append(out, flatUpdate{sessionID: batch.SessionID, update: u})
	}
	return out
}

func waitForUpdate(t *testing.T, sink *eventSink, desc string, pred func(sessionID string, u desktopUpdate) bool) {
	t.Helper()
	waitForEvent(t, appE2EPoll, sink, desc, func(ev emittedEvent) bool {
		for _, fu := range updatesFromEvent(ev) {
			if pred(fu.sessionID, fu.update) {
				return true
			}
		}
		return false
	})
}

func metaTrue(meta map[string]any, key string) bool {
	if meta == nil {
		return false
	}
	v, _ := meta[key].(bool)
	return v
}

func allAppUpdates(sink *eventSink) []flatUpdate {
	var out []flatUpdate
	for _, ev := range sink.snapshot() {
		out = append(out, updatesFromEvent(ev)...)
	}
	return out
}

func appAssistantText(sink *eventSink, sessionID string) string {
	var b strings.Builder
	for _, fu := range allAppUpdates(sink) {
		if fu.sessionID != sessionID || fu.update.SessionUpdate != "agent_message_chunk" || metaTrue(fu.update.Meta, "com.pegg/historyPage") {
			continue
		}
		b.WriteString(fu.update.contentText())
	}
	return b.String()
}

type appRequestEvent struct {
	RequestID string          `json:"requestId"`
	Params    json.RawMessage `json:"params"`
}

func decodeRequestEvent(ev emittedEvent) (appRequestEvent, bool) {
	if len(ev.raw) == 0 {
		return appRequestEvent{}, false
	}
	var out appRequestEvent
	if err := json.Unmarshal(ev.raw, &out); err != nil || out.RequestID == "" {
		return appRequestEvent{}, false
	}
	return out, true
}

func waitForRequestEvent(t *testing.T, sink *eventSink, name, desc string) appRequestEvent {
	t.Helper()
	ev := waitForEvent(t, appE2EPoll, sink, desc, func(ev emittedEvent) bool {
		if ev.name != name {
			return false
		}
		_, ok := decodeRequestEvent(ev)
		return ok
	})
	req, _ := decodeRequestEvent(ev)
	return req
}

func newHeadlessApp(t *testing.T, ws *harness.Workspace) (*App, *eventSink) {
	t.Helper()
	binaryPath := harness.BinaryPath(t)
	t.Setenv("HOME", ws.Home)
	t.Setenv("PEGG_SCHEDULER", "0")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(ws.Home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(ws.Home, ".cache"))

	app := NewApp()
	sink := newEventSink()
	app.emitFn = sink.emit
	ctx, cancel := context.WithCancel(context.Background())
	app.ctx = ctx

	st, err := app.SetBinaryPath(binaryPath)
	for attempt := 0; (err != nil || !st.Found) && attempt < 2; attempt++ {
		st, err = app.SetBinaryPath(binaryPath)
	}
	if err != nil {
		t.Fatalf("SetBinaryPath: %v", err)
	}
	if !st.Found {
		t.Fatalf("binary not found: %+v", st)
	}
	if _, err := app.OpenWorkspace(ws.Root); err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}
	go app.flushLoop(ctx)
	t.Cleanup(func() {
		cancel()
		app.mu.Lock()
		closing := app.closing
		app.mu.Unlock()
		if !closing {
			app.shutdown(context.Background())
		}
	})
	return app, sink
}

func shutdownHeadlessApp(t *testing.T, app *App) {
	t.Helper()
	app.mu.Lock()
	client := app.client
	app.mu.Unlock()
	if client == nil {
		t.Fatal("app has no ACP client before shutdown")
	}
	app.shutdown(context.Background())
	if client.Running() {
		t.Fatal("ACP client still running after shutdown")
	}
	if _, err := app.NewSession(NewSessionRequest{}); err == nil {
		t.Fatal("NewSession succeeded after shutdown")
	}
}

type appPromptOutcome struct {
	res acpclient.SessionPromptResult
	err error
}

func sendAppPrompt(app *App, sessionID, text string) <-chan appPromptOutcome {
	done := make(chan appPromptOutcome, 1)
	go func() {
		res, err := app.SendPrompt(PromptRequest{SessionID: sessionID, Text: text})
		done <- appPromptOutcome{res: res, err: err}
	}()
	return done
}

func awaitAppPrompt(t *testing.T, done <-chan appPromptOutcome, timeout time.Duration) acpclient.SessionPromptResult {
	t.Helper()
	select {
	case out := <-done:
		if out.err != nil {
			t.Fatalf("SendPrompt: %v", out.err)
		}
		return out.res
	case <-time.After(timeout):
		t.Fatalf("SendPrompt did not return within %s", timeout)
	}
	return acpclient.SessionPromptResult{}
}

func listContains(list SessionListResult, id string) (SessionListItem, bool) {
	for _, item := range list.Sessions {
		if item.ID == id {
			return item, true
		}
	}
	return SessionListItem{}, false
}

func loadingStates(sink *eventSink, sessionID string) (bool, bool) {
	var loading, done bool
	for _, ev := range sink.snapshot() {
		if ev.name != "acp:loading" {
			continue
		}
		var payload struct {
			SessionID string `json:"sessionId"`
			Loading   bool   `json:"loading"`
		}
		if json.Unmarshal(ev.raw, &payload) != nil || payload.SessionID != sessionID {
			continue
		}
		if payload.Loading {
			loading = true
		} else {
			done = true
		}
	}
	return loading, done
}

func TestDesktopAppE2EEditPromptAndShutdown(t *testing.T) {
	ws := harness.NewWorkspace(t)
	app, sink := newHeadlessApp(t, ws)

	info, err := app.NewSession(NewSessionRequest{})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if info.ACPID == "" || info.PeggID == "" || info.Cwd != ws.Root || info.Mode == "" {
		t.Fatalf("session info = %+v", info)
	}
	waitForEvent(t, appE2EPoll, sink, "connected status", func(ev emittedEvent) bool {
		return ev.name == "acp:status" && strings.Contains(string(ev.raw), `"state":"connected"`)
	})
	waitForEvent(t, appE2EPoll, sink, "sessions:changed event", func(ev emittedEvent) bool {
		return ev.name == "sessions:changed"
	})

	caps := app.Capabilities()
	if caps == nil || !caps.Models || !caps.Permissions || !caps.Ask || !caps.History {
		t.Fatalf("capabilities = %+v", caps)
	}
	models, err := app.ListModels("e2e")
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	foundEdit := false
	for _, entry := range models.Models {
		if strings.Contains(strings.ToLower(entry.Model.ID), "decision") {
			t.Fatalf("decision model in LLM list: %+v", entry)
		}
		if entry.Model.ID == fixtures.ModelEdit {
			foundEdit = true
		}
	}
	if !foundEdit {
		t.Fatalf("ListModels missing %q", fixtures.ModelEdit)
	}
	if len(models.DecisionModels) < 2 {
		t.Fatalf("decision models = %+v, want allow/deny", models.DecisionModels)
	}

	updated, err := app.SetModel(info.ACPID, "e2e", fixtures.ModelEdit)
	if err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if updated.Model != fixtures.ModelEdit || updated.Provider != "e2e" {
		t.Fatalf("SetModel info = %+v", updated)
	}

	res, err := app.SendPrompt(PromptRequest{SessionID: info.ACPID, Text: "write the e2e file"})
	if err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}
	waitForUpdate(t, sink, "write tool call event", func(sessionID string, u desktopUpdate) bool {
		return sessionID == info.ACPID && u.SessionUpdate == "tool_call" && u.Name == "write" && u.Status == "pending"
	})
	waitForUpdate(t, sink, "write tool completion event", func(sessionID string, u desktopUpdate) bool {
		return sessionID == info.ACPID && u.SessionUpdate == "tool_call_update" && u.ToolCallID == "call_e2e_write" && u.Status == "completed"
	})
	waitForEvent(t, appE2EPoll, sink, "final assistant message", func(ev emittedEvent) bool {
		return strings.Contains(appAssistantText(sink, info.ACPID), "E2E edit complete")
	})
	if got := ws.ReadFile(fixtures.EditedFileName); got != fixtures.EditedContent {
		t.Fatalf("%s = %q, want %q", fixtures.EditedFileName, got, fixtures.EditedContent)
	}

	list, err := app.ListSessions(ws.Root, false)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if _, ok := listContains(list, info.PeggID); !ok {
		t.Fatalf("session %s missing from list: %+v", info.PeggID, list.Sessions)
	}

	hist, err := app.LoadHistory(LoadHistoryRequest{SessionID: info.ACPID, Limit: 100})
	if err != nil {
		t.Fatalf("LoadHistory: %v", err)
	}
	if hist.OldestSeq == 0 {
		t.Fatalf("history oldestSeq = 0, want stored messages")
	}
	waitForUpdate(t, sink, "history page update", func(sessionID string, u desktopUpdate) bool {
		return sessionID == info.PeggID && u.SessionUpdate == "agent_message_chunk" &&
			metaTrue(u.Meta, "com.pegg/historyPage") &&
			strings.Contains(u.contentText(), "E2E edit complete")
	})

	shutdownHeadlessApp(t, app)
}

func TestDesktopAppE2EPermissionFlows(t *testing.T) {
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
			app, sink := newHeadlessApp(t, ws)
			info, err := app.NewSession(NewSessionRequest{})
			if err != nil {
				t.Fatalf("NewSession: %v", err)
			}
			if _, err := app.SetModel(info.ACPID, "e2e", fixtures.ModelPermission); err != nil {
				t.Fatalf("SetModel: %v", err)
			}
			done := sendAppPrompt(app, info.ACPID, "run the permission probe")

			req := waitForRequestEvent(t, sink, "acp:permission", "acp:permission event")
			var params acpclient.PermissionParams
			if err := json.Unmarshal(req.Params, &params); err != nil {
				t.Fatalf("decode permission params: %v", err)
			}
			if params.SessionID != info.ACPID {
				t.Fatalf("permission sessionId = %q, want %q", params.SessionID, info.ACPID)
			}
			optionFound := false
			for _, opt := range params.Options {
				if opt.OptionID == tc.option {
					optionFound = true
				}
			}
			if !optionFound {
				t.Fatalf("permission options = %+v, missing %q", params.Options, tc.option)
			}
			if err := app.RespondPermission(req.RequestID, tc.option); err != nil {
				t.Fatalf("RespondPermission: %v", err)
			}

			deadline := time.Now().Add(appE2EPoll)
			answered := map[string]bool{}
			var out appPromptOutcome
		waitPrompt:
			for {
				for _, ev := range sink.snapshot() {
					if ev.name != "acp:ask" {
						continue
					}
					askReq, ok := decodeRequestEvent(ev)
					if !ok || answered[askReq.RequestID] {
						continue
					}
					answered[askReq.RequestID] = true
					if err := app.RespondAsk(askReq.RequestID, map[string]string{"reason": "rejected by e2e"}); err != nil {
						t.Fatalf("RespondAsk: %v", err)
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
				t.Fatalf("SendPrompt: %v", out.err)
			}
			if out.res.StopReason != "end_turn" {
				t.Fatalf("stopReason = %q, want end_turn", out.res.StopReason)
			}
			waitForEvent(t, appE2EPoll, sink, "permission final assistant message", func(ev emittedEvent) bool {
				return strings.Contains(appAssistantText(sink, info.ACPID), "E2E permission output")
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
			} else {
				if err == nil {
					t.Fatalf("%s exists after rejection: %q", fixtures.PermissionProbeFileName, string(data))
				}
				if !os.IsNotExist(err) {
					t.Fatalf("read %s: %v", fixtures.PermissionProbeFileName, err)
				}
				finalText := strings.ToLower(appAssistantText(sink, info.ACPID))
				if !strings.Contains(finalText, "permission denied") || !strings.Contains(finalText, "rejected by e2e") {
					t.Fatalf("assistant text missing rejection: %q", appAssistantText(sink, info.ACPID))
				}
			}

			shutdownHeadlessApp(t, app)
		})
	}
}

func TestDesktopAppE2EAskFlow(t *testing.T) {
	ws := harness.NewWorkspace(t)
	app, sink := newHeadlessApp(t, ws)
	info, err := app.NewSession(NewSessionRequest{})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if _, err := app.SetModel(info.ACPID, "e2e", fixtures.ModelAsk); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	done := sendAppPrompt(app, info.ACPID, "ask the e2e question")

	req := waitForRequestEvent(t, sink, "acp:ask", "acp:ask event")
	var params acpclient.AskParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatalf("decode ask params: %v", err)
	}
	if params.SessionID != info.ACPID {
		t.Fatalf("ask sessionId = %q, want %q", params.SessionID, info.ACPID)
	}
	foundQuestion := false
	for _, q := range params.Questions {
		if q.ID == fixtures.AskQuestionID {
			foundQuestion = true
		}
	}
	if !foundQuestion {
		t.Fatalf("ask questions = %+v, missing %q", params.Questions, fixtures.AskQuestionID)
	}
	const answer = "DESKTOP-ANSWER-99"
	if err := app.RespondAsk(req.RequestID, map[string]string{fixtures.AskQuestionID: answer}); err != nil {
		t.Fatalf("RespondAsk: %v", err)
	}
	res := awaitAppPrompt(t, done, appE2EPoll)
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}
	waitForEvent(t, appE2EPoll, sink, "ask final assistant message", func(ev emittedEvent) bool {
		return strings.Contains(appAssistantText(sink, info.ACPID), answer)
	})

	shutdownHeadlessApp(t, app)
}

func TestDesktopAppE2ESessionOperations(t *testing.T) {
	ws := harness.NewWorkspace(t)
	app, sink := newHeadlessApp(t, ws)
	info, err := app.NewSession(NewSessionRequest{})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if _, err := app.SetModel(info.ACPID, "e2e", fixtures.ModelEcho); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	res, err := app.SendPrompt(PromptRequest{SessionID: info.ACPID, Text: "remember this answer"})
	if err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}
	waitForEvent(t, appE2EPoll, sink, "echo final message", func(ev emittedEvent) bool {
		return strings.Contains(appAssistantText(sink, info.ACPID), "E2E echo: remember this answer")
	})
	res, err = app.SendPrompt(PromptRequest{SessionID: info.ACPID, Text: "second turn"})
	if err != nil {
		t.Fatalf("second SendPrompt: %v", err)
	}
	if res.StopReason != "end_turn" {
		t.Fatalf("second stopReason = %q, want end_turn", res.StopReason)
	}
	waitForEvent(t, appE2EPoll, sink, "second echo final message", func(ev emittedEvent) bool {
		return strings.Contains(appAssistantText(sink, info.ACPID), "E2E echo: second turn")
	})

	if err := app.RenameSession(info.ACPID, "Renamed Desktop Session"); err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	waitForEvent(t, appE2EPoll, sink, "sessions:changed after rename", func(ev emittedEvent) bool {
		return ev.name == "sessions:changed"
	})
	list, err := app.ListSessions(ws.Root, false)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	item, ok := listContains(list, info.PeggID)
	if !ok || item.Title != "Renamed Desktop Session" {
		t.Fatalf("renamed session item = %+v (found=%v)", item, ok)
	}

	modeInfo, err := app.SetMode(info.ACPID, "plan")
	if err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if modeInfo.Mode != "plan" {
		t.Fatalf("session mode = %q, want plan", modeInfo.Mode)
	}
	waitForUpdate(t, sink, "mode update event", func(sessionID string, u desktopUpdate) bool {
		return sessionID == info.ACPID && u.SessionUpdate == "current_mode_update" && u.CurrentModeId == "plan"
	})

	hist, err := app.LoadHistory(LoadHistoryRequest{SessionID: info.ACPID, Limit: 100})
	if err != nil {
		t.Fatalf("LoadHistory: %v", err)
	}
	if hist.OldestSeq == 0 {
		t.Fatal("history oldestSeq = 0, want stored messages")
	}
	waitForUpdate(t, sink, "history user message update", func(sessionID string, u desktopUpdate) bool {
		return sessionID == info.PeggID && u.SessionUpdate == "user_message_chunk" &&
			metaTrue(u.Meta, "com.pegg/historyPage") && u.contentText() == "remember this answer"
	})

	fork, err := app.ForkSession(info.ACPID, "", 1)
	if err != nil {
		t.Fatalf("ForkSession: %v", err)
	}
	if fork.SessionID == "" || fork.SessionID == info.PeggID || fork.ParentID != info.PeggID {
		t.Fatalf("fork result = %+v", fork)
	}

	loaded, err := app.LoadSession(LoadSessionRequest{
		PeggID: fork.SessionID,
		Cwd:    ws.Root,
		Title:  "Fork Session",
	})
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if loaded.ACPID != fork.SessionID || loaded.PeggID != fork.SessionID || loaded.Cwd != ws.Root {
		t.Fatalf("loaded session = %+v", loaded)
	}
	waitForEvent(t, appE2EPoll, sink, "acp:loading true/false", func(ev emittedEvent) bool {
		started, done := loadingStates(sink, fork.SessionID)
		return started && done
	})
	waitForUpdate(t, sink, "loaded fork history update", func(sessionID string, u desktopUpdate) bool {
		return sessionID == fork.SessionID && u.SessionUpdate == "user_message_chunk" &&
			u.contentText() == "remember this answer"
	})

	if err := app.DeleteSession(loaded.ACPID); err != nil {
		t.Fatalf("DeleteSession fork: %v", err)
	}
	deadline := time.Now().Add(appE2EPoll)
	for {
		list, err := app.ListSessions(ws.Root, false)
		if err != nil {
			t.Fatalf("ListSessions after delete: %v", err)
		}
		if _, ok := listContains(list, fork.SessionID); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fork session %s still listed after delete", fork.SessionID)
		}
		time.Sleep(25 * time.Millisecond)
	}

	revert, err := app.RevertSession(info.ACPID, "", 0)
	if err != nil {
		t.Fatalf("RevertSession: %v", err)
	}
	if revert.Removed == 0 || revert.SnapshotID == "" {
		t.Fatalf("revert result = %+v", revert)
	}
	emptyHist, err := app.LoadHistory(LoadHistoryRequest{SessionID: info.ACPID, Limit: 100})
	if err != nil {
		t.Fatalf("LoadHistory after revert: %v", err)
	}
	if emptyHist.OldestSeq != 0 || emptyHist.HasMore {
		t.Fatalf("history after revert = %+v, want empty", emptyHist)
	}
	undo, err := app.UndoRevertSession(info.ACPID, revert.SnapshotID)
	if err != nil {
		t.Fatalf("UndoRevertSession: %v", err)
	}
	if !undo.Restored {
		t.Fatalf("undo revert result = %+v", undo)
	}
	restoredHist, err := app.LoadHistory(LoadHistoryRequest{SessionID: info.ACPID, Limit: 100})
	if err != nil {
		t.Fatalf("LoadHistory after undo: %v", err)
	}
	if restoredHist.OldestSeq == 0 {
		t.Fatal("history after undo revert is empty")
	}

	if err := app.DeleteSession(info.ACPID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	deadline = time.Now().Add(appE2EPoll)
	for {
		list, err := app.ListSessions(ws.Root, false)
		if err != nil {
			t.Fatalf("ListSessions after delete: %v", err)
		}
		if _, ok := listContains(list, info.PeggID); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s still listed after delete", info.PeggID)
		}
		time.Sleep(25 * time.Millisecond)
	}

	shutdownHeadlessApp(t, app)
}
