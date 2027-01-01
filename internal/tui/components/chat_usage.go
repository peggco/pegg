package components

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/styles"
)

const (
	usageCardAnimation = 750 * time.Millisecond
	usageCardFade      = 240 * time.Millisecond
	usageCardBarGrow   = 600 * time.Millisecond
)

func usageClamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func usageEaseOutCubic(t float64) float64 {
	t = usageClamp01(t)
	u := 1 - t
	return 1 - u*u*u
}

func usageTwoColLine(left, right string, leftStyle, rightStyle tcell.Style, inner int) Line {
	if inner < 1 {
		inner = 1
	}
	lw := DisplayWidth(left)
	rw := DisplayWidth(right)
	var out Line
	if lw > 0 && lw+1+rw <= inner {
		for _, r := range left {
			out = append(out, Cell{R: r, S: leftStyle})
		}
		gap := inner - lw - rw
		for i := 0; i < gap; i++ {
			out = append(out, Cell{R: ' ', S: leftStyle})
		}
		for _, r := range right {
			out = append(out, Cell{R: r, S: rightStyle})
		}
		return out
	}
	maxRight := inner - lw - 1
	if lw > 0 && maxRight >= 1 {
		right = fitCardText(right, maxRight)
		rw = DisplayWidth(right)
		for _, r := range left {
			out = append(out, Cell{R: r, S: leftStyle})
		}
		gap := inner - lw - rw
		if gap < 1 {
			gap = 1
		}
		for i := 0; i < gap; i++ {
			out = append(out, Cell{R: ' ', S: leftStyle})
		}
		for _, r := range right {
			out = append(out, Cell{R: r, S: rightStyle})
		}
		return out
	}
	right = fitCardText(right, inner)
	for _, r := range right {
		out = append(out, Cell{R: r, S: rightStyle})
	}
	return out
}

func (c *Chat) usageCardLines(it *ChatItem, width int) []Line {
	th := styles.Current()
	if width < 12 || it == nil || it.Usage == nil {
		return nil
	}
	u := it.Usage
	elapsed := c.now - u.AnimationStart
	if elapsed < 0 {
		elapsed = 0
	}
	fadeT := usageClamp01(float64(elapsed) / float64(usageCardFade))
	fade := func(col tcell.Color) tcell.Color {
		return lerpColor(th.Background, col, fadeT)
	}
	border := th.Base().Foreground(fade(th.Border)).Background(th.Background)
	accent := th.Base().Foreground(fade(th.Accent)).Background(th.Background)
	dim := th.Base().Foreground(fade(th.TextDim)).Background(th.Background)
	fore := th.Base().Foreground(fade(th.Foreground)).Background(th.Background)

	inner := width - 4
	if inner < 1 {
		inner = 1
	}
	pad := th.Base().Background(th.Background)
	cardLine := func(l Line) Line {
		if l.Width() > inner {
			l = TruncateLine(l, inner)
		}
		row := Line{{R: '│', S: border}, {R: ' ', S: pad}}
		row = append(row, l...)
		for row.Width() < width-1 {
			row = append(row, Cell{R: ' ', S: pad})
		}
		row = append(row, Cell{R: '│', S: border})
		return row
	}

	var lines []Line

	modelText := u.Model
	if u.Provider != "" && u.Model != "" {
		modelText = u.Provider + "/" + u.Model
	} else if u.Model == "" {
		modelText = u.Provider
	}

	top := Line{{R: '╭', S: border}, {R: '─', S: border}}
	for _, r := range i18n.T("chat.card.usage") {
		top = append(top, Cell{R: r, S: accent})
	}
	maxModel := width - top.Width() - 3
	if modelText != "" && maxModel >= 1 {
		modelText = fitCardText(modelText, maxModel)
		modelW := DisplayWidth(modelText)
		targetStart := width - 2 - modelW
		for top.Width() < targetStart-1 {
			top = append(top, Cell{R: '─', S: border})
		}
		if top.Width() < targetStart {
			top = append(top, Cell{R: ' ', S: border})
		}
		for _, r := range modelText {
			top = append(top, Cell{R: r, S: dim})
		}
		if top.Width() < width-1 {
			top = append(top, Cell{R: ' ', S: border})
		}
	}
	for top.Width() < width-1 {
		top = append(top, Cell{R: '─', S: border})
	}
	top = append(top, Cell{R: '╮', S: border})
	lines = append(lines, top)

	usedText := llm.FormatTokens(u.TotalTokens)
	contextValue := usedText
	hasWindow := u.ContextWindow > 0
	if hasWindow {
		contextValue = fmt.Sprintf("%s / %s (%d%%)", usedText, llm.FormatTokens(u.ContextWindow), int(math.Round(u.ContextPercent)))
	}
	lines = append(lines, cardLine(usageTwoColLine(i18n.T("chat.usage.context"), contextValue, dim, fore, inner)))

	usageBar := func(percent float64) Line {
		fillColor := th.Success
		switch {
		case percent >= 90:
			fillColor = th.Error
		case percent >= 70:
			fillColor = th.Warning
		}
		fillStyle := th.Base().Foreground(fade(fillColor)).Background(th.Background)
		trackStyle := th.Base().Foreground(fade(th.Border)).Background(th.Background)
		progress := usageClamp01(float64(elapsed) / float64(usageCardBarGrow))
		eased := usageEaseOutCubic(progress)
		target := usageClamp01(percent / 100)
		filled := int(math.Round(eased * target * float64(inner)))
		if filled < 0 {
			filled = 0
		}
		if filled > inner {
			filled = inner
		}
		bar := make(Line, 0, inner)
		for i := 0; i < inner; i++ {
			if i < filled {
				bar = append(bar, Cell{R: '█', S: fillStyle})
			} else {
				bar = append(bar, Cell{R: '░', S: trackStyle})
			}
		}
		return bar
	}

	if hasWindow {
		lines = append(lines, cardRow(usageBar(u.ContextPercent), width, border, th))
	}

	lines = append(lines, cardSep(border, width))

	pairs := [][2]string{
		{i18n.T("chat.usage.input"), llm.FormatTokens(u.InputTokens)},
		{i18n.T("chat.usage.output"), llm.FormatTokens(u.OutputTokens)},
		{i18n.T("chat.usage.total"), llm.FormatTokens(u.TotalTokens)},
		{i18n.T("chat.usage.cost"), fmt.Sprintf("$%.4f", u.Cost)},
	}
	metricLine := func(group [][2]string) Line {
		var l Line
		for i, p := range group {
			if i > 0 {
				for _, r := range " · " {
					l = append(l, Cell{R: r, S: dim})
				}
			}
			for _, r := range p[0] {
				l = append(l, Cell{R: r, S: dim})
			}
			l = append(l, Cell{R: ' ', S: dim})
			for _, r := range p[1] {
				l = append(l, Cell{R: r, S: fore})
			}
		}
		return l
	}
	all := metricLine(pairs)
	if all.Width() <= inner {
		lines = append(lines, cardLine(all))
	} else {
		lines = append(lines, cardLine(metricLine(pairs[:2])))
		lines = append(lines, cardLine(metricLine(pairs[2:])))
	}

	if len(u.Limits) > 0 {
		lines = append(lines, cardSep(border, width))
		for _, w := range u.Limits {
			label := usageLimitLabel(w.Window)
			value := formatUsageLimitPercent(w.Percent)
			lines = append(lines, cardLine(usageTwoColLine(label, value, dim, fore, inner)))
			lines = append(lines, cardRow(usageBar(w.Percent), width, border, th))
		}
	}

	lines = append(lines, bottomEdge(border, width))
	return lines
}

func usageLimitLabel(window string) string {
	switch window {
	case "5h":
		return i18n.T("chat.usage.limit.5h")
	case "1w":
		return i18n.T("chat.usage.limit.weekly")
	case "1m":
		return i18n.T("chat.usage.limit.monthly")
	default:
		return window
	}
}

func formatUsageLimitPercent(v float64) string {
	rounded := math.Round(v*10) / 10
	return strings.TrimSuffix(fmt.Sprintf("%.1f", rounded), ".0") + "%"
}
