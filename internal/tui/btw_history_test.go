package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

func newBtwHistoryTestApp(t *testing.T) (*App, *session.Manager, *agent.Agent) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	store, err := session.NewSQLiteStoreAt(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatalf("open session store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	orch := agent.New("orch", agent.WithProvider(&chatEchoProvider{}), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)
	mgr := session.NewManager(store, bus, logger.New(logger.LevelError))
	app.deps.Sessions = mgr
	return app, mgr, orch
}

func appendBtwHistoryMessage(t *testing.T, mgr *session.Manager, sessionID string, role llm.Role, content string) {
	t.Helper()
	if _, err := mgr.AppendMessage(sessionID, llm.Message{Role: role, Content: content}); err != nil {
		t.Fatalf("append %s message to %s: %v", role, sessionID, err)
	}
}

func findBtwCards(items []*components.ChatItem, agentID string) []*components.ChatItem {
	var out []*components.ChatItem
	for _, it := range items {
		if it.Kind == components.ItemSubagent && it.AgentID == agentID {
			out = append(out, it)
		}
	}
	return out
}

func historyContains(msgs []llm.Message, needle string) bool {
	for _, m := range msgs {
		if strings.Contains(llm.MessageText(m), needle) {
			return true
		}
	}
	return false
}

func sessionHistoryContains(msgs []session.Message, needle string) bool {
	for _, m := range msgs {
		if strings.Contains(messageText(m), needle) {
			return true
		}
	}
	return false
}

func TestBtwHistoryCardsAndTranscriptsOnLoad(t *testing.T) {
	app, mgr, orch := newBtwHistoryTestApp(t)

	parent, err := mgr.Create(session.CreateOptions{Title: "Parent", Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	appendBtwHistoryMessage(t, mgr, parent.ID, llm.RoleUser, "parent question")
	appendBtwHistoryMessage(t, mgr, parent.ID, llm.RoleAssistant, "parent answer")
	parentMsgs, err := mgr.Messages(parent.ID)
	if err != nil {
		t.Fatalf("parent messages: %v", err)
	}

	btwChild, err := mgr.Create(session.CreateOptions{
		Title:      "Parent - btw",
		Provider:   "p",
		Model:      "m",
		ParentID:   parent.ID,
		IsSubagent: true,
		IsBtw:      true,
	})
	if err != nil {
		t.Fatalf("create btw child: %v", err)
	}
	appendBtwHistoryMessage(t, mgr, btwChild.ID, llm.RoleUser, "What about X?")
	appendBtwHistoryMessage(t, mgr, btwChild.ID, llm.RoleAssistant, "Side answer")

	normalChild, err := mgr.Create(session.CreateOptions{
		Title:      "Normal child",
		Provider:   "p",
		Model:      "m",
		ParentID:   parent.ID,
		IsSubagent: true,
	})
	if err != nil {
		t.Fatalf("create normal child: %v", err)
	}
	appendBtwHistoryMessage(t, mgr, normalChild.ID, llm.RoleUser, "normal task")
	appendBtwHistoryMessage(t, mgr, normalChild.ID, llm.RoleAssistant, "normal answer")

	app.chatMu.Lock()
	app.session = &activeSession{
		info:   settings.SessionInfo{ID: parent.ID, Title: parent.Title, Messages: parentMsgs},
		viewID: parent.ID,
	}
	app.loadSessionIntoChatLocked()

	if len(app.session.info.Messages) != len(parentMsgs) {
		t.Fatalf("parent session messages changed: %d, want %d", len(app.session.info.Messages), len(parentMsgs))
	}
	if sessionHistoryContains(app.session.info.Messages, "What about X?") || sessionHistoryContains(app.session.info.Messages, "Side answer") {
		t.Fatal("btw child messages leaked into parent session messages")
	}
	if historyContains(app.history, "What about X?") || historyContains(app.history, "Side answer") {
		t.Fatal("btw child messages leaked into agent history")
	}
	if !historyContains(app.history, "parent question") || !historyContains(app.history, "parent answer") {
		t.Fatalf("parent history missing messages: %+v", app.history)
	}

	cards := findBtwCards(app.main.items, btwChild.ID)
	if len(cards) != 1 {
		t.Fatalf("btw cards = %d, want 1 (items=%+v)", len(cards), app.main.items)
	}
	card := cards[0]
	if card.ID != "btw-"+btwChild.ID {
		t.Errorf("card ID = %q, want %q", card.ID, "btw-"+btwChild.ID)
	}
	if card.SubagentName != "btw" || card.SubagentStatus != "finished" {
		t.Errorf("card name/status = %q/%q, want btw/finished", card.SubagentName, card.SubagentStatus)
	}
	if card.SubagentTask != "What about X?" || card.SubagentOutput != "Side answer" {
		t.Errorf("card task/output = %q/%q, want question/answer", card.SubagentTask, card.SubagentOutput)
	}
	if len(app.main.items) != 3 || app.main.items[len(app.main.items)-1] != card {
		t.Fatalf("main items = %+v, want parent items followed by btw card", app.main.items)
	}
	if len(findBtwCards(app.main.items, normalChild.ID)) != 0 {
		t.Fatal("non-btw child was loaded as a card")
	}
	if app.subs[normalChild.ID] != nil {
		t.Fatal("non-btw child transcript was seeded")
	}

	transcript := app.subs[btwChild.ID]
	if transcript == nil {
		t.Fatal("btw transcript was not seeded")
	}
	if !transcript.started || !transcript.done {
		t.Fatalf("transcript started/done = %v/%v, want true/true", transcript.started, transcript.done)
	}
	if transcript.toolByID == nil {
		t.Fatal("btw transcript toolByID should be initialized")
	}
	if len(transcript.items) != 2 {
		t.Fatalf("btw transcript items = %d, want 2", len(transcript.items))
	}
	if transcript.items[0].Kind != components.ItemUser || transcript.items[0].Text != "What about X?" {
		t.Errorf("transcript first item = %+v", transcript.items[0])
	}
	if transcript.items[1].Kind != components.ItemAssistant || transcript.items[1].Text != "Side answer" {
		t.Errorf("transcript second item = %+v", transcript.items[1])
	}
	for _, it := range transcript.items {
		if strings.Contains(it.Text, "parent question") || strings.Contains(it.Text, "parent answer") {
			t.Errorf("btw transcript contains parent history: %+v", it)
		}
	}
	app.chatMu.Unlock()

	app.openSubagentHistory(btwChild.ID)
	app.chatMu.Lock()
	if app.viewID != btwChild.ID {
		t.Fatalf("viewID = %q, want btw child %q", app.viewID, btwChild.ID)
	}
	if !app.chat.HasBack() {
		t.Error("btw transcript should enable back navigation")
	}
	if len(app.chat.Items()) != 2 || app.chat.Items()[0].Text != "What about X?" || app.chat.Items()[1].Text != "Side answer" {
		t.Errorf("open btw transcript items = %+v", app.chat.Items())
	}
	app.chatMu.Unlock()

	app.backFromSubagent()
	app.chatMu.Lock()
	if app.viewID != orch.ID {
		t.Errorf("viewID after back = %q, want main %q", app.viewID, orch.ID)
	}
	if app.chat.HasBack() {
		t.Error("back should be cleared after returning to main")
	}
	if len(findBtwCards(app.chat.Items(), btwChild.ID)) != 1 {
		t.Errorf("main view missing btw card after back: %+v", app.chat.Items())
	}

	app.resetTranscriptsLocked()
	app.viewID = orch.ID
	app.loadSessionIntoChatLocked()
	if len(findBtwCards(app.main.items, btwChild.ID)) != 1 {
		t.Fatalf("reload cards = %d, want 1 (items=%+v)", len(findBtwCards(app.main.items, btwChild.ID)), app.main.items)
	}
	if app.subs[btwChild.ID] == nil {
		t.Fatal("reload did not reseed btw transcript")
	}
	app.chatMu.Unlock()
}

func TestBtwHistoryCardPlacedChronologically(t *testing.T) {
	app, mgr, _ := newBtwHistoryTestApp(t)

	parent, err := mgr.Create(session.CreateOptions{Title: "Parent", Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	appendBtwHistoryMessage(t, mgr, parent.ID, llm.RoleUser, "before question")
	appendBtwHistoryMessage(t, mgr, parent.ID, llm.RoleAssistant, "before answer")
	time.Sleep(2 * time.Millisecond)

	btwChild, err := mgr.Create(session.CreateOptions{
		Title:      "Parent - btw",
		Provider:   "p",
		Model:      "m",
		ParentID:   parent.ID,
		IsSubagent: true,
		IsBtw:      true,
	})
	if err != nil {
		t.Fatalf("create btw child: %v", err)
	}
	appendBtwHistoryMessage(t, mgr, btwChild.ID, llm.RoleUser, "side question")
	appendBtwHistoryMessage(t, mgr, btwChild.ID, llm.RoleAssistant, "side answer")
	time.Sleep(2 * time.Millisecond)

	appendBtwHistoryMessage(t, mgr, parent.ID, llm.RoleUser, "after question")
	appendBtwHistoryMessage(t, mgr, parent.ID, llm.RoleAssistant, "after answer")
	parentMsgs, err := mgr.Messages(parent.ID)
	if err != nil {
		t.Fatalf("parent messages: %v", err)
	}

	app.chatMu.Lock()
	app.session = &activeSession{
		info:   settings.SessionInfo{ID: parent.ID, Title: parent.Title, Messages: parentMsgs},
		viewID: parent.ID,
	}
	app.loadSessionIntoChatLocked()
	app.chatMu.Unlock()

	items := app.chat.Items()
	if len(items) != 5 {
		t.Fatalf("chat items = %d, want 5: %+v", len(items), items)
	}
	if items[0].Text != "before question" || items[1].Text != "before answer" {
		t.Fatalf("leading items = %+v", items[:2])
	}
	if items[2].Kind != components.ItemSubagent || items[2].AgentID != btwChild.ID {
		t.Fatalf("btw card at index 2 = %+v, want btw child", items[2])
	}
	if items[3].Text != "after question" || items[4].Text != "after answer" {
		t.Fatalf("trailing items = %+v", items[3:])
	}
}

func TestBtwHistoryCardPreservedAcrossLoadMore(t *testing.T) {
	app, mgr, orch := newBtwHistoryTestApp(t)

	parent, err := mgr.Create(session.CreateOptions{Title: "Parent", Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	for i := 1; i <= 60; i++ {
		role := llm.RoleUser
		if i%2 == 0 {
			role = llm.RoleAssistant
		}
		appendBtwHistoryMessage(t, mgr, parent.ID, role, "parent-"+itoa(i))
	}
	parentMsgs, err := mgr.Messages(parent.ID)
	if err != nil {
		t.Fatalf("parent messages: %v", err)
	}
	btwChild, err := mgr.Create(session.CreateOptions{
		Title:      "Parent - btw",
		Provider:   "p",
		Model:      "m",
		ParentID:   parent.ID,
		IsSubagent: true,
		IsBtw:      true,
	})
	if err != nil {
		t.Fatalf("create btw child: %v", err)
	}
	appendBtwHistoryMessage(t, mgr, btwChild.ID, llm.RoleUser, "side question")
	appendBtwHistoryMessage(t, mgr, btwChild.ID, llm.RoleAssistant, "side answer")

	app.chatMu.Lock()
	app.session = &activeSession{
		info:   settings.SessionInfo{ID: parent.ID, Title: parent.Title, Messages: parentMsgs},
		viewID: parent.ID,
	}
	app.loadSessionIntoChatLocked()
	app.chatMu.Unlock()

	items := app.chat.Items()
	if len(items) != 51 {
		t.Fatalf("initial chat items = %d, want 51 (50 parent + btw card)", len(items))
	}
	if !app.chat.HasMore() {
		t.Fatal("hasMore should be true with older parent messages")
	}
	if cards := findBtwCards(items, btwChild.ID); len(cards) != 1 || items[len(items)-1] != cards[0] {
		t.Fatalf("initial btw card missing or not last: %+v", items)
	}

	app.loadMore()

	items = app.chat.Items()
	if len(items) != 61 {
		t.Fatalf("after loadMore chat items = %d, want 61", len(items))
	}
	if items[0].Text != "parent-1" {
		t.Errorf("first item = %q, want parent-1", items[0].Text)
	}
	cards := findBtwCards(items, btwChild.ID)
	if len(cards) != 1 {
		t.Fatalf("btw cards after loadMore = %d, want 1", len(cards))
	}
	if items[len(items)-1] != cards[0] {
		t.Fatalf("btw card should remain after parent messages: %+v", items)
	}
	app.chatMu.Lock()
	if app.viewID != orch.ID {
		t.Errorf("viewID = %q, want main", app.viewID)
	}
	if len(app.main.items) != 61 {
		t.Errorf("main items = %d, want 61", len(app.main.items))
	}
	if len(findBtwCards(app.main.items, btwChild.ID)) != 1 {
		t.Errorf("main has duplicated/missing btw cards after loadMore")
	}
	app.chatMu.Unlock()
}
