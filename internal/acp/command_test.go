package acp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/builtin/commands"
	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/skill"
)

func resetCommandsWithBuiltins(t *testing.T) {
	t.Helper()
	command.Reset()
	t.Cleanup(command.Reset)
	if err := commands.Create(); err != nil {
		t.Fatalf("create builtin commands: %v", err)
	}
}

func TestAvailableCommandsOrderingAndMetadata(t *testing.T) {
	resetCommandsWithBuiltins(t)

	if err := command.Register(command.Command{
		Name:            "acp-shadowed",
		Description:     "command description",
		Source:          "plugin:test",
		RequiresSession: false,
		AllowIdle:       true,
		AllowRunning:    true,
		Run: func(context.Context, command.Env, string) (command.Result, error) {
			return command.Result{}, nil
		},
	}); err != nil {
		t.Fatalf("register command: %v", err)
	}
	if err := skill.RegisterDynamic(&skill.Skill{
		Name:        "acp-shadowed",
		Description: "shadowed skill",
		Source:      "test",
	}); err != nil {
		t.Fatalf("register shadowed skill: %v", err)
	}
	if err := skill.RegisterDynamic(&skill.Skill{
		Name:        "acp-visible-skill",
		Description: "visible skill",
		Source:      "test",
	}); err != nil {
		t.Fatalf("register visible skill: %v", err)
	}

	list := availableCommands()
	if len(list) < 2 || list[0].Name != "btw" || list[1].Name != "copy" {
		t.Fatalf("available commands = %#v, want builtin btw then copy first", list)
	}

	var btwCmd, rename *AvailableCommand
	seenSkill := false
	visibleSkillIndex := -1
	shadowedCount := 0
	for i := range list {
		item := &list[i]
		isCommand, _ := item.Meta["com.pegg/command"].(bool)
		if !isCommand {
			seenSkill = true
		} else if seenSkill {
			t.Fatalf("command %q appears after a skill", item.Name)
		}
		if item.Name == "rename" {
			rename = item
		}
		if item.Name == "btw" {
			btwCmd = item
		}
		if item.Name == "acp-visible-skill" {
			visibleSkillIndex = i
		}
		if item.Name == "acp-shadowed" {
			if !isCommand {
				t.Fatalf("skill shadowed by command should not be listed separately")
			}
			shadowedCount++
		}
	}
	if shadowedCount != 1 {
		t.Fatalf("shadowed command count = %d, want 1", shadowedCount)
	}
	if rename == nil {
		t.Fatal("rename command not listed")
	}
	if btwCmd == nil {
		t.Fatal("btw command not listed")
	}
	if rename.Description != "Rename the current session" {
		t.Fatalf("rename description = %q", rename.Description)
	}
	if rename.Input != nil {
		t.Fatal("rename input should be nil")
	}
	wantMeta := map[string]any{
		"com.pegg/command":         true,
		"com.pegg/source":          "builtin",
		"com.pegg/requiresSession": true,
		"com.pegg/allowIdle":       true,
		"com.pegg/allowRunning":    true,
	}
	if len(rename.Meta) != len(wantMeta) {
		t.Fatalf("rename meta = %#v, want keys %#v", rename.Meta, wantMeta)
	}
	for k, want := range wantMeta {
		if got := rename.Meta[k]; got != want {
			t.Fatalf("rename meta[%q] = %#v, want %#v", k, got, want)
		}
	}
	if btwCmd.Description != "Ask the running agent a side question without interrupting it" {
		t.Fatalf("btw description = %q", btwCmd.Description)
	}
	if btwCmd.Input != nil {
		t.Fatal("btw input should be nil")
	}
	wantBtwMeta := map[string]any{
		"com.pegg/command":         true,
		"com.pegg/source":          "builtin",
		"com.pegg/requiresSession": true,
		"com.pegg/allowIdle":       false,
		"com.pegg/allowRunning":    true,
	}
	if len(btwCmd.Meta) != len(wantBtwMeta) {
		t.Fatalf("btw meta = %#v, want keys %#v", btwCmd.Meta, wantBtwMeta)
	}
	for k, want := range wantBtwMeta {
		if got := btwCmd.Meta[k]; got != want {
			t.Fatalf("btw meta[%q] = %#v, want %#v", k, got, want)
		}
	}
	if visibleSkillIndex <= 0 {
		t.Fatalf("visible skill index = %d, want after commands", visibleSkillIndex)
	}
}

func TestCommandsListHandler(t *testing.T) {
	resetCommandsWithBuiltins(t)
	raw, err := (&Server{}).handleCommandsList(context.Background(), nil)
	if err != nil {
		t.Fatalf("handleCommandsList: %v", err)
	}
	res, ok := raw.(commandsListResult)
	if !ok {
		t.Fatalf("unexpected result type %T", raw)
	}
	names := make(map[string]bool, len(res.Commands))
	for _, item := range res.Commands {
		names[item.Name] = true
	}
	if !names["rename"] || !names["btw"] {
		t.Fatalf("commands = %#v, want rename and btw", res.Commands)
	}
}

func TestCommandUsageResult(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, _, mgr := newQueueTestServer(t, prov)

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)
	if err := mgr.SetModel(peggID, "test-provider", "test-model"); err != nil {
		t.Fatalf("set model: %v", err)
	}
	if err := mgr.AccumulateUsage(peggID, llm.Usage{
		PromptTokens:     300,
		CompletionTokens: 200,
		TotalTokens:      500,
		Cost:             0.0042,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	res, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: string(acpID),
		Name:      "usage",
	}))
	if err != nil {
		t.Fatalf("handleCommand usage: %v", err)
	}
	out, ok := res.(commandResult)
	if !ok {
		t.Fatalf("unexpected result type %T", res)
	}
	if out.Usage == nil {
		t.Fatalf("command result missing usage: %#v", out)
	}
	if out.Usage.Provider != "test-provider" || out.Usage.Model != "test-model" {
		t.Fatalf("usage model = %#v", out.Usage)
	}
	if out.Usage.InputTokens != 300 || out.Usage.OutputTokens != 200 || out.Usage.TotalTokens != 500 || out.Usage.Cost != 0.0042 {
		t.Fatalf("usage values = %#v", out.Usage)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if !strings.Contains(string(encoded), `"usage":{`) {
		t.Fatalf("encoded result missing usage field: %s", encoded)
	}
}

func TestCommandUsageMissingSession(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, _, _ := newQueueTestServer(t, prov)

	_, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: "missing",
		Name:      "usage",
	}))
	if err == nil {
		t.Fatal("expected error for missing session")
	}
}

func TestCommandCopyResult(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, _, mgr := newQueueTestServer(t, prov)

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)
	for _, m := range []llm.Message{
		llm.UserMessage("question"),
		llm.AssistantMessage("first"),
		llm.AssistantMessage("second"),
	} {
		if _, err := mgr.AppendMessage(peggID, m); err != nil {
			t.Fatalf("append message: %v", err)
		}
	}

	res, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: string(acpID),
		Name:      "copy",
		Args:      "2",
	}))
	if err != nil {
		t.Fatalf("handleCommand copy: %v", err)
	}
	out, ok := res.(commandResult)
	if !ok {
		t.Fatalf("unexpected result type %T", res)
	}
	if out.Copy == nil || *out.Copy != "first\nsecond" {
		t.Fatalf("copy result = %#v", out.Copy)
	}
	if out.Output != "Copied 2 assistant messages" {
		t.Fatalf("output = %q", out.Output)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if !strings.Contains(string(encoded), `"copy":"first\nsecond"`) {
		t.Fatalf("encoded result missing copy field: %s", encoded)
	}

	_, err = srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: string(acpID),
		Name:      "copy",
		Args:      "0",
	}))
	if err == nil || !strings.Contains(err.Error(), "/copy [n]") {
		t.Fatalf("invalid copy count error = %v", err)
	}
}

func TestCommandRenameIdle(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, tr, mgr := newQueueTestServer(t, prov)

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := string(newResult.SessionId)
	peggID := peggSessionID(newResult)

	res, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: acpID,
		Name:      "rename",
		Args:      "Renamed Idle",
	}))
	if err != nil {
		t.Fatalf("handleCommand: %v", err)
	}
	out, ok := res.(commandResult)
	if !ok {
		t.Fatalf("unexpected result type %T", res)
	}
	if out.Title != "Renamed Idle" || out.Output != "Session renamed to Renamed Idle" {
		t.Fatalf("command result = %#v", out)
	}
	sess, err := mgr.Get(peggID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Title != "Renamed Idle" {
		t.Fatalf("session title = %q, want Renamed Idle", sess.Title)
	}
	sends := transportSends(tr)
	if !sendsContain(sends, `"session_info_update"`) || !sendsContain(sends, `"Renamed Idle"`) {
		t.Fatalf("expected session_info_update with title, sends = %#v", sends)
	}

	if _, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: peggID,
		Name:      "rename",
		Args:      "Fallback Title",
	})); err != nil {
		t.Fatalf("handleCommand fallback session id: %v", err)
	}
	sess, err = mgr.Get(peggID)
	if err != nil {
		t.Fatalf("get session after fallback: %v", err)
	}
	if sess.Title != "Fallback Title" {
		t.Fatalf("session title after fallback = %q", sess.Title)
	}
}

func TestCommandRenameWhilePromptActive(t *testing.T) {
	resetCommandsWithBuiltins(t)
	started := make(chan struct{})
	release := make(chan struct{})
	prov := &queueProvider{scripts: []queueScript{{
		text:    "done",
		onStart: func() { close(started) },
		release: release,
	}}}
	srv, _, mgr := newQueueTestServer(t, prov)

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	done := make(chan error, 1)
	go func() {
		_, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
			SessionId: acpID,
			Prompt:    []ContentBlock{{Type: "text", Text: "hello"}},
		}), "req-1")
		done <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("prompt did not start")
	}

	res, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: string(acpID),
		Name:      "rename",
		Args:      "Renamed Running",
	}))
	if err != nil {
		close(release)
		t.Fatalf("handleCommand while active: %v", err)
	}
	if got := res.(commandResult).Title; got != "Renamed Running" {
		close(release)
		t.Fatalf("title = %q, want Renamed Running", got)
	}

	promptRes, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "/rename Intercepted While Running"}},
	}), "req-2")
	if err != nil {
		close(release)
		t.Fatalf("prompt interception while active: %v", err)
	}
	if result, ok := promptRes.(SessionPromptResult); !ok || result.StopReason != StopReasonEndTurn {
		close(release)
		t.Fatalf("prompt interception result = %#v, want end_turn", promptRes)
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("prompt: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("prompt did not finish")
	}

	sess, err := mgr.Get(peggID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Title != "Intercepted While Running" {
		t.Fatalf("session title = %q, want Intercepted While Running", sess.Title)
	}
	if got := prov.userTexts(); len(got) != 1 || got[0] != "hello" {
		t.Fatalf("provider user texts = %#v, want [hello]", got)
	}
}

func TestCommandBtwIdleRejected(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, _, mgr := newQueueTestServer(t, prov)

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := string(newResult.SessionId)
	peggID := peggSessionID(newResult)

	res, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: acpID,
		Name:      "btw",
		Args:      "what is the status?",
	}))
	if res != nil {
		t.Fatalf("expected nil result, got %#v", res)
	}
	rpcErr, ok := err.(*RPCError)
	if !ok {
		t.Fatalf("error = %T %v, want *RPCError", err, err)
	}
	if rpcErr.Code != ErrCodeInvalidParams {
		t.Fatalf("code = %d, want %d (%v)", rpcErr.Code, ErrCodeInvalidParams, rpcErr)
	}
	if !strings.Contains(rpcErr.Message, "only available while the agent is running") {
		t.Fatalf("message = %q, want not-running error", rpcErr.Message)
	}

	msgs, err := mgr.Messages(peggID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %#v, want none", msgs)
	}
	queue, err := mgr.Queue(peggID)
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	if len(queue) != 0 {
		t.Fatalf("queue = %#v, want none", queue)
	}
	if got := prov.userTexts(); len(got) != 0 {
		t.Fatalf("provider calls = %#v, want none", got)
	}
}

func TestCommandBtwWhilePromptActive(t *testing.T) {
	resetCommandsWithBuiltins(t)
	parentStarted := make(chan struct{})
	parentRelease := make(chan struct{})
	var releaseOnce sync.Once
	releaseParent := func() { releaseOnce.Do(func() { close(parentRelease) }) }
	defer releaseParent()
	sideStarted := make(chan struct{})
	prov := &queueProvider{scripts: []queueScript{
		{
			text:    "parent answer",
			onStart: func() { close(parentStarted) },
			release: parentRelease,
		},
		{
			text:    "side answer",
			onStart: func() { close(sideStarted) },
		},
	}}
	srv, _, mgr := newQueueTestServer(t, prov)

	finished := make(chan agent.AgentFinished, 8)
	handler := func(ev agent.AgentFinished) { finished <- ev }
	if err := srv.bus.Subscribe(agent.TopicAgentFinished, handler); err != nil {
		t.Fatalf("subscribe finished: %v", err)
	}
	t.Cleanup(func() { _ = srv.bus.Unsubscribe(agent.TopicAgentFinished, handler) })

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	done := make(chan error, 1)
	go func() {
		_, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
			SessionId: acpID,
			Prompt:    []ContentBlock{{Type: "text", Text: "hello"}},
		}), "req-1")
		done <- err
	}()

	select {
	case <-parentStarted:
	case <-time.After(3 * time.Second):
		releaseParent()
		t.Fatal("parent prompt did not start")
	}

	res, err := srv.handleCommand(context.Background(), toJSON(t, commandParams{
		SessionId: string(acpID),
		Name:      "btw",
		Args:      "what is the status?",
	}))
	if err != nil {
		releaseParent()
		t.Fatalf("btw while active: %v", err)
	}
	out := res.(commandResult)
	if out.AgentID == "" {
		releaseParent()
		t.Fatal("btw did not return a side agent id")
	}

	select {
	case <-sideStarted:
	case <-time.After(3 * time.Second):
		releaseParent()
		t.Fatal("side agent did not start")
	}

	sideDone := false
	deadline := time.After(3 * time.Second)
	for !sideDone {
		select {
		case ev := <-finished:
			if ev.AgentID == out.AgentID {
				sideDone = true
			}
		case <-deadline:
			releaseParent()
			t.Fatal("side agent did not finish")
		}
	}

	releaseParent()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("parent prompt: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("parent prompt did not finish")
	}

	msgs, err := mgr.Messages(peggID)
	if err != nil {
		t.Fatalf("parent messages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("parent messages = %d, want 2 (hello user + parent answer)", len(msgs))
	}
	for _, m := range msgs {
		text := fmt.Sprint(m.Content)
		if strings.Contains(text, "what is the status?") || strings.Contains(text, "side answer") {
			t.Fatalf("parent message contains btw content: %q", text)
		}
	}
	foundSideQuestion := false
	for _, text := range prov.userTexts() {
		if strings.Contains(text, "what is the status?") {
			foundSideQuestion = true
			break
		}
	}
	if !foundSideQuestion {
		t.Fatalf("provider did not receive side question, user texts = %#v", prov.userTexts())
	}
}

func TestPromptInterceptionDoesNotWriteMessagesOrStartRun(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, tr, mgr := newQueueTestServer(t, prov)

	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	res, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "/rename Prompt Title"}},
	}), "req-1")
	if err != nil {
		t.Fatalf("handleSessionPrompt: %v", err)
	}
	if result, ok := res.(SessionPromptResult); !ok || result.StopReason != StopReasonEndTurn {
		t.Fatalf("result = %#v, want end_turn", res)
	}

	sess, err := mgr.Get(peggID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Title != "Prompt Title" {
		t.Fatalf("session title = %q, want Prompt Title", sess.Title)
	}
	msgs, err := mgr.Messages(peggID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %#v, want none", msgs)
	}
	queue, err := mgr.Queue(peggID)
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	if len(queue) != 0 {
		t.Fatalf("queue = %#v, want none", queue)
	}
	if got := prov.userTexts(); len(got) != 0 {
		t.Fatalf("provider calls = %#v, want none", got)
	}
	sends := transportSends(tr)
	if !sendsContain(sends, `"session_info_update"`) || !sendsContain(sends, `"Prompt Title"`) {
		t.Fatalf("expected session_info_update with title, sends = %#v", sends)
	}
}

func TestCommandErrors(t *testing.T) {
	resetCommandsWithBuiltins(t)
	if err := command.Register(command.Command{
		Name:            "only-running",
		Description:     "running only",
		Source:          "plugin:test",
		RequiresSession: true,
		AllowRunning:    true,
		Run: func(context.Context, command.Env, string) (command.Result, error) {
			return command.Result{}, nil
		},
	}); err != nil {
		t.Fatalf("register only-running: %v", err)
	}
	if err := command.Register(command.Command{
		Name:         "boom",
		Description:  "fails",
		Source:       "plugin:test",
		AllowIdle:    true,
		AllowRunning: true,
		Run: func(context.Context, command.Env, string) (command.Result, error) {
			return command.Result{}, errors.New("boom")
		},
	}); err != nil {
		t.Fatalf("register boom: %v", err)
	}

	prov := &queueProvider{}
	srv, _, mgr := newQueueTestServer(t, prov)
	raw, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	newResult := raw.(SessionNewResult)
	acpID := string(newResult.SessionId)
	peggID := peggSessionID(newResult)

	cases := []struct {
		name       string
		params     commandParams
		code       int
		contains   string
		rawInvalid bool
	}{
		{
			name:     "unknown",
			params:   commandParams{SessionId: acpID, Name: "nope"},
			code:     ErrCodeInvalidParams,
			contains: "unknown command",
		},
		{
			name:     "usage",
			params:   commandParams{SessionId: acpID, Name: "rename", Args: "   "},
			code:     ErrCodeInvalidParams,
			contains: "/rename",
		},
		{
			name:     "no session",
			params:   commandParams{Name: "rename", Args: "x"},
			code:     ErrCodeInvalidParams,
			contains: "no active session",
		},
		{
			name:     "not running",
			params:   commandParams{SessionId: acpID, Name: "only-running"},
			code:     ErrCodeInvalidParams,
			contains: "only available while the agent is running",
		},
		{
			name:     "internal",
			params:   commandParams{SessionId: acpID, Name: "boom"},
			code:     ErrCodeInternal,
			contains: "boom",
		},
		{
			name:       "invalid params",
			params:     commandParams{},
			code:       ErrCodeInvalidParams,
			contains:   "invalid _pegg/command params",
			rawInvalid: true,
		},
	}
	for _, tc := range cases {
		var (
			out any
			err error
		)
		if tc.rawInvalid {
			out, err = srv.handleCommand(context.Background(), []byte(`{"name":`))
		} else {
			out, err = srv.handleCommand(context.Background(), toJSON(t, tc.params))
		}
		if out != nil {
			t.Fatalf("%s: expected nil result, got %#v", tc.name, out)
		}
		rpcErr, ok := err.(*RPCError)
		if !ok {
			t.Fatalf("%s: error = %T %v, want *RPCError", tc.name, err, err)
		}
		if rpcErr.Code != tc.code {
			t.Fatalf("%s: code = %d, want %d (%v)", tc.name, rpcErr.Code, tc.code, rpcErr)
		}
		if !strings.Contains(rpcErr.Message, tc.contains) {
			t.Fatalf("%s: message = %q, want containing %q", tc.name, rpcErr.Message, tc.contains)
		}
	}

	if _, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
		SessionId: SessionId(acpID),
		Prompt:    []ContentBlock{{Type: "text", Text: "/rename"}},
	}), "req-1"); err == nil {
		t.Fatal("expected invalid params error for /rename without args")
	} else if rpcErr, ok := err.(*RPCError); !ok || rpcErr.Code != ErrCodeInvalidParams {
		t.Fatalf("prompt error = %#v, want invalid params", err)
	}

	msgs, err := mgr.Messages(peggID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %#v, want none", msgs)
	}
	if got := prov.userTexts(); len(got) != 0 {
		t.Fatalf("provider calls = %#v, want none", got)
	}
}

func TestCommandDispatchMethods(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueProvider{}
	srv, tr, _ := newQueueTestServer(t, prov)
	initServer(t, srv)
	ctx := context.Background()

	raw, err := srv.handleSessionNew(ctx, toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	acpID := string(raw.(SessionNewResult).SessionId)

	resp := sendRequest(t, srv, ctx, "_pegg/commands/list", map[string]any{})
	if !strings.Contains(resp, `"commands"`) || !strings.Contains(resp, `"rename"`) {
		t.Fatalf("_pegg/commands/list response = %s", resp)
	}

	resp = sendRequest(t, srv, ctx, "_pegg/command", map[string]any{
		"sessionId": acpID,
		"name":      "rename",
		"args":      "Dispatched Title",
	})
	if !strings.Contains(resp, `"title":"Dispatched Title"`) {
		t.Fatalf("_pegg/command response = %s", resp)
	}
	if !sendsContain(transportSends(tr), `"session_info_update"`) {
		t.Fatal("expected session_info_update notification")
	}
}
