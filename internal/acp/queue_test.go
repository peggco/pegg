package acp

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/live"
	"github.com/peggco/pegg/internal/llm"
	runpkg "github.com/peggco/pegg/internal/run"
	"github.com/peggco/pegg/internal/session"
)

type queueScript struct {
	text    string
	err     error
	onStart func()
	release <-chan struct{}
}

type queueProvider struct {
	mu       sync.Mutex
	scripts  []queueScript
	requests []llm.Request
}

func (p *queueProvider) Name() string { return "queue-test" }

func (p *queueProvider) ListModels(context.Context) ([]llm.Model, error) {
	return []llm.Model{{ID: "mock-model"}}, nil
}

func (p *queueProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{Model: "mock-model"}, nil
}

func (p *queueProvider) ChatStream(ctx context.Context, req *llm.Request, handler llm.StreamHandler) error {
	p.mu.Lock()
	p.requests = append(p.requests, *req)
	var script queueScript
	if len(p.scripts) > 0 {
		script = p.scripts[0]
		p.scripts = p.scripts[1:]
	}
	p.mu.Unlock()

	if script.onStart != nil {
		script.onStart()
	}
	if script.release != nil {
		select {
		case <-script.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if script.err != nil {
		return script.err
	}
	if script.text != "" {
		if err := handler(llm.StreamChunk{Content: script.text}); err != nil {
			return err
		}
	}
	return handler(llm.StreamChunk{FinishReason: llm.FinishReasonStop})
}

func (p *queueProvider) userTexts() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.requests))
	for _, req := range p.requests {
		last := ""
		for _, m := range req.Messages {
			if m.Role == llm.RoleUser {
				last = llm.MessageText(m)
			}
		}
		out = append(out, last)
	}
	return out
}

func newQueueTestServer(t *testing.T, prov llm.Provider) (*Server, *bufferTransport, *session.Manager) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	store, err := session.NewSQLiteStoreAt(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	bus := event.New()
	log := logger.New(logger.LevelError)
	mgr := session.NewManager(store, bus, log)
	rec := session.NewRecorder(mgr, log)
	if err := rec.Start(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rec.Stop(bus) })
	coord := runpkg.New(mgr, bus, log)
	t.Cleanup(coord.Stop)
	hub := live.New(coord, mgr, bus, log)
	t.Cleanup(hub.Close)

	srv := New(config.DefaultConfig(), bus, log, nil, mgr, nil, coord, hub)
	tr := newBufferTransport()
	srv.transport = tr
	srv.newAgentFn = func() (*agent.Agent, error) {
		a := agent.New("orchestrator",
			agent.WithModel(llm.Model{ID: "mock-model"}),
			agent.WithProvider(prov),
		)
		a.Bus = bus
		return a, nil
	}
	return srv, tr, mgr
}

func transportSends(tr *bufferTransport) []string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]string(nil), tr.sends...)
}

func sendsContain(sends []string, sub string) bool {
	for _, raw := range sends {
		if strings.Contains(raw, sub) {
			return true
		}
	}
	return false
}

func TestQueueAddRemoveAndBroadcast(t *testing.T) {
	prov := &queueProvider{}
	srv, tr, _ := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	acpID := res.(SessionNewResult).SessionId

	added, err := srv.handleSessionQueueAdd(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "second prompt"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	addResult := added.(queueAddResult)
	if addResult.Item.ID == "" || addResult.Item.Text != "second prompt" {
		t.Fatalf("added item = %#v", addResult.Item)
	}
	if len(addResult.Queue) != 1 {
		t.Fatalf("queue len = %d, want 1", len(addResult.Queue))
	}
	if !sendsContain(transportSends(tr), `"queue_update"`) {
		t.Fatal("expected queue_update notification after enqueue")
	}

	if _, err := srv.handleSessionQueueAdd(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "third prompt"}},
	})); err != nil {
		t.Fatal(err)
	}

	removed, err := srv.handleSessionQueueRemove(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		ID:        addResult.Item.ID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	removeResult := removed.(queueRemoveResult)
	if removeResult.Item.Text != "second prompt" {
		t.Fatalf("removed item = %#v, want second prompt", removeResult.Item)
	}
	if len(removeResult.Queue) != 1 || removeResult.Queue[0].Text != "third prompt" {
		t.Fatalf("queue after remove = %#v", removeResult.Queue)
	}

	listed, err := srv.handleSessionQueueList(context.Background(), toJSON(t, SessionQueueParams{SessionId: acpID}))
	if err != nil {
		t.Fatal(err)
	}
	if got := listed.(queueListResult).Queue; len(got) != 1 || got[0].Text != "third prompt" {
		t.Fatalf("listed queue = %#v", got)
	}
}

func TestQueueAutoContinueFIFO(t *testing.T) {
	prov := &queueProvider{scripts: []queueScript{
		{text: "r1"},
		{text: "r2"},
		{text: "r3"},
	}}
	srv, tr, mgr := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	newResult := res.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	for _, text := range []string{"second", "third"} {
		if _, err := srv.handleSessionQueueAdd(context.Background(), toJSON(t, SessionQueueParams{
			SessionId: acpID,
			Prompt:    []ContentBlock{{Type: "text", Text: text}},
		})); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "first"}},
	}), "req-1"); err != nil {
		t.Fatal(err)
	}

	if got, want := prov.userTexts(), []string{"first", "second", "third"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("provider user texts = %#v, want %#v", got, want)
	}
	queue, err := mgr.Queue(peggID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queue) != 0 {
		t.Fatalf("queue after auto-continue = %#v, want empty", queue)
	}
	sends := transportSends(tr)
	for _, want := range []string{"second", "third"} {
		if !sendsContain(sends, `"user_message_chunk"`) || !sendsContain(sends, want) {
			t.Fatalf("expected user_message_chunk for %q", want)
		}
	}
}

func TestQueueErrorStopsAutoContinue(t *testing.T) {
	prov := &queueProvider{scripts: []queueScript{
		{err: errors.New("boom")},
		{text: "should not run"},
	}}
	srv, _, mgr := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	newResult := res.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	if _, err := srv.handleSessionQueueAdd(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "queued"}},
	})); err != nil {
		t.Fatal(err)
	}

	if _, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "first"}},
	}), "req-1"); err != nil {
		t.Fatal(err)
	}
	if got := len(prov.userTexts()); got != 1 {
		t.Fatalf("provider calls = %d, want 1 (auto-continue must stop on error)", got)
	}
	queue, err := mgr.Queue(peggID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queue) != 1 || queue[0].Text != "queued" {
		t.Fatalf("queue = %#v, want queued item retained", queue)
	}
}

func TestQueueSendNowInjectsIntoRunningAgent(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	prov := &queueProvider{scripts: []queueScript{
		{text: "r1", onStart: func() { close(started) }, release: release},
		{text: "after inject"},
	}}
	srv, tr, mgr := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	newResult := res.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	added, err := srv.handleSessionQueueAdd(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "inject me"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	itemID := added.(queueAddResult).Item.ID

	done := make(chan error, 1)
	go func() {
		_, err := srv.handleSessionPrompt(context.Background(), toJSON(t, SessionPromptParams{
			SessionId: acpID,
			Prompt:    []ContentBlock{{Type: "text", Text: "first"}},
		}), "req-1")
		done <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("prompt did not start")
	}

	if _, err := srv.handleSessionQueueSendNow(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		ID:        itemID,
	})); err != nil {
		close(release)
		t.Fatalf("send_now: %v", err)
	}
	close(release)

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("prompt did not finish")
	}

	if got, want := prov.userTexts(), []string{"first", "inject me"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("provider user texts = %#v, want %#v", got, want)
	}
	queue, err := mgr.Queue(peggID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queue) != 0 {
		t.Fatalf("queue = %#v, want empty", queue)
	}
	sends := transportSends(tr)
	if !sendsContain(sends, `"user_message_chunk"`) || !sendsContain(sends, "inject me") {
		t.Fatalf("expected injected user_message_chunk; sends=%v", sends)
	}
	if !sendsContain(sends, "after inject") {
		t.Fatal("expected follow-up assistant response after injection")
	}
}

func TestQueueClearedOnLoadWhenIdle(t *testing.T) {
	prov := &queueProvider{}
	srv, _, mgr := newQueueTestServer(t, prov)

	res, err := srv.handleSessionNew(context.Background(), toJSON(t, SessionNewParams{Cwd: t.TempDir()}))
	if err != nil {
		t.Fatal(err)
	}
	newResult := res.(SessionNewResult)
	acpID := newResult.SessionId
	peggID := peggSessionID(newResult)

	if _, err := srv.handleSessionQueueAdd(context.Background(), toJSON(t, SessionQueueParams{
		SessionId: acpID,
		Prompt:    []ContentBlock{{Type: "text", Text: "stale"}},
	})); err != nil {
		t.Fatal(err)
	}

	loaded, err := srv.handleSessionLoad(context.Background(), toJSON(t, SessionLoadParams{
		SessionId: SessionId(peggID),
		Cwd:       t.TempDir(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.(SessionStateResult).Queue; len(got) != 0 {
		t.Fatalf("loaded queue = %#v, want empty", got)
	}
	items, err := mgr.Queue(peggID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("queue = %#v, want empty", items)
	}
}
