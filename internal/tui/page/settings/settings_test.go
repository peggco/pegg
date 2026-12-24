package settings

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/core/logger"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/llm/credentials"
	"github.com/peggco/pegg/internal/llm/subscription"
	"github.com/peggco/pegg/internal/pegglogin"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func drawSettings(t *testing.T, w, h int, s *Settings) {
	t.Helper()
	screen := newSim(t, w, h)
	s.Draw(screen, layout.Region{Left: 0, Top: 0, Width: w, Height: h}, true)
	screen.Show()
}

func newSim(t *testing.T, w, h int) tcell.Screen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(w, h)
	return s
}

func TestSettingsDrawSmoke(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	for _, size := range [][2]int{{80, 24}, {120, 40}, {50, 15}, {200, 50}} {
		drawSettings(t, size[0], size[1], New(Deps{}))
	}
}

func TestSettingsTabs(t *testing.T) {
	s := New(Deps{})
	if s.tab != tabGeneral {
		t.Fatalf("initial tab = %v, want general", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	if s.tab != tabSession {
		t.Errorf("after Tab tab = %v, want Session", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabMCP {
		t.Errorf("after Right tab = %v, want MCP", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabSkills {
		t.Errorf("after Right tab = %v, want Skills", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabRules {
		t.Errorf("after Right tab = %v, want Rules", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabPlugins {
		t.Errorf("after Right tab = %v, want Plugins", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabPermissions {
		t.Errorf("after Right tab = %v, want Permissions", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabMemory {
		t.Errorf("after Right tab = %v, want Memory", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabSystem {
		t.Errorf("after Right tab = %v, want System", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyUp, 0, 0))
	s.HandleKey(tcell.NewEventKey(tcell.KeyUp, 0, 0))
	s.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	if s.tab != tabGeneral {
		t.Errorf("after wrap tab = %v, want General", s.tab)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyLeft, 0, 0))
	if s.tab != tabSystem {
		t.Errorf("after Left tab = %v, want System", s.tab)
	}
}

func TestSettingsEscCloses(t *testing.T) {
	s := New(Deps{})
	closed := false
	s.SetOnClose(func() { closed = true })
	s.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	if !closed {
		t.Error("Esc should fire onClose")
	}
}

func TestSettingsGeneralEnterOpensProviderSub(t *testing.T) {
	s := New(Deps{})
	s.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if s.sub == nil {
		t.Fatal("Enter on Provider row should open a sub-modal")
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	if s.sub != nil {
		t.Error("Esc should close the sub-modal")
	}
}

func TestSettingsSubOpensModelPickerAndBack(t *testing.T) {
	s := New(Deps{})
	s.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	s.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if s.sub == nil {
		t.Fatal("Enter on Model row should open the picker")
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	if s.sub != nil {
		t.Error("Esc should close the picker")
	}
}

type slowModelProvider struct {
	name    string
	started chan struct{}
	release <-chan struct{}
}

func (p *slowModelProvider) Name() string { return p.name }
func (p *slowModelProvider) Chat(context.Context, *llm.Request) (*llm.Response, error) {
	return &llm.Response{}, nil
}
func (p *slowModelProvider) ChatStream(context.Context, *llm.Request, llm.StreamHandler) error {
	return nil
}
func (p *slowModelProvider) ListModels(ctx context.Context) ([]llm.Model, error) {
	if p.started != nil {
		close(p.started)
	}
	select {
	case <-p.release:
		return []llm.Model{{ID: "slow-model"}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSettingsModelPickerDoesNotBlockOnSlowProvider(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mgr := llm.NewManager(event.New(), logger.New(logger.LevelError, permDiscardHandler{}), nil)
	release := make(chan struct{})
	defer close(release)
	started := make(chan struct{})
	llm.RegisterProvider("settings-slow-model", func(cfg config.LLMConfig) (llm.Provider, error) {
		return &slowModelProvider{name: cfg.Provider, started: started, release: release}, nil
	})
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: "settings-slow-model"}}
	s := New(Deps{Config: cfg, LLM: mgr})
	s.SetPostUI(func(func()) {})

	done := make(chan struct{})
	go func() {
		s.openModels()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("opening the model picker blocked on a slow provider")
	}
	if s.sub == nil {
		t.Fatal("model picker did not open")
	}
}

func TestSettingsGeneralRowSelection(t *testing.T) {
	s := New(Deps{})
	g := s.general
	if g.index != 0 {
		t.Fatalf("initial index = %d", g.index)
	}
	s.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	s.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if g.index != 1 {
		t.Errorf("after Down index = %d, want 1", g.index)
	}
	for i := 0; i < 6; i++ {
		s.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	}
	if g.index != generalRowCount-1 {
		t.Errorf("index should clamp at %d, got %d", generalRowCount-1, g.index)
	}
}

func TestSettingsChatHistoryMode(t *testing.T) {
	t.Cleanup(func() { i18n.Set(i18n.English) })
	s := New(Deps{})
	var selected components.ChatHistoryMode
	s.SetOnChatHistoryModeChange(func(mode components.ChatHistoryMode) { selected = mode })
	if got := s.chatHistoryModeLabel(); got != i18n.T("settings.history.detailed") {
		t.Fatalf("default history label = %q, want detailed", got)
	}

	s.openChatHistory()
	modal, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("openChatHistory did not open a list modal: %T", s.sub)
	}
	modal.list.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	modal.list.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	if selected != components.ChatHistoryCompact {
		t.Fatalf("selected mode = %q, want compact", selected)
	}
	if s.chatHistoryMode != components.ChatHistoryCompact {
		t.Fatalf("stored mode = %q, want compact", s.chatHistoryMode)
	}
	if got := s.chatHistoryModeLabel(); got != i18n.T("settings.history.compact") {
		t.Fatalf("history label after pick = %q, want compact", got)
	}
	if s.sub != nil {
		t.Fatal("picking a history mode should close the picker")
	}
}

func TestSettingsLanguageRow(t *testing.T) {
	t.Cleanup(func() { i18n.Set(i18n.English) })

	s := New(Deps{})
	rows := s.general.rows()
	if len(rows) != generalRowCount {
		t.Fatalf("general rows = %d, want %d", len(rows), generalRowCount)
	}
	last := rows[len(rows)-1].label
	if last != i18n.T("settings.general.language") {
		t.Fatalf("last row label = %q, want language", last)
	}

	changed := false
	s.SetOnLanguageChange(func() { changed = true })

	s.openLanguages()
	modal, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("openLanguages did not open a list modal: %T", s.sub)
	}
	modal.list.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	modal.list.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	if i18n.Current() != i18n.Turkish {
		t.Errorf("current language = %q, want %q", i18n.Current(), i18n.Turkish)
	}
	if !changed {
		t.Error("onLanguageChange was not fired")
	}
	if s.sub != nil {
		t.Error("language picker should close after selection")
	}
}

func TestListModalHandleKey(t *testing.T) {
	back := false
	m := &listModal{title: "x", list: components.NewList("x"), onBack: func() { back = true }}
	m.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	if !back {
		t.Error("Esc on listModal should trigger onBack")
	}
}

func TestOpenProvidersIncludesConfiguredProviders(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{
		Provider: "pegg-team Acme",
		Driver:   "openai",
		BaseURL:  "https://team.example.com/v1",
	}}

	s := New(Deps{Config: cfg})
	s.openProviders()

	modal, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("openProviders did not open a list modal: %T", s.sub)
	}
	found := false
	for _, item := range modal.list.Items() {
		if item.Label != "pegg-team Acme" {
			continue
		}
		found = true
		if !item.Marked {
			t.Fatal("configured team provider should be marked as configured")
		}
	}
	if !found {
		t.Fatalf("configured team provider missing from provider list: %+v", modal.list.Items())
	}
}

func TestSettingsAllTabsDraw(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := New(Deps{})
	for i := 0; i < tabKindCount; i++ {
		s.tab = tabKind(i)
		drawSettings(t, 80, 24, s)
		drawSettings(t, 110, 32, s)
	}
}

func TestSettingsSubModalsDraw(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := New(Deps{})
	s.general.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	drawSettings(t, 80, 24, s)
	s.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	s.general.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	s.general.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	drawSettings(t, 80, 24, s)
	s.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	s.general.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	s.general.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	drawSettings(t, 80, 24, s)
}

func TestSettingsSetSelectedModel(t *testing.T) {
	s := New(Deps{})
	s.SetSelectedModel("provider-x", llm.Model{ID: "model-y", Name: "Model Y"})
	if got := s.modelDisplay(); got != "provider-x/Model Y" {
		t.Errorf("modelDisplay = %q, want provider-x/Model Y", got)
	}
}

func TestSettingsSelectedModelEmptyDisplay(t *testing.T) {
	s := New(Deps{})
	if got := s.modelDisplay(); got != "—" {
		t.Errorf("empty modelDisplay = %q, want em dash", got)
	}
}

func TestSettingsAllTabsMouseSmoke(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	styles.RegisterDefaults()
	styles.Set("dark")
	for i := 0; i < tabKindCount; i++ {
		s := New(Deps{})
		s.tab = tabKind(i)
		s.tabs.SetActive(i)
		drawSettings(t, 100, 30, s)
		content := s.contentRegion()
		for y := content.Top; y < content.Bottom() && y < content.Top+12; y++ {
			s.HandleMouse(content.Left+2, y, tcell.ButtonPrimary)
			s.HandleMouse(content.Left+2, y, tcell.WheelDown)
			if s.sub != nil {
				s.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
				drawSettings(t, 100, 30, s)
				content = s.contentRegion()
			}
		}
	}
}

func TestSettingsOpenSubscription(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := New(Deps{})
	subscription.Register(subscription.Info{
		Provider: "tuisub",
		Hint:     "run tui-cli",
		Status:   func() credentials.Status { return credentials.Status{Provider: "tuisub", LoggedIn: true} },
	})
	s.openSubscription("tuisub", mustSub(t, "tuisub"))
	if s.sub != nil {
		t.Fatal("signed-in subscription should close the modal")
	}
	if s.errMsg != "" {
		t.Fatalf("errMsg = %q", s.errMsg)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range cfg.Providers {
		if p.Provider == "tuisub" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tuisub provider not saved: %+v", cfg.Providers)
	}
}

func TestSettingsOpenSubscriptionNotSignedIn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := New(Deps{})
	subscription.Register(subscription.Info{
		Provider: "tuisub2",
		Hint:     "run tui-cli",
		Status:   func() credentials.Status { return credentials.Status{Provider: "tuisub2", LoggedIn: false} },
	})
	s.openSubscription("tuisub2", mustSub(t, "tuisub2"))
	if s.sub == nil {
		t.Fatal("not-signed-in subscription should show instructions")
	}
}

func TestSettingsOpenSubscriptionPreservesProviderFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{
		Provider: "tuisub3",
		APIKey:   "sk-existing",
		BaseURL:  "http://localhost:9999/v1",
		Timeout:  42,
		Headers:  map[string]string{"X-Test": "1"},
	}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	s := New(Deps{})
	subscription.Register(subscription.Info{
		Provider: "tuisub3",
		Hint:     "run tui-cli",
		Status:   func() credentials.Status { return credentials.Status{Provider: "tuisub3", LoggedIn: true} },
	})
	s.openSubscription("tuisub3", mustSub(t, "tuisub3"))
	if s.errMsg != "" {
		t.Fatalf("errMsg = %q", s.errMsg)
	}

	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got.Providers {
		if p.Provider != "tuisub3" {
			continue
		}
		if p.APIKey != "sk-existing" || p.BaseURL != "http://localhost:9999/v1" ||
			p.Timeout != 42 || p.Headers["X-Test"] != "1" {
			t.Fatalf("provider fields wiped: %+v", p)
		}
		return
	}
	t.Fatal("tuisub3 provider not saved")
}

func mustSub(t *testing.T, name string) subscription.Info {
	t.Helper()
	info, ok := subscription.Get(name)
	if !ok {
		t.Fatalf("subscription %q not registered", name)
	}
	return info
}

func TestSettingsSetSelectedModelUsesID(t *testing.T) {
	s := New(Deps{})
	s.SetSelectedModel("p", llm.Model{ID: "m1"})
	if got := s.modelDisplay(); got != "p/m1" {
		t.Errorf("modelDisplay = %q, want p/m1", got)
	}
}

func TestSettingsTabClick(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := New(Deps{})
	drawSettings(t, 100, 30, s)
	inner := s.innerRegion()

	var targetX int
	for x := inner.Left; x < inner.Right(); x++ {
		if idx, ok := s.tabs.HandleMouse(x, inner.Top); ok && idx == 1 {
			targetX = x
			break
		}
	}
	if targetX == 0 {
		t.Fatal("could not locate the Session tab")
	}
	if !s.HandleMouse(targetX, inner.Top, tcell.ButtonPrimary) {
		t.Fatal("tab click should be handled")
	}
	if s.tab != tabSession {
		t.Fatalf("tab = %v, want Session", s.tab)
	}
}

func TestSettingsGeneralRowClick(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := New(Deps{})
	drawSettings(t, 100, 30, s)
	content := s.contentRegion()

	if !s.HandleMouse(content.Left+2, content.Top, tcell.ButtonPrimary) {
		t.Fatal("row click should be handled")
	}
	if s.sub == nil {
		t.Fatal("clicking the Provider row should open a sub-modal")
	}
}

func TestSettingsOutsideClickCloses(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := New(Deps{})
	closed := false
	s.SetOnClose(func() { closed = true })
	drawSettings(t, 100, 30, s)

	if !s.HandleMouse(0, 0, tcell.ButtonPrimary) {
		t.Fatal("outside click should be handled")
	}
	if !closed {
		t.Fatal("clicking outside the dialog should close it")
	}
}

func TestListModalMouse(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	l := components.NewList("x")
	l.SetItems([]components.ListItem{{Label: "a"}, {Label: "b"}})
	selected := -1
	l.SetOnSelect(func(i int, _ components.ListItem) { selected = i })
	back := false
	m := &listModal{title: "x", list: l, onBack: func() { back = true }}
	screen := newSim(t, 60, 20)
	m.Draw(screen, layout.Region{Left: 0, Top: 0, Width: 60, Height: 20}, true)

	if !m.HandleMouse(m.region.Left+1, m.region.Top, tcell.ButtonPrimary) {
		t.Fatal("list click should be handled")
	}
	if selected != 0 {
		t.Fatalf("selected = %d, want 0", selected)
	}
	m.HandleMouse(0, 0, tcell.ButtonPrimary)
	if !back {
		t.Fatal("clicking outside the list modal should close it")
	}
}

func TestSettingsListTabClick(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	styles.RegisterDefaults()
	styles.Set("dark")
	s := New(Deps{})
	s.tab = tabPlugins
	s.tabs.SetActive(int(tabPlugins))
	drawSettings(t, 100, 30, s)
	content := s.contentRegion()

	if !s.HandleMouse(content.Left+2, content.Top, tcell.ButtonPrimary) {
		t.Fatal("click on a list item should be handled")
	}
}

func TestSettingsUnconfiguredPeggForeverShowsLoginChoice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: pegglogin.ProviderName}}
	s := New(Deps{Config: cfg})
	s.openProviders()

	providers, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("openProviders did not open a list modal: %T", s.sub)
	}
	target := -1
	for i, item := range providers.list.Items() {
		if item.Label == pegglogin.ProviderName {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatalf("pegg-forever missing from provider list: %+v", providers.list.Items())
	}
	for providers.list.SelectedIndex() != target {
		if !providers.list.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0)) {
			t.Fatalf("could not select pegg-forever at index %d", target)
		}
	}
	providers.list.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	choice, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("expected a login/API-key choice modal, got %T", s.sub)
	}
	items := choice.list.Items()
	if len(items) != 2 {
		t.Fatalf("choice count = %d, want 2", len(items))
	}
	if items[0].Label != i18n.T("onboarding.login") || items[1].Label != i18n.T("onboarding.apiKey") {
		t.Fatalf("unexpected choices: %+v", items)
	}
}

func TestSettingsSavePeggForeverDespiteVerificationFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	verified := make(chan struct{}, 1)
	oldVerify := verifyProviderKey
	verifyProviderKey = func(_ context.Context, _, _ string, _ *http.Client) error {
		select {
		case verified <- struct{}{}:
		default:
		}
		return errors.New("models endpoint unavailable")
	}
	t.Cleanup(func() { verifyProviderKey = oldVerify })

	s := New(Deps{Config: config.DefaultConfig()})
	s.openAPIKey(pegglogin.ProviderName)
	fm, ok := s.sub.(*fieldModal)
	if !ok {
		t.Fatalf("openAPIKey did not open a field modal: %T", s.sub)
	}
	fm.field.SetText("vsk_live_test")
	s.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	for _, p := range cfg.Providers {
		if p.Provider != pegglogin.ProviderName {
			continue
		}
		if p.APIKey != "vsk_live_test" {
			t.Fatalf("api key = %q, want vsk_live_test", p.APIKey)
		}
		if p.Driver != "openai" || p.BaseURL != pegglogin.DefaultBaseURL {
			t.Fatalf("provider = %+v, want openai driver and default base url", p)
		}
		select {
		case <-verified:
		case <-time.After(2 * time.Second):
			t.Fatal("verification was not attempted")
		}
		return
	}
	t.Fatal("pegg-forever provider was not saved")
}

func TestSettingsCancelAsyncInvalidatesPendingLogin(t *testing.T) {
	s := New(Deps{})

	canceled := make(chan struct{}, 2)
	gen := s.beginPeggLogin(func() { canceled <- struct{}{} })
	if !s.completePeggLogin(gen) {
		t.Fatal("first login should be current")
	}

	gen = s.beginPeggLogin(func() { canceled <- struct{}{} })
	s.CancelAsync()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("active login was not cancelled")
	}
	if s.completePeggLogin(gen) {
		t.Fatal("late callback after CancelAsync should be rejected")
	}

	gen = s.beginPeggLogin(func() { canceled <- struct{}{} })
	s.cancelPeggLogin()
	if s.completePeggLogin(gen) {
		t.Fatal("late callback after modal cancel should be rejected")
	}
}

func TestSettingsVerificationWarningRunsOnPostUI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	oldVerify := verifyProviderKey
	verifyProviderKey = func(_ context.Context, _, _ string, _ *http.Client) error {
		return errors.New("models endpoint unavailable")
	}
	t.Cleanup(func() { verifyProviderKey = oldVerify })

	s := New(Deps{Config: config.DefaultConfig()})
	queue := make(chan func(), 1)
	s.SetPostUI(func(fn func()) { queue <- fn })

	s.openAPIKey(pegglogin.ProviderName)
	fm, ok := s.sub.(*fieldModal)
	if !ok {
		t.Fatalf("openAPIKey did not open a field modal: %T", s.sub)
	}
	fm.field.SetText("vsk_live_test")
	s.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	if s.errMsg != "" {
		t.Fatalf("errMsg mutated before UI dispatch: %q", s.errMsg)
	}
	select {
	case fn := <-queue:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("verification warning was not dispatched through postUI")
	}
	if s.errMsg == "" {
		t.Fatal("verification warning was not applied")
	}
}
