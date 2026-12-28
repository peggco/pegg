package tui

import (
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

type activeWorkModal struct {
	app *App

	entries    []activeWorkEntry
	selected   int
	listScroll int
	rows       []activeWorkRowHit

	region layout.Region

	detail          *activeWorkEntry
	detailScroll    int
	detailFollow    bool
	detailLines     int
	detailMaxScroll int
	detailVisible   int
}

type activeWorkRowHit struct {
	region layout.Region
	entry  activeWorkEntry
	index  int
}

func newActiveWorkModal(a *App) *activeWorkModal {
	return &activeWorkModal{app: a, detailFollow: true}
}

func (m *activeWorkModal) HandleKey(ev *tcell.EventKey) bool {
	if ev.Key() == tcell.KeyEsc {
		if m.detail != nil {
			m.detail = nil
			m.detailScroll = 0
			m.detailFollow = true
			m.app.requestRedraw()
			return true
		}
		m.close()
		return true
	}
	if m.detail != nil {
		switch ev.Key() {
		case tcell.KeyUp:
			m.scrollDetail(-1)
		case tcell.KeyDown:
			m.scrollDetail(1)
		case tcell.KeyPgUp:
			m.scrollDetail(-max(m.detailVisible-1, 1))
		case tcell.KeyPgDn:
			m.scrollDetail(max(m.detailVisible-1, 1))
		case tcell.KeyHome:
			m.detailFollow = false
			m.detailScroll = 0
		case tcell.KeyEnd:
			m.detailFollow = true
		}
		return true
	}
	switch ev.Key() {
	case tcell.KeyUp:
		if m.selected > 0 {
			m.selected--
		}
	case tcell.KeyDown:
		if m.selected < len(m.entries)-1 {
			m.selected++
		}
	case tcell.KeyPgUp:
		m.selected = max(m.selected-max(m.listVisible(), 1), 0)
	case tcell.KeyPgDn:
		m.selected = min(m.selected+max(m.listVisible(), 1), max(len(m.entries)-1, 0))
	case tcell.KeyHome:
		m.selected = 0
	case tcell.KeyEnd:
		m.selected = max(len(m.entries)-1, 0)
	case tcell.KeyEnter:
		m.activate(m.selected)
	}
	return true
}

func (m *activeWorkModal) close() {
	m.app.setOverlay(nil)
	m.app.requestRedraw()
}

func (m *activeWorkModal) activate(idx int) {
	if idx < 0 || idx >= len(m.entries) {
		return
	}
	entry := m.entries[idx]
	switch entry.kind {
	case activeWorkShell:
		copy := entry
		m.detail = &copy
		m.detailScroll = 0
		m.detailFollow = true
		m.app.requestRedraw()
	case activeWorkTask:
		if entry.agentID != "" {
			m.app.openActiveTaskTranscript(entry.agentID)
		}
	}
}

func (m *activeWorkModal) scrollDetail(delta int) {
	if delta == 0 {
		return
	}
	m.detailScroll += delta
	if m.detailScroll < 0 {
		m.detailScroll = 0
	}
	if m.detailMaxScroll >= 0 && m.detailScroll >= m.detailMaxScroll {
		m.detailScroll = m.detailMaxScroll
		m.detailFollow = true
		return
	}
	m.detailFollow = false
}

func (m *activeWorkModal) HandleMouse(x, y int, buttons tcell.ButtonMask) bool {
	if m.detail != nil {
		if buttons&tcell.WheelUp != 0 {
			m.scrollDetail(-3)
			return true
		}
		if buttons&tcell.WheelDown != 0 {
			m.scrollDetail(3)
			return true
		}
		if buttons&tcell.ButtonPrimary != 0 && !activeInRegion(m.region, x, y) {
			m.detail = nil
			m.detailScroll = 0
			m.detailFollow = true
			m.app.requestRedraw()
			return true
		}
		return true
	}
	if buttons&tcell.WheelUp != 0 {
		if m.selected > 0 {
			m.selected--
		}
		return true
	}
	if buttons&tcell.WheelDown != 0 {
		if m.selected < len(m.entries)-1 {
			m.selected++
		}
		return true
	}
	if buttons&tcell.ButtonPrimary == 0 {
		for _, row := range m.rows {
			if !activeInRegion(row.region, x, y) {
				continue
			}
			if row.index != m.selected {
				m.selected = row.index
				m.app.requestRedraw()
				return true
			}
			return false
		}
		return false
	}
	if !activeInRegion(m.region, x, y) {
		m.close()
		return true
	}
	for _, row := range m.rows {
		if activeInRegion(row.region, x, y) {
			m.selected = row.index
			m.activate(row.index)
			return true
		}
	}
	return true
}

func activeInRegion(r layout.Region, x, y int) bool {
	return r.Width > 0 && r.Height > 0 && x >= r.Left && x < r.Right() && y >= r.Top && y < r.Bottom()
}

func (m *activeWorkModal) listVisible() int {
	if m.region.Height <= 1 {
		return 0
	}
	return m.region.Height - 1
}

func (m *activeWorkModal) entryLine(e activeWorkEntry) string {
	switch e.kind {
	case activeWorkShell:
		cmd := collapseActiveText(shellFullCommand(e.item))
		line := "$ " + cmd
		if e.source != "" {
			line += "  ·  " + e.source
		}
		return line
	default:
		line := e.name
		if e.agentType != "" {
			line += " · " + e.agentType
		}
		activity := collapseActiveText(e.activity)
		if activity == "" {
			activity = i18n.T("chat.task.starting")
		}
		line += "  ·  " + activity
		if e.source != "" {
			line += "  ·  " + e.source
		}
		return line
	}
}

func (m *activeWorkModal) Draw(s tcell.Screen, bounds layout.Region, _ bool) {
	if m.detail != nil {
		m.drawShell(s, bounds)
		return
	}
	m.drawList(s, bounds)
}

func (m *activeWorkModal) drawList(s tcell.Screen, bounds layout.Region) {
	th := styles.Current()
	m.entries = m.app.activeWorkEntriesLocked()
	m.rows = nil
	if m.selected >= len(m.entries) {
		m.selected = max(len(m.entries)-1, 0)
	}
	if m.selected < 0 {
		m.selected = 0
	}

	w := bounds.Width - 8
	if w > 78 {
		w = 78
	}
	if w < 32 {
		w = bounds.Width
	}
	h := len(m.entries) + 4
	if h > 18 {
		h = 18
	}
	if h > bounds.Height-4 {
		h = bounds.Height - 4
	}
	if h < 6 {
		h = 6
	}
	inner := components.DrawCenteredBox(s, bounds, w, h, i18n.T("active.title"))
	m.region = inner
	rowsVisible := max(inner.Height-1, 0)
	if rowsVisible < 1 {
		return
	}
	if m.selected < m.listScroll {
		m.listScroll = m.selected
	}
	if m.selected >= m.listScroll+rowsVisible {
		m.listScroll = m.selected - rowsVisible + 1
	}
	if m.listScroll < 0 {
		m.listScroll = 0
	}

	base := th.Base().Foreground(th.Foreground).Background(th.InputBg)
	dim := th.Base().Foreground(th.TextDim).Background(th.InputBg)
	selected := th.Base().Foreground(th.InputText).Background(th.Selection)
	if len(m.entries) == 0 {
		components.DrawText(s, inner.Left, inner.Top, i18n.T("active.empty"), dim)
		components.DrawFooter(s, inner, i18n.T("active.footer.list"))
		return
	}
	for i := 0; i < rowsVisible; i++ {
		idx := m.listScroll + i
		if idx >= len(m.entries) {
			break
		}
		y := inner.Top + i
		entry := m.entries[idx]
		style := base
		marker := "  "
		if idx == m.selected {
			style = selected
			marker = "> "
			components.FillRegion(s, layout.Region{Left: inner.Left, Top: y, Width: inner.Width, Height: 1}, ' ', style)
		}
		text := marker + m.entryLine(entry)
		components.DrawText(s, inner.Left, y, components.TruncateTo(text, inner.Width), style)
		m.rows = append(m.rows, activeWorkRowHit{
			region: layout.Region{Left: inner.Left, Top: y, Width: inner.Width, Height: 1},
			entry:  entry,
			index:  idx,
		})
	}
	components.DrawFooter(s, inner, i18n.T("active.footer.list"))
}

func (m *activeWorkModal) shellOutput(it *components.ChatItem) string {
	if it == nil {
		return ""
	}
	out := it.ToolPartial
	if out == "" && it.ToolDone {
		out = it.ToolOutput
	}
	out = strings.ReplaceAll(out, "\r\n", "\n")
	out = strings.ReplaceAll(out, "\r", "\n")
	return out
}

func (m *activeWorkModal) drawShell(s tcell.Screen, bounds layout.Region) {
	th := styles.Current()
	entry := *m.detail
	it := entry.item

	w := bounds.Width - 8
	if w > 96 {
		w = 96
	}
	if w < 36 {
		w = bounds.Width
	}
	h := bounds.Height - 6
	if h > 30 {
		h = 30
	}
	if h < 8 {
		h = 8
	}
	title := i18n.T("active.shell.header")
	if it != nil && !it.ToolDone && it.ToolErr == "" {
		title += " · " + i18n.T("active.shell.streaming")
	}
	inner := components.DrawCenteredBox(s, bounds, w, h, title)
	m.region = inner
	visible := max(inner.Height-1, 0)
	if visible < 1 {
		return
	}

	base := th.Base().Foreground(th.Foreground).Background(th.InputBg)
	dim := th.Base().Foreground(th.TextDim).Background(th.InputBg)
	accent := th.Base().Foreground(th.Accent).Background(th.InputBg)
	width := max(inner.Width, 1)

	var lines []components.Line
	if entry.source != "" {
		lines = append(lines, components.WrapText(i18n.Tf("active.shell.agent", entry.source), dim, width)...)
	}
	lines = append(lines, components.WrapText("$ "+shellFullCommand(it), accent, width)...)
	sep := components.WrapText(strings.Repeat("─", min(width, 32)), dim, width)
	lines = append(lines, sep...)
	out := m.shellOutput(it)
	if strings.TrimSpace(out) == "" {
		lines = append(lines, components.WrapText(i18n.T("active.shell.waiting"), dim, width)...)
	} else {
		lines = append(lines, components.WrapText(out, base, width)...)
	}

	maxScroll := max(len(lines)-visible, 0)
	if m.detailFollow {
		m.detailScroll = maxScroll
	}
	if m.detailScroll < 0 {
		m.detailScroll = 0
	}
	if m.detailScroll > maxScroll {
		m.detailScroll = maxScroll
	}
	m.detailLines = len(lines)
	m.detailMaxScroll = maxScroll
	m.detailVisible = visible
	for i := 0; i < visible; i++ {
		idx := m.detailScroll + i
		if idx >= len(lines) {
			break
		}
		components.DrawLineBounded(s, inner.Left, inner.Top+i, inner.Right(), lines[idx])
	}
	components.DrawFooter(s, inner, i18n.T("active.footer.shell"))
}
