package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/page/home"
	"github.com/peggco/pegg/internal/tui/styles"
)

func activeWorkScreen(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(w, h)
	return s
}

func activeWorkScreenText(s tcell.Screen, w, h int) string {
	var b strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, _, _, _ := s.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestActiveWorkEntriesIncludeBackgroundShellsAndTasks(t *testing.T) {
	a := &App{
		main: newTranscript("main", "orchestrator"),
		subs: map[string]*agentTranscript{},
	}
	runningShell := &components.ChatItem{
		Kind: components.ItemTool, ID: "s1", ToolName: "bash:go test ./...",
		ToolArgs: `{"command":"go test ./...","description":"run tests"}`,
	}
	doneShell := &components.ChatItem{
		Kind: components.ItemTool, ID: "s2", ToolName: "bash:ls", ToolDone: true,
	}
	runningTask := &components.ChatItem{
		Kind: components.ItemTool, ID: "t1", ToolName: "task:explorer",
		ToolTaskName: "explorer", ToolTaskType: "explorer", ToolTaskStatus: "running",
		ToolTaskAgentID: "sub-1", Activity: "Reading foo.go",
	}
	finishedTask := &components.ChatItem{
		Kind: components.ItemTool, ID: "t2", ToolName: "task:done",
		ToolTaskName: "done", ToolTaskStatus: "finished", ToolDone: true,
	}
	a.main.items = []*components.ChatItem{runningShell, doneShell, runningTask, finishedTask}

	sub := newTranscript("sub-1", "explorer")
	subShell := &components.ChatItem{
		Kind: components.ItemTool, ID: "s3", ToolName: "bash:echo hi",
		ToolArgs: `{"command":"echo hi","description":"say hi"}`,
	}
	sub.items = []*components.ChatItem{subShell}
	a.subs["sub-1"] = sub

	entries := a.activeWorkEntriesLocked()
	shells := 0
	var task *activeWorkEntry
	for i := range entries {
		switch entries[i].kind {
		case activeWorkShell:
			shells++
		case activeWorkTask:
			task = &entries[i]
		}
	}
	if shells != 2 {
		t.Fatalf("active shells = %d, want 2", shells)
	}
	if task == nil || task.name != "explorer" || task.agentID != "sub-1" || task.activity != "Reading foo.go" {
		t.Fatalf("active task = %+v", task)
	}
	if got := shellFullCommand(runningShell); got != "go test ./..." {
		t.Fatalf("full shell command = %q", got)
	}
}

func TestAppActiveWorkStatusBarOpensModal(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	t.Cleanup(func() { i18n.Set(i18n.English) })

	shell := &components.ChatItem{
		Kind: components.ItemTool, ID: "s1", ToolName: "bash:go test ./...",
		ToolArgs: `{"command":"go test ./...","description":"run tests"}`,
	}
	a := &App{
		main: newTranscript("main", "orchestrator"),
		subs: map[string]*agentTranscript{},
		chat: components.NewChat(),
	}
	a.main.items = []*components.ChatItem{shell}
	a.home = home.New()
	a.home.StatusBar().SetOnActiveClick(a.openActiveWorkModal)
	a.refreshActiveWorkLocked()

	screen := activeWorkScreen(t, 120, 1)
	sb := a.home.StatusBar()
	sb.Draw(screen, layout.Region{Left: 0, Top: 0, Width: 120, Height: 1}, true)
	out := activeWorkScreenText(screen, 120, 1)
	if !strings.Contains(out, "1 shell") {
		t.Fatalf("status bar missing active work:\n%s", out)
	}
	x0, _, y, ok := sb.ActiveWorkRegion()
	if !ok || !sb.HandleClick(x0, y) {
		t.Fatal("status bar active work click was not handled")
	}
	if _, ok := a.getOverlay().(*activeWorkModal); !ok {
		t.Fatalf("overlay = %T, want *activeWorkModal", a.getOverlay())
	}
}

func TestActiveWorkModalShellDetailStreamsOutput(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	t.Cleanup(func() { i18n.Set(i18n.English) })

	shell := &components.ChatItem{
		Kind: components.ItemTool, ID: "s1", ToolName: "bash:echo hello",
		ToolArgs:    `{"command":"echo hello","description":"say hello"}`,
		ToolPartial: "hello\n",
	}
	a := &App{
		main: newTranscript("main", "orchestrator"),
		subs: map[string]*agentTranscript{},
	}
	a.main.items = []*components.ChatItem{shell}
	m := newActiveWorkModal(a)
	screen := activeWorkScreen(t, 100, 30)
	bounds := layout.Region{Left: 0, Top: 0, Width: 100, Height: 30}
	m.Draw(screen, bounds, true)
	if len(m.rows) != 1 {
		t.Fatalf("modal rows = %d, want 1", len(m.rows))
	}
	row := m.rows[0]
	m.HandleMouse(row.region.Left+1, row.region.Top, tcell.ButtonPrimary)
	if m.detail == nil {
		t.Fatal("clicking shell row should open shell detail")
	}

	shell.ToolPartial += "streaming second line\n"
	m.Draw(screen, bounds, true)
	text := activeWorkScreenText(screen, 100, 30)
	for _, want := range []string{"streaming output", "$ echo hello", "hello", "streaming second line"} {
		if !strings.Contains(text, want) {
			t.Fatalf("shell detail missing %q:\n%s", want, text)
		}
	}

	m.HandleKey(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	if m.detail != nil {
		t.Fatal("Esc should return from shell detail to the active list")
	}
}

func TestActiveWorkModalTaskClickOpensTranscript(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	t.Cleanup(func() { i18n.Set(i18n.English) })

	task := &components.ChatItem{
		Kind: components.ItemTool, ID: "t1", ToolName: "task:explorer",
		ToolTaskName: "explorer", ToolTaskType: "explorer", ToolTaskStatus: "running",
		ToolTaskAgentID: "sub-1", Activity: "Using bash",
	}
	sub := newTranscript("sub-1", "explorer")
	sub.items = []*components.ChatItem{{Kind: components.ItemUser, Text: "find it"}}
	a := &App{
		main: newTranscript("main", "orchestrator"),
		subs: map[string]*agentTranscript{"sub-1": sub},
		chat: components.NewChat(),
	}
	a.main.items = []*components.ChatItem{task}
	m := newActiveWorkModal(a)
	screen := activeWorkScreen(t, 100, 30)
	bounds := layout.Region{Left: 0, Top: 0, Width: 100, Height: 30}
	m.Draw(screen, bounds, true)
	if len(m.rows) != 1 {
		t.Fatalf("modal rows = %d, want 1", len(m.rows))
	}
	row := m.rows[0]
	m.HandleMouse(row.region.Left+1, row.region.Top, tcell.ButtonPrimary)
	if a.viewID != "sub-1" {
		t.Fatalf("viewID = %q, want subagent transcript sub-1", a.viewID)
	}
	if !a.chat.HasBack() {
		t.Fatal("opened task transcript should enable back navigation")
	}
	if len(a.chat.Items()) != 1 || a.chat.Items()[0].Text != "find it" {
		t.Fatalf("chat items = %+v", a.chat.Items())
	}
}

func TestActiveWorkModalHoverSelectsRow(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	t.Cleanup(func() { i18n.Set(i18n.English) })

	first := &components.ChatItem{
		Kind: components.ItemTool, ID: "s1", ToolName: "bash:echo one",
		ToolArgs: `{"command":"echo one","description":"one"}`,
	}
	second := &components.ChatItem{
		Kind: components.ItemTool, ID: "s2", ToolName: "bash:echo two",
		ToolArgs: `{"command":"echo two","description":"two"}`,
	}
	a := &App{
		main: newTranscript("main", "orchestrator"),
		subs: map[string]*agentTranscript{},
	}
	a.main.items = []*components.ChatItem{first, second}
	m := newActiveWorkModal(a)
	screen := activeWorkScreen(t, 100, 30)
	bounds := layout.Region{Left: 0, Top: 0, Width: 100, Height: 30}
	m.Draw(screen, bounds, true)
	if len(m.rows) != 2 {
		t.Fatalf("modal rows = %d, want 2", len(m.rows))
	}
	if m.selected != 0 {
		t.Fatalf("selected = %d, want 0", m.selected)
	}

	row := m.rows[1]
	if !m.HandleMouse(row.region.Left+1, row.region.Top, tcell.ButtonNone) {
		t.Fatal("hover over row should be handled")
	}
	if m.selected != row.index {
		t.Fatalf("selected = %d, want %d", m.selected, row.index)
	}
	if m.detail != nil {
		t.Fatal("hover must not activate shell detail")
	}

	m.Draw(screen, bounds, true)
	r, _, _, _ := screen.GetContent(m.rows[1].region.Left, m.rows[1].region.Top)
	if r != '>' {
		t.Fatalf("hovered row marker = %q, want '>'", r)
	}
	if m.HandleMouse(m.rows[1].region.Left+1, m.rows[1].region.Top, tcell.ButtonNone) {
		t.Fatal("hover over same row should not request redraw")
	}
	if !m.HandleMouse(m.rows[0].region.Left+1, m.rows[0].region.Top, tcell.ButtonNone) {
		t.Fatal("hover over first row should be handled")
	}
	if m.selected != m.rows[0].index {
		t.Fatalf("selected = %d, want 0", m.selected)
	}
}
