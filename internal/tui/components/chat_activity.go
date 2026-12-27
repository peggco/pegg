package components

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/styles"
)

const activityShimmerPeriod = 3200 * time.Millisecond

func isActivityItem(it *ChatItem) bool {
	if it == nil {
		return false
	}
	if it.Kind == ItemThinking {
		return true
	}
	if it.Kind != ItemTool {
		return false
	}
	if it.ToolTaskName != "" {
		return false
	}
	return !isTodoToolItem(it)
}

func isTodoToolItem(it *ChatItem) bool {
	return strings.Contains(it.ToolName, "todoread") || strings.Contains(it.ToolName, "todowrite")
}

func activityItemExpandable(it *ChatItem) bool {
	if it == nil {
		return false
	}
	if it.Kind == ItemThinking {
		return true
	}
	if it.Kind != ItemTool {
		return false
	}
	if it.ToolErr != "" {
		return true
	}
	name := it.ToolName
	isBash := name == "bash" || strings.HasPrefix(name, "bash:")
	isEdit := name == "edit" || strings.HasPrefix(name, "edit:")
	isWrite := name == "write" || strings.HasPrefix(name, "write:")
	isAsk := name == "askuserquestion"
	isSendFile := (name == "sendfile" || strings.HasPrefix(name, "sendfile:")) && len(it.Attachments) > 0
	return isBash || isWrite || (isEdit && len(it.Diff) > 0) || isAsk || isSendFile
}

func activityGroupKey(items []*ChatItem) string {
	if len(items) == 0 {
		return ""
	}
	return fmt.Sprintf("%p", items[0])
}

func (c *Chat) toggleGroup(key string) {
	if c.openGroups == nil {
		c.openGroups = map[string]bool{}
	}
	c.openGroups[key] = !c.openGroups[key]
	c.clearCompactGroupCache()
	c.flatRev = -1
	c.dirty = true
}

func (c *Chat) toggleRow(it *ChatItem) {
	if it == nil || !activityItemExpandable(it) {
		return
	}
	if c.openRows == nil {
		c.openRows = map[*ChatItem]bool{}
	}
	c.openRows[it] = !c.openRows[it]
	c.clearCompactGroupCache()
	c.flatRev = -1
	c.dirty = true
}

func (c *Chat) clearCompactGroupCache() {
	c.compactCacheWidth = 0
	c.compactGroupCache = nil
	c.compactGroupByFirst = nil
	c.compactGroupMembers = nil
}

func (c *Chat) invalidateCompactGroupFor(it *ChatItem) {
	if it == nil || c.compactGroupMembers == nil {
		return
	}
	key, ok := c.compactGroupMembers[it]
	if !ok {
		return
	}
	delete(c.compactGroupMembers, it)
	delete(c.compactGroupCache, key)
	if c.compactGroupByFirst != nil {
		if current, ok := c.compactGroupByFirst[key.first]; ok && current == key {
			delete(c.compactGroupByFirst, key.first)
		}
	}
}

func (c *Chat) storeCompactGroup(key compactGroupCacheKey, entry *compactGroupRender, members []*ChatItem) {
	if c.compactGroupCache == nil {
		c.compactGroupCache = map[compactGroupCacheKey]*compactGroupRender{}
	}
	if c.compactGroupByFirst == nil {
		c.compactGroupByFirst = map[*ChatItem]compactGroupCacheKey{}
	}
	if c.compactGroupMembers == nil {
		c.compactGroupMembers = map[*ChatItem]compactGroupCacheKey{}
	}
	if old, ok := c.compactGroupByFirst[key.first]; ok && old != key {
		delete(c.compactGroupCache, old)
	}
	c.compactGroupByFirst[key.first] = key
	c.compactGroupCache[key] = entry
	for _, member := range members {
		c.compactGroupMembers[member] = key
	}
}

type activityCounts struct {
	commands int
	reads    int
	edits    int
	searches int
	fetches  int
	thoughts int
}

func splitToolName(name string) (kind, rest string) {
	if idx := strings.Index(name, ":"); idx > 0 {
		return name[:idx], name[idx+1:]
	}
	return name, ""
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func activityToolKind(it *ChatItem) string {
	kind, _ := splitToolName(it.ToolName)
	return strings.ToLower(kind)
}

func countActivity(items []*ChatItem) activityCounts {
	var counts activityCounts
	for _, it := range items {
		if it.Kind == ItemThinking {
			counts.thoughts++
			continue
		}
		if it.Kind != ItemTool {
			continue
		}
		switch activityToolKind(it) {
		case "bash", "execute":
			counts.commands++
		case "read":
			counts.reads++
		case "edit", "write", "create", "update":
			counts.edits++
		case "grep", "glob", "search", "find", "websearch":
			counts.searches++
		case "webfetch", "fetch", "web":
			counts.fetches++
		}
	}
	return counts
}

func activitySummary(items []*ChatItem) string {
	counts := countActivity(items)
	plural := func(n int, oneKey, manyKey string) string {
		key := manyKey
		if n == 1 {
			key = oneKey
		}
		return i18n.Tf(key, n)
	}
	var parts []string
	if counts.commands > 0 {
		parts = append(parts, plural(counts.commands, "chat.activity.ranCommand", "chat.activity.ranCommands"))
	}
	if counts.reads > 0 {
		parts = append(parts, plural(counts.reads, "chat.activity.readFile", "chat.activity.readFiles"))
	}
	if counts.edits > 0 {
		parts = append(parts, plural(counts.edits, "chat.activity.editedFile", "chat.activity.editedFiles"))
	}
	if counts.searches > 0 {
		parts = append(parts, plural(counts.searches, "chat.activity.ranSearch", "chat.activity.ranSearches"))
	}
	if counts.fetches > 0 {
		parts = append(parts, plural(counts.fetches, "chat.activity.fetchedPage", "chat.activity.fetchedPages"))
	}
	if len(parts) == 0 {
		if counts.thoughts > 0 {
			return i18n.Tf("chat.activity.thoughts", counts.thoughts)
		}
		return i18n.T("chat.activity.thought")
	}
	return strings.Join(parts, " · ")
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func shimmerColor(base, highlight tcell.Color, col, cols int, elapsed time.Duration) tcell.Color {
	if cols <= 0 {
		return highlight
	}
	period := activityShimmerPeriod
	if period <= 0 {
		period = 3200 * time.Millisecond
	}
	phase := float64(elapsed%period) / float64(period)
	center := -0.25 + phase*1.5
	pos := float64(col) / float64(cols)
	const band = 0.24
	d := math.Abs(pos - center)
	if d >= band {
		return base
	}
	t := 1 - d/band
	t = t * t * (3 - 2*t)
	return lerpColor(base, highlight, t)
}

func blueShimmerColor(th styles.Theme, col, cols int, elapsed time.Duration) tcell.Color {
	return shimmerColor(th.Accent, lerpColor(th.Accent, th.Foreground, 0.65), col, cols, elapsed)
}

const activityLoaderPeriod = 1700 * time.Millisecond

func activityLoaderFrame(th styles.Theme, elapsed time.Duration, col, cols int) (rune, tcell.Color) {
	if cols < 1 {
		return '·', th.AccentDim
	}
	u := float64(elapsed%activityLoaderPeriod) / float64(activityLoaderPeriod)
	tri := 1 - math.Abs(2*u-1)
	center := -0.5 + tri*float64(cols)
	radius := math.Max(1.15, float64(cols)*0.45)
	d := math.Abs(float64(col) - center)
	raw := 1 - d/radius
	if raw < 0 {
		raw = 0
	}
	intensity := raw * raw * (3 - 2*raw)

	var glyph rune
	switch {
	case intensity < 0.10:
		glyph = '·'
	case intensity < 0.32:
		glyph = '▪'
	case intensity < 0.58:
		glyph = '■'
	default:
		glyph = '▊'
	}
	shimmer := blueShimmerColor(th, col, cols, elapsed)
	color := lerpColor(th.AccentDim, shimmer, 0.35+0.65*intensity)
	return glyph, color
}

func (c *Chat) activityHeaderLines(items []*ChatItem, open bool, width int) Line {
	return c.activityHeaderLinesWithLive(items, open, width, isActivityLive(c, items))
}

func (c *Chat) activityHeaderLinesWithLive(items []*ChatItem, open bool, width int, live bool) Line {
	th := styles.Current()
	base := th.Base().Background(th.Background)
	mark := '▸'
	if open {
		mark = '▾'
	}
	markStyle := base.Foreground(th.Muted)
	if live {
		markStyle = base.Foreground(lerpColor(th.Running, th.Accent, glowT(c.now)))
	} else if open {
		markStyle = base.Foreground(th.Accent)
	}
	summary := []rune(activitySummary(items))
	labelStyle := base.Foreground(th.TextDim)
	if open {
		labelStyle = base.Foreground(th.Foreground)
	}
	line := Line{
		{R: mark, S: markStyle},
		{R: ' ', S: base},
	}
	for i, r := range summary {
		style := labelStyle
		if live {
			style = base.Foreground(blueShimmerColor(th, i, len(summary), c.now))
		}
		line = append(line, Cell{R: r, S: style})
	}
	if line.Width() > width {
		line = TruncateLine(line, width)
	}
	return line
}

func isActivityLive(c *Chat, items []*ChatItem) bool {
	for _, it := range items {
		if c.isLiveItem(it) {
			return true
		}
	}
	return false
}

func (c *Chat) activityRowLabel(it *ChatItem) string {
	if it.Kind == ItemThinking {
		if text := collapseWhitespace(it.Reasoning); text != "" {
			return text
		}
		return i18n.T("chat.thinking")
	}
	kind, rest := splitToolName(it.ToolName)
	label := capitalizeFirst(kind)
	if rest != "" {
		label += ": " + rest
	}
	return label
}

func (c *Chat) activityRowLines(it *ChatItem, open bool, width int) Line {
	th := styles.Current()
	base := th.Base().Background(th.Background)
	muted := base.Foreground(th.Muted)
	border := base.Foreground(th.Border)
	accent := base.Foreground(th.Accent)
	fore := base.Foreground(th.Foreground)
	dim := base.Foreground(th.TextDim)
	errStyle := base.Foreground(th.Error)

	expandable := activityItemExpandable(it)
	live := c.isLiveItem(it)
	labelStyle := dim
	if it.Kind == ItemThinking {
		labelStyle = labelStyle.Italic(true)
	}
	if it.ToolErr != "" {
		labelStyle = errStyle
	} else if live || (expandable && open) {
		labelStyle = fore
		if it.Kind == ItemThinking {
			labelStyle = labelStyle.Italic(true)
		}
	}

	line := Line{
		{R: ' ', S: base},
		{R: ' ', S: base},
		{R: '│', S: border},
		{R: ' ', S: base},
	}
	mark := '✓'
	markStyle := muted
	if expandable && open {
		mark = '▾'
		markStyle = accent
	} else if expandable {
		mark = '▸'
		markStyle = muted
	} else if live {
		mark = '•'
	}
	if live {
		markStyle = base.Foreground(lerpColor(th.Running, th.Accent, glowT(c.now)))
	}
	line = append(line,
		Cell{R: mark, S: markStyle},
		Cell{R: ' ', S: base},
		Cell{R: ' ', S: base},
	)
	line = append(line, Cell{R: ' ', S: base})
	label := []rune(collapseWhitespace(c.activityRowLabel(it)))
	for i, r := range label {
		style := labelStyle
		if live {
			style = base.Foreground(blueShimmerColor(th, i, len(label), c.now))
			if it.Kind == ItemThinking {
				style = style.Italic(true)
			}
		}
		line = append(line, Cell{R: r, S: style})
	}
	if line.Width() > width {
		line = TruncateLine(line, width)
	}
	return line
}

func (c *Chat) activityDetailLines(it *ChatItem, width int) []Line {
	if it == nil {
		return nil
	}
	if it.Kind == ItemThinking {
		th := styles.Current()
		style := th.Base().Foreground(th.Reasoning).Background(th.Background)
		return WrapText(it.Reasoning, style, width)
	}
	cp := *it
	cp.Expanded = true
	return c.itemLines(&cp, width)
}

func indentActivityDetail(lines []Line, width int, th styles.Theme) []Line {
	base := th.Base().Background(th.Background)
	border := th.Base().Foreground(th.Border).Background(th.Background)
	out := make([]Line, 0, len(lines))
	for _, ln := range lines {
		row := Line{
			{R: ' ', S: base},
			{R: ' ', S: base},
			{R: '│', S: border},
			{R: ' ', S: base},
			{R: ' ', S: base},
			{R: ' ', S: base},
			{R: ' ', S: base},
			{R: ' ', S: base},
		}
		row = append(row, ln...)
		if row.Width() > width {
			row = clipLineToWidth(row, width)
		}
		out = append(out, row)
	}
	return out
}

func (c *Chat) renderCompactGroup(group []*ChatItem, width int, open, live bool) *compactGroupRender {
	c.compactGroupRenders++
	entry := &compactGroupRender{
		header: c.activityHeaderLinesWithLive(group, open, width, live),
	}
	if !open {
		return entry
	}
	detailWidth := width - 8
	if detailWidth < 12 {
		detailWidth = 12
	}
	th := styles.Current()
	entry.rows = make([]compactGroupRowRender, len(group))
	for j, member := range group {
		rowOpen := c.openRows[member] && activityItemExpandable(member)
		c.compactRowRenders++
		row := compactGroupRowRender{
			open: rowOpen,
			row:  c.activityRowLines(member, rowOpen, width),
		}
		if rowOpen {
			c.compactDetailRenders++
			detail := c.activityDetailLines(member, detailWidth)
			row.boxes = c.fileBoxesFor(member, detailWidth)
			row.detailLines = indentActivityDetail(detail, width, th)
		}
		entry.rows[j] = row
	}
	return entry
}

func (c *Chat) rebuildFlatCompact(width int) {
	if c.compactCacheWidth != width {
		c.clearCompactGroupCache()
		c.compactCacheWidth = width
	}
	c.flat = c.flat[:0]
	c.flatItems = c.flatItems[:0]
	c.historyButtons = nil
	c.fileButtons = nil
	c.trailThinkValid = false
	applyBoxes := func(boxes []fileBox, start int) {
		if len(boxes) == 0 {
			return
		}
		if c.fileButtons == nil {
			c.fileButtons = make(map[int]string)
		}
		for _, box := range boxes {
			for line := start + box.start; line < start+box.end; line++ {
				c.fileButtons[line] = box.path
			}
		}
	}
	anyLive := false
	total := 0
	for i := 0; i < len(c.items); {
		it := c.items[i]
		if !isActivityItem(it) {
			live := c.isLiveItem(it)
			if live {
				anyLive = true
			}
			var lines []Line
			if cached := c.cache[i]; cached != nil && !live {
				lines = cached
			} else {
				lines = c.itemLines(it, width)
				if !live {
					c.cache[i] = lines
				}
			}
			if it.Kind == ItemAssistant {
				maxW := 0
				for _, ln := range lines {
					if w := ln.Width(); w > maxW {
						maxW = w
					}
				}
				if c.itemMaxWidth == nil {
					c.itemMaxWidth = map[*ChatItem]int{}
				}
				if c.itemTableBounds == nil {
					c.itemTableBounds = map[*ChatItem][]int{}
				}
				c.itemMaxWidth[it] = maxW
				c.itemTableBounds[it] = tableColumnBounds(lines)
			}
			if len(lines) > 0 {
				c.flatItems = append(c.flatItems, flatItem{
					ItemIdx: i,
					Start:   total,
					End:     total + len(lines),
				})
				if id := c.historyAgentID(it); id != "" {
					if c.historyButtons == nil {
						c.historyButtons = make(map[int]string)
					}
					c.historyButtons[total] = id
				}
				if boxes := c.fileBoxesFor(it, width); len(boxes) > 0 {
					applyBoxes(boxes, total)
				}
			}
			c.flat = append(c.flat, lines...)
			c.flat = append(c.flat, nil)
			total += len(lines) + 1
			i++
			continue
		}

		start := i
		for i < len(c.items) && isActivityItem(c.items[i]) {
			i++
		}
		group := c.items[start:i]
		key := activityGroupKey(group)
		open := c.openGroups[key]
		live := isActivityLive(c, group)
		if live {
			anyLive = true
		}
		cacheKey := compactGroupCacheKey{
			first:  group[0],
			length: len(group),
			width:  width,
			open:   open,
			live:   live,
		}
		var entry *compactGroupRender
		if !live && c.compactGroupCache != nil {
			entry = c.compactGroupCache[cacheKey]
		}
		if entry == nil {
			entry = c.renderCompactGroup(group, width, open, live)
			if !live {
				c.storeCompactGroup(cacheKey, entry, group)
			}
		}
		c.flatItems = append(c.flatItems, flatItem{
			ItemIdx:  start,
			Start:    total,
			End:      total + 1,
			action:   flatActionGroup,
			groupKey: key,
			item:     group[0],
		})
		c.flat = append(c.flat, entry.header)
		total++
		if open {
			for j, member := range group {
				if j >= len(entry.rows) {
					break
				}
				row := entry.rows[j]
				c.flatItems = append(c.flatItems, flatItem{
					ItemIdx:  start + j,
					Start:    total,
					End:      total + 1,
					action:   flatActionGroupRow,
					groupKey: key,
					item:     member,
				})
				c.flat = append(c.flat, row.row)
				total++
				if row.open {
					applyBoxes(row.boxes, total)
					c.flat = append(c.flat, row.detailLines...)
					total += len(row.detailLines)
					c.flat = append(c.flat, nil)
					total++
				}
			}
		}
		c.flat = append(c.flat, nil)
		total++
	}
	c.hasLiveCache = anyLive
	c.hasLiveValid = true
	c.flatRev = width
	c.dirty = false
	if c.itemCursor >= len(c.flatItems) {
		c.itemCursor = -1
	}
}
