//go:build e2e

package e2e_test

import (
	"os"
	"strings"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
)

func TestACPInitializeModelsAndSessionNew(t *testing.T) {
	ws := newWorkspace(t, nil)
	c := startACP(t, ws)
	initRaw := c.initialize(t)
	assertContains(t, "initialize", string(initRaw),
		`"protocolVersion":1`,
		`"loadSession":true`,
		`"com.pegg/capabilities"`,
		`"ask":true`,
		`"models":true`,
		`"permissions":true`,
		`"pegg"`,
	)

	modelsRaw := c.mustCall(t, "_pegg/models", map[string]any{})
	var models struct {
		Models []struct {
			Provider string `json:"provider"`
			Model    struct {
				ID string `json:"id"`
			} `json:"model"`
		} `json:"models"`
		DecisionModels []struct {
			Provider string `json:"provider"`
			Model    struct {
				ID string `json:"id"`
			} `json:"model"`
		} `json:"decisionModels"`
	}
	if err := json.Unmarshal(modelsRaw, &models); err != nil {
		t.Fatalf("parse _pegg/models: %v (%s)", err, modelsRaw)
	}
	listed := make(map[string]bool)
	for _, m := range models.Models {
		listed[m.Model.ID] = true
	}
	for _, want := range scenarioModels() {
		if !listed[want] {
			t.Fatalf("_pegg/models missing scenario model %q: %s", want, modelsRaw)
		}
	}
	for _, excluded := range []string{fixtures.ModelDecisionAllow, fixtures.ModelDecisionDeny} {
		if listed[excluded] {
			t.Fatalf("_pegg/models leaked decision model %q into LLM models: %s", excluded, modelsRaw)
		}
	}
	decisionListed := make(map[string]bool)
	for _, m := range models.DecisionModels {
		decisionListed[m.Model.ID] = true
	}
	for _, want := range []string{fixtures.ModelDecisionAllow, fixtures.ModelDecisionDeny} {
		if !decisionListed[want] {
			t.Fatalf("_pegg/models decisionModels missing %q: %s", want, modelsRaw)
		}
	}

	s := c.newSession(t, ws.Root)
	if s.PeggSessionID == "" || s.PeggSessionID == s.SessionID {
		t.Fatalf("session/new ids = acp %q pegg %q", s.SessionID, s.PeggSessionID)
	}
	assertContains(t, "session/new", s.Raw,
		`"modes"`, `"build"`, `"plan"`, `"auto"`,
		`"models"`, `"availableModels"`, fixtures.ModelEcho,
	)
	assertNotContains(t, "session/new models", s.Raw, fixtures.ModelDecisionAllow, fixtures.ModelDecisionDeny)

	c.mustCall(t, "session/delete", map[string]any{"sessionId": s.PeggSessionID})
	waitFor(t, 2*time.Second, "session deleted from store", func() bool {
		_, err := openSessionStore(t, ws).Get(s.PeggSessionID)
		return err != nil
	})
}

func TestACPEditStreamingAndSessionActions(t *testing.T) {
	ws := newWorkspace(t, nil)
	c := startACP(t, ws)
	c.initialize(t)
	s := c.newSession(t, ws.Root)
	c.setModel(t, s.SessionID, "session/set_model", fixtures.ModelEdit)

	res := c.prompt(t, s.SessionID, "write the e2e file")
	if res.StopReason != "end_turn" {
		t.Fatalf("prompt stopReason = %q, want end_turn (%s)", res.StopReason, res.Raw)
	}
	if got := ws.ReadFile(fixtures.EditedFileName); got != fixtures.EditedContent {
		t.Fatalf("%s = %q, want %q", fixtures.EditedFileName, got, fixtures.EditedContent)
	}
	c.waitNote(t, 2*time.Second, "session/update", `"tool_call"`, `"name":"write"`, fixtures.EditedFileName)
	c.waitNote(t, 2*time.Second, "session/update", `"tool_call_update"`, `"status":"completed"`, fixtures.EditedContent)
	chunk := c.waitNote(t, 2*time.Second, "session/update", `"agent_message_chunk"`, "E2E edit complete")
	if !strings.Contains(chunk.Raw, s.SessionID) {
		t.Fatalf("update missing ACP session id %q: %s", s.SessionID, chunk.Raw)
	}

	waitFor(t, 3*time.Second, "final message persisted", func() bool {
		return strings.Contains(messagesText(sessionMessages(t, ws, s.PeggSessionID)), "E2E edit complete")
	})
	msgs := sessionMessages(t, ws, s.PeggSessionID)
	if len(msgs) == 0 {
		t.Fatal("expected persisted session messages")
	}

	histRaw := c.mustCall(t, "_pegg/session/history", map[string]any{
		"sessionId": s.PeggSessionID,
		"cwd":       ws.Root,
		"limit":     100,
	})
	assertContains(t, "history result", string(histRaw), `"oldestSeq"`, `"hasMore"`)
	c.waitNote(t, 2*time.Second, "session/update", `"com.pegg/historyPage":true`, "E2E edit complete")

	c.mustCall(t, "_pegg/session/rename", map[string]any{
		"sessionId": s.SessionID,
		"title":     "E2E renamed",
	})
	c.waitNote(t, 2*time.Second, "session/update", `"session_info_update"`, "E2E renamed")
	waitFor(t, 2*time.Second, "renamed session title", func() bool {
		sess, err := openSessionStore(t, ws).Get(s.PeggSessionID)
		return err == nil && sess.Title == "E2E renamed"
	})

	c.mustCall(t, "session/set_mode", map[string]any{"sessionId": s.SessionID, "modeId": "plan"})
	c.waitNote(t, 2*time.Second, "session/update", `"current_mode_update"`, `"plan"`)
	waitFor(t, 2*time.Second, "plan mode persisted", func() bool {
		sess, err := openSessionStore(t, ws).Get(s.PeggSessionID)
		return err == nil && sess.Mode == "plan"
	})
	c.mustCall(t, "session/set_mode", map[string]any{"sessionId": s.SessionID, "modeId": "build"})
	c.waitNote(t, 2*time.Second, "session/update", `"current_mode_update"`, `"build"`)
	waitFor(t, 2*time.Second, "build mode persisted", func() bool {
		sess, err := openSessionStore(t, ws).Get(s.PeggSessionID)
		return err == nil && sess.Mode == "build"
	})

	finalID := findMessageID(t, msgs, "assistant", "E2E edit complete", true)
	forkRaw := c.mustCall(t, "_pegg/session/fork", map[string]any{
		"sessionId": s.SessionID,
		"messageId": finalID,
	})
	var forkRes struct {
		SessionID string `json:"sessionId"`
		Title     string `json:"title"`
		ParentID  string `json:"parentId"`
	}
	if err := json.Unmarshal(forkRaw, &forkRes); err != nil {
		t.Fatalf("parse fork result: %v (%s)", err, forkRaw)
	}
	if forkRes.SessionID == "" || forkRes.ParentID != s.PeggSessionID {
		t.Fatalf("fork result = %s", forkRaw)
	}
	waitFor(t, 2*time.Second, "forked session persisted", func() bool {
		forkMsgs, err := openSessionStore(t, ws).Messages(forkRes.SessionID)
		return err == nil && len(forkMsgs) > 0 && strings.Contains(messagesText(forkMsgs), "write the e2e file")
	})

	userID := findMessageID(t, msgs, "user", "write the e2e file", false)
	revertRaw := c.mustCall(t, "_pegg/session/revert", map[string]any{
		"sessionId": s.SessionID,
		"messageId": userID,
	})
	var revertRes struct {
		Removed    int    `json:"removed"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.Unmarshal(revertRaw, &revertRes); err != nil {
		t.Fatalf("parse revert result: %v (%s)", err, revertRaw)
	}
	if revertRes.Removed == 0 || revertRes.SnapshotID == "" {
		t.Fatalf("revert result = %s", revertRaw)
	}
	waitFor(t, 3*time.Second, "reverted messages stored empty", func() bool {
		after := sessionMessages(t, ws, s.PeggSessionID)
		return len(after) == 0
	})
	waitFor(t, 3*time.Second, "change journal reverted file edit", func() bool {
		_, err := os.Stat(ws.Path(fixtures.EditedFileName))
		return os.IsNotExist(err)
	})

	undoRaw := c.mustCall(t, "_pegg/session/undo_revert", map[string]any{
		"sessionId":  s.SessionID,
		"snapshotId": revertRes.SnapshotID,
	})
	assertContains(t, "undo_revert result", string(undoRaw), `"restored":true`)
	waitFor(t, 3*time.Second, "undo revert restores messages", func() bool {
		return len(sessionMessages(t, ws, s.PeggSessionID)) == len(msgs)
	})
	waitFor(t, 3*time.Second, "undo revert restores file", func() bool {
		data, err := os.ReadFile(ws.Path(fixtures.EditedFileName))
		return err == nil && string(data) == fixtures.EditedContent
	})

	c.mustCall(t, "session/delete", map[string]any{"sessionId": s.PeggSessionID})
	c.mustCall(t, "session/delete", map[string]any{"sessionId": forkRes.SessionID})
	waitFor(t, 2*time.Second, "sessions deleted from store", func() bool {
		store := openSessionStore(t, ws)
		_, err1 := store.Get(s.PeggSessionID)
		_, err2 := store.Get(forkRes.SessionID)
		return err1 != nil && err2 != nil
	})
	listRaw := c.mustCall(t, "session/list", map[string]any{"cwd": ws.Root})
	assertNotContains(t, "session/list after delete", string(listRaw), s.PeggSessionID, forkRes.SessionID)
}

func TestACPPermissionAllowAndReject(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
	}{
		{name: "allow", allow: true},
		{name: "reject", allow: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t, func(cfg *config.Config) {
				cfg.Permission = &config.PermissionConfig{
					Default: "allow",
					Rules:   map[string]string{"bash": "ask"},
				}
			})
			c := startACP(t, ws)
			c.setRequestHandler(func(method string, params json.RawMessage) (any, *rpcError) {
				switch method {
				case "session/request_permission":
					option := "allow_once"
					if !tc.allow {
						option = "reject_once"
					}
					return map[string]any{
						"outcome": map[string]any{"outcome": "selected", "optionId": option},
					}, nil
				case "_pegg/ask":
					var req struct {
						Questions []struct {
							ID string `json:"id"`
						} `json:"questions"`
					}
					_ = json.Unmarshal(params, &req)
					answers := make(map[string]string, len(req.Questions))
					for _, q := range req.Questions {
						answers[q.ID] = "rejected by e2e"
					}
					return map[string]any{"answers": answers}, nil
				default:
					return nil, &rpcError{Code: -32601, Message: "unexpected client method: " + method}
				}
			})
			c.initialize(t)
			s := c.newSession(t, ws.Root)
			c.setModel(t, s.SessionID, "_pegg/session/set_model", fixtures.ModelPermission)

			res := c.prompt(t, s.SessionID, "write the permission probe")
			if res.StopReason != "end_turn" {
				t.Fatalf("prompt stopReason = %q, want end_turn (%s)", res.StopReason, res.Raw)
			}
			req := c.waitRequest(t, 2*time.Second, "session/request_permission",
				fixtures.PermissionProbeFileName, `"allow_once"`, `"reject_once"`, "bash")
			if !strings.Contains(string(req.Params), fixtures.PermissionProbeFileName) {
				t.Fatalf("permission request missing probe filename: %s", req.Raw)
			}

			file := ws.Path(fixtures.PermissionProbeFileName)
			if tc.allow {
				waitFor(t, 3*time.Second, "permission probe written", func() bool {
					data, err := os.ReadFile(file)
					return err == nil && strings.Contains(string(data), fixtures.PermissionOutput)
				})
				c.waitNote(t, 2*time.Second, "session/update", `"tool_call_update"`, `"status":"completed"`)
			} else {
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatalf("rejected permission unexpectedly wrote %s (err=%v)", file, err)
				}
				c.waitRequest(t, 2*time.Second, "_pegg/ask", `"reason"`)
				note := c.waitNote(t, 2*time.Second, "session/update", `"tool_call_update"`, `"status":"failed"`)
				assertContains(t, "rejected tool update", note.Raw, "permission denied", "rejected by e2e")
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatalf("rejected permission wrote %s during run (err=%v)", file, err)
				}
			}
		})
	}
}

func TestACPAskFlow(t *testing.T) {
	ws := newWorkspace(t, nil)
	c := startACP(t, ws)
	c.setRequestHandler(func(method string, params json.RawMessage) (any, *rpcError) {
		if method == "_pegg/ask" {
			return map[string]any{
				"answers": map[string]string{fixtures.AskQuestionID: "client answer 42"},
			}, nil
		}
		return nil, &rpcError{Code: -32601, Message: "unexpected client method: " + method}
	})
	c.initialize(t)
	s := c.newSession(t, ws.Root)
	c.setModel(t, s.SessionID, "session/set_model", fixtures.ModelAsk)

	res := c.prompt(t, s.SessionID, "ask the e2e question")
	if res.StopReason != "end_turn" {
		t.Fatalf("prompt stopReason = %q, want end_turn (%s)", res.StopReason, res.Raw)
	}
	c.waitRequest(t, 2*time.Second, "_pegg/ask", fixtures.AskQuestionID, fixtures.AskQuestionText)
	c.waitNote(t, 2*time.Second, "session/update", `"agent_message_chunk"`, "E2E ask answer:", "client answer 42")
	for _, req := range c.reqsSnapshot() {
		if req.Method == "session/request_permission" {
			t.Fatalf("ask flow must not send permission request: %s", req.Raw)
		}
	}
}

func TestACPCancelAutoRevert(t *testing.T) {
	ws := newWorkspace(t, nil)
	c := startACP(t, ws)
	c.initialize(t)
	s := c.newSession(t, ws.Root)
	c.setModel(t, s.SessionID, "session/set_model", fixtures.ModelSlow)

	ch := c.startPrompt(s.SessionID, "slow prompt to cancel")
	c.waitNote(t, 3*time.Second, "session/update", `"agent_message_chunk"`, fixtures.SlowInitialContent)
	cancelAt := time.Now()
	c.cancel(s.SessionID)
	res := waitPrompt(t, ch, 3*time.Second)
	if elapsed := time.Since(cancelAt); elapsed > 3*time.Second {
		t.Fatalf("cancel took %s, want <= 3s", elapsed)
	}
	if res.StopReason != "cancelled" {
		t.Fatalf("stopReason = %q, want cancelled (%s)", res.StopReason, res.Raw)
	}
	rawAuto, ok := res.Meta["com.pegg/autoRevert"]
	if !ok || strings.TrimSpace(string(rawAuto)) == "" || string(rawAuto) == "null" {
		t.Fatalf("prompt result missing com.pegg/autoRevert: %s", res.Raw)
	}
	waitFor(t, 3*time.Second, "auto-revert clears persisted messages", func() bool {
		return len(sessionMessages(t, ws, s.PeggSessionID)) == 0
	})
}

func TestACPSubagent(t *testing.T) {
	ws := newWorkspace(t, nil)
	c := startACP(t, ws)
	c.initialize(t)
	s := c.newSession(t, ws.Root)
	c.setModel(t, s.SessionID, "session/set_model", fixtures.ModelSubagent)

	res := c.prompt(t, s.SessionID, "delegate the deterministic finding")
	if res.StopReason != "end_turn" {
		t.Fatalf("prompt stopReason = %q, want end_turn (%s)", res.StopReason, res.Raw)
	}
	c.waitNote(t, 2*time.Second, "session/update", `"tool_call"`, `"name":"task"`)
	c.waitNote(t, 2*time.Second, "_pegg/update", `"subagent"`, `"running"`)
	c.waitNote(t, 2*time.Second, "_pegg/update", `"subagent"`, `"finished"`)
	c.waitNote(t, 2*time.Second, "session/update", `"agent_message_chunk"`, fixtures.SubagentFinding)
}

func TestACPSessionLifecycleAndCrossClient(t *testing.T) {
	ws := newWorkspace(t, nil)
	cliOut := runScenario(t, ws, fixtures.ModelEcho, "cli continuity marker")
	assertContains(t, "cli continuity output", cliOut, "E2E echo: cli continuity marker")
	list := cliSessionList(t, ws)
	id := sessionIDFromList(t, list)
	show := runCLI(t, ws, "sessions", "show", id)
	assertContains(t, "cli session show", show, "cli continuity marker", "E2E echo: cli continuity marker")

	c := startACP(t, ws)
	c.initialize(t)
	listRaw := c.mustCall(t, "session/list", map[string]any{"cwd": ws.Root})
	var listed struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
			Title     string `json:"title"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(listRaw, &listed); err != nil {
		t.Fatalf("parse session/list: %v (%s)", err, listRaw)
	}
	found := false
	for _, item := range listed.Sessions {
		if item.SessionID == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("session/list missing CLI-created session %s: %s", id, listRaw)
	}

	loadRaw := c.mustCall(t, "session/load", map[string]any{
		"sessionId":    id,
		"cwd":          ws.Root,
		"mcpServers":   []any{},
		"historyLimit": 100,
	})
	assertContains(t, "session/load", string(loadRaw), id, `"modes"`, `"configOptions"`)
	c.waitNote(t, 3*time.Second, "session/update", `"user_message_chunk"`, "cli continuity marker")
	c.waitNote(t, 3*time.Second, "session/update", `"agent_message_chunk"`, "E2E echo: cli continuity marker")

	res := c.prompt(t, id, "acp follow up")
	if res.StopReason != "end_turn" {
		t.Fatalf("follow-up stopReason = %q (%s)", res.StopReason, res.Raw)
	}
	c.waitNote(t, 2*time.Second, "session/update", `"agent_message_chunk"`, "E2E echo: acp follow up")
	waitFor(t, 3*time.Second, "ACP follow-up persisted", func() bool {
		return strings.Contains(messagesText(sessionMessages(t, ws, id)), "E2E echo: acp follow up")
	})
	show = runCLI(t, ws, "sessions", "show", id)
	assertContains(t, "cli show after acp", show, "cli continuity marker", "E2E echo: acp follow up")

	resumeRaw := c.mustCall(t, "session/resume", map[string]any{
		"sessionId":  id,
		"cwd":        ws.Root,
		"mcpServers": []any{},
	})
	assertContains(t, "session/resume", string(resumeRaw), id, `"modes"`, `"configOptions"`)
	res = c.prompt(t, id, "resume follow up")
	if res.StopReason != "end_turn" {
		t.Fatalf("resume follow-up stopReason = %q (%s)", res.StopReason, res.Raw)
	}
	c.waitNote(t, 2*time.Second, "session/update", `"agent_message_chunk"`, "E2E echo: resume follow up")

	c.mustCall(t, "_pegg/session/rename", map[string]any{"sessionId": id, "title": "cross-title"})
	c.waitNote(t, 2*time.Second, "session/update", `"session_info_update"`, "cross-title")
	list = cliSessionList(t, ws)
	assertContains(t, "cli list after rename", list, id, "cross-title")

	c.mustCall(t, "session/delete", map[string]any{"sessionId": id})
	waitFor(t, 2*time.Second, "cross-client delete persisted", func() bool {
		_, err := openSessionStore(t, ws).Get(id)
		return err != nil
	})
	list = cliSessionList(t, ws)
	assertNotContains(t, "cli list after delete", list, id)
}

func TestACPQueueFlow(t *testing.T) {
	ws := newWorkspace(t, nil)
	c := startACP(t, ws)
	c.initialize(t)
	s := c.newSession(t, ws.Root)
	c.setModel(t, s.SessionID, "session/set_model", fixtures.ModelEcho)

	addRaw := c.mustCall(t, "_pegg/session/queue/add", map[string]any{
		"sessionId": s.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "remove me"}},
	})
	var added struct {
		Item struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"item"`
		Queue []struct {
			ID string `json:"id"`
		} `json:"queue"`
	}
	if err := json.Unmarshal(addRaw, &added); err != nil {
		t.Fatalf("parse queue/add: %v (%s)", err, addRaw)
	}
	if added.Item.ID == "" || added.Item.Text != "remove me" || len(added.Queue) != 1 {
		t.Fatalf("queue/add result = %s", addRaw)
	}
	c.waitNote(t, 2*time.Second, "session/update", `"queue_update"`, "remove me")

	removeRaw := c.mustCall(t, "_pegg/session/queue/remove", map[string]any{
		"sessionId": s.SessionID,
		"id":        added.Item.ID,
	})
	assertContains(t, "queue/remove", string(removeRaw), `"text":"remove me"`)

	_, rpcErr, err := c.callErr("_pegg/session/queue/send_now", map[string]any{
		"sessionId": s.SessionID,
		"id":        added.Item.ID,
	}, 5*time.Second)
	if err == nil && rpcErr == nil {
		t.Fatal("queue/send_now without an active run unexpectedly succeeded")
	}

	c.mustCall(t, "_pegg/session/queue/add", map[string]any{
		"sessionId": s.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "queued follow-up"}},
	})
	listRaw := c.mustCall(t, "_pegg/session/queue/list", map[string]any{"sessionId": s.SessionID})
	var qlist struct {
		Queue []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"queue"`
	}
	if err := json.Unmarshal(listRaw, &qlist); err != nil {
		t.Fatalf("parse queue/list: %v (%s)", err, listRaw)
	}
	if len(qlist.Queue) != 1 || qlist.Queue[0].Text != "queued follow-up" {
		t.Fatalf("queue/list = %s", listRaw)
	}

	res := c.prompt(t, s.SessionID, "first prompt")
	if res.StopReason != "end_turn" {
		t.Fatalf("prompt stopReason = %q (%s)", res.StopReason, res.Raw)
	}
	c.waitNote(t, 3*time.Second, "session/update", `"agent_message_chunk"`, "E2E echo: first prompt")
	c.waitNote(t, 3*time.Second, "session/update", `"agent_message_chunk"`, "E2E echo: queued follow-up")
	c.waitNote(t, 2*time.Second, "session/update", `"user_message_chunk"`, "queued follow-up")

	listRaw = c.mustCall(t, "_pegg/session/queue/list", map[string]any{"sessionId": s.SessionID})
	if err := json.Unmarshal(listRaw, &qlist); err != nil {
		t.Fatalf("parse queue/list after run: %v (%s)", err, listRaw)
	}
	if len(qlist.Queue) != 0 {
		t.Fatalf("queue should be empty after auto-continue: %s", listRaw)
	}
	msgs := sessionMessages(t, ws, s.PeggSessionID)
	if len(msgs) == 0 || !strings.Contains(messagesText(msgs), "queued follow-up") {
		t.Fatalf("queued prompt not persisted: %s", messagesText(msgs))
	}
}
