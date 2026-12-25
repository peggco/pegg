package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func TestChatAppendAndSelect(t *testing.T) {
	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "hello"})
	c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "hi"})
	if !c.HasItems() {
		t.Fatal("expected items")
	}
	if len(c.items) != 2 {
		t.Errorf("items = %d, want 2", len(c.items))
	}
	if c.sel() != 1 {
		t.Errorf("selection = %d, want last item", c.sel())
	}
}

func TestChatActivateThinking(t *testing.T) {
	c := NewChat()
	c.SetHistoryMode(ChatHistoryDetailed)
	it := &ChatItem{Kind: ItemThinking, Reasoning: "secret reasoning"}
	c.AppendItem(it)
	c.SetOnActivate(func(item *ChatItem) { item.Expanded = !item.Expanded })
	c.rebuildFlat(80)
	if len(c.flatItems) == 0 {
		t.Fatal("no flat items")
	}
	c.itemCursor = 0
	c.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if !it.Expanded {
		t.Error("Enter should expand the thinking item")
	}
}

func TestChatPrepend(t *testing.T) {
	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "b"})
	old := len(c.items)
	c.PrependItems([]*ChatItem{{Kind: ItemUser, Text: "a"}})
	if len(c.items) != old+1 {
		t.Errorf("items = %d, want %d", len(c.items), old+1)
	}
	if c.items[0].Text != "a" {
		t.Errorf("first item = %q, want a", c.items[0].Text)
	}
}

func TestChatClickSelects(t *testing.T) {
	c := NewChat()
	c.SetHistoryMode(ChatHistoryDetailed)
	var activated *ChatItem
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "first"})
	thinking := &ChatItem{Kind: ItemThinking}
	c.AppendItem(thinking)
	c.SetOnActivate(func(item *ChatItem) { activated = item })
	c.rebuildFlat(80)
	c.HandleClick(5, 4, 0)
	if activated != thinking {
		t.Errorf("click should activate the thinking item, got %v", activated)
	}
}

func TestChatSetItemsResets(t *testing.T) {
	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "x"})
	c.SetItems([]*ChatItem{{Kind: ItemAssistant, Text: "y"}})
	if len(c.items) != 1 || c.items[0].Text != "y" {
		t.Errorf("items after SetItems = %+v", c.items)
	}
}

func TestChatDrawSmoke(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(100, 30)

	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "Please fix the bug in #main"})
	c.AppendItem(&ChatItem{Kind: ItemThinking, Reasoning: "Let me think about this\nstep by step."})
	c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "I'll look at the code first.\n\n```go\npackage main\n```"})
	c.AppendItem(&ChatItem{Kind: ItemTool, ToolName: "edit", ToolArgs: `{"filePath":"a.go","oldString":"x","newString":"y"}`, Diff: ComputeDiff("x", "y"), ToolOutput: "edited"})
	c.AppendItem(&ChatItem{Kind: ItemSubagent, SubagentName: "developer", SubagentStatus: "running"})
	c.AppendItem(&ChatItem{Kind: ItemFinished})

	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	s.Show()
}

func TestChatDrawExpandedSmoke(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(100, 30)

	c := NewChat()
	tool := &ChatItem{Kind: ItemTool, ToolName: "edit", ToolArgs: `{"oldString":"a","newString":"b"}`, Diff: ComputeDiff("a\nb", "a\nc"), ToolOutput: "done"}
	tool.Expanded = true
	c.AppendItem(tool)
	think := &ChatItem{Kind: ItemThinking, Reasoning: "thinking text\nmore"}
	think.Expanded = true
	c.AppendItem(think)
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	s.Show()
}

func chatStreamingFixture(t *testing.T, n int) (*Chat, *ChatItem, tcell.SimulationScreen) {
	t.Helper()
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(100, 30)

	c := NewChat()
	for i := 0; i < n; i++ {
		c.AppendItem(&ChatItem{Kind: ItemUser, Text: "question number " + string(rune('a'+i%26))})
		c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "answer with **markdown** and `code` and a long line that wraps several times across the available width of the terminal viewport."})
		c.AppendItem(&ChatItem{Kind: ItemTool, ToolName: "bash:echo hi", ToolOutput: "ok"})
	}
	live := &ChatItem{Kind: ItemAssistant, Text: "streaming "}
	c.AppendItem(live)
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	return c, live, s
}

func TestChatStreamingCacheStaysCorrect(t *testing.T) {
	c, live, s := chatStreamingFixture(t, 3)
	c.SetHistoryMode(ChatHistoryDetailed)

	for i := 0; i < 10; i++ {
		live.Text += " token"
		c.MarkLastDirty()
		c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	}
	fi := c.flatItems[len(c.flatItems)-1]
	if fi.End-fi.Start == 0 {
		t.Fatal("live item has no flat lines after streaming draws")
	}

	text := ""
	for _, ln := range c.flat[fi.Start:fi.End] {
		for _, cell := range ln {
			text += string(cell.R)
		}
	}
	if !strings.Contains(text, "streaming token token") {
		t.Errorf("live item content missing from flat: %q", text)
	}

	for i := 0; i < 3; i++ {
		if c.cache[i*3] == nil {
			t.Fatalf("user item %d should be cached after first draw", i)
		}
	}

	c.AppendItem(&ChatItem{Kind: ItemTool, ToolName: "bash:go test ./..."})
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	if c.cache[len(c.cache)-1] != nil {
		t.Fatal("running tool must not be cached")
	}

	thinking := &ChatItem{Kind: ItemThinking, Reasoning: "hidden reasoning body"}
	c.AppendItem(thinking)
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	if len(c.flatItems) == 0 || c.flatItems[len(c.flatItems)-1].End-c.flatItems[len(c.flatItems)-1].Start != 1 {
		t.Fatalf("collapsed thinking should be 1 line, got %d", c.flatItems[len(c.flatItems)-1].End-c.flatItems[len(c.flatItems)-1].Start)
	}
	thinking.Expanded = true
	c.InvalidateItemPtr(thinking)
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}, true)
	span := c.flatItems[len(c.flatItems)-1].End - c.flatItems[len(c.flatItems)-1].Start
	if span <= 1 {
		t.Fatalf("expanded thinking should wrap to multiple lines, got %d", span)
	}
}

func TestChatLazyLoadStreamingInterplay(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(100, 30)
	bounds := layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}

	c := NewChat()
	for i := 0; i < 20; i++ {
		c.AppendItem(&ChatItem{Kind: ItemUser, Text: "recent-" + itoa(i)})
		c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "answer " + itoa(i)})
	}
	live := &ChatItem{Kind: ItemAssistant, Text: "live "}
	c.AppendItem(live)
	c.Draw(s, bounds, true)
	before := len(c.flat)

	c.PrependItems([]*ChatItem{
		{Kind: ItemUser, Text: "older-a"},
		{Kind: ItemUser, Text: "older-b"},
	})
	if len(c.cache) != len(c.items) {
		t.Fatalf("cache length %d != items length %d after prepend", len(c.cache), len(c.items))
	}
	c.Draw(s, bounds, true)
	if len(c.flat) <= before {
		t.Fatalf("flat did not grow after prepend: %d -> %d", before, len(c.flat))
	}
	if c.flat[0].Width() == 0 {
		t.Fatal("prepended item missing from flat")
	}
	first := c.flatItems[0]
	if c.flatItems[0].ItemIdx != 0 {
		t.Fatalf("first flatItem points at item %d, want 0", first.ItemIdx)
	}

	for i := 0; i < 5; i++ {
		live.Text += " tok"
		c.MarkLastDirty()
		c.Draw(s, bounds, true)
	}
	if len(c.cache) != len(c.items) {
		t.Fatalf("cache length %d != items length %d after streaming", len(c.cache), len(c.items))
	}
	fi := c.flatItems[len(c.flatItems)-1]
	text := ""
	for _, ln := range c.flat[fi.Start:fi.End] {
		for _, cell := range ln {
			text += string(cell.R)
		}
	}
	if !strings.Contains(text, "live tok tok") {
		t.Errorf("streamed content missing after lazy load: %q", text)
	}
	oldIdx := 2
	if c.flatItems[oldIdx].ItemIdx != 2 {
		t.Fatalf("flatItem %d points at item %d, want 2", oldIdx, c.flatItems[oldIdx].ItemIdx)
	}
	oldText := ""
	for _, ln := range c.flat[c.flatItems[oldIdx].Start:c.flatItems[oldIdx].End] {
		for _, cell := range ln {
			oldText += string(cell.R)
		}
	}
	if !strings.Contains(oldText, "recent-0") {
		t.Errorf("cached item content changed after lazy load: %q", oldText)
	}
}

func TestChatViewSwitchNoResidue(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(100, 30)
	bounds := layout.Region{Left: 1, Top: 1, Width: 98, Height: 22}

	main := []*ChatItem{
		{Kind: ItemUser, Text: "Fix the parser bug"},
		{Kind: ItemThinking, Reasoning: "looking at the code"},
		{Kind: ItemTool, ToolName: "todowrite:3 items", ToolOutput: "[ ] fix parser\n[ ] add tests\n[ ] commit"},
		{Kind: ItemSubagent, AgentID: "sub-1", SubagentName: "developer", SubagentStatus: "finished", SubagentTask: "Refactor the parser", SubagentOutput: "Done.\n```\n}\n```"},
		{Kind: ItemAssistant, Text: "Refactored."},
		{Kind: ItemFinished, ID: "main"},
	}
	sub := []*ChatItem{
		{Kind: ItemUser, Text: "Refactor the parser"},
		{Kind: ItemThinking, Reasoning: "analyzing"},
		{Kind: ItemTool, ToolName: "read:parser.go", ToolOutput: "package parser\nfunc parse() {\n}"},
		{Kind: ItemTool, ToolName: "edit:parser.go", ToolOutput: "done"},
		{Kind: ItemAssistant, Text: "Here is the refactor:\n\n```go\nfunc (p *Parser) Run() {\n\tresult, err := p.parse()\n}\n```"},
		{Kind: ItemFinished, ID: "sub-1"},
	}

	c := NewChat()
	c.SetItems(main)
	c.Draw(s, bounds, true)
	before := screenContent(s, 100, 30)

	c.SetItems(sub)
	c.SetBack(true)
	c.Draw(s, bounds, true)

	c.SetItems(main)
	c.SetBack(false)
	c.Draw(s, bounds, true)
	after := screenContent(s, 100, 30)

	if before != after {
		t.Fatalf("residue left on screen after subagent view switch:\n-- before --\n%s\n-- after --\n%s", before, after)
	}
}

func TestChatBackHeaderAccountsForHeaderRow(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(100, 30)
	bounds := layout.Region{Left: 0, Top: 0, Width: 100, Height: 28}

	c := NewChat()
	for i := 0; i < 15; i++ {
		c.AppendItem(&ChatItem{Kind: ItemUser, Text: "question " + itoa(i)})
		c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "answer " + itoa(i)})
	}

	c.Draw(s, bounds, true)
	total := len(c.flat)
	if c.scroll != total-bounds.Height {
		t.Fatalf("scroll without back header = %d, want %d", c.scroll, total-bounds.Height)
	}
	if c.lastVisible != bounds.Height {
		t.Fatalf("lastVisible without header = %d, want %d", c.lastVisible, bounds.Height)
	}

	c.SetBack(true)
	c.Draw(s, bounds, true)
	want := total - (bounds.Height - 1)
	if c.scroll != want {
		t.Fatalf("scroll with back header = %d, want %d (header row must not shrink the viewport)", c.scroll, want)
	}
	if c.lastVisible != bounds.Height-1 {
		t.Fatalf("lastVisible with header = %d, want %d", c.lastVisible, bounds.Height-1)
	}
}

func screenContent(s tcell.Screen, w, h int) string {
	var b strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mainc, _, _, _ := s.GetContent(x, y)
			b.WriteRune(mainc)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestChatLinesNeverExceedWidth(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	width := 96
	items := []*ChatItem{
		{Kind: ItemUser, Text: "hello"},
		{Kind: ItemUser, Text: "hello", Attachments: []llm.Attachment{{Type: llm.AttachmentTypeFile, FileName: strings.Repeat("verylongfilename", 6)}}},
		{Kind: ItemAssistant, Text: "```go\n" + strings.Repeat("x := someVeryLongFunctionName(argumentOne, argumentTwo) // comment\n", 3) + "```"},
		{Kind: ItemTool, ToolName: "edit:" + strings.Repeat("a/", 80) + "file.go", ToolArgs: `{"oldString":"a","newString":"b"}`, Diff: ComputeDiff("a", "b"), ToolOutput: "ok"},
		{Kind: ItemTool, ToolName: "write:" + strings.Repeat("a/", 80) + "file.go", WriteContent: "package main\nfunc main() {}\n", ToolOutput: "ok"},
		{Kind: ItemTool, ToolName: "bash:" + strings.Repeat("echo hi && ", 30), ToolOutput: strings.Repeat("output line\n", 3)},
		{Kind: ItemTool, ToolName: "todowrite:3 items", ToolOutput: "[ ] task one\n[~] task two\n[x] task three"},
		{Kind: ItemTool, ToolName: "read:" + strings.Repeat("a/", 80) + "file.go", ToolOutput: strings.Repeat("line of output\n", 3)},
		{Kind: ItemSubagent, AgentID: "s1", SubagentName: strings.Repeat("verylongsubagentname", 6), SubagentStatus: "finished", SubagentTask: strings.Repeat("do the thing ", 20), SubagentOutput: strings.Repeat("output\n", 5)},
		{Kind: ItemThinking, Reasoning: strings.Repeat("reasoning words ", 30), Expanded: true},
	}
	c := NewChat()
	for _, it := range items {
		c.AppendItem(it)
	}
	c.rebuildFlat(width)
	for i, ln := range c.flat {
		if ln == nil {
			continue
		}
		if ln.Width() > width {
			t.Errorf("flat line %d width=%d > %d: %q", i, ln.Width(), width, lineText(ln))
		}
	}
}

func lineText(l Line) string {
	var b strings.Builder
	for _, c := range l {
		b.WriteRune(c.R)
	}
	return b.String()
}

func TestChatErrorWrapsLongMessage(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	c := NewChat()
	it := &ChatItem{Kind: ItemError, Text: strings.Repeat("boom ", 10)}
	lines := c.itemLines(it, 20)
	if len(lines) < 2 {
		t.Fatalf("expected the error to wrap, got %d line(s)", len(lines))
	}
	for _, l := range lines {
		if l.Width() > 20 {
			t.Fatalf("error line %q exceeds width 20", lineText(l))
		}
	}
	joined := ""
	for _, l := range lines {
		joined += lineText(l)
	}
	if strings.Count(joined, "boom") != 10 {
		t.Fatalf("error text lost while wrapping: %q", joined)
	}
}

func BenchmarkChatStreamingDraw(b *testing.B) {
	styles.RegisterDefaults()
	styles.Set("dark")
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		b.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(120, 40)

	bounds := layout.Region{Left: 0, Top: 0, Width: 120, Height: 40}
	run := func(b *testing.B, items int) {
		c := NewChat()
		for i := 0; i < items; i++ {
			c.AppendItem(&ChatItem{Kind: ItemUser, Text: "question " + strings.Repeat("x", 40)})
			c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "answer with **markdown** and `code` and a long line that wraps several times across the available width of the terminal viewport."})
			c.AppendItem(&ChatItem{Kind: ItemTool, ToolName: "bash:echo hi", ToolOutput: "ok"})
		}
		c.Draw(s, bounds, true)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			c.items[len(c.items)-1].Text += " tok"
			c.MarkLastDirty()
			c.Draw(s, bounds, true)
		}
	}
	b.Run("conversation=10items", func(b *testing.B) { run(b, 10) })
	b.Run("conversation=200items", func(b *testing.B) { run(b, 200) })
	b.Run("conversation=1000items", func(b *testing.B) { run(b, 1000) })
}

func TestCompletedToolWithEmptyOutputIsNotLive(t *testing.T) {
	c := NewChat()
	done := &ChatItem{Kind: ItemTool, ToolName: "edit", ToolDone: true}
	c.AppendItem(done)
	if c.isLiveItem(done) {
		t.Fatal("completed tool with empty output should not be live")
	}

	pending := &ChatItem{Kind: ItemTool, ToolName: "edit"}
	c.AppendItem(pending)
	if !c.isLiveItem(pending) {
		t.Fatal("pending tool should be live")
	}
}

func TestUserCardRendersNewlines(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "alpha\nbeta"})
	c.rebuildFlat(40)

	la, _, _ := findText(c.flat, "alpha")
	lb, _, _ := findText(c.flat, "beta")
	if la < 0 || lb < 0 {
		t.Fatalf("missing text in flat output: alpha=%d beta=%d", la, lb)
	}
	if la == lb {
		t.Fatalf("alpha and beta rendered on the same line %d", la)
	}
}

func TestSubagentCardsFullWidthAfterHistory(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	c := NewChat()
	c.SetItems([]*ChatItem{
		{Kind: ItemUser, Text: "hello"},
		{Kind: ItemAssistant, Text: "hi"},
	})
	c.rebuildFlat(80)

	c.AppendItem(&ChatItem{Kind: ItemSubagent, ID: "a1", AgentID: "a1", SubagentName: "explorer", SubagentStatus: "running", SubagentTask: "do a"})
	c.AppendItem(&ChatItem{Kind: ItemSubagent, ID: "a2", AgentID: "a2", SubagentName: "developer", SubagentStatus: "running", SubagentTask: "do b"})
	c.rebuildFlat(80)

	for _, it := range c.items {
		if it.Kind != ItemSubagent {
			continue
		}
		lines := c.itemLines(it, 80)
		if len(lines) == 0 {
			t.Fatalf("subagent %s rendered no lines", it.AgentID)
		}
		for i, ln := range lines {
			if ln.Width() > 80 {
				t.Fatalf("subagent %s line %d width = %d, want <= 80", it.AgentID, i, ln.Width())
			}
		}
		if lines[0][0].R != '╭' {
			t.Fatalf("subagent %s first line starts with %q, want ╭", it.AgentID, lines[0][0].R)
		}
	}
}

func TestParseTodoItemsPreservesOrderAndFields(t *testing.T) {
	output := "" +
		"[x] [todo-3] third (priority: high)\n" +
		"   third description\n" +
		"[~] [todo-1] first (priority: medium)\n" +
		"   first description\n" +
		"   depends on: todo-3, todo-2\n" +
		"[ ] [todo-2] second (priority: low)\n"

	items := parseTodoItems(output)
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	wantTitles := []string{"third", "first", "second"}
	wantStatus := []string{"completed", "in_progress", "pending"}
	for i := range items {
		if items[i].title != wantTitles[i] {
			t.Errorf("item %d title = %q, want %q", i, items[i].title, wantTitles[i])
		}
		if items[i].status != wantStatus[i] {
			t.Errorf("item %d status = %q, want %q", i, items[i].status, wantStatus[i])
		}
	}
	if items[0].desc != "third description" {
		t.Errorf("item 0 desc = %q, want %q", items[0].desc, "third description")
	}
	if items[1].deps != "todo-3, todo-2" {
		t.Errorf("item 1 deps = %q, want %q", items[1].deps, "todo-3, todo-2")
	}
}

func TestWebsearchToolRendering(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	th := styles.Current()
	query := "golang testing best practices"

	styleAt := func(l Line, text string, needle string) tcell.Style {
		t.Helper()
		idx := strings.Index(text, needle)
		if idx < 0 {
			t.Fatalf("rendered line %q is missing %q", text, needle)
		}
		return l[idx].S
	}

	t.Run("completed matches webfetch treatment", func(t *testing.T) {
		c := NewChat()
		it := &ChatItem{
			Kind:     ItemTool,
			ToolName: "websearch:" + query,
			Activity: "Searching " + query,
			ToolDone: true,
			Duration: 1500 * time.Millisecond,
		}
		lines := c.toolLines(it, 100)
		if len(lines) != 1 {
			t.Fatalf("lines = %d, want 1", len(lines))
		}
		text := lineText(lines[0])
		for _, want := range []string{"Websearch:", query, "✔"} {
			if !strings.Contains(text, want) {
				t.Errorf("line %q is missing %q", text, want)
			}
		}
		if fg, _, _ := styleAt(lines[0], text, "Websearch").Decompose(); fg != th.Success {
			t.Errorf("Websearch prefix color = %v, want success green %v", fg, th.Success)
		}
		if fg, _, _ := styleAt(lines[0], text, query).Decompose(); fg != th.Foreground {
			t.Errorf("query color = %v, want foreground %v", fg, th.Foreground)
		}
	})

	t.Run("running shows the query", func(t *testing.T) {
		c := NewChat()
		it := &ChatItem{
			Kind:     ItemTool,
			ToolName: "websearch:" + query,
			Activity: "Searching " + query,
		}
		lines := c.toolLines(it, 100)
		if len(lines) != 1 {
			t.Fatalf("lines = %d, want 1", len(lines))
		}
		text := lineText(lines[0])
		if !strings.Contains(text, "Searching "+query) {
			t.Errorf("running line %q is missing the search activity", text)
		}
	})

	t.Run("error keeps the query and red prefix", func(t *testing.T) {
		c := NewChat()
		it := &ChatItem{
			Kind:     ItemTool,
			ToolName: "websearch:" + query,
			ToolDone: true,
			ToolErr:  "search failed",
			Duration: time.Second,
			Expanded: true,
		}
		lines := c.toolLines(it, 100)
		if len(lines) == 0 {
			t.Fatal("no lines rendered")
		}
		text := lineText(lines[0])
		for _, want := range []string{"Websearch:", query, "✖"} {
			if !strings.Contains(text, want) {
				t.Errorf("error line %q is missing %q", text, want)
			}
		}
		if fg, _, _ := styleAt(lines[0], text, "Websearch").Decompose(); fg != th.Error {
			t.Errorf("Websearch prefix color = %v, want error red %v", fg, th.Error)
		}
	})

	t.Run("query stays visible when expanded", func(t *testing.T) {
		c := NewChat()
		it := &ChatItem{
			Kind:     ItemTool,
			ToolName: "websearch:" + query,
			ToolDone: true,
			Expanded: true,
			Duration: time.Second,
		}
		lines := c.toolLines(it, 100)
		if len(lines) != 1 {
			t.Fatalf("lines = %d, want 1", len(lines))
		}
		if text := lineText(lines[0]); !strings.Contains(text, query) {
			t.Errorf("expanded line %q is missing the query", text)
		}
	})
}

func drawTableChat(t *testing.T, innerW int, table string) (*Chat, tcell.SimulationScreen, int, int) {
	t.Helper()
	styles.RegisterDefaults()
	styles.Set("dark")

	w, h := innerW+2, 12
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(w, h)

	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: table})
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: w, Height: h}, false)
	return c, s, w, h
}

func TestChatWideTableScrollsHorizontally(t *testing.T) {
	table := "| Alpha | Beta | Gamma | Delta | Epsilon |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |"
	c, s, w, h := drawTableChat(t, 20, table)

	off, maxOff, ok := c.TableScrollState()
	if !ok {
		t.Fatal("wide table not detected")
	}
	if off != 0 {
		t.Fatalf("initial offset = %d, want 0", off)
	}
	if maxOff <= 0 {
		t.Fatalf("max offset = %d, want > 0", maxOff)
	}
	content := screenContent(s, w, h)
	if !strings.Contains(content, "Alpha") {
		t.Fatalf("first column not visible at offset 0:\n%s", content)
	}

	ev := tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift)
	for i := 0; i < 50; i++ {
		c.HandleKey(ev)
	}
	off, maxOff, ok = c.TableScrollState()
	if !ok || off != maxOff {
		t.Fatalf("offset after scrolling = %d, want max %d", off, maxOff)
	}

	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: w, Height: h}, false)
	content = screenContent(s, w, h)
	if !strings.Contains(content, "Epsilon") {
		t.Fatalf("last column not visible at max offset:\n%s", content)
	}
	if strings.Contains(content, "Alpha") {
		t.Fatalf("first column should be clipped at max offset:\n%s", content)
	}
	if !strings.Contains(content, "Shift") {
		t.Fatalf("table scroll hint missing:\n%s", content)
	}
	if !c.TableHintVisible() {
		t.Fatal("table hint flag should be set")
	}
}

func TestChatWideUnicodeTableReachesLastColumn(t *testing.T) {
	table := "| 名前 | 値 |\n| --- | --- |\n| 東京 | 🚀 |"
	c, s, w, h := drawTableChat(t, 10, table)

	for i := 0; i < 50; i++ {
		c.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift))
	}
	if _, maxOff, ok := c.TableScrollState(); !ok || maxOff <= 0 {
		t.Fatalf("unicode table not scrollable: ok=%v max=%d", ok, maxOff)
	}
	c.Draw(s, layout.Region{Left: 0, Top: 0, Width: w, Height: h}, false)
	content := screenContent(s, w, h)
	if !strings.Contains(content, "🚀") {
		t.Fatalf("last unicode column not visible:\n%s", content)
	}
}

func TestChatShiftLeftScrollsTableBack(t *testing.T) {
	table := "| Alpha | Beta | Gamma | Delta | Epsilon |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |"
	c, _, _, _ := drawTableChat(t, 20, table)

	for i := 0; i < 50; i++ {
		c.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift))
	}
	if off, _, _ := c.TableScrollState(); off == 0 {
		t.Fatal("table did not scroll right")
	}
	if !c.HandleKey(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModShift)) {
		t.Fatal("Shift+Left not consumed")
	}
	if off, _, _ := c.TableScrollState(); off == 0 {
		t.Fatal("Shift+Left did not scroll table back")
	}
	for i := 0; i < 50; i++ {
		c.HandleKey(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModShift))
	}
	if off, _, _ := c.TableScrollState(); off != 0 {
		t.Fatalf("offset after scrolling back = %d, want 0", off)
	}
}

func TestChatWheelScrollsWideTable(t *testing.T) {
	table := "| Alpha | Beta | Gamma | Delta | Epsilon |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |"
	c, _, _, _ := drawTableChat(t, 20, table)

	if !c.HandleMouse(0, 0, 0, 0, tcell.WheelRight) {
		t.Fatal("WheelRight not consumed")
	}
	if off, _, _ := c.TableScrollState(); off == 0 {
		t.Fatal("WheelRight did not scroll the table")
	}
	if !c.HandleMouse(0, 0, 0, 0, tcell.WheelLeft) {
		t.Fatal("WheelLeft not consumed")
	}
	for i := 0; i < 50; i++ {
		c.HandleMouse(0, 0, 0, 0, tcell.WheelLeft)
	}
	if off, _, _ := c.TableScrollState(); off != 0 {
		t.Fatalf("offset after WheelLeft = %d, want 0", off)
	}
}

func TestChatWheelOverTableScrollsThenFallsThrough(t *testing.T) {
	table := "| Alpha | Beta | Gamma | Delta | Epsilon |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |"
	c, _, _, _ := drawTableChat(t, 20, table)

	if !c.HandleWheel(0, 0, 0, 0, 1) {
		t.Fatal("wheel down over a table should scroll it right")
	}
	if off, _, _ := c.TableScrollState(); off == 0 {
		t.Fatal("wheel down did not scroll the table")
	}

	for c.HandleWheel(0, 0, 0, 0, 1) {
	}
	off, maxOff, ok := c.TableScrollState()
	if !ok || off != maxOff {
		t.Fatalf("offset at right edge = %d, want max %d", off, maxOff)
	}
	if c.HandleWheel(0, 0, 0, 0, 1) {
		t.Fatal("wheel down at the right edge should fall through to vertical scrolling")
	}

	if !c.HandleWheel(0, 0, 0, 0, -1) {
		t.Fatal("wheel up over a scrolled table should scroll it left")
	}
	for c.HandleWheel(0, 0, 0, 0, -1) {
	}
	if off, _, _ := c.TableScrollState(); off != 0 {
		t.Fatalf("offset at left edge = %d, want 0", off)
	}
	if c.HandleWheel(0, 0, 0, 0, -1) {
		t.Fatal("wheel up at the left edge should fall through to vertical scrolling")
	}
}

func TestChatWheelOverProseDoesNotScrollTable(t *testing.T) {
	table := "| Alpha | Beta | Gamma | Delta | Epsilon |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |"
	c, _, _, _ := drawTableChat(t, 20, table)

	if c.HandleWheel(0, 4, 0, 0, 1) {
		t.Fatal("wheel over a non-table line should not scroll the table")
	}
	if off, _, _ := c.TableScrollState(); off != 0 {
		t.Fatalf("table offset = %d, want 0", off)
	}
}

func TestChatTableHintArrowsClickable(t *testing.T) {
	table := "| Alpha | Beta | Gamma | Delta | Epsilon |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |"
	c, s, w, h := drawTableChat(t, 20, table)
	bounds := layout.Region{Left: 0, Top: 0, Width: w, Height: h}

	if !c.tableRightOn {
		t.Fatal("right table hint arrow should be visible at offset 0")
	}
	if !c.HandleClick(c.tableRightX0, c.tableRightY, 0) {
		t.Fatal("right table hint arrow click not consumed")
	}
	if off, _, _ := c.TableScrollState(); off == 0 {
		t.Fatal("right arrow click did not scroll the table")
	}

	c.Draw(s, bounds, false)
	if !c.tableLeftOn {
		t.Fatal("left table hint arrow should be visible after scrolling")
	}
	if !c.HandleClick(c.tableLeftX0, c.tableLeftY, 0) {
		t.Fatal("left table hint arrow click not consumed")
	}
	if off, _, _ := c.TableScrollState(); off != 0 {
		t.Fatalf("offset after left arrow click = %d, want 0", off)
	}
}
