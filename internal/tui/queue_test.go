package tui

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

type queueEchoProvider struct {
	mu        sync.Mutex
	responses []string
	userTexts []string
	calls     int
	started   chan struct{}
	release   chan struct{}
	startOnce sync.Once
}

func (p *queueEchoProvider) Name() string { return "queue-echo" }

func (p *queueEchoProvider) ListModels(context.Context) ([]llm.Model, error) {
	return nil, nil
}

func (p *queueEchoProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{Model: "m"}, nil
}

func (p *queueEchoProvider) ChatStream(ctx context.Context, req *llm.Request, handler llm.StreamHandler) error {
	p.mu.Lock()
	call := p.calls
	p.calls++
	text := ""
	if call < len(p.responses) {
		text = p.responses[call]
	}
	lastUser := ""
	for _, m := range req.Messages {
		if m.Role == llm.RoleUser {
			lastUser = llm.MessageText(m)
		}
	}
	p.userTexts = append(p.userTexts, lastUser)
	started, release := p.started, p.release
	p.mu.Unlock()

	if call == 0 {
		if started != nil {
			p.startOnce.Do(func() { close(started) })
		}
		if release != nil {
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	if text != "" {
		if err := handler(llm.StreamChunk{Content: text}); err != nil {
			return err
		}
	}
	return handler(llm.StreamChunk{IsDone: true, FinishReason: llm.FinishReasonStop})
}

func (p *queueEchoProvider) snapshot() (int, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, append([]string(nil), p.userTexts...)
}

func newQueueTUIApp(t *testing.T, prov llm.Provider) (*App, *session.Manager, *session.Session) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	orch := agent.New("orch", agent.WithProvider(prov), agent.WithModel(llm.Model{ID: "m"}))
	app, bus := newChatApp(t, orch)

	store, err := session.NewSQLiteStoreAt(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mgr := session.NewManager(store, bus, logger.New(logger.LevelError))
	sess, err := mgr.Create(session.CreateOptions{Provider: "p", Model: "m", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	app.deps.Sessions = mgr
	app.chatMu.Lock()
	app.session = &activeSession{info: settings.SessionInfo{ID: sess.ID, Title: "q", Provider: "p", Model: "m"}}
	app.chatMu.Unlock()
	app.reloadQueue(sess.ID)
	return app, mgr, sess
}

func TestSubmitWhileRunningQueuesAndAutoContinues(t *testing.T) {
	prov := &queueEchoProvider{
		responses: []string{"first reply", "second reply"},
		started:   make(chan struct{}),
		release:   make(chan struct{}),
	}
	app, mgr, sess := newQueueTUIApp(t, prov)

	app.submitMessage("first")
	select {
	case <-prov.started:
	case <-time.After(3 * time.Second):
		t.Fatal("first run did not start")
	}

	app.submitMessage("second")
	items, err := mgr.Queue(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Text != "second" {
		t.Fatalf("queue = %#v, want [second]", items)
	}
	app.chatMu.Lock()
	stripCount := app.home.QueueStrip().Count()
	app.chatMu.Unlock()
	if stripCount != 1 {
		t.Fatalf("queue strip count = %d, want 1", stripCount)
	}

	close(prov.release)
	waitFor(t, 5*time.Second, func() bool {
		calls, _ := prov.snapshot()
		app.chatMu.Lock()
		running := app.running
		app.chatMu.Unlock()
		return calls >= 2 && !running
	})

	calls, users := prov.snapshot()
	if calls != 2 {
		t.Fatalf("provider calls = %d, want 2", calls)
	}
	if len(users) != 2 || users[0] != "first" || users[1] != "second" {
		t.Fatalf("user texts = %#v, want [first second]", users)
	}
	items, _ = mgr.Queue(sess.ID)
	if len(items) != 0 {
		t.Fatalf("queue not drained: %#v", items)
	}

	app.chatMu.Lock()
	stripCount = app.home.QueueStrip().Count()
	var texts []string
	if app.main != nil {
		for _, it := range app.main.items {
			if it.Kind == components.ItemUser || it.Kind == components.ItemAssistant {
				texts = append(texts, it.Text)
			}
		}
	}
	app.chatMu.Unlock()
	if stripCount != 0 {
		t.Fatalf("queue strip count = %d, want 0", stripCount)
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"first", "first reply", "second", "second reply"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("transcript missing %q: %q", want, joined)
		}
	}
}

func TestQueueCancelRestoresComposer(t *testing.T) {
	prov := &queueEchoProvider{}
	app, mgr, sess := newQueueTUIApp(t, prov)

	att := llm.Attachment{
		Type:      llm.AttachmentTypeFile,
		MediaType: "text/plain",
		FileName:  "note.txt",
		Data:      base64.StdEncoding.EncodeToString([]byte("hello")),
		Size:      5,
	}
	saved, err := mgr.Enqueue(sess.ID, queueItemFromLLM("cancel me", []llm.Attachment{att}))
	if err != nil {
		t.Fatal(err)
	}

	app.queueCancel(saved.ID)

	app.chatMu.Lock()
	got := app.home.Input().Value()
	attCount := app.home.AttachmentBar().Count()
	strip := app.home.QueueStrip().Count()
	app.chatMu.Unlock()
	if got != "cancel me" {
		t.Fatalf("input = %q, want cancel me", got)
	}
	if attCount != 1 {
		t.Fatalf("attachments = %d, want 1", attCount)
	}
	if strip != 0 {
		t.Fatalf("queue strip = %d, want 0", strip)
	}
	items, _ := mgr.Queue(sess.ID)
	if len(items) != 0 {
		t.Fatalf("queue = %#v, want empty", items)
	}
}

func TestQueueSendNowInjectsIntoRunningAgent(t *testing.T) {
	prov := &queueEchoProvider{
		responses: []string{"first reply", "injected reply"},
		started:   make(chan struct{}),
		release:   make(chan struct{}),
	}
	app, mgr, sess := newQueueTUIApp(t, prov)

	saved, err := mgr.Enqueue(sess.ID, queueItemFromLLM("inject me", nil))
	if err != nil {
		t.Fatal(err)
	}
	app.submitMessage("first")
	select {
	case <-prov.started:
	case <-time.After(3 * time.Second):
		t.Fatal("run did not start")
	}

	app.queueSendNow(saved.ID)
	close(prov.release)
	waitFor(t, 5*time.Second, func() bool {
		calls, _ := prov.snapshot()
		app.chatMu.Lock()
		running := app.running
		app.chatMu.Unlock()
		return calls >= 2 && !running
	})

	calls, users := prov.snapshot()
	if calls != 2 {
		t.Fatalf("provider calls = %d, want 2", calls)
	}
	if len(users) < 2 || users[0] != "first" || users[1] != "inject me" {
		t.Fatalf("user texts = %#v, want second request to carry injected text", users)
	}
	items, _ := mgr.Queue(sess.ID)
	if len(items) != 0 {
		t.Fatalf("queue not empty: %#v", items)
	}
}

func TestQueuePromptRoundTrip(t *testing.T) {
	att := llm.Attachment{
		Type:      llm.AttachmentTypeFile,
		MediaType: "text/plain",
		FileName:  "hello.txt",
		Data:      base64.StdEncoding.EncodeToString([]byte("hello world")),
		Path:      filepath.Join(t.TempDir(), "hello.txt"),
	}
	item := queueItemFromLLM("queued text", []llm.Attachment{att})
	if len(item.Prompt) == 0 {
		t.Fatal("expected encoded prompt blocks")
	}
	text, atts := queueInputFromItem(item)
	if text != "queued text" {
		t.Fatalf("text = %q, want queued text", text)
	}
	if len(atts) != 1 || atts[0].FileName != "hello.txt" || atts[0].MediaType != "text/plain" {
		t.Fatalf("attachments = %#v", atts)
	}
	if atts[0].Data == "" {
		t.Fatal("restored attachment missing data")
	}
}

func TestOnSessionQueueChangedUpdatesStrip(t *testing.T) {
	prov := &queueEchoProvider{}
	app, mgr, sess := newQueueTUIApp(t, prov)

	if _, err := mgr.Enqueue(sess.ID, queueItemFromLLM("live", nil)); err != nil {
		t.Fatal(err)
	}
	app.chatMu.Lock()
	count := app.home.QueueStrip().Count()
	app.chatMu.Unlock()
	if count != 1 {
		t.Fatalf("queue strip count = %d, want 1", count)
	}

	if _, err := mgr.PopQueued(sess.ID); err != nil {
		t.Fatal(err)
	}
	app.chatMu.Lock()
	count = app.home.QueueStrip().Count()
	app.chatMu.Unlock()
	if count != 0 {
		t.Fatalf("queue strip count after pop = %d, want 0", count)
	}
}

func TestQueueMenuClosesAfterAction(t *testing.T) {
	prov := &queueEchoProvider{}
	app, mgr, sess := newQueueTUIApp(t, prov)
	if _, err := mgr.Enqueue(sess.ID, queueItemFromLLM("queued", nil)); err != nil {
		t.Fatal(err)
	}
	app.openQueueMenu("")
	ov := app.getOverlay()
	if ov == nil {
		t.Fatal("expected queue menu overlay")
	}
	if !ov.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0)) {
		t.Fatal("menu did not handle Enter")
	}
	if app.getOverlay() != nil {
		t.Fatal("queue menu should close after selecting an action")
	}
}

func TestReopeningIdleSessionClearsQueue(t *testing.T) {
	prov := &queueEchoProvider{}
	app, mgr, sess := newQueueTUIApp(t, prov)
	if _, err := mgr.Enqueue(sess.ID, queueItemFromLLM("stale", nil)); err != nil {
		t.Fatal(err)
	}
	app.activateSession(settings.SessionInfo{ID: sess.ID, Title: "q", Provider: "p", Model: "m"})

	items, err := mgr.Queue(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("queue after reopen = %#v, want empty", items)
	}
	app.chatMu.Lock()
	count := app.home.QueueStrip().Count()
	app.chatMu.Unlock()
	if count != 0 {
		t.Fatalf("queue strip = %d, want 0", count)
	}
}

func TestReopeningActiveSessionKeepsQueue(t *testing.T) {
	prov := &queueEchoProvider{}
	app, mgr, sess := newQueueTUIApp(t, prov)
	if _, err := mgr.Enqueue(sess.ID, queueItemFromLLM("queued", nil)); err != nil {
		t.Fatal(err)
	}
	runs, err := mgr.Runs()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := runs.CreateRun(session.Run{
		ID:            "active-run",
		SessionID:     sess.ID,
		State:         session.RunStateRunning,
		OwnerInstance: "other",
		StartedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatal(err)
	}

	app.activateSession(settings.SessionInfo{ID: sess.ID, Title: "q", Provider: "p", Model: "m"})

	items, err := mgr.Queue(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Text != "queued" {
		t.Fatalf("queue after reopening active session = %#v, want [queued]", items)
	}
}
