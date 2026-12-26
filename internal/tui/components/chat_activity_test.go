package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/styles"
)

func styleFG(style tcell.Style) tcell.Color {
	fg, _, _ := style.Decompose()
	return fg
}

func compactChatFixture() (*Chat, *ChatItem) {
	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	c.AppendItem(&ChatItem{Kind: ItemUser, Text: "question"})
	c.AppendItem(&ChatItem{Kind: ItemThinking, Reasoning: "thinking about it"})
	c.AppendItem(&ChatItem{Kind: ItemTool, ID: "t1", ToolName: "bash:echo hi", ToolOutput: "hello-output", ToolDone: true, Duration: time.Second})
	c.AppendItem(&ChatItem{Kind: ItemTool, ID: "t2", ToolName: "read:foo.go", ToolOutput: "package foo", ToolDone: true, Duration: time.Second})
	c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "answer"})
	return c, c.items[1]
}

func TestChatCompactGroupsConsecutiveActivity(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c, _ := compactChatFixture()
	c.rebuildFlat(80)

	if len(c.flatItems) != 3 {
		t.Fatalf("compact flatItems = %d, want 3 (user, activity, assistant)", len(c.flatItems))
	}
	header := c.flatItems[1]
	if header.action != flatActionGroup {
		t.Fatalf("middle row action = %v, want activity group", header.action)
	}
	text := flattenLines(c.flat[header.Start:header.End])
	if !strings.Contains(text, "Ran 1 command") || !strings.Contains(text, "read 1 file") {
		t.Fatalf("activity summary = %q", text)
	}
	if strings.Contains(flattenLines(c.flat), "hello-output") {
		t.Fatal("collapsed activity must hide tool output")
	}
}

func TestChatCompactClickExpandsGroupRowsAndDetails(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c, _ := compactChatFixture()
	c.rebuildFlat(80)

	header := c.flatItems[1]
	if !c.HandleClick(2, header.Start, 0) {
		t.Fatal("clicking activity header should be handled")
	}
	if !c.dirty {
		t.Fatal("clicking activity header should invalidate the flat view")
	}
	c.rebuildFlat(80)
	if len(c.flatItems) != 6 {
		t.Fatalf("expanded flatItems = %d, want 6 (user, header, 3 rows, assistant)", len(c.flatItems))
	}
	rowsText := flattenLines(c.flat)
	if !strings.Contains(rowsText, "Bash: echo hi") || !strings.Contains(rowsText, "Read: foo.go") {
		t.Fatalf("expanded activity rows missing names:\n%s", rowsText)
	}
	if strings.Contains(rowsText, "hello-output") {
		t.Fatal("expanded group should still hide row details until a row is clicked")
	}

	var bashRow flatItem
	for _, fi := range c.flatItems {
		if fi.action == flatActionGroupRow && fi.item != nil && fi.item.ID == "t1" {
			bashRow = fi
			break
		}
	}
	if bashRow.item == nil {
		t.Fatal("bash activity row not found")
	}
	c.HandleClick(4, bashRow.Start, 0)
	c.rebuildFlat(80)
	if got := flattenLines(c.flat); !strings.Contains(got, "hello-output") {
		t.Fatalf("clicking activity row should show detailed tool view:\n%s", got)
	}

	for _, fi := range c.flatItems {
		if fi.action == flatActionGroupRow && fi.item != nil && fi.item.ID == "t1" {
			bashRow = fi
			break
		}
	}
	c.HandleClick(4, bashRow.Start, 0)
	c.rebuildFlat(80)
	if got := flattenLines(c.flat); strings.Contains(got, "hello-output") {
		t.Fatalf("clicking activity row again should collapse detail:\n%s", got)
	}

	var readRow flatItem
	for _, fi := range c.flatItems {
		if fi.action == flatActionGroupRow && fi.item != nil && fi.item.ID == "t2" {
			readRow = fi
			break
		}
	}
	if readRow.item == nil {
		t.Fatal("read activity row not found")
	}
	c.HandleClick(6, readRow.Start, 0)
	c.rebuildFlat(80)
	if got := flattenLines(c.flat); strings.Contains(got, "package foo") {
		t.Fatalf("inline read tool should not expand a detail view:\n%s", got)
	}
	if len(c.flatItems) != 6 {
		t.Fatalf("inline row click should not change row list, flatItems = %d", len(c.flatItems))
	}

	header = c.flatItems[1]
	c.HandleClick(2, header.Start, 0)
	c.rebuildFlat(80)
	if len(c.flatItems) != 3 {
		t.Fatalf("collapsed flatItems = %d, want 3", len(c.flatItems))
	}
}

func TestChatCompactFinishedSummaryIsMutedAndOpenIsBrighter(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c, _ := compactChatFixture()
	c.rebuildFlat(80)
	th := styles.Current()

	header := c.flat[c.flatItems[1].Start]
	summaryCell := header[2]
	if styleFG(summaryCell.S) != th.TextDim {
		t.Fatalf("finished collapsed summary color = %v, want muted %v", styleFG(summaryCell.S), th.TextDim)
	}

	group := c.flatItems[1]
	c.HandleClick(2, group.Start, 0)
	c.rebuildFlat(80)
	header = c.flat[c.flatItems[1].Start]
	if styleFG(header[2].S) != th.Foreground {
		t.Fatalf("open summary color = %v, want foreground %v", styleFG(header[2].S), th.Foreground)
	}
}

func TestChatCompactLiveRowUsesShimmer(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	c.AppendItem(&ChatItem{Kind: ItemTool, ID: "live", ToolName: "bash:echo working"})
	c.rebuildFlat(80)
	c.HandleClick(2, c.flatItems[0].Start, 0)
	c.rebuildFlat(80)
	if len(c.flatItems) < 2 || c.flatItems[1].action != flatActionGroupRow {
		t.Fatalf("live activity row missing: %+v", c.flatItems)
	}
	row := c.flat[c.flatItems[1].Start]
	if len(row) < 9 {
		t.Fatalf("live row too short: %d", len(row))
	}
	if row[4].R != '▸' || row[5].R != ' ' || row[6].R != ' ' {
		t.Fatalf("live row marker = %q, want expandable arrow", string([]rune{row[4].R, row[5].R, row[6].R}))
	}
	for _, cell := range row {
		if strings.ContainsRune("·▪■▊◐◓◑◒", cell.R) {
			t.Fatalf("live row should not use loader/spinner glyph %q", cell.R)
		}
	}

	label := []rune(collapseWhitespace(c.activityRowLabel(&ChatItem{Kind: ItemTool, ToolName: "bash:echo working"})))
	labelAt := 8 + len(label)/2
	colors := make([]any, 0, 8)
	for i := 0; i < 8; i++ {
		c.now += 450 * time.Millisecond
		c.rebuildFlat(80)
		line := c.flat[c.flatItems[1].Start]
		if labelAt >= len(line) {
			t.Fatalf("live row too short for shimmer sample: %d", len(line))
		}
		colors = append(colors, styleFG(line[labelAt].S))
	}
	changed := false
	for i := 1; i < len(colors); i++ {
		if colors[i] != colors[0] {
			changed = true
			break
		}
	}
	if !changed {
		t.Fatalf("live row shimmer did not animate: %v", colors)
	}
}

func TestChatCompactThinkingDetailOmitsThinkingHeader(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	thinking := &ChatItem{Kind: ItemThinking, Reasoning: "secret reasoning body"}
	c.AppendItem(thinking)
	c.rebuildFlat(80)
	c.HandleClick(2, c.flatItems[0].Start, 0)
	c.rebuildFlat(80)

	var row flatItem
	for _, fi := range c.flatItems {
		if fi.action == flatActionGroupRow && fi.item == thinking {
			row = fi
			break
		}
	}
	if row.item == nil {
		t.Fatal("thinking row not found")
	}
	c.HandleClick(6, row.Start, 0)
	c.rebuildFlat(80)
	got := flattenLines(c.flat)
	if strings.Contains(got, "Thinking") {
		t.Fatalf("expanded reasoning detail must not repeat the Thinking header:\n%s", got)
	}
	if !strings.Contains(got, "secret reasoning body") {
		t.Fatalf("expanded reasoning detail missing body:\n%s", got)
	}
}

func TestChatAnimateRunsWithoutWaitingForBlinkTick(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	c := NewChat()
	c.AppendItem(&ChatItem{Kind: ItemThinking, Reasoning: "still working"})
	now := time.Now()
	if c.Animate(now) {
		t.Fatal("first Animate call should establish the baseline only")
	}
	next := now.Add(16 * time.Millisecond)
	if !c.Animate(next) {
		t.Fatal("Animate should return true on the next high-fps frame while live")
	}
	if c.now < 15*time.Millisecond {
		t.Fatalf("animation clock advanced only %s", c.now)
	}
	if !c.dirty {
		t.Fatal("Animate should dirty the chat so the next frame draws")
	}

	c.SetItems([]*ChatItem{{Kind: ItemUser, Text: "done"}})
	if c.Animate(next.Add(16 * time.Millisecond)) {
		t.Fatal("finished chat should not keep animating")
	}
}

func TestChatCompactShimmerChangesWhileActive(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	c.AppendItem(&ChatItem{Kind: ItemThinking, Reasoning: "still working"})
	c.rebuildFlat(80)
	first := c.flat[c.flatItems[0].Start]

	var colors []any
	for i := 0; i < 8; i++ {
		c.now += 450 * time.Millisecond
		c.rebuildFlat(80)
		line := c.flat[c.flatItems[0].Start]
		colors = append(colors, styleFG(line[len(line)/2].S))
	}
	changed := false
	for i := 1; i < len(colors); i++ {
		if colors[i] != colors[0] {
			changed = true
			break
		}
	}
	if !changed {
		t.Fatalf("active activity summary did not animate: %v (first=%v)", colors, first)
	}
}

func TestChatCompactKeepsTasksAndTodosStandalone(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c := NewChat()
	c.SetHistoryMode(ChatHistoryCompact)
	c.AppendItem(&ChatItem{Kind: ItemThinking, Reasoning: "plan"})
	c.AppendItem(&ChatItem{Kind: ItemTool, ID: "todo", ToolName: "todowrite", ToolOutput: "[]", ToolDone: true})
	c.AppendItem(&ChatItem{Kind: ItemTool, ID: "task", ToolName: "task:dev", ToolTaskName: "dev", ToolTaskStatus: "finished", ToolDone: true})
	c.AppendItem(&ChatItem{Kind: ItemAssistant, Text: "done"})

	c.rebuildFlat(80)
	if c.flatItems[0].action != flatActionGroup {
		t.Fatal("leading reasoning should be an activity group")
	}
	if c.flatItems[1].action != flatActionItem || c.flatItems[1].ItemIdx != 1 {
		t.Fatalf("todo row should stay standalone, got %+v", c.flatItems[1])
	}
	if c.flatItems[2].action != flatActionItem || c.flatItems[2].ItemIdx != 2 {
		t.Fatalf("task row should stay standalone, got %+v", c.flatItems[2])
	}
}

func TestChatDetailedModeKeepsItemsSeparate(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	i18n.Set(i18n.English)
	c, _ := compactChatFixture()
	c.SetHistoryMode(ChatHistoryDetailed)
	c.rebuildFlat(80)
	if len(c.flatItems) != 5 {
		t.Fatalf("detailed flatItems = %d, want 5", len(c.flatItems))
	}
}
