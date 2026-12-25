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
	c.flatRev = -1
	c.dirty = true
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
	// Ping-pong across the cells so the pulse travels forward and back.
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
	th := styles.Current()
	base := th.Base().Background(th.Background)
	live := isActivityLive(c, items)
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
	if live {
		const rowBarCount = 3
		for i := 0; i < rowBarCount; i++ {
			glyph, color := activityLoaderFrame(th, c.now, i, rowBarCount)
			style := base.Foreground(color).Bold(true)
			line = append(line, Cell{R: glyph, S: style})
		}
	} else {
		mark := '✓'
		markStyle := muted
		if expandable && open {
			mark = '▾'
			markStyle = accent
		} else if expandable {
			mark = '▸'
			markStyle = muted
		}
		line = append(line,
			Cell{R: mark, S: markStyle},
			Cell{R: ' ', S: base},
			Cell{R: ' ', S: base},
		)
	}
	line = append(line, Cell{R: ' ', S: base})
	for _, r := range collapseWhitespace(c.activityRowLabel(it)) {
		line = append(line, Cell{R: r, S: labelStyle})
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

func (c *Chat) rebuildFlatCompact(width int) {
	th := styles.Current()
	total := 0
	appendItemButtons := func(it *ChatItem, detailWidth, start int) {
		if boxes := c.fileBoxesFor(it, detailWidth); len(boxes) > 0 {
			if c.fileButtons == nil {
				c.fileButtons = make(map[int]string)
			}
			for _, box := range boxes {
				for line := start + box.start; line < start+box.end; line++ {
					c.fileButtons[line] = box.path
				}
			}
		}
	}
	for i := 0; i < len(c.items); {
		it := c.items[i]
		if !isActivityItem(it) {
			live := c.isLiveItem(it)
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
				appendItemButtons(it, width, total)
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
		header := c.activityHeaderLines(group, open, width)
		c.flatItems = append(c.flatItems, flatItem{
			ItemIdx:  start,
			Start:    total,
			End:      total + 1,
			action:   flatActionGroup,
			groupKey: key,
			item:     group[0],
		})
		c.flat = append(c.flat, header)
		total++
		if open {
			detailWidth := width - 8
			if detailWidth < 12 {
				detailWidth = 12
			}
			for j, member := range group {
				rowIdx := start + j
				rowOpen := c.openRows[member] && activityItemExpandable(member)
				row := c.activityRowLines(member, rowOpen, width)
				c.flatItems = append(c.flatItems, flatItem{
					ItemIdx:  rowIdx,
					Start:    total,
					End:      total + 1,
					action:   flatActionGroupRow,
					groupKey: key,
					item:     member,
				})
				c.flat = append(c.flat, row)
				total++
				if rowOpen {
					detail := c.activityDetailLines(member, detailWidth)
					appendItemButtons(member, detailWidth, total)
					c.flat = append(c.flat, indentActivityDetail(detail, width, th)...)
					total += len(detail)
					c.flat = append(c.flat, nil)
					total++
				}
			}
		}
		c.flat = append(c.flat, nil)
		total++
	}
	c.flatRev = width
	c.dirty = false
	if c.itemCursor >= len(c.flatItems) {
		c.itemCursor = -1
	}
}
