//go:build e2e

package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/agents"
	"github.com/peggco/pegg/internal/agent/wake"
	"github.com/peggco/pegg/internal/builtin"
	"github.com/peggco/pegg/internal/changejournal"
	"github.com/peggco/pegg/internal/core/cache"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/core/update"
	"github.com/peggco/pegg/internal/decision"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/e2e/harness"
	"github.com/peggco/pegg/internal/llm"
	_ "github.com/peggco/pegg/internal/llm/drivers"
	"github.com/peggco/pegg/internal/memory"
	"github.com/peggco/pegg/internal/router"
	runpkg "github.com/peggco/pegg/internal/run"
	"github.com/peggco/pegg/internal/schedule"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/skill"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/page/settings"
	"github.com/peggco/pegg/internal/vfs"
)

type tuiE2EEnv struct {
	ws       *harness.Workspace
	cfg      *config.Config
	bus      event.Bus
	log      *logger.Logger
	llm      *llm.Manager
	sessions *session.Manager
	fs       *vfs.VFS
	runs     *runpkg.Coordinator
	deps     settings.Deps
}

type tuiRun struct {
	app    *App
	screen tcell.SimulationScreen
	done   chan error
	once   sync.Once
	err    error
}

func (r *tuiRun) stop() error {
	r.once.Do(func() {
		_ = r.screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlQ, 0, tcell.ModCtrl))
		select {
		case err := <-r.done:
			r.err = err
		case <-time.After(3 * time.Second):
			r.err = errors.New("tui loop did not stop")
		}
		r.screen.Fini()
	})
	return r.err
}

func waitTUI(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal(msg)
}

func screenText(sim tcell.SimulationScreen) string {
	cells, w, h := sim.GetContents()
	var b strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := cells[y*w+x]
			if len(c.Runes) > 0 {
				b.WriteString(string(c.Runes))
			} else {
				b.WriteByte(' ')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func typeTUI(sim tcell.SimulationScreen, text string) {
	for _, r := range text {
		sim.InjectKey(tcell.KeyRune, r, tcell.ModNone)
	}
}

func pressTUI(sim tcell.SimulationScreen, key tcell.Key) {
	sim.InjectKey(key, 0, tcell.ModNone)
}

func e2eTranscriptText(app *App) string {
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.main == nil {
		return ""
	}
	var b strings.Builder
	for _, it := range app.main.items {
		if it == nil {
			continue
		}
		b.WriteString(it.Text)
		b.WriteByte('\n')
		b.WriteString(it.ToolName)
		b.WriteByte('\n')
		b.WriteString(it.ToolOutput)
		b.WriteByte('\n')
		if it.ToolErr != "" {
			b.WriteString(it.ToolErr)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func findToolItem(app *App, substr string) (string, bool, string, bool) {
	app.chatMu.Lock()
	defer app.chatMu.Unlock()
	if app.main == nil {
		return "", false, "", false
	}
	for _, it := range app.main.items {
		if it == nil || it.Kind != components.ItemTool {
			continue
		}
		if strings.Contains(it.ToolName, substr) {
			return it.ToolName, it.ToolDone, it.WriteContent, true
		}
	}
	return "", false, "", false
}

func (e *tuiE2EEnv) setModel(model string) {
	e.cfg.AgentDefaults["orchestrator"] = config.AgentModelDefault{
		Provider: "e2e",
		Model:    model,
	}
}

func (e *tuiE2EEnv) setPermissions(def string, rules map[string]string) {
	e.cfg.Permission.Default = def
	e.cfg.Permission.Rules = rules
}

func newTUIE2EEnv(t *testing.T) *tuiE2EEnv {
	t.Helper()
	ws := harness.NewWorkspace(t)
	t.Setenv("HOME", ws.Home)
	t.Setenv("PEGG_SCHEDULER", "0")

	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(ws.Root); err != nil {
		t.Fatalf("chdir workspace: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(orig)
		config.ResetProjectRoot()
	})
	config.ResetProjectRoot()

	oldDetect := detectLatest
	detectLatest = func(context.Context) (*update.Release, bool, error) {
		return nil, false, nil
	}
	t.Cleanup(func() { detectLatest = oldDetect })

	cfg := ws.BaseConfig()
	cfg.AgentDefaults = map[string]config.AgentModelDefault{
		"orchestrator": {Provider: "e2e", Model: fixtures.ModelEcho},
	}
	ws.WriteConfig(cfg)

	bus := event.New()
	log := logger.New(logger.LevelError)
	cacheStore, err := cache.CacheModule(cfg.Cache)
	if err != nil {
		t.Fatalf("init cache: %v", err)
	}
	t.Cleanup(func() { _ = cacheStore.Close() })

	mgr := llm.NewManager(bus, log, cacheStore)
	if err := mgr.Start(); err != nil {
		t.Fatalf("start llm manager: %v", err)
	}
	t.Cleanup(mgr.Shutdown)
	if err := cacheStore.Set(llm.PricesCacheKey, []byte("{}")); err != nil {
		t.Fatalf("seed prices cache: %v", err)
	}
	mgr.Sync(context.Background(), cfg.Providers)

	dec := decision.NewManager(log, mgr)
	router.New(router.Deps{Config: cfg, LLM: mgr, Decision: dec}, log)

	mem := memory.New(memory.Deps{
		Config:   cfg.Memory,
		LLM:      mgr,
		Decision: dec,
		Bus:      bus,
		Log:      log,
	})
	t.Cleanup(mem.Stop)

	store, err := session.NewSQLiteStoreAt(filepath.Join(ws.Home, ".pegg", "tui-e2e-sessions.db"))
	if err != nil {
		t.Fatalf("open session store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	sess := session.NewManager(store, bus, log)

	rec := session.NewRecorder(sess, log)
	if err := rec.Start(bus); err != nil {
		t.Fatalf("start recorder: %v", err)
	}
	t.Cleanup(func() { _ = rec.Stop(bus) })

	runCoord := runpkg.New(sess, bus, log)
	runCoord.StartMaintenance()
	t.Cleanup(runCoord.Stop)
	waker := wake.New(wake.Deps{Bus: bus, Runs: runCoord, Sessions: sess, Log: log})
	if err := waker.Start(); err != nil {
		t.Fatalf("start waker: %v", err)
	}
	t.Cleanup(waker.Stop)

	sched, err := schedule.New(schedule.Deps{
		Config:   cfg,
		Bus:      bus,
		Log:      log,
		Sessions: sess,
		LLM:      mgr,
	})
	if err != nil {
		t.Fatalf("init scheduler: %v", err)
	}

	fs, err := vfs.New(ws.Root, vfs.Options{Log: log})
	if err != nil {
		t.Fatalf("init vfs: %v", err)
	}
	journalDir, err := changejournal.DirIn(filepath.Join(ws.Home, ".pegg"), ws.Root)
	if err != nil {
		t.Fatalf("resolve changejournal dir: %v", err)
	}
	jcfg := config.ChangeJournalConfig{}
	if cfg.ChangeJournal != nil {
		jcfg = *cfg.ChangeJournal
	}
	journal, err := changejournal.New(changejournal.Deps{
		Config:   jcfg,
		FS:       fs,
		Sessions: sess,
		Bus:      bus,
		Log:      log,
		Dir:      journalDir,
	})
	if err != nil {
		t.Fatalf("init change journal: %v", err)
	}
	if err := journal.Start(); err != nil {
		t.Fatalf("start change journal: %v", err)
	}
	t.Cleanup(func() { _ = journal.Close() })

	if err := skill.SkillModule(log); err != nil {
		t.Fatalf("init skills: %v", err)
	}
	if err := builtin.Create(fs, sess, builtin.Options{
		LLM:       mgr,
		Decision:  dec,
		Config:    cfg,
		Bus:       bus,
		Memory:    mem,
		Scheduler: sched,
	}); err != nil {
		t.Fatalf("init builtins: %v", err)
	}

	orch, err := agents.New("orchestrator")
	if err != nil {
		t.Fatalf("create orchestrator: %v", err)
	}
	orch.Bus = bus

	return &tuiE2EEnv{
		ws:       ws,
		cfg:      cfg,
		bus:      bus,
		log:      log,
		llm:      mgr,
		sessions: sess,
		fs:       fs,
		runs:     runCoord,
		deps: settings.Deps{
			Config:   cfg,
			LLM:      mgr,
			Decision: dec,
			Memory:   mem,
			Sessions: sess,
			Agent:    orch,
			AgentFactory: func() (*agent.Agent, error) {
				return agents.New("orchestrator")
			},
			Bus:   bus,
			VFS:   fs,
			Cache: cacheStore,
			Runs:  runCoord,
		},
	}
}

func (e *tuiE2EEnv) newRun(t *testing.T) *tuiRun {
	t.Helper()
	deps := e.deps
	orch, err := agents.New("orchestrator")
	if err != nil {
		t.Fatalf("create orchestrator: %v", err)
	}
	orch.Bus = e.bus
	deps.Agent = orch

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init screen: %v", err)
	}
	sim.SetSize(120, 40)

	app := newApp(sim, e.bus, deps)
	done := make(chan error, 1)
	go func() { done <- app.run() }()

	run := &tuiRun{app: app, screen: sim, done: done}
	t.Cleanup(func() {
		if err := run.stop(); err != nil {
			t.Errorf("tui stop: %v", err)
		}
	})

	waitTUI(t, 5*time.Second, func() bool {
		app.chatMu.Lock()
		defer app.chatMu.Unlock()
		return app.home != nil && app.root != nil && app.model.provider != "" && app.model.model.ID != ""
	}, "tui app did not finish building")
	return run
}

func TestTUIE2E(t *testing.T) {
	env := newTUIE2EEnv(t)

	t.Run("BasicPrompt", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{})
		env.setModel(fixtures.ModelEcho)
		run := env.newRun(t)

		typeTUI(run.screen, "hello")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			return strings.Contains(screenText(run.screen), "E2E echo: hello")
		}, "expected echoed response on screen")

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			defer run.app.chatMu.Unlock()
			return !run.app.running
		}, "basic prompt run did not finish")

		text := screenText(run.screen)
		if !strings.Contains(text, "hello") {
			t.Fatalf("screen missing user prompt: %q", text)
		}
		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})

	t.Run("ToolLoop", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{})
		env.setModel(fixtures.ModelEdit)
		_ = os.Remove(env.ws.Path(fixtures.EditedFileName))
		run := env.newRun(t)

		typeTUI(run.screen, "write the edit file")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			data, err := os.ReadFile(env.ws.Path(fixtures.EditedFileName))
			return err == nil && string(data) == fixtures.EditedContent
		}, "tool did not write edited file")

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			defer run.app.chatMu.Unlock()
			return !run.app.running
		}, "tool loop run did not finish")

		waitTUI(t, 2*time.Second, func() bool {
			return strings.Contains(screenText(run.screen), "E2E edit complete:")
		}, "expected final answer on screen")

		toolName, done, writeContent, found := findToolItem(run.app, fixtures.EditedFileName)
		if !found {
			t.Fatalf("tool item for %s not found; transcript=%q", fixtures.EditedFileName, e2eTranscriptText(run.app))
		}
		if !done {
			t.Fatalf("tool item %q not marked done", toolName)
		}
		if writeContent != fixtures.EditedContent {
			t.Fatalf("tool write content = %q, want %q", writeContent, fixtures.EditedContent)
		}
		if !strings.Contains(e2eTranscriptText(run.app), fixtures.EditedFileName) {
			t.Fatalf("transcript missing edited file name: %q", e2eTranscriptText(run.app))
		}
		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})

	t.Run("PermissionApprove", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{"bash": "ask"})
		env.setModel(fixtures.ModelPermission)
		_ = os.Remove(env.ws.Path(fixtures.PermissionProbeFileName))
		run := env.newRun(t)

		typeTUI(run.screen, "run permission probe")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			open := run.app.home.AskOpen()
			run.app.chatMu.Unlock()
			return open && strings.Contains(screenText(run.screen), "Allow")
		}, "permission prompt did not appear")

		if txt := screenText(run.screen); !strings.Contains(txt, "Reject") {
			t.Fatalf("permission prompt missing Reject option: %q", txt)
		}
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			open := run.app.home.AskOpen()
			running := run.app.running
			run.app.chatMu.Unlock()
			if open || running {
				return false
			}
			data, err := os.ReadFile(env.ws.Path(fixtures.PermissionProbeFileName))
			return err == nil && string(data) == fixtures.PermissionOutput
		}, "approved permission did not create probe file")

		waitTUI(t, 2*time.Second, func() bool {
			return strings.Contains(screenText(run.screen), "E2E permission output:")
		}, "approved permission output missing from screen")

		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})

	t.Run("PermissionReject", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{"bash": "ask"})
		env.setModel(fixtures.ModelPermission)
		_ = os.Remove(env.ws.Path(fixtures.PermissionProbeFileName))
		run := env.newRun(t)

		typeTUI(run.screen, "run permission probe")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			open := run.app.home.AskOpen()
			run.app.chatMu.Unlock()
			return open && strings.Contains(screenText(run.screen), "Allow")
		}, "permission prompt did not appear")

		pressTUI(run.screen, tcell.KeyDown)
		pressTUI(run.screen, tcell.KeyDown)
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			return strings.Contains(screenText(run.screen), "Reason for rejecting")
		}, "rejection reason prompt did not appear")

		typeTUI(run.screen, "not today")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			defer run.app.chatMu.Unlock()
			return !run.app.running && !run.app.home.AskOpen()
		}, "rejected permission run did not finish")

		if _, err := os.Stat(env.ws.Path(fixtures.PermissionProbeFileName)); !os.IsNotExist(err) {
			t.Fatalf("rejected permission must not create probe file (err=%v)", err)
		}
		transcript := e2eTranscriptText(run.app)
		if !strings.Contains(transcript, "permission denied") || !strings.Contains(transcript, "not today") {
			t.Fatalf("transcript missing rejection details: %q", transcript)
		}
		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})

	t.Run("AskUserQuestion", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{})
		env.setModel(fixtures.ModelAsk)
		run := env.newRun(t)

		typeTUI(run.screen, "ask the question")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			open := run.app.home.AskOpen()
			run.app.chatMu.Unlock()
			return open && strings.Contains(screenText(run.screen), fixtures.AskQuestionText)
		}, "ask question picker did not appear")

		typeTUI(run.screen, "42")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			defer run.app.chatMu.Unlock()
			return !run.app.running && !run.app.home.AskOpen()
		}, "ask flow did not finish")

		waitTUI(t, 2*time.Second, func() bool {
			txt := screenText(run.screen)
			return strings.Contains(txt, "E2E ask answer:") && strings.Contains(txt, "42")
		}, "ask answer missing from screen")

		transcript := e2eTranscriptText(run.app)
		if !strings.Contains(transcript, fixtures.AskQuestionID) || !strings.Contains(transcript, "42") {
			t.Fatalf("transcript missing ask answer: %q", transcript)
		}
		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})

	t.Run("SlashPalette", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{})
		env.setModel(fixtures.ModelEcho)
		run := env.newRun(t)

		typeTUI(run.screen, "/")

		waitTUI(t, 5*time.Second, func() bool {
			run.app.chatMu.Lock()
			open := run.app.home.PickOpen()
			run.app.chatMu.Unlock()
			return open && screenText(run.screen) != ""
		}, "slash palette did not open")

		waitTUI(t, 2*time.Second, func() bool {
			txt := screenText(run.screen)
			return strings.Contains(txt, "Commands & skills — type to filter") &&
				strings.Contains(txt, "rename") &&
				strings.Contains(txt, fixtures.FullToolsSkill)
		}, "slash palette did not render commands and skills")

		pressTUI(run.screen, tcell.KeyEsc)

		waitTUI(t, 3*time.Second, func() bool {
			run.app.chatMu.Lock()
			open := run.app.home.PickOpen()
			run.app.chatMu.Unlock()
			return !open
		}, "Esc did not close slash palette")

		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})

	t.Run("DoubleEscCancelAutoRevert", func(t *testing.T) {
		env.setPermissions("allow", map[string]string{})
		env.setModel(fixtures.ModelSlow)

		sess, err := env.sessions.Create(session.CreateOptions{
			Title:      "Slow Session",
			Provider:   "e2e",
			Model:      fixtures.ModelSlow,
			Mode:       string(agent.ModeBuild),
			ProjectDir: env.ws.Root,
		})
		if err != nil {
			t.Fatalf("seed session: %v", err)
		}
		if _, err := env.sessions.AppendMessage(sess.ID, llm.Message{Role: llm.RoleUser, Content: "seed"}); err != nil {
			t.Fatalf("seed user message: %v", err)
		}
		if _, err := env.sessions.AppendMessage(sess.ID, llm.Message{Role: llm.RoleAssistant, Content: "seed reply"}); err != nil {
			t.Fatalf("seed assistant message: %v", err)
		}

		run := env.newRun(t)
		info, ok := run.app.sessionInfoFor(sess.ID)
		if !ok {
			t.Fatal("seeded session info not loaded")
		}
		run.app.activateSession(info)
		waitTUI(t, 3*time.Second, func() bool {
			run.app.chatMu.Lock()
			defer run.app.chatMu.Unlock()
			return run.app.session != nil && run.app.session.info.ID == sess.ID && !run.app.running
		}, "seeded session was not activated")

		start := time.Now()
		typeTUI(run.screen, "cancel me")
		pressTUI(run.screen, tcell.KeyEnter)

		waitTUI(t, 6*time.Second, func() bool {
			run.app.chatMu.Lock()
			running := run.app.running
			output := run.app.runOutput
			run.app.chatMu.Unlock()
			return running && output && strings.Contains(screenText(run.screen), fixtures.SlowInitialContent)
		}, "slow response did not start streaming")

		pressTUI(run.screen, tcell.KeyEsc)
		pressTUI(run.screen, tcell.KeyEsc)

		waitTUI(t, 4*time.Second, func() bool {
			run.app.chatMu.Lock()
			defer run.app.chatMu.Unlock()
			return !run.app.running &&
				run.app.home.Input().Value() == "cancel me" &&
				run.app.revertPrompt == "cancel me"
		}, "double Esc did not cancel and auto-revert")

		if elapsed := time.Since(start); elapsed >= 3*time.Second {
			t.Fatalf("cancel/auto-revert took %s, want prompt cancellation before slow delay", elapsed)
		}

		msgs, err := env.sessions.Messages(sess.ID)
		if err != nil {
			t.Fatalf("messages after revert: %v", err)
		}
		if len(msgs) != 2 {
			t.Fatalf("messages after auto-revert = %d, want seeded 2", len(msgs))
		}
		transcript := e2eTranscriptText(run.app)
		if strings.Contains(transcript, fixtures.SlowInitialContent) {
			t.Fatalf("transcript kept cancelled streamed output: %q", transcript)
		}
		if err := run.stop(); err != nil {
			t.Fatalf("tui stop: %v", err)
		}
	})
}
