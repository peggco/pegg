package tui

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/builtin/commands"
	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/skill"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

func resetCommandsWithBuiltins(t *testing.T) {
	t.Helper()
	command.Reset()
	t.Cleanup(command.Reset)
	if err := commands.Create(); err != nil {
		t.Fatalf("create builtin commands: %v", err)
	}
}

func loadTestSkills(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	if err := skill.MaterializeTo(root); err != nil {
		t.Fatalf("materialize skills: %v", err)
	}
	if err := skill.LoadDirs(root); err != nil {
		t.Fatalf("load skills: %v", err)
	}
}

func newSlashCommandApp(t *testing.T, prov llm.Provider) (*App, *session.Manager, *session.Session) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	if prov == nil {
		prov = &queueEchoProvider{}
	}
	orch := agent.New("orch", agent.WithProvider(prov), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)
	store, err := session.NewSQLiteStoreAt(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mgr := session.NewManager(store, bus, logger.New(logger.LevelError))
	sess, err := mgr.Create(session.CreateOptions{Title: "Old title", Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	app.deps.Sessions = mgr
	app.chatMu.Lock()
	app.session = &activeSession{info: settings.SessionInfo{ID: sess.ID, Title: sess.Title, Provider: "p", Model: "m"}}
	app.chatMu.Unlock()
	return app, mgr, sess
}

func TestAppSlashPickerListsCommandsAboveSkills(t *testing.T) {
	resetCommandsWithBuiltins(t)
	loadTestSkills(t)

	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, _ := newChatApp(t, orch)

	items := app.home.SkillPicker().All()
	if len(items) < 2 {
		t.Fatalf("picker items = %d, want commands and skills", len(items))
	}
	if items[0].Data != "command" {
		t.Fatalf("first item = %+v, want a command", items[0])
	}
	renameIdx, goalIdx := -1, -1
	firstSkillIdx := -1
	for i, it := range items {
		if it.Data == "command" {
			if firstSkillIdx >= 0 {
				t.Errorf("command %q at index %d appears after skill at index %d", it.Label, i, firstSkillIdx)
			}
		} else if firstSkillIdx < 0 {
			firstSkillIdx = i
		}
		switch it.Label {
		case "rename":
			renameIdx = i
			if it.Data != "command" {
				t.Errorf("rename Data = %v, want command", it.Data)
			}
		case "goal":
			goalIdx = i
		}
	}
	if renameIdx < 0 {
		t.Fatal("rename command missing from picker")
	}
	if goalIdx < 0 {
		t.Fatal("goal skill missing from picker")
	}
	if renameIdx >= goalIdx {
		t.Fatalf("rename index = %d, goal index = %d; commands must come first", renameIdx, goalIdx)
	}
}

func TestAppSlashPickerDedupesSkillShadowedByCommand(t *testing.T) {
	command.Reset()
	t.Cleanup(command.Reset)
	if err := commands.Create(); err != nil {
		t.Fatalf("create builtins: %v", err)
	}
	if err := command.Register(command.Command{
		Name:         "goal",
		Description:  "command goal",
		Source:       "builtin",
		AllowIdle:    true,
		AllowRunning: true,
		Run: func(context.Context, command.Env, string) (command.Result, error) {
			return command.Result{}, nil
		},
	}); err != nil {
		t.Fatalf("register goal command: %v", err)
	}
	loadTestSkills(t)

	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, _ := newChatApp(t, orch)

	items := app.home.SkillPicker().All()
	count := 0
	for _, it := range items {
		if it.Label != "goal" {
			continue
		}
		count++
		if it.Data != "command" {
			t.Errorf("goal Data = %v, want command (command shadows skill)", it.Data)
		}
		if it.Detail != "command goal" {
			t.Errorf("goal Detail = %q, want command description", it.Detail)
		}
	}
	if count != 1 {
		t.Fatalf("goal items = %d, want 1", count)
	}
}

func TestTUICommandRenameIdlePreservesAttachmentsAndSkipsSession(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	app.home.AttachmentBar().Add(llm.Attachment{Type: llm.AttachmentTypeFile, FileName: "notes.txt"})

	app.submitMessage("/rename Idle Title")

	waitFor(t, 3*time.Second, func() bool {
		s, err := mgr.Get(sess.ID)
		return err == nil && s.Title == "Idle Title"
	})
	waitFor(t, 3*time.Second, func() bool {
		return len(appNoticeTexts(app)) > 0
	})

	if app.home.AttachmentBar().Count() != 1 {
		t.Errorf("attachments = %d, want 1 (command must not clear attachments)", app.home.AttachmentBar().Count())
	}
	app.chatMu.Lock()
	running := app.running
	title := ""
	if app.session != nil {
		title = app.session.info.Title
	}
	items := 0
	if app.main != nil {
		items = len(app.main.items)
	}
	app.chatMu.Unlock()
	if running {
		t.Error("command submission should not set running")
	}
	if title != "Idle Title" {
		t.Errorf("active session title = %q, want Idle Title", title)
	}
	if items != 0 {
		t.Errorf("chat items = %d, want 0 (command must not add user message)", items)
	}
	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatalf("messages: %v", err)
	} else if len(msgs) != 0 {
		t.Fatalf("session messages = %d, want 0", len(msgs))
	}
	if queue, err := mgr.Queue(sess.ID); err != nil {
		t.Fatalf("queue: %v", err)
	} else if len(queue) != 0 {
		t.Fatalf("queue = %d, want 0", len(queue))
	}
	snap := app.noticeCenter().Snapshot()
	if len(snap) != 1 || snap[0].Level != components.NoticeInfo || !strings.Contains(snap[0].Text, "Session renamed to Idle Title") {
		t.Fatalf("notices = %+v, want info notice about rename", snap)
	}
}

func TestTUICommandRenameWhileRunning(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	app.chatMu.Lock()
	app.running = true
	app.agentCancel = func() {}
	app.chatMu.Unlock()

	app.submitMessage("/rename Running Title")

	waitFor(t, 3*time.Second, func() bool {
		s, err := mgr.Get(sess.ID)
		return err == nil && s.Title == "Running Title"
	})
	waitFor(t, 3*time.Second, func() bool {
		return len(appNoticeTexts(app)) > 0
	})

	app.chatMu.Lock()
	running := app.running
	app.chatMu.Unlock()
	if !running {
		t.Error("command submission must not change running state")
	}
	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatalf("messages: %v", err)
	} else if len(msgs) != 0 {
		t.Fatalf("session messages = %d, want 0", len(msgs))
	}
	if queue, err := mgr.Queue(sess.ID); err != nil {
		t.Fatalf("queue: %v", err)
	} else if len(queue) != 0 {
		t.Fatalf("running rename queued %d items, want 0", len(queue))
	}
	snap := app.noticeCenter().Snapshot()
	if len(snap) != 1 || snap[0].Level != components.NoticeInfo || !strings.Contains(snap[0].Text, "Session renamed to Running Title") {
		t.Fatalf("notices = %+v, want info notice about rename", snap)
	}
}

func TestTUICommandRenameNoSessionWarnsAndSendsNothing(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &queueEchoProvider{}
	t.Setenv("HOME", t.TempDir())
	orch := agent.New("orch", agent.WithProvider(prov), agent.WithModel(llm.Model{ID: "m"}))
	app, _ := newChatApp(t, orch)

	app.submitMessage("/rename No Session")

	waitFor(t, 3*time.Second, func() bool {
		return len(appNoticeTexts(app)) > 0
	})
	snap := app.noticeCenter().Snapshot()
	if len(snap) != 1 || snap[0].Level != components.NoticeWarning || !strings.Contains(snap[0].Text, "no active session") {
		t.Fatalf("notices = %+v, want no-session warning", snap)
	}
	if calls, _ := prov.snapshot(); calls != 0 {
		t.Fatalf("provider calls = %d, want 0", calls)
	}
	app.chatMu.Lock()
	running := app.running
	app.chatMu.Unlock()
	if running {
		t.Error("running should remain false")
	}
}

func TestTUICommandRenameEmptyTitleWarns(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)

	app.submitMessage("/rename   ")

	waitFor(t, 3*time.Second, func() bool {
		return len(appNoticeTexts(app)) > 0
	})
	snap := app.noticeCenter().Snapshot()
	if len(snap) != 1 || snap[0].Level != components.NoticeWarning || !strings.Contains(snap[0].Text, "/rename <new title>") {
		t.Fatalf("notices = %+v, want usage warning", snap)
	}
	s, err := mgr.Get(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "Old title" {
		t.Errorf("title = %q, want Old title", s.Title)
	}
	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatal(err)
	} else if len(msgs) != 0 {
		t.Errorf("session messages = %d, want 0", len(msgs))
	}
	if queue, err := mgr.Queue(sess.ID); err != nil {
		t.Fatal(err)
	} else if len(queue) != 0 {
		t.Errorf("queue = %d, want 0", len(queue))
	}
}

func TestTUICommandErrorMapping(t *testing.T) {
	command.Reset()
	t.Cleanup(command.Reset)
	if err := command.Register(command.Command{
		Name:         "boom",
		Source:       "builtin",
		AllowIdle:    true,
		AllowRunning: true,
		Run: func(context.Context, command.Env, string) (command.Result, error) {
			return command.Result{}, context.DeadlineExceeded
		},
	}); err != nil {
		t.Fatalf("register boom: %v", err)
	}
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, _ := newChatApp(t, orch)
	app.submitMessage("/boom")
	waitFor(t, 3*time.Second, func() bool {
		return len(appNoticeTexts(app)) > 0
	})
	snap := app.noticeCenter().Snapshot()
	if len(snap) != 1 || snap[0].Level != components.NoticeError {
		t.Fatalf("notices = %+v, want error notice for generic handler failure", snap)
	}
}

func TestTUIUnknownSlashStillDispatchesToAgent(t *testing.T) {
	resetCommandsWithBuiltins(t)
	prov := &chatEchoProvider{chunks: []llm.StreamChunk{{Content: "ok"}}}
	orch := agent.New("orch", agent.WithProvider(prov), agent.WithModel(llm.Model{ID: "m"}))
	app, _ := newChatApp(t, orch)

	app.submitMessage("/goal ship it")

	waitFor(t, 5*time.Second, func() bool {
		app.chatMu.Lock()
		running := app.running
		app.chatMu.Unlock()
		return !running && prov.lastReq != nil
	})
	found := false
	for _, m := range prov.lastReq.Messages {
		if strings.Contains(llm.MessageText(m), "/goal ship it") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("unknown slash command was not dispatched to agent; messages = %+v", prov.lastReq.Messages)
	}
}

func usageItemFromApp(app *App) *components.ChatItem {
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.main == nil {
		return nil
	}
	for i := len(app.main.items) - 1; i >= 0; i-- {
		if app.main.items[i].Kind == components.ItemUsage {
			return app.main.items[i]
		}
	}
	return nil
}

func TestTUICommandUsageAppendsEphemeralCard(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	if err := mgr.AccumulateUsage(sess.ID, llm.Usage{
		PromptTokens:     1000,
		CompletionTokens: 500,
		TotalTokens:      1500,
		Cost:             0.0123,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	app.submitMessage("/usage")

	var item *components.ChatItem
	waitFor(t, 3*time.Second, func() bool {
		item = usageItemFromApp(app)
		return item != nil && item.Usage != nil
	})

	app.chatMu.Lock()
	mainItems := 0
	if app.main != nil {
		mainItems = len(app.main.items)
	}
	chatItems := len(app.chat.Items())
	shared := app.main != nil && len(app.main.items) > 0 && len(app.chat.Items()) > 0 &&
		app.main.items[len(app.main.items)-1] == app.chat.Items()[len(app.chat.Items())-1]
	app.chatMu.Unlock()
	if mainItems != 1 || chatItems != 1 {
		t.Fatalf("main items = %d, chat items = %d, want 1 each", mainItems, chatItems)
	}
	if !shared {
		t.Fatal("usage card should be the shared trailing transcript item")
	}

	app.chatMu.Lock()
	u := *item.Usage
	app.chatMu.Unlock()
	if u.Provider != "p" || u.Model != "m" {
		t.Fatalf("provider/model = %q/%q, want p/m", u.Provider, u.Model)
	}
	if u.InputTokens != 1000 || u.OutputTokens != 500 || u.TotalTokens != 1500 {
		t.Fatalf("tokens = %d/%d/%d, want 1000/500/1500", u.InputTokens, u.OutputTokens, u.TotalTokens)
	}
	if math.Abs(u.Cost-0.0123) > 1e-9 {
		t.Fatalf("cost = %v, want 0.0123", u.Cost)
	}
	if u.ContextWindow != 0 || u.ContextPercent != 0 {
		t.Fatalf("context = %d/%.2f, want 0/0", u.ContextWindow, u.ContextPercent)
	}
	if snap := app.noticeCenter().Snapshot(); len(snap) != 0 {
		t.Fatalf("usage card should not push a notice: %+v", snap)
	}
}

func TestTUICommandUsageUpdatesTrailingCard(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	if err := mgr.AccumulateUsage(sess.ID, llm.Usage{
		PromptTokens:     100,
		CompletionTokens: 50,
		TotalTokens:      150,
		Cost:             0.001,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	app.submitMessage("/usage")
	var first *components.ChatItem
	waitFor(t, 3*time.Second, func() bool {
		first = usageItemFromApp(app)
		return first != nil && first.Usage != nil && first.Usage.TotalTokens == 150
	})

	if err := mgr.AccumulateUsage(sess.ID, llm.Usage{
		PromptTokens:     700,
		CompletionTokens: 300,
		TotalTokens:      1000,
		Cost:             0.004,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	app.submitMessage("/usage")
	waitFor(t, 3*time.Second, func() bool {
		item := usageItemFromApp(app)
		return item != nil && item.Usage != nil && item.Usage.TotalTokens == 1000
	})

	app.chatMu.Lock()
	mainItems := 0
	var last *components.ChatItem
	if app.main != nil {
		mainItems = len(app.main.items)
		if mainItems > 0 {
			last = app.main.items[mainItems-1]
		}
	}
	u := *first.Usage
	app.chatMu.Unlock()
	if mainItems != 1 {
		t.Fatalf("main items = %d, want 1 (usage card updated in place)", mainItems)
	}
	if last != first {
		t.Fatal("second /usage should update the trailing usage item in place")
	}
	if u.InputTokens != 700 || u.OutputTokens != 300 || u.TotalTokens != 1000 {
		t.Fatalf("tokens = %d/%d/%d, want 700/300/1000", u.InputTokens, u.OutputTokens, u.TotalTokens)
	}
	if math.Abs(u.Cost-0.005) > 1e-9 {
		t.Fatalf("cost = %v, want 0.005", u.Cost)
	}
	if snap := app.noticeCenter().Snapshot(); len(snap) != 0 {
		t.Fatalf("usage card should not push a notice: %+v", snap)
	}
}

func TestTUICommandUsageCardDroppedOnSessionReload(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	if err := mgr.AccumulateUsage(sess.ID, llm.Usage{
		PromptTokens:     10,
		CompletionTokens: 5,
		TotalTokens:      15,
	}); err != nil {
		t.Fatalf("accumulate usage: %v", err)
	}

	app.submitMessage("/usage")
	waitFor(t, 3*time.Second, func() bool {
		item := usageItemFromApp(app)
		return item != nil && item.Usage != nil
	})

	app.chatMu.Lock()
	app.loadSessionIntoChatLocked()
	mainItems := 0
	if app.main != nil {
		mainItems = len(app.main.items)
	}
	chatItems := len(app.chat.Items())
	app.chatMu.Unlock()
	if mainItems != 0 {
		t.Fatalf("main items after reload = %d, want 0", mainItems)
	}
	if chatItems != 0 {
		t.Fatalf("chat items after reload = %d, want 0", chatItems)
	}
	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatalf("messages: %v", err)
	} else if len(msgs) != 0 {
		t.Fatalf("session messages = %d, want 0 (usage card is ephemeral)", len(msgs))
	}
}

func copyTestScreen(t *testing.T, app *App) tcell.SimulationScreen {
	t.Helper()
	sim, ok := app.screen.(tcell.SimulationScreen)
	if !ok {
		t.Fatal("screen is not a simulation screen")
	}
	return sim
}

func waitForCopyClipboard(t *testing.T, app *App, sim tcell.SimulationScreen, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		app.runUIQueue()
		got = string(sim.GetClipboardData())
		if got == want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("clipboard = %q, want %q", got, want)
}

func waitForNotice(t *testing.T, app *App, level components.NoticeLevel, text string) {
	t.Helper()
	waitFor(t, 3*time.Second, func() bool {
		for _, n := range app.noticeCenter().Snapshot() {
			if n.Level == level && n.Text == text {
				return true
			}
		}
		return false
	})
}

func TestTUICommandCopyDefaultAndCount(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	sim := copyTestScreen(t, app)

	if _, err := mgr.AppendMessage(sess.ID, llm.UserMessage("question")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	for _, text := range []string{"first", "second", "latest", ""} {
		if _, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage(text)); err != nil {
			t.Fatalf("append assistant %q: %v", text, err)
		}
	}
	if _, err := mgr.AppendMessage(sess.ID, llm.ToolMessage("tool result", "call-1")); err != nil {
		t.Fatalf("append tool: %v", err)
	}
	const seeded = 6

	app.submitMessage("/copy")
	waitForCopyClipboard(t, app, sim, "latest")
	waitForNotice(t, app, components.NoticeInfo, "Copied 1 assistant message")

	app.submitMessage("/copy 2")
	waitForCopyClipboard(t, app, sim, "second\nlatest")
	waitForNotice(t, app, components.NoticeInfo, "Copied 2 assistant messages")

	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatalf("messages: %v", err)
	} else if len(msgs) != seeded {
		t.Fatalf("session messages = %d, want %d (copy must not add messages)", len(msgs), seeded)
	}
	if queue, err := mgr.Queue(sess.ID); err != nil {
		t.Fatalf("queue: %v", err)
	} else if len(queue) != 0 {
		t.Fatalf("queue = %d, want 0", len(queue))
	}
	app.chatMu.Lock()
	mainItems := 0
	if app.main != nil {
		mainItems = len(app.main.items)
	}
	app.chatMu.Unlock()
	if mainItems != 0 {
		t.Fatalf("chat items = %d, want 0 (command must not add a user message)", mainItems)
	}
}

func TestTUICommandCopyInvalidCountLeavesClipboard(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	sim := copyTestScreen(t, app)
	if _, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage("latest")); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	app.copyText("sentinel")

	app.submitMessage("/copy 0")

	waitFor(t, 3*time.Second, func() bool {
		for _, n := range app.noticeCenter().Snapshot() {
			if n.Level == components.NoticeWarning && strings.Contains(n.Text, "/copy [n]") {
				return true
			}
		}
		return false
	})
	app.runUIQueue()
	if got := string(sim.GetClipboardData()); got != "sentinel" {
		t.Fatalf("clipboard = %q, want sentinel (unchanged)", got)
	}
	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatalf("messages: %v", err)
	} else if len(msgs) != 1 {
		t.Fatalf("session messages = %d, want 1", len(msgs))
	}
}

func TestTUICommandCopyWhileRunningExcludesStreamingMessage(t *testing.T) {
	resetCommandsWithBuiltins(t)
	app, mgr, sess := newSlashCommandApp(t, nil)
	sim := copyTestScreen(t, app)
	if _, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage("complete")); err != nil {
		t.Fatalf("append complete: %v", err)
	}
	streamMsg, err := mgr.AppendMessage(sess.ID, llm.AssistantMessage("streaming"))
	if err != nil {
		t.Fatalf("append streaming: %v", err)
	}
	mgr.MarkStreamingMessage(sess.ID, streamMsg.ID, true)

	app.chatMu.Lock()
	app.running = true
	app.agentCancel = func() {}
	app.chatMu.Unlock()

	app.submitMessage("/copy")

	waitForCopyClipboard(t, app, sim, "complete")
	waitForNotice(t, app, components.NoticeInfo, "Copied 1 assistant message")

	app.chatMu.Lock()
	running := app.running
	app.chatMu.Unlock()
	if !running {
		t.Error("command submission must not change running state")
	}
	if msgs, err := mgr.Messages(sess.ID); err != nil {
		t.Fatalf("messages: %v", err)
	} else if len(msgs) != 2 {
		t.Fatalf("session messages = %d, want 2", len(msgs))
	}
	if queue, err := mgr.Queue(sess.ID); err != nil {
		t.Fatalf("queue: %v", err)
	} else if len(queue) != 0 {
		t.Fatalf("queue = %d, want 0", len(queue))
	}
}

func TestTUICommandUsageCardIncludesPeggLimits(t *testing.T) {
	resetCommandsWithBuiltins(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("usage request path=%q auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"object":"usage","windows":[{"window":"5h","percent":50},{"window":"1w","percent":12.5},{"window":"1m","percent":80}]}`))
	}))
	defer srv.Close()

	app, mgr, sess := newSlashCommandApp(t, nil)
	if err := mgr.SetModel(sess.ID, "pegg-forever", "m"); err != nil {
		t.Fatalf("set model: %v", err)
	}
	app.deps.Config = &config.Config{Providers: []config.LLMConfig{{
		Provider: "pegg-forever",
		BaseURL:  srv.URL,
		APIKey:   "secret",
	}}}

	app.submitMessage("/usage")
	var item *components.ChatItem
	waitFor(t, 3*time.Second, func() bool {
		item = usageItemFromApp(app)
		return item != nil && item.Usage != nil && len(item.Usage.Limits) > 0
	})
	app.chatMu.Lock()
	limits := append([]components.UsageLimitWindow(nil), item.Usage.Limits...)
	app.chatMu.Unlock()
	if len(limits) != 3 || limits[0].Window != "5h" || limits[0].Percent != 50 || limits[1].Percent != 12.5 || limits[2].Percent != 80 {
		t.Fatalf("limits = %+v", limits)
	}
}
