package tui

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/gdamore/tcell/v2/terminfo"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/agents"
	"github.com/peggco/pegg/internal/agent/attach"
	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/update"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/router"
	runpkg "github.com/peggco/pegg/internal/run"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/skill"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/page/home"
	"github.com/peggco/pegg/internal/tui/page/settings"
	"github.com/peggco/pegg/internal/tui/styles"
)

const (
	blinkInterval   = 450 * time.Millisecond
	renderInterval  = 16 * time.Millisecond
	doubleEscWindow = 2 * time.Second
	fullRepaintFreq = 1 * time.Second
)

type taskLink struct {
	item         *components.ChatItem
	transcriptID string
}

type App struct {
	bus     event.Bus
	deps    settings.Deps
	agent   *agent.Agent
	screen  tcell.Screen
	root    components.Component
	overlay components.Component

	overlayMu sync.RWMutex
	chatMu    sync.Mutex

	home  *home.Page
	chat  *components.Chat
	model selectedModel
	voice voiceController

	main            *agentTranscript
	subs            map[string]*agentTranscript
	subItemByID     map[string]*components.ChatItem
	taskByAgent     map[string]*taskLink
	runtimes        map[string]*sessionRuntime
	agentSessions   map[string]string
	viewID          string
	running         bool
	usage           llm.Usage
	history         []llm.Message
	session         *activeSession
	loadedFloor     int
	reasoningEffort string
	mode            agent.Mode

	baseMentionItems []components.ListItem

	ctx    context.Context
	cancel context.CancelFunc
	blink  bool
	quit   bool

	lastEsc     time.Time
	agentCancel context.CancelFunc
	agentLease  *runpkg.Lease
	escTimer    *time.Timer

	attachCancel    context.CancelFunc
	attachRunID     string
	attachAgentID   string
	attachOwner     string
	followSessionID string
	followAliases   map[string]bool
	followGen       int
	followActive    atomic.Bool
	askAgentID      string
	askRequestID    string
	askQueue        []pendingAsk
	askSubmitting   bool

	lastCtrlC  time.Time
	ctrlCTimer *time.Timer

	escHint    bool
	ctrlCHint  bool
	notices    *noticeCenter
	noticeInit sync.Once

	revertID        string
	revertSessionID string
	revertPrompt    string

	runStartedAt             time.Time
	runOutput                bool
	runSessionID             string
	runBaseSeq               int
	pendingAutoRevert        bool
	pendingAutoRevertSession string
	pendingAutoRevertBaseSeq int

	hubMu    sync.Mutex
	hubSeq   int
	hubQuery string

	mouseX int
	mouseY int

	pasteActive bool
	pasteBuffer strings.Builder

	viewHooks        *viewHooks
	pluginItemsSig   string
	redrawPending    atomic.Bool
	onboardingActive atomic.Bool
	uiPending        atomic.Bool
	uiMu             sync.Mutex
	uiQueue          []func()

	activeWorkShells int
	activeWorkTasks  int
}

type selectedModel struct {
	provider string
	model    llm.Model
}

type activeSession struct {
	info settings.SessionInfo

	viewID string
}

type sessionRuntime struct {
	id              string
	agent           *agent.Agent
	history         []llm.Message
	model           selectedModel
	reasoningEffort string
	mode            agent.Mode
	cancel          context.CancelFunc
	lease           *runpkg.Lease
	running         bool
}

func (a *App) modelDisplay() string {
	if a.model.provider == router.SmartRouterModel {
		return i18n.T("settings.model.smartRouter")
	}
	if a.model.provider == "" {
		return ""
	}
	name := a.model.model.ID
	if a.model.model.Name != "" {
		name = a.model.model.Name
	}
	return a.model.provider + "/" + name
}

func (a *App) historyMode() components.ChatHistoryMode {
	if a.deps.Config == nil {
		return components.ChatHistoryCompact
	}
	return components.ParseChatHistoryMode(a.deps.Config.ChatHistoryMode)
}

func (a *App) selectPreferred() {
	if a.deps.LLM == nil {
		return
	}
	res, ok := a.selectAgentDefault("orchestrator")
	if !ok {
		res = a.deps.LLM.SelectNow(llm.SelectRequest{Mode: llm.SelectModePreferred})
	}
	if res.Err != nil {
		return
	}
	a.chatMu.Lock()
	a.model = selectedModel{provider: res.Provider, model: res.Model}
	a.refreshHomeLocked()
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) onModelsLoaded(e llm.ModelsLoaded) {
	if e.Err != nil || e.Count == 0 {
		return
	}
	a.postUI(func() {
		a.chatMu.Lock()
		hasModel := a.model.model.ID != ""
		a.chatMu.Unlock()
		if hasModel {
			return
		}
		a.selectPreferred()
	})
}

func (a *App) selectAgentDefault(agent string) (llm.SelectResult, bool) {
	if a.deps.Config == nil {
		return llm.SelectResult{}, false
	}
	def, ok := a.deps.Config.AgentDefaults[agent]
	if !ok {
		return llm.SelectResult{}, false
	}
	try := func(provider, model string) (llm.SelectResult, bool) {
		if model == "" {
			return llm.SelectResult{}, false
		}
		if provider != "" {
			res := a.deps.LLM.SelectNow(llm.SelectRequest{
				Mode:     llm.SelectModeExact,
				Provider: provider,
				Model:    model,
			})
			if res.Err == nil {
				return res, true
			}
		}
		res := a.deps.LLM.SelectNow(llm.SelectRequest{
			Mode:  llm.SelectModeExact,
			Model: model,
		})
		if res.Err == nil {
			return res, true
		}
		return llm.SelectResult{}, false
	}
	if res, ok := try(def.Provider, def.Model); ok {
		return res, true
	}
	if res, ok := try(def.FallbackProvider, def.FallbackModel); ok {
		return res, true
	}
	return llm.SelectResult{}, false
}

func (a *App) setOverlay(c components.Component) {
	a.overlayMu.Lock()
	a.overlay = c
	a.overlayMu.Unlock()
}

func (a *App) getOverlay() components.Component {
	a.overlayMu.RLock()
	defer a.overlayMu.RUnlock()
	return a.overlay
}

func (a *App) requestRedraw() {
	a.redrawPending.Store(true)
}

func (a *App) postUI(fn func()) {
	if fn == nil {
		return
	}
	a.uiMu.Lock()
	a.uiQueue = append(a.uiQueue, fn)
	a.uiPending.Store(true)
	a.uiMu.Unlock()
	if a.screen == nil {
		return
	}
	if err := a.screen.PostEvent(tcell.NewEventInterrupt(nil)); err != nil {
		return
	}
}

func (a *App) drainUI() {
	a.uiPending.Store(false)
	a.runUIQueue()
}

func (a *App) runUIQueue() {
	for {
		a.uiMu.Lock()
		if len(a.uiQueue) == 0 {
			a.uiMu.Unlock()
			return
		}
		fns := a.uiQueue
		a.uiQueue = nil
		a.uiMu.Unlock()
		for _, fn := range fns {
			fn()
		}
	}
}

var detectLatest = update.DetectLatest

func Run(bus event.Bus, deps settings.Deps) error {
	setBus(bus)

	s, err := newScreen()
	if err != nil {
		return fmt.Errorf("tui: create screen: %w", err)
	}
	if err := s.Init(); err != nil {
		return fmt.Errorf("tui: init screen: %w", err)
	}
	defer s.Fini()

	return runWithScreen(s, bus, deps)
}

func runWithScreen(s tcell.Screen, bus event.Bus, deps settings.Deps) error {
	a := newApp(s, bus, deps)
	return a.run()
}

func newApp(s tcell.Screen, bus event.Bus, deps settings.Deps) *App {
	setBus(bus)
	ctx, cancel := context.WithCancel(context.Background())
	return &App{
		bus:         bus,
		deps:        deps,
		agent:       deps.Agent,
		screen:      s,
		subs:        make(map[string]*agentTranscript),
		subItemByID: make(map[string]*components.ChatItem),
		taskByAgent: make(map[string]*taskLink),
		ctx:         ctx,
		cancel:      cancel,
		mode:        agent.ModeAuto,
	}
}

func (a *App) run() error {
	defer a.cancelVoiceIfActive()
	return a.start()
}

func newScreen() (tcell.Screen, error) {
	if ti, err := tcell.LookupTerminfo(os.Getenv("TERM")); err == nil {
		if prep := prepareTerminfo(ti); prep != nil {
			if s, err := tcell.NewTerminfoScreenFromTtyTerminfo(newKeypadTty(os.Getenv("PEGG_KEYLOG")), prep); err == nil {
				return s, nil
			}
		}
	}
	return tcell.NewScreen()
}

func prepareTerminfo(ti *terminfo.Terminfo) *terminfo.Terminfo {
	if ti == nil {
		return nil
	}
	clone := *ti
	clone.EnterKeypad = ""
	clone.ExitKeypad = ""
	return &clone
}

func (a *App) start() error {
	if a.bus != nil {
		if err := a.subscribeChat(a.bus); err != nil {
			return err
		}
		defer a.unsubscribeChat(a.bus)
	}
	if a.cancel == nil {
		a.ctx, a.cancel = context.WithCancel(context.Background())
	}
	defer a.cancel()
	defer a.stopAttach()

	a.viewHooks = newViewHooks(a)
	a.build()
	a.refreshViewHooks()
	dispatchReady()
	defer dispatchQuit()
	return a.loop()
}

func (a *App) build() {
	styles.RegisterDefaults()

	if a.deps.Config != nil && a.deps.Config.Theme != "" {
		styles.Set(a.deps.Config.Theme)
	}

	if a.deps.Config != nil && a.deps.Config.Language != "" {
		i18n.Set(a.deps.Config.Language)
	}

	a.selectPreferred()

	if !config.Offline {
		go a.checkForUpdates()
	}

	if a.agent != nil {
		a.viewID = a.agent.ID
	}

	page := home.New()
	a.home = page
	a.chat = page.Chat()
	page.Input().OnSubmit = a.submitMessage
	page.Input().Focus()
	page.SetModel(a.modelDisplay())
	page.SetOnVoiceToggle(a.toggleVoice)
	page.SetOnUndoRevert(a.undoRevert)
	page.SetOnDismissNotice(a.dismissNotice)
	page.SetOnQueueSelect(a.openQueueMenu)
	page.SetVoiceState("", 0)
	page.AttachmentBar().OnChange = func() {
		a.chatMu.Lock()
		defer a.chatMu.Unlock()
		a.refreshMentionItemsLocked()
	}

	a.chat.SetOnActivate(a.activateItem)
	a.chat.SetOnOpenFile(a.openChatFile)
	a.chat.SetOnBack(a.backFromSubagent)
	a.chat.SetOnLoadMore(a.loadMore)
	a.chat.SetOnSubagentHistory(a.openSubagentHistory)

	page.SetSkills(slashPickerItems())
	page.SetOnHubSearch(a.searchHubSkills)
	page.SetOnHubInstall(a.installHubSkill)

	var mentionItems []components.ListItem
	for _, name := range agents.List() {
		a, err := agents.New(name)
		desc := ""
		if err == nil && a != nil {
			desc = a.Description
		}
		mentionItems = append(mentionItems, components.ListItem{Label: name, Detail: desc, Data: "agent"})
	}
	a.baseMentionItems = mentionItems
	page.SetMentionItems(mentionItems)

	if fs := a.deps.VFS; fs != nil {
		go func() {
			filePaths, _ := fs.Glob("**", "")
			sort.Strings(filePaths)
			a.chatMu.Lock()
			defer a.chatMu.Unlock()
			for _, p := range filePaths {
				detail := "file"
				data := "file"
				if fi, err := os.Stat(filepath.Join(fs.Root(), filepath.FromSlash(p))); err == nil && fi.IsDir() {
					detail = "folder"
					data = "folder"
				}
				a.baseMentionItems = append(a.baseMentionItems, components.ListItem{Label: p, Detail: detail, Data: data})
			}
			a.refreshMentionItemsLocked()
			a.requestRedraw()
		}()
	}

	comps := componentHook.Apply([]components.Component{page})
	if len(comps) > 0 {
		a.root = comps[0]
		if hp, ok := comps[0].(*home.Page); ok {
			a.home = hp
			a.chat = hp.Chat()
		}
	}
	if a.chat != nil {
		a.chat.SetHistoryMode(a.historyMode())
	}
	if a.home != nil {
		a.home.StatusBar().SetOnActiveClick(a.openActiveWorkModal)
	}
	a.refreshHomeLocked()
	a.maybeShowProviderOnboarding()

	th := styles.Current()
	a.screen.SetStyle(th.Base())
	a.screen.EnableMouse()
	a.screen.EnablePaste()
	a.screen.EnableFocus()
	a.draw()
}

func slashPickerItems() []components.ListItem {
	cmds := command.List()
	skills := skill.List()
	items := make([]components.ListItem, 0, len(cmds)+len(skills))
	shadowed := make(map[string]bool, len(cmds))
	for _, c := range cmds {
		shadowed[c.Name] = true
		items = append(items, components.ListItem{
			Label:  c.Name,
			Detail: c.Description,
			Data:   "command",
		})
	}
	for _, sk := range skills {
		if shadowed[sk.Name] {
			continue
		}
		items = append(items, components.ListItem{Label: sk.Name, Detail: sk.Description})
	}
	return items
}

func (a *App) maybeShowProviderOnboarding() {
	if a.getOverlay() != nil {
		return
	}
	if a.deps.Config == nil {
		fresh, err := config.Load()
		if err != nil {
			return
		}
		a.deps.Config = fresh
	}
	if !config.NeedsProviderSetup(a.deps.Config) {
		return
	}
	a.onboardingActive.Store(true)
	a.setOverlay(newProviderOnboarding(a))
}

func (a *App) reloadConfig() {
	fresh, err := config.Load()
	if err != nil {
		return
	}
	a.chatMu.Lock()
	if a.deps.Config != nil {
		*a.deps.Config = *fresh
	} else {
		a.deps.Config = fresh
	}
	a.refreshHomeLocked()
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) providerAdded(cfg config.LLMConfig) {
	if a.bus != nil {
		a.bus.Publish(event.TopicProviderAdded, cfg)
	}
	a.reloadConfig()
	if a.deps.LLM == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		a.deps.LLM.EnsureProviders(ctx, []config.LLMConfig{cfg})
		a.deps.LLM.RefreshEmptyProviders(ctx, []config.LLMConfig{cfg})
		a.postUI(func() {
			a.reloadConfig()
			a.chatMu.Lock()
			hasModel := a.model.model.ID != ""
			a.chatMu.Unlock()
			if !hasModel {
				a.selectPreferred()
			}
		})
	}()
}

func (a *App) checkForUpdates() {
	if config.Offline {
		return
	}
	current := config.AppVersion
	ctx := context.Background()
	rel, found, err := detectLatest(ctx)
	if err != nil || !found {
		return
	}

	if !update.IsNewerThan(current, rel.Version) {
		return
	}

	dismissed := update.GetDismissedVersion(a.deps.Cache)
	if dismissed == rel.Version {
		return
	}

	modal := NewUpdateModal(rel.Version,
		func() error {
			return update.UpdateToLatest(context.Background())
		},
		func() {
			update.SetDismissedVersion(a.deps.Cache, rel.Version)
			a.setOverlay(nil)
		},
	)
	modal.SetRedraw(func() { a.requestRedraw() })
	modal.SetQuit(func() {
		a.screen.Fini()
		os.Exit(0)
	})

	if a.onboardingActive.Load() {
		return
	}
	a.setOverlay(modal)
	a.requestRedraw()
}

func (a *App) loop() error {
	ticker := time.NewTicker(renderInterval)
	defer ticker.Stop()

	stopTick := make(chan struct{})
	tickAck := make(chan struct{}, 1)
	defer close(stopTick)
	go func() {
		for {
			select {
			case <-stopTick:
				return
			case <-ticker.C:
			}
			ev := &tcell.EventTime{}
			ev.SetEventNow()
			if err := a.screen.PostEvent(ev); err != nil {
				continue
			}
			select {
			case <-stopTick:
				return
			case <-tickAck:
			}
		}
	}()

	lastBlink := time.Now()
	lastFullRepaint := time.Now()

	for {
		ev := a.screen.PollEvent()
		if ev == nil {
			return nil
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			a.screen.Sync()
			a.draw()
		case *tcell.EventPaste:
			if a.getOverlay() != nil {
				break
			}
			if e.Start() {
				a.pasteActive = true
				a.pasteBuffer.Reset()
			} else {
				a.pasteActive = false
				if a.pasteBuffer.Len() > 0 {
					a.handleFilePaste(a.pasteBuffer.String())
				}
				a.pasteBuffer.Reset()
			}
		case *tcell.EventKey:
			if a.pasteActive {
				appendPasteKey(&a.pasteBuffer, e)
				continue
			}
			if a.handleKey(e) {
				a.draw()
			}
		case *tcell.EventTime:
			a.drainUI()
			now := time.Now()
			if now.Sub(lastBlink) >= blinkInterval {
				a.blink = !a.blink
				if t, ok := a.root.(components.Ticker); ok {
					t.OnTick(a.blink)
				}
				a.tickVoice()
				lastBlink = now
				a.redrawPending.Store(true)
			}
			if now.Sub(lastFullRepaint) >= fullRepaintFreq {
				a.screen.Clear()
				a.redrawPending.Store(true)
				lastFullRepaint = now
			}
			if a.getOverlay() == nil {
				a.chatMu.Lock()
				anim, ok := a.root.(components.Animator)
				changed := ok && anim.Animate(now)
				a.chatMu.Unlock()
				if changed {
					a.redrawPending.Store(true)
				}
			}
			if a.redrawPending.Swap(false) {
				a.draw()
			}
			select {
			case tickAck <- struct{}{}:
			default:
			}
		case *tcell.EventInterrupt:
			a.drainUI()
			a.draw()
		case *tcell.EventMouse:
			x, y := e.Position()
			a.mouseX, a.mouseY = x, y
			btns := e.Buttons()
			if ov := a.getOverlay(); ov != nil {
				if m, ok := ov.(components.MouseComponent); ok && m.HandleMouse(x, y, btns) {
					a.draw()
				}
				break
			}
			if a.home == nil {
				break
			}
			w, h := a.screen.Size()
			switch {
			case btns&tcell.WheelUp != 0:
				if a.home.HandleChatWheel(x, y, w, h, -1) {
					a.draw()
				} else if a.home.HandleScroll(-3) {
					a.draw()
				}
			case btns&tcell.WheelDown != 0:
				if a.home.HandleChatWheel(x, y, w, h, 1) {
					a.draw()
				} else if a.home.HandleScroll(3) {
					a.draw()
				}
			case btns&tcell.WheelLeft != 0:
				if a.home.HandleChatWheel(x, y, w, h, -1) {
					a.draw()
				}
			case btns&tcell.WheelRight != 0:
				if a.home.HandleChatWheel(x, y, w, h, 1) {
					a.draw()
				}
			default:
				if a.home.HandleMouse(x, y, w, h, btns) {
					a.draw()
				}
			}
		case *tcell.EventFocus:
			if a.bus != nil {
				if e.Focused {
					a.bus.Publish(event.TopicAppFocused)
				} else {
					a.bus.Publish(event.TopicAppBlurred)
				}
			}
		}
		if a.quit {
			return nil
		}
	}
}

func (a *App) handleKey(ev *tcell.EventKey) bool {
	ke := dispatchKey(ev)
	if ke.Consumed {
		return true
	}
	kev := tcell.NewEventKey(ke.Key, ke.Rune, ke.Mod)

	if kev.Key() == tcell.KeyEsc && a.cancelVoiceIfActive() {
		return true
	}

	if kev.Key() == tcell.KeyEsc {
		a.chatMu.Lock()
		cancellable := a.running || len(a.activeWorkEntriesLocked()) > 0
		a.chatMu.Unlock()
		if a.escHandledLocally() || !cancellable {
			a.chatMu.Lock()
			a.clearEscHint()
			a.chatMu.Unlock()
		} else if !a.lastEsc.IsZero() && time.Since(a.lastEsc) < doubleEscWindow {
			a.chatMu.Lock()
			lease := a.agentLease
			agentCancel := a.agentCancel
			attachRunID := a.attachRunID
			sessionID := ""
			parentAgentID := ""
			if a.session != nil {
				sessionID = a.session.info.ID
			}
			if a.agent != nil {
				parentAgentID = a.agent.ID
			}
			if agentCancel != nil {
				sid := a.runSessionID
				if sid == "" {
					sid = sessionID
				}
				if sid != "" && session.ShouldAutoRevertInterrupt(a.runOutput, time.Since(a.runStartedAt)) {
					a.pendingAutoRevert = true
					a.pendingAutoRevertSession = sid
					a.pendingAutoRevertBaseSeq = a.runBaseSeq
				}
			}
			a.chatMu.Unlock()
			if a.bus != nil && (sessionID != "" || parentAgentID != "") {
				a.bus.Publish(agent.TopicSubAgentCancel, agent.SubAgentCancel{
					SessionID:     sessionID,
					ParentAgentID: parentAgentID,
				})
			}
			if agentCancel != nil {
				agentCancel()
			}
			if lease != nil {
				lease.Finish(session.RunStateCanceled, "canceled")
			}
			if attachRunID != "" && a.deps.Runs != nil {
				_ = a.deps.Runs.Cancel(attachRunID)
			}
			a.chatMu.Lock()
			a.clearEscHint()
			a.chatMu.Unlock()
			return true
		} else {
			a.lastEsc = time.Now()
			a.escHint = true
			a.escTimer = time.AfterFunc(doubleEscWindow, func() {
				a.chatMu.Lock()
				a.clearEscHint()
				a.chatMu.Unlock()
			})
		}
	}

	if kev.Key() == tcell.KeyCtrlC {
		if kev.Modifiers()&tcell.ModShift != 0 {
			a.copySelection()
			return true
		}
		if a.copySelection() {
			return true
		}
		if a.handleCtrlC() {
			return true
		}
		a.quit = true
		return false
	}

	if ov := a.getOverlay(); ov != nil {
		if resolveGlobal(kev) == ActionQuit {
			a.quit = true
			return false
		}
		if ov.HandleKey(kev) {
			return true
		}
		return true
	}

	if resolveGlobal(kev) == ActionVoiceToggle {
		a.toggleVoice()
		return true
	}

	if resolveGlobal(kev) == ActionCopy {
		a.copySelection()
		return true
	}

	if resolveGlobal(kev) == ActionQueue {
		a.openQueueMenu("")
		return true
	}

	if resolveGlobal(kev) == ActionModeNext && a.modeTab(kev) {
		a.cycleMode()
		return true
	}

	if kev.Key() == tcell.KeyCtrlV && a.attachClipboardImage() {
		return true
	}

	if a.dispatchPluginBinding(kev) {
		return true
	}

	if a.root != nil && a.root.HandleKey(kev) {
		return true
	}
	switch resolveGlobal(kev) {
	case ActionQuit:
		a.quit = true
	case ActionThemeNext:
		styles.Next()
		applyThemeHook()
		a.chat.Invalidate()
		if a.deps.Config != nil {
			a.deps.Config.Theme = styles.Name()
			go config.SaveTheme(styles.Name())
		}
		return true
	case ActionSettings:
		a.openSettings()
		return true
	}
	return false
}

func (a *App) copySelection() bool {
	a.chatMu.Lock()
	var text string
	selected := false
	if a.home != nil && a.home.Input().HasSelection() {
		selected = true
		text = a.home.Input().SelectedText()
	}
	if text == "" && a.chat != nil && a.chat.HasSelection() {
		selected = true
		text = a.chat.SelectedText()
	}
	a.chatMu.Unlock()
	if !selected {
		return false
	}
	if text != "" && a.screen != nil {
		a.screen.SetClipboard([]byte(text))
	}
	return true
}

func newSettingsOverlay(a *App) *settings.Settings {
	s := settings.New(a.deps)
	s.SetChatHistoryMode(a.historyMode())
	s.SetSelectedModel(a.model.provider, a.model.model)
	s.SetOnModelChange(func(provider string, model llm.Model) {
		a.chatMu.Lock()
		a.model = selectedModel{provider: provider, model: model}
		a.reasoningEffort = ""
		a.refreshHomeLocked()
		a.chatMu.Unlock()
	})
	s.SetReasoningEffort(a.reasoningEffort)
	s.SetOnReasoningEffortChange(func(effort string) {
		a.chatMu.Lock()
		a.reasoningEffort = effort
		a.refreshHomeLocked()
		a.chatMu.Unlock()
	})
	if a.session != nil {
		info := a.session.info
		s.SetActiveSession(&info)
	}
	s.SetOnSessionChange(func(info settings.SessionInfo) {
		a.activateSession(info)
	})
	s.SetOnSessionClear(func() {
		a.stopAttach()
		a.chatMu.Lock()
		oldSessionID := ""
		if a.session != nil {
			oldSessionID = a.session.info.ID
		}
		a.agent = nil
		a.agentCancel = nil
		a.agentLease = nil
		a.session = nil
		a.history = nil
		a.usage = llm.Usage{}
		a.running = false
		a.mode = agent.ModeAuto
		a.resetTranscriptsLocked()
		a.viewID = ""
		a.refreshHomeLocked()
		a.chatMu.Unlock()
		a.clearIdleQueue(oldSessionID)
		a.clearQueue()
		a.requestRedraw()
	})
	s.SetPostUI(a.postUI)
	s.SetOnClose(func() {
		s.CancelAsync()
		a.setOverlay(nil)
	})
	s.SetOnSTTChange(func() {
		if fresh, err := config.Load(); err == nil {
			if a.deps.Config != nil {
				*a.deps.Config = *fresh
			} else {
				a.deps.Config = fresh
			}
		}
	})
	s.SetOnThemeChange(func() {
		a.chat.Invalidate()
		a.requestRedraw()
		if a.deps.Config != nil {
			a.deps.Config.Theme = styles.Name()
			go config.SaveTheme(styles.Name())
		}
	})
	s.SetOnLanguageChange(func() {
		a.chat.Invalidate()
		if a.home != nil {
			a.home.RefreshTranslations()
		}
		a.requestRedraw()
		if a.deps.Config != nil {
			previous := a.deps.Config.Language
			a.deps.Config.Language = i18n.Current()
			if err := config.SaveLanguage(i18n.Current()); err != nil {
				a.deps.Config.Language = previous
			}
		}
	})
	s.SetOnChatHistoryModeChange(func(mode components.ChatHistoryMode) {
		if a.chat != nil {
			a.chat.SetHistoryMode(mode)
		}
		a.requestRedraw()
		previous := ""
		if a.deps.Config != nil {
			previous = a.deps.Config.ChatHistoryMode
			a.deps.Config.ChatHistoryMode = string(mode)
		}
		if err := config.SaveChatHistoryMode(string(mode)); err != nil {
			if a.deps.Config != nil {
				a.deps.Config.ChatHistoryMode = previous
			}
			a.showError(i18n.Tf("settings.history.saveError", err.Error()))
		}
	})
	s.SetOnRequestUpdate(func() {
		a.setOverlay(nil)
		rel, found, err := update.DetectLatest(context.Background())
		if err != nil || !found {
			return
		}
		modal := NewUpdateModal(rel.Version,
			func() error {
				return update.UpdateToLatest(context.Background())
			},
			func() {
				a.setOverlay(nil)
			},
		)
		modal.SetRedraw(func() { a.requestRedraw() })
		modal.SetQuit(func() {
			a.screen.Fini()
			os.Exit(0)
		})
		a.setOverlay(modal)
		a.requestRedraw()
	})
	s.SetOnProviderChange(func() {
		a.reloadConfig()
	})
	s.SetRequestRedraw(func() { a.requestRedraw() })
	return s
}

func (a *App) openSettings() {
	if a.getOverlay() != nil {
		return
	}
	a.setOverlay(newSettingsOverlay(a))
}

func (a *App) openSettingsProviders() {
	s := newSettingsOverlay(a)
	s.OpenProviders()
	a.onboardingActive.Store(false)
	a.setOverlay(s)
	a.requestRedraw()
}

func (a *App) escHandledLocally() bool {
	if a.getOverlay() != nil {
		return true
	}
	if a.home != nil && a.home.AskOpen() {
		return true
	}
	return a.chat != nil && a.chat.HasBack()
}

func (a *App) clearEscHint() {
	a.lastEsc = time.Time{}
	if a.escTimer != nil {
		a.escTimer.Stop()
		a.escTimer = nil
	}
	a.escHint = false
	a.requestRedraw()
}

func (a *App) handleCtrlC() bool {
	if a.getOverlay() != nil {
		return false
	}
	if a.home == nil || a.home.AskOpen() {
		return false
	}

	a.chatMu.Lock()
	defer a.chatMu.Unlock()

	in := a.home.Input()
	if !in.Empty() {
		in.Clear()
		a.clearCtrlCHint()
		return true
	}

	if !a.lastCtrlC.IsZero() && time.Since(a.lastCtrlC) < doubleEscWindow {
		a.clearCtrlCHint()
		return false
	}

	a.lastCtrlC = time.Now()
	a.ctrlCHint = true
	a.ctrlCTimer = time.AfterFunc(doubleEscWindow, func() {
		a.chatMu.Lock()
		a.clearCtrlCHint()
		a.chatMu.Unlock()
	})
	return true
}

func (a *App) clearCtrlCHint() {
	a.lastCtrlC = time.Time{}
	if a.ctrlCTimer != nil {
		a.ctrlCTimer.Stop()
		a.ctrlCTimer = nil
	}
	a.ctrlCHint = false
	a.requestRedraw()
}

func (a *App) refreshHomeLocked() {
	if a.home == nil {
		return
	}
	a.home.SetModel(a.modelDisplay())
	a.home.SetReasoningEffort(a.reasoningEffort)
	a.home.SetMode(string(a.mode))
	a.home.SetRunning(a.running)
	a.home.SetUsage(a.usage)
	if a.model.model.Config != nil {
		a.home.SetMaxInputTokens(a.model.model.MaxInputTokens())
	}
	a.refreshActiveWorkLocked()
}

func (a *App) modeTab(ev *tcell.EventKey) bool {
	if ev.Key() != tcell.KeyTab || ev.Modifiers() != 0 {
		return false
	}
	return a.home == nil || (!a.home.AskOpen() && !a.home.PickOpen())
}

func (a *App) cycleMode() {
	a.chatMu.Lock()
	running := a.running
	a.chatMu.Unlock()
	if running {
		return
	}
	var next agent.Mode
	switch a.mode {
	case agent.ModePlan:
		next = agent.ModeBuild
	case agent.ModeBuild:
		next = agent.ModeAuto
	default:
		next = agent.ModePlan
	}
	a.setMode(next)
}

func (a *App) setMode(m agent.Mode) {
	defer a.refreshViewHooks()
	m = agent.NormalizeMode(m)
	a.chatMu.Lock()
	a.mode = m
	if a.agent != nil {
		a.agent.SetMode(m)
	}
	if a.session != nil {
		a.session.info.Mode = string(m)
	}
	a.refreshHomeLocked()
	sess := a.session
	a.chatMu.Unlock()

	if sess != nil && a.deps.Sessions != nil {
		if err := a.deps.Sessions.SetMode(sess.info.ID, string(m)); err != nil {
			a.showError(i18n.Tf("app.error.mode", err.Error()))
		}
	}
	a.requestRedraw()
}

func (a *App) refreshMentionItemsLocked() {
	if a.home == nil {
		return
	}
	var agents, files []components.ListItem
	for _, it := range a.baseMentionItems {
		if it.Data == "agent" {
			agents = append(agents, it)
		} else {
			files = append(files, it)
		}
	}
	items := make([]components.ListItem, 0, len(a.baseMentionItems)+len(a.home.AttachmentBar().Attachments()))
	items = append(items, agents...)
	for _, att := range a.home.AttachmentBar().Attachments() {
		items = append(items, components.ListItem{Label: attachmentMentionName(att), Detail: string(att.Type), Data: "attachment"})
	}
	items = append(items, files...)
	a.home.SetMentionItems(items)
}

func attachmentMentionName(att llm.Attachment) string {
	name := att.FileName
	if name == "" {
		name = i18n.T("home.attachment")
	}
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return i18n.T("home.attachment")
	}
	return strings.Join(fields, "_")
}

func (a *App) activateSession(info settings.SessionInfo) {
	a.beginSessionFollow(info)
}

func (a *App) loadSessionIntoChatLocked() {
	if a.session == nil {
		return
	}
	if a.main != nil {
		a.main.assistant = nil
		a.main.thinking = nil
		a.main.toolByID = make(map[string]*components.ChatItem)
		a.main.pendingTools = nil
		a.main.done = false
		a.main.err = ""
		a.main.started = false
	}
	if a.main == nil {
		id := ""
		if a.agent != nil {
			id = a.agent.ID
		}
		a.main = newTranscript(id, i18n.T("chat.orchestrator"))
	}
	a.usage = a.session.info.Usage
	msgs := a.session.info.Messages
	if len(msgs) > initialChatMessages {
		msgs = msgs[len(msgs)-initialChatMessages:]
	}
	items := messagesToItemsWithInsertions(msgs, a.loadBtwHistoryLocked(a.session.info.ID))
	items = a.mergeLiveTaskItemsLocked(items)
	a.main.items = items
	a.main.toolByID = make(map[string]*components.ChatItem, len(items))
	for _, it := range items {
		if it.Kind == components.ItemTool && it.ID != "" {
			a.main.toolByID[it.ID] = it
		}
	}
	a.loadedFloor = seqFloor(msgs)
	hasMore := len(a.session.info.Messages) > len(msgs)
	if a.session.info.CompactionParentID != "" {
		hasMore = true
	}
	a.chat.SetHasMore(hasMore)
	mainID := ""
	if a.agent != nil {
		mainID = a.agent.ID
	}
	if a.viewID == "" || a.viewID == mainID {
		a.showTranscript(a.main)
		a.chat.SetBack(false)
	}
	a.reconcileSubTranscriptsLocked()
	a.refreshHomeLocked()
	a.seedHistoryFromSessionLocked()
	if rt := a.runtimes[a.session.info.ID]; rt != nil {
		rt.history = a.history
	}
}

func (a *App) loadBtwHistoryLocked(parentSessionID string) []timedHistoryItem {
	if a.deps.Sessions == nil || parentSessionID == "" {
		return nil
	}
	children, err := a.deps.Sessions.BtwChildren(parentSessionID)
	if err != nil || len(children) == 0 {
		return nil
	}
	if a.subs == nil {
		a.subs = make(map[string]*agentTranscript)
	}
	entries := make([]timedHistoryItem, 0, len(children))
	for _, child := range children {
		msgs, err := a.deps.Sessions.Messages(child.ID)
		if err != nil || len(msgs) == 0 {
			continue
		}
		items := messagesToItems(msgs)
		if len(items) == 0 {
			continue
		}
		question, answer := "", ""
		for _, m := range msgs {
			if m.Role != llm.RoleUser {
				continue
			}
			if text := strings.TrimSpace(messageText(m)); text != "" {
				question = text
				break
			}
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Role != llm.RoleAssistant {
				continue
			}
			if text := strings.TrimSpace(messageText(msgs[i])); text != "" {
				answer = text
				break
			}
		}
		card := &components.ChatItem{
			Kind:           components.ItemSubagent,
			ID:             "btw-" + child.ID,
			AgentID:        child.ID,
			SubagentName:   "btw",
			SubagentStatus: "finished",
			SubagentTask:   question,
			SubagentOutput: answer,
		}
		t := newTranscript(child.ID, "btw")
		t.started = true
		t.done = true
		t.items = items
		t.toolByID = make(map[string]*components.ChatItem)
		for _, it := range items {
			if it.Kind == components.ItemTool && it.ID != "" {
				t.toolByID[it.ID] = it
			}
		}
		a.subs[child.ID] = t
		entries = append(entries, timedHistoryItem{at: child.CreatedAt, item: card})
	}
	return entries
}

func (a *App) mergeLiveTaskItemsLocked(items []*components.ChatItem) []*components.ChatItem {
	if a.main == nil || len(a.taskByAgent) == 0 {
		return items
	}
	live := make(map[string]*components.ChatItem, len(a.taskByAgent))
	for _, link := range a.taskByAgent {
		if link == nil || link.item == nil || link.transcriptID != a.main.id {
			continue
		}
		if link.item.ToolDone || link.item.ToolErr != "" {
			continue
		}
		live[link.item.ID] = link.item
	}
	if len(live) == 0 {
		return items
	}
	seen := make(map[string]bool, len(live))
	for i, it := range items {
		if it.Kind != components.ItemTool {
			continue
		}
		if l, ok := live[it.ID]; ok {
			items[i] = l
			seen[it.ID] = true
		}
	}
	for id, l := range live {
		if !seen[id] {
			items = append(items, l)
		}
	}
	return items
}

func (a *App) seedHistoryFromSessionLocked() {
	msgs := a.session.info.Messages
	h := make([]llm.Message, 0, len(msgs)+1)
	if a.agent != nil && a.agent.SystemPrompt != "" {
		h = append(h, llm.SystemMessage(a.agent.SystemPrompt))
	}
	h = append(h, session.MessagesToLLM(msgs)...)
	a.history = h
	a.seedInputHistoryLocked(msgs)
}

func (a *App) seedInputHistoryLocked(msgs []session.Message) {
	if a.home == nil {
		return
	}
	items := make([]string, 0, len(msgs))
	for _, m := range session.MessagesToLLM(msgs) {
		if m.Role != llm.RoleUser {
			continue
		}
		if text := strings.TrimSpace(llm.MessageText(m)); text != "" {
			items = append(items, text)
		}
	}
	a.home.Input().SetHistory(items)
}

const initialChatMessages = 50

func seqFloor(msgs []session.Message) int {
	floor := 0
	for _, m := range msgs {
		if floor == 0 || m.Seq < floor {
			floor = m.Seq
		}
	}
	return floor
}

func messageText(m session.Message) string {
	return stripAttachmentsBlock(messageRawText(m))
}

func stripAttachmentsBlock(text string) string {
	return attach.StripBlock(text)
}

func messageRawText(m session.Message) string {
	switch c := m.Content.(type) {
	case string:
		return c
	case llm.Content:
		return c.Text
	case map[string]any:
		if text, ok := c["text"].(string); ok {
			return text
		}
	case []any:
		for _, item := range c {
			if mm, ok := item.(map[string]any); ok {
				if t, ok := mm["type"].(string); ok && t == "text" {
					if text, ok := mm["text"].(string); ok {
						return text
					}
				}
			}
		}
	}
	return ""
}

func messageAttachments(m session.Message) []llm.Attachment {
	return session.AttachmentsOf(m)
}

func (a *App) draw() {
	a.chatMu.Lock()
	w, h := a.screen.Size()
	if w < 1 || h < 1 {
		a.chatMu.Unlock()
		return
	}
	a.drawLocked()
	a.chatMu.Unlock()
	a.screen.Show()
}

func (a *App) drawLocked() {
	w, h := a.screen.Size()
	if w < 1 || h < 1 {
		return
	}
	bounds := layout.Region{Left: 0, Top: 0, Width: w, Height: h}
	notices := a.noticeCenter().Snapshot()
	if a.home != nil {
		a.home.SetNotices(notices)
	}
	if a.root != nil {
		a.root.Draw(a.screen, bounds, true)
	}
	if ov := a.getOverlay(); ov != nil {
		ov.Draw(a.screen, bounds, true)
	}
	if a.home == nil && a.getOverlay() == nil {
		var stack components.NoticeStack
		area := layout.Region{Left: 2, Top: 0, Width: w - 4, Height: h - 2}
		stack.Draw(a.screen, area, notices)
	}
	th := styles.Current()
	style := th.Base().Foreground(th.Error)
	hintY := h - 2
	if a.getOverlay() == nil {
		switch {
		case a.escHint:
			components.DrawText(a.screen, 2, hintY, i18n.T("app.escInterrupt"), style)
		case a.ctrlCHint:
			components.DrawText(a.screen, 2, hintY, i18n.T("app.ctrlCQuit"), style)
		}
	}
}

func appendPasteKey(buf *strings.Builder, e *tcell.EventKey) {
	switch e.Key() {
	case tcell.KeyRune:
		buf.WriteRune(e.Rune())
	case tcell.KeyEnter:
		buf.WriteByte('\r')
	case tcell.KeyCtrlJ:
		buf.WriteByte('\n')
	case tcell.KeyTab:
		buf.WriteByte('\t')
	}
}

func (a *App) handleFilePaste(text string) {
	if a.home != nil && a.home.AskOpen() {
		a.chatMu.Lock()
		a.home.AskPicker().InsertPaste(text)
		a.chatMu.Unlock()
		a.requestRedraw()
		return
	}

	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if text == "" {
		a.attachClipboardImage()
		return
	}

	if paths := resolvePastedPaths(text); len(paths) > 0 {
		for _, path := range paths {
			a.tryAttachFile(path)
		}
		return
	}

	if len(text) > components.LongTextThreshold {
		a.chatMu.Lock()
		if a.home != nil {
			a.home.Input().InsertLongText(text)
		}
		a.chatMu.Unlock()
		a.requestRedraw()
		return
	}
	a.pasteShortText(text)
}

func (a *App) attachClipboardImage() bool {
	data, ok := readClipboardImage()
	if !ok {
		return false
	}
	return a.tryAttachBytes(clipboardImageName(data), data)
}

func (a *App) pasteShortText(text string) {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	if a.home == nil {
		return
	}
	if a.home.AskOpen() {
		a.home.AskPicker().InsertPaste(text)
		a.requestRedraw()
		return
	}
	input := a.home.Input()
	input.InsertText(text)
	a.requestRedraw()
}

func (a *App) tryAttachFile(path string) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}

	if !a.validateMediaForModel(mime.TypeByExtension(filepath.Ext(path))) {
		return
	}

	att, err := attach.FromPath(path)
	if err != nil {
		a.showError(i18n.Tf("app.error.attach", err.Error()))
		return
	}

	a.addAttachment(att)
}

func (a *App) tryAttachBytes(name string, data []byte) bool {
	if !a.validateMediaForModel(attach.MediaType(name, data)) {
		return false
	}

	att, err := attach.FromBytes(name, data)
	if err != nil {
		a.showError(i18n.Tf("app.error.attach", err.Error()))
		return false
	}

	a.addAttachment(att)
	return true
}

func (a *App) addAttachment(att llm.Attachment) {
	a.chatMu.Lock()
	if a.home != nil {
		a.home.AttachmentBar().Add(att)
		a.home.Input().InsertMention(attachmentMentionName(att))
		a.home.Input().InsertRune(' ')
		a.refreshMentionItemsLocked()
		a.refreshHomeLocked()
	}
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) validateFileForModel(path string) bool {
	return a.validateMediaForModel(mime.TypeByExtension(filepath.Ext(path)))
}

func (a *App) validateMediaForModel(mediaType string) bool {
	if a.model.model.Config == nil {
		return true
	}

	config := a.model.model.Config

	switch {
	case strings.HasPrefix(mediaType, "image/"):
		if config.Modalities == nil || !strings.Contains(strings.Join(config.Modalities.Input, ","), "image") {
			a.showError(i18n.T("app.error.noImage"))
			return false
		}
	case strings.HasPrefix(mediaType, "audio/"):
		if config.Modalities == nil || !strings.Contains(strings.Join(config.Modalities.Input, ","), "audio") {
			a.showError(i18n.T("app.error.noAudio"))
			return false
		}
	}
	return true
}

func (a *App) showError(msg string) {
	msg = applyNoticeHook("error", msg, "error")
	a.noticeCenter().Push(components.NoticeError, msg, "")
}
