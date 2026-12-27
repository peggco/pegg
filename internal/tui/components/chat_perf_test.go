package components

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func TestIsActiveThinkingTrailingRunSemantics(t *testing.T) {
	c := NewChat()
	orphan := &ChatItem{Kind: ItemThinking}
	if c.isActiveThinking(orphan) {
		t.Fatal("thinking item with no transcript should not be active")
	}

	a := &ChatItem{Kind: ItemThinking, Reasoning: "a"}
	b := &ChatItem{Kind: ItemThinking, Reasoning: "b"}
	tool := &ChatItem{Kind: ItemTool, ToolName: "bash:echo hi", ToolDone: true, ToolOutput: "ok"}
	c.SetItems([]*ChatItem{a, b, tool})
	if c.isActiveThinking(a) || c.isActiveThinking(b) {
		t.Fatal("thinking items before a non-thinking item must not be active")
	}
	if c.isActiveThinking(tool) {
		t.Fatal("non-thinking items are never active thinking items")
	}
	if c.isActiveThinking(orphan) {
		t.Fatal("item outside transcript must not be active")
	}

	x := &ChatItem{Kind: ItemThinking, Reasoning: "x"}
	c.AppendItem(x)
	if c.isActiveThinking(a) || c.isActiveThinking(b) || !c.isActiveThinking(x) {
		t.Fatal("only the trailing thinking item should be active")
	}

	y := &ChatItem{Kind: ItemThinking, Reasoning: "y"}
	c.AppendItem(y)
	if !c.isActiveThinking(x) || !c.isActiveThinking(y) || c.isActiveThinking(a) {
		t.Fatal("all items in the trailing thinking run should be active")
	}

	c.AppendItem(&ChatItem{Kind: ItemTool, ToolName: "read:f.go", ToolDone: true, ToolOutput: "x"})
	if c.isActiveThinking(x) || c.isActiveThinking(y) {
		t.Fatal("appending a non-thinking item must end the active trailing run")
	}

	c.SetItems([]*ChatItem{
		{Kind: ItemThinking, Reasoning: "p"},
		{Kind: ItemThinking, Reasoning: "q"},
	})
	if !c.isActiveThinking(c.items[0]) || !c.isActiveThinking(c.items[1]) {
		t.Fatal("all-thinking transcript should make every item active")
	}
}

func TestHasLiveItemsCacheUpdates(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")

	c := NewChat()
	if c.hasLiveItems() {
		t.Fatal("empty chat should not have live items")
	}

	tool := &ChatItem{Kind: ItemTool, ToolName: "bash:work"}
	c.AppendItem(tool)
	if !c.hasLiveItems() {
		t.Fatal("pending tool should be live")
	}
	if !c.hasLiveValid || !c.hasLiveCache {
		t.Fatal("hasLiveItems result should be cached")
	}

	tool.ToolDone = true
	tool.ToolOutput = "ok"
	c.InvalidateItemPtr(tool)
	if c.hasLiveItems() {
		t.Fatal("finished tool should invalidate the cached live state")
	}

	tool.ToolDone = false
	tool.ToolOutput = ""
	c.rebuildFlat(80)
	if !c.hasLiveItems() {
		t.Fatal("rebuild should refresh the live cache from item state")
	}
	if !c.hasLiveValid || !c.hasLiveCache {
		t.Fatal("rebuild should leave a valid live cache")
	}

	tool.ToolDone = true
	tool.ToolOutput = "ok"
	c.MarkLastDirty()
	if c.hasLiveItems() {
		t.Fatal("MarkLastDirty should invalidate the cached live state")
	}

	think := &ChatItem{Kind: ItemThinking, Reasoning: "hmm"}
	c.AppendItem(think)
	if !c.hasLiveItems() {
		t.Fatal("trailing thinking should be live")
	}
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "question"})
	if c.hasLiveItems() {
		t.Fatal("thinking followed by a user item should not be live")
	}

	c.AppendItem(&ChatItem{Kind: ItemSubagent, SubagentName: "dev"})
	if !c.hasLiveItems() {
		t.Fatal("running subagent should be live")
	}
	c.Clear()
	if c.hasLiveItems() {
		t.Fatal("Clear should reset live state")
	}

	c.SetItems([]*ChatItem{{Kind: ItemUser, Text: "u"}})
	if c.hasLiveItems() {
		t.Fatal("user-only transcript should not be live")
	}
	c.PrependItems([]*ChatItem{{Kind: ItemSubagent, SubagentName: "sub"}})
	if !c.hasLiveItems() {
		t.Fatal("PrependItems should invalidate live state")
	}
	c.SetItems([]*ChatItem{{Kind: ItemUser, Text: "done"}})
	if c.hasLiveItems() {
		t.Fatal("SetItems should invalidate live state")
	}

	c.AppendItem(&ChatItem{Kind: ItemTool, ToolName: "bash:x"})
	if !c.hasLiveItems() {
		t.Fatal("pending tool should be live before Invalidate")
	}
	c.items[1].ToolDone = true
	c.items[1].ToolOutput = "done"
	c.Invalidate()
	if c.hasLiveItems() {
		t.Fatal("Invalidate should recompute live state from item fields")
	}
}

func TestInvalidateItemPtrIndexAndDuplicates(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")

	c := NewChat()
	c.SetHistoryMode(ChatHistoryDetailed)
	a := &ChatItem{Kind: ItemTool, ToolName: "bash:x", ToolDone: true, ToolOutput: "ok"}
	b := &ChatItem{Kind: ItemAssistant, Text: "hello"}
	c.SetItems([]*ChatItem{a, b, a})
	if idx, ok := c.itemIndex[a]; !ok || idx != -1 {
		t.Fatalf("duplicate pointer index = (%d, %v), want (-1, true)", idx, ok)
	}
	c.rebuildFlat(80)
	if c.cache[0] == nil || c.cache[1] == nil || c.cache[2] == nil {
		t.Fatal("non-live items should be cached after rebuild")
	}

	c.InvalidateItemPtr(b)
	if c.cache[1] != nil {
		t.Fatal("mapped pointer should be invalidated")
	}
	if c.cache[0] == nil || c.cache[2] == nil {
		t.Fatal("invalidating b must not touch other items")
	}

	c.rebuildFlat(80)
	if c.cache[0] == nil || c.cache[2] == nil {
		t.Fatal("items should be cached again before duplicate invalidation")
	}
	a.ToolOutput = "changed"
	c.InvalidateItemPtr(a)
	if c.cache[0] != nil || c.cache[2] != nil {
		t.Fatal("duplicate pointer invalidation should clear every occurrence")
	}
	if c.cache[1] == nil {
		t.Fatal("duplicate pointer invalidation must not clear unrelated items")
	}

	c.InvalidateItemPtr(&ChatItem{Kind: ItemAssistant})
	if c.cache[1] == nil {
		t.Fatal("missing pointer should be a no-op")
	}

	c.SetItems([]*ChatItem{a, b})
	c.rebuildFlat(80)
	c.itemIndex[b] = 0
	c.InvalidateItemPtr(b)
	if c.cache[1] != nil {
		t.Fatal("stale map entry should fall back to linear scan")
	}
	if c.cache[0] == nil {
		t.Fatal("stale map entry must not invalidate the wrong item")
	}
}

func compactPerfFixture(nonLiveGroups int) (*Chat, *ChatItem, *ChatItem) {
	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	var firstTool *ChatItem
	for i := 0; i < nonLiveGroups; i++ {
		c.AppendItem(&ChatItem{Kind: ItemUser, Text: fmt.Sprintf("question %d", i)})
		tool := &ChatItem{
			Kind:       ItemTool,
			ID:         fmt.Sprintf("bash-%d", i),
			ToolName:   "bash:echo hi",
			ToolOutput: fmt.Sprintf("out-%d", i),
			ToolDone:   true,
			Duration:   time.Second,
		}
		if i == 0 {
			firstTool = tool
		}
		c.AppendItem(tool)
		c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: fmt.Sprintf("answer %d", i)})
	}
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "live question"})
	live := &ChatItem{
		Kind:     ItemTool,
		ID:       "live-shell",
		ToolName: "bash:sleep 100",
		Activity: "Running sleep",
	}
	c.AppendItem(live)
	return c, live, firstTool
}

func TestCompactGroupCacheReusesNonLiveGroups(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)

	const groups = 40
	const frames = 5
	c, live, firstTool := compactPerfFixture(groups)
	c.rebuildFlat(80)

	if c.compactGroupRenders != groups+1 {
		t.Fatalf("initial group renders = %d, want %d", c.compactGroupRenders, groups+1)
	}
	text := flattenLines(c.flat)
	if got := strings.Count(text, "Ran 1 command"); got != groups+1 {
		t.Fatalf("rendered activity summaries = %d, want %d", got, groups+1)
	}
	if !strings.Contains(text, "question 0") || !strings.Contains(text, "answer 39") {
		t.Fatal("initial transcript output missing items")
	}

	baseGroups := c.compactGroupRenders
	baseRows := c.compactRowRenders
	for i := 0; i < frames; i++ {
		c.now += 16 * time.Millisecond
		c.rebuildFlat(80)
	}
	if got := c.compactGroupRenders - baseGroups; got != frames {
		t.Fatalf("animation frames rendered %d groups, want %d (only live group)", got, frames)
	}
	if c.compactRowRenders != baseRows {
		t.Fatalf("animation frames rendered %d rows, want 0", c.compactRowRenders-baseRows)
	}
	text = flattenLines(c.flat)
	if got := strings.Count(text, "Ran 1 command"); got != groups+1 {
		t.Fatalf("cached output summaries = %d, want %d", got, groups+1)
	}

	header := c.flatItems[1]
	if header.action != flatActionGroup {
		t.Fatalf("expected activity header at flatItems[1], got %+v", header)
	}
	groupKey := header.groupKey
	c.HandleClick(2, header.Start, 0)
	c.rebuildFlat(80)
	if c.compactRowRenders != baseRows+1 {
		t.Fatalf("opening group rendered %d rows, want 1", c.compactRowRenders-baseRows)
	}
	openText := flattenLines(c.flat)
	if !strings.Contains(openText, "Bash: echo hi") {
		t.Fatal("opened group should show its activity row")
	}

	baseGroups = c.compactGroupRenders
	baseRows = c.compactRowRenders
	baseDetails := c.compactDetailRenders
	for i := 0; i < frames; i++ {
		c.now += 16 * time.Millisecond
		c.rebuildFlat(80)
	}
	if got := c.compactGroupRenders - baseGroups; got != frames {
		t.Fatalf("open cached group animation rendered %d groups, want %d", got, frames)
	}
	if c.compactRowRenders != baseRows || c.compactDetailRenders != baseDetails {
		t.Fatal("open cached group should reuse rows and details on animation frames")
	}

	var row flatItem
	for _, fi := range c.flatItems {
		if fi.action == flatActionGroupRow && fi.item == c.items[1] {
			row = fi
			break
		}
	}
	if row.item == nil {
		t.Fatal("opened group row missing")
	}
	c.toggleRow(c.items[1])
	c.rebuildFlat(80)
	if c.compactDetailRenders != baseDetails+1 {
		t.Fatalf("opening row rendered %d details, want 1", c.compactDetailRenders-baseDetails)
	}
	if !strings.Contains(flattenLines(c.flat), "out-0") {
		t.Fatal("expanded row should show tool output")
	}

	baseGroups = c.compactGroupRenders
	baseRows = c.compactRowRenders
	baseDetails = c.compactDetailRenders
	for i := 0; i < frames; i++ {
		c.now += 16 * time.Millisecond
		c.rebuildFlat(80)
	}
	if got := c.compactGroupRenders - baseGroups; got != frames {
		t.Fatalf("expanded cached group animation rendered %d groups, want %d", got, frames)
	}
	if c.compactRowRenders != baseRows || c.compactDetailRenders != baseDetails {
		t.Fatal("expanded cached group should reuse rows and details on animation frames")
	}

	c.items[1].ToolOutput = "updated-0"
	c.InvalidateItemPtr(c.items[1])
	c.rebuildFlat(80)
	if !strings.Contains(flattenLines(c.flat), "updated-0") {
		t.Fatal("invalidated group should re-render with updated output")
	}

	header = flatItem{}
	for _, fi := range c.flatItems {
		if fi.action == flatActionGroup && fi.groupKey == groupKey {
			header = fi
			break
		}
	}
	if header.item == nil {
		t.Fatal("activity header missing before close")
	}
	c.HandleClick(2, header.Start, 0)
	c.rebuildFlat(80)
	closedText := flattenLines(c.flat)
	if strings.Contains(closedText, "Bash: echo hi") {
		t.Fatal("closing group should hide rows")
	}

	firstTool.ToolDone = false
	firstTool.ToolOutput = ""
	c.InvalidateItemPtr(firstTool)
	c.rebuildFlat(80)
	baseGroups = c.compactGroupRenders
	baseRows = c.compactRowRenders
	for i := 0; i < frames; i++ {
		c.now += 16 * time.Millisecond
		c.rebuildFlat(80)
	}
	if got := c.compactGroupRenders - baseGroups; got != 2*frames {
		t.Fatalf("two live groups rendered %d groups, want %d", got, 2*frames)
	}
	if c.compactRowRenders != baseRows {
		t.Fatal("closed live groups should not render rows")
	}

	firstTool.ToolDone = true
	firstTool.ToolOutput = "done-again"
	c.InvalidateItemPtr(firstTool)
	c.rebuildFlat(80)
	baseGroups = c.compactGroupRenders
	for i := 0; i < frames; i++ {
		c.now += 16 * time.Millisecond
		c.rebuildFlat(80)
	}
	if got := c.compactGroupRenders - baseGroups; got != frames {
		t.Fatalf("finished group should be cached again: %d renders, want %d", got, frames)
	}
	_ = live
}

func TestCompactGroupCacheInvalidatesOnResize(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)

	c, _, _ := compactPerfFixture(10)
	c.rebuildFlat(80)
	baseGroups := c.compactGroupRenders
	baseRows := c.compactRowRenders

	c.rebuildFlat(60)
	if c.compactCacheWidth != 60 {
		t.Fatalf("compact cache width = %d, want 60", c.compactCacheWidth)
	}
	if c.compactGroupRenders-baseGroups < 11 {
		t.Fatalf("resize re-rendered %d groups, want at least 11", c.compactGroupRenders-baseGroups)
	}
	if c.compactRowRenders != baseRows {
		t.Fatal("closed groups should not render rows after resize")
	}
	for i, ln := range c.flat {
		if ln != nil && ln.Width() > 60 {
			t.Fatalf("flat line %d width %d exceeds 60", i, ln.Width())
		}
	}

	baseGroups = c.compactGroupRenders
	for i := 0; i < 3; i++ {
		c.now += 16 * time.Millisecond
		c.rebuildFlat(60)
	}
	if got := c.compactGroupRenders - baseGroups; got != 3 {
		t.Fatalf("post-resize animation rendered %d groups, want 3", got)
	}
}

func TestCompactGroupCacheRebuildsButtonsAfterOffsetShift(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)

	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	assistant := &ChatItem{Kind: ItemAssistant, Text: "short"}
	send := &ChatItem{
		Kind:       ItemTool,
		ID:         "sf",
		ToolName:   "sendfile:1 file",
		ToolDone:   true,
		ToolOutput: "done",
		Attachments: []llm.Attachment{{
			Type:     llm.AttachmentTypeFile,
			FileName: "report.pdf",
			Path:     "/tmp/report.pdf",
			Size:     1536,
		}},
	}
	other := &ChatItem{Kind: ItemTool, ID: "bash", ToolName: "bash:echo hi", ToolDone: true, ToolOutput: "ok"}
	c.AppendItem(assistant)
	c.AppendItem(send)
	c.AppendItem(other)
	c.rebuildFlat(80)

	header := c.flatItems[1]
	if header.action != flatActionGroup {
		t.Fatalf("expected activity header at flatItems[1], got %+v", header)
	}
	c.HandleClick(2, header.Start, 0)
	c.rebuildFlat(80)
	c.toggleRow(send)
	c.rebuildFlat(80)

	if len(c.fileButtons) == 0 {
		t.Fatal("expected file buttons after opening sendfile row")
	}
	before := -1
	for line, path := range c.fileButtons {
		if path == "/tmp/report.pdf" && strings.Contains(lineText(c.flat[line]), "report.pdf") {
			before = line
			break
		}
	}
	if before < 0 {
		t.Fatalf("file button for report missing: %v", c.fileButtons)
	}
	baseGroups := c.compactGroupRenders

	assistant.Text = "short\n\nmore\n\nlines\n\nwith\n\nnewlines"
	c.InvalidateItemPtr(assistant)
	c.rebuildFlat(80)
	if c.compactGroupRenders != baseGroups {
		t.Fatalf("cached group re-rendered on offset shift: %d -> %d", baseGroups, c.compactGroupRenders)
	}
	after := -1
	for line, path := range c.fileButtons {
		if path == "/tmp/report.pdf" && strings.Contains(lineText(c.flat[line]), "report.pdf") {
			after = line
			break
		}
	}
	if after < 0 {
		t.Fatalf("file button for report missing after offset shift: %v", c.fileButtons)
	}
	if after <= before {
		t.Fatalf("file button offset did not shift with growing content: %d -> %d", before, after)
	}
	line := c.flat[after]
	if line == nil || !strings.Contains(lineText(line), "report.pdf") {
		t.Fatalf("file button line %d has unexpected content: %q", after, lineText(line))
	}

	opened := ""
	c.SetOnOpenFile(func(path string) { opened = path })
	if !c.HandleClick(5, after, 0) {
		t.Fatal("clicking shifted file button should be handled")
	}
	if opened != "/tmp/report.pdf" {
		t.Fatalf("opened = %q, want /tmp/report.pdf", opened)
	}
}

func BenchmarkIsActiveThinkingLargeTranscript(b *testing.B) {
	c := NewChat()
	items := make([]*ChatItem, 0, 5002)
	for i := 0; i < 5000; i++ {
		items = append(items, &ChatItem{Kind: ItemAssistant, Text: "x"})
	}
	a := &ChatItem{Kind: ItemThinking, Reasoning: "a"}
	d := &ChatItem{Kind: ItemThinking, Reasoning: "b"}
	items = append(items, a, d)
	c.SetItems(items)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.trailThinkValid = false
		if !c.isActiveThinking(a) {
			b.Fatal("expected trailing thinking item to be active")
		}
	}
}

func BenchmarkChatAnimateLargeTranscript(b *testing.B) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c, _, _ := compactPerfFixture(500)
	c.rebuildFlat(120)
	now := time.Now()
	c.Animate(now)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		now = now.Add(16 * time.Millisecond)
		if !c.Animate(now) {
			b.Fatal("expected animation frame")
		}
	}
}

func BenchmarkChatCompactRebuildLargeTranscriptWithLiveShell(b *testing.B) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c, live, _ := compactPerfFixture(500)
	c.rebuildFlat(120)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.now += 16 * time.Millisecond
		live.Activity = fmt.Sprintf("Running sleep %d", i)
		c.dirty = true
		c.rebuildFlat(120)
	}
}

func BenchmarkChatCompactDrawLargeTranscriptWithLiveShell(b *testing.B) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		b.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(120, 40)
	bounds := layout.Region{Left: 0, Top: 0, Width: 120, Height: 40}
	c, live, _ := compactPerfFixture(500)
	c.rebuildFlat(120)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.now += 16 * time.Millisecond
		live.Activity = fmt.Sprintf("Running sleep %d", i)
		c.dirty = true
		c.Draw(s, bounds, true)
	}
}
