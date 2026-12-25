package components

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
	pkgplugin "github.com/peggco/pegg/pkg/plugin"
)

type StatusBar struct {
	running         bool
	modelName       string
	provider        string
	reasoningEffort string
	mode            string
	usage           llm.Usage
	maxInputTokens  int
	extraLeft       []pkgplugin.ViewSpan
	extraRight      []pkgplugin.ViewSpan
	replaceLeft     bool
	replaceRight    bool
	now             time.Duration
	animLast        time.Time
	animFrame       time.Time
	activeShells    int
	activeSubagents int
	onActiveClick   func()
	activeX0        int
	activeX1        int
	activeY         int
	activeVisible   bool
}

type StatusSnapshot struct {
	Running         bool
	ModelName       string
	Provider        string
	ReasoningEffort string
	Mode            string
	Usage           llm.Usage
	MaxInputTokens  int
}

func NewStatusBar() *StatusBar { return &StatusBar{} }

func (sb *StatusBar) SetRunning(r bool) { sb.running = r }

func (sb *StatusBar) SetActiveWork(shells, subagents int) {
	sb.activeShells = shells
	sb.activeSubagents = subagents
}

func (sb *StatusBar) SetOnActiveClick(fn func()) { sb.onActiveClick = fn }

func (sb *StatusBar) ActiveWorkRegion() (x0, x1, y int, ok bool) {
	return sb.activeX0, sb.activeX1, sb.activeY, sb.activeVisible
}

func (sb *StatusBar) hasActiveWork() bool {
	return sb.activeShells > 0 || sb.activeSubagents > 0
}

func (sb *StatusBar) activeText() string {
	var parts []string
	if sb.activeSubagents == 1 {
		parts = append(parts, i18n.T("status.subagent.one"))
	} else if sb.activeSubagents > 1 {
		parts = append(parts, i18n.Tf("status.subagent.many", sb.activeSubagents))
	}
	if sb.activeShells == 1 {
		parts = append(parts, i18n.T("status.shell.one"))
	} else if sb.activeShells > 1 {
		parts = append(parts, i18n.Tf("status.shell.many", sb.activeShells))
	}
	return strings.Join(parts, " · ")
}

func (sb *StatusBar) HandleClick(x, y int) bool {
	if !sb.activeVisible || y != sb.activeY || x < sb.activeX0 || x >= sb.activeX1 {
		return false
	}
	if sb.onActiveClick != nil {
		sb.onActiveClick()
	}
	return true
}

func (sb *StatusBar) Animate(now time.Time) bool {
	if !sb.running && !sb.hasActiveWork() {
		sb.animLast = now
		return false
	}
	if sb.animLast.IsZero() {
		sb.animLast = now
		return false
	}
	dt := now.Sub(sb.animLast)
	if dt <= 0 {
		return false
	}
	if dt > 100*time.Millisecond {
		dt = 100 * time.Millisecond
	}
	sb.animLast = now
	sb.now += dt
	if !sb.animFrame.IsZero() && now.Sub(sb.animFrame) < chatAnimationFrame {
		return false
	}
	sb.animFrame = now
	return true
}

func (sb *StatusBar) SetModelName(n string)       { sb.modelName = n }
func (sb *StatusBar) SetProvider(p string)        { sb.provider = p }
func (sb *StatusBar) SetReasoningEffort(e string) { sb.reasoningEffort = e }
func (sb *StatusBar) SetMode(m string)            { sb.mode = m }
func (sb *StatusBar) SetUsage(u llm.Usage)        { sb.usage = u }
func (sb *StatusBar) SetMaxInputTokens(n int)     { sb.maxInputTokens = n }

func (sb *StatusBar) SetViewSpans(left, right []pkgplugin.ViewSpan, replaceLeft, replaceRight bool) {
	sb.extraLeft = left
	sb.extraRight = right
	sb.replaceLeft = replaceLeft
	sb.replaceRight = replaceRight
}

func (sb *StatusBar) Snapshot() StatusSnapshot {
	return StatusSnapshot{
		Running:         sb.running,
		ModelName:       sb.modelName,
		Provider:        sb.provider,
		ReasoningEffort: sb.reasoningEffort,
		Mode:            sb.mode,
		Usage:           sb.usage,
		MaxInputTokens:  sb.maxInputTokens,
	}
}

func (sb *StatusBar) HandleKey(*tcell.EventKey) bool { return false }

func (sb *StatusBar) Draw(s tcell.Screen, bounds layout.Region, _ bool) {
	th := styles.Current()
	base := th.Base().Background(th.StatusBar)
	FillRegion(s, bounds, ' ', base)
	sb.activeVisible = false

	y := bounds.Top
	innerW := bounds.Width - 2
	if innerW < 1 {
		return
	}

	type segment struct {
		text  string
		style tcell.Style
	}
	var segs []segment
	if !sb.replaceRight {
		segs = append(segs, segment{"Ctrl+P", base.Foreground(th.Foreground)})
		if sb.usage.Cost > 0 {
			segs = append(segs, segment{fmt.Sprintf("$%.4f", sb.usage.Cost), base.Foreground(th.Foreground)})
		}
		if sb.usage.TotalTokens > 0 {
			segs = append(segs, segment{llm.FormatContextUsage(sb.usage, sb.maxInputTokens), base.Foreground(th.Foreground)})
		}
	}
	for _, span := range sb.extraRight {
		segs = append(segs, segment{span.Text, ViewStyle(span.Style, base)})
	}
	rightWidth := 0
	for i, seg := range segs {
		rightWidth += len(seg.text)
		if i > 0 {
			rightWidth += 2
		}
	}

	leftX := bounds.Left + 1

	if sb.replaceLeft {
		if len(sb.extraLeft) > 0 {
			DrawViewLine(s, leftX, y, bounds.Right()-leftX-1, pkgplugin.ViewLine{Spans: sb.extraLeft}, base)
		}
	} else {
		if sb.mode != "" {
			label := i18n.T("mode." + sb.mode)
			DrawText(s, leftX, y, label, base.Foreground(modeColor(sb.mode)).Bold(true))
			leftX += len(label) + 1
		}
		const runningBarCount = 7
		for i := 0; i < runningBarCount; i++ {
			glyph := '·'
			style := base.Foreground(th.Muted)
			if sb.running {
				var color tcell.Color
				glyph, color = activityLoaderFrame(th, sb.now, i, runningBarCount)
				style = base.Foreground(color).Bold(true)
			}
			DrawText(s, leftX+i, y, string(glyph), style)
		}
		leftX += runningBarCount + 1
		if sb.modelName != "" {
			DrawText(s, leftX, y, sb.modelName, base.Foreground(th.Foreground))
			leftX += len(sb.modelName)
		}
		if sb.provider != "" {
			DrawText(s, leftX, y, "/"+sb.provider, base.Foreground(th.Hint))
			leftX += len(sb.provider) + 1
		}
		if sb.reasoningEffort != "" {
			DrawText(s, leftX, y, " ["+sb.reasoningEffort+"]", base.Foreground(th.Accent))
			leftX += len(sb.reasoningEffort) + 3
		}
		if sb.hasActiveWork() && leftX < bounds.Right()-1 {
			DrawText(s, leftX, y, " · ", base.Foreground(th.Hint))
			leftX += 3
			allowed := bounds.Right() - 1 - rightWidth - leftX - 1
			if allowed > 0 {
				runes := []rune(sb.activeText())
				if len(runes) > allowed {
					if allowed > 1 {
						runes = append(runes[:allowed-1], '…')
					} else {
						runes = runes[:allowed]
					}
				}
				x0 := leftX
				for i, r := range runes {
					style := base.Foreground(blueShimmerColor(th, i, len(runes), sb.now)).Bold(true)
					s.SetContent(leftX+i, y, r, nil, style)
				}
				leftX += len(runes)
				sb.activeX0, sb.activeX1, sb.activeY = x0, x0+len(runes), y
				sb.activeVisible = true
			}
		}
		if len(sb.extraLeft) > 0 && leftX < bounds.Right()-1 {
			DrawText(s, leftX, y, " · ", base.Foreground(th.Hint))
			leftX += 3
			DrawViewLine(s, leftX, y, bounds.Right()-leftX-1, pkgplugin.ViewLine{Spans: sb.extraLeft}, base)
		}
	}

	rightX := bounds.Right() - 1
	for i, seg := range segs {
		x := rightX - len(seg.text)
		if x >= bounds.Left {
			DrawText(s, x, y, seg.text, seg.style)
		}
		rightX -= len(seg.text)
		if i < len(segs)-1 {
			rightX -= 1
			if rightX >= bounds.Left {
				s.SetContent(rightX, y, '·', nil, base.Foreground(th.Hint))
			}
			rightX -= 1
		}
	}
}

func modeColor(mode string) tcell.Color {
	switch mode {
	case "plan":
		return tcell.ColorGold
	case "build":
		return tcell.ColorDodgerBlue
	case "auto":
		return tcell.ColorMediumSpringGreen
	default:
		return tcell.ColorGray
	}
}
